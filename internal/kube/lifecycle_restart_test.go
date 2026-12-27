package kube

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

func TestRecheckQualificationBeforeCreation(t *testing.T) {
	for _, kind := range []string{claims, pods} {
		t.Run(kind, func(t *testing.T) {
			f := setup(t)
			pr := f.pr
			pr.QualifiedUntil = time.Now().Add(-time.Second)
			err := f.p.with(f.s, func(i *instance) error {
				i.Generation, i.Instance, i.Owner, i.Phase = f.s.Generation, f.s.Instance, nonce(), "creating"
				if e := i.persist(); e != nil {
					return e
				}
				// Simulate expiry after the initial project check.
				f.p.cfg.Projects[f.s.Project] = pr
				return i.provision(t.Context(), kind)
			})
			if !errors.Is(err, errUnqualified) {
				t.Fatalf("created resource after qualification expiry: %v", err)
			}
			b := f.state(t)
			f.mu.Lock()
			defer f.mu.Unlock()
			if b.PendingClaim || b.PendingPod || len(f.attempts) != 0 {
				t.Fatal("published an expired creation intent")
			}
		})
	}
}

func TestFenceReplacementAfterRestart(t *testing.T) {
	for _, phase := range []string{"fenced", "destroyed"} {
		t.Run(phase, func(t *testing.T) {
			f := setup(t)
			f.start(t)
			f.withoutProof(t, "fence")
			f.proof(t, "fence", false)
			must(t, f.p.Fence(t.Context(), f.s))
			if phase == "destroyed" {
				f.withoutProof(t, "reclaim")
				f.proof(t, "reclaim", false)
				must(t, f.p.Destroy(t.Context(), f.s))
			}
			before := f.state(t)
			path := filepath.Join(filepath.Dir(f.s.Workspace), "kubernetes.json")
			deletes := f.deleted.Load()
			provider, err := Load(f.cfg)
			must(t, err)
			next := f.s
			next.Generation++
			next.Instance = "inst_replacement"
			if provider.Fence(t.Context(), next) == nil {
				t.Fatal("unbound successor accepted")
			}
			rebind := func(s rt.Spec) error { return provider.FenceReplacement(t.Context(), s, f.s.Generation, f.s.Instance) }
			for _, change := range []func(*binding){
				func(b *binding) { b.Instance = "inst_foreign" },
				func(b *binding) { b.Generation++ },
				func(b *binding) { b.Phase = "ready" },
				func(b *binding) { b.Phase = "unknown" },
				func(b *binding) { b.Dirty = true },
				func(b *binding) { b.PendingPod = true },
				func(b *binding) { b.PendingClaim = true },
				func(b *binding) { b.PodUID = "live" },
				func(b *binding) { b.Request = "pending-challenge" },
			} {
				changed := before
				change(&changed)
				must(t, save(path, changed))
				if rebind(next) == nil || f.state(t) != changed {
					t.Fatal("unrelated or incomplete record changed", changed.Phase)
				}
			}
			must(t, os.Remove(path))
			if rebind(next) == nil {
				t.Fatal("missing evidence treated as retirement")
			}
			must(t, save(path, before))
			future := next
			future.Generation++
			if rebind(future) == nil {
				t.Fatal("skipped generation accepted")
			}
			wake := f.s
			wake.Instance = "inst_wake"
			if provider.Fence(t.Context(), wake) == nil || provider.FenceReplacement(t.Context(), wake, f.s.Generation, "inst_unrelated") == nil {
				t.Fatal("unbound same-generation instance accepted")
			}
			must(t, rebind(next))
			must(t, provider.Fence(t.Context(), next))
			if provider.Fence(t.Context(), f.s) == nil {
				t.Fatal("stale generation accepted")
			}
			after := f.state(t)
			if after.Generation != next.Generation || after.Instance != next.Instance || after.Phase != phase || after.ClaimUID != before.ClaimUID || after.Volume != before.Volume || f.deleted.Load() != deletes {
				t.Fatal("lost or deleted predecessor resources")
			}
			if phase == "fenced" {
				wake.Generation = next.Generation
				must(t, provider.FenceReplacement(t.Context(), wake, next.Generation, next.Instance))
				must(t, provider.Fence(t.Context(), wake))
				if provider.Fence(t.Context(), next) == nil || f.deleted.Load() != deletes {
					t.Fatal("same-generation wake accepted stale identity or removed a resource")
				}
			}
		})
	}
}
