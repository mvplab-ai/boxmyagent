package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func vmFreezeRequest() packet {
	return packet{Kind: "freeze", Owner: strings.Repeat("1", 64),
		Session: strings.Repeat("2", 64), Op: strings.Repeat("3", 64)}
}

type vmStream struct {
	source bytes.Buffer
	writes bytes.Buffer
	closed bool
}

func (s *vmStream) Read(p []byte) (int, error)  { return s.source.Read(p) }
func (s *vmStream) Write(p []byte) (int, error) { return s.writes.Write(p) }
func (s *vmStream) Close() error                { s.closed = true; return nil }

func TestLiveGuestStages(t *testing.T) {
	for _, scenario := range []string{"parent", "child", "wrong_op", "wrong_session", "missing_release", "foreign_release", "bad_clock", "reseed_failure", "empty_group", "exit_race", "expired_parent", "expired_child", "missing_deadline", "delayed_release"} {
		t.Run(scenario, func(t *testing.T) {
			old, next := new(vmStream), new(vmStream)
			req := vmFreezeRequest()
			bind := req
			bind.Kind, bind.Time = "bind", time.Now().UnixMilli()
			child := scenario != "parent" && scenario != "expired_parent"
			if child {
				bind.Owner = strings.Repeat("4", 64)
			}
			release := bind
			release.Kind, release.Time = "release", time.Now().Add(time.Minute).UnixMilli()
			switch scenario {
			case "wrong_op":
				bind.Op = strings.Repeat("9", 64)
			case "wrong_session":
				bind.Session = strings.Repeat("5", 64)
			case "foreign_release":
				release.Owner = req.Owner
			case "expired_parent", "expired_child":
				release.Time = time.Now().Add(-time.Second).UnixMilli()
			case "missing_deadline":
				release.Time = 0
			case "bad_clock":
				bind.Time = -1
			}
			e := json.NewEncoder(&next.source)
			if err := e.Encode(bind); err != nil {
				t.Fatal(err)
			}
			if scenario != "missing_release" {
				if err := e.Encode(release); err != nil {
					t.Fatal(err)
				}
			}
			var frozen, bound, released bool
			vm := &vmSession{data: old}
			vm.Freeze = func() error {
				if scenario == "empty_group" {
					return errors.New("no live tasks")
				}
				frozen = true
				return nil
			}
			vm.Accept = func() (io.ReadWriteCloser, error) {
				if !frozen || !old.closed || !strings.Contains(old.writes.String(), "frozen") {
					t.Fatal("accepted a second stream before a clean boundary")
				}
				return next, nil
			}
			vm.Bind = func(isChild bool, millis int64) error {
				if !frozen || bound || child != isChild || millis != bind.Time {
					t.Fatal("incorrect staging evidence")
				}
				if scenario == "reseed_failure" {
					return errors.New("no kernel fork event")
				}
				bound = true
				return nil
			}
			vm.Release = func(deadline int64) error {
				if deadline != release.Time || deadline <= time.Now().UnixMilli() {
					t.Fatal("expired or mismatched deadline reached the release callback")
				}
				if scenario == "delayed_release" {
					return errors.New("expired while verifying thaw")
				}
				if !bound || released || !strings.Contains(next.writes.String(), "bound") {
					t.Fatal("released an unbound or already running group")
				}
				released = true
				return nil
			}
			p := &vmProcess{session: vm, finished: scenario == "exit_race"}
			frames, enc := guestScanner(old), json.NewEncoder(old)
			r, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			defer w.Close()
			if err := p.sink(r, guestWriter{req.Session, "stdout", func(v packet) error { return enc.Encode(v) }}, false); err != nil {
				t.Fatal(err)
			}
			if _, err := w.WriteString("before"); err != nil {
				t.Fatal(err)
			}
			owner, err := p.branch(req, &frames, &enc)
			if scenario != "parent" && scenario != "child" {
				if err == nil || released || strings.Contains(next.writes.String(), "released") {
					t.Fatalf("unexpected release: %s", next.writes.String())
				}
				return
			}
			if err != nil || owner != bind.Owner || !released {
				t.Fatalf("branch failed: owner=%q err=%v", owner, err)
			}
			if _, err := w.WriteString("after"); err != nil {
				t.Fatal(err)
			}
			if err := p.drain(true); err != nil {
				t.Fatal(err)
			}
			for _, stream := range []struct {
				in   *bytes.Buffer
				want []string
			}{{&old.writes, []string{"stdout:before", "frozen:"}}, {&next.writes, []string{"bound:", "released:", "stdout:after"}}} {
				dec := json.NewDecoder(stream.in)
				for _, want := range stream.want {
					var msg packet
					if dec.Decode(&msg) != nil || msg.Kind+":"+string(msg.Data) != want || msg.Session != req.Session {
						t.Fatalf("wrong output boundary, want %q got %+v", want, msg)
					}
				}
				if dec.Decode(&packet{}) != io.EOF {
					t.Fatal("extra frames after release")
				}
			}
		})
	}
}

// Run only inside a fresh delegated user scope, for example:
// systemd-run --user --scope -p Delegate=yes env BOXMYAGENT_TEST_VM_FREEZER=1 ./runtime.test -test.run TestLiveGuestLinuxGroup
func TestLiveGuestLinuxGroup(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_VM_FREEZER") != "1" {
		t.Skip("requires a delegated user cgroup")
	}
	if os.Geteuid() == 0 {
		t.Fatal("use a non-root user scope")
	}
	raw, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		t.Fatal(err)
	}
	cg, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "0::/")
	if !ok || !filepath.IsLocal(cg) || !strings.HasSuffix(cg, ".scope") {
		t.Fatal("not a private v2 scope")
	}
	for _, pty := range []bool{false, true} {
		t.Run(fmt.Sprintf("pty=%t", pty), func(t *testing.T) {
			path, err := os.MkdirTemp(filepath.Join("/sys/fs/cgroup", cg), "abx-")
			if err != nil {
				t.Fatal(err)
			}
			write := func(file, value string) error { return os.WriteFile(filepath.Join(path, file), []byte(value), 0) }
			defer func() {
				_ = write("cgroup.kill", "1")
				if err := os.Remove(path); err != nil {
					t.Error(err)
				}
			}()
			dir, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			pair := func() (net.Conn, net.Conn) {
				a, b := net.Pipe()
				for _, c := range []net.Conn{a, b} {
					_ = c.SetDeadline(time.Now().Add(8 * time.Second))
					t.Cleanup(func() { c.Close() })
				}
				return a, b
			}
			in, peer := pair()
			replacement, next := pair()
			vm := &vmSession{data: in}
			vm.Group = dir
			vm.Accept = func() (io.ReadWriteCloser, error) { return replacement, nil }
			vm.Freeze = func() error {
				if err := write("cgroup.freeze", "1"); err != nil {
					return err
				}
				for i := 0; i < 300; i++ {
					v, err := os.ReadFile(filepath.Join(path, "cgroup.events"))
					if err != nil {
						return err
					}
					if strings.Contains(string(v), "frozen 1") {
						return nil
					}
					time.Sleep(time.Millisecond)
				}
				return errors.New("no freeze acknowledgement")
			}
			vm.Bind = func(child bool, _ int64) error {
				b, err := os.ReadFile(filepath.Join(path, "cgroup.procs"))
				if err != nil {
					return err
				}
				if !child || len(strings.Fields(string(b))) != 2 {
					return errors.New("parent and subprocess must be frozen together")
				}
				return nil
			}
			vm.Release = func(deadline int64) error {
				if time.Now().UnixMilli() >= deadline {
					return errors.New("release expired")
				}
				return write("cgroup.freeze", "0")
			}
			vm.Reap = func() error { return write("cgroup.kill", "1") }
			cmd := exec.Command("/bin/sh", "-ec", `sleep 20 & kid=$!; value=$$; echo "before:$value"; read -r line; echo "after:$value:$line"; kill "$kid"; wait "$kid" || true; exit 17`)
			cmd.SysProcAttr = &syscall.SysProcAttr{}
			req := vmFreezeRequest()
			frames, enc := guestScanner(in), json.NewEncoder(in)
			writer := guestWriter{req.Session, "stdout", func(v packet) error { return enc.Encode(v) }}
			proc, err := vm.start(cmd, pty, writer, writer)
			if err != nil {
				t.Fatal(err)
			}
			res := make(chan error, 1)
			go func() {
				code, err := proc.wait()
				if err == nil && code != 17 {
					err = fmt.Errorf("wrong exit %d", code)
				}
				res <- err
				replacement.Close()
			}()
			old := json.NewDecoder(peer)
			var v packet
			if err := old.Decode(&v); err != nil || v.Kind != "stdout" || strings.TrimSpace(string(v.Data)) != fmt.Sprintf("before:%d", cmd.Process.Pid) {
				t.Fatalf("startup: %+v %v", v, err)
			}
			branch := make(chan error, 1)
			go func() { _, err := proc.branch(req, &frames, &enc); branch <- err }()
			if err := old.Decode(&v); err != nil || v.Kind != "frozen" {
				t.Fatalf("freeze: %+v %v", v, err)
			}
			e, d := json.NewEncoder(next), json.NewDecoder(next)
			req.Owner = strings.Repeat("4", 64)
			req.Kind, req.Time = "bind", time.Now().UnixMilli()
			if err := e.Encode(req); err != nil {
				t.Fatal(err)
			}
			if err := d.Decode(&v); err != nil || v.Kind != "bound" {
				t.Fatalf("bind: %+v %v", v, err)
			}
			req.Kind, req.Time = "release", time.Now().Add(time.Minute).UnixMilli()
			if err := e.Encode(req); err != nil {
				t.Fatal(err)
			}
			if err := d.Decode(&v); err != nil || v.Kind != "released" {
				t.Fatalf("release: %+v %v", v, err)
			}
			if err := <-branch; err != nil {
				t.Fatal(err)
			}
			if _, err := io.WriteString(proc.input, "query\n"); err != nil {
				t.Fatal(err)
			}
			var after bytes.Buffer
			for {
				var v packet
				if err := d.Decode(&v); err == io.EOF {
					break
				} else if err != nil {
					t.Fatal(err)
				}
				after.Write(v.Data)
			}
			if err := <-res; err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(after.String(), fmt.Sprintf("after:%d:query", cmd.Process.Pid)) || strings.Contains(after.String(), "before:") {
				t.Fatalf("bad continuation %q", after.String())
			}
		})
	}
}
