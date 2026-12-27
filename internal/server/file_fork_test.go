package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

type fileForkCrash struct {
	Dir, Token, Parent, Stage string
	Scoped                    bool
}

func (in fileForkCrash) request(t *testing.T, s *Server, count, want int) M {
	t.Helper()
	headers := []string{"If-Match", `"1"`}
	if in.Scoped {
		headers = append(headers, "X-Boxmyagent-Tool", "sandbox_fork")
	}
	return invoke(t, s, in.Token, "POST", "sandboxes/"+in.Parent+"/fork", "same", M{"mode": "files", "count": count}, want, headers...)
}

// Stop the whole process inside the provider. This bypasses deferred HTTP
// completion and staging cleanup, just like losing a controller mid-fork.
func TestFileForkCrashWorker(t *testing.T) {
	if os.Getenv("BOXMYAGENT_FILE_FORK_TEST") != "1" {
		t.Skip("subprocess only")
	}
	var in fileForkCrash
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		t.Fatal(err)
	}
	provider := testProvider()
	boots := 0
	provider.start = func(context.Context, rt.Spec) error {
		boots++
		switch in.Stage {
		case "first_boot":
			os.Exit(74)
		case "last_boot":
			if boots == 3 {
				os.Exit(74)
			}
		case "abort_cleanup":
			if boots == 3 {
				return errors.New("injected start failure")
			}
		}
		return nil
	}
	provider.fence = func(context.Context, rt.Spec) error {
		if in.Stage == "abort_cleanup" {
			os.Exit(74)
		}
		return nil
	}
	s, err := open(Config{Dir: in.Dir, Dev: true, Backend: "local", Master: make([]byte, 32)}, provider)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	in.request(t, s, 3, 202)
	t.Fatal("crash point not reached")
}

func TestFileForkRestart(t *testing.T) {
	for _, stage := range []string{"first_boot", "last_boot", "abort_cleanup", "scoped"} {
		t.Run(stage, func(t *testing.T) {
			before, admin := freshServer(t)
			parent := testBox(t, before, admin)
			cfg := before.Config
			in := fileForkCrash{Dir: cfg.Dir, Token: admin, Parent: parent, Stage: stage}
			if stage == "scoped" {
				in.Scoped = true
				in.Stage = "last_boot"
				grant := M{"name": "fork", "sandbox_ids": []string{parent}, "scopes": []string{"read", "fork", "export"}, "tools": []string{"sandbox_fork"}, "expires_at": now().Add(time.Minute)}
				in.Token = invoke(t, before, admin, "POST", "keys", "grant", grant, 200)["key"].(string)
			}
			before.Close()
			executable, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, executable, "-test.run=^TestFileForkCrashWorker$")
			cmd.Env = []string{"BOXMYAGENT_FILE_FORK_TEST=1"}
			cmd.Stdin = bytes.NewReader(encode(in))
			output, err := cmd.CombinedOutput()
			var crash *exec.ExitError
			if !errors.As(err, &crash) || crash.ExitCode() != 74 {
				t.Fatalf("missing crash: %v %s", err, output)
			}
			provider := testProvider()
			provider.start = func(_ context.Context, spec rt.Spec) error {
				if spec.ID != parent {
					t.Errorf("rebooted uncommitted child %s", spec.ID)
				}
				return nil
			}
			s, err := open(cfg, provider)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			p := s.projects["one"]
			var op *operation
			for _, v := range p.Ops {
				if v.Action == "fork" {
					op = v
				}
			}
			if op == nil || len(op.Children) != 3 {
				t.Fatal("missing durable fork reservations")
			}
			if err := s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			for _, child := range op.Children {
				if p.Boxes[child].State != "destroyed" {
					t.Errorf("child survived abort: %s", p.Boxes[child].State)
				}
				if _, err := os.Stat(s.dir(child)); !os.IsNotExist(err) {
					t.Error("leaked child workspace")
				}
			}
			if matches, err := filepath.Glob(s.dir("snap_*")); err != nil || len(matches) > 0 {
				t.Error("untracked staging snapshot leaked", matches, err)
			}
			receipt := in.request(t, s, 3, 202)
			if receipt["operation_id"] != op.ID || receipt["state"] != "running" || receipt["decision"] != nil {
				t.Fatal("lost original nonterminal receipt", receipt)
			}
			children := receipt["children"].([]any)
			if in.Scoped {
				if len(children) != 0 {
					t.Fatal("failed fork granted new child access")
				}
				invoke(t, s, in.Token, "GET", "sandboxes/"+op.Children[0], "", nil, 403, "X-Boxmyagent-Tool", "sandbox_fork")
			} else {
				if len(children) != 3 {
					t.Fatal("missing child receipt")
				}
				for i, child := range children {
					if child.(M)["id"] != op.Children[i] || child.(M)["state"] != "staged" {
						t.Fatal("replaced child identity", child)
					}
				}
			}
			status := invoke(t, s, admin, "GET", "operations/"+op.ID, "", nil, 200)
			if status["state"] != "failed" || status["decision"] != "abort" || len(p.Boxes) != 4 {
				t.Fatal("lost abort or duplicated children", status)
			}
			in.request(t, s, 2, 409)
		})
	}
}

// A partial admission must halt before creating any files or guest process.
func TestFileForkAtomicReservation(t *testing.T) {
	for _, table := range []string{"projects", "retries"} {
		t.Run(table, func(t *testing.T) {
			s, token := freshServer(t)
			parent := testBox(t, s, token)
			cfg := s.Config
			s.engine.start = func(context.Context, rt.Spec) error {
				t.Fatal("started a child without its admission receipt")
				return nil
			}
			// SQLite can report a successful statement that updated zero rows.
			if _, err := s.db.Exec("CREATE TEMP TRIGGER skip_admission BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			invoke(t, s, token, "POST", "sandboxes/"+parent+"/fork", "no-admission", M{"mode": "files", "count": 2}, 503)
			s.Close()
			reopened, err := open(cfg, testProvider())
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			p := reopened.projects["one"]
			if len(p.Boxes) != 1 || p.Boxes[parent] == nil || len(p.Ops) != 1 {
				t.Fatal("partial admission survived restart")
			}
			if dirs, err := os.ReadDir(s.dir("boxes")); err != nil || len(dirs) != 1 {
				t.Fatal("allocated before both records were durable")
			}
		})
	}
}

func TestFileForkCompletedReplay(t *testing.T) {
	s, token := freshServer(t)
	in := fileForkCrash{Token: token, Parent: testBox(t, s, token)}
	original := in.request(t, s, 2, 202)
	if original["decision"] != "commit" || original["state"] != "succeeded" {
		t.Fatal("lost completed result", original)
	}
	cfg := s.Config
	s.Close()
	reopened, err := open(cfg, testProvider())
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if err := reopened.Reconcile(); err != nil {
		t.Fatal(err)
	}
	retry := in.request(t, reopened, 2, 202)
	if !bytes.Equal(encode(original), encode(retry)) || len(reopened.projects["one"].Boxes) != 3 {
		t.Fatal("retry changed committed result or created another child")
	}
}
