package server

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"boxmyagent/internal/microvm"
	rt "boxmyagent/internal/runtime"
)

func TestFirecrackerRequiresOfflineOperatorConfig(t *testing.T) {
	for name, change := range map[string]func(*Config){
		"missing_dev":    func(c *Config) { c.Dev = false },
		"missing_socket": func(c *Config) { c.FirecrackerSocket = "" },
		"gpu":            func(c *Config) { c.GPUProof = "proof" },
		"kubernetes":     func(c *Config) { c.Kubernetes = "config" },
		"egress":         func(c *Config) { c.Egress = true },
		"extra_image":    func(c *Config) { c.Images["other"] = c.Images[c.Image] },
	} {
		t.Run(name, func(t *testing.T) {
			c := Config{Backend: "firecracker", FirecrackerSocket: "/nonexistent/control.sock",
				Dev: true, Image: "python-tests", Images: map[string]string{"python-tests": "sha256:" + strings.Repeat("a", 64)}}
			change(&c)
			if _, err := Open(c); err == nil || !strings.Contains(err.Error(), "requires explicit offline qualification") {
				t.Fatalf("expected refusal before contacting any supervisor, got %v", err)
			}
		})
	}
	if _, err := Open(Config{Backend: "local", Dev: true, FirecrackerSocket: "/nonexistent/control.sock"}); err == nil ||
		!strings.Contains(err.Error(), "requires --backend firecracker") {
		t.Fatalf("unexpected fallback to local runtime: %v", err)
	}
}

func TestFirecrackerInterruptedRetirement(t *testing.T) {
	for _, tc := range []struct {
		name          string
		auto, offline bool
	}{{"named", false, false}, {"temporary", true, false}, {"named_outage", false, true}, {"temporary_outage", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			s, key := freshServer(t)
			s.Backend = "firecracker"
			s.Images = map[string]string{s.Image: "sha256:" + strings.Repeat("a", 64)}
			var offline atomic.Bool
			offline.Store(tc.offline)
			var attempts atomic.Int32
			s.engine.run = func(_ context.Context, spec rt.Spec, _ rt.Command, _ io.Reader, _, _ io.Writer) (int, error) {
				attempts.Add(1)
				if err := os.WriteFile(filepath.Join(filepath.Dir(spec.Workspace), "microvm.pending"), []byte(spec.Instance), 0600); err != nil {
					t.Error(err)
				}
				return -1, errors.New("lost reply")
			}
			s.engine.fence = func(context.Context, rt.Spec) error {
				if offline.Load() {
					return errors.New("supervisor unreachable")
				}
				return microvm.ErrFencedDirty
			}
			cmd := M{"argv": []string{"write"}, "sync": false, "keep": !tc.auto, "disk_mb": 128}
			run := invoke(t, s, key, "POST", "runs", "create", cmd, 202)
			sb := run["sandbox_id"].(string)
			path := "sandboxes/" + sb
			done := await(t, s, key, run["command_id"].(string), "interrupted")
			if done["outcome"] != "unknown" || done["retry_safe"] != false {
				t.Fatal("unconfirmed execution replayable", done)
			}
			if tc.offline || !tc.auto {
				if invoke(t, s, key, "GET", path, "", nil, 200)["state"] != "quarantined" {
					t.Fatal("stale mirror available")
				}
				if _, err := os.Stat(s.dir(sb, "microvm.pending")); err != nil {
					t.Fatal("lost pending marker")
				}
				invoke(t, s, key, "POST", path+"/start", "restart", M{}, 409)
				invoke(t, s, key, "POST", path+"/commands", "repeat", M{"argv": []string{"true"}}, 409)
				if tc.offline {
					if !tc.auto {
						result := invoke(t, s, key, "DELETE", path, "offline-delete", nil, 202, "If-Match", `"1"`)
						op := invoke(t, s, key, "GET", "operations/"+result["operation_id"].(string), "", nil, 200)
						if op["state"] != "failed" {
							t.Fatal("claimed success without a physical fence", op)
						}
					}
					s.tick()
					if _, err := os.Stat(s.dir(sb, "microvm.pending")); err != nil {
						t.Fatal("retired without acknowledgment")
					}
					offline.Store(false)
				}
			}
			if tc.auto {
				s.tick()
				status := invoke(t, s, key, "GET", "runs/"+run["run_id"].(string), "", nil, 200)
				if status["cleanup_status"] != "removed" {
					t.Fatal("one-shot slot leaked", status)
				}
			} else {
				reader := invoke(t, s, key, "POST", "keys", "reader", M{"scopes": []string{"read"}, "name": "reader"}, 200)
				invoke(t, s, reader["key"].(string), "DELETE", path, "forbidden-delete", nil, 403, "If-Match", `"1"`)
				invoke(t, s, key, "DELETE", path, "wrong-generation", nil, 412, "If-Match", `"2"`)
				result := invoke(t, s, key, "DELETE", path, "delete", nil, 202, "If-Match", `"1"`)
				op := invoke(t, s, key, "GET", "operations/"+result["operation_id"].(string), "", nil, 200)
				if op["state"] != "succeeded" {
					t.Fatal("deletion failed", op)
				}
			}
			if _, err := os.Stat(s.dir(sb)); !os.IsNotExist(err) {
				t.Fatal("workspace leaked", err)
			}
			if attempts.Load() != 1 {
				t.Fatal("dispatched another command")
			}
		})
	}
}
