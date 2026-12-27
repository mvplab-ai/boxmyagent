package microvm

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"io"
	"slices"
	"sync"
	"time"

	rt "boxmyagent/internal/runtime"
)

// Each copied process keeps its private guest session but receives a fresh
// public command ID. No application arguments or input are replayed.
type Branch struct {
	Spec    rt.Spec
	Command string
}
type binding struct{ session, op, command string }
type execution struct {
	session, id string
	done        chan struct{}
	cut         *freeze
}
type freeze struct {
	op       string
	frozen   chan struct{}
	restored chan bool
}

func (m *machine) input(a *execution, v packet) error {
	m.gate.Lock()
	defer m.gate.Unlock()
	select {
	case <-a.done:
		return nil
	default:
		return m.put(v)
	}
}

func (m *machine) control(ctx context.Context, session, op, kind, want string) error {
	v := packet{Kind: kind, Session: session, Owner: m.owner, Op: op}
	if kind == "bind" {
		v.Time = time.Now().UnixMilli()
	} else if kind == "release" {
		deadline, ok := ctx.Deadline()
		if !ok || !time.Now().Before(deadline) || ctx.Err() != nil {
			return errPrivate
		}
		v.Time = deadline.UnixMilli()
	}
	if err := m.put(v); err != nil {
		return err
	}
	ack, err := m.get(session)
	if err != nil || ack.Kind != want || ack.Owner != m.owner || ack.Op != op {
		return errPrivate
	}
	return nil
}

type response struct {
	OK        bool
	Owner, Op string
	Children  []string
	Ready     bool `json:"parent_ready"`
}

func (p *Provider) rpc(ctx context.Context, action, who, op string, children []string) (*machine, response, error) {
	var ack response
	conn, err := p.dial(ctx)
	if err != nil {
		return nil, ack, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	m := &machine{Conn: conn, reader: bufio.NewReaderSize(conn, 1<<20), owner: who}
	fields := map[string]any{"action": action, "owner": who, "op": op, "image": p.image}
	if children != nil {
		fields["children"] = children
	}
	if err = m.put(fields); err != nil {
		conn.Close()
		return nil, ack, err
	}
	raw, err := m.recv()
	if err != nil || json.Unmarshal(raw, &ack) != nil || ack.Owner != who || ack.Op != op {
		conn.Close()
		return nil, response{}, errPrivate
	}
	return m, ack, nil
}

// Keep the parent input barrier until the frozen frame and the two
// post-snapshot acknowledgements have passed the output cursor.
func (p *Provider) capture(ctx context.Context, m *machine, id, op string, children []string) (string, error) {
	if !m.gate.TryLock() {
		return "", errPrivate
	}
	defer m.gate.Unlock()
	cut := &freeze{op: op, frozen: make(chan struct{}), restored: make(chan bool, 1)}
	m.state.Lock()
	a := m.active
	if a == nil || a.id != id || a.cut != nil {
		m.state.Unlock()
		return "", errPrivate
	}
	a.cut = cut
	m.state.Unlock()
	ready := false
	defer func() {
		m.state.Lock()
		a.cut = nil
		m.state.Unlock()
		cut.restored <- ready
		if !ready {
			m.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { m.Close() })
	defer stop()
	if err := m.put(packet{Kind: "freeze", Session: a.session, Owner: m.owner, Op: op}); err != nil {
		return "", err
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-a.done:
		return "", errPrivate
	case <-cut.frozen:
	}
	control, ack, err := p.rpc(ctx, "snapshot", m.owner, op, children)
	if err != nil {
		return "", err
	}
	control.Close()
	if !ack.Ready || m.control(ctx, a.session, op, "bind", "bound") != nil || m.control(ctx, a.session, op, "release", "released") != nil {
		return "", errUncertain
	}
	ready = true
	if !ack.OK || !slices.Equal(ack.Children, children) {
		return "", errPrivate
	}
	return a.session, nil
}

// Prepare restores the children frozen. The controller must persist the group
// decision before calling Resume, or positively fence each reserved owner.
func (p *Provider) Prepare(ctx context.Context, source rt.Spec, cmd string, targets []Branch) error {
	if !p.live || !p.valid(source) || cmd == "" || len(targets) < 1 || len(targets) > 4 {
		return errPrivate
	}
	owners := make([]string, 0, len(targets))
	seen := map[string]bool{owner(source): true, cmd: true}
	for _, t := range targets {
		s := t.Spec
		key := owner(s)
		if !p.valid(s) || s.Project != source.Project || s.ID == source.ID || s.CPU != source.CPU || s.MemoryMB != source.MemoryMB || s.DiskMB != source.DiskMB || seen[key] || seen[t.Command] || t.Command == "" || clean(s) != nil {
			return errPrivate
		}
		seen[key], seen[t.Command] = true, true
		owners = append(owners, key)
	}
	p.mu.Lock()
	parent := p.machines[owner(source)]
	p.mu.Unlock()
	if parent == nil {
		return errPrivate
	}
	var salt [32]byte
	rand.Read(salt[:])
	op := hex.EncodeToString(salt[:])
	session, err := p.capture(ctx, parent, cmd, op, owners)
	if err != nil {
		return err
	}
	errch := make(chan error, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Go(func() {
			if err := p.attach(ctx, owners[i], t, op, session); err != nil {
				errch <- err
			}
		})
	}
	wg.Wait()
	close(errch)
	for e := range errch {
		return e
	}
	return ctx.Err()
}

func (p *Provider) attach(ctx context.Context, who string, t Branch, op, session string) error {
	m, ack, e := p.rpc(ctx, "attach", who, op, nil)
	if e != nil {
		return e
	}
	stop := context.AfterFunc(ctx, func() { m.Close() })
	defer stop()
	if !ack.OK || m.control(ctx, session, op, "bind", "bound") != nil || ctx.Err() != nil {
		m.Close()
		return errPrivate
	}
	m.staged = &binding{session, op, t.Command}
	if e = markPending(t.Spec, who); e != nil {
		m.Close()
		return e
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.machines[who] != nil {
		m.Close()
		return errPrivate
	}
	p.machines[who] = m
	return nil
}

// Resume is only for the command copied with the VM. The single-use binding
// is consumed before writing release, including if the reply is lost.
func (p *Provider) Resume(ctx context.Context, s rt.Spec, id string, in io.Reader, out, diag io.Writer, released func() error) (int, error) {
	if !p.live || !p.valid(s) || ctx.Err() != nil {
		return -1, errPrivate
	}
	p.mu.Lock()
	m := p.machines[owner(s)]
	p.mu.Unlock()
	if m == nil || !m.running.TryLock() {
		return -1, errPrivate
	}
	defer m.running.Unlock()
	b := m.staged
	if b == nil || b.command != id {
		return -1, errPrivate
	}
	m.staged = nil
	stop := context.AfterFunc(ctx, func() { m.Close() })
	defer stop()
	if err := m.control(ctx, b.session, b.op, "release", "released"); err != nil {
		return -1, errUncertain
	}
	if err := released(); err != nil {
		return -1, errUncertain
	}
	return m.follow(ctx, s, b.session, id, in, out, diag)
}
