package server

import (
	rt "boxmyagent/internal/runtime"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func invoke(t *testing.T, s *Server, token, method, path, retry string, input M, status int, headers ...string) M {
	t.Helper()
	var data []byte
	if input != nil {
		data = encode(input)
	}
	r := httptest.NewRequest(method, "http://localhost/v1/"+path, bytes.NewReader(data))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Idempotency-Key", retry)
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s expected %d, got %d %.240s", method, path, status, w.Code, w.Body.String())
	}
	var result M
	if w.Body.Len() > 0 && json.Unmarshal(w.Body.Bytes(), &result) != nil {
		t.Fatal("expected JSON")
	}
	return result
}
func testBox(t *testing.T, s *Server, token string) string {
	return invoke(t, s, token, "POST", "sandboxes", id("r"), M{"disk_mb": 8}, 202)["id"].(string)
}
func await(t *testing.T, s *Server, token, cmd, state string) M {
	t.Helper()
	var result M
	for limit := time.Now().Add(4 * time.Second); time.Now().Before(limit); time.Sleep(5 * time.Millisecond) {
		result = invoke(t, s, token, "GET", "commands/"+cmd, "", nil, 200)
		if result["state"] == state {
			return result
		}
	}
	t.Fatalf("command not %s: %v", state, result)
	return nil
}
func TestLostResponseAndReplacement(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	path := "sandboxes/" + sb + "/commands"
	body := M{"argv": []string{"echo"}}
	cmd := invoke(t, s, k, "POST", path, "same", body, 202)["id"].(string)
	await(t, s, k, cmd, "succeeded")
	invoke(t, s, k, "POST", "sandboxes/"+sb+"/reset", "reset", M{}, 202)
	if got := invoke(t, s, k, "POST", path, "same", body, 202); got["id"] != cmd || got["generation"] != float64(1) {
		t.Fatal(got)
	}
	invoke(t, s, k, "POST", path, "same", body, 409, "If-Match", `"2"`)
	invoke(t, s, k, "POST", path, "same", M{"argv": []string{"other"}}, 409)
	invoke(t, s, k, "POST", path, "another", body, 412, "If-Match", `"1"`)
	if _, err := s.db.Exec("UPDATE retries SET expiry=0"); err != nil {
		t.Fatal(err)
	}
	invoke(t, s, k, "POST", path, "same", body, 410)
}
func TestProjectAndTaskIsolation(t *testing.T) {
	s, k := freshServer(t)
	a, b := testBox(t, s, k), testBox(t, s, k)
	other, e := s.Bootstrap("other")
	if e != nil {
		t.Fatal(e)
	}
	invoke(t, s, other, "GET", "sandboxes/"+a, "", nil, 404)
	cmd := invoke(t, s, k, "POST", "sandboxes/"+b+"/commands", "cmd", M{"argv": []string{"echo"}}, 202)["id"].(string)
	await(t, s, k, cmd, "succeeded")
	grant := M{"name": "agent", "sandbox_ids": []string{a}, "scopes": []string{"read", "exec", "export"}, "tools": []string{"sandbox_status", "sandbox_output"}, "expires_at": now().Add(time.Minute)}
	key := invoke(t, s, k, "POST", "keys", "new", grant, 200)
	retry := invoke(t, s, k, "POST", "keys", "new", grant, 200)
	if retry["key"] != nil || key["id"] != retry["id"] {
		t.Fatal("key disclosure or duplicate issuance")
	}
	token := key["key"].(string)
	invoke(t, s, token, "GET", "sandboxes/"+a, "", nil, 403)
	invoke(t, s, token, "GET", "sandboxes/"+a, "", nil, 200, "X-Boxmyagent-Tool", "sandbox_status")
	invoke(t, s, token, "GET", "sandboxes/"+b, "", nil, 403, "X-Boxmyagent-Tool", "sandbox_status")
	invoke(t, s, token, "GET", "commands/"+cmd+"/output", "", nil, 403, "X-Boxmyagent-Tool", "sandbox_output")
	invoke(t, s, token, "POST", "sandboxes/"+a+"/commands", "c", M{"argv": []string{"echo"}}, 403, "X-Boxmyagent-Tool", "sandbox_status")
	invoke(t, s, k, "DELETE", "keys/"+key["id"].(string), "revoke", nil, 204)
	invoke(t, s, token, "GET", "sandboxes/"+a, "", nil, 401, "X-Boxmyagent-Tool", "sandbox_status")
	for _, suffix := range []string{"", "-wal"} {
		data, _ := os.ReadFile(s.dir("controller.sqlite" + suffix))
		if bytes.Contains(data, []byte(token)) {
			t.Fatal("plaintext key persisted")
		}
	}
}
func TestWriterAndCancellation(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	path := "sandboxes/" + sb
	if two, e := open(s.Config, testProvider()); e == nil {
		two.Close()
		t.Fatal("second writer allowed")
	}
	cmd := invoke(t, s, k, "POST", path+"/commands", "x", M{"argv": []string{"block"}}, 202)["id"].(string)
	await(t, s, k, cmd, "running")
	for _, act := range []string{"reset", "fork", "sync/plan", "commands"} {
		invoke(t, s, k, "POST", path+"/"+act, id("r"), M{"mode": "files", "argv": []string{"echo"}}, 409)
	}
	invoke(t, s, k, "POST", "commands/"+cmd+"/signal", "kill", M{"signal": "terminate"}, 202)
	result := await(t, s, k, cmd, "cancelled")
	if result["retry_safe"] != false {
		t.Fatal(result)
	}
}
func TestUncertainFenceAndDispatchGuards(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	p := s.projects["one"]
	b := p.Boxes[sb]
	count := 0
	s.engine.run = func(context.Context, rt.Spec, rt.Command, io.Reader, io.Writer, io.Writer) (int, error) {
		count++
		return -1, errors.New("disconnected")
	}
	s.engine.fence = func(context.Context, rt.Spec) error { return errors.New("daemon absent") }
	for _, reason := range []string{"generation_or_policy_changed", "access_revoked", "writer_not_fenced"} {
		principal := &key{ID: id("key"), Scopes: []string{"exec"}, Revoked: reason == "access_revoked"}
		p.Keys[principal.ID] = principal
		j := &job{ID: id("cmd"), Box: sb, Generation: b.Generation, Policy: b.Policy.PolicyVersion, Principal: principal.ID, State: "queued", Dispatch: "not_started", Timeout: 10}
		p.Jobs[j.ID] = j
		b.Owner = j.ID
		if reason == "generation_or_policy_changed" {
			b.Generation++
		}
		s.execute(p, b, j)
		if j.Reason != reason {
			t.Fatal(j.Reason)
		}
	}
	if count != 1 || b.State != "quarantined" || b.Owner == "" {
		t.Fatal("unconfirmed fence released workspace")
	}
	invoke(t, s, k, "POST", "sandboxes/"+sb+"/commands", "reuse", M{"argv": []string{"echo"}}, 409)
}
func TestBoundedOutputAndDamage(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	p := s.projects["one"]
	j := &job{ID: id("cmd"), Box: sb, Next: 1, First: 1}
	p.Jobs[j.ID] = j
	out := sink{s, p, j, "stdout"}
	for i := 0; i < 11; i++ {
		if _, e := out.Write(bytes.Repeat([]byte{'a'}, 1<<20)); e != nil {
			t.Fatal(e)
		}
	}
	if j.First != 2 || j.Next != 12 {
		t.Fatal(j.First, j.Next)
	}
	if e := os.WriteFile(s.segment(j, 11), []byte("bad"), 0600); e != nil {
		t.Fatal(e)
	}
	result := invoke(t, s, k, "GET", "commands/"+j.ID+"/output?after_seq=10", "", nil, 200)
	if !strings.Contains(string(encode(result)), "damaged") {
		t.Fatal("missing gap")
	}
}

func TestSuspendLossRefusesPendingCommand(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	path := "sandboxes/" + sb
	invoke(t, s, k, "POST", path+"/suspend", "sleep", M{}, 202)
	if e := os.Rename(s.dir(sb, "workspace"), s.dir(sb, "lost")); e != nil {
		t.Fatal(e)
	}
	invoke(t, s, k, "POST", path+"/commands", "stale", M{"argv": []string{"echo"}}, 409)
	status := invoke(t, s, k, "GET", path, "", nil, 200)
	if status["state"] != "stopped" || status["generation"] != float64(2) || len(s.projects["one"].Jobs) > 0 {
		t.Fatal(status)
	}
}
func TestControllerGatewayScopes(t *testing.T) {
	// Short path for sockaddr_un. The private proxy is real. Only the
	// provider is substituted, so no request can reach an external host.
	dir, err := os.MkdirTemp("/tmp", "ab")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	s, err := open(Config{Dir: dir, Backend: "gvisor", Images: map[string]string{"python-tests": "sha256:" + strings.Repeat("a", 64)}, Master: make([]byte, 32), Egress: true}, testProvider())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	k, err := s.Bootstrap("demo")
	if err != nil {
		t.Fatal(err)
	}
	invoke(t, s, k, "POST", "sandboxes", "unreviewed", M{"image": "untrusted:latest"}, 409)
	sb := testBox(t, s, k)
	path := "sandboxes/" + sb
	http := M{"http_hosts": []string{"example.org"}, "policy_version": 1}
	invoke(t, s, k, "PUT", path+"/http-exception", "offline", http, 409)
	public := invoke(t, s, k, "PUT", path+"/network", "net", M{"network": "public"}, 200)
	http["policy_version"] = public["policy_version"]
	grant := invoke(t, s, k, "PUT", path+"/http-exception", "timed", http, 200)
	replay := invoke(t, s, k, "PUT", path+"/http-exception", "timed", http, 200)
	if grant["http_expires_at"] == nil || replay["http_expires_at"] != grant["http_expires_at"] {
		t.Fatal("HTTP expiry changed on retry")
	}
	invoke(t, s, k, "PUT", path+"/http-exception", "changed", http, 409)
	hosts := []string{"example.org"}
	invoke(t, s, k, "PUT", path+"/network", "allow", M{"network": "allowlist", "allowed_hosts": hosts}, 200)
	secret := "SYNTHETIC-CREDENTIAL-123456"
	saved := invoke(t, s, k, "PUT", "secrets/index", "store", M{"allowed_hosts": hosts, "allowed_headers": []string{"Authorization"}, "value": secret}, 200)
	if saved["value"] != nil || saved["ciphertext"] != nil {
		t.Fatal("credential leak")
	}
	g := M{"host": "example.org", "header": "Authorization", "route": "/ok", "method": "GET", "expires_at": now().Add(time.Minute)}
	invoke(t, s, k, "PUT", path+"/grants/index", "grant", g, 200)
	b := s.projects["demo"].Boxes[sb]
	if b.Policy.HTTPExpiresAt != nil || b.Policy.Grants["index"].Generation != 1 {
		t.Fatal("policy version mismatch")
	}
	invoke(t, s, k, "DELETE", "secrets/index", "del", nil, 204)
	if len(b.Policy.Grants) != 0 {
		t.Fatal("grant survived deletion")
	}
	audit := invoke(t, s, k, "GET", "audit", "", nil, 200)
	if bytes.Contains(encode(audit), []byte(secret)) {
		t.Fatal("secret in audit")
	}
	for _, suffix := range []string{"", "-wal"} {
		data, _ := os.ReadFile(s.dir("controller.sqlite" + suffix))
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("plaintext secret persisted")
		}
	}
}
func TestForkGrantCannotChangeSources(t *testing.T) {
	s, k := freshServer(t)
	a, b := testBox(t, s, k), testBox(t, s, k)
	grant := M{"name": "fork", "sandbox_ids": []string{a}, "scopes": []string{"read", "fork", "export"}, "tools": []string{"sandbox_fork"}, "expires_at": now().Add(time.Minute)}
	scoped := invoke(t, s, k, "POST", "keys", "new", grant, 200)["key"].(string)
	req := M{"mode": "files", "count": 1}
	invoke(t, s, scoped, "POST", "sandboxes/"+b+"/fork", "wrong", req, 403, "X-Boxmyagent-Tool", "sandbox_fork")
	op := invoke(t, s, scoped, "POST", "sandboxes/"+a+"/fork", "allowed", req, 202, "X-Boxmyagent-Tool", "sandbox_fork")
	child := op["children"].([]any)[0].(M)["id"].(string)
	invoke(t, s, scoped, "GET", "sandboxes/"+child, "", nil, 200, "X-Boxmyagent-Tool", "sandbox_fork")
	invoke(t, s, scoped, "POST", "sandboxes/"+child+"/commands", "no", M{"argv": []string{"echo"}}, 403, "X-Boxmyagent-Tool", "sandbox_fork")
}

func TestPartialForkReleasesChildren(t *testing.T) {
	s, k := freshServer(t)
	sb := testBox(t, s, k)
	attempts := 0
	s.engine.start = func(context.Context, rt.Spec) error {
		attempts++
		if attempts == 2 {
			return errors.New("injected boot failure")
		}
		return nil
	}
	op := invoke(t, s, k, "POST", "sandboxes/"+sb+"/fork", "partial", M{"mode": "files", "count": 2}, 202)
	if op["state"] != "failed" || op["decision"] != "abort" {
		t.Fatal(op)
	}
	if len(op["children"].([]any)) != 2 {
		t.Fatal(op)
	}
	for _, entry := range op["children"].([]any) {
		x := entry.(M)
		if x["state"] != "destroyed" {
			t.Fatal(x)
		}
		if _, err := os.Stat(s.dir(x["id"].(string))); !os.IsNotExist(err) {
			t.Fatal("staging volume survived abort")
		}
	}
	if b := s.projects["one"].Boxes[sb]; b.State != "running" || b.Owner != "" {
		t.Fatal("parent unavailable")
	}
	if len(s.projects["one"].Snapshots) != 0 {
		t.Fatal("staging snapshot leaked")
	}
}
func TestDevModeAndMasterKey(t *testing.T) {
	s, _ := freshServer(t)
	cfg := s.Config
	for _, name := range []string{"local", "docker", "firecracker"} {
		cfg.Backend = name
		cfg.Dev = false
		cfg.Dir = t.TempDir() + "/data"
		if opened, e := Open(cfg); e == nil {
			opened.Close()
			t.Fatal("unexpected backend", name)
		}
	}
	cfg = s.Config
	s.Close()
	cfg.Master = bytes.Repeat([]byte{1}, 32)
	if second, e := Open(cfg); e == nil {
		second.Close()
		t.Fatal("accepted a different master key")
	}
}

func TestProjectLimitsAndRetryExemption(t *testing.T) {
	s, k := freshServer(t)
	limits, e := LoadLimits(strings.NewReader(`{"one":{"sandboxes":1,"writes_per_minute":2}}`))
	if e != nil {
		t.Fatal(e)
	}
	if _, e := LoadLimits(strings.NewReader(`{"one":{"cpus":2}}`)); e == nil {
		t.Fatal("ignored policy typo")
	}
	s.ProjectLimits = limits
	first := invoke(t, s, k, "POST", "sandboxes", "first", M{"disk_mb": 10}, 202)
	invoke(t, s, k, "POST", "sandboxes", "second", M{"disk_mb": 10}, 429)
	sb := "sandboxes/" + first["id"].(string)
	invoke(t, s, k, "POST", sb+"/commands", "third", M{"argv": []string{"echo"}}, 429)
	if got := invoke(t, s, k, "POST", "sandboxes", "first", M{"disk_mb": 10}, 202); got["id"] != first["id"] {
		t.Fatal("retry lost")
	}
	invoke(t, s, k, "DELETE", sb, "delete", nil, 202)
	other, e := s.Bootstrap("other")
	if e != nil {
		t.Fatal(e)
	}
	testBox(t, s, other)
}
