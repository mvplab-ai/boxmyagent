package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

// Signal when the status request is waiting, without asserting scheduler latency.
type observingContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (ctx *observingContext) Done() <-chan struct{} {
	ctx.once.Do(func() { close(ctx.waiting) })
	return ctx.Context.Done()
}

func observeStatus(t *testing.T, s *Server, token, path string, ctx context.Context) <-chan *httptest.ResponseRecorder {
	t.Helper()
	obs := &observingContext{Context: ctx, waiting: make(chan struct{})}
	r := httptest.NewRequest("GET", "/v1/"+path, nil).WithContext(obs)
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-Boxmyagent-Wait-Ms", "200")
	responses := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		responses <- w
	}()
	select {
	case <-obs.waiting:
	case <-responses:
		t.Fatal("status returned before the requested wait")
	case <-time.After(2 * time.Second):
		t.Fatal("wait failed to start")
	}
	return responses
}

func waitFixture(t *testing.T) (*Server, string, M, func()) {
	t.Helper()
	s, key := freshServer(t)
	ready, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unblock)
	s.mu.Lock()
	s.engine.run = func(ctx context.Context, _ rt.Spec, _ rt.Command, _ io.Reader, stdout, _ io.Writer) (int, error) {
		close(ready)
		select {
		case <-release:
			_, err := io.WriteString(stdout, "completed")
			return 0, err
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
	s.mu.Unlock()
	run := invoke(t, s, key, "POST", "runs", id("r"), M{"argv": []string{"true"}, "disk_mb": 16, "sync": false}, 202)
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Fatal("guest did not start")
	}
	return s, key, run, unblock
}

func TestWaitSeesDurableCompletionAndCleanup(t *testing.T) {
	s, key, run, complete := waitFixture(t)
	cmd := "commands/" + str(run, "command_id")
	path := "runs/" + str(run, "run_id")
	c := observeStatus(t, s, key, cmd, context.Background())
	r := observeStatus(t, s, key, path, context.Background())
	if m := invoke(t, s, key, "GET", cmd, "", nil, 200); m["state"] != "running" {
		t.Fatal(m)
	}
	complete()
	for _, reply := range []<-chan *httptest.ResponseRecorder{c, r} {
		w := <-reply
		var result M
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result["state"] != "succeeded" || result["cleanup_status"] != "removed" || result["exit_code"] != float64(0) {
			t.Fatalf("unexpected result %d %s", w.Code, w.Body)
		}
	}
	invoke(t, s, key, "GET", path, "", nil, 200, "X-Boxmyagent-Wait-Ms", "0")
}

func TestWaitCancellationAndRevocation(t *testing.T) {
	s, token, run, complete := waitFixture(t)
	cmd := "commands/" + str(run, "command_id")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := observeStatus(t, s, token, cmd, ctx)
	cancel()
	<-client
	if m := invoke(t, s, token, "GET", cmd, "", nil, 200); m["state"] != "running" {
		t.Fatal("disconnect must not cancel the job")
	}
	s.mu.Lock()
	p := s.projects["one"]
	grant := &key{Scopes: []string{"read"}, Boxes: []string{str(run, "sandbox_id")}}
	reader := p.issue(grant)
	s.mu.Unlock()
	read := observeStatus(t, s, reader, cmd, context.Background())
	s.mu.Lock()
	grant.Revoked = true
	s.mu.Unlock()
	complete()
	if w := <-read; w.Code != 401 {
		t.Fatalf("revoked reader got %d", w.Code)
	}
}

func TestWaitBoundAndIncompleteState(t *testing.T) {
	s, key, run, _ := waitFixture(t)
	cmd := "commands/" + str(run, "command_id")
	for _, value := range []string{"-1", "201", "abc"} {
		invoke(t, s, key, "GET", cmd, "", nil, 400, "X-Boxmyagent-Wait-Ms", value)
	}
	if m := invoke(t, s, key, "GET", cmd, "", nil, 200, "X-Boxmyagent-Wait-Ms", "1"); m["state"] != "running" {
		t.Fatal(m)
	}
	upload := invoke(t, s, key, "POST", "runs", id("r"), M{"argv": []string{"true"}, "disk_mb": 16, "manifest": []any{}}, 202)
	if m := invoke(t, s, key, "GET", "runs/"+str(upload, "run_id"), "", nil, 200, "X-Boxmyagent-Wait-Ms", "200"); m["state"] != "needs_sync" {
		t.Fatal(m)
	}
}
