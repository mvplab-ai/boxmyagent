package server

import (
	"context"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

// Keep the public CLI, both SDKs, permissions, SQLite, and cleanup real.
// Only the inventory and provider are simulated. No qualification is written.
func TestGPUServiceClients(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_GPU_CLIENTS") != "1" {
		t.Skip("run make verify-gpu-clients")
	}
	s, admin := freshServer(t)
	restricted := invoke(t, s, admin, "POST", "keys", "client-test", M{
		"name": "cpu-only", "scopes": []string{"read", "exec"},
	}, 200)["key"].(string)
	const device = "GPU-01234567-0000-0000-0000-000000000000"
	image := "sha256:" + strings.Repeat("a", 64)
	s.Backend, s.GPUProof = "gvisor", "fixture"
	s.Images = map[string]string{s.Image: image}
	s.engine.devices = func(_ context.Context, proof, pinned, backend string) ([]string, error) {
		if proof != "fixture" || pinned != image || backend != "gvisor" {
			t.Error("inventory requested for an unapproved runtime")
			return nil, nil
		}
		return []string{device}, nil
	}
	var commands, booted, retired atomic.Int32
	check := func(spec rt.Spec) {
		if spec.Backend != "gvisor" || len(spec.GPU) != 1 || spec.GPU[0] != device || spec.Image != image || spec.Gateway != "" {
			t.Error("provider received a different allocation")
		}
	}
	s.engine.start = func(_ context.Context, spec rt.Spec) error { check(spec); booted.Add(1); return nil }
	s.engine.fence = func(_ context.Context, spec rt.Spec) error { check(spec); retired.Add(1); return nil }
	s.engine.run = func(_ context.Context, spec rt.Spec, c rt.Command, _ io.Reader, out, _ io.Writer) (int, error) {
		check(spec)
		commands.Add(1)
		if len(c.Argv) != 5 || !strings.Contains(c.Argv[4], "cuLaunchKernel") || strings.Contains(c.Argv[4], device) {
			t.Error("expected the bounded witness without a host device ID")
			return 1, nil
		}
		_, err := io.WriteString(out, "boxmyagent-cuda-128-ok\n")
		return 0, err
	}
	ts := httptest.NewServer(s)
	defer ts.Close()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-I", "-B", filepath.Join(root, "proof/gpu/service.py"), "--disposable-project", "one")
	cmd.Env = []string{"PATH=" + filepath.Join(root, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"), "BOXMYAGENT_URL=" + ts.URL, "BOXMYAGENT_API_KEY=" + admin, "BOXMYAGENT_NO_GPU_KEY=" + restricted}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("controller client test: %v %s", err, output)
	}
	if commands.Load() != 1 || booted.Load() != 1 || retired.Load() != 1 {
		t.Fatal("expected one boot, one authorized dispatch and one fence")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err = s.allocateGPU(1, []string{device}); err != nil {
		t.Fatal("GPU still reserved after cleanup", err)
	}
}
