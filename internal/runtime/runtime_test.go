package runtime

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectInvalidInput(t *testing.T) {
	for _, cmd := range []Command{
		{ID: "run", Argv: []string{"ls"}, Cwd: "../escape"},
		{ID: "run", Argv: []string{"ls"}, Cwd: "/root"},
		{ID: "run", Argv: []string{"ls\x00"}},
		{ID: "run", Argv: []string{"ls"}, Env: map[string]string{"BAD=PATH": "cmd"}},
		{ID: "../run", Argv: []string{"ls"}},
		{ID: "run"},
	} {
		if cmd.Validate() == nil {
			t.Fatalf("accepted %+v", cmd)
		}
	}
	if Check("unknown") == nil || Check("firecracker") == nil {
		t.Fatal("advertised unverified provider")
	}
	dir := t.TempDir()
	link := filepath.Join(dir, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	s := Spec{ID: "one", Generation: 1, Project: "p", Workspace: link, Backend: "local"}
	if s.validate() == nil {
		t.Fatal("mount followed symlink")
	}
	s.Workspace = dir
	s.Gateway = dir
	if s.validate() == nil {
		t.Fatal("local egress permitted")
	}
	if Fence(context.Background(), Spec{ID: "../other", Backend: "docker"}) == nil {
		t.Fatal("accepted invalid fence target")
	}
}

func TestLocalReadinessIsScopedToOneBoot(t *testing.T) {
	if os.Geteuid() == 0 || os.Getegid() == 0 {
		t.Skip("local startup requires a non-root user")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := Spec{ID: "new", Project: "test", Generation: 1, Backend: "local", Workspace: dir}
	ctx := t.Context()
	start := checkedLocal(s.ID)
	if err := start(ctx, s); err != nil {
		t.Fatal(err)
	}
	if start(ctx, s) == nil {
		t.Fatal("reused readiness result")
	}
	for name, change := range map[string]func(*Spec){
		"cache overlap": func(b *Spec) { b.PythonCache = b.Workspace },
		"identity":      func(b *Spec) { b.ID = "other" },
		"generation":    func(b *Spec) { b.Generation++ },
		"backend":       func(b *Spec) { b.Backend = "docker" },
		"mount":         func(b *Spec) { b.Cache = b.Workspace },
		"network":       func(b *Spec) { b.Gateway = filepath.Dir(dir) },
		"gpu":           func(b *Spec) { b.GPU = []string{"fake"} },
	} {
		invalid := s
		change(&invalid)
		once := checkedLocal(s.ID)
		if once(ctx, invalid) == nil || once(ctx, s) == nil {
			t.Fatal(name)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if checkedLocal(s.ID)(cancelled, s) != context.Canceled {
		t.Fatal("ignored cancellation")
	}
}
