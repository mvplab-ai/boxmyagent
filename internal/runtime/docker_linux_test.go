package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPinnedImage(t *testing.T) {
	for ref, ok := range map[string]bool{
		"python:latest": false, "sha256:bad": false, "": false,
		"registry.local:8080/py@sha256:" + strings.Repeat("e", 64): true,
		"sha256:" + strings.Repeat("f", 64):                        true,
	} {
		if imageDigest.MatchString(ref) != ok {
			t.Errorf("wrong disposition for %s", ref)
		}
	}
}

func TestContainerGuards(t *testing.T) {
	s := Spec{Backend: "gvisor", Project: "one", ID: "sb_a", Instance: "inst_1", Generation: 1, Workspace: t.TempDir(), DiskMB: 1}
	config := createConfig(s)
	host := config["HostConfig"].(map[string]any)
	if host["Runtime"] != "runsc" || host["NetworkMode"] != "none" || host["ReadonlyRootfs"] != true || config["OpenStdin"] != true {
		t.Fatal("weakened container")
	}
	if err := checkDisk(s); err == nil {
		t.Fatal("accepted unenforceable disk limit")
	}
	first := owner(s)
	s.Instance = "inst_2"
	if owner(s) == first {
		t.Fatal("instance identity missing")
	}
	s.Instance = "inst_1"
	s.Generation++
	if owner(s) == first {
		t.Fatal("generation missing")
	}
}

func TestDockerControl(t *testing.T) {
	// Use the actual HTTP upgrade + multiplex protocol on a local socket.
	// No Docker binary, privileges, Internet or real workloads are needed.
	s := Spec{Backend: "gvisor", Project: "one", ID: "sb_a", Instance: "inst_1", Generation: 2, Workspace: t.TempDir(), CPU: 1, MemoryMB: 128, DiskMB: 1 << 30, Image: "sha256:" + strings.Repeat("d", 64)}
	var removed, created, foreign atomic.Bool
	var calls atomic.Int32
	id := strings.Repeat("f", 64)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := strings.TrimPrefix(r.URL.Path, "/v1.48")
		switch {
		case path == "/info":
			fmt.Fprint(w, `{"OSType":"linux","MemoryLimit":true,"PidsLimit":true,"CpuCfsQuota":true,"Runtimes":{"runsc":{}}}`)
		case path == "/containers/create":
			created.Store(true)
			fmt.Fprintf(w, `{"Id":%q}`, id)
		case path == "/containers/"+id+"/start":
			w.WriteHeader(204)
		case path == "/containers/"+containerName(s)+"/json":
			if !created.Load() || removed.Load() {
				w.WriteHeader(404)
				fmt.Fprint(w, `{"message":"No such container: sb_a"}`)
				return
			}
			name := owner(s)
			if foreign.Load() {
				name = "elsewhere"
			}
			fmt.Fprintf(w, `{"Id":%q,"Config":{"Labels":{"boxmyagent.owner":%q}},"State":{"Running":true},"HostConfig":{"Runtime":"runsc","NetworkMode":"none","ReadonlyRootfs":true}}`, id, name)
		case path == "/containers/"+id && r.Method == "DELETE":
			removed.Store(true)
			w.WriteHeader(204)
		case path == "/containers/"+id+"/attach":
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			fmt.Fprint(rw, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			rw.Flush()
			dec := json.NewDecoder(rw)
			var health packet
			if err := dec.Decode(&health); err != nil || health.Kind != "health" {
				t.Error("invalid health", err)
				return
			}
			sendPacket(rw, packet{Kind: "ready", Session: health.Session, Owner: owner(s)})
			if calls.Add(1) == 1 {
				return
			}
			var req packet
			if err := dec.Decode(&req); err != nil || req.Command == nil || req.Command.ID != "cmd" || req.Session != health.Session {
				t.Error("bad exec", err)
				return
			}
			sendPacket(rw, packet{Kind: "stdout", Session: req.Session, Data: []byte("hello")})
			sendPacket(rw, packet{Kind: "exit", Session: req.Session, Exit: 125})
		default:
			t.Errorf("unexpected engine path %q", path)
			w.WriteHeader(404)
		}
	}))
	srv.Listener.Close()
	old := daemon
	daemon = filepath.Join(t.TempDir(), "engine.sock")
	defer func() { engine.CloseIdleConnections(); daemon = old }()
	listener, err := net.Listen("unix", daemon)
	if err != nil {
		t.Fatal(err)
	}
	srv.Listener = listener
	srv.Start()
	defer srv.Close()
	ctx := context.Background()
	if Check("docker") == nil || Check("gvisor") != nil {
		t.Fatal("runtime selection failed")
	}
	if err := startDocker(ctx, s); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if code, err := runDocker(ctx, s, Command{ID: "cmd", Argv: []string{"true"}}, nil, &out, os.Stderr); err != nil || code != 125 || out.String() != "hello" {
		t.Fatal(code, out.String(), err)
	}
	foreign.Store(true)
	if fenceDocker(ctx, s) == nil || removed.Load() {
		t.Fatal("fenced wrong target")
	}
	foreign.Store(false)
	for range 2 {
		if err := fenceDocker(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	srv.Close()
	if err := fenceDocker(ctx, s); err == nil || errors.Is(err, errMissing) {
		t.Fatal("daemon outage mistaken for absence")
	}
}

func sendPacket(w *bufio.ReadWriter, p packet) {
	b, _ := json.Marshal(p)
	b = append(b, '\n')
	// Split a JSON record across multiple Docker frames.
	for _, chunk := range [][]byte{b[:2], b[2:]} {
		var h [8]byte
		h[0] = 1
		binary.BigEndian.PutUint32(h[4:], uint32(len(chunk)))
		w.Write(h[:])
		w.Write(chunk)
	}
	w.Flush()
}

func TestNVIDIAComputeOnly(t *testing.T) {
	const uuid = "GPU-11111111-1111-1111-1111-111111111111"
	s := Spec{Backend: "gvisor", Project: "one", ID: "sb_a", Instance: "inst_1", Generation: 1, Workspace: t.TempDir(), GPU: []string{uuid}}
	config := createConfig(s)
	host := config["HostConfig"].(map[string]any)
	requests := host["DeviceRequests"].([]deviceRequest)
	var got inspection
	got.HostConfig.DeviceRequests = requests
	if !got.exactDevices(s.GPU) || got.exactDevices(nil) || got.exactDevices([]string{"another"}) {
		t.Fatal("unexpected GPU attachment")
	}
	if host["Runtime"] != "runsc" || host["NetworkMode"] != "none" || requests[0].Driver != "nvidia" || requests[0].Count != 0 {
		t.Fatal(config)
	}
	if fields := config["Env"].([]string); fields[0] != "NVIDIA_VISIBLE_DEVICES="+uuid || fields[1] != "NVIDIA_DRIVER_CAPABILITIES=compute" {
		t.Fatal(fields)
	}
	got.HostConfig.DeviceRequests[0].Capabilities[0] = append(got.HostConfig.DeviceRequests[0].Capabilities[0], "graphics")
	if got.exactDevices(s.GPU) {
		t.Fatal("graphics enabled")
	}
	got.HostConfig.DeviceRequests = gpuRequests(s.GPU)
	got.HostConfig.DeviceRequests[0].Count = -1
	if got.exactDevices(s.GPU) {
		t.Fatal("all attached")
	}
	ownerID := owner(s)
	s.GPU = nil
	if owner(s) == ownerID {
		t.Fatal("owner not bound to device")
	}
	cpu := createConfig(s)
	if len(cpu["HostConfig"].(map[string]any)["DeviceRequests"].([]deviceRequest)) != 0 || cpu["Env"].([]string)[0] != "NVIDIA_VISIBLE_DEVICES=void" {
		t.Fatal("CPU target inherited GPU")
	}
}
func TestDenyUnqualifiedGPUAtRuntime(t *testing.T) {
	for _, backend := range []string{"local", "docker", "gvisor"} {
		s := Spec{Backend: backend, Project: "one", ID: "sb_a", Instance: "inst_1", Generation: 1, Workspace: t.TempDir(), GPU: []string{"GPU-11111111-1111-1111-1111-111111111111"}}
		if Start(t.Context(), s) == nil {
			t.Fatal("unqualified Start succeeded")
		}
		if _, e := Run(t.Context(), s, Command{ID: "cmd", Argv: []string{"true"}}, nil, nil, nil); e == nil {
			t.Fatal("unqualified Run succeeded")
		}
	}
	for _, name := range []string{"NVIDIA_VISIBLE_DEVICES", "NVIDIA_DRIVER_CAPABILITIES", "CUDA_VISIBLE_DEVICES"} {
		if (Command{ID: "cmd", Argv: []string{"true"}, Env: map[string]string{name: "all"}}).Validate() == nil {
			t.Fatal("guest visibility override accepted")
		}
	}
}
