package runtime

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalPythonCache(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_BACKEND") != "local" {
		t.Skip("requires local conformance host")
	}
	parent := t.TempDir()
	t.Setenv("TMPDIR", "relative-tmp")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := PreparePythonCache(cancelled, parent); err == nil {
		t.Fatal("ignored cancellation")
	}
	if entries, err := os.ReadDir(parent); err != nil || len(entries) != 0 {
		t.Fatal("preparation residue", err)
	}
	cache, err := PreparePythonCache(t.Context(), parent)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(cache)
	if !filepath.IsAbs(cache) || filepath.Dir(cache) != parent {
		t.Fatal("unexpected cache root")
	}
	t.Setenv("TMPDIR", parent)
	for range 2 {
		s := Spec{ID: "test", Project: "test", Generation: 1, Workspace: t.TempDir(), Backend: "local", PythonCache: cache}
		var out, errout bytes.Buffer
		cmd := Command{ID: "check", Argv: []string{"python3", "-I", "-B", "-X", "pycache_prefix=/tools/pycache", "-v", "-c", `
import errno, os, sys, unittest
assert sys.pycache_prefix == '/tools/pycache'
assert os.statvfs(sys.pycache_prefix).f_flag & os.ST_RDONLY
assert int.from_bytes(open(unittest.__spec__.cached,'rb').read(8)[4:8],'little') == 3
try:
    open('/tools/pycache/write-test','wb')
except OSError as e:
    assert e.errno == errno.EROFS
else:
    raise RuntimeError('writable cache')
print("ok")
`}}
		code, err := Run(t.Context(), s, cmd, nil, &out, &errout)
		if err != nil || code != 0 || out.String() != "ok\n" || !loadedUnittest(errout.String()) {
			t.Fatalf("error=%v, exit=%d, out=%s, log=%s", err, code, out.String(), errout.String())
		}
	}
}

func loadedUnittest(log string) bool {
	for line := range strings.SplitSeq(log, "\n") {
		if strings.Contains(line, "code object from '/tools/pycache/") && strings.Contains(line, "/unittest/__init__.") {
			return true
		}
	}
	return false
}
