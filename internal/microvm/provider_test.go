package microvm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
)

// A private in-memory peer substitutes only for the supervisor and guest.
// Start and Run still use the real transfer, journal and framing code.
type vmFixture struct {
	t            *testing.T
	p            *Provider
	spec         rt.Spec
	guest, fault string
	workers      sync.WaitGroup
	dials, execs atomic.Int32
}

func newVMFixture(t *testing.T, fault string) *vmFixture {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := rt.Spec{ID: "sb_one", Instance: "inst_first", Generation: 1, Project: "test", Backend: "firecracker",
		Image: "sha256:" + strings.Repeat("a", 64), CPU: 1, MemoryMB: 256, DiskMB: 128, Workspace: filepath.Join(root, "workspace")}
	f := &vmFixture{t: t, spec: s, guest: filepath.Join(root, "guest"), fault: fault}
	for _, dir := range []string{s.Workspace, f.guest} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.p = &Provider{image: s.Image, machines: map[string]*machine{}, dial: func(ctx context.Context) (net.Conn, error) {
		f.dials.Add(1)
		client, peer := net.Pipe()
		f.workers.Add(1)
		go func() { defer f.workers.Done(); defer peer.Close(); f.serve(ctx, peer) }()
		return client, nil
	}}
	t.Cleanup(func() { f.p.Close(); f.workers.Wait() })
	return f
}

func (f *vmFixture) serve(ctx context.Context, conn net.Conn) {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	reader := bufio.NewReader(conn)
	read := func() ([]byte, error) {
		b, err := reader.ReadBytes('\n')
		if err != nil {
			return nil, err
		}
		return b[:len(b)-1], nil
	}
	send := func(b []byte) error { _, err := conn.Write(append(b, '\n')); return err }
	enc := json.NewEncoder(conn)
	var req struct {
		Action, Owner, Image string
		CPU                  int
		Memory               int `json:"memory_mb"`
		Disk                 int `json:"disk_mb"`
	}
	line, err := read()
	if err != nil || json.Unmarshal(line, &req) != nil || req.Image != f.spec.Image {
		return
	}
	if req.Action == "check" {
		if req.Owner != "" {
			f.t.Error("health request exposed an owner")
		}
		_ = enc.Encode(map[string]any{"ok": true})
		return
	}
	if req.Owner != owner(f.spec) || req.CPU != 1 || req.Memory != 256 || req.Disk != 128 {
		f.t.Error("incorrect owner or resource limits")
		return
	}
	ack := req.Owner
	if f.fault == req.Action+"_ack" {
		ack = "wrong"
	}
	if enc.Encode(map[string]any{"ok": true, "owner": ack}) != nil || req.Action != "start" {
		return
	}
	seen := map[string]bool{}
	for {
		var hello, op packet
		line, err := read()
		if err != nil {
			return
		}
		if json.Unmarshal(line, &hello) != nil || hello.Kind != "health" || len(hello.Session) != 64 || seen[hello.Session] {
			f.t.Error("missing fresh handshake")
			return
		}
		seen[hello.Session] = true
		status := packet{Kind: "ready", Session: hello.Session, Owner: req.Owner, PodUID: req.Owner}
		switch f.fault {
		case "owner":
			status.Owner = "other"
		case "instance":
			status.PodUID = "other"
		case "nonce":
			status.Session = "other"
		case "busy":
			status.Kind = "busy"
		}
		if enc.Encode(status) != nil {
			return
		}
		line, err = read()
		if err != nil {
			return
		}
		if json.Unmarshal(line, &op) != nil || op.Session != hello.Session {
			f.t.Error("operation lost session binding")
			return
		}
		switch op.Kind {
		case "import", "export":
			if f.fault == "lost_export" && op.Kind == "export" {
				return
			}
			if bridge.Serve(ctx, f.guest, op.Session, op.Kind, send, read) != nil {
				return
			}
		case "exec":
			f.execs.Add(1)
			b, err := os.ReadFile(dirtyFile(f.spec))
			if err != nil || string(b) != req.Owner || op.Command == nil {
				f.t.Error("execution without a durable owner")
				return
			}
			var input bytes.Buffer
			for {
				var msg packet
				line, err = read()
				if err != nil || json.Unmarshal(line, &msg) != nil || msg.Session != op.Session {
					return
				}
				if msg.Kind == "eof" {
					break
				}
				if msg.Kind != "input" {
					f.t.Error("unexpected input frame")
					return
				}
				input.Write(msg.Data)
			}
			src, err := os.ReadFile(filepath.Join(f.guest, "source"))
			if err != nil || os.WriteFile(filepath.Join(f.guest, "result"), append(src, input.Bytes()...), 0755) != nil {
				return
			}
			result := packet{Kind: "exit", Exit: 17, Session: op.Session}
			switch f.fault {
			case "lost_exit":
				return
			case "wrong_session":
				result.Session = "stale"
			case "bad_exit":
				result.Exit = 256
			case "unknown_kind":
				result.Kind = "ready"
			case "malformed":
				_ = send([]byte("{"))
				return
			}
			if enc.Encode(packet{Kind: "stdout", Session: op.Session, Data: input.Bytes()}) != nil ||
				enc.Encode(packet{Kind: "stderr", Session: op.Session, Data: []byte("diagnostic")}) != nil ||
				enc.Encode(result) != nil {
				return
			}
		default:
			f.t.Error("unknown operation")
			return
		}
	}
}

func (f *vmFixture) start() {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.spec.Workspace, "source"), []byte("original"), 0644); err != nil {
		f.t.Fatal(err)
	}
	if err := f.p.Start(f.t.Context(), f.spec); err != nil {
		f.t.Fatal(err)
	}
}

func TestProviderLifecycle(t *testing.T) {
	f := newVMFixture(t, "")
	if err := f.p.Check("firecracker"); err != nil {
		t.Fatal(err)
	}
	f.start()
	for _, id := range []string{"cmd_first", "cmd_second"} {
		data := bytes.Repeat([]byte(id), 12000)
		if err := os.WriteFile(filepath.Join(f.spec.Workspace, "source"), data, 0644); err != nil {
			t.Fatal(err)
		}
		input := strings.Repeat("!", 20000)
		var out, diag bytes.Buffer
		code, err := f.p.Run(t.Context(), f.spec, rt.Command{ID: id, Argv: []string{"fixture"}}, strings.NewReader(input), &out, &diag)
		if err != nil || code != 17 || out.String() != input || diag.String() != "diagnostic" {
			t.Fatal("stream or exit mismatch", code, err)
		}
		got, err := os.ReadFile(filepath.Join(f.spec.Workspace, "result"))
		if err != nil || !bytes.Equal(got, append(data, input...)) {
			t.Fatal("changed workspace was not mirrored")
		}
		if err := clean(f.spec); err != nil {
			t.Fatal("dirty marker after verified export")
		}
	}
	if f.dials.Load() != 2 || f.execs.Load() != 2 {
		t.Fatal("did not reuse the original connection")
	}
	if err := f.p.Fence(t.Context(), f.spec); err != nil {
		t.Fatal(err)
	}
	if _, err := f.p.Run(t.Context(), f.spec, rt.Command{ID: "late", Argv: []string{"true"}}, nil, nil, nil); !errors.Is(err, errPrivate) {
		t.Fatal("fenced guest accepted work")
	}
}

func TestRefuseUnverifiedOwner(t *testing.T) {
	for _, fault := range []string{"start_ack", "owner", "instance", "nonce", "busy", "fence_ack"} {
		t.Run(fault, func(t *testing.T) {
			f := newVMFixture(t, fault)
			if fault == "fence_ack" {
				f.start()
				if !errors.Is(f.p.Fence(t.Context(), f.spec), errPrivate) {
					t.Fatal("foreign deletion receipt accepted")
				}
			} else if !errors.Is(f.p.Start(t.Context(), f.spec), errPrivate) {
				t.Fatal("foreign start receipt accepted")
			}
			if len(f.p.machines) != 0 || f.execs.Load() != 0 {
				t.Fatal("unverified attachment retained")
			}
		})
	}
}

func TestExecutionUncertaintySurvivesFence(t *testing.T) {
	for _, fault := range []string{"lost_exit", "lost_export", "wrong_session", "bad_exit", "unknown_kind", "malformed"} {
		t.Run(fault, func(t *testing.T) {
			f := newVMFixture(t, fault)
			f.start()
			cmd := rt.Command{ID: "cmd", Argv: []string{"true"}}
			if _, err := f.p.Run(t.Context(), f.spec, cmd, nil, nil, nil); err == nil {
				t.Fatal("reported success on unverified exit or export")
			}
			if _, err := f.p.Run(t.Context(), f.spec, cmd, nil, nil, nil); !errors.Is(err, errUncertain) {
				t.Fatal("uncertain workspace accepted a new command")
			}
			if err := f.p.Fence(t.Context(), f.spec); !errors.Is(err, ErrFencedDirty) {
				t.Fatal("unconfirmed mirror treated as clean", err)
			}
			if err := f.p.Start(t.Context(), f.spec); !errors.Is(err, errUncertain) || f.execs.Load() != 1 {
				t.Fatal("replayed uncertain work")
			}
			if _, err := os.Stat(filepath.Join(f.spec.Workspace, "result")); !os.IsNotExist(err) {
				t.Fatal("unconfirmed file was published")
			}
		})
	}
}

func TestPersistedV1Owner(t *testing.T) {
	f := newVMFixture(t, "")
	const saved = "190606963f1b0043d75ea929800bd91f58e72b3a86b44b15488f730b2d508f8a"
	if err := os.WriteFile(dirtyFile(f.spec), []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Fence(t.Context(), f.spec); !errors.Is(err, ErrFencedDirty) {
		t.Fatal("fence lost the v1 journal owner", err)
	}
}

func TestFenceRejectsAnotherOwnerJournal(t *testing.T) {
	f := newVMFixture(t, "")
	f.start()
	foreign := f.spec
	foreign.Generation++
	path := dirtyFile(f.spec)
	if err := os.WriteFile(path, []byte(owner(foreign)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := f.p.Fence(t.Context(), f.spec); !errors.Is(err, errUncertain) {
		t.Fatal("fence accepted a dirty marker from a different generation", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != owner(foreign) {
		t.Fatal("foreign evidence was altered")
	}
}

func TestBadSpecBeforeDial(t *testing.T) {
	f := newVMFixture(t, "")
	for _, mutate := range []func(*rt.Spec){
		func(s *rt.Spec) { s.GPU = []string{"unsupported"} },
		func(s *rt.Spec) { s.Gateway = "unexpected" },
		func(s *rt.Spec) { s.Image = "unreviewed" },
		func(s *rt.Spec) { s.Backend = "local" },
		func(s *rt.Spec) { s.Generation = 0 },
		func(s *rt.Spec) { s.Instance = "" },
		func(s *rt.Spec) { s.CPU = 5 },
		func(s *rt.Spec) { s.MemoryMB = 127 },
		func(s *rt.Spec) { s.DiskMB = 63 },
		func(s *rt.Spec) { s.Workspace = "relative/workspace" },
	} {
		bad := f.spec
		mutate(&bad)
		if !errors.Is(f.p.Start(t.Context(), bad), errPrivate) {
			t.Fatal("invalid spec accepted")
		}
	}
	if f.p.Check("local") == nil || f.dials.Load() != 0 {
		t.Fatal("unexpected supervisor request")
	}
	for _, change := range []func(*rt.Spec){
		func(s *rt.Spec) { s.Generation++ },
		func(s *rt.Spec) { s.Instance += "other" },
		func(s *rt.Spec) { s.ID += "other" },
		func(s *rt.Spec) { s.Project += "other" },
	} {
		bad := f.spec
		change(&bad)
		if owner(bad) == owner(f.spec) {
			t.Fatal("incomplete owner binding")
		}
	}
}

func TestRejectInvalidFrameBeforeWrite(t *testing.T) {
	m := &machine{}
	for _, payload := range [][]byte{nil, []byte("one\ntwo"), make([]byte, 1<<20)} {
		if !errors.Is(m.send(payload), errPrivate) {
			t.Fatal("invalid frame accepted")
		}
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if trustedPeer(a) {
		t.Fatal("non-Unix transport was trusted")
	}
}
