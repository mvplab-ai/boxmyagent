package kube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
	"github.com/gorilla/websocket"
)

const (
	protocol  = "v5.channel.k8s.io"
	lineLimit = 1 << 20
)

type packet struct {
	Kind, Session string
	Owner, PodUID string      `json:",omitempty"`
	Command       *rt.Command `json:",omitempty"`
	Data          []byte      `json:",omitempty"`
	Exit          int         `json:",omitempty"`
}
type channel struct {
	conn    *websocket.Conn
	session string
	pending []byte
	stop    func() bool
}

func (ch *channel) close() { ch.stop(); _ = ch.conn.Close() }

// The sole guest stream uses newline-delimited frames. Kubernetes can split
// one line across messages or coalesce several lines in a single message.
func (ch *channel) send(raw []byte) error {
	if len(raw) == 0 || len(raw) >= lineLimit || bytes.IndexByte(raw, '\n') >= 0 {
		return errChannel
	}
	if ch.conn.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil {
		return errChannel
	}
	// Large bridge records exceed the input buffers of some kubelet/CRI
	// paths. Each message carries its own stdin channel byte. Only the end
	// of the complete JSON record gets a newline.
	frame := make([]byte, min(4096, len(raw)+2))
	for {
		n := copy(frame[1:], raw)
		raw = raw[n:]
		last := len(raw) == 0 && n+1 < len(frame)
		if last {
			n++
			frame[n] = '\n'
		}
		if ch.conn.WriteMessage(websocket.BinaryMessage, frame[:n+1]) != nil {
			return errChannel
		}
		if last {
			break
		}
	}
	return nil
}
func (ch *channel) recv() ([]byte, error) {
	for {
		if end := bytes.IndexByte(ch.pending, '\n'); end >= 0 {
			if end == 0 || end >= lineLimit {
				return nil, errChannel
			}
			raw := ch.pending[:end]
			ch.pending = ch.pending[end+1:]
			return raw, nil
		}
		if len(ch.pending) >= lineLimit {
			return nil, errChannel
		}
		kind, buf, e := ch.conn.ReadMessage()
		if e != nil || kind != websocket.BinaryMessage || len(buf) < 1 || buf[0] != 1 {
			return nil, errChannel
		}
		ch.pending = append(ch.pending, buf[1:]...)
	}
}
func (ch *channel) write(p packet) error {
	p.Session = ch.session
	b, e := json.Marshal(p)
	if e != nil {
		return e
	}
	if p.Kind == "health" {
		// A reconnect may follow part of an old record on the same Pod
		// stdin stream. Prefix the handshake with reserved JSON whitespace.
		b = append([]byte{'\t'}, b...)
	}
	return ch.send(b)
}
func (ch *channel) read() (packet, error) {
	var out packet
	b, e := ch.recv()
	if e != nil || json.Unmarshal(b, &out) != nil || out.Session != ch.session {
		return packet{}, errChannel
	}
	return out, nil
}
func (i *instance) attach(ctx context.Context) (*channel, error) {
	if err := i.ready(ctx); err != nil {
		return nil, err
	}
	ch, e := i.dialGuest(ctx)
	if e != nil {
		return nil, e
	}
	// The attach subresource is name-based. Independently recheck both UIDs
	// after the guest has proved its own identity and before releasing input.
	if e = i.ready(ctx); e != nil {
		ch.close()
		return nil, e
	}
	return ch, nil
}

var errGuestBusy = errors.New("Kubernetes guest still executing")

// dialGuest checks the private stream and guest identity. The caller must
// separately verify the Pod and persistent volume before and after dialing.
func (i *instance) dialGuest(ctx context.Context) (*channel, error) {
	// After a lost reply the command may be about to finish. Only retry
	// an authenticated busy handshake during recovery, never an Exec.
	until := time.Now().Add(2 * time.Second)
	for {
		ch, err := i.handshake(ctx)
		if !i.Dirty || err != errGuestBusy || time.Now().After(until) {
			return ch, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (i *instance) handshake(ctx context.Context) (*channel, error) {
	token, e := i.pr.token()
	if e != nil {
		return nil, e
	}
	url := "wss" + strings.TrimPrefix(i.cfg.Server, "https") + i.path(pods) + "/attach?container=guest&stdin=true&stdout=true&stderr=false&tty=false"
	dial := websocket.Dialer{TLSClientConfig: i.tls, Subprotocols: []string{protocol}, HandshakeTimeout: 5 * time.Second}
	conn, resp, e := dial.DialContext(ctx, url, http.Header{"Authorization": []string{"Bearer " + token}})
	if e != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return nil, errChannel
	}
	conn.SetReadLimit(lineLimit)
	ch := &channel{conn: conn, session: nonce()}
	ch.stop = context.AfterFunc(ctx, func() { _ = conn.Close() })
	if conn.Subprotocol() != protocol || conn.SetReadDeadline(time.Now().Add(5*time.Second)) != nil || ch.write(packet{Kind: "health"}) != nil {
		ch.close()
		return nil, errChannel
	}
	ack, e := ch.read()
	if e == nil && ack.Kind == "busy" && ack.Owner == i.Owner && ack.PodUID == i.PodUID {
		ch.close()
		return nil, errGuestBusy
	}
	if e != nil || ack.Kind != "ready" || ack.Owner != i.Owner || ack.PodUID != i.PodUID || conn.SetReadDeadline(time.Time{}) != nil {
		ch.close()
		return nil, errChannel
	}
	return ch, nil
}

type exchange func(context.Context, string, string, func([]byte) error, func() ([]byte, error)) error

func (i *instance) push(ctx context.Context) error {
	if err := i.qualified(i.spec.Project, i.spec.Image); err != nil {
		return err
	}
	// Placement, attachment and the transfer itself can outlive admission.
	ctx, cancel := context.WithDeadline(ctx, i.pr.QualifiedUntil)
	defer cancel()
	return i.transfer(ctx, bridge.Push)
}

func (i *instance) pull(ctx context.Context) error {
	// An expired project must still be able to recover its last writes.
	return i.transfer(ctx, bridge.Pull)
}

func (i *instance) transfer(ctx context.Context, op exchange) error {
	ch, e := i.attach(ctx)
	if e != nil {
		return e
	}
	defer ch.close()
	if e = op(ctx, i.spec.Workspace, ch.session, ch.send, ch.recv); e != nil {
		return e
	}
	return i.ready(ctx)
}
func (ch *channel) input(in io.Reader) {
	if in != nil {
		buf := make([]byte, 8192)
		for {
			n, e := in.Read(buf)
			if n > 0 && ch.write(packet{Kind: "input", Data: buf[:n]}) != nil {
				_ = ch.conn.Close()
				return
			}
			if e != nil {
				break
			}
		}
	}
	_ = ch.write(packet{Kind: "eof"})
}
func (i *instance) execute(ctx context.Context, c rt.Command, in io.Reader, out, errout io.Writer) (int, error) {
	ch, e := i.attach(ctx)
	if e != nil {
		return -1, e
	}
	defer ch.close()
	if e = i.qualified(i.spec.Project, i.spec.Image); e != nil {
		return -1, e
	}
	// The following marker is durable BEFORE the only attempt to send Exec.
	// A transport error never authorizes a retry or upload over this volume.
	i.Dirty = true
	if e = i.persist(); e != nil {
		return -1, e
	}
	if e = i.qualified(i.spec.Project, i.spec.Image); e != nil {
		// No Exec frame has been attempted. A refusal during the durable
		// write is safe to roll back. Preserve uncertainty on a storage error.
		i.Dirty = false
		if err := i.persist(); err != nil {
			return -1, err
		}
		return -1, e
	}
	return ch.run(c, in, out, errout)
}

func (ch *channel) run(c rt.Command, in io.Reader, out, errout io.Writer) (int, error) {
	if e := ch.write(packet{Kind: "exec", Command: &c}); e != nil {
		return -1, e
	}
	go ch.input(in)
	for {
		msg, e := ch.read()
		if e != nil {
			return -1, e
		}
		switch msg.Kind {
		case "stdout":
			_, e = out.Write(msg.Data)
		case "stderr":
			_, e = errout.Write(msg.Data)
		case "exit":
			if msg.Exit < 0 || msg.Exit > 255 {
				return -1, errChannel
			}
			return msg.Exit, nil
		default:
			return -1, errChannel
		}
		if e != nil {
			return -1, e
		}
	}
}
func (p *Provider) Run(ctx context.Context, s rt.Spec, c rt.Command, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if e := p.CheckProject(s.Project, s.Image); e != nil {
		return -1, e
	}
	if len(s.GPU) != 0 || s.Gateway != "" {
		return -1, errUnqualified
	}
	if e := c.Validate(); e != nil {
		return -1, e
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	result := -1
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err := p.with(s, func(i *instance) error {
		if i.Instance != s.Instance || i.Generation != s.Generation || i.Phase != "ready" || i.Dirty {
			return errUncertain
		}
		if err := i.push(ctx); err != nil {
			return err
		}
		code, err := i.execute(ctx, c, stdin, stdout, stderr)
		if err != nil {
			return err
		}
		if err = i.pull(ctx); err != nil {
			return err
		}
		i.Dirty = false
		if err = i.persist(); err != nil {
			return err
		}
		result = code
		return nil
	})
	return result, err
}
