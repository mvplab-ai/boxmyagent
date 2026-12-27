package runtime

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// VMControls is implemented by the guest init. Neither the cloud runtime nor
// a client can supply a cgroup path, a PID, or a replacement connection.
type VMControls struct {
	Group   *os.File
	Accept  func() (io.ReadWriteCloser, error)
	Freeze  func() error
	Bind    func(child bool, millis int64) error
	Release func(deadlineMillis int64) error
	Reap    func() error
}

type vmSession struct {
	VMControls
	data io.ReadWriteCloser
}

// ServeLiveGuest accepts a replacement data stream only after all work is
// frozen and the preceding frame was flushed. Ordinary EOF remains terminal.
func ServeLiveGuest(owner string, controls VMControls) error {
	if err := checkGuest(owner, false); err != nil {
		return err
	}
	stream, err := controls.Accept()
	if err != nil {
		return err
	}
	vm := &vmSession{controls, stream}
	defer func() { vm.data.Close() }()
	return serveSession(owner, owner, "/workspace", false, stream, stream, vm)
}

type vmProcess struct {
	// The reader, delivery to the host, freeze, stream replacement and
	// final exit all share this barrier. No inherited goroutine can carry
	// unacknowledged output into a child.
	mu       sync.Mutex
	finished bool
	session  *vmSession
	cmd      *exec.Cmd
	input    io.WriteCloser
	output   []vmOutput
	buf      [32 << 10]byte
}

type vmOutput struct {
	file *os.File
	fd   int
	dst  io.Writer
	pty  bool
}

// A PTY has no independent write half to close. Preserve the read endpoint
// until the command terminates, as in launch.
type vmTTYInput struct{ io.Writer }

func (vmTTYInput) Close() error { return nil }

func (p *vmProcess) close() {
	if p.input != nil {
		p.input.Close()
	}
	for _, out := range p.output {
		out.file.Close()
	}
}

func (p *vmProcess) sink(f *os.File, dst io.Writer, pty bool) error {
	fd := int(f.Fd())
	p.output = append(p.output, vmOutput{f, fd, dst, pty})
	return syscall.SetNonblock(fd, true)
}

func (s *vmSession) start(cmd *exec.Cmd, terminal bool, stdout, stderr io.Writer) (*vmProcess, error) {
	p := &vmProcess{cmd: cmd, session: s}
	defer func() {
		if cmd.Process == nil {
			p.close()
		}
	}()
	if terminal {
		master, slave, err := openPTY()
		if err != nil {
			return nil, err
		}
		defer slave.Close()
		if err := p.sink(master, stdout, true); err != nil {
			return nil, err
		}
		cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
		cmd.SysProcAttr.Setsid, cmd.SysProcAttr.Setctty = true, true
		p.input = vmTTYInput{master}
	} else {
		stdin, writer, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		defer stdin.Close()
		p.input, cmd.Stdin = writer, stdin
		for _, target := range []struct {
			slot *io.Writer
			dst  io.Writer
		}{{&cmd.Stdout, stdout}, {&cmd.Stderr, stderr}} {
			r, w, err := os.Pipe()
			if err != nil {
				return nil, err
			}
			defer w.Close()
			if err := p.sink(r, target.dst, false); err != nil {
				return nil, err
			}
			*target.slot = w
		}
	}
	// Atomic placement prevents a child process escaping the freezer
	// between exec and a subsequent cgroup.procs write.
	cmd.SysProcAttr.UseCgroupFD = true
	cmd.SysProcAttr.CgroupFD = int(s.Group.Fd())
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return p, nil
}

// Read in the same critical section as delivery. A nonblocking read is
// essential because the producer may be frozen with both pipes open.
func (p *vmProcess) drain(all bool) error {
	for {
		progress := false
		for _, out := range p.output {
			n, err := syscall.Read(out.fd, p.buf[:])
			if err == syscall.EINTR {
				progress = true
				continue
			}
			if err == syscall.EAGAIN || out.pty && err == syscall.EIO {
				continue
			}
			if err != nil {
				return err
			}
			if n > 0 {
				progress = true
				if _, err := out.dst.Write(p.buf[:n]); err != nil {
					return err
				}
			}
		}
		if !all || !progress {
			return nil
		}
	}
}

func (p *vmProcess) wait() (int, error) {
	done := make(chan error, 1)
	go func() { done <- p.cmd.Wait() }()
	poller, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		return -1, err
	}
	defer syscall.Close(poller)
	for _, out := range p.output {
		if err := syscall.EpollCtl(poller, syscall.EPOLL_CTL_ADD, out.fd,
			&syscall.EpollEvent{Fd: int32(out.fd), Events: syscall.EPOLLIN}); err != nil {
			return -1, err
		}
	}
	for {
		select {
		case err := <-done:
			p.mu.Lock()
			defer p.mu.Unlock()
			p.finished = true
			defer p.close()
			if e := p.session.Reap(); e != nil {
				return -1, e
			}
			if err := p.drain(true); err != nil {
				return -1, err
			}
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
					return 128 + int(status.Signal()), nil
				}
				return exit.ExitCode(), nil
			}
			return 0, err
		default:
		}
		var events [2]syscall.EpollEvent
		n, err := syscall.EpollWait(poller, events[:], 50)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return -1, err
		}
		if n > 0 {
			p.mu.Lock()
			err := p.drain(false)
			p.mu.Unlock()
			if err != nil {
				return -1, err
			}
			// Do not spin if a command closes stdout early.
			for _, event := range events[:n] {
				if event.Events&syscall.EPOLLIN == 0 {
					_ = syscall.EpollCtl(poller, syscall.EPOLL_CTL_DEL, int(event.Fd), nil)
				}
			}
		}
	}
}

func controlFrame(frames *bufio.Scanner, kind string, req packet) (packet, error) {
	var frame packet
	if !frames.Scan() || len(frames.Bytes()) > 2048 || json.Unmarshal(frames.Bytes(), &frame) != nil ||
		frame.Kind != kind || frame.Session != req.Session || frame.Op != req.Op || !containerID.MatchString(frame.Owner) ||
		frame.Command != nil || frame.Data != nil || frame.Exit != 0 || frame.PodUID != "" {
		return packet{}, errors.New("bad live control frame")
	}
	return frame, nil
}

func (p *vmProcess) branch(req packet, frames **bufio.Scanner, enc **json.Encoder) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished || !containerID.MatchString(req.Op) || !containerID.MatchString(req.Session) ||
		!containerID.MatchString(req.Owner) || req.Time != 0 || req.Data != nil || req.Command != nil ||
		req.Exit != 0 || req.PodUID != "" {
		return "", errors.New("unavailable live workload")
	}
	vm := p.session
	if err := vm.Freeze(); err != nil {
		return "", err
	}
	if err := p.drain(true); err != nil {
		return "", err
	}
	req.Kind = "frozen"
	if err := (*enc).Encode(req); err != nil {
		return "", err
	}
	if err := vm.data.Close(); err != nil {
		return "", err
	}
	stream, err := vm.Accept()
	if err != nil {
		return "", err
	}
	vm.data = stream
	*frames = guestScanner(stream)
	*enc = json.NewEncoder(stream)
	bind, err := controlFrame(*frames, "bind", req)
	if err != nil || bind.Time < 1577836800000 || bind.Time >= 4102444800000 {
		return "", errors.New("invalid branch binding")
	}
	if err := vm.Bind(bind.Owner != req.Owner, bind.Time); err != nil {
		return "", err
	}
	req.Owner, req.Kind = bind.Owner, "bound"
	if err := (*enc).Encode(req); err != nil {
		return "", err
	}
	release, err := controlFrame(*frames, "release", req)
	if err != nil || release.Owner != req.Owner || release.Time <= time.Now().UnixMilli() || release.Time >= 4102444800000 {
		return "", errors.New("unverified branch release")
	}
	if err := vm.Release(release.Time); err != nil {
		return "", err
	}
	req.Kind = "released"
	if err := (*enc).Encode(req); err != nil {
		return "", err
	}
	return req.Owner, nil
}
