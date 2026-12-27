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
