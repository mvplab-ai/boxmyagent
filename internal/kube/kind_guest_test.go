package kube

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
	"github.com/gorilla/websocket"
)

// TestKindGuestStreams only exercises the real transport with trusted Pods.
// It never creates a provider qualification record or a CSI fencing proof.
func TestKindGuestStreams(t *testing.T) {
	dir := os.Getenv("BOXMYAGENT_KIND_DIR")
	if dir == "" {
		t.Skip("run proof/kubernetes/kind.sh --guests")
	}
	server := os.Getenv("BOXMYAGENT_KIND_SERVER")
	if !regexp.MustCompile(`^https://127\.0\.0\.1:[0-9]+$`).MatchString(server) {
		t.Fatal("require loopback kind server")
	}
	ca, err := os.ReadFile(filepath.Join(dir, "ca.pem"))
	must(t, err)
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		t.Fatal("invalid kind CA")
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	p := &Provider{cfg: Config{Server: server}, tls: tc, client: &http.Client{
		Transport: &http.Transport{TLSClientConfig: tc}, Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	defer cancel()
	input := bytes.Repeat([]byte("sample\n"), 18000)
	mirror := t.TempDir()
	must(t, os.WriteFile(filepath.Join(mirror, "input"), input, 0755))
	var previous string
	for _, ns := range []string{"guest-check-0", "guest-check-1"} {
		var b binding
		must(t, jsonFile(filepath.Join(dir, ns+".json"), &b))
		if b.Name != "guest" || b.Namespace != ns || b.PodUID == "" || b.PodUID == previous || b.Owner == "" {
			t.Fatal("missing or reused guest identity")
		}
		previous = b.PodUID
		pr := Project{TokenFile: filepath.Join(dir, ns)}
		i := &instance{binding: &b, Provider: p, pr: pr}
		other := "guest-check-0"
		if ns == other {
			other = "guest-check-1"
		}
		if status, _ := p.api(ctx, pr, "GET", "/api/v1/namespaces/"+other+"/pods/guest/attach", nil, nil); status != 403 {
			t.Fatalf("peer attach expected HTTP 403, got %d", status)
		}
		dial := func(stage string) *channel {
			t.Helper()
			t.Logf("%s attaching for %s", ns, stage)
			ch, err := i.dialGuest(ctx)
			if err != nil {
				t.Fatalf("%s %s: %v", ns, stage, err)
			}
			return ch
		}
		syncFiles := func(stage string, op exchange) {
			t.Helper()
			ch := dial(stage)
			defer ch.close()
			must(t, op(ctx, mirror, ch.session, ch.send, ch.recv))
		}
		// Send a real manifest and cut the first large content frame
		// mid-record. CRI keeps stdin open, including the unfinished prefix.
		broken := dial("interrupted push")
		cut := errors.New("intentional mid-record disconnect")
		send := func(raw []byte) error {
			var header struct{ Kind string }
			if err := json.Unmarshal(raw, &header); err != nil {
				return err
			}
			if header.Kind != "content" {
				return broken.send(raw)
			}
			if len(raw) < 4096 {
				return errors.New("expected a multi-message transfer")
			}
			if err := broken.conn.WriteMessage(websocket.BinaryMessage, append([]byte{0}, raw[:4095]...)); err != nil {
				return err
			}
			return cut
		}
		err := bridge.Push(ctx, mirror, broken.session, send, broken.recv)
		broken.close()
		if !errors.Is(err, cut) {
			t.Fatalf("did not interrupt the content stream: %v", err)
		}
		denied := dial("incomplete mirror refusal")
		must(t, denied.write(packet{Kind: "export"}))
		reply, err := denied.read()
		denied.close()
		if err != nil || reply.Kind != "error" {
			t.Fatal("guest exposed an incomplete import", err)
		}
		syncFiles("push", bridge.Push)
		ch := dial("execute")
		var stdout, stderr bytes.Buffer
		check := `set -eu
test "$(id -u)" = 10001
test ! -e /var/run/secrets/kubernetes.io/serviceaccount/token
test ! -r /proc/1/fd/0 && test ! -w /proc/1/fd/1
test -x input
test -z "${BOXMYAGENT_POD_UID:-}"
if [ "$1" = guest-check-0 ]; then test ! -e receipt; else test "$(cat receipt)" = guest-check-0; fi
cat >>receipt
cat input
echo diagnostic >&2
exit 17`
		cmd := rt.Command{ID: "cmd_kind", Argv: []string{"sh", "-c", check, "fixture", ns}}
		code, err := ch.run(cmd, strings.NewReader(ns+"\n"), &stdout, &stderr)
		ch.close()
		if err != nil || code != 17 || !bytes.Equal(input, stdout.Bytes()) || stderr.String() != "diagnostic\n" {
			t.Fatalf("%s command exit=%d stdout=%d stderr=%q err=%v", ns, code, stdout.Len(), stderr.String(), err)
		}
		syncFiles("pull", bridge.Pull)
		receipt, err := os.ReadFile(filepath.Join(mirror, "receipt"))
		must(t, err)
		want := "guest-check-0\n"
		if ns == "guest-check-1" {
			want += "guest-check-1\n"
		}
		if string(receipt) != want {
			t.Fatal("receipt missing or duplicated")
		}
		// Lose the exit frame after observing a durable append. Reconnect
		// only to export the workspace, without resubmitting the command.
		lost := dial("lose exit response")
		i.Dirty = true
		once := rt.Command{ID: "cmd_once", Argv: []string{"sh", "-ec",
			`echo "$1" >> once; sync once; echo recorded; sleep 1`, "fixture", ns}}
		must(t, lost.write(packet{Kind: "exec", Command: &once}))
		must(t, lost.write(packet{Kind: "eof"}))
		ack, err := lost.read()
		lost.close()
		if err != nil || ack.Kind != "stdout" || string(ack.Data) != "recorded\n" {
			t.Fatal("command did not acknowledge the write", err)
		}
		syncFiles("recover lost exit", bridge.Pull)
		i.Dirty = false
		data, err := os.ReadFile(filepath.Join(mirror, "once"))
		must(t, err)
		if string(data) != want {
			t.Fatal("unconfirmed command was lost or duplicated")
		}
		t.Logf("%s recovered partial upload and lost exit with exactly one additional receipt", ns)
		t.Logf("%s passed peer denial, UID-bound reconnect, %d bytes, stdin, stderr, exit 17 and receipt", ns, len(input))
	}
}
