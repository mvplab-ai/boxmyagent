package runtime

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"boxmyagent/internal/gpu"
)

// Speak only to the local daemon. An inherited DOCKER_HOST must never redirect
// a request (including local mount paths) to another machine.
var daemon = "/var/run/docker.sock"

const api = "http://docker/v1.48"

func dialEngine(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", daemon)
}

var engine = &http.Client{Transport: &http.Transport{DialContext: dialEngine}, Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

var errMissing = errors.New("container absent")

func call(ctx context.Context, method, path string, body, dest any) error {
	var in io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		in = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, api+path, in)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := engine.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		// Distinguish an absent container from an unsupported API, daemon
		// outage, socket proxy error or missing image.
		var failure struct{ Message string }
		if json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&failure) == nil && strings.HasPrefix(failure.Message, "No such container: ") {
			return errMissing
		}
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return fmt.Errorf("Docker Engine %s returned %s", method, res.Status)
	}
	if dest == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(res.Body, 2<<20)).Decode(dest)
}

func engineRuntime(name string) string {
	if name == "gvisor" {
		return "runsc"
	}
	return "runc"
}

func Check(name string) error {
	switch name {
	case "local":
		return checkLocal()
	case "docker", "gvisor":
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		var info struct {
			OSType                              string
			Runtimes                            map[string]json.RawMessage
			MemoryLimit, PidsLimit, CpuCfsQuota bool
		}
		if err := call(ctx, "GET", "/info", nil, &info); err != nil {
			return err
		}
		if info.OSType != "linux" || info.Runtimes[engineRuntime(name)] == nil || !info.MemoryLimit || !info.PidsLimit || !info.CpuCfsQuota {
			return errors.New("requested Docker runtime or host limits unavailable")
		}
		return nil
	default:
		return errors.New("unsupported or unverified sandbox provider")
	}
}

var imageDigest = regexp.MustCompile(`^([a-z0-9][a-z0-9./:_-]*@)?sha256:[a-f0-9]{64}$`)
var containerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func owner(s Spec) string {
	extra := ""
	if len(s.GPU) > 0 {
		extra = "\x00gpu:" + strings.Join(s.GPU, ",")
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.Project+"\x00"+s.ID+"\x00"+strconv.Itoa(s.Generation)+"\x00"+s.Backend+"\x00"+s.Workspace+"\x00"+s.Instance+extra)))
}

// Keep the name stable across generations. A stale or foreign writer
// occupying this name is a conflict, never an invitation to delete it.
func containerName(s Spec) string { return "boxmyagent-" + s.ID }

type deviceRequest struct {
	Driver       string
	Count        int
	DeviceIDs    []string
	Capabilities [][]string
	Options      map[string]string
}

func gpuRequests(uuids []string) []deviceRequest {
	if len(uuids) == 0 {
		return nil
	}
	return []deviceRequest{{Driver: "nvidia", DeviceIDs: uuids, Capabilities: [][]string{{"gpu", "compute"}}}}
}

// Verify the daemon kept the requested set and did not grant any additional
// device, driver capability, raw device mount or broad cgroup device rule.
func (i inspection) exactDevices(want []string) bool {
	h := i.HostConfig
	if len(h.Devices) > 0 || len(h.DeviceCgroupRules) > 0 {
		return false
	}
	if len(want) == 0 {
		return len(h.DeviceRequests) == 0
	}
	if len(h.DeviceRequests) != 1 {
		return false
	}
	req := h.DeviceRequests[0]
	return req.Driver == "nvidia" && req.Count == 0 && len(req.Options) == 0 && slices.Equal(req.DeviceIDs, want) && len(req.Capabilities) == 1 && slices.Equal(req.Capabilities[0], []string{"gpu", "compute"})
}

type inspection struct {
	ID         string
	Config     struct{ Labels map[string]string }
	State      struct{ Running bool }
	HostConfig struct {
		Runtime, NetworkMode       string
		Privileged, ReadonlyRootfs bool
		DeviceRequests             []deviceRequest
		Devices                    []json.RawMessage
		DeviceCgroupRules          []string
	}
}

func inspect(ctx context.Context, s Spec) (inspection, error) {
	var i inspection
	if err := call(ctx, "GET", "/containers/"+containerName(s)+"/json", nil, &i); err != nil {
		return i, err
	}
	if !containerID.MatchString(i.ID) || i.Config.Labels["boxmyagent.owner"] != owner(s) {
		return i, errors.New("container identity mismatch; quarantine required")
	}
	return i, nil
}

func fenceDocker(ctx context.Context, s Spec) error {
	i, err := inspect(ctx, s)
	if errors.Is(err, errMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = call(ctx, "DELETE", "/containers/"+i.ID+"?force=1&v=1", nil, nil); err != nil && !errors.Is(err, errMissing) {
		return err
	}
	if _, err = inspect(ctx, s); errors.Is(err, errMissing) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("container still present after removal")
}

func checkDisk(s Spec) error {
	var ws syscall.Statfs_t
	if s.DiskMB <= 0 || syscall.Statfs(s.Workspace, &ws) != nil || ws.Bsize <= 0 || ws.Blocks == 0 || ws.Blocks > (uint64(s.DiskMB)<<20)/uint64(ws.Bsize) {
		return errors.New("provide a quota-backed workspace filesystem bounded by disk_mb")
	}
	if s.Cache != "" {
		var cache syscall.Statfs_t
		if syscall.Statfs(s.Cache, &cache) != nil || cache.Fsid != ws.Fsid {
			return errors.New("cache must share the workspace quota")
		}
	}
	return nil
}

func createConfig(s Spec) map[string]any {
	var mounts []map[string]any
	for _, m := range []struct {
		src, dst string
		ro       bool
	}{{s.Workspace, "/workspace", false}, {s.Cache, "/cache", false}, {s.Gateway, "/run/boxmyagent", true}} {
		if m.src != "" {
			mounts = append(mounts, map[string]any{"Type": "bind", "Source": m.src, "Target": m.dst, "ReadOnly": m.ro, "BindOptions": map[string]any{"NonRecursive": true}})
		}
	}
	visible := "void"
	if len(s.GPU) > 0 {
		visible = strings.Join(s.GPU, ",")
	}
	return map[string]any{
		"Env":   []string{"NVIDIA_VISIBLE_DEVICES=" + visible, "NVIDIA_DRIVER_CAPABILITIES=compute"},
		"User":  fmt.Sprintf("%d:%d", os.Geteuid(), os.Getegid()),
		"Image": s.Image, "WorkingDir": "/workspace", "OpenStdin": true, "StdinOnce": false,
		"Entrypoint": []string{"/usr/local/bin/boxmyagent-guest"}, "Cmd": []string{owner(s), strconv.FormatBool(s.Gateway != "")},
		"Healthcheck": map[string]any{"Test": []string{"NONE"}},
		"Labels":      map[string]string{"boxmyagent.owner": owner(s), "boxmyagent.sandbox": s.ID, "boxmyagent.instance": s.Instance, "boxmyagent.generation": strconv.Itoa(s.Generation)},
		"HostConfig": map[string]any{
			"DeviceRequests": gpuRequests(s.GPU),
			"Runtime":        engineRuntime(s.Backend), "ReadonlyRootfs": true, "NetworkMode": "none", "CapDrop": []string{"ALL"}, "SecurityOpt": []string{"no-new-privileges=true"},
			"NanoCpus": int64(s.CPU) * 1e9, "Memory": int64(s.MemoryMB) << 20, "MemorySwap": int64(s.MemoryMB) << 20, "PidsLimit": 256,
			"Tmpfs":  map[string]string{"/tmp": "nosuid,nodev,size=128m,mode=1777"},
			"Mounts": mounts, "LogConfig": map[string]string{"Type": "none"},
		},
	}
}

func startDocker(ctx context.Context, s Spec) error {
	if !imageDigest.MatchString(s.Image) || s.CPU <= 0 || s.MemoryMB <= 0 {
		return errors.New("require a digest-pinned image and positive CPU and memory limits")
	}
	if err := checkDisk(s); err != nil {
		return err
	}
	var created struct {
		ID       string
		Warnings []string
	}
	if err := call(ctx, "POST", "/containers/create?name="+containerName(s), createConfig(s), &created); err != nil {
		return err
	}
	clean := true
	defer func() {
		if clean {
			_ = fenceDocker(context.Background(), s)
		}
	}()
	if !containerID.MatchString(created.ID) || len(created.Warnings) > 0 {
		return errors.New("unverified Docker creation or limits")
	}
	if err := call(ctx, "POST", "/containers/"+created.ID+"/start", nil, nil); err != nil {
		return err
	}
	_, err := session(ctx, s, Command{}, nil, nil, nil)
	if err == nil && len(s.GPU) > 0 {
		err = verifyGPU(ctx, s)
	}
	clean = err != nil
	return err
}

func verifyGPU(ctx context.Context, s Spec) error {
	timeout, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	probe := Command{ID: "probe_" + rand.Text(), Cwd: ".", Argv: gpu.Workload(s.GPU)}
	var result bytes.Buffer
	code, err := session(timeout, s, probe, nil, &result, io.Discard)
	if err != nil || code != 0 || result.String() != "boxmyagent-device-check-ok\n" {
		return errors.New("failed in-guest device isolation or CUDA check")
	}
	return nil
}

// QualifyGPU runs only the fixed non-root probes against a reviewed local
// image. No caller-supplied workload can use this path to bypass admission.
// A missing cleanup confirmation invalidates the entire trial.
func QualifyGPU(ctx context.Context, image, work string, diskMB int) (gpu.Evidence, error) {
	var proof gpu.Evidence
	if err := Check("gvisor"); err != nil {
		return proof, err
	}
	host, err := gpu.Probe(ctx)
	if err != nil {
		return proof, err
	}
	run := func(ids []string) error {
		dir, e := os.MkdirTemp(work, "boxmyagent-nvproxy-")
		if e != nil {
			return e
		}
		defer os.Remove(dir)
		s := Spec{ID: "verify_" + rand.Text(), Instance: rand.Text(), Project: "qualification", Backend: "gvisor", Image: image, GPU: ids, Workspace: dir, Generation: 1, CPU: 1, MemoryMB: 2048, DiskMB: diskMB}
		if e = s.validate(); e != nil {
			return e
		}
		e = startDocker(ctx, s)
		if e == nil && len(ids) == 0 {
			e = verifyGPU(ctx, s)
		}
		fence, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		return errors.Join(e, fenceDocker(fence, s))
	}
	if err = run(nil); err != nil {
		return proof, err
	}
	verified := make([]string, 0, len(host.Cards))
	for _, d := range host.Cards {
		if err = run([]string{d.UUID}); err != nil {
			return proof, err
		}
		verified = append(verified, d.UUID)
	}
	if len(verified) > 1 {
		if err = run(verified); err != nil {
			return proof, err
		}
	}
	after, err := gpu.Probe(ctx)
	if err != nil {
		return proof, err
	}
	proof = gpu.Evidence{Version: 1, TestedAt: time.Now().UTC(), Image: image, Host: host, Verified: verified, CPUIsolated: true}
	if _, err = proof.Check(after, image, time.Now()); err != nil {
		return gpu.Evidence{}, err
	}
	return proof, nil
}

// Non-TTY Docker attach multiplexes stdout in length-prefixed chunks.
// Only the guest agent may emit frames. Workload bytes are JSON payloads.
type dockerStream struct {
	r         io.Reader
	remaining uint32
}

func (d *dockerStream) Read(b []byte) (int, error) {
	for d.remaining == 0 {
		var h [8]byte
		if _, err := io.ReadFull(d.r, h[:]); err != nil {
			return 0, err
		}
		if h[0] != 1 || h[1] != 0 || h[2] != 0 || h[3] != 0 {
			return 0, errors.New("invalid guest stream")
		}
		d.remaining = binary.BigEndian.Uint32(h[4:])
	}
	n, err := d.r.Read(b[:min(len(b), int(d.remaining))])
	d.remaining -= uint32(n)
	return n, err
}

func session(ctx context.Context, s Spec, c Command, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	i, err := inspect(ctx, s)
	if err != nil {
		return -1, err
	}
	if !i.exactDevices(s.GPU) || !i.State.Running || i.HostConfig.Runtime != engineRuntime(s.Backend) || i.HostConfig.NetworkMode != "none" || i.HostConfig.Privileged || !i.HostConfig.ReadonlyRootfs {
		return -1, errors.New("unverified container isolation")
	}
	conn, err := dialEngine(ctx, "", "")
	if err != nil {
		return -1, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	req, _ := http.NewRequest("POST", api+"/containers/"+i.ID+"/attach?stream=1&stdin=1&stdout=1&stderr=0", nil)
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err := req.Write(conn); err != nil {
		return -1, err
	}
	buffer := bufio.NewReader(conn)
	res, err := http.ReadResponse(buffer, req)
	if err != nil {
		return -1, err
	}
	if res.StatusCode != 101 {
		return -1, errors.New("Docker attach unavailable")
	}
	frames := bufio.NewScanner(&dockerStream{r: buffer})
	frames.Buffer(nil, 1<<20)
	nonce := rand.Text()
	send := json.NewEncoder(conn)
	if err := send.Encode(packet{Kind: "health", Session: nonce}); err != nil {
		return -1, err
	}
	var response packet
	if !frames.Scan() || json.Unmarshal(frames.Bytes(), &response) != nil || response.Kind != "ready" || response.Session != nonce || response.Owner != owner(s) {
		return -1, errors.New("guest handshake failed")
	}
	if c.ID == "" {
		return 0, nil
	}
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if err := send.Encode(packet{Kind: "exec", Session: nonce, Command: &c}); err != nil {
		return -1, err
	}
	conn.SetDeadline(time.Time{})
	go func() {
		if stdin != nil {
			b := make([]byte, 8192)
			for {
				n, err := stdin.Read(b)
				if n > 0 && send.Encode(packet{Kind: "input", Session: nonce, Data: b[:n]}) != nil {
					return
				}
				if err != nil {
					break
				}
			}
		}
		_ = send.Encode(packet{Kind: "eof", Session: nonce})
	}()
	for frames.Scan() {
		var p packet
		if err := json.Unmarshal(frames.Bytes(), &p); err != nil || p.Session != nonce {
			return -1, errors.New("unverified guest response")
		}
		switch p.Kind {
		case "stdout":
			_, err = stdout.Write(p.Data)
		case "stderr":
			_, err = stderr.Write(p.Data)
		case "exit":
			return p.Exit, nil
		default:
			return -1, errors.New("guest rejected command")
		}
		if err != nil {
			return -1, err
		}
	}
	return -1, errors.New("guest control channel lost")
}

func runDocker(ctx context.Context, s Spec, c Command, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	lock, err := lockWorkspace(s)
	if err != nil {
		return -1, err
	}
	defer lock.Close()
	code, err := session(ctx, s, c, stdin, stdout, stderr)
	if err != nil {
		// A dropped attach stream is not evidence that the workload stopped.
		// Never reconnect by sending Exec again.
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		err = errors.Join(err, fenceDocker(context.Background(), s))
	}
	return code, err
}
