// Package microvm connects an unprivileged controller to an operator-owned
// Firecracker supervisor. The only supported network policy is offline.
package microvm

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sync"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
)

var errPrivate = errors.New("Firecracker supervisor unavailable or identity not verified")
var errUncertain = errors.New("unconfirmed microVM workspace, operator recovery required")

// ErrFencedDirty is returned only after a positive fence for the exact owner.
// Retirement can discard that generation, but restart cannot reuse its mirror.
var ErrFencedDirty = errors.New("microVM fenced, workspace export unconfirmed")
var pinned = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

type Provider struct {
	image    string
	live     bool
	dial     func(context.Context) (net.Conn, error)
	mu       sync.Mutex
	machines map[string]*machine
}

func New(socket, image string) (*Provider, error) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || os.Geteuid() == 0 || !pinned.MatchString(image) || !filepath.IsAbs(socket) || filepath.Clean(socket) != socket {
		return nil, errPrivate
	}
	return &Provider{image: image, machines: map[string]*machine{}, dial: func(ctx context.Context) (net.Conn, error) {
		info, e := os.Lstat(socket)
		if e != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 {
			return nil, errPrivate
		}
		c, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", socket)
		if e != nil {
			return nil, errPrivate
		}
		if !trustedPeer(c) {
			c.Close()
			return nil, errPrivate
		}
		return c, nil
	}}, nil
}

type machine struct {
	net.Conn
	reader  *bufio.Reader
	owner   string
	running sync.Mutex
	write   sync.Mutex
	gate    sync.Mutex
	state   sync.Mutex
	active  *execution
	staged  *binding
}
type packet struct {
	Kind, Session, Owner, PodUID string
	Op                           string      `json:",omitempty"`
	Time                         int64       `json:",omitempty"`
	Command                      *rt.Command `json:",omitempty"`
	Data                         []byte      `json:",omitempty"`
	Exit                         int         `json:",omitempty"`
}

func owner(s rt.Spec) string {
	// The supervisor and existing pending journals must agree on the v1 owner.
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("agentsbx/vm/v1\x00%s\x00%s\x00%d\x00%s", s.Project, s.ID, s.Generation, s.Instance))))
}

func (m *machine) send(data []byte) error {
	if len(data) == 0 || len(data) >= 1<<20 || bytes.IndexByte(data, '\n') >= 0 {
		return errPrivate
	}
	m.write.Lock()
	defer m.write.Unlock()
	_, err := m.Write(append(data, '\n'))
	return err
}
func (m *machine) recv() ([]byte, error) {
	raw, e := m.reader.ReadSlice('\n')
	if e != nil || len(raw) < 2 {
		return nil, errPrivate
	}
	return raw[:len(raw)-1], nil
}
func (m *machine) put(v any) error {
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return m.send(raw)
}
func (m *machine) get(session string) (packet, error) {
	raw, e := m.recv()
	var v packet
	if e != nil || json.Unmarshal(raw, &v) != nil || v.Session != session {
		return packet{}, errPrivate
	}
	return v, nil
}
func (m *machine) hello() (string, error) {
	var nonce [32]byte
	rand.Read(nonce[:])
	session := hex.EncodeToString(nonce[:])
	if m.put(packet{Kind: "health", Session: session}) != nil {
		return "", errPrivate
	}
	v, e := m.get(session)
	if e != nil || v.Kind != "ready" || v.Owner != m.owner || v.PodUID != m.owner {
		return "", errPrivate
	}
	return session, nil
}
func (p *Provider) connect(ctx context.Context, action string, s rt.Spec) (*machine, error) {
	c, e := p.dial(ctx)
	if e != nil {
		return nil, e
	}
	m := &machine{Conn: c, reader: bufio.NewReaderSize(c, 1<<20)}
	if action != "check" {
		m.owner = owner(s)
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	req := map[string]any{"action": action, "owner": m.owner, "image": p.image, "cpu": s.CPU, "memory_mb": s.MemoryMB, "disk_mb": s.DiskMB}
	if m.put(req) != nil {
		c.Close()
		return nil, errPrivate
	}
	raw, e := m.recv()
	var ack struct {
		OK    bool
		Owner string
		Live  bool `json:"live_fork"`
	}
	if e != nil || json.Unmarshal(raw, &ack) != nil || !ack.OK || ack.Owner != m.owner || action == "check" && p.live && !ack.Live {
		c.Close()
		return nil, errPrivate
	}
	return m, nil
}

// EnableLive is called once before publishing the provider.
func (p *Provider) EnableLive() error {
	p.live = true
	return p.Check("firecracker")
}
func (p *Provider) Check(name string) error {
	if name != "firecracker" {
		return errPrivate
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	m, e := p.connect(ctx, "check", rt.Spec{})
	if e == nil {
		m.Close()
	}
	return e
}

func (p *Provider) valid(s rt.Spec) bool {
	return s.Backend == "firecracker" && s.ID != "" && s.Instance != "" && s.Project != "" && s.Generation > 0 &&
		s.Gateway == "" && len(s.GPU) == 0 && s.Image == p.image && filepath.IsAbs(s.Workspace) && filepath.Base(s.Workspace) == "workspace"
}
func dirtyFile(s rt.Spec) string { return filepath.Join(filepath.Dir(s.Workspace), "microvm.pending") }
func clean(s rt.Spec) error {
	if _, e := os.Lstat(dirtyFile(s)); !os.IsNotExist(e) {
		return errUncertain
	}
	return nil
}
func syncParent(s rt.Spec) error {
	d, err := os.Open(filepath.Dir(s.Workspace))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
func (p *Provider) Start(ctx context.Context, s rt.Spec) error {
	if !p.valid(s) || s.CPU < 1 || s.CPU > 4 || s.MemoryMB < 128 || s.MemoryMB > 4096 || s.DiskMB < 64 || s.DiskMB > 16384 {
		return errPrivate
	}
	if err := clean(s); err != nil {
		return err
	}
	if err := bridge.Recover(s.Workspace); err != nil {
		return err
	}
	m, err := p.connect(ctx, "start", s)
	if err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { m.Close() })
	defer stop()
	session, e := m.hello()
	if e == nil {
		e = bridge.Push(ctx, s.Workspace, session, m.send, m.recv)
	}
	if e != nil || ctx.Err() != nil {
		m.Close()
		return errPrivate
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, exists := p.machines[m.owner]; exists {
		m.Close()
		return errPrivate
	}
	p.machines[m.owner] = m
	return nil
}
func (p *Provider) Fence(ctx context.Context, s rt.Spec) error {
	if s.Backend != "firecracker" || s.Instance == "" || s.ID == "" || s.Generation < 1 || s.Project == "" {
		return errPrivate
	}
	key := owner(s)
	p.mu.Lock()
	if old := p.machines[key]; old != nil {
		old.Close()
		delete(p.machines, key)
	}
	p.mu.Unlock()
	ack, e := p.connect(ctx, "fence", s)
	if e != nil {
		return e
	}
	ack.Close()
	path := dirtyFile(s)
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(key)) || info.Mode().Perm()&0077 != 0 {
		return errUncertain
	}
	if data, e := os.ReadFile(path); e != nil || string(data) != key {
		return errUncertain
	}
	return ErrFencedDirty
}
func (p *Provider) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for k, m := range p.machines {
		m.Close()
		delete(p.machines, k)
	}
}

// Record possible guest-side effects before the first execution byte. Only a
// fully exported and verified tree permits another command or replacement.
func (p *Provider) Run(ctx context.Context, s rt.Spec, c rt.Command, in io.Reader, out, diag io.Writer) (int, error) {
	if !p.valid(s) || c.Validate() != nil {
		return -1, errPrivate
	}
	p.mu.Lock()
	m := p.machines[owner(s)]
	p.mu.Unlock()
	if m == nil || !m.running.TryLock() {
		return -1, errPrivate
	}
	defer m.running.Unlock()
	if err := clean(s); err != nil {
		return -1, err
	}
	stop := context.AfterFunc(ctx, func() { m.Close() })
	defer stop()
	session, e := m.hello()
	if e != nil {
		return -1, e
	}
	if e = bridge.Push(ctx, s.Workspace, session, m.send, m.recv); e != nil {
		return -1, e
	}
	session, e = m.hello()
	if e != nil {
		return -1, e
	}
	if err := markPending(s, m.owner); err != nil {
		return -1, err
	}
	if e = m.put(packet{Kind: "exec", Session: session, Command: &c}); e != nil {
		return -1, e
	}
	return m.follow(ctx, s, session, c.ID, in, out, diag)
}
func markPending(s rt.Spec, key string) error {
	f, e := os.OpenFile(dirtyFile(s), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	_, e = f.WriteString(key)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e != nil || closeErr != nil || syncParent(s) != nil {
		return errUncertain
	}
	return nil
}
func (m *machine) follow(ctx context.Context, s rt.Spec, session, id string, in io.Reader, out, diag io.Writer) (int, error) {
	code, e := m.exec(session, id, in, out, diag)
	if e != nil {
		return -1, e
	}
	session, e = m.hello()
	if e != nil {
		return -1, e
	}
	if e = bridge.Pull(ctx, s.Workspace, session, m.send, m.recv); e != nil {
		return -1, e
	}
	if os.Remove(dirtyFile(s)) != nil || syncParent(s) != nil {
		return -1, errUncertain
	}
	return code, nil
}
func (m *machine) exec(session, id string, in io.Reader, out, diag io.Writer) (int, error) {
	active := &execution{session: session, id: id, done: make(chan struct{})}
	m.state.Lock()
	m.active = active
	m.state.Unlock()
	done := active.done
	defer func() {
		m.state.Lock()
		m.active = nil
		close(done)
		m.state.Unlock()
	}()
	go func() {
		buf := make([]byte, 8192)
		for in != nil {
			n, e := in.Read(buf)
			select {
			case <-done:
				return
			default:
			}
			if n > 0 && m.input(active, packet{Kind: "input", Session: session, Data: buf[:n]}) != nil {
				m.Close()
				return
			}
			if e != nil {
				break
			}
		}
		select {
		case <-done:
			return
		default:
		}
		if m.input(active, packet{Kind: "eof", Session: session}) != nil {
			m.Close()
		}
	}()
	for {
		v, e := m.get(session)
		if e != nil {
			return -1, e
		}
		switch v.Kind {
		case "frozen":
			m.state.Lock()
			cut := active.cut
			m.state.Unlock()
			if cut == nil || v.Owner != m.owner || v.Op != cut.op {
				return -1, errPrivate
			}
			close(cut.frozen)
			if !<-cut.restored {
				return -1, errUncertain
			}
		case "stdout":
			if out != nil {
				_, e = out.Write(v.Data)
			}
		case "stderr":
			if diag != nil {
				_, e = diag.Write(v.Data)
			}
		case "exit":
			if v.Exit < 0 || v.Exit > 255 {
				return -1, errPrivate
			}
			return v.Exit, nil
		default:
			return -1, errPrivate
		}
		if e != nil {
			return -1, e
		}
	}
}
