package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
	"github.com/gorilla/websocket"
)

// This is a private HTTPS API fixture. It does not schedule Pods. It models
// Kubernetes UID preconditions and uses real TLS, WebSockets and bridge code.
type fixture struct {
	mu                                         sync.Mutex
	pr                                         Project
	s                                          rt.Spec
	p                                          *Provider
	cfg                                        string
	guest                                      string
	objects                                    map[string]object
	attempts                                   map[string]int
	deleted                                    atomic.Int32
	starts                                     atomic.Int32
	busyOnce                                   atomic.Bool
	wrongUID, loseExec, failExport, denyCreate atomic.Bool
	server                                     *httptest.Server
	controllerFixture                          bool
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func setup(t *testing.T) *fixture {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	must(t, e)
	must(t, os.Chmod(root, 0700))
	pr, s := sample()
	pr.TokenFile = root + "/token"
	pr.QualifiedUntil = time.Now().UTC().Add(time.Hour)
	pr.Evidence = "test-only"
	pr.Isolation = true
	pr.Admission = true
	pr.Attach = true
	pr.NetworkPolicy = true
	pr.Firewall = true
	pr.RWOP = true
	pr.Delete = true
	s.Workspace = filepath.Join(root, "workspace")
	f := &fixture{pr: pr, s: s, guest: filepath.Join(root, "remote"), cfg: filepath.Join(root, "provider.json"), objects: map[string]object{}, attempts: map[string]int{}}
	f.server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	cfg := Config{Server: f.server.URL, CAFile: root + "/ca", TokenFile: root + "/token", FenceDir: root + "/evidence", Projects: map[string]Project{s.Project: pr}}
	for _, d := range []string{f.guest, s.Workspace, cfg.FenceDir} {
		must(t, os.Mkdir(d, 0700))
	}
	must(t, os.WriteFile(cfg.CAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.server.Certificate().Raw}), 0600))
	must(t, os.WriteFile(cfg.TokenFile, []byte("fixture-provider"), 0600))
	must(t, save(f.cfg, cfg))
	f.p, e = Load(f.cfg)
	must(t, e)
	return f
}
func (f *fixture) serve(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer fixture-provider" {
		w.WriteHeader(401)
		return
	}
	f.mu.Lock()
	b := sampleBinding(f.pr, f.s)
	if f.controllerFixture && f.objects[claims].Meta.Name != "" {
		b.Name = f.objects[claims].Meta.Name
	}
	if r.URL.Path == b.path(pods)+"/attach" {
		f.mu.Unlock()
		f.stream(w, r)
		return
	}
	defer f.mu.Unlock()
	kind := claims
	if strings.Contains(r.URL.Path, "/pods") {
		kind = pods
	}
	path := b.path(kind)
	switch r.Method {
	case "GET":
		if r.URL.Path == b.resource(kind) && r.URL.Query().Get("limit") == "1" {
			typ := "PodList"
			if kind == claims {
				typ = "PersistentVolumeClaimList"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"kind": typ, "items": []object{}})
			return
		}
		obj, ok := f.objects[kind]
		if !ok || r.URL.Path != path {
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(obj)
	case "POST":
		var obj object
		if f.denyCreate.Load() {
			w.WriteHeader(403)
			return
		}
		if r.URL.Path != b.resource(kind) || json.NewDecoder(r.Body).Decode(&obj) != nil {
			w.WriteHeader(400)
			return
		}
		if f.controllerFixture && kind == claims {
			b.Name = "boxmyagent-" + digest(f.s.Project + "\x00" + obj.Meta.Labels[key+"id"])[:40]
		}
		if obj.Meta.Name != b.Name {
			w.WriteHeader(400)
			return
		}
		if _, ok := f.objects[kind]; ok {
			w.WriteHeader(409)
			return
		}
		f.attempts[kind]++
		obj.Meta.UID = fmt.Sprintf("%s-uid-%d", kind, f.attempts[kind])
		if kind == pods {
			obj.Spec["nodeName"] = "fixture-node"
			obj.Spec["schedulerName"] = "default-scheduler"
			c := obj.Spec["containers"].([]any)[0].(map[string]any)
			r := c["resources"].(map[string]any)
			for _, name := range []string{"requests", "limits"} {
				r[name].(map[string]any)["memory"] = "1Gi"
			}
			_ = json.Unmarshal([]byte(`{"phase":"Running","containerStatuses":[{"name":"guest","restartCount":0,"state":{"running":{}}}]}`), &obj.Status)
		} else {
			obj.Spec["volumeName"] = "fixture-pv"
			obj.Spec["resources"].(map[string]any)["requests"].(map[string]any)["storage"] = "1Gi"
			obj.Status = &status{Phase: "Bound", AccessModes: []string{"ReadWriteOncePod"}}
		}
		f.objects[kind] = obj
		// Simulate an API request committed before its reply was lost.
		w.WriteHeader(503)
	case "DELETE":
		obj, ok := f.objects[kind]
		if !ok || r.URL.Path != path {
			w.WriteHeader(404)
			return
		}
		var del struct {
			Preconditions      struct{ UID string }
			GracePeriodSeconds *int
		}
		if json.NewDecoder(r.Body).Decode(&del) != nil || del.Preconditions.UID != obj.Meta.UID || del.GracePeriodSeconds != nil {
			w.WriteHeader(409)
			return
		}
		delete(f.objects, kind)
		f.deleted.Add(1)
		w.WriteHeader(202)
	default:
		w.WriteHeader(403)
	}
}
func (f *fixture) stream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.Method != "GET" || q.Get("stdin") != "true" || q.Get("stdout") != "true" || q.Get("container") != "guest" || q.Get("tty") != "false" || q.Get("stderr") != "false" {
		w.WriteHeader(400)
		return
	}
	f.mu.Lock()
	pod := f.objects[pods]
	f.mu.Unlock()
	conn, e := (&websocket.Upgrader{Subprotocols: []string{protocol}}).Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	recv := func() ([]byte, error) {
		var line []byte
		for len(line) < lineLimit {
			kind, b, e := conn.ReadMessage()
			if e != nil || kind != websocket.BinaryMessage || len(b) < 2 || len(b) > 4096 || b[0] != 0 {
				return nil, errChannel
			}
			line = append(line, b[1:]...)
			if line[len(line)-1] == '\n' {
				return line[:len(line)-1], nil
			}
		}
		return nil, errChannel
	}
	// Split lines at non-semantic boundaries like an API server proxy.
	send := func(b []byte) error {
		if e := conn.WriteMessage(websocket.BinaryMessage, append([]byte{1}, b[:len(b)/2]...)); e != nil {
			return e
		}
		return conn.WriteMessage(websocket.BinaryMessage, append(append([]byte{1}, b[len(b)/2:]...), '\n'))
	}
	read := func() packet {
		var pkt packet
		b, e := recv()
		if e == nil {
			_ = json.Unmarshal(b, &pkt)
		}
		return pkt
	}
	health := read()
	if health.Kind != "health" {
		return
	}
	write := func(p packet) { p.Session = health.Session; b, _ := json.Marshal(p); _ = send(b) }
	uid := pod.Meta.UID
	if f.wrongUID.Load() {
		uid = "foreign"
	}
	if f.busyOnce.Swap(false) {
		write(packet{Kind: "busy", Owner: pod.Meta.Annotations[key+"owner"], PodUID: uid})
		return
	}
	write(packet{Kind: "ready", Owner: pod.Meta.Annotations[key+"owner"], PodUID: uid})
	op := read()
	if op.Session != health.Session {
		return
	}
	switch op.Kind {
	case "import", "export":
		if op.Kind == "export" && f.failExport.Load() {
			return
		}
		_ = bridge.Serve(r.Context(), f.guest, op.Session, op.Kind, send, recv)
	case "exec":
		if op.Command == nil {
			return
		}
		f.starts.Add(1)
		in := read()
		if f.controllerFixture {
			if in.Kind != "eof" || len(op.Command.Argv) != 1 || op.Command.Argv[0] != "test-fixture" {
				return
			}
			f.process(r.Context(), write)
			return
		}
		if in.Kind != "input" || read().Kind != "eof" {
			return
		}
		content, e := os.ReadFile(filepath.Join(f.guest, "input"))
		if e != nil {
			return
		}
		if os.WriteFile(filepath.Join(f.guest, "result"), append(content, in.Data...), 0644) != nil {
			return
		}
		if f.loseExec.Load() {
			return
		}
		write(packet{Kind: "stdout", Data: []byte("ok")})
		write(packet{Kind: "stderr", Data: []byte("diagnostic")})
		write(packet{Kind: "exit", Exit: 17})
	}
}

func (f *fixture) run(ctx context.Context) (int, string, string, error) {
	var out, diag bytes.Buffer
	n, e := f.p.Run(ctx, f.s, rt.Command{ID: "cmd_first", Argv: []string{"fixture"}}, strings.NewReader("!"), &out, &diag)
	return n, out.String(), diag.String(), e
}
func (f *fixture) start(t *testing.T) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(f.s.Workspace, "input"), bytes.Repeat([]byte("x"), 97000), 0755))
	must(t, f.p.Start(t.Context(), f.s))
}
func (f *fixture) state(t *testing.T) binding {
	t.Helper()
	var b binding
	must(t, jsonFile(filepath.Join(filepath.Dir(f.s.Workspace), "kubernetes.json"), &b))
	return b
}

// Withhold proof until the provider has published this operation's request.
// A previous fence may have left other requests in the same directory.
// The timeout guards a stalled test, not the expected refusal.
func (f *fixture) withoutProof(t *testing.T, kind string) {
	t.Helper()
	op := f.p.Fence
	if kind == "reclaim" {
		op = f.p.Destroy
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- op(ctx, f.s) }()

	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	observed := false
	for {
		select {
		case err := <-done:
			if !observed || !errors.Is(err, errUnfenced) {
				t.Fatalf("%s without proof: request observed=%t, err=%v", kind, observed, err)
			}
			return
		case <-timeout.C:
			t.Fatalf("%s timed out: request observed=%t", kind, observed)
		case <-poll.C:
			challenge := f.state(t).Request
			if challenge == "" {
				continue
			}
			path := filepath.Join(f.p.cfg.FenceDir, kind+"-"+challenge+".request.json")
			_, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			must(t, err)
			observed = true
			poll.Stop()
			cancel()
		}
	}
}

func (f *fixture) proof(t *testing.T, kind string, alter bool) {
	t.Helper()
	state := f.state(t)
	path := filepath.Join(f.p.cfg.FenceDir, kind+"-"+state.Request)
	var ev Evidence
	must(t, jsonFile(path+".request.json", &ev))
	if ev.ClaimUID == "" || ev.Volume == "" || ev.Challenge == "" || kind == "fence" && ev.PodUID == "" ||
		ev.Challenge != state.Request || ev.PodUID != state.PodUID || ev.ClaimUID != state.ClaimUID ||
		ev.Volume != state.Volume || ev.Generation != state.Generation {
		t.Fatal("unbound evidence request")
	}
	ev.Stopped = true
	ev.Detached = true
	ev.Reclaimed = kind == "reclaim"
	if alter {
		ev.ClaimUID = "different-claim"
	}
	must(t, save(path+".proof.json", ev))
}

func TestLifecycle(t *testing.T) {
	f := setup(t)
	f.start(t)
	ctx := t.Context()
	before := f.state(t)
	if before.PodUID == "" || before.ClaimUID == "" || before.Volume != "fixture-pv" {
		t.Fatal("missing binding")
	}
	must(t, f.p.Start(ctx, f.s))
	n, out, diag, e := f.run(ctx)
	must(t, e)
	if n != 17 || out != "ok" || diag != "diagnostic" || f.starts.Load() != 1 {
		t.Fatal("execution mismatch")
	}
	got, e := os.ReadFile(filepath.Join(f.s.Workspace, "result"))
	must(t, e)
	if len(got) != 97001 || got[len(got)-1] != '!' {
		t.Fatal("result not mirrored")
	}
	if f.p.Destroy(ctx, f.s) == nil {
		t.Fatal("deleted live workspace")
	}
	f.withoutProof(t, "fence")
	f.proof(t, "fence", true)
	if f.p.Fence(ctx, f.s) == nil {
		t.Fatal("accepted proof for another claim")
	}
	f.proof(t, "fence", false)
	must(t, f.p.Fence(ctx, f.s))
	must(t, f.p.Fence(ctx, f.s))
	f.s.Instance = "inst_resume"
	must(t, f.p.Start(ctx, f.s))
	after := f.state(t)
	if after.PodUID == before.PodUID || after.ClaimUID != before.ClaimUID || after.Owner == before.Owner {
		t.Fatal("bad suspend/resume identity")
	}
	f.withoutProof(t, "fence")
	f.proof(t, "fence", false)
	must(t, f.p.Fence(ctx, f.s))
	f.withoutProof(t, "reclaim")
	f.proof(t, "reclaim", false)
	must(t, f.p.Destroy(ctx, f.s))
	must(t, f.p.Destroy(ctx, f.s))
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attempts[pods] != 2 || f.attempts[claims] != 1 || f.deleted.Load() != 3 || len(f.objects) > 0 {
		t.Fatal("duplicate or leaked resource")
	}
}
func TestAuthorizationAndAdmission(t *testing.T) {
	f := setup(t)
	if f.p.Check("gvisor") == nil || f.p.CheckProject("other", f.s.Image) == nil || f.p.CheckProject(f.s.Project, "img:latest") == nil {
		t.Fatal("invalid capability")
	}
	cfg := f.p.cfg
	pr := f.pr
	pr.NetworkPolicy = false
	cfg.Projects[f.s.Project] = pr
	if f.p.Check("kubernetes") == nil {
		t.Fatal("network not verified")
	}
	pr.NetworkPolicy = true
	pr.QualifiedUntil = time.Now().Add(-time.Second)
	cfg.Projects[f.s.Project] = pr
	if f.p.Check("kubernetes") == nil {
		t.Fatal("expired")
	}
	cfg.Projects[f.s.Project] = f.pr
	bad := f.s
	bad.Gateway = "unapproved"
	if f.p.Start(t.Context(), bad) == nil {
		t.Fatal("allowed unsupported egress")
	}
	bad.Gateway = ""
	bad.GPU = []string{"not-allowed"}
	if f.p.Start(t.Context(), bad) == nil {
		t.Fatal("allowed GPU")
	}
	f.denyCreate.Store(true)
	if f.p.Start(t.Context(), f.s) == nil {
		t.Fatal("admission denial ignored")
	}
	must(t, f.p.Fence(t.Context(), f.s))
	must(t, f.p.Destroy(t.Context(), f.s))
	if f.deleted.Load() != 0 {
		t.Fatal("deleted uncreated resource")
	}
}
func TestChangedOwnershipAndAdmittedTemplate(t *testing.T) {
	for _, change := range []string{"pod_uid", "pvc_uid", "env", "host_net", "extra_container", "claim", "volume", "guest_uid"} {
		t.Run(change, func(t *testing.T) {
			f := setup(t)
			f.start(t)
			f.mu.Lock()
			po, pv := f.objects[pods], f.objects[claims]
			switch change {
			case "pod_uid":
				po.Meta.UID = "different"
			case "pvc_uid":
				pv.Meta.UID = "different"
			case "env":
				po.Spec["containers"].([]any)[0].(map[string]any)["envFrom"] = []any{map[string]any{"secretRef": map[string]string{"name": "customer"}}}
			case "host_net":
				po.Spec["hostNetwork"] = true
			case "extra_container":
				po.Spec["containers"] = append(po.Spec["containers"].([]any), map[string]any{"name": "other"})
			case "claim":
				po.Spec["volumes"].([]any)[0].(map[string]any)["persistentVolumeClaim"] = map[string]string{"claimName": "other"}
			case "volume":
				pv.Spec["volumeName"] = "other"
			case "guest_uid":
				f.wrongUID.Store(true)
			}
			f.objects[pods] = po
			f.objects[claims] = pv
			f.mu.Unlock()
			if _, _, _, err := f.run(t.Context()); err == nil || f.starts.Load() != 0 {
				t.Fatal("ran on changed resource")
			}
			if change == "pod_uid" {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if err := f.p.Fence(ctx, f.s); !errors.Is(err, errOwnership) || f.deleted.Load() != 0 {
					t.Fatalf("foreign Pod: err=%v deleted=%d", err, f.deleted.Load())
				}
			}
		})
	}
}
func TestUncertainStartAndDirtyFence(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(fmt.Sprint(lost), func(t *testing.T) {
			f := setup(t)
			f.start(t)
			f.loseExec.Store(true)
			f.failExport.Store(lost)
			_, _, _, e := f.run(t.Context())
			if e == nil || !f.state(t).Dirty || f.starts.Load() != 1 {
				t.Fatal("lost response not retained")
			}
			f.p, e = Load(f.cfg)
			must(t, e)
			if _, _, _, e = f.run(t.Context()); e == nil || f.starts.Load() != 1 {
				t.Fatal("replayed command")
			}
			f.withoutProof(t, "fence")
			f.proof(t, "fence", false)
			e = f.p.Fence(t.Context(), f.s)
			if lost {
				if !errors.Is(e, errUncertain) || !f.state(t).Dirty || f.p.Destroy(t.Context(), f.s) == nil {
					t.Fatal("dirty mirror released")
				}
			} else {
				must(t, e)
				if f.state(t).Dirty {
					t.Fatal("did not recover output")
				}
				if _, e = os.Stat(filepath.Join(f.s.Workspace, "result")); e != nil {
					t.Fatal("lost recovered file")
				}
			}
		})
	}
}

func TestOperatorConfigAndCredentialRotation(t *testing.T) {
	f := setup(t)
	if f.p.Check("kubernetes") != nil || f.p.CheckProject(f.s.Project, f.s.Image) != nil {
		t.Fatal("qualified configuration rejected")
	}
	// Rotation is observed by the next REST call, independently of startup.
	must(t, os.WriteFile(f.pr.TokenFile, []byte("revoked-token"), 0600))
	if f.p.CheckProject(f.s.Project, f.s.Image) == nil {
		t.Fatal("used stale identity")
	}
	must(t, os.WriteFile(f.pr.TokenFile, []byte("fixture-provider"), 0600))
	var cfg Config
	must(t, jsonFile(f.cfg, &cfg))
	peer := f.pr
	peer.Namespace = "another"
	cfg.Projects["second"] = peer
	must(t, save(f.cfg, cfg))
	if _, e := Load(f.cfg); e == nil {
		t.Fatal("credential crossed project boundary")
	}
	delete(cfg.Projects, "second")
	cfg.Server = "http://127.0.0.1"
	must(t, save(f.cfg, cfg))
	if _, e := Load(f.cfg); e == nil {
		t.Fatal("accepted cleartext API")
	}
	cfg.Server = f.server.URL
	must(t, save(f.cfg, cfg))
	must(t, os.Chmod(f.cfg, 0644))
	if _, e := Load(f.cfg); e == nil {
		t.Fatal("accepted public provider configuration")
	}
}
