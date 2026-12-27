package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"boxmyagent/internal/bridge"
)

const testOwner = "0f0011000f0011000f0011000f0011000f0011000f0011000f0011000f001100"

type channel struct {
	in  io.Writer
	out *bufio.Scanner
}

func newChannel(in io.Writer, out io.Reader) channel {
	sc := bufio.NewScanner(out)
	sc.Buffer(nil, 1<<20)
	return channel{in, sc}
}
func (c channel) send(data []byte) error {
	_, err := c.in.Write(append(data, '\n'))
	return err
}
func (c channel) recv() ([]byte, error) {
	if !c.out.Scan() {
		if err := c.out.Err(); err != nil {
			return nil, err
		}
		return nil, io.EOF
	}
	return c.out.Bytes(), nil
}
func (c channel) put(t *testing.T, p packet) {
	t.Helper()
	if err := json.NewEncoder(c.in).Encode(p); err != nil {
		t.Fatal(err)
	}
}
func (c channel) get(t *testing.T) packet {
	t.Helper()
	data, e := c.recv()
	if e != nil {
		t.Fatal(e)
	}
	var p packet
	if e = json.Unmarshal(data, &p); e != nil {
		t.Fatal(e)
	}
	return p
}
func (c channel) health(t *testing.T, nonce string) {
	t.Helper()
	c.put(t, packet{Kind: "health", Session: nonce})
	ack := c.get(t)
	if ack.Owner != testOwner || ack.PodUID != "pod-one" || ack.Session != nonce || ack.Kind != "ready" {
		t.Fatal("guest identity mismatch")
	}
}
func TestGuestReconnectTransfer(t *testing.T) {
	host, guest := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(host, "test"), []byte("source"), 0644); err != nil {
		t.Fatal(err)
	}
	r1, w1 := io.Pipe()
	r2, w2 := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- serveWorkspace(testOwner, "pod-one", guest, false, r1, w2); w2.Close(); r1.Close() }()
	defer w1.Close()
	defer r2.Close()
	stop := time.AfterFunc(6*time.Second, func() { w1.Close(); r2.Close() })
	defer stop.Stop()
	c := newChannel(w1, r2)
	c.health(t, "incomplete")
	c.put(t, packet{Kind: "import", Session: "incomplete"})
	// An interrupted import cannot make an uncommitted partial tree visible.
	c.health(t, "blocked")
	c.put(t, packet{Kind: "export", Session: "blocked"})
	if c.get(t).Kind != "error" {
		t.Fatal("unverified export")
	}
	c.health(t, "push")
	if err := bridge.Push(t.Context(), host, "push", c.send, c.recv); err != nil {
		t.Fatal(err)
	}
	if b, e := os.ReadFile(filepath.Join(guest, "test")); e != nil || string(b) != "source" {
		t.Fatal("push missing")
	}
	if e := os.WriteFile(filepath.Join(guest, "generated"), []byte("report"), 0644); e != nil {
		t.Fatal(e)
	}
	c.health(t, "pull")
	if e := bridge.Pull(t.Context(), host, "pull", c.send, c.recv); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(host, "generated")); e != nil || string(b) != "report" {
		t.Fatal("pull missing")
	}
	w1.Close()
	if e := <-done; e != nil {
		t.Fatal(e)
	}
}

func TestGuestRejectBeforeMirror(t *testing.T) {
	var in, out bytes.Buffer
	enc := json.NewEncoder(&in)
	enc.Encode(packet{Kind: "health", Session: "s"})
	enc.Encode(packet{Kind: "exec", Session: "s", Command: &Command{ID: "cmd", Argv: []string{"/bin/true"}}})
	if err := serveWorkspace(testOwner, "pod-one", t.TempDir(), false, &in, &out); err == nil || err.Error() != "unavailable command" {
		t.Fatal("execution without initial transfer")
	}
}

// Run this only on the unprivileged Linux host with the built PID 1 image.
// Its private mount, network, PID and user namespaces are fresh per test.
func TestGuestBridgeLinux(t *testing.T) {
	binary := os.Getenv("BOXMYAGENT_BRIDGE_GUEST")
	if binary == "" {
		t.Skip("set BOXMYAGENT_BRIDGE_GUEST to the compiled Linux PID 1 executable")
	}
	if !filepath.IsAbs(binary) || os.Geteuid() == 0 {
		t.Fatal("use absolute binary path and unprivileged UID")
	}
	host, guest := t.TempDir(), t.TempDir()
	src := bytes.Repeat([]byte("offline command\n"), 6000)
	if err := os.WriteFile(filepath.Join(host, "source"), src, 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/unshare", "--user", "--map-current-user", "--net", "/usr/bin/bwrap",
		"--die-with-parent", "--unshare-pid", "--as-pid-1", "--unshare-user", "--disable-userns", "--unshare-ipc", "--unshare-uts", "--cap-drop", "ALL",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib", "--ro-bind-try", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--symlink", "usr/bin", "/bin",
		"--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--new-session", "--bind", guest, "/workspace", "--chdir", "/workspace",
		"--clearenv", "--setenv", "PATH", "/usr/bin:/bin", "--setenv", "BOXMYAGENT_POD_UID", "pod-one", "--ro-bind", binary, "/guest", "--", "/guest", testOwner, "false")
	cmd.Stderr = os.Stderr
	stdin, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	stdout, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { stdin.Close(); cancel(); cmd.Wait() }()
	c := newChannel(stdin, stdout)
	c.health(t, "s0")
	if e = bridge.Push(ctx, host, "s0", c.send, c.recv); e != nil {
		t.Fatal(e)
	}
	c.health(t, "s1")
	script := `test ! -r /proc/1/fd/0 && test ! -w /proc/1/fd/1 || exit 4
 test -z "$BOXMYAGENT_POD_UID" || exit 5
 mkdir -p reports
 cp source reports/result
 chmod +x source
 printf '{"Kind":"exit"}'
 `
	c.put(t, packet{Kind: "exec", Session: "s1", Command: &Command{ID: "cmd_one", Argv: []string{"/bin/sh", "-ec", script}}})
	c.put(t, packet{Kind: "eof", Session: "s1"})
	var output strings.Builder
	for {
		p := c.get(t)
		if p.Session != "s1" {
			t.Fatal("stale owner")
		}
		if p.Kind == "exit" {
			if p.Exit != 0 {
				t.Fatal(p.Exit)
			}
			break
		}
		if p.Kind != "stdout" {
			t.Fatal(p.Kind)
		}
		output.Write(p.Data)
	}
	if output.String() != `{"Kind":"exit"}` {
		t.Fatal("control channel affected by process output")
	}
	c.health(t, "s2")
	if e = bridge.Pull(ctx, host, "s2", c.send, c.recv); e != nil {
		t.Fatal(e)
	}
	if b, e := os.ReadFile(filepath.Join(host, "reports", "result")); e != nil || !bytes.Equal(src, b) {
		t.Fatal("artifact not transferred")
	}
	if st, e := os.Stat(filepath.Join(host, "source")); e != nil || st.Mode().Perm()&0111 == 0 {
		t.Fatal("mode change missing")
	}
	c.health(t, "s3")
	if e = bridge.Push(ctx, host, "s3", c.send, c.recv); e != nil {
		t.Fatal(e)
	}
	c.health(t, "s4")
}

// Kubernetes may keep stdin open across WebSocket sessions. An interrupted
// frame and a new health handshake can then arrive on the same line.
func TestGuestInterruptedControlLine(t *testing.T) {
	for _, tc := range []struct {
		name   string
		prefix string
	}{
		{"transfer", "{\"Kind\":\"import\",\"Session\":\"old\"}\n{\"Kind\":\"manifest\",\"Data\":\"broken"},
		{"exec_without_newline", "{\"Kind\":\"exec\",\"Session\":\"old\",\"Command\":{\"ID\":\"old\",\"Argv\":[\"true\"]}}"},
		{"truncated_health", "\t{\"Kind\":\"health\",\"Sess"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var in, out bytes.Buffer
			in.WriteString("{\"Kind\":\"health\",\"Session\":\"old\"}\n")
			in.WriteString(tc.prefix)
			in.WriteString("\t{\"Kind\":\"health\",\"Session\":\"fresh\"}\n")
			in.WriteString("{\"Kind\":\"export\",\"Session\":\"fresh\"}\n")
			if err := serveWorkspace(testOwner, "pod-one", t.TempDir(), false, &in, &out); err != nil {
				t.Fatal(err)
			}
			c := newChannel(io.Discard, &out)
			if c.get(t).Session != "old" {
				t.Fatal("old handshake")
			}
			p := c.get(t)
			if p.Kind != "ready" || p.Session != "fresh" || p.PodUID != "pod-one" {
				t.Fatal("missing fresh handshake", p.Kind)
			}
			if p := c.get(t); p.Kind != "error" || p.Session != "fresh" {
				t.Fatal("export allowed without a mirror")
			}
		})
	}
}

func TestGuestResyncOnlyForPodHealth(t *testing.T) {
	for _, tc := range []struct{ pod, suffix string }{
		{"", "{\"Kind\":\"health\",\"Session\":\"fresh\"}"},
		{"pod-one", "{\"Kind\":\"exec\",\"Session\":\"fresh\"}"},
		{"pod-one", "{\"Kind\":\"health\",\"Session\":\"fresh\",\"Command\":{}}"},
	} {
		var out bytes.Buffer
		err := serveWorkspace(testOwner, tc.pod, t.TempDir(), false, strings.NewReader("partial\t"+tc.suffix+"\n"), &out)
		if err == nil || out.Len() != 0 {
			t.Fatal("accepted invalid resynchronization")
		}
	}
}
