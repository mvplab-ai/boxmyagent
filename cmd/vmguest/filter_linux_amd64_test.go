package main

import (
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
)

// Never install an irreversible seccomp filter on the main test process.
func TestSocketFilter(t *testing.T) {
	switch os.Getenv("BOXMYAGENT_VM_FILTER_CHILD") {
	case "":
		runFilterChild(t, "install")
	case "install":
		runtime.LockOSThread()
		if _, _, e := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); e != 0 {
			t.Fatal(e)
		}
		if err := restrictSockets(); err != nil {
			t.Fatal(err)
		}
		runFilterChild(t, "inherited")
	case "inherited":
		for _, family := range []int{syscall.AF_UNIX, syscall.AF_INET, afVsock} {
			fd, err := syscall.Socket(family, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
			if err == nil {
				syscall.Close(fd)
			}
			if family == afVsock && err != syscall.EPERM || family != afVsock && err != nil {
				t.Fatalf("socket family %d: %v", family, err)
			}
		}
	default:
		t.Fatal("unexpected socket filter test mode")
	}
}

func runFilterChild(t *testing.T, mode string) {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-test.run=^TestSocketFilter$")
	cmd.Env = []string{"BOXMYAGENT_VM_FILTER_CHILD=" + mode}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
}
