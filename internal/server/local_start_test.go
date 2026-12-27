package server

import (
	"context"
	"errors"
	"strings"
	"testing"

	rt "boxmyagent/internal/runtime"
)

func TestFreshLocalReadinessPerCreate(t *testing.T) {
	s, token := freshServer(t)
	var checks, starts, other int
	s.engine.check = func(string) error { other++; return nil }
	s.engine.start = func(context.Context, rt.Spec) error { other++; return nil }
	s.engine.prepareLocal = func(id string) (rt.Starter, error) {
		checks++
		return func(ctx context.Context, spec rt.Spec) error {
			starts++
			if spec.ID != id || spec.Backend != "local" || spec.Generation != 1 {
				t.Fatalf("wrong identity: %v", spec)
			}
			return ctx.Err()
		}, nil
	}
	first := testBox(t, s, token)
	second := testBox(t, s, token)
	if first == second || checks != 2 || starts != 2 || other != 0 {
		t.Fatalf("checks %d starts %d extra %d", checks, starts, other)
	}
	invoke(t, s, token, "POST", "sandboxes/"+first+"/reset", "reset", M{}, 202)
	if checks != 2 || other != 1 {
		t.Fatal("reset did not perform normal startup")
	}
	s.engine.prepareLocal = func(string) (rt.Starter, error) { return nil, errors.New("missing runtime") }
	response := invoke(t, s, token, "POST", "sandboxes", "denied", M{"disk_mb": 8}, 503)
	if response["error"].(map[string]any)["code"] != "backend_unavailable" || len(s.projects["one"].Boxes) != 2 {
		t.Fatal("failed check must refuse before creating a reservation")
	}
}

func TestPreparedCacheRequiresLocalDevelopment(t *testing.T) {
	for _, backend := range []string{"", "firecracker", "kubernetes", "docker", "gvisor", "local"} {
		_, err := Open(Config{LocalPythonCache: true, Dev: backend != "local", Backend: backend})
		if err == nil || !strings.Contains(err.Error(), "--local-python-cache") {
			t.Fatal(backend, err)
		}
	}
}
