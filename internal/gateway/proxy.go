package gateway

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Decision is the complete gateway audit surface. Project, sandbox and live
// instance come from the controller-owned callback, never from client headers.
type Decision struct {
	RequestID     string     `json:"request_id"`
	Host          string     `json:"host"`
	Scheme        string     `json:"scheme"`
	GrantID       string     `json:"grant_id,omitempty"`
	Result        string     `json:"result"`
	PolicyVersion int        `json:"policy_version"`
	Generation    int        `json:"generation"`
	ExpiresAt     *time.Time `json:"expires_at,omitempty"`
}

type rules struct {
	Policy
	secrets map[string]Secret
}

func snapshot(p Policy, secrets map[string]Secret) rules {
	p.AllowedHosts = slices.Clone(p.AllowedHosts)
	p.HTTPHosts = slices.Clone(p.HTTPHosts)
	p.Grants = maps.Clone(p.Grants)
	if p.HTTPExpiresAt != nil {
		expiry := *p.HTTPExpiresAt
		p.HTTPExpiresAt = &expiry
	}
	secrets = maps.Clone(secrets)
	for n, s := range secrets {
		s.AllowedHosts = slices.Clone(s.AllowedHosts)
		s.AllowedHeaders = slices.Clone(s.AllowedHeaders)
		secrets[n] = s
	}
	return rules{p, secrets}
}

// Proxy serves one private Unix socket for exactly one live instance. A new
// instance, even of the same sandbox, must get a new directory and listener.
type Proxy struct {
	listener   net.Listener
	caPath     string
	ca         *authority
	project    string
	generation int
	key        []byte
	upstream   http.RoundTripper
	audit      []func(Decision)

	mu      sync.Mutex
	current rules
	active  map[net.Conn]context.CancelFunc
	closed  bool
}

// Start requires an empty, private directory. Mount only this directory
// read-only inside the instance. No stale listener is replaced on startup.
func Start(dir, project string, generation int, key []byte, policy Policy, secrets map[string]Secret, audit ...func(Decision)) (*Proxy, error) {
	return start(dir, project, generation, key, policy, secrets, transport(), audit...)
}

func start(dir, project string, generation int, key []byte, policy Policy, secrets map[string]Secret, upstream http.RoundTripper, audit ...func(Decision)) (*Proxy, error) {
	if project == "" || generation < 1 || len(key) != 32 || policy.PolicyVersion < 1 {
		return nil, errors.New("invalid gateway identity, key or policy version")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
		return nil, errors.New("gateway directory must be private (0700)")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		return nil, errors.New("gateway directory must be empty")
	}
	ca, pem, err := newAuthority()
	if err != nil {
		return nil, err
	}
	caPath := filepath.Join(dir, "ca.crt")
	f, err := os.OpenFile(caPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	_, err = f.Write(pem)
	err = errors.Join(err, f.Close())
	if err != nil {
		os.Remove(caPath)
		return nil, err
	}
	path := filepath.Join(dir, "proxy.sock")
	listener, err := net.Listen("unix", path)
	if err != nil {
		os.Remove(caPath)
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		listener.Close()
		os.Remove(caPath)
		return nil, err
	}
	p := &Proxy{
		listener: listener, caPath: caPath, ca: ca, project: project, generation: generation, key: slices.Clone(key),
		upstream: upstream, audit: audit, current: snapshot(policy, secrets), active: make(map[net.Conn]context.CancelFunc),
	}
	go p.serve()
	return p, nil
}

// Update atomically swaps the policy and revokes all previous connections,
// including downloads, open CONNECT handshakes and in-flight secret use.
func (p *Proxy) Update(policy Policy, secrets map[string]Secret) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	if policy.PolicyVersion < p.current.PolicyVersion {
		policy = Offline()
		policy.PolicyVersion = p.current.PolicyVersion
	}
	p.current = snapshot(policy, secrets)
	p.disconnect()
}

func (p *Proxy) disconnect() {
	for conn, cancel := range p.active {
		cancel()
		conn.Close()
	}
}

func (p *Proxy) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return nil
	}
	p.closed = true
	p.disconnect()
	return errors.Join(p.listener.Close(), os.Remove(p.caPath))
}

func (p *Proxy) serve() {
	for {
		conn, err := p.listener.Accept()
		if err != nil {
			p.Close()
			return
		}
		p.mu.Lock()
		if p.closed || len(p.active) >= 16 {
			conn.Close()
			p.mu.Unlock()
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		p.active[conn] = cancel
		r := p.current
		p.mu.Unlock()
		go func() {
			defer func() {
				cancel()
				conn.Close()
				p.mu.Lock()
				delete(p.active, conn)
				p.mu.Unlock()
			}()
			p.handle(ctx, conn, r)
		}()
	}
}

func (p *Proxy) record(d Decision) {
	for _, audit := range p.audit {
		if audit != nil {
			audit(d)
		}
	}
}

func deny(w io.Writer, code string) {
	fmt.Fprintf(w, "HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: %d\r\n\r\n%s", len(code), code)
}

// One parsed request per connection. CONNECT only negotiates inspected HTTP
// over TLS, never a byte tunnel. Errors crossing the guest boundary are fixed
// strings, not the upstream error (which could contain URLs or credentials).
func (p *Proxy) handle(ctx context.Context, conn net.Conn, r rules) {
	var id [16]byte
	rand.Read(id[:])
	d := Decision{
		RequestID: "gw_" + hex.EncodeToString(id[:]), PolicyVersion: r.PolicyVersion,
		Generation: p.generation, Scheme: "http", Result: "http_denied",
	}
	defer func() { p.record(d) }()
	conn.SetDeadline(time.Now().Add(20 * time.Second))
	req, err := readRequest(conn)
	if err != nil {
		deny(conn, d.Result)
		return
	}
	if req.Method == http.MethodConnect {
		d.Scheme, d.Result = "https", "https_denied"
		d.Host = hostname(req.Host, "443")
		if !r.httpsAllowed(d.Host) || !connectOK(req) {
			deny(conn, d.Result)
			return
		}
		if _, err := io.WriteString(conn, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
			return
		}
		t := tls.Server(conn, p.ca.tlsConfig(d.Host))
		if err := t.HandshakeContext(ctx); err != nil {
			return
		}
		defer t.Close()
		conn = t
		req, err = readRequest(t)
		if err != nil || hostname(req.Host, "443") != d.Host || req.URL.IsAbs() || req.URL.Host != "" {
			deny(conn, d.Result)
			return
		}
	} else {
		d.Host = hostname(req.Host, "80")
		if !r.httpAllowed(d.Host) || !downloadOK(req) {
			deny(conn, d.Result)
			return
		}
		d.ExpiresAt = r.HTTPExpiresAt
	}
	if !p.prepare(req, r, &d) {
		deny(conn, d.Result)
		return
	}
	if d.ExpiresAt != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, *d.ExpiresAt)
		defer cancel()
	}
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	if ctx.Err() != nil {
		return
	}
	if req.Header.Get("Expect") == "100-continue" {
		io.WriteString(conn, "HTTP/1.1 100 Continue\r\n\r\n")
		req.Header.Del("Expect")
	}
	if !checkBody(req) {
		deny(conn, d.Result)
		return
	}
	resp, err := p.forward(req.WithContext(ctx), r, d)
	if err != nil || ctx.Err() != nil {
		if resp != nil {
			resp.Body.Close()
		}
		deny(conn, d.Result)
		return
	}
	defer resp.Body.Close()
	d.Result = "allowed"
	if err := resp.Write(conn); err != nil {
		d.Result = "interrupted"
	}
}
