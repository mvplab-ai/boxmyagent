package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Exercise authentication, request routing, durable admission, real files and
// operation polling together. freshServer substitutes the runtime only.
type workspaceAPI struct {
	t      *testing.T
	s      *Server
	token  string
	serial int
}

func workspaceFixture(t *testing.T) *workspaceAPI {
	s, k := freshServer(t)
	return &workspaceAPI{t: t, s: s, token: k}
}

func (a *workspaceAPI) call(method, path string, input any, want int) M {
	a.t.Helper()
	var body []byte
	switch data := input.(type) {
	case nil:
	case string:
		body = []byte(data)
	default:
		var err error
		body, err = json.Marshal(data)
		if err != nil {
			a.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "https://controller.invalid/v1/"+path, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.token)
	a.serial++
	req.Header.Set("Idempotency-Key", fmt.Sprintf("workspace-%d", a.serial))
	if _, raw := input.(string); raw {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	a.s.ServeHTTP(rec, req)
	if rec.Code != want {
		a.t.Fatalf("%s %s: status %d, want %d, %s", method, path, rec.Code, want, rec.Body)
	}
	if rec.Code == 204 {
		return nil
	}
	if rec.Header().Get("Content-Type") == "application/octet-stream" {
		return M{"content": rec.Body.String()}
	}
	var result M
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		a.t.Fatal(err)
	}
	return result
}
func (a *workspaceAPI) operation(response M, want string) M {
	a.t.Helper()
	result := a.call("GET", "operations/"+response["operation_id"].(string), nil, 200)
	if result["state"] != want {
		a.t.Fatalf("wanted %s, got %v", want, result)
	}
	return result
}
func (a *workspaceAPI) create() string {
	a.t.Helper()
	created := a.call("POST", "sandboxes", M{"name": "parent", "disk_mb": 1, "memory_mb": 64}, 202)
	a.operation(created, "succeeded")
	return "sandboxes/" + created["id"].(string)
}

const wsPath = "/files?path=src/main"

func (a *workspaceAPI) expect(box, content string) {
	a.t.Helper()
	if got := a.call("GET", box+wsPath, nil, 200)["content"]; got != content {
		a.t.Fatalf("%s got %q, want %q", box, got, content)
	}
}

func TestWorkspaceFilesAndStalePlans(t *testing.T) {
	api := workspaceFixture(t)
	box := api.create()
	content := "hello, files"
	body := M{"client_id": "checkout-A", "manifest": []M{{"path": "src/main", "type": "file", "mode": 0644, "size": len(content), "hash": fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}}}
	plan := api.call("POST", box+"/sync/plan", body, 200)
	if needed := plan["needed"].([]any); len(needed) != 1 || needed[0] != "src/main" {
		t.Fatal(plan)
	}
	apply := M{"sync_id": plan["sync_id"], "files": map[string][]byte{"src/main": []byte(content)}}
	result := api.call("POST", box+"/sync/apply", apply, 200)
	if result["bytes"] != float64(len(content)) || result["input_hash"] != plan["manifest_hash"] {
		t.Fatal(result)
	}
	api.expect(box, content)
	api.call("PUT", box+wsPath+"&expected_hash=wrong", "ignored", 409)
	api.expect(box, content)
	files := api.call("GET", box+"/files/list?path=src&recursive=true", nil, 200)["items"].([]any)
	if len(files) != 1 || files[0].(M)["path"] != "src/main" {
		t.Fatal(files)
	}

	// A plan must become stale across a reset even if the snapshot restores
	// the exact same bytes and the request omits If-Match.
	old := api.call("POST", box+"/sync/plan", body, 200)
	snapshot := api.call("POST", box+"/snapshots", M{"kind": "files"}, 202)
	api.operation(snapshot, "succeeded")
	api.operation(api.call("POST", box+"/reset", M{"snapshot_id": snapshot["id"]}, 202), "succeeded")
	api.call("POST", box+"/sync/apply", M{"sync_id": old["sync_id"], "files": M{}}, 409)
	api.expect(box, content)
	api.call("DELETE", box+wsPath, nil, 204)
	api.call("GET", box+wsPath, nil, 404)
}

func TestWorkspaceJournalAndSnapshot(t *testing.T) {
	api := workspaceFixture(t)
	box := api.create()
	api.call("PUT", box+wsPath, "checkpoint bytes", 200)
	entry := api.call("POST", box+"/journal", M{"key": "build", "value": M{"step": 1}}, 200)
	if entry["seq"] != float64(1) {
		t.Fatal(entry)
	}
	snap := api.call("POST", box+"/snapshots", M{"kind": "files", "name": "release"}, 202)
	api.operation(snap, "succeeded")
	ref := snap["id"].(string)
	metadata := api.call("GET", "snapshots/"+ref, nil, 200)
	if metadata["journal_through_seq"] != float64(1) || metadata["generation"] != float64(1) {
		t.Fatal(metadata)
	}
	api.call("PUT", box+wsPath, "later bytes", 200)
	api.call("POST", box+"/journal", M{"key": "build", "value": M{"step": 2}}, 200)
	api.operation(api.call("POST", box+"/reset", M{"snapshot_id": ref}, 202), "succeeded")
	api.expect(box, "checkpoint bytes")
	if generation := api.call("GET", box, nil, 200)["generation"]; generation != float64(2) {
		t.Fatal("wrong generation", generation)
	}
	later := api.call("GET", box+"/journal?key=build&after_seq=1", nil, 200)["items"].([]any)
	if len(later) != 1 || later[0].(M)["generation"] != float64(1) || later[0].(M)["seq"] != float64(2) {
		t.Fatal(later)
	}
	// Remove a component from this disposable snapshot. An empty or partial
	// workspace must never be published as a successful restore.
	if err := os.Remove(filepath.Join(api.s.Dir, ref, "src", "main")); err != nil {
		t.Fatal(err)
	}
	api.operation(api.call("POST", box+"/reset", M{"snapshot_id": ref}, 202), "failed")
	if state := api.call("GET", box, nil, 200)["state"]; state == "running" {
		t.Fatal("incomplete snapshot released")
	}
	api.call("GET", box+wsPath, nil, 409)
}

func TestWorkspaceFilesForkIsolation(t *testing.T) {
	api := workspaceFixture(t)
	parent := api.create()
	api.call("PUT", parent+wsPath, "original", 200)
	api.call("POST", parent+"/fork", M{"mode": "full", "count": 2}, 409)
	fork := api.call("POST", parent+"/fork", M{"mode": "files", "count": 2}, 202)
	op := api.operation(fork, "succeeded")
	children := op["children"].([]any)
	if op["decision"] != "commit" || len(children) != 2 {
		t.Fatal(op)
	}
	names := []string{}
	for i, v := range children {
		child := v.(M)
		if child["network"] != "none" || child["state"] != "running" || child["generation"] != float64(1) {
			t.Fatal(child)
		}
		box := "sandboxes/" + child["id"].(string)
		names = append(names, box)
		api.expect(box, "original")
		api.call("PUT", box+wsPath, fmt.Sprintf("child-%d", i), 200)
	}
	api.expect(parent, "original")
	api.expect(names[0], "child-0")
	api.expect(names[1], "child-1")
	api.call("DELETE", names[0], nil, 202)
	api.expect(parent, "original")
	api.expect(names[1], "child-1")
}

func TestWorkspaceCapacityBeforeFork(t *testing.T) {
	api := workspaceFixture(t)
	api.s.MaxDiskMB = 2
	parent := api.create()
	api.call("PUT", parent+wsPath, "source", 200)
	denied := api.call("POST", parent+"/fork", M{"count": 2, "mode": "files"}, 429)
	if denied["error"].(M)["code"] != "capacity" {
		t.Fatal(denied)
	}
	for _, path := range []string{"sandboxes", "snapshots"} {
		items := api.call("GET", path, nil, 200)["items"].([]any)
		if path == "sandboxes" && len(items) != 1 || path == "snapshots" && len(items) != 0 {
			t.Fatalf("leaked resources after refusal %s: %v", path, items)
		}
	}
	api.expect(parent, "source")
	// One child still fits. A rejected request cannot strand reservations.
	api.operation(api.call("POST", parent+"/fork", M{"count": 1, "mode": "files"}, 202), "succeeded")
}

// A disk loss and a damaged latest checkpoint must fall back to a complete
// older set. Journal entries after that point survive for operator review.
func TestWorkspaceCheckpointFallback(t *testing.T) {
	api := workspaceFixture(t)
	box := api.create()
	id := api.call("GET", box, nil, 200)["id"].(string)
	snapshot := func(content string) string {
		t.Helper()
		api.call("PUT", box+wsPath, content, 200)
		api.call("POST", box+"/journal", M{"key": "step", "value": content}, 200)
		api.operation(api.call("POST", box+"/suspend", M{}, 202), "succeeded")
		checkpoint := api.call("GET", box, nil, 200)["checkpoint"].(string)
		api.operation(api.call("POST", box+"/resume", M{}, 202), "succeeded")
		return checkpoint
	}
	first, latest := snapshot("first"), snapshot("second")
	if first == latest || first == "" {
		t.Fatal("checkpoint identities did not advance")
	}
	if err := os.Remove(filepath.Join(api.s.Dir, latest, "src", "main")); err != nil {
		t.Fatal(err)
	}
	disk := filepath.Join(api.s.Dir, "boxes", id, "workspace")
	if err := os.Rename(disk, disk+".detached"); err != nil {
		t.Fatal(err)
	}
	if err := api.s.Reconcile(); err != nil {
		t.Fatal(err)
	}
	restored := api.call("GET", box, nil, 200)
	if restored["state"] != "running" || restored["generation"] != float64(2) {
		t.Fatal(restored)
	}
	details := restored["last_recovery"].(M)
	if details["checkpoint_id"] != first || details["restored_from"] != "workspace_checkpoint" || details["possible_data_loss"] != true || details["journal_through_seq"] != float64(1) {
		t.Fatal(details)
	}
	api.expect(box, "first")
	later := api.call("GET", box+"/journal?after_seq=1", nil, 200)["items"].([]any)
	if len(later) != 1 || later[0].(M)["value"] != "second" {
		t.Fatal(later)
	}
}

func TestWorkspaceScopesCoverSourceAndPlan(t *testing.T) {
	api := workspaceFixture(t)
	parent := api.create()
	parentID := api.call("GET", parent, nil, 200)["id"].(string)
	api.call("PUT", parent+wsPath, "private", 200)
	plan := api.call("POST", parent+"/sync/plan", M{"client_id": "dev", "manifest": []M{}}, 200)
	child := api.call("POST", parent+"/fork", M{"mode": "files", "count": 1}, 202)["children"].([]any)[0].(M)["id"].(string)
	snapshot := api.call("POST", parent+"/snapshots", M{"kind": "files"}, 202)["id"].(string)
	issued := api.call("POST", "keys", M{"name": "childonly", "scopes": []string{"files", "export", "snapshot", "read"}, "sandbox_ids": []string{child}}, 200)
	guest := workspaceAPI{t: t, s: api.s, token: issued["key"].(string)}
	guest.call("GET", "sandboxes/"+child+wsPath, nil, 403)
	guest.call("GET", "snapshots/"+snapshot, nil, 404)
	if items := guest.call("GET", "snapshots", nil, 200)["items"].([]any); len(items) != 0 {
		t.Fatalf("leaked snapshots %v", items)
	}
	issued = api.call("POST", "keys", M{"name": "uploader", "scopes": []string{"upload"}, "sandbox_ids": []string{parentID}}, 200)
	guest.token = issued["key"].(string)
	guest.call("POST", parent+"/sync/apply", M{"sync_id": plan["sync_id"], "files": M{}}, 409)
	guest.call("POST", parent+"/sync/plan", M{"delete": true, "manifest": []M{}}, 403)
	guest.call("POST", parent+"/sync/pull", M{"manifest": []M{}}, 403)
	api.expect(parent, "private")
}

func TestWorkspaceRunExclusion(t *testing.T) {
	api := workspaceFixture(t)
	box := api.create()
	parentID := api.call("GET", box, nil, 200)["id"]
	run := api.call("POST", "runs", M{"sandbox_id": parentID, "manifest": []M{}, "argv": []string{"block"}, "exact": true}, 202)
	if run["state"] != "needs_sync" {
		t.Fatal(run)
	}
	rid := run["run_id"].(string)
	blocked := func() {
		t.Helper()
		for _, attempt := range []struct {
			method, path string
			input        any
		}{
			{"POST", "/sync/plan", M{"manifest": []M{}, "exact": true}},
			{"POST", "/commands", M{"argv": []string{"echo", "blocked"}}},
			{"POST", "/reset", M{}},
			{"POST", "/snapshots", M{"kind": "files"}},
			{"PUT", wsPath, "forbidden"},
		} {
			res := api.call(attempt.method, box+attempt.path, attempt.input, 409)
			if res["error"].(M)["code"] != "workspace_busy" {
				t.Fatal(res)
			}
		}
	}
	blocked()
	changed := M{"run_id": rid, "exact": true, "manifest": []M{{"path": "extra", "type": "file", "size": 0, "mode": 0644, "hash": fmt.Sprintf("%x", sha256.Sum256(nil))}}}
	api.call("POST", box+"/sync/plan", changed, 409)
	plan := api.call("POST", box+"/sync/plan", M{"run_id": rid, "exact": true, "manifest": []M{}}, 200)
	api.call("POST", box+"/sync/apply", M{"run_id": rid, "sync_id": plan["sync_id"], "files": M{}}, 200)
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			status := api.call("GET", "runs/"+rid, nil, 200)
			if status["state"] == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("waiting for %s: %v", want, status)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	waitFor("running")
	blocked()
	api.call("POST", "runs/"+rid+"/cancel", M{}, 202)
	waitFor("cancelled")
	api.call("PUT", box+wsPath, "released", 200)
	api.expect(box, "released")
}
