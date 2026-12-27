package server

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"boxmyagent/internal/microvm"
	rt "boxmyagent/internal/runtime"
)

type freezeFixture struct {
	seen     chan []microvm.Branch
	stage    chan error
	release  chan error
	started  chan time.Time
	attempts atomic.Int32
}

func (f *freezeFixture) Prepare(ctx context.Context, _ rt.Spec, _ string, targets []microvm.Branch) error {
	select {
	case f.seen <- targets:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case e := <-f.stage:
		return e
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (f *freezeFixture) Resume(ctx context.Context, _ rt.Spec, _ string, _ io.Reader, out, _ io.Writer, confirm func() error) (int, error) {
	f.attempts.Add(1)
	d, _ := ctx.Deadline()
	f.started <- d
	select {
	case <-ctx.Done():
		return -1, ctx.Err()
	case err := <-f.release:
		if err != nil {
			return -1, err
		}
	}
	if err := confirm(); err != nil {
		return -1, err
	}
	_, err := io.WriteString(out, "inherited process")
	return 0, err
}
func watchBranch(t *testing.T, s *Server, k, op, state string) M {
	t.Helper()
	for limit := time.Now().Add(4 * time.Second); time.Now().Before(limit); time.Sleep(5 * time.Millisecond) {
		x := invoke(t, s, k, "GET", "operations/"+op, "", nil, 200)
		if x["state"] == state {
			return x
		}
	}
	t.Fatalf("operation failed to reach %s", state)
	return nil
}

func TestLiveBranchDecision(t *testing.T) {
	for _, mode := range []string{"success", "lost_release", "failed_capture"} {
		t.Run(mode, func(t *testing.T) {
			s, key := freshServer(t)
			f := &freezeFixture{seen: make(chan []microvm.Branch, 1), stage: make(chan error, 1), release: make(chan error, 2), started: make(chan time.Time, 2)}
			s.Backend, s.brancher = "firecracker", f
			s.Images = map[string]string{s.Image: "sha256:" + strings.Repeat("a", 64)}
			sb := testBox(t, s, key)
			path := "sandboxes/" + sb
			cmd := invoke(t, s, key, "POST", path+"/commands", "run", M{"argv": []string{"block"}}, 202)["id"].(string)
			await(t, s, key, cmd, "running")
			body := M{"mode": "full", "count": 2}
			op := invoke(t, s, key, "POST", path+"/fork", "same", body, 202)["id"].(string)
			var children []microvm.Branch
			select {
			case children = <-f.seen:
			case <-time.After(3 * time.Second):
				t.Fatal("missing capture")
			}
			if len(children) != 2 || children[0].Command == children[1].Command {
				t.Fatal("branch collision")
			}
			invoke(t, s, key, "POST", "commands/"+cmd+"/stdin", "", M{"data": "test"}, 409)
			if invoke(t, s, key, "POST", path+"/fork", "same", body, 202)["id"] != op {
				t.Fatal("duplicate")
			}
			invoke(t, s, key, "POST", path+"/fork", "racing", body, 409)
			if mode == "failed_capture" {
				f.stage <- errors.New("copy failed")
				if watchBranch(t, s, key, op, "failed")["decision"] != "abort" || f.attempts.Load() != 0 {
					t.Fatal("unsafe release")
				}
				if invoke(t, s, key, "GET", path, "", nil, 200)["capabilities"].(M)["full_fork"] != false {
					t.Fatal("admission stayed enabled")
				}
				return
			}
			f.stage <- nil
			for range 2 {
				select {
				case d := <-f.started:
					s.mu.Lock()
					parent := s.projects["one"].Jobs[cmd].Deadline
					s.mu.Unlock()
					if !parent.Equal(d) {
						t.Fatal("changed deadline")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("missing release")
				}
			}
			f.release <- nil
			if watchBranch(t, s, key, op, "running")["decision"] != "commit" {
				t.Fatal("release preceded decision")
			}
			if mode == "lost_release" {
				f.release <- errors.New("lost reply")
				final := watchBranch(t, s, key, op, "failed")
				if final["decision"] != "commit" || final["error"].(M)["code"] != "live_release_unconfirmed" {
					t.Fatal("lost outcome")
				}
			} else {
				f.release <- nil
				final := watchBranch(t, s, key, op, "succeeded")
				if len(final["commands"].([]any)) != 2 {
					t.Fatal("release count")
				}
				for _, child := range children {
					result := await(t, s, key, child.Command, "succeeded")
					if result["parent_command_id"] != cmd || result["run_id"] != "" {
						t.Fatal("command identity")
					}
				}
			}
			if f.attempts.Load() != 2 {
				t.Fatal("unexpected replay")
			}
		})
	}
}

// After a crash the supervisor may no longer have the copied VM. Neither
// a staged child nor an unconfirmed committed child may be relaunched.
func TestLiveBranchCrashBoundary(t *testing.T) {
	for _, step := range []string{"before_commit", "after_commit", "cancel_queued"} {
		t.Run(step, func(t *testing.T) {
			s, token := freshServer(t)
			parent := testBox(t, s, token)
			p := s.projects["one"]
			b := p.Boxes[parent]
			s.Backend, b.Backend = "firecracker", "firecracker"
			var fences, boots atomic.Int32
			op := &operation{ID: id("op"), Box: parent, Action: "fork", State: "running", Memory: true, Generation: b.Generation}
			p.Ops[op.ID] = op
			p.reserveForkChildren(op, b, 1)
			child := p.Boxes[op.Children[0]]
			child.Instance = id("inst")
			child.Owner = op.ID
			b.State = "stopped"
			s.engine.start = func(context.Context, rt.Spec) error { boots.Add(1); return errors.New("unexpected boot") }
			s.engine.fence = func(_ context.Context, spec rt.Spec) error {
				if spec.ID != child.ID || spec.Instance != child.Instance {
					t.Error("wrong target")
				}
				fences.Add(1)
				return microvm.ErrFencedDirty
			}
			if step != "before_commit" {
				op.Committed = true
				j := &job{ID: id("cmd"), Box: child.ID, Generation: child.Generation, BranchOp: op.ID,
					State: "queued", Dispatch: "not_started", Outcome: "pending", ParentCommand: "cmd_parent", First: 1, Next: 1}
				child.Owner, child.State = j.ID, "running"
				op.Copies = []string{j.ID}
				p.Jobs[j.ID] = j
			}
			if err := s.save(p); err != nil {
				t.Fatal(err)
			}
			if step == "cancel_queued" {
				invoke(t, s, token, "POST", "commands/"+child.Owner+"/signal", "cancel", M{"signal": "terminate"}, 202)
			} else if err := s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			expected := "quarantined"
			if step == "before_commit" {
				expected = "destroyed"
			}
			if child.State != expected || op.State != "failed" || boots.Load() != 0 || fences.Load() != 1 {
				t.Fatalf("child=%s group=%s boots=%d fences=%d", child.State, op.State, boots.Load(), fences.Load())
			}
		})
	}
}
