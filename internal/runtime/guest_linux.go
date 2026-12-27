package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"boxmyagent/internal/bridge"
)

const proxyPath = "/run/boxmyagent/proxy.sock"
const proxyCA = "/run/boxmyagent/ca.crt"

// Only guest loopback is present. This relay carries arbitrary client bytes
// to the host HTTP parser, which makes every policy and identity decision.
func relay() error {
	if _, err := os.Stat(proxyCA); err != nil {
		return err
	}
	probe, err := net.DialTimeout("unix", proxyPath, 2*time.Second)
	if err != nil {
		return err
	}
	probe.Close()
	listener, err := net.Listen("tcp4", "127.0.0.1:18080")
	if err != nil {
		return err
	}
	slots := make(chan struct{}, 64)
	go func() {
		for {
			slots <- struct{}{}
			downstream, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { <-slots }()
				defer downstream.Close()
				upstream, err := net.DialTimeout("unix", proxyPath, 3*time.Second)
				if err != nil {
					return
				}
				defer upstream.Close()
				go func() { _, _ = io.Copy(upstream, downstream); upstream.(*net.UnixConn).CloseWrite() }()
				_, _ = io.Copy(downstream, upstream)
			}()
		}
	}()
	return nil
}

type guestWriter struct {
	session, stream string
	send            func(packet) error
}

func (w guestWriter) Write(b []byte) (int, error) {
	written := 0
	for len(b) > 0 {
		n := min(len(b), 32<<10)
		if err := w.send(packet{Kind: w.stream, Session: w.session, Data: b[:n]}); err != nil {
			return written, err
		}
		written += n
		b = b[n:]
	}
	return written, nil
}

func guestCmd(c Command, proxy bool) (*exec.Cmd, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	cwd, err := filepath.EvalSymlinks(filepath.Join("/workspace", c.Cwd))
	if err != nil || cwd != "/workspace" && !strings.HasPrefix(cwd, "/workspace/") {
		return nil, errors.New("invalid workspace cwd")
	}
	cmd := &exec.Cmd{Args: c.Argv, Dir: cwd, Path: c.Argv[0], SysProcAttr: &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}}
	if !strings.Contains(cmd.Path, "/") {
		cmd.Path, err = exec.LookPath(cmd.Path)
		if err != nil {
			return nil, err
		}
	}
	cmd.Env = []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=/tmp", "LANG=C.UTF-8", "TERM=xterm-256color"}
	for k, v := range c.Env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	if proxy {
		for _, name := range []string{"http_proxy", "https_proxy", "HTTP_PROXY", "HTTPS_PROXY"} {
			cmd.Env = append(cmd.Env, name+"=http://127.0.0.1:18080")
		}
		for _, name := range []string{"SSL_CERT_FILE", "REQUESTS_CA_BUNDLE", "GIT_SSL_CAINFO", "PIP_CERT", "CURL_CA_BUNDLE", "NODE_EXTRA_CA_CERTS"} {
			cmd.Env = append(cmd.Env, name+"="+proxyCA)
		}
	}
	return cmd, nil
}

// PID 1 reaps detached descendants before relinquishing the writer lease.
// The controller fences the entire container if this cannot be established.
func reapGuest() error {
	if os.Getpid() != 1 || os.Geteuid() == 0 {
		return errors.New("not running as unprivileged namespace init")
	}
	for attempts := 0; attempts < 100; attempts++ {
		if err := syscall.Kill(-1, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
		for {
			pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
			if err == syscall.ECHILD {
				return nil
			}
			if err != nil {
				return err
			}
			if pid == 0 {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	return errors.New("could not verify guest tree termination")
}

// ServeGuest is only valid as non-root PID 1. The workload never inherits
// attach descriptors. Non-dumpability blocks same-uid /proc/1/fd reopening.
func ServeGuest(owner string, proxy bool) error {
	if err := checkGuest(owner, proxy); err != nil {
		return err
	}
	return serveFrames(owner, proxy, os.Stdin, os.Stdout)
}

func checkGuest(owner string, proxy bool) error {
	if os.Getpid() != 1 || os.Geteuid() == 0 || os.Getegid() == 0 || !containerID.MatchString(owner) {
		return errors.New("invalid guest launch")
	}
	if _, _, e := syscall.Syscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); e != 0 {
		return e
	}
	if err := syscall.Access("/workspace", 2); err != nil {
		return err
	}
	if err := exec.Command("/bin/sh", "-c", `test ! -r /proc/1/fd/0 && test ! -w /proc/1/fd/1`).Run(); err != nil {
		return errors.New("writable management descriptors")
	}
	if proxy {
		if err := relay(); err != nil {
			return err
		}
	}
	return nil
}

func serveFrames(owner string, proxy bool, in io.Reader, out io.Writer) error {
	return serveWorkspace(owner, os.Getenv("BOXMYAGENT_POD_UID"), "/workspace", proxy, in, out)
}

func serveWorkspace(owner, podUID, root string, proxy bool, in io.Reader, out io.Writer) error {
	return serveSession(owner, podUID, root, proxy, in, out, nil)
}

func guestScanner(in io.Reader) *bufio.Scanner {
	frames := bufio.NewScanner(in)
	// Kubernetes can retain an unfinished line across attach connections.
	// Leave room for the next handshake without growing the command limit.
	frames.Buffer(nil, (1<<20)+256)
	return frames
}

func serveSession(owner, podUID, root string, proxy bool, in io.Reader, out io.Writer, live *vmSession) error {
	const lineLimit, helloLimit = 1 << 20, 256
	frames := guestScanner(in)
	frame := func() ([]byte, error) {
		raw := frames.Bytes()
		if podUID != "" {
			// A literal tab cannot occur inside a JSON string and our compact
			// encoder emits none. Only a canonical health packet may discard
			// an unterminated prefix. Never terminate that prefix with a new
			// newline, which could dispatch a command from the old stream.
			if at := bytes.LastIndexByte(raw, '\t'); at >= 0 {
				raw = raw[at+1:]
				var hello packet
				if len(raw) > helloLimit || json.Unmarshal(raw, &hello) != nil || !identifier.MatchString(hello.Session) {
					return nil, errors.New("invalid guest handshake")
				}
				want, _ := json.Marshal(packet{Kind: "health", Session: hello.Session})
				if !bytes.Equal(raw, want) {
					return nil, errors.New("invalid guest handshake")
				}
			}
		}
		if len(raw) >= lineLimit {
			return nil, errors.New("oversized frame")
		}
		return raw, nil
	}
	enc := json.NewEncoder(out)
	var writes sync.Mutex
	send := func(p packet) error {
		writes.Lock()
		defer writes.Unlock()
		return enc.Encode(p)
	}
	var mu sync.Mutex
	var feed io.WriteCloser
	var active *vmProcess
	var session string
	used := map[string]bool{}
	// A Pod must receive a complete mirror before its first execution.
	// Incomplete imports block all execution until an authoritative push.
	needsImport := podUID != ""
	var pending *packet
	for {
		var req packet
		if pending != nil {
			req = *pending
			pending = nil
		} else {
			if !frames.Scan() {
				return frames.Err()
			}
			raw, err := frame()
			if err != nil || json.Unmarshal(raw, &req) != nil {
				return errors.New("invalid frame")
			}
		}
		if !identifier.MatchString(req.Session) {
			return errors.New("invalid request")
		}
		mu.Lock()
		if req.Kind == "health" {
			// A recovery probe cannot close, steal, or interrupt a live command.
			kind := "busy"
			if feed == nil {
				kind = "ready"
				session = req.Session
			}
			mu.Unlock()
			if err := send(packet{Kind: kind, Owner: owner, PodUID: podUID, Session: req.Session}); err != nil {
				return err
			}
			continue
		}
		if session != req.Session || session == "" {
			mu.Unlock()
			if req.Kind == "input" || req.Kind == "eof" {
				continue
			}
			return errors.New("stale control stream")
		}
		switch req.Kind {
		case "import", "export":
			if feed != nil || req.Kind == "export" && needsImport {
				mu.Unlock()
				if err := send(packet{Kind: "error", Session: req.Session}); err != nil {
					return err
				}
				continue
			}
			// The scanner belongs only to the management goroutine. No
			// process is active and access stays serialized through commit.
			session = ""
			mu.Unlock()
			if req.Kind == "import" {
				needsImport = true
			}
			write := func(b []byte) error {
				writes.Lock()
				defer writes.Unlock()
				return enc.Encode(json.RawMessage(b))
			}
			read := func() ([]byte, error) {
				if !frames.Scan() {
					return nil, io.ErrUnexpectedEOF
				}
				b, err := frame()
				if err != nil {
					return nil, err
				}
				var header struct{ Kind, Session string }
				if json.Unmarshal(b, &header) != nil {
					return nil, errors.New("invalid frame")
				}
				if header.Kind == "health" && header.Session != req.Session {
					// A disconnected stream may never send an EOF. Let a
					// new handshake discard the incomplete transfer.
					pending = &packet{Kind: "health", Session: header.Session}
					return nil, io.ErrUnexpectedEOF
				}
				return b, nil
			}
			err := bridge.Serve(context.Background(), root, req.Session, req.Kind, write, read)
			if err != nil {
				if pending == nil {
					if err = send(packet{Kind: "error", Session: req.Session}); err != nil {
						return err
					}
				}
				continue
			}
			needsImport = false
		case "exec":
			c := req.Command
			if needsImport || feed != nil || c == nil || used[c.ID] || len(used) >= 10000 {
				return errors.New("unavailable command")
			}
			used[c.ID] = true
			cmd, err := guestCmd(*c, proxy)
			if err != nil {
				return err
			}
			var run func() (int, error)
			stdout := guestWriter{req.Session, "stdout", send}
			stderr := guestWriter{req.Session, "stderr", send}
			if live != nil {
				active, err = live.start(cmd, c.Terminal, stdout, stderr)
				if err != nil {
					return err
				}
				feed, run = active.input, active.wait
			} else {
				reader, writer := io.Pipe()
				feed = writer
				run = func() (int, error) {
					code, err := launch(context.Background(), cmd, c.Terminal, reader, stdout, stderr)
					reader.Close()
					writer.Close()
					if reapErr := reapGuest(); reapErr != nil {
						os.Exit(1)
					}
					return code, err
				}
			}
			mu.Unlock()
			go func(id string) {
				code, err := run()
				mu.Lock()
				feed, active = nil, nil
				session = ""
				mu.Unlock()
				kind := "exit"
				if err != nil {
					kind = "error"
				}
				if send(packet{Kind: kind, Session: id, Exit: code}) != nil {
					os.Exit(1)
				}
			}(req.Session)
		case "freeze":
			if live == nil || active == nil || req.Owner != owner {
				mu.Unlock()
				return errors.New("live fork unavailable")
			}
			next, err := active.branch(req, &frames, &enc)
			if err != nil {
				mu.Unlock()
				return err
			}
			owner, podUID = next, next
			mu.Unlock()
		case "input", "eof":
			dst := feed
			mu.Unlock()
			if dst == nil {
				return errors.New("command not running")
			}
			if req.Kind == "eof" {
				dst.Close()
			} else {
				_, _ = dst.Write(req.Data)
			}
		default:
			return errors.New("unsupported message")
		}
	}
}
