package server

import (
	rt "boxmyagent/internal/runtime"
	"context"
	"io"
	"path/filepath"
	"testing"
	"time"
)

func testProvider() provider {
	noop := func(context.Context, rt.Spec) error { return nil }
	return provider{check: func(string) error { return nil }, start: noop, fence: noop, run: func(ctx context.Context, _ rt.Spec, c rt.Command, _ io.Reader, out, stderr io.Writer) (int, error) {
		if c.Argv[0] == "block" {
			select {
			case <-ctx.Done():
				return -1, ctx.Err()
			case <-time.After(10 * time.Second):
				return 1, nil
			}
		}
		io.WriteString(out, "fixture output")
		io.WriteString(stderr, "fixture error")
		return 0, nil
	}}
}
func freshServer(t *testing.T) (*Server, string) {
	t.Helper()
	s, e := open(Config{Dir: filepath.Join(t.TempDir(), "store"), Dev: true, Backend: "local", Master: make([]byte, 32)}, testProvider())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(s.Close)
	key, e := s.Bootstrap("one")
	if e != nil {
		t.Fatal(e)
	}
	return s, key
}
