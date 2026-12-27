//go:build cgo

package kube_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"boxmyagent/internal/kube"
	"boxmyagent/internal/server"
)

type object = map[string]any
type controller struct {
	t          *testing.T
	url, token string
	client     *http.Client
}

func (a controller) call(method, path, key string, body any, want int) object {
	a.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req, e := http.NewRequestWithContext(a.t.Context(), method, a.url+"/v1/"+path, bytes.NewReader(b))
	if e != nil {
		a.t.Fatal(e)
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	req.Header.Set("Idempotency-Key", key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := a.client.Do(req)
	if e != nil {
		a.t.Fatal(e)
	}
	defer resp.Body.Close()
	raw, e := io.ReadAll(resp.Body)
	if e != nil || resp.StatusCode != want {
		a.t.Fatalf("%s %s returned %d, expected %d: %.300s", method, path, resp.StatusCode, want, raw)
	}
	if resp.Header.Get("Content-Type") == "application/octet-stream" {
		return object{"bytes": string(raw)}
	}
	var result object
	if e = json.Unmarshal(raw, &result); e != nil {
		a.t.Fatal(e)
	}
	return result
}
func (a controller) get(path string) object { return a.call("GET", path, "", nil, 200) }
func (a controller) wait(path string) object {
	a.t.Helper()
	for deadline := time.Now().Add(12 * time.Second); time.Now().Before(deadline); time.Sleep(15 * time.Millisecond) {
		v := a.get(path)
		if v["finished_at"] != nil {
			return v
		}
	}
	a.t.Fatal("run deadline exceeded")
	return nil
}

func TestKubernetesController(t *testing.T) {
	for _, scenario := range []string{"named", "one_shot", "lost_exit_and_pull"} {
		t.Run(scenario, func(t *testing.T) {
			lost := scenario == "lost_exit_and_pull"
			kubePath, image, counts := kube.ControllerFixture(t, lost)
			cfg := server.Config{Dir: filepath.Join(t.TempDir(), "data"), Backend: "kubernetes", Kubernetes: kubePath, Master: make([]byte, 32), Images: map[string]string{"python-tests": image}}
			var s *server.Server
			var httpd *httptest.Server
			open := func() {
				var err error
				s, err = server.Open(cfg)
				if err != nil {
					t.Fatal(err)
				}
				if err = s.Reconcile(); err != nil {
					t.Fatal(err)
				}
				httpd = httptest.NewTLSServer(s)
			}
			closeCurrent := func() { httpd.Close(); s.Close() }
			open()
			defer closeCurrent()
			root, err := s.Bootstrap("demo")
			if err != nil {
				t.Fatal(err)
			}
			other, err := s.Bootstrap("other")
			if err != nil {
				t.Fatal(err)
			}
			api := controller{t, httpd.URL, root, httpd.Client()}
			denied := controller{t, httpd.URL, other, httpd.Client()}
			if denied.get("health")["ok"] != false || api.get("health")["ok"] != true {
				t.Fatal("incorrect project qualification")
			}
			binding, ok := api.get("health")["kubernetes"].(object)
			if !ok || binding["image"] != image || binding["namespace"] == "" || len(fmt.Sprint(binding["cluster"])) != 64 {
				t.Fatal("missing admin binding")
			}
			if denied.get("health")["kubernetes"] != nil {
				t.Fatal("identity leaked to another project")
			}
			reader := api.call("POST", "keys", "reader", object{"name": "reader", "scopes": []string{"read"}}, 200)
			restricted := controller{t, httpd.URL, reader["key"].(string), httpd.Client()}
			if restricted.get("health")["kubernetes"] != nil {
				t.Fatal("identity leaked to a non-administrator")
			}
			denied.call("POST", "sandboxes", "denied", object{"disk_mb": 1024}, 409)
			if _, _, resources := counts(); resources != 0 {
				t.Fatal("unqualified creation reached API")
			}
			input := []byte("shipping")
			manifest := []object{{"path": "input", "type": "file", "mode": 0644, "size": len(input), "hash": fmt.Sprintf("%x", sha256.Sum256(input))}}
			request := object{"disk_mb": 1024, "argv": []string{"test-fixture"}, "collect": []string{"result.xml"}, "manifest": manifest, "exact": true}
			if scenario != "one_shot" {
				created := api.call("POST", "sandboxes", "new", object{"disk_mb": 1024, "name": "checkout"}, 202)
				if api.get("operations/" + created["operation_id"].(string))["state"] != "succeeded" {
					t.Fatal("create failed")
				}
				request["sandbox_id"] = created["id"]
				path := "sandboxes/" + created["id"].(string)
				ids, ok := api.get(path)["kubernetes"].(object)
				if !ok || ids["pod_uid"] == nil || ids["claim_uid"] == nil {
					t.Fatal("lost UID evidence")
				}
				if restricted.get(path)["kubernetes"] != nil {
					t.Fatal("private resource identifiers exposed")
				}
			}
			run := api.call("POST", "runs", "same", request, 202)
			if run["state"] != "needs_sync" {
				t.Fatal(run)
			}
			box := "sandboxes/" + run["sandbox_id"].(string)
			rid := run["run_id"].(string)
			cmd := run["command_id"].(string)
			plan := api.call("POST", box+"/sync/plan", "", object{"run_id": rid, "manifest": manifest, "exact": true, "client_id": "fixture"}, 200)
			api.call("POST", box+"/sync/apply", "apply", object{"sync_id": plan["sync_id"], "run_id": rid, "files": map[string][]byte{"input": input}}, 200)
			result := api.wait("runs/" + rid)
			if api.call("POST", "runs", "same", request, 202)["run_id"] != rid {
				t.Fatal("lost original run ID")
			}
			if lost {
				if result["state"] != "interrupted" || result["outcome"] != "unknown" || result["retry_safe"] != false || api.get(box)["state"] != "quarantined" {
					t.Fatal(result)
				}
				api.call("POST", box+"/commands", "blocked", object{"argv": []string{"test-fixture"}}, 409)
				if starts, deletes, resources := counts(); starts != 1 || deletes != 1 || resources != 1 {
					t.Fatal("uncertain command replayed or claim lost")
				}
				return
			}
			if result["state"] != "failed" || result["exit_code"] != float64(17) || result["artifact_status"] != "saved" {
				t.Fatal(result)
			}
			if scenario == "named" {
				operation := api.call("DELETE", box, "remove", nil, 202)
				if api.get("operations/" + operation["operation_id"].(string))["state"] != "succeeded" {
					t.Fatal("delete failed")
				}
			} else if result["cleanup_status"] != "removed" {
				t.Fatal("one-shot not cleaned")
			}
			if starts, deletes, resources := counts(); starts != 1 || deletes != 2 || resources != 0 {
				t.Fatal("duplicate start or leaked resource")
			}
			if _, e := os.Stat(filepath.Join(cfg.Dir, "boxes", run["sandbox_id"].(string))); !os.IsNotExist(e) {
				t.Fatal("local mirror still present")
			}
			closeCurrent()
			open()
			api.url = httpd.URL
			api.client = httpd.Client()
			denied.url = httpd.URL
			denied.client = httpd.Client()
			entries := api.get("runs/" + rid + "/artifacts")["items"].([]any)
			if len(entries) != 1 {
				t.Fatal("missing saved report")
			}
			item := entries[0].(object)
			path := "runs/" + rid + "/artifacts/" + item["id"].(string)
			content := api.get(path)["bytes"].(string)
			if item["hash"] != fmt.Sprintf("%x", sha256.Sum256([]byte(content))) || !strings.Contains(content, `name="shipping"`) {
				t.Fatal("wrong report")
			}
			denied.call("GET", path, "", nil, 404)
			output, _ := json.Marshal(api.get("commands/" + cmd + "/output"))
			if !bytes.Contains(output, []byte("fixture completed")) || !bytes.Contains(output, []byte("one failure")) {
				t.Fatal("missing process output")
			}
			if api.call("POST", "runs", "same", request, 202)["command_id"] != cmd {
				t.Fatal("retry after restart changed command")
			}
		})
	}
}
