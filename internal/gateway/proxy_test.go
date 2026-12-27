package gateway

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const pkgURL = "https://" + fixtureHost + "/pkg"

type fixture struct {
	*Proxy
	client *http.Client
	dir    string
	audit  chan Decision
}

// Exercise an actual HTTP client, Unix socket, TLS interception, upstream
// certificate validation and server. Only the DNS/dial route is test-only.
func newFixture(t *testing.T, policy Policy, key []byte, secrets map[string]Secret, handler http.HandlerFunc, trusted bool) *fixture {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sbx-gw-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	root, pem, err := newAuthority()
	if err != nil {
		t.Fatal(err)
	}
	https := httptest.NewUnstartedServer(handler)
	https.TLS = root.tlsConfig(fixtureHost)
	https.Config.ErrorLog = log.New(io.Discard, "", 0)
	https.StartTLS()
	t.Cleanup(https.Close)
	plain := httptest.NewServer(handler)
	t.Cleanup(plain.Close)
	up := transport()
	up.TLSClientConfig.RootCAs = x509.NewCertPool()
	if trusted && !up.TLSClientConfig.RootCAs.AppendCertsFromPEM(pem) {
		t.Fatal("test CA")
	}
	up.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		var dialer net.Dialer
		switch addr {
		case fixtureHost + ":443":
			return dialer.DialContext(ctx, network, https.Listener.Addr().String())
		case fixtureHost + ":80":
			return dialer.DialContext(ctx, network, plain.Listener.Addr().String())
		}
		return nil, errDenied
	}
	audit := make(chan Decision, 64)
	p, err := start(dir, "project", 7, key, policy, secrets, up, func(d Decision) { audit <- d })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	cp := transport()
	cp.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: "private-proxy"})
	cp.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		return dialer.DialContext(ctx, "unix", filepath.Join(dir, "proxy.sock"))
	}
	cp.TLSClientConfig.RootCAs = x509.NewCertPool()
	cert, err := os.ReadFile(filepath.Join(dir, "ca.crt"))
	if err != nil || !cp.TLSClientConfig.RootCAs.AppendCertsFromPEM(cert) {
		t.Fatal("proxy CA")
	}
	return &fixture{p, &http.Client{Transport: cp, Timeout: 3 * time.Second}, dir, audit}
}

func (f *fixture) request(t *testing.T, method, target string, headers map[string]string, body string, want int) {
	t.Helper()
	req, err := http.NewRequest(method, target, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := f.client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, target, err)
	}
	defer res.Body.Close()
	result, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != want || bytes.Contains(result, []byte(synthetic)) {
		t.Fatalf("%s %s: status=%d want=%d read error=%v", method, target, res.StatusCode, want, err)
	}
}

func TestSecretInjectionAndRevocation(t *testing.T) {
	p, key, secrets := granted(t)
	var hits atomic.Int32
	var redirect atomic.Bool
	f := newFixture(t, p, key, secrets, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/pkg" || r.Header.Get("Authorization") != synthetic || r.TLS == nil || len(r.Header.Values("Authorization")) != 1 {
			t.Error("secret delivered incorrectly")
		}
		if redirect.Load() {
			http.Redirect(w, r, "/unrelated", http.StatusFound)
			return
		}
		io.WriteString(w, "package")
	}, true)
	header := map[string]string{"Authorization": "{{boxmyagent:pkg}}"}
	f.request(t, "GET", pkgURL, header, "", 200)
	select {
	case d := <-f.audit:
		out, err := json.Marshal(d)
		if err != nil || d.GrantID != p.Grants["pkg"].ID || d.Result != "allowed" || d.Generation != 7 ||
			bytes.Contains(out, []byte(synthetic)) || bytes.Contains(out, []byte("/pkg")) {
			t.Fatal("bad decision audit")
		}
	case <-time.After(time.Second):
		t.Fatal("missing audit")
	}
	for _, path := range []string{"/else", "/pkg?other=1", "/%70kg", "/pkg/.."} {
		f.request(t, "GET", "https://"+fixtureHost+path, header, "", 403)
	}
	f.request(t, "POST", pkgURL, header, "", 403)
	f.request(t, "GET", pkgURL, map[string]string{"X-Token": "{{boxmyagent:pkg}}"}, "", 403)
	f.request(t, "GET", pkgURL, map[string]string{"Authorization": "{{boxmyagent:pkg}}", "X-HTTP-Method-Override": "DELETE"}, "", 403)
	f.request(t, "GET", pkgURL, map[string]string{"Authorization": "Bearer {{boxmyagent:pkg}}"}, "", 403)
	f.request(t, "POST", pkgURL, nil, "{{boxmyagent:pkg}}", 403)
	f.request(t, "GET", pkgURL+"?secret=%7B%7Bboxmyagent%3Apkg%7D%7D", nil, "", 403)
	redirect.Store(true)
	f.request(t, "GET", pkgURL, header, "", 403)
	p.Revoke("pkg")
	f.Update(p, secrets)
	f.request(t, "GET", pkgURL, header, "", 403)
	if hits.Load() != 2 {
		t.Fatalf("unexpected destination requests: %d", hits.Load())
	}
}

func publicPolicy(t *testing.T) Policy {
	t.Helper()
	p := Offline()
	if err := p.SetNetwork("public", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.SetHTTP([]string{fixtureHost}, p.PolicyVersion); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPublicHTTPSAndExceptions(t *testing.T) {
	p := publicPolicy(t)
	var hits atomic.Int32
	f := newFixture(t, p, make([]byte, 32), nil, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/down":
			http.Redirect(w, r, "http://"+fixtureHost+"/pkg", 302)
		case "/jump":
			http.Redirect(w, r, "/pkg", 302)
		default:
			if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
				t.Error("inherited authorization")
			}
			io.WriteString(w, "ok")
		}
	}, true)
	httpOrigin := "http://" + fixtureHost
	httpsOrigin := "https://" + fixtureHost
	f.request(t, "GET", httpOrigin+"/pkg", nil, "", 200)
	f.request(t, "HEAD", httpOrigin+"/pkg", nil, "", 200)
	f.request(t, "GET", httpOrigin+"/jump", nil, "", 403)
	f.request(t, "GET", "http://other.example.org/path", nil, "", 403)
	f.request(t, "GET", httpOrigin+":443/pkg", nil, "", 403)
	f.request(t, "POST", httpOrigin+"/pkg", nil, "", 403)
	f.request(t, "GET", httpOrigin+"/pkg", nil, "body", 403)
	f.request(t, "GET", httpOrigin+"/pkg", map[string]string{"Cookie": "a=b"}, "", 403)
	f.request(t, "GET", httpOrigin+"/pkg", map[string]string{"Authorization": "fixture"}, "", 403)
	f.request(t, "GET", httpsOrigin+"/down", nil, "", 403)
	f.request(t, "GET", httpsOrigin+"/jump", map[string]string{"Cookie": "a=b", "Authorization": "fixture"}, "", 200)
	if err := p.SetHTTP(nil, p.PolicyVersion); err != nil {
		t.Fatal(err)
	}
	f.Update(p, nil)
	f.request(t, "GET", httpOrigin+"/pkg", nil, "", 403)
	f.request(t, "GET", pkgURL, nil, "", 200)
	if hits.Load() != 7 {
		t.Fatalf("unexpected upstream calls: %d", hits.Load())
	}
}

func TestHTTPStreamDeadlineAndRevocation(t *testing.T) {
	for _, mode := range []string{"expiry", "revoke", "close"} {
		t.Run(mode, func(t *testing.T) {
			p := publicPolicy(t)
			if mode == "expiry" {
				expiry := time.Now().Add(500 * time.Millisecond)
				p.HTTPExpiresAt = &expiry
			}
			ended := make(chan struct{})
			f := newFixture(t, p, make([]byte, 32), nil, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, "x")
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				close(ended)
			}, true)
			res, err := f.client.Get("http://" + fixtureHost + "/slow")
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var b [1]byte
			if _, err := io.ReadFull(res.Body, b[:]); err != nil || b[0] != 'x' {
				t.Fatal("stream never started", err)
			}
			switch mode {
			case "revoke":
				if err := p.SetHTTP(nil, p.PolicyVersion); err != nil {
					t.Fatal(err)
				}
				f.Update(p, nil)
			case "close":
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case <-ended:
			case <-time.After(1500 * time.Millisecond):
				t.Fatal("upstream stream not revoked")
			}
			if _, err := io.ReadAll(res.Body); err == nil {
				t.Fatal("partial download reported success")
			}
			if mode != "close" {
				f.request(t, "GET", "http://"+fixtureHost+"/slow", nil, "", 403)
			}
		})
	}
}

func TestRefuseBadTLSAndTunnels(t *testing.T) {
	p := publicPolicy(t)
	f := newFixture(t, p, make([]byte, 32), nil, func(w http.ResponseWriter, r *http.Request) { t.Error("unexpected request") }, false)
	f.request(t, "GET", pkgURL, nil, "", 403)
	for _, raw := range []string{
		"GET http://" + fixtureHost + "/ HTTP/1.1\r\nHost: evil.example.org\r\n\r\n",
		"CONNECT " + fixtureHost + ":80 HTTP/1.1\r\nHost: " + fixtureHost + ":80\r\n\r\n",
		"CONNECT 1.1.1.1:443 HTTP/1.1\r\nHost: 1.1.1.1:443\r\n\r\n",
		"GET http://" + fixtureHost + "/ HTTP/1.1\r\nHost: " + fixtureHost + "\r\nUpgrade: websocket\r\n\r\n",
	} {
		c := f.socket(t)
		io.WriteString(c, raw)
		reply, err := io.ReadAll(c)
		c.Close()
		if err != nil || !bytes.HasPrefix(reply, []byte("HTTP/1.1 403")) {
			t.Fatal("raw request was not denied")
		}
	}
	for _, mode := range []string{"plaintext", "sni", "host"} {
		c := f.socket(t)
		defer c.Close()
		fmt.Fprintf(c, "CONNECT %[1]s:443 HTTP/1.1\r\nHost: %[1]s:443\r\n\r\n", fixtureHost)
		if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != 200 {
			t.Fatal("CONNECT", err)
		}
		if mode == "plaintext" {
			io.WriteString(c, "GET / HTTP/1.1\r\nHost: "+fixtureHost+"\r\n\r\n")
			if out, err := io.ReadAll(c); err == nil && len(out) > 0 {
				t.Fatal("plaintext accepted")
			}
			continue
		}
		conf := f.client.Transport.(*http.Transport).TLSClientConfig.Clone()
		conf.ServerName = fixtureHost
		if mode == "sni" {
			conf.ServerName = "other.example.org"
		}
		tc := tls.Client(c, conf)
		err := tc.Handshake()
		if mode == "sni" {
			if err == nil {
				t.Fatal("mismatched SNI")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(tc, "GET / HTTP/1.1\r\nHost: other.example.org\r\n\r\n")
		if out, err := io.ReadAll(tc); err != nil || !bytes.HasPrefix(out, []byte("HTTP/1.1 403")) {
			t.Fatal("host mismatch")
		}
	}
}

func (f *fixture) socket(t *testing.T) net.Conn {
	t.Helper()
	c, err := net.Dial("unix", filepath.Join(f.dir, "proxy.sock"))
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(2 * time.Second))
	return c
}

func TestOnlyPublicAddresses(t *testing.T) {
	for _, a := range []string{"0.0.0.0", "10.0.0.2", "127.0.0.1", "169.254.169.254", "192.168.0.1", "100.64.0.1", "168.63.129.16", "224.0.0.1", "240.0.0.1", "::ffff:127.0.0.1", "fc00::1", "::1", "2001:db8::1", "2002:7f00:1::1", "64:ff9b::7f00:1", "fe80::1", "ff02::1", "3fff::1"} {
		if public(netip.MustParseAddr(a)) {
			t.Errorf("allowed %s", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "2606:4700:4700::1111"} {
		if !public(netip.MustParseAddr(a)) {
			t.Errorf("denied %s", a)
		}
	}
}

func TestPrivateListenerAndOfflineGate(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "sbx-gw-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	key := make([]byte, 32)
	startOffline := func() (*Proxy, error) { return Start(dir, "project", 7, key, Offline(), nil) }
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if p, err := startOffline(); err == nil {
		p.Close()
		t.Fatal("allowed non-private channel")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	p, err := startOffline()
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if duplicate, err := startOffline(); err == nil {
		duplicate.Close()
		t.Fatal("shared an instance listener")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatal("unexpected mount contents")
	}
	for _, e := range entries {
		st, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		switch e.Name() {
		case "proxy.sock":
			if st.Mode()&os.ModeSocket == 0 || st.Mode().Perm() != 0600 {
				t.Fatal("socket permissions")
			}
		case "ca.crt":
			cert, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if err != nil || bytes.Contains(cert, []byte("PRIVATE")) || !x509.NewCertPool().AppendCertsFromPEM(cert) {
				t.Fatal("bad trust root")
			}
		default:
			t.Fatal("unexpected file")
		}
	}
	f := fixture{dir: dir}
	c := f.socket(t)
	defer c.Close()
	fmt.Fprintf(c, "CONNECT %[1]s:443 HTTP/1.1\r\nHost: %[1]s:443\r\n\r\n", fixtureHost)
	out, err := io.ReadAll(c)
	if err != nil || !bytes.HasPrefix(out, []byte("HTTP/1.1 403")) {
		t.Fatal("offline gate")
	}
	if err := p.Close(); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("mount leaked")
	}
}

func TestWrongGenerationMissingSecretAndLateGrant(t *testing.T) {
	p, key, secrets := granted(t)
	f := newFixture(t, p, key, secrets, func(http.ResponseWriter, *http.Request) { t.Error("invalid credential sent") }, true)
	header := map[string]string{"Authorization": "{{boxmyagent:pkg}}"}
	g := p.Grants["pkg"]
	g.Generation++
	p.Grants["pkg"] = g
	p.PolicyVersion++
	f.Update(p, secrets)
	f.request(t, "GET", pkgURL, header, "", 403)
	g.Generation--
	p.Grants["pkg"] = g
	p.PolicyVersion++
	f.Update(p, nil)
	f.request(t, "GET", pkgURL, header, "", 403)
	g.ExpiresAt = time.Now().Add(-time.Second)
	p.Grants["pkg"] = g
	p.PolicyVersion++
	f.Update(p, secrets)
	f.request(t, "GET", pkgURL, header, "", 403)
}

func TestRevocationCancelsPendingTLS(t *testing.T) {
	p, key, secrets := granted(t)
	f := newFixture(t, p, key, secrets, func(http.ResponseWriter, *http.Request) { t.Error("request escaped revocation") }, true)
	c := f.socket(t)
	defer c.Close()
	fmt.Fprintf(c, "CONNECT %s:443 HTTP/1.0\r\n\r\n", fixtureHost)
	if res, err := http.ReadResponse(bufio.NewReader(c), nil); err != nil || res.StatusCode != 200 {
		t.Fatal("CONNECT", err)
	}
	p.Revoke("pkg")
	f.Update(p, secrets)
	if _, err := io.ReadAll(c); err != nil && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatal("connection left open", err)
	}
}

func TestAllDNSAnswersMustPass(t *testing.T) {
	locals := []net.Addr{&net.IPNet{IP: net.ParseIP("8.8.4.4"), Mask: net.CIDRMask(24, 32)}}
	ok := netip.MustParseAddr("1.1.1.1")
	if !permittedAnswers([]netip.Addr{ok}, locals) {
		t.Fatal("denied safe answer")
	}
	for _, ip := range []string{"169.254.169.254", "::ffff:10.0.1.2", "8.8.4.4", "::ffff:8.8.4.4"} {
		if permittedAnswers([]netip.Addr{ok, netip.MustParseAddr(ip)}, locals) {
			t.Fatalf("accepted mixed answer including %s", ip)
		}
	}
	if permittedAnswers(nil, locals) || permittedAnswers([]netip.Addr{ok}, nil) {
		t.Fatal("failed open")
	}
}
