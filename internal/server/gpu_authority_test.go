package server

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	rt "boxmyagent/internal/runtime"
)

// Seed an existing reservation behind the test provider. These tests exercise
// controller admission and revalidation without claiming physical GPU access.
func gpuGrantFixture(t *testing.T) (*Server, *box, string, string, string) {
	t.Helper()
	s, owner := freshServer(t)
	s.Backend = "gvisor"
	s.Images = map[string]string{s.Image: "sha256:" + strings.Repeat("a", 64)}
	sb := testBox(t, s, owner)
	b := s.projects["one"].Boxes[sb]
	b.GPU = []string{"GPU-01234567-0000-0000-0000-000000000000"}
	grant := func(name string, extra ...string) string {
		scopes := append([]string{"read", "exec", "export", "terminal", "stop", "destroy", "upload", "files"}, extra...)
		key := invoke(t, s, owner, "POST", "keys", name, M{"name": name, "sandbox_ids": []string{sb}, "scopes": scopes}, 200)
		return key["key"].(string)
	}
	return s, b, owner, grant("cpu"), grant("compute", "gpu")
}

func TestGPUGrantBeforeDispatchOrWake(t *testing.T) {
	for _, tc := range []struct{ state, action string }{
		{"running", "command"}, {"running", "run"}, {"running", "terminal"},
		{"suspended", "command"}, {"suspended", "run"}, {"suspended", "terminal"},
		{"suspended", "files"}, {"suspended", "sync"}, {"suspended", "resume"},
		{"running", "reset"}, {"stopped", "start"},
	} {
		t.Run(tc.state+"/"+tc.action, func(t *testing.T) {
			s, b, _, cpu, _ := gpuGrantFixture(t)
			path := "sandboxes/" + b.ID
			if tc.state != "running" {
				if err := s.pause(s.projects["one"], b, tc.state); err != nil {
					t.Fatal(err)
				}
			}
			state, instance, generation := b.State, b.Instance, b.Generation
			cmd := M{"argv": []string{"true"}}
			switch tc.action {
			case "command":
				invoke(t, s, cpu, "POST", path+"/commands", "cmd", cmd, 403)
			case "run":
				cmd["sandbox_id"], cmd["sync"] = b.ID, false
				invoke(t, s, cpu, "POST", "runs", "run", cmd, 403)
			case "terminal":
				invoke(t, s, cpu, "GET", path+"/terminal", "", nil, 403, "Connection", "Upgrade", "Upgrade", "websocket")
			case "files":
				invoke(t, s, cpu, "PUT", path+"/files?path=input", "put", M{}, 403)
			case "sync":
				invoke(t, s, cpu, "POST", path+"/sync/plan", "", M{"manifest": []M{}}, 403)
			default:
				invoke(t, s, cpu, "POST", path+"/"+tc.action, "operation", M{}, 403)
			}
			if b.State != state || b.Instance != instance || b.Generation != generation || b.Owner != "" || len(s.projects["one"].Jobs) != 0 {
				t.Fatal("denied admission changed a reservation or admitted a job")
			}
		})
	}
}

func TestGPUGrantIndependentReadAndCleanup(t *testing.T) {
	s, b, _, cpu, compute := gpuGrantFixture(t)
	path := "sandboxes/" + b.ID
	invoke(t, s, cpu, "POST", path+"/suspend", "suspend", M{}, 202)
	cmd := invoke(t, s, compute, "POST", path+"/commands", "cmd", M{"argv": []string{"block"}}, 202)["id"].(string)
	await(t, s, cpu, cmd, "running")
	invoke(t, s, cpu, "GET", "commands/"+cmd+"/output", "", nil, 200)
	invoke(t, s, cpu, "POST", "commands/"+cmd+"/stdin", "", M{"close": true}, 403)
	invoke(t, s, compute, "POST", "commands/"+cmd+"/stdin", "", M{"close": true}, 204)
	invoke(t, s, cpu, "POST", "commands/"+cmd+"/signal", "signal", M{"signal": "terminate"}, 202)
	await(t, s, cpu, cmd, "cancelled")
	invoke(t, s, cpu, "DELETE", path, "delete", nil, 202)
	if b.State != "destroyed" {
		t.Fatal("cleanup blocked")
	}
}

func TestGPUGrantRecheckedAfterTerminalAdmission(t *testing.T) {
	for _, change := range []string{"scope", "revoke"} {
		t.Run(change, func(t *testing.T) {
			s, b, owner, _, compute := gpuGrantFixture(t)
			p := s.projects["one"]
			req := httptest.NewRequest("GET", "/v1/sandboxes/"+b.ID+"/terminal", nil)
			req.Header.Set("Authorization", "Bearer "+compute)
			q := &request{Server: s, r: req, method: "GET", route: []string{"sandboxes", b.ID, "terminal"}, data: M{}}
			q.auth()
			q.submit(b, false, true) // Terminal dispatch waits for the upgrade.
			j := p.Jobs[b.Owner]
			if !s.authorized(p, b, j) {
				t.Fatal("valid GPU key refused")
			}
			if change == "scope" {
				q.k.Scopes = []string{"exec", "terminal", "export"}
			} else {
				invoke(t, s, owner, "DELETE", "keys/"+q.k.ID, "revoke", nil, 204)
			}
			ran := false
			s.engine.run = func(context.Context, rt.Spec, rt.Command, io.Reader, io.Writer, io.Writer) (int, error) {
				ran = true
				return 0, nil
			}
			s.execute(p, b, j)
			if ran || j.Dispatch != "not_started" || j.Reason != "access_revoked" || b.Owner != "" {
				t.Fatal("lost GPU authorization was not enforced at dispatch")
			}
		})
	}
}

func TestGPUCountOnlyPositiveOnNewSandboxes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		count any
	}{
		{"zero", 0}, {"negative", -1}, {"fraction", 1.5}, {"null", nil}, {"string", "1"}, {"bool", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, owner := freshServer(t)
			sb := testBox(t, s, owner)
			invoke(t, s, owner, "POST", "sandboxes", "new", M{"gpu_count": tc.count}, 400)
			input := M{"argv": []string{"true"}, "sync": false, "gpu_count": tc.count}
			invoke(t, s, owner, "POST", "runs", "fresh", input, 400)
			input["sandbox_id"] = sb
			invoke(t, s, owner, "POST", "runs", "existing", input, 400)
			invoke(t, s, owner, "POST", "sandboxes/"+sb+"/commands", "cmd", input, 400)
			p := s.projects["one"]
			if len(p.Boxes) != 1 || len(p.Jobs) != 0 || p.Boxes[sb].Owner != "" {
				t.Fatal("invalid GPU count admitted work")
			}
		})
	}
}
