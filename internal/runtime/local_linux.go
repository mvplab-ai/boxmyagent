//go:build linux

package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

// This development backend intentionally supports only offline execution.
// unshare owns the network namespace. Bubblewrap sets up the filesystem,
// second user namespace and PID namespace. No host shell parses argv.
func localCommand(ctx context.Context, s Spec, c Command) *exec.Cmd {
	args := []string{"--user", "--map-current-user", "--net", "/usr/bin/bwrap",
		"--die-with-parent", "--unshare-pid", "--unshare-user", "--disable-userns",
		"--unshare-ipc", "--unshare-uts", "--hostname", "boxmyagent", "--cap-drop", "ALL",
		"--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib",
		"--ro-bind-try", "/usr/lib64", "/usr/lib64", "--ro-bind-try", "/usr/share", "/usr/share",
		"--ro-bind-try", "/usr/include", "/usr/include", "--ro-bind-try", "/usr/libexec", "/usr/libexec",
		"--symlink", "usr/lib", "/lib", "--symlink", "usr/lib64", "/lib64", "--symlink", "usr/bin", "/bin",
		"--ro-bind-try", "/etc/ld.so.cache", "/etc/ld.so.cache", "--proc", "/proc", "--dev", "/dev",
		"--size", "134217728", "--tmpfs", "/tmp", "--symlink", "/usr/bin/python3", "/tools/python",
		"--bind", s.Workspace, "/workspace", "--chdir", filepath.Join("/workspace", c.Cwd),
		"--clearenv", "--setenv", "PATH", "/tools:/usr/bin:/bin", "--setenv", "HOME", "/tmp",
		"--setenv", "LANG", "C.UTF-8", "--setenv", "TERM", "xterm-256color"}
	if c.ID != "" {
		args = append(args, "--sync-fd", "3")
	}
	if !c.Terminal {
		args = append(args, "--new-session")
	}
	if s.PythonCache != "" {
		args = append(args, "--ro-bind", s.PythonCache, "/tools/pycache")
	}
	if s.Cache != "" {
		args = append(args, "--bind", s.Cache, "/cache")
	}
	for k, v := range c.Env {
		args = append(args, "--setenv", k, v)
	}
	args = append(args, "--")
	args = append(args, c.Argv...)
	cmd := exec.CommandContext(ctx, "/usr/bin/unshare", args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	return cmd
}

func checkLocal() error {
	if os.Geteuid() == 0 || os.Getegid() == 0 {
		return errors.New("local requires a non-root user")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	d, err := os.MkdirTemp("", "boxmyagent-probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(d)
	b, err := localCommand(ctx, Spec{Workspace: d}, Command{Argv: []string{"/bin/true"}}).CombinedOutput()
	if err != nil {
		return fmt.Errorf("local requires unprivileged user/net namespaces, unshare and bubblewrap: %w %s", err, b)
	}
	return nil
}

func lockWorkspace(s Spec) (*os.File, error) {
	f, err := os.Open(s.Workspace)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("runtime writer not fenced: %w", err)
	}
	return f, nil
}

func fenceLocal(s Spec) error {
	f, err := lockWorkspace(s)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func runLocal(ctx context.Context, s Spec, c Command, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	lock, err := lockWorkspace(s)
	if err != nil {
		return -1, err
	}
	defer lock.Close()
	cmd := localCommand(ctx, s, c)
	// Hold the writer lock until bubblewrap exits, including controller loss.
	cmd.ExtraFiles = []*os.File{lock}
	return launch(ctx, cmd, c.Terminal, stdin, stdout, stderr)
}

// openPTY allocates a private Linux terminal. No host TTY or file descriptors
// from the controller are passed as standard streams.
func openPTY() (*os.File, *os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	var n uint32
	ioctl := func(op uintptr, ptr unsafe.Pointer) error {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), op, uintptr(ptr)); errno != 0 {
			return errno
		}
		return nil
	}
	if err = ioctl(syscall.TIOCSPTLCK, unsafe.Pointer(&n)); err == nil {
		err = ioctl(syscall.TIOCGPTN, unsafe.Pointer(&n))
	}
	size := [4]uint16{24, 80}
	if err == nil {
		err = ioctl(syscall.TIOCSWINSZ, unsafe.Pointer(&size))
	}
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	slave, err := os.OpenFile("/dev/pts/"+strconv.Itoa(int(n)), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}
	return master, slave, nil
}

func launch(ctx context.Context, cmd *exec.Cmd, terminal bool, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	var master, slave *os.File
	var feed io.WriteCloser
	var err error
	cmd.WaitDelay = 2 * time.Second
	if terminal {
		master, slave, err = openPTY()
		if err != nil {
			return -1, err
		}
		defer master.Close()
		defer slave.Close()
		cmd.Stdin = slave
		cmd.Stdout = slave
		cmd.Stderr = slave
		cmd.SysProcAttr.Setsid = true
		cmd.SysProcAttr.Setctty = true
		feed = master
	} else {
		cmd.Stdout = stdout
		cmd.Stderr = stderr
		if stdin != nil {
			feed, err = cmd.StdinPipe()
			if err != nil {
				return -1, err
			}
			defer feed.Close()
		}
	}
	if err = cmd.Start(); err != nil {
		return -1, err
	}
	if stdin != nil {
		// Using cmd.Stdin directly can block Wait forever on a client that has
		// sent no input. The caller owns and closes its input on return.
		go func() {
			_, _ = io.Copy(feed, stdin)
			if !terminal {
				_ = feed.Close()
			}
		}()
	}
	if terminal {
		slave.Close()
		drained := make(chan struct{})
		go func() { defer close(drained); _, _ = io.Copy(stdout, master) }()
		defer func() {
			select {
			case <-drained:
			case <-time.After(2 * time.Second):
				master.Close()
				<-drained
			}
		}()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if err == nil {
		return 0, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return 128 + int(status.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	return -1, err
}
