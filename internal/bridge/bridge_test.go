package bridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Use a message pipe. A closing side interrupts its peer rather than allowing
// a bad transfer or a mismatched session to block the suite indefinitely.
func transfer(t *testing.T, host, guest string, push bool, mutate func(*frame)) (int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	a, b := make(chan []byte), make(chan []byte)
	sending := func(ch chan []byte) func([]byte) error {
		return func(raw []byte) error {
			select {
			case ch <- raw:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	receiving := func(ch chan []byte) func() ([]byte, error) {
		return func() ([]byte, error) {
			select {
			case b, ok := <-ch:
				if ok {
					return b, nil
				}
				return nil, io.EOF
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	result := make(chan error, 1)
	const session = "token1"
	go func() {
		defer close(b)
		defer cancel()
		raw, e := receiving(a)()
		var begin frame
		if e == nil {
			e = json.Unmarshal(raw, &begin)
		}
		if e == nil {
			e = Serve(ctx, guest, session, begin.Kind, sending(b), receiving(a))
		}
		result <- e
	}()
	moved := 0
	send := func(raw []byte) error {
		var f frame
		if err := json.Unmarshal(raw, &f); err != nil {
			return err
		}
		if f.Kind == "content" {
			moved += len(f.Data)
		}
		if mutate != nil {
			mutate(&f)
			raw, _ = json.Marshal(f)
		}
		return sending(a)(raw)
	}
	op := Push
	if !push {
		op = Pull
	}
	e := op(ctx, host, session, send, receiving(b))
	close(a)
	if e != nil {
		cancel()
	}
	if err := <-result; e == nil {
		e = err
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatal("transfer stalled")
	}
	return moved, e
}
func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func putFile(t *testing.T, root, name string, data []byte) {
	t.Helper()
	p := filepath.Join(root, name)
	must(t, os.MkdirAll(filepath.Dir(p), 0700))
	must(t, os.WriteFile(p, data, 0644))
}
func expectFile(t *testing.T, root, name string, want []byte) {
	t.Helper()
	got, e := os.ReadFile(filepath.Join(root, name))
	must(t, e)
	if !bytes.Equal(got, want) {
		t.Errorf("%s content changed", name)
	}
}
func TestDeltaRoundTrip(t *testing.T) {
	host, guest := t.TempDir(), t.TempDir()
	big := bytes.Repeat([]byte{0, 128, 255, '\n'}, 30000)
	putFile(t, host, "src/go", big)
	putFile(t, host, "zero", nil)
	putFile(t, guest, "old", []byte("stale"))
	count, err := transfer(t, host, guest, true, nil)
	must(t, err)
	if count != len(big) {
		t.Fatal("missing data", count)
	}
	expectFile(t, guest, "src/go", big)
	expectFile(t, guest, "zero", nil)
	if _, e := os.Stat(filepath.Join(guest, "old")); !os.IsNotExist(e) {
		t.Fatal("unexpected retained file")
	}
	must(t, os.Chmod(filepath.Join(host, "src/go"), 0755))
	count, err = transfer(t, host, guest, true, nil)
	must(t, err)
	if count != 0 {
		t.Fatal("mode change retransmitted", count)
	}
	st, e := os.Stat(filepath.Join(guest, "src/go"))
	must(t, e)
	if st.Mode().Perm() != 0755 {
		t.Fatal(st.Mode())
	}
	putFile(t, host, "another", []byte("only"))
	count, err = transfer(t, host, guest, true, nil)
	must(t, err)
	if count != 4 {
		t.Fatal("expected single delta", count)
	}
	putFile(t, guest, "reports/tests.xml", []byte("<ok/>"))
	putFile(t, guest, "src/go", []byte("modified"))
	must(t, os.Remove(filepath.Join(guest, "zero")))
	_, err = transfer(t, host, guest, false, nil)
	must(t, err)
	expectFile(t, host, "reports/tests.xml", []byte("<ok/>"))
	expectFile(t, host, "src/go", []byte("modified"))
	if _, e := os.Stat(filepath.Join(host, "zero")); !os.IsNotExist(e) {
		t.Fatal("deleted input recreated")
	}
}
func TestCorruptOrStaleNeverApplied(t *testing.T) {
	for _, kind := range []string{"data", "offset", "size", "session", "hash", "request", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			host, guest := t.TempDir(), t.TempDir()
			putFile(t, host, "f", bytes.Repeat([]byte("A"), 2*chunk+1))
			putFile(t, guest, "f", []byte("old"))
			_, err := transfer(t, host, guest, true, func(f *frame) {
				if f.Kind != "content" || f.Offset == 0 {
					return
				}
				switch kind {
				case "data":
					f.Data[0] ^= 42
				case "offset":
					f.Offset++
				case "size":
					f.Size = 1 << 30
				case "session":
					f.Session = "foreign"
				case "hash":
					f.Hash = "invalid"
				case "request":
					f.Kind = "exec"
				case "cancelled":
					f.Data = nil
				}
			})
			if err == nil {
				t.Fatal("corruption accepted")
			}
			expectFile(t, guest, "f", []byte("old"))
		})
	}
}
func TestNoLinksAndNoCredentialTransfer(t *testing.T) {
	host, guest := t.TempDir(), t.TempDir()
	putFile(t, host, ".env", []byte("private"))
	putFile(t, host, "job", []byte("approved"))
	_, err := transfer(t, host, guest, true, nil)
	must(t, err)
	if _, e := os.Stat(filepath.Join(guest, ".env")); !os.IsNotExist(e) {
		t.Fatal("credential disclosed")
	}
	outside := t.TempDir()
	putFile(t, outside, "data", []byte("untouched"))
	must(t, os.Symlink(filepath.Join(outside, "data"), filepath.Join(guest, "redirect")))
	if _, e := transfer(t, host, guest, true, nil); e == nil {
		t.Fatal("symlink accepted")
	}
	expectFile(t, outside, "data", []byte("untouched"))
	if _, e := transfer(t, host, guest, false, nil); e == nil {
		t.Fatal("guest link exported")
	}
}
func TestValidateRequestScope(t *testing.T) {
	for _, kind := range []string{"absolute", "escape", "unselected", "duplicate"} {
		t.Run(kind, func(t *testing.T) {
			host := t.TempDir()
			putFile(t, host, "approved", []byte("ok"))
			paths := map[string]string{"absolute": `["/etc/passwd"]`, "escape": `["../secret"]`, "unselected": `[".env"]`, "duplicate": `["approved","approved"]`}[kind]
			need, _ := json.Marshal(frame{Kind: "need", Session: "safe", Hash: digest([]byte(paths)), Size: len(paths), Data: []byte(paths)})
			sends := 0
			err := Push(t.Context(), host, "safe", func(b []byte) error {
				sends++
				if strings.Contains(string(b), "content") {
					t.Fatal("unexpected file content")
				}
				return nil
			}, func() ([]byte, error) { return need, nil })
			if !errors.Is(err, errProtocol) || sends != 2 {
				t.Fatalf("unexpected outcome %v, %d", err, sends)
			}
		})
	}
}
func TestProtectJournalAndWorkspace(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	putFile(t, other, "private", []byte("ok"))
	meta, e := journal(root)
	must(t, e)
	must(t, os.Symlink(other, meta))
	if Recover(root) == nil {
		t.Fatal("journal alias followed")
	}
	expectFile(t, other, "private", []byte("ok"))
	must(t, os.Remove(meta))
	must(t, os.Mkdir(meta, 0700))
	putFile(t, meta, "not-ours", []byte("keep"))
	if Recover(root) == nil {
		t.Fatal("unidentified directory removed")
	}
	expectFile(t, meta, "not-ours", []byte("keep"))
	if Recover("/") == nil || Recover("relative") == nil {
		t.Fatal("invalid root accepted")
	}
}
func TestOverBudgetAndCancelled(t *testing.T) {
	called := false
	send := func([]byte) error { called = true; return nil }
	recv := func() ([]byte, error) { called = true; return nil, io.EOF }
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(Push(ctx, t.TempDir(), "s", send, recv), context.Canceled) || called {
		t.Fatal("cancelled transfer sent data")
	}
	if Serve(t.Context(), t.TempDir(), "bad/name", "import", send, recv) == nil || called {
		t.Fatal("invalid session")
	}
	l := link{t.Context(), "s", send, recv}
	if !errors.Is(l.put("test", []byte{1}, 0), errLimit) || called {
		t.Fatal("oversized payload")
	}
}

func TestTransfer10000(t *testing.T) {
	if os.Getenv("BOXMYAGENT_BRIDGE_SCALE") != "1" {
		t.Skip("set BOXMYAGENT_BRIDGE_SCALE=1 for the full workspace trial")
	}
	host, guest := t.TempDir(), t.TempDir()
	for i := range 10000 {
		name := fmt.Sprintf("file-%05d", i)
		putFile(t, host, name, []byte("before"))
		putFile(t, guest, name, []byte("before"))
	}
	putFile(t, host, "file-00025", []byte("after"))
	for step, want := range []int{5, 0} {
		if step == 1 {
			must(t, os.Chmod(filepath.Join(host, "file-00025"), 0755))
		}
		start := time.Now()
		n, e := transfer(t, host, guest, true, nil)
		must(t, e)
		t.Logf("10000-file transfer %d took %s, content bytes %d", step+1, time.Since(start), n)
		if n != want {
			t.Fatalf("wanted %d bytes, got %d", want, n)
		}
	}
	expectFile(t, guest, "file-00025", []byte("after"))
	st, err := os.Stat(filepath.Join(guest, "file-00025"))
	must(t, err)
	if st.Mode().Perm() != 0755 {
		t.Fatal("mode not transferred")
	}
}
