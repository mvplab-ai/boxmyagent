package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	rt "boxmyagent/internal/runtime"
)

// Exercise the two-card test against real admission, output and cleanup.
// Only inventory and execution are fixtures. No physical proof is issued.
func TestGPUPairService(t *testing.T) {
	s, admin := freshServer(t)
	restricted := invoke(t, s, admin, "POST", "keys", "pair-test", M{"name": "limited", "scopes": []string{"read", "exec"}}, 200)["key"].(string)
	ids := []string{"GPU-01234567-0000-0000-0000-000000000000", "GPU-01234567-0000-0000-0000-000000000001"}
	s.Backend, s.GPUProof = "gvisor", "fixture"
	s.Images = map[string]string{s.Image: "sha256:" + strings.Repeat("a", 64)}
	s.engine.devices = func(context.Context, string, string, string) ([]string, error) { return ids, nil }
	var dispatched atomic.Int32
	s.engine.run = func(_ context.Context, spec rt.Spec, c rt.Command, _ io.Reader, out, _ io.Writer) (int, error) {
		if spec.Gateway != "" || spec.Backend != "gvisor" || len(c.Argv) != 8 || c.Argv[5] != strconv.Itoa(len(spec.GPU)) || !strings.Contains(c.Argv[4], "cuLaunchKernel") || strings.Contains(strings.Join(c.Argv, " "), ids[0]) {
			t.Error("unexpected multi-device workload")
			return 1, nil
		}
		dispatched.Add(1)
		tags := []string{}
		for _, id := range spec.GPU {
			tags = append(tags, fmt.Sprintf("%x", sha256.Sum256([]byte(c.Argv[6]+id))))
		}
		return 0, json.NewEncoder(out).Encode([]any{1000, 15000001000, 10, tags})
	}
	api := httptest.NewServer(s)
	defer api.Close()
	path, err := filepath.Abs("../../proof/gpu/multi.py")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-I", "-B", path, "--disposable-project", "one")
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "BOXMYAGENT_URL=" + api.URL, "BOXMYAGENT_API_KEY=" + admin, "BOXMYAGENT_NO_GPU_KEY=" + restricted}
	result, err := cmd.CombinedOutput()
	if err != nil || dispatched.Load() != 6 || strings.Contains(string(result), ids[0]) || strings.Contains(string(result), ids[1]) {
		t.Fatalf("two-card workflow failed: %v (%d authorized dispatches) %s", err, dispatched.Load(), result)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err = s.allocateGPU(2, ids); err != nil {
		t.Fatal("two GPU reservations leaked", err)
	}
}
