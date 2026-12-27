package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"boxmyagent/internal/workspace"
)

func checkout(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Chdir(t.TempDir())
}

func TestConfigApprovals(t *testing.T) {
	checkout(t)
	for _, v := range []string{"network='public'", "[env]\nallow=['FOO']", "[sync]\ndelete=true"} {
		write(t, "boxmyagent.toml", "version=1\n"+v)
		o, e := parse([]string{"run", "--", "true"})
		if e != nil {
			t.Fatal(e)
		}
		if e = o.configure(); e == nil || !strings.Contains(e.Error(), "approval_required") {
			t.Fatalf("config %s: %v", v, e)
		}
	}
	write(t, "boxmyagent.toml", "version=1\nurl='https://example.com'\n")
	o := options{cmd: "run"}
	if e := o.configure(); e == nil || !strings.Contains(e.Error(), "boxmyagent.toml:2: unknown field url") {
		t.Fatal(e)
	}
	write(t, "boxmyagent.toml", "version=1\nnetwork='public'\n[jobs.test]\nargv=['test','--json']\ncollect=['a']\n")
	o, e := parse([]string{"job", "run", "test", "--json", "--network", "none"})
	if e != nil {
		t.Fatal(e)
	}
	if e = o.configure(); e != nil || !o.machine || len(o.argv) != 2 || o.argv[1] != "--json" || o.network != "none" || o.collects[0] != "a" {
		t.Fatal(o, e)
	}
	if _, e = environment([]string{"BOXMYAGENT_API_KEY"}); e == nil {
		t.Fatal("allowed credential")
	}
}

func TestRejectMixedOptions(t *testing.T) {
	for _, cmd := range []string{"network dev --set public --allow-http foo.com", "network dev --allow-http foo.com --revoke-http", "pull dev --preview --apply p", "fork dev", "watch -- true", "rm ..", "run --preview -- true"} {
		if _, e := parse(strings.Fields(cmd)); e == nil {
			t.Fatalf("accepted %s", cmd)
		}
	}
	o, e := parse([]string{"run", "--", "echo", "--json"})
	if e != nil || o.machine || o.argv[1] != "--json" {
		t.Fatal(o, e)
	}
}

func TestReplayAndResume(t *testing.T) {
	checkout(t)
	write(t, "main.py", "print(42)")
	t.Setenv("DEMO_INPUT", "fixture-value-123")
	c := &client{ctx: context.Background(), state: t.TempDir(), json: true, token: "fixture-api-key", http: http.DefaultClient}
	tree, err := scan(nil)
	if err != nil {
		t.Fatal(err)
	}
	o := options{cmd: "run", requestKey: "test", argv: []string{"echo", "a > b"}, env: []string{"DEMO_INPUT"}}
	s, err := c.newRun(o, object{"id": "sb_A", "generation": 2, "policy_version": 3}, tree)
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.body()
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(c.state)
	if err != nil || len(entries) != 1 {
		t.Fatal(entries, err)
	}
	data, err := os.ReadFile(filepath.Join(c.state, entries[0].Name()))
	if err != nil || strings.Contains(string(data), c.token) || strings.Contains(string(data), "fixture-value-123") {
		t.Fatal("leaked environment or access key", err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-api-key" {
			t.Error("missing auth")
		}
		switch r.URL.Path {
		case "/v1/runs":
			calls.Add(1)
			b, _ := io.ReadAll(r.Body)
			if string(body) != string(b) || r.Header.Get("Idempotency-Key") != "test" || r.Header.Get("If-Match") != "\"2\"" {
				t.Error("changed body or guard")
			}
			fmt.Fprint(w, `{"run_id":"run_R"}`)
		case "/v1/runs/run_R":
			fmt.Fprint(w, `{"run_id":"run_R","state":"needs_sync","sandbox_id":"sb_A","generation":2}`)
		case "/v1/runs/run_R/cancel":
			fmt.Fprint(w, `{"state":"cancelled"}`)
		default:
			t.Errorf("unexpected followup: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c.base = srv.URL
	write(t, "main.py", "print(43)")
	if _, e := c.resume(options{cmd: "resume-run", last: true}); e == nil || !strings.Contains(e.Error(), "inputs changed") {
		t.Fatal(e)
	}
	if calls.Load() != 1 {
		t.Fatal("expected exact retry")
	}
	t.Setenv("DEMO_INPUT", "other")
	if _, e := s.body(); e == nil {
		t.Fatal("accepted changed environment")
	}
}

func TestCLIContract(t *testing.T) {
	checkout(t)
	write(t, "hello", "world")
	remote, meta := t.TempDir(), t.TempDir()
	var submitted atomic.Bool
	var applied atomic.Bool
	var bytes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && (r.Header.Get("Idempotency-Key") == "" || r.Header.Get("If-Match") != "\"7\"") {
			t.Error("missing request guard")
		}
		var m object
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &m)
		switch r.URL.Path {
		case "/v1/sandboxes/dev":
			fmt.Fprint(w, `{"id":"sb_A","generation":7,"policy_version":4,"network":"none"}`)
		case "/v1/runs":
			if field(m, "sandbox_id") != "sb_A" || integer(m["policy_version"]) != 4 || m["sync"] != true {
				t.Error("unpinned run")
			}
			submitted.Store(true)
			fmt.Fprint(w, `{"run_id":"run_ID"}`)
		case "/v1/runs/run_ID":
			if applied.Load() {
				fmt.Fprint(w, `{"run_id":"run_ID","state":"failed","command_id":"cmd_ID","exit_code":1,"artifact_status":"stale"}`)
			} else {
				fmt.Fprint(w, `{"sandbox_id":"sb_A","generation":7,"state":"needs_sync"}`)
			}
		case "/v1/sandboxes/sb_A/sync/plan", "/v1/sandboxes/sb_A/sync/apply", "/v1/sandboxes/sb_A/sync/pull":
			action := filepath.Base(r.URL.Path)
			if !submitted.Load() || (action != "pull" && field(m, "run_id") != "run_ID") {
				t.Error("wrong run binding")
			}
			result, e := workspace.Sync(remote, meta, action, b)
			if e != nil {
				t.Error(e)
				http.Error(w, "failed", 500)
				return
			}
			if action == "apply" {
				applied.Store(true)
				files, _ := m["files"].(map[string]any)
				bytes.Store(int32(len(files)))
			}
			_ = json.NewEncoder(w).Encode(result)
		case "/v1/runs/run_ID/artifacts":
			_ = json.NewEncoder(w).Encode(object{"items": []object{{"id": "a", "path": "reports/test.xml", "hash": hash([]byte("xml"))}}})
		case "/v1/runs/run_ID/artifacts/a":
			fmt.Fprint(w, "xml")
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := &client{ctx: context.Background(), state: t.TempDir(), json: true, token: "fixture", base: srv.URL, http: http.DefaultClient}
	o := options{cmd: "run", target: "dev", argv: []string{"false"}}
	for _, want := range []int32{1, 0} {
		applied.Store(false)
		m, err := c.run(o)
		if err != nil || exitCode(m) != 1 || field(m, "artifact_status") != "stale" || bytes.Load() != want {
			t.Fatal(m, bytes.Load(), err)
		}
	}
	box, _ := c.box("dev")
	write(t, filepath.Join(remote, "hello"), "remote")
	preview, e := c.pull(box, nil, "", nil)
	if e != nil {
		t.Fatal(e)
	}
	write(t, "hello", "local")
	if _, e = c.pull(box, nil, field(preview, "preview_id"), nil); e == nil {
		t.Fatal("accepted stale pull")
	}
	write(t, "hello", "world")
	if _, e = c.pull(box, nil, field(preview, "preview_id"), nil); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile("hello"); e != nil || string(b) != "remote" {
		t.Fatal(string(b), e)
	}
	out := t.TempDir()
	if _, e = c.artifacts("run_ID", out); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(out, "reports/test.xml")); e != nil || string(b) != "xml" {
		t.Fatal(string(b), e)
	}
	if _, e = c.artifacts("run_ID", out); e == nil {
		t.Fatal("replaced existing results")
	}
}

func TestWatchPinsIdentity(t *testing.T) {
	checkout(t)
	write(t, "hello", "world")
	var runs atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/sandboxes/dev":
			fmt.Fprint(w, `{"id":"sb_A","generation":1,"policy_version":1}`)
		case "/v1/sandboxes/sb_A":
			fmt.Fprintf(w, `{"id":"sb_A","generation":%d,"policy_version":1}`, runs.Load()+1)
		case "/v1/runs":
			runs.Add(1)
			fmt.Fprint(w, `{"run_id":"run_ID"}`)
		case "/v1/runs/run_ID":
			for _, v := range []string{"edit1", "edit2", "edit3"} {
				if e := os.WriteFile("hello", []byte(v), 0600); e != nil {
					t.Error(e)
				}
			}
			fmt.Fprint(w, `{"state":"succeeded","command_id":"cmd_A","exit_code":0}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c := &client{ctx: ctx, state: t.TempDir(), json: true, token: "fixture", base: srv.URL, http: http.DefaultClient}
	_, err := c.run(options{cmd: "watch", target: "dev", argv: []string{"true"}})
	if err == nil || !strings.Contains(err.Error(), "sandbox or policy changed") || runs.Load() != 1 {
		t.Fatal(err, runs.Load())
	}
}

func TestRemovalAndFileWire(t *testing.T) {
	checkout(t)
	remote := t.TempDir()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/v1/sandboxes/dev":
			fmt.Fprint(w, `{"id":"sb_ID","generation":5}`)
		case "/v1/sandboxes/sb_ID/files":
			if r.Header.Get("If-Match") != "\"5\"" {
				t.Error("missing generation")
			}
			if r.Method == "PUT" && r.Header.Get("Content-Type") != "application/octet-stream" {
				t.Error("unexpected encoding")
			}
			item, e := workspace.File(remote, r.Method, r.URL.Query(), b)
			if e != nil {
				http.Error(w, "conflict", 409)
				return
			}
			if data, ok := item.([]byte); ok {
				w.Write(data)
				return
			}
			_ = json.NewEncoder(w).Encode(item)
		case "/v1/sandboxes/sb_ID":
			if r.Method != "DELETE" || len(b) != 0 || r.Header.Get("If-Match") != "\"5\"" {
				t.Errorf("invalid delete: %s %s", r.Method, b)
			}
			fmt.Fprint(w, `{"operation_id":"op_1"}`)
		case "/v1/operations/op_1":
			fmt.Fprint(w, `{"state":"succeeded"}`)
		case "/v1/commands/cmd_ID/stdin":
			if r.Header.Get("Idempotency-Key") != "" {
				t.Error("ephemeral input cannot be replayed")
			}
			w.WriteHeader(204)
		default:
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	t.Setenv("BOXMYAGENT_URL", srv.URL)
	t.Setenv("BOXMYAGENT_API_KEY", "fixture-api-key")
	c, e := newClient(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	data := []byte{0, 255, 2}
	if _, e = c.call("PUT", "/sandboxes/sb_ID/files?path=demo", data, "", 5); e != nil {
		t.Fatal(e)
	}
	o, e := parse([]string{"files", "read", "dev", "--path", "demo", "--json"})
	if e != nil {
		t.Fatal(e)
	}
	result, e := dispatch(t.Context(), o)
	if e != nil || field(result, "hash") != hash(data) {
		t.Fatal(result, e)
	}
	if _, e = c.call("POST", "/commands/cmd_ID/stdin", object{"close": true}, "", 0); e != nil {
		t.Fatal(e)
	}
	if _, e = dispatch(t.Context(), options{cmd: "rm", target: "dev", machine: true}); e != nil {
		t.Fatal(e)
	}
}

func TestUntrustedCheckoutCannotSupplyProfile(t *testing.T) {
	checkout(t)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", cwd)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(cwd, ".config"))
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "profile.toml"), "network='public'")
	o := options{cmd: "run"}
	if err = o.configure(); err == nil {
		t.Fatal("trusted profile inside checkout")
	}
}
