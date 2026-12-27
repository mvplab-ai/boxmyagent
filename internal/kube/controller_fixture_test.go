package kube

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The process runs one fixed test, with a private directory and no inherited
// credentials. It never interprets user arguments or shell fragments. This
// proves controller integration, not guest or Kubernetes isolation.
func TestPhase6GuestProcess(t *testing.T) {
	if os.Getenv("BOXMYAGENT_KUBE_TEST_CHILD") != "1" {
		return
	}
	b, err := os.ReadFile("input")
	if err != nil || string(b) != "shipping" {
		os.Exit(125)
	}
	report := []byte(`<testsuite failures="1"><testcase name="` + string(b) + `"><failure/></testcase></testsuite>`)
	if os.WriteFile("result.xml", report, 0644) != nil {
		os.Exit(125)
	}
	fmt.Fprint(os.Stdout, "fixture completed")
	fmt.Fprint(os.Stderr, "one failure")
	os.Exit(17)
}

func (f *fixture) process(ctx context.Context, write func(packet)) {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestPhase6GuestProcess$")
	cmd.Env = []string{"BOXMYAGENT_KUBE_TEST_CHILD=1"}
	cmd.Dir = f.guest
	var out, diag bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &diag
	_ = cmd.Run()
	if cmd.ProcessState == nil || f.loseExec.Load() {
		return
	}
	write(packet{Kind: "stdout", Data: out.Bytes()})
	write(packet{Kind: "stderr", Data: diag.Bytes()})
	write(packet{Kind: "exit", Exit: cmd.ProcessState.ExitCode()})
}

// ControllerFixture is visible only to the external kube_test package.
func ControllerFixture(t *testing.T, failPull bool) (path, image string, counts func() (int, int, int)) {
	t.Helper()
	f := setup(t)
	f.controllerFixture = true
	f.loseExec.Store(failPull)
	f.failExport.Store(failPull)
	// An independent test observer confirms only objects actually deleted by
	// this fixture. No controller or deployment code can issue these proofs.
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				paths, _ := filepath.Glob(filepath.Join(f.p.cfg.FenceDir, "*.request.json"))
				for _, file := range paths {
					proof := strings.TrimSuffix(file, ".request.json") + ".proof.json"
					if _, e := os.Stat(proof); e == nil {
						continue
					}
					var v Evidence
					if jsonFile(file, &v) != nil || v.Generation != 1 || v.Namespace != f.pr.Namespace || v.Volume != "fixture-pv" || v.ClaimUID != claims+"-uid-1" {
						continue
					}
					if f.deleted.Load() >= 1 && v.PodUID == pods+"-uid-1" {
						v.Stopped = true
						v.Detached = true
					} else if f.deleted.Load() == 2 && v.PodUID == "" {
						v.Reclaimed = true
						v.Detached = true
					} else {
						continue
					}
					if save(proof, v) != nil {
						return
					}
				}
			}
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	return f.cfg, f.s.Image, func() (int, int, int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		return int(f.starts.Load()), int(f.deleted.Load()), len(f.objects)
	}
}
