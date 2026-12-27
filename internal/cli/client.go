// Package cli is a thin, unprivileged client. It has no provider dependencies.
package cli

import (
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
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type object map[string]any

func field(m object, key string) string { s, _ := m[key].(string); return s }
func integer(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	}
	return 0
}
func nonce() string           { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

type client struct {
	base, token, state string
	http               *http.Client
	ctx                context.Context
	json               bool
}
type apiError struct{ Data object }

func (e *apiError) Error() string {
	x, _ := e.Data["error"].(map[string]any)
	return fmt.Sprintf("%s: %s", field(x, "code"), field(x, "message"))
}

func validURL(s string) error {
	u, e := url.Parse(s)
	if e != nil || u.Hostname() == "" || u.ForceQuery || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return errors.New("expected service URL without user info or query")
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return errors.New("HTTPS required except on loopback")
	}
	return nil
}
func configDir() (string, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "boxmyagent"), nil
}
func baseURL(s string) string { return strings.TrimSuffix(strings.TrimRight(s, "/"), "/v1") }
func newClient(ctx context.Context, machine bool) (*client, error) {
	base, token := baseURL(os.Getenv("BOXMYAGENT_URL")), os.Getenv("BOXMYAGENT_API_KEY")
	dir, e := configDir()
	if e != nil {
		return nil, e
	}
	if base == "" {
		if token != "" {
			return nil, errors.New("set BOXMYAGENT_URL with BOXMYAGENT_API_KEY")
		}
		data, e := os.ReadFile(filepath.Join(dir, "endpoint"))
		if e != nil {
			return nil, errors.New("set BOXMYAGENT_URL and BOXMYAGENT_API_KEY, or use login --url")
		}
		base = strings.TrimSpace(string(data))
	}
	if e = validURL(base); e != nil {
		return nil, e
	}
	if token == "" {
		lookup := exec.Command("secret-tool", "lookup", "boxmyagent", base)
		if runtime.GOOS == "darwin" {
			lookup = exec.Command("security", "find-generic-password", "-s", "boxmyagent", "-a", base, "-w")
		}
		data, e := lookup.Output()
		if e != nil {
			return nil, errors.New("credential lookup failed. Use login or set BOXMYAGENT_API_KEY")
		}
		token = strings.TrimSpace(string(data))
	}
	if token == "" {
		return nil, errors.New("missing API key")
	}
	cwd, e := os.Getwd()
	if e != nil {
		return nil, e
	}
	// A key fingerprint separates project/principal state without persisting a credential.
	state := filepath.Join(dir, "state", hash([]byte(base+"\x00"+token+"\x00"+cwd)))
	return &client{base, token, state, &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}, ctx, machine}, nil
}
func login(base string) error {
	base = baseURL(base)
	if e := validURL(base); e != nil {
		return e
	}
	dir, e := configDir()
	if e != nil {
		return e
	}
	tty, e := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if e != nil {
		return errors.New("login requires a terminal. Use BOXMYAGENT_URL and BOXMYAGENT_API_KEY for CI")
	}
	defer tty.Close()
	stty := func(opt string) error { cmd := exec.Command("stty", opt); cmd.Stdin = tty; return cmd.Run() }
	if e = stty("-echo"); e != nil {
		return e
	}
	fmt.Fprint(tty, "API key for ", base, ": ")
	var token string
	func() { defer stty("echo"); _, e = fmt.Fscanln(tty, &token) }()
	fmt.Fprintln(tty)
	if e != nil || token == "" {
		return errors.New("no API key supplied")
	}
	cmd := exec.Command("secret-tool", "store", "--label=boxmyagent", "boxmyagent", base)
	cmd.Stdin = strings.NewReader(token)
	if runtime.GOOS == "darwin" {
		// The macOS interactive command reads stdin. Never put secrets on argv.
		if strings.ContainsAny(base+token, "\"\\\r\n\x00") {
			return errors.New("unsupported keychain characters")
		}
		cmd = exec.Command("security", "-i")
		cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s boxmyagent -a %q -w %q\n", base, token))
	}
	if e = cmd.Run(); e != nil {
		return errors.New("could not save to OS credential store. Install secret-tool on Linux, or use BOXMYAGENT_URL and BOXMYAGENT_API_KEY")
	}
	return saveFile(dir, "endpoint", []byte(base))
}
func saveFile(dir, name string, b []byte) error {
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if st, e := os.Lstat(dir); e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return errors.New("client state requires a private directory")
	}
	f, e := os.CreateTemp(dir, ".new-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if e = os.Rename(f.Name(), filepath.Join(dir, name)); e != nil {
		return e
	}
	d, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer d.Close()
	return d.Sync()
}

const replayWindow = 24 * time.Hour

// Remove only our hashed state records. A lost response never extends
// the server-side retry window.
func (c *client) expireState() {
	files, err := os.ReadDir(c.state)
	if err != nil {
		return
	}
	before := time.Now().Add(-replayWindow)
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".json")
		if !ok || len(name) != 64 || !f.Type().IsRegular() {
			continue
		}
		if _, err := hex.DecodeString(name); err != nil {
			continue
		}
		if st, e := f.Info(); e == nil && st.ModTime().Before(before) {
			_ = os.Remove(filepath.Join(c.state, f.Name()))
		}
	}
}
func (c *client) save(name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return saveFile(c.state, hash([]byte(name))+".json", b)
}
func (c *client) load(name string, v any) error {
	b, e := os.ReadFile(filepath.Join(c.state, hash([]byte(name))+".json"))
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func (c *client) progress(f string, a ...any) {
	if !c.json {
		fmt.Fprintf(os.Stderr, f+"\n", a...)
	}
}
func (c *client) raw(method, path string, body any, key string, gen int) ([]byte, error) {
	return c.request(method, path, body, key, gen, 0)
}

func (c *client) request(method, path string, body any, key string, gen int, wait time.Duration) ([]byte, error) {
	var data []byte
	var err error
	file, binary := body.([]byte)
	if binary {
		data = file
	} else if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(c.ctx, method, c.base+"/v1"+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if method == http.MethodGet && wait > 0 {
		req.Header.Set("X-Boxmyagent-Wait-Ms", fmt.Sprint(wait.Milliseconds()))
	}
	if binary {
		req.Header.Set("Content-Type", "application/octet-stream")
	} else if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != "GET" && !(strings.HasPrefix(path, "/commands/") && strings.HasSuffix(path, "/stdin")) {
		if key == "" {
			key = nonce()
		}
		req.Header.Set("Idempotency-Key", key)
	}
	if gen > 0 {
		req.Header.Set("If-Match", fmt.Sprintf("\"%d\"", gen))
	}
	// Pod placement and independent stop/detach evidence can each outlast
	// an ordinary API read. Preserve the caller's cancellation and retry key.
	client := *c.http
	if path == "/runs" || path == "/sandboxes" || strings.HasPrefix(path, "/sandboxes/") && method != "GET" {
		client.Timeout = 4 * time.Minute
		if strings.HasSuffix(path, "/fork") {
			if args, ok := body.(object); ok {
				client.Timeout = time.Duration(max(1, min(8, integer(args["count"])))) * 4 * time.Minute
			}
		}
	}
	r, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	const max = 80 << 20
	data, err = io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil {
		return nil, err
	}
	if len(data) > max {
		return nil, errors.New("response exceeds 80 MiB limit")
	}
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		var m object
		if json.Unmarshal(data, &m) == nil && m["error"] != nil {
			return nil, &apiError{m}
		}
		return nil, fmt.Errorf("%s %s returned HTTP %d", method, path, r.StatusCode)
	}
	return data, nil
}
func (c *client) call(method, path string, body any, key string, gen int) (object, error) {
	return decodeObject(c.raw(method, path, body, key, gen))
}
func decodeObject(data []byte, err error) (object, error) {
	if err != nil {
		return nil, err
	}
	m := object{}
	if len(data) > 0 {
		err = json.Unmarshal(data, &m)
	}
	return m, err
}
func (c *client) get(path string) (object, error) { return c.call("GET", path, nil, "", 0) }
func (c *client) box(name string) (object, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return nil, errors.New("a sandbox ID or name is required")
	}
	return c.get("/sandboxes/" + url.PathEscape(name))
}
func boxPath(box object) string { return "/sandboxes/" + url.PathEscape(field(box, "id")) }
