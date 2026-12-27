package kube

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

func expireProfile(f *fixture) {
	pr := f.p.cfg.Projects[f.s.Project]
	pr.QualifiedUntil = time.Now().Add(-time.Second)
	f.p.cfg.Projects[f.s.Project] = pr
}

// Simulate qualification expiring between admission, staging and dispatch.
// No client bytes may cross during a subsequent import and a refused Exec
// cannot leave a previously clean workspace marked uncertain.
func TestQualificationDuringPlacement(t *testing.T) {
	for _, op := range []string{"upload", "execute"} {
		t.Run(op, func(t *testing.T) {
			f := setup(t)
			f.start(t)
			must(t, os.WriteFile(filepath.Join(f.s.Workspace, "late"), []byte("withheld"), 0600))
			expireProfile(f)
			err := f.p.with(f.s, func(i *instance) error {
				if op == "upload" {
					return i.push(t.Context())
				}
				_, err := i.execute(t.Context(), rt.Command{ID: "denied", Argv: []string{"never"}}, nil, io.Discard, io.Discard)
				return err
			})
			if !errors.Is(err, errUnqualified) || f.starts.Load() != 0 || f.state(t).Dirty {
				t.Fatalf("expired qualification: err=%v starts=%d dirty=%t", err, f.starts.Load(), f.state(t).Dirty)
			}
			if _, err := os.Stat(filepath.Join(f.guest, "late")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("workspace transferred after expiry")
			}
		})
	}
}

func TestQualificationExpiryDoesNotBlockRecoveryPull(t *testing.T) {
	f := setup(t)
	f.start(t)
	f.loseExec.Store(true)
	if _, _, _, err := f.run(t.Context()); err == nil || !f.state(t).Dirty {
		t.Fatal("expected a lost execution reply")
	}
	expireProfile(f)
	// The first recovery probe may arrive while the original command is
	// finishing. A verified busy response must not cause a premature delete.
	f.busyOnce.Store(true)
	f.withoutProof(t, "fence")
	if f.deleted.Load() != 1 || f.state(t).Dirty {
		t.Fatalf("recovery must export once before proof: deleted=%d dirty=%t", f.deleted.Load(), f.state(t).Dirty)
	}
	f.proof(t, "fence", false)
	must(t, f.p.Fence(t.Context(), f.s))
	if f.state(t).Dirty || f.starts.Load() != 1 {
		t.Fatal("lost work or replayed Exec")
	}
}
