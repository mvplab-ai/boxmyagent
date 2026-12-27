package server

import (
	"boxmyagent/internal/agent"
	"boxmyagent/internal/gpu"
	"boxmyagent/internal/inference"
	rt "boxmyagent/internal/runtime"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

type simulatedModel struct{}

func (simulatedModel) Complete(_ context.Context, r inference.Request) (inference.Response, error) {
	v := inference.Response{OutputTokens: 4}
	switch len(r.Messages) {
	case 1:
		v.Calls = []inference.Call{{ID: "write", Name: "sandbox_write_file", Arguments: json.RawMessage(`{"path":"ok","content":"durable"}`)}}
	case 3:
		v.Calls = []inference.Call{{ID: "read", Name: "sandbox_read_file", Arguments: json.RawMessage(`{"path":"ok"}`)}}
	case 5:
		if !strings.Contains(r.Messages[4].Content, "durable") {
			return v, errors.New("missing tool output")
		}
		v.Content = "verified"
	default:
		return v, errors.New("unexpected turn")
	}
	return v, nil
}
func TestAgentStateThroughSQLiteRestart(t *testing.T) {
	s, key := freshServer(t)
	s.Models = agent.Providers{"openai": {Client: simulatedModel{}, Models: []string{"fixture"}, Fingerprint: "local"}}
	a := invoke(t, s, key, "POST", "agents", "register", M{"name": "test", "provider": "openai", "model": "fixture", "tools": []string{"sandbox_write_file", "sandbox_read_file"}}, 201)
	ses := invoke(t, s, key, "POST", "sessions", "new", M{"agent_id": a["id"], "message": "proof"}, 202)
	sid := ses["id"].(string)
	p := s.projects["one"]
	claim := func() agent.Task {
		s.mu.Lock()
		defer s.mu.Unlock()
		task, ok := p.Managed.Next(s.Models, func(id string) agent.Actor { return actor(p.Keys[id]) })
		if !ok {
			t.Fatal("no next task")
		}
		if s.save(p) != nil {
			t.Fatal("not committed")
		}
		return task
	}
	for range 3 {
		s.runTask(p, claim())
	}
	w := claim()
	if w.Kind != "write" {
		t.Fatal(w.Kind)
	}
	// Reproduce a crash after the file API and its retry receipt commit but
	// before the agent loop can append the tool result.
	s.mu.Lock()
	req := w.HTTP(s.ctx)
	q := &request{Server: s, r: req, p: p, k: p.Keys[w.Principal], rid: id("req"), method: w.Method, path: strings.TrimPrefix(req.URL.Path, "/v1/"), route: strings.Split(strings.TrimPrefix(req.URL.Path, "/v1/"), "/"), body: w.Body, status: 200, data: M{}, sessionTask: &w}
	q.process()
	s.mu.Unlock()
	if q.status != 200 {
		t.Fatal(q.result)
	}
	cfg := s.Config
	s.Close()
	resumed, e := open(cfg, testProvider())
	if e != nil {
		t.Fatal(e)
	}
	defer resumed.Close()
	if e = resumed.Reconcile(); e != nil {
		t.Fatal(e)
	}
	s = resumed
	p = resumed.projects["one"]
	task := claim()
	if !task.Lookup || task.ID != w.ID {
		t.Fatal("replayed write")
	}
	s.runTask(p, task)
	session := p.Managed.Sessions[sid]
	if !strings.Contains(session.History[2].Content, "succeeded") {
		t.Fatal(session.History)
	}
	// A subsequent action cannot target the new generation without a rebind.
	s.runTask(p, claim())
	s.runTask(p, claim())
	if !strings.Contains(session.History[4].Content, "unknown") {
		t.Fatal("generation change silently bypassed")
	}
	var count int
	if e = s.db.QueryRow("SELECT COUNT(*) FROM retries WHERE project=? AND target=?", "one", session.Box).Scan(&count); e != nil || count != 2 {
		t.Fatal("unexpected duplicate effects", count, e)
	}
}
func TestManagedPermissionsAndLimits(t *testing.T) {
	s, key := freshServer(t)
	s.Models = agent.Providers{"openai": {Client: simulatedModel{}, Models: []string{"fixture"}}}
	a := M{"name": "managed", "model": "fixture", "provider": "openai", "tools": []string{"sandbox_run"}}
	invoke(t, s, key, "POST", "agents", "bad", M{"name": "agent", "model": "fixture", "provider": "openai", "tools": []string{"grant_token"}}, 400)
	token := invoke(t, s, key, "POST", "keys", "k", M{"name": "locked", "scopes": []string{"agents", "read"}}, 200)["key"].(string)
	invoke(t, s, token, "POST", "agents", "n", a, 403)
	aid := invoke(t, s, key, "POST", "agents", "a", a, 201)["id"].(string)
	invoke(t, s, token, "POST", "sessions", "n", M{"agent_id": aid, "message": "go"}, 403)
	invoke(t, s, key, "POST", "sessions", "bad", M{"agent_id": aid, "message": "go", "limits": M{"max_steps": 0}}, 400)
	sid := invoke(t, s, key, "POST", "sessions", "n", M{"agent_id": aid, "message": "go"}, 202)["id"].(string)
	invoke(t, s, token, "GET", "sessions/"+sid+"/events", "", nil, 404)
}
func TestNoHardwareDowngrade(t *testing.T) {
	s, key := freshServer(t)
	invoke(t, s, key, "POST", "sandboxes", "gpu", M{"gpu_count": 1}, 409)
	invoke(t, s, key, "POST", "runs", "gpu", M{"gpu_count": 1, "sync": false, "argv": []string{"true"}}, 409)
	invoke(t, s, key, "POST", "sandboxes", "k8s", M{"backend": "kubernetes"}, 409)
	if len(s.projects["one"].Boxes) != 0 {
		t.Fatal("resources created before qualification")
	}
	cfg := s.Config
	cfg.Dir = t.TempDir()
	cfg.Backend = "kubernetes"
	cfg.Kubernetes = ""
	if v, err := Open(cfg); err == nil {
		v.Close()
		t.Fatal("no operator profile")
	}
}
func TestExclusiveGPUAcrossProjects(t *testing.T) {
	s, _ := freshServer(t)
	uuid := "GPU-01234567-0000-0000-0000-000000000000"
	box := &box{ID: "sb_a", GPU: []string{uuid}}
	s.projects["one"].Boxes[box.ID] = box
	if _, err := s.Bootstrap("two"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"staged", "quarantined", "running", "stopped", "retiring"} {
		box.State = state
		if _, e := s.allocateGPU(1, []string{uuid}); !errors.Is(e, gpu.ErrCapacity) {
			t.Fatal(state, e)
		}
	}
	box.State = "destroyed"
	if ids, e := s.allocateGPU(1, []string{uuid}); e != nil || len(ids) != 1 {
		t.Fatal(e)
	}
	if strings.Contains(string(encode(box.view())), uuid) {
		t.Fatal("device identifier leaked")
	}
}

type fakeClaims struct {
	released bool
	failed   bool
}

func (f *fakeClaims) CheckProject(string, string) error { return nil }
func (f *fakeClaims) Destroy(context.Context, rt.Spec) error {
	if f.failed {
		return errors.New("still attached")
	}
	f.released = true
	return nil
}
func TestKubeClaimRetention(t *testing.T) {
	s, key := freshServer(t)
	s.Backend = "kubernetes"
	s.Images = map[string]string{s.Image: "pinned"}
	claims := &fakeClaims{}
	s.claims = claims
	sb := testBox(t, s, key)
	p := s.projects["one"]
	b := p.Boxes[sb]
	if err := s.pause(p, b, "suspended"); err != nil || claims.released {
		t.Fatal("claim destroyed at suspend", err)
	}
	if err := s.wake(p, b); err != nil {
		t.Fatal(err)
	}
	claims.failed = true
	if err := s.retire(p, b); err == nil || b.State != "quarantined" {
		t.Fatal("unconfirmed PVC cleanup released capacity")
	}
	if _, err := os.Stat(s.root(b)); err != nil {
		t.Fatal("removed journal")
	}
	claims.failed = false
	if err := s.retire(p, b); err != nil || !claims.released {
		t.Fatal(err)
	}
}

type slowProvider struct{ started, release chan struct{} }

func (p *slowProvider) Complete(ctx context.Context, _ inference.Request) (inference.Response, error) {
	close(p.started)
	select {
	case <-ctx.Done():
		return inference.Response{}, ctx.Err()
	case <-p.release:
	}
	return inference.Response{Content: "reply after revocation"}, nil
}
func TestRevokeWhileModelRuns(t *testing.T) {
	s, owner := freshServer(t)
	m := &slowProvider{make(chan struct{}), make(chan struct{})}
	s.Models = agent.Providers{"openai": {Client: m, Models: []string{"fixture"}}}
	key := invoke(t, s, owner, "POST", "keys", "issue", M{"name": "runner", "scopes": []string{"read", "agents"}}, 200)
	token := key["key"].(string)
	a := invoke(t, s, token, "POST", "agents", "a", M{"name": "safe", "provider": "openai", "model": "fixture"}, 201)
	v := invoke(t, s, token, "POST", "sessions", "go", M{"agent_id": a["id"], "message": "test"}, 202)
	p := s.projects["one"]
	task, ok := p.Managed.Next(s.Models, func(k string) agent.Actor { return actor(p.Keys[k]) })
	if !ok {
		t.Fatal("missing model turn")
	}
	finished := make(chan struct{})
	go func() { defer close(finished); s.runTask(p, task) }()
	<-m.started
	invoke(t, s, owner, "DELETE", "keys/"+key["id"].(string), "revoke", nil, 204)
	close(m.release)
	<-finished
	sess := p.Managed.Sessions[v["id"].(string)]
	if sess.State != "terminated" || strings.Contains(string(encode(sess.Events)), "reply after revocation") {
		t.Fatal("late model result accepted")
	}
}
