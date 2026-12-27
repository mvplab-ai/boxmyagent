package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGuestWorkloadPIDs(t *testing.T) {
	for _, s := range []string{"-1", "0", "1", "abc", "2147483648", "7\n" + strconv.Itoa(os.Getpid()), strconv.Itoa(os.Getppid())} {
		if _, err := workloadPIDs([]byte(s)); err == nil {
			t.Fatalf("invalid cgroup members accepted %q", s)
		}
	}
	pids, err := workloadPIDs([]byte("2147483646\n2147483645\n2147483646\n"))
	if err != nil || !slices.Equal(pids, []int{2147483645, 2147483646}) {
		t.Fatalf("invalid member list %v: %v", pids, err)
	}
}

func TestGuestReleaseDeadline(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/cgroup.freeze"
	if err := os.WriteFile(path, []byte("1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/cgroup.events", []byte("frozen 0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, deadline := range []int64{0, time.Now().UnixMilli() - 1, time.Now().UnixMilli(), 4102444800000} {
		if err := releaseBefore(dir, deadline); err == nil {
			t.Fatal("expired or invalid deadline accepted")
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "1" {
			t.Fatalf("unexpected thaw %q: %v", data, err)
		}
	}
	if err := releaseBefore(dir, time.Now().Add(time.Second).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "0" {
		t.Fatalf("missing thaw %q: %v", data, err)
	}
}

// Only use an empty, fresh delegated systemd user scope.
func TestGuestRepeatedCgroup(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_VM_FREEZER") != "1" {
		t.Skip("requires a delegated user cgroup")
	}
	if os.Geteuid() == 0 {
		t.Fatal("run as an unprivileged user")
	}
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	cg, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "0::/")
	if !ok || !filepath.IsLocal(cg) || !strings.HasSuffix(cg, ".scope") {
		t.Fatal("not a v2 user scope")
	}
	path, err := os.MkdirTemp(filepath.Join("/sys/fs/cgroup", cg), "abx-reuse-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Remove(path); err != nil {
			t.Error(err)
		}
	}()
	dir, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	command := func(script string) *exec.Cmd {
		c := exec.Command("/bin/sh", "-ec", script)
		c.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(dir.Fd())}
		return c
	}
	for i := 0; i < 5; i++ {
		if out, err := command("printf ready").Output(); err != nil || string(out) != "ready" {
			t.Fatalf("run %d: %q %v", i, out, err)
		}
		if err := retireTasks(path); err != nil {
			t.Fatal(err)
		}
		c := command("sleep 15 & wait")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() {
				if c.ProcessState == nil {
					_ = c.Process.Kill()
					_ = c.Wait()
				}
			}()
			deadline := time.Now().Add(time.Second)
			for {
				data, err := os.ReadFile(path + "/cgroup.procs")
				if err != nil {
					t.Fatal(err)
				}
				if len(strings.Fields(string(data))) == 2 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("missing descendant")
				}
				time.Sleep(time.Millisecond)
			}
			if err := retireTasks(path); err != nil {
				t.Fatal(err)
			}
			var killed *exec.ExitError
			if err := c.Wait(); !errors.As(err, &killed) || killed.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("descendant group status: %v", err)
			}
			if data, err := os.ReadFile(path + "/cgroup.procs"); err != nil || len(data) > 0 {
				t.Fatalf("leaked workload %q: %v", data, err)
			}
		}()
	}
	if err := command("exit 0").Run(); err != nil {
		t.Fatalf("final job failed after multiple reaps: %v", err)
	}
}
