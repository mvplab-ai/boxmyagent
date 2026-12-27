package runtime

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFencing(t *testing.T) {
	s := Spec{ID: "sandbox", Backend: "local", Workspace: t.TempDir()}
	f, err := lockWorkspace(s)
	if err != nil {
		t.Fatal(err)
	}
	if Fence(t.Context(), s) == nil {
		t.Fatal("fenced a busy writer")
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := Fence(t.Context(), s); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProviderConformance(t *testing.T) {
	backend := os.Getenv("BOXMYAGENT_TEST_BACKEND")
	if backend == "" {
		t.Skip("select local, docker or gvisor with BOXMYAGENT_TEST_BACKEND on a disposable host")
	}
	s := Spec{ID: "test_" + time.Now().Format("150405000"), Generation: 1, Project: "test", Backend: backend, Image: os.Getenv("BOXMYAGENT_TEST_IMAGE"), Workspace: t.TempDir(), Cache: t.TempDir(), CPU: 1, MemoryMB: 512, DiskMB: 8192}
	if err := Start(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := Fence(t.Context(), s); err != nil {
			t.Error(err)
		}
	}()
	t.Setenv("BOXMYAGENT_SHOULD_BE_ABSENT", "private")
	var out, errs bytes.Buffer
	cmd := Command{ID: "c1", Argv: []string{"sh", "-ec", `
        test "$(id -u)" != 0
        test -z "$BOXMYAGENT_SHOULD_BE_ABSENT"
        ! test -e /var/run/docker.sock
        ! grep -qvE '(^Inter|^ face|^ *lo:)' /proc/net/dev
        test -z "$(ls -A /workspace)"
        echo hello > persisted
        echo cache > /cache/value
        cat
        echo separate >&2
        exit 125
    `}}
	if code, err := Run(t.Context(), s, cmd, strings.NewReader("input"), &out, &errs); err != nil || code != 125 || out.String() != "input" || strings.TrimSpace(errs.String()) != "separate" {
		t.Fatalf("exit=%d err=%v stdout=%q stderr=%q", code, err, out.String(), errs.String())
	}
	for path, want := range map[string]string{filepath.Join(s.Workspace, "persisted"): "hello\n", filepath.Join(s.Cache, "value"): "cache\n"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatal(path, string(got), err)
		}
	}
	out.Reset()
	cmd = Command{ID: "c2", Argv: []string{"sh", "-ec", "test -t 0 && test -t 1 && cat persisted"}, Terminal: true}
	if code, err := Run(t.Context(), s, cmd, nil, &out, nil); err != nil || code != 0 || strings.TrimSpace(out.String()) != "hello" {
		t.Fatalf("pty: %d %v %q", code, err, out.String())
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	cmd = Command{ID: "c3", Argv: []string{"sh", "-c", "(sleep 1; touch late)& wait"}}
	if _, err := Run(ctx, s, cmd, nil, nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("missing cancellation", err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := os.Stat(filepath.Join(s.Workspace, "late")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("writer survived cancellation")
	}
}

// Exercise actual process death. A held flock alone is not enough proof if
// namespace teardown would still let the old workload write a second file.
func TestLocalControllerLoss(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_BACKEND") != "local" {
		t.Skip("requires local Linux development provider")
	}
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), exe, "-test.run", "^TestLocalCrashHelper$")
	child.Env = append(os.Environ(), "BOXMYAGENT_CRASH_WORKSPACE="+root)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	defer child.Process.Kill()
	marker := filepath.Join(root, "started")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("writer did not start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	spec := Spec{ID: "test", Project: "test", Generation: 1, Backend: "local", Workspace: root}
	if err := Fence(t.Context(), spec); err == nil {
		t.Fatal("busy writer accepted")
	}
	if err := child.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = child.Wait()
	deadline = time.Now().Add(5 * time.Second)
	for Fence(t.Context(), spec) != nil {
		if time.Now().After(deadline) {
			t.Fatal("lost controller writer not fenced")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if code, err := Run(t.Context(), spec, Command{ID: "new", Argv: []string{"sh", "-c", "echo new > started"}}, nil, nil, nil); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	time.Sleep(1200 * time.Millisecond)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "new\n" {
		t.Fatal("old writer survived controller death", err, string(data))
	}
}

func TestLocalCrashHelper(t *testing.T) {
	root := os.Getenv("BOXMYAGENT_CRASH_WORKSPACE")
	if root == "" || os.Getenv("BOXMYAGENT_TEST_BACKEND") != "local" {
		t.Skip("subprocess only")
	}
	spec := Spec{ID: "test", Project: "test", Generation: 1, Backend: "local", Workspace: root}
	_, err := Run(t.Context(), spec, Command{ID: "old", Argv: []string{"sh", "-c", "echo starting > started; sleep 1; echo stale > started"}}, nil, nil, os.Stderr)
	t.Fatal("controller should have been interrupted", err)
}
