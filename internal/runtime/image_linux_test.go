package runtime

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"boxmyagent/internal/gateway"
)

// This is a guest-image test, not a Docker or gVisor conformance result.
// Use a disposable Linux host with bwrap. Requires explicit opt-in for
// read-only downloads from the package repositories and GitHub.
func TestGuestImage(t *testing.T) {
	root := os.Getenv("BOXMYAGENT_ROOTFS")
	if root == "" {
		t.Skip("set BOXMYAGENT_ROOTFS to a reviewed unpacked image to test HTTPS packages")
	}
	if os.Geteuid() == 0 || !filepath.IsAbs(root) || root == "/" {
		t.Fatal("require non-root and a private image root")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	key := make([]byte, 32)
	rand.Read(key)
	policy := gateway.Offline()
	proxy, err := gateway.Start(dir, "test", 1, key, policy, nil, func(d gateway.Decision) { t.Log(d.Host, d.Result) })
	if err != nil {
		t.Fatal(err)
	}
	defer proxy.Close()
	owner := fmt.Sprintf("%064d", 1)
	cmd := exec.CommandContext(ctx, "/usr/bin/unshare", "--user", "--map-current-user", "--net", "/usr/bin/bwrap",
		"--die-with-parent", "--unshare-pid", "--as-pid-1", "--unshare-user", "--disable-userns", "--unshare-net", "--unshare-ipc", "--unshare-uts", "--cap-drop", "ALL", "--ro-bind", root, "/",
		"--dev", "/dev", "--proc", "/proc", "--tmpfs", "/tmp", "--tmpfs", "/workspace", "--ro-bind", dir, "/run/boxmyagent", "--chdir", "/workspace", "--new-session",
		"--clearenv", "--setenv", "PATH", "/usr/local/bin:/usr/bin:/bin", "--", "/usr/local/bin/boxmyagent-guest", owner, "true")
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		stdin.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	recv := json.NewDecoder(stdout)
	send := json.NewEncoder(stdin)
	check := func(name, script string) {
		t.Helper()
		session := rand.Text()
		if err := send.Encode(packet{Kind: "health", Session: session}); err != nil {
			t.Fatal(err)
		}
		var h packet
		if err := recv.Decode(&h); err != nil || h.Kind != "ready" || h.Session != session || h.Owner != owner {
			t.Fatal(name, "handshake", err)
		}
		c := Command{ID: name, Argv: []string{"sh", "-ec", script}}
		if err := send.Encode(packet{Kind: "exec", Session: session, Command: &c}); err != nil {
			t.Fatal(err)
		}
		if err := send.Encode(packet{Kind: "eof", Session: session}); err != nil {
			t.Fatal(err)
		}
		for {
			var p packet
			if err := recv.Decode(&p); err != nil || p.Session != session {
				t.Fatal(name, "read", err)
			}
			switch p.Kind {
			case "stdout", "stderr":
				t.Logf("%s %s", name, p.Data)
			case "exit":
				if p.Exit != 0 {
					t.Errorf("%s exit %d", name, p.Exit)
				}
				return
			default:
				t.Fatalf("unexpected %s", p.Kind)
			}
		}
	}
	deny := func(url string) string {
		return fmt.Sprintf(`if python -c 'import urllib.request; urllib.request.urlopen("%s", timeout=8)' 2>/dev/null; then exit 1; fi`, url)
	}
	check("offline", deny("https://github.com/"))
	if err := policy.SetNetwork("public", nil); err != nil {
		t.Fatal(err)
	}
	proxy.Update(policy, nil)
	check("private", `test "$(id -u)" != 0; test ! -r /proc/1/fd/0; test ! -w /proc/1/fd/1; if python -c 'import socket; socket.create_connection(("1.1.1.1",443),2)' 2>/dev/null; then exit 1; fi`)
	check("plaintext", deny("http://deb.debian.org/"))
	check("apt", "cd /tmp && apt-get download jq")
	check("pip", "python -m pip --disable-pip-version-check download --only-binary=:all: --no-cache-dir --no-deps --retries 0 -d /tmp six==1.17.0")
	check("git", "git ls-remote https://github.com/pallets/flask.git HEAD")
	if err := proxy.Close(); err != nil {
		t.Fatal(err)
	}
	check("outage", deny("https://github.com/"))
}
