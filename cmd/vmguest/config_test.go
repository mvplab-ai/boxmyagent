package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLiveBoot(t *testing.T) {
	if live, err := liveBoot("quiet root=/dev/vda abx.owner=..."); err != nil || live {
		t.Fatal("live mode must be explicit")
	}
	if live, err := liveBoot("quiet abx.live=1"); err != nil || !live {
		t.Fatal("explicit live mode was ignored")
	}
	for _, line := range []string{"abx.live=", "abx.live=true", "abx.live=1 abx.live=1", "abx.live=1 abx.live=0"} {
		if _, err := liveBoot(line); err == nil {
			t.Errorf("ambiguous boot mode accepted: %s", line)
		}
	}
}

func TestBootIdentity(t *testing.T) {
	owner := strings.Repeat("a4", 32)
	cmd := "console=ttyS0 root=/dev/vda ro abx.owner=" + owner + " panic=1\n"
	if got, err := bootOwner(cmd); err != nil || got != owner {
		t.Fatal("expected exactly the pinned owner")
	}
	for _, invalid := range []string{
		"", "abx.owner=", "abx.owner=" + owner[:63], "abx.owner=" + owner + "0",
		"abx.owner=" + strings.ToUpper(owner), "abx.owner=" + strings.Repeat("z", 64),
		cmd + " abx.owner=" + owner, "other.abx.owner=" + owner,
	} {
		if _, err := bootOwner(invalid); err == nil {
			t.Fatal("accepted absent, malformed or duplicate boot identity")
		}
	}
}

func TestWorkspacePreservesUnexpectedData(t *testing.T) {
	for _, kind := range []string{"empty", "new", "nonempty", "link", "file", "foreign"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			name := filepath.Join(dir, "lost+found")
			var err error
			switch kind {
			case "new", "nonempty":
				err = os.Mkdir(name, 0700)
				if err == nil && kind == "nonempty" {
					err = os.WriteFile(filepath.Join(name, "original"), []byte("data"), 0600)
				}
			case "link":
				err = os.Symlink(t.TempDir(), name)
			case "file":
				err = os.WriteFile(name, []byte("data"), 0600)
			case "foreign":
				err = os.WriteFile(filepath.Join(dir, "source"), []byte("data"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			err = prepareFreshWorkspace(dir)
			entries, readErr := os.ReadDir(dir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if kind == "empty" || kind == "new" {
				if err != nil || len(entries) != 0 {
					t.Fatal("mount point not empty", err)
				}
			} else if err == nil || len(entries) != 1 {
				t.Fatal("unexpected fresh disk data was accepted or removed")
			}
		})
	}
}
