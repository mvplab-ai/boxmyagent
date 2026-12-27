package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"

	rt "boxmyagent/internal/runtime"
)

const (
	privateRoot = "/run/.boxmyagent"
	cgroups     = privateRoot + "/cgroup"
	jobs        = cgroups + "/jobs"
)

// The mount is behind a root-only directory. PID 1 retains a close-on-exec
// descriptor for clone3(CLONE_INTO_CGROUP), never a writable pathname.
// The task and common ancestor need delegation to admit this one transition.
func prepareGroup() (*os.File, error) {
	for _, path := range []string{privateRoot, cgroups} {
		if err := os.Mkdir(path, 0700); err != nil {
			return nil, err
		}
	}
	if err := mount("none", cgroups, "cgroup2", syscall.MS_NOSUID|syscall.MS_NOEXEC|syscall.MS_NODEV, ""); err != nil {
		return nil, err
	}
	if err := os.Mkdir(jobs, 0755); err != nil {
		return nil, err
	}
	for _, path := range []string{cgroups, jobs} {
		if err := os.Chown(path+"/cgroup.procs", userID, -1); err != nil {
			return nil, err
		}
	}
	return os.Open(jobs)
}

const (
	checkGroup byte = iota
	freezeGroup
	bindParent
	bindChild
	releaseGroup
	reapGroup
)

type guestControl struct {
	channel  *os.File
	listener int
}

func (c *guestControl) accept() (io.ReadWriteCloser, error) {
	fd, err := hostStream(c.listener)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "vm-data"), nil
}

func (c *guestControl) reap() error {
	if err := c.call(reapGroup, 0); err != nil {
		return err
	}
	// Reap any adopted descendants. The freezer is the only live
	// child outside the verified-empty workload cgroup.
	for {
		pid, err := syscall.Wait4(-1, nil, syscall.WNOHANG, nil)
		if err != nil || pid == 0 {
			return err
		}
	}
}

// This is the entire privileged interface, over an inherited private socket.
// It accepts no user-controlled filenames, executable names or process IDs.
func (c *guestControl) call(action byte, millis int64) error {
	var buf [9]byte
	buf[0] = action
	binary.BigEndian.PutUint64(buf[1:], uint64(millis))
	if _, err := c.channel.Write(buf[:]); err != nil {
		return err
	}
	if _, err := io.ReadFull(c.channel, buf[:1]); err != nil {
		return fmt.Errorf("freezer command %d: %w", action, err)
	}
	if buf[0] != action {
		return errors.New("wrong freezer acknowledgement")
	}
	return nil
}

func serveLive(owner string) error {
	group, err := prepareGroup()
	if err != nil {
		return err
	}
	defer group.Close()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	control := guestControl{channel: os.NewFile(uintptr(pair[0]), "vm-freezer")}
	defer control.channel.Close()
	other := os.NewFile(uintptr(pair[1]), "vm-monitor")
	cmd := exec.Command("/proc/self/exe", "--freezer")
	cmd.Dir = "/"
	cmd.Env = []string{}
	cmd.ExtraFiles = []*os.File{other}
	cmd.Stderr = os.Stderr
	err = cmd.Start()
	other.Close()
	if err != nil {
		return err
	}
	if err := control.call(checkGroup, 0); err != nil {
		return err
	}
	control.listener, err = listenHost()
	if err != nil {
		return err
	}
	defer syscall.Close(control.listener)
	if err := dropPrivileges(); err != nil {
		return err
	}
	// Confirm atomic placement works before accepting a single command.
	probe := exec.Command("/bin/sh", "-c", `IFS= read -r cg </proc/self/cgroup &&
		test "$cg" = 0::/jobs && test ! -x /run/.boxmyagent && test ! -r /proc/1/fd/0`)
	probe.SysProcAttr = &syscall.SysProcAttr{UseCgroupFD: true, CgroupFD: int(group.Fd())}
	if err := probe.Run(); err != nil {
		return fmt.Errorf("guest cgroup probe failed: %w", err)
	}
	return rt.ServeLiveGuest(owner, rt.VMControls{
		Group: group, Accept: control.accept,
		Freeze: func() error { return control.call(freezeGroup, 0) },
		Bind: func(child bool, millis int64) error {
			if child {
				return control.call(bindChild, millis)
			}
			return control.call(bindParent, millis)
		},
		Release: func(deadline int64) error { return control.call(releaseGroup, deadline) },
		Reap:    control.reap,
	})
}

func reseeds() (int, error) {
	records := make([]byte, 1<<20)
	n, err := syscall.Klogctl(3, records)
	if err != nil {
		return 0, err
	}
	return bytes.Count(records[:n], []byte("reseeded due to virtual machine fork")), nil
}

func frozenTasks() ([]string, error) {
	if err := awaitEvent(jobs, "frozen 1"); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(jobs + "/cgroup.procs")
	if err != nil {
		return nil, err
	}
	pids := strings.Fields(string(data))
	if len(pids) == 0 {
		return nil, errors.New("empty frozen group")
	}
	slices.Sort(pids)
	return pids, nil
}

type freezer struct {
	tasks    []string
	baseline int
	bound    bool
	child    bool
}

func (f *freezer) verify(child bool) error {
	tasks, err := frozenTasks()
	if err != nil {
		return err
	}
	if !slices.Equal(tasks, f.tasks) {
		return errors.New("frozen task identity changed")
	}
	now, err := reseeds()
	if err != nil {
		return err
	}
	if (child && now <= f.baseline) || (!child && now != f.baseline) {
		return errors.New("unverified VM generation")
	}
	return nil
}

func (f *freezer) handle(action byte, millis int64) error {
	if f.tasks == nil {
		switch action {
		case checkGroup:
			_, err := reseeds()
			return err
		case reapGroup:
			return retireTasks(jobs)
		case freezeGroup:
			if err := os.WriteFile(jobs+"/cgroup.freeze", []byte("1"), 0); err != nil {
				return err
			}
			var err error
			f.tasks, err = frozenTasks()
			if err != nil {
				return err
			}
			syscall.Sync()
			f.baseline, err = reseeds()
			return err
		}
	} else if !f.bound && (action == bindParent || action == bindChild) {
		if millis < 1577836800000 || millis >= 4102444800000 {
			return errors.New("invalid host time")
		}
		f.child = action == bindChild
		if err := f.verify(f.child); err != nil {
			return err
		}
		tv := syscall.NsecToTimeval(millis * 1000000)
		if err := syscall.Settimeofday(&tv); err != nil {
			return err
		}
		f.bound = true
		return nil
	} else if f.bound && action == releaseGroup {
		if err := f.verify(f.child); err != nil {
			return err
		}
		if err := releaseBefore(jobs, millis); err != nil {
			return err
		}
		*f = freezer{}
		return nil
	}
	return errors.New("unexpected freezer transition")
}

func runFreezer() error {
	if os.Getpid() == 1 || os.Getppid() != 1 || os.Geteuid() != 0 {
		return errors.New("invalid freezer launch")
	}
	if _, _, e := syscall.Syscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); e != 0 {
		return e
	}
	if _, _, e := syscall.AllThreadsSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); e != 0 {
		return e
	}
	if err := restrictSockets(); err != nil {
		return err
	}
	channel := os.NewFile(3, "monitor")
	defer channel.Close()
	var state freezer
	var buf [9]byte
	for {
		if _, err := io.ReadFull(channel, buf[:]); err != nil {
			return err
		}
		if err := state.handle(buf[0], int64(binary.BigEndian.Uint64(buf[1:]))); err != nil {
			return err
		}
		if _, err := channel.Write(buf[:1]); err != nil {
			return err
		}
	}
}
