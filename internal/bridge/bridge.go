// Package bridge transfers workspace changes over an authenticated, exclusive
// guest attachment. The caller owns the writer barrier and transport deadlines.
package bridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
)

const (
	chunk       = 32 << 10
	maxFrame    = 48 << 10
	maxManifest = 16 << 20
	maxContent  = 32 << 20
)

var (
	validSession = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
	errProtocol  = errors.New("invalid workspace transfer")
	errLimit     = errors.New("workspace transfer exceeds bounds")
	errChanged   = errors.New("workspace changed during transfer")
)

// The transport supplies a complete JSON object, without the line delimiter.
// A file payload may span many frames. Offsets apply to the decoded bytes.
type frame struct {
	Kind, Session string
	Size, Offset  int
	Hash          string
	Data          []byte
}
type link struct {
	ctx     context.Context
	session string
	send    func([]byte) error
	recv    func() ([]byte, error)
}

func (l link) write(f frame) error {
	if err := l.ctx.Err(); err != nil {
		return err
	}
	f.Session = l.session
	data, err := json.Marshal(f)
	if err != nil || len(data) > maxFrame {
		return errProtocol
	}
	return l.send(data)
}
func (l link) read(kind string) (frame, error) {
	var f frame
	if err := l.ctx.Err(); err != nil {
		return f, err
	}
	data, err := l.recv()
	if err != nil {
		return f, err
	}
	if len(data) > maxFrame || json.Unmarshal(data, &f) != nil || f.Session != l.session || f.Kind != kind {
		return f, errProtocol
	}
	return f, nil
}
func digest(b []byte) string { v := sha256.Sum256(b); return hex.EncodeToString(v[:]) }
func (l link) put(kind string, b []byte, maxSize int) error {
	if len(b) > maxSize {
		return errLimit
	}
	f := frame{Kind: kind, Hash: digest(b), Size: len(b)}
	for {
		f.Data = b[f.Offset:min(len(b), f.Offset+chunk)]
		if err := l.write(f); err != nil {
			return err
		}
		f.Offset += len(f.Data)
		if f.Offset == len(b) {
			return nil
		}
	}
}
func (l link) get(kind string, maxSize int) ([]byte, error) {
	var out []byte
	var hash string
	for {
		f, err := l.read(kind)
		if err != nil {
			return nil, err
		}
		if f.Size < 0 || f.Size > maxSize || f.Offset != len(out) || len(f.Data) != min(chunk, f.Size-len(out)) {
			return nil, errProtocol
		}
		if out == nil {
			out = make([]byte, 0, f.Size)
			hash = f.Hash
		}
		if f.Size != cap(out) || hash != f.Hash {
			return nil, errProtocol
		}
		out = append(out, f.Data...)
		if len(out) == f.Size {
			if digest(out) != hash {
				return nil, errProtocol
			}
			return out, nil
		}
	}
}

// Push sends only changed file bytes from the controller's exclusive mirror.
// Both callbacks use one verified session. An error always prohibits Exec.
func Push(ctx context.Context, root, session string, send func([]byte) error, recv func() ([]byte, error)) error {
	return exchange(ctx, root, session, "import", false, send, recv)
}

// Pull journals guest changes to the controller's exclusive mirror. Call
// only after process-tree quiescence, while the original claim is still held.
func Pull(ctx context.Context, root, session string, send func([]byte) error, recv func() ([]byte, error)) error {
	return exchange(ctx, root, session, "export", false, send, recv)
}

// Serve handles a single import/export on PID 1 after the health handshake
// and initial operation frame. The guest supplies a fixed root.
func Serve(ctx context.Context, root, session, op string, send func([]byte) error, recv func() ([]byte, error)) error {
	return exchange(ctx, root, session, op, true, send, recv)
}
func exchange(ctx context.Context, root, session, op string, guest bool, send func([]byte) error, recv func() ([]byte, error)) error {
	if !validSession.MatchString(session) || (op != "import" && op != "export") || send == nil || recv == nil {
		return errProtocol
	}
	l := link{ctx, session, send, recv}
	if !guest {
		if err := Recover(root); err != nil {
			return err
		}
		if err := l.write(frame{Kind: op}); err != nil {
			return err
		}
	}
	var hash string
	var err error
	if guest == (op == "export") {
		hash, err = l.upload(root)
	} else {
		hash, err = l.receive(root, guest)
	}
	if err != nil {
		return err
	}
	// A successful attachment finishes with the digest verified by both ends.
	if guest {
		return l.write(frame{Kind: "done", Hash: hash})
	}
	f, err := l.read("done")
	if err != nil {
		return err
	}
	if f.Hash != hash || len(f.Data) != 0 {
		return errProtocol
	}
	return nil
}

func (l link) upload(root string) (string, error) {
	items, hash, err := manifest(root)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	if err = l.put("manifest", raw, maxManifest); err != nil {
		return "", err
	}
	raw, err = l.get("need", maxManifest)
	if err != nil {
		return "", err
	}
	var needed []string
	if json.Unmarshal(raw, &needed) != nil || len(needed) > len(items) {
		return "", errProtocol
	}
	var content bytes.Buffer
	byPath := make(map[string]entry, len(items))
	for _, f := range items {
		byPath[f.Path] = f
	}
	for _, p := range needed {
		f, ok := byPath[p]
		if !ok {
			return "", errProtocol
		}
		delete(byPath, p)
		if f.Size > maxContent-content.Len() {
			return "", errLimit
		}
		b, err := read(root, f)
		if err != nil || digest(b) != f.Hash {
			return "", errChanged
		}
		content.Write(b)
	}
	if err = unchanged(root, hash); err != nil {
		return "", err
	}
	if err = l.put("content", content.Bytes(), maxContent); err != nil {
		return "", err
	}
	done, err := l.read("applied")
	if err != nil {
		return "", err
	}
	if done.Hash != hash || len(done.Data) != 0 {
		return "", errProtocol
	}
	return hash, nil
}
