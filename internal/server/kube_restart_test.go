package server

import (
	"context"
	"errors"
	"os"
	"testing"

	rt "boxmyagent/internal/runtime"
)

type retiredClaims struct {
	fakeClaims
	previous  rt.Spec
	rotations int
}

func (r *retiredClaims) FenceReplacement(_ context.Context, next rt.Spec, generation int, instance string) error {
	if generation != r.previous.Generation || instance != r.previous.Instance || next.ID != r.previous.ID || next.Project != r.previous.Project {
		return errors.New("lost previous writer identity")
	}
	r.rotations++
	return nil
}

func TestReconcileKubernetesBootWindows(t *testing.T) {
	for _, window := range []string{"generation", "instance", "wake"} {
		t.Run(window, func(t *testing.T) {
			s, key := freshServer(t)
			s.Backend = "kubernetes"
			s.Images = map[string]string{s.Image: "pinned"}
			s.claims = &fakeClaims{}
			id := testBox(t, s, key)
			p := s.projects["one"]
			b := p.Boxes[id]
			claims := &retiredClaims{previous: s.spec(p, b)}
			if err := s.fence(p, b); err != nil {
				t.Fatal(err)
			}
			b.State = "recovering"
			if window != "wake" {
				b.Generation++
			} else {
				b.State = "waking"
			}
			if err := s.save(p); err != nil {
				t.Fatal(err)
			}
			if window != "generation" {
				// boot saves the new instance before reaching the provider.
				s.engine.start = func(context.Context, rt.Spec) error { return errors.New("interrupted") }
				if err := s.boot(p, b); err == nil {
					t.Fatal("expected interrupted boot")
				}
			}
			cfg := s.Config
			s.Close()
			engine := testProvider()
			engine.fence = func(context.Context, rt.Spec) error { return errors.New("new instance has no journal") }
			restarted, err := open(cfg, engine)
			if err != nil {
				t.Fatal(err)
			}
			defer restarted.Close()
			restarted.claims = claims
			if err = restarted.Reconcile(); err != nil {
				t.Fatal(err)
			}
			got := restarted.projects["one"].Boxes[id]
			if claims.rotations != 1 || got.State != "running" {
				t.Fatal("replacement was stranded", got.State, claims.rotations)
			}
		})
	}
}

func TestReconcilePostProofRemoval(t *testing.T) {
	for _, proved := range []bool{true, false} {
		s, key := freshServer(t)
		s.Backend = "kubernetes"
		s.Images = map[string]string{s.Image: "pinned"}
		s.claims = &fakeClaims{}
		id := testBox(t, s, key)
		p := s.projects["one"]
		b := p.Boxes[id]
		finished := now()
		p.Jobs["cmd_automatic"] = &job{ID: "cmd_automatic", Box: id, Auto: true, Finished: &finished, Cleanup: "pending"}
		if proved {
			// retire removes the journal, then the caller normally saves the
			// destroyed state. Close at the boundary between those steps.
			if err := s.retire(p, b); err != nil {
				t.Fatal(err)
			}
		} else {
			b.State = "retiring"
			if err := s.save(p); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(s.dir(id)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := os.Stat(s.dir(id)); !os.IsNotExist(err) {
			t.Fatal("expected local directory removed before restart")
		}
		cfg := s.Config
		s.Close()
		engine := testProvider()
		calls := 0
		engine.fence = func(context.Context, rt.Spec) error { calls++; return errors.New("missing journal") }
		restarted, err := open(cfg, engine)
		if err != nil {
			t.Fatal(err)
		}
		defer restarted.Close()
		restarted.claims = &fakeClaims{failed: true}
		if err = restarted.Reconcile(); err != nil {
			t.Fatal(err)
		}
		got := restarted.projects["one"].Boxes[id]
		cleanup := restarted.projects["one"].Jobs["cmd_automatic"].Cleanup
		if proved && (calls != 0 || got.State != "destroyed" || cleanup != "removed") {
			t.Fatal("replayed remote cleanup after proof", got.State, calls)
		}
		if !proved && (calls == 0 || got.State != "quarantined" || cleanup == "removed") {
			t.Fatal("missing directory became proof", got.State, calls)
		}
	}
}
