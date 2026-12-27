//go:build linux && amd64

package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const (
	cg      = "/sys/fs/cgroup/tasks/"
	afVsock = 40
	hostCID = 2
)

type vmAddr struct {
	Family, Reserved uint16
	Port, CID        uint32
	Pad              [4]byte
}

// One pending job is copied in the worker's private pipe while frozen.
// There is no release message to the worker. Thaw alone causes an external
// receipt, including on any accidental pre-commit execution.
const witnessPath = "/release-witness"

func worker() {
	marker := token()
	_, err := fmt.Fprintln(os.Stdout, marker)
	check(err)
	sc := bufio.NewScanner(os.Stdin)
	if !sc.Scan() {
		panic("pending job lost")
	}
	// Sample immediately, before connect. Send even if the witness is missing.
	// A delayed socket delivery must not turn an early effect into a pass.
	receipt := pendingReceipt(sc.Text(), marker, witnessPath)
	fd, err := syscall.Socket(afVsock, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	check(err)
	a := vmAddr{Family: afVsock, Port: 5061, CID: hostCID}
	_, _, e := syscall.Syscall(syscall.SYS_CONNECT, uintptr(fd), uintptr(unsafe.Pointer(&a)), unsafe.Sizeof(a))
	if e != 0 {
		panic(e)
	}
	f := os.NewFile(uintptr(fd), "recorder")
	_, err = fmt.Fprintln(f, receipt)
	check(err)
	var ack [1]byte
	_, err = io.ReadFull(f, ack[:])
	check(err)
	f.Close()
}

func listen() int {
	fd, err := syscall.Socket(afVsock, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	check(err)
	a := vmAddr{Family: afVsock, Port: 5060, CID: ^uint32(0)}
	_, _, e := syscall.Syscall(syscall.SYS_BIND, uintptr(fd), uintptr(unsafe.Pointer(&a)), unsafe.Sizeof(a))
	if e != 0 {
		panic(e)
	}
	check(syscall.Listen(fd, 8))
	return fd
}

func accept(fd int) *os.File {
	for {
		var a vmAddr
		n := uint32(unsafe.Sizeof(a))
		c, _, e := syscall.Syscall6(syscall.SYS_ACCEPT4, uintptr(fd), uintptr(unsafe.Pointer(&a)), uintptr(unsafe.Pointer(&n)), syscall.SOCK_CLOEXEC, 0, 0)
		if e == syscall.EINTR || e == syscall.ECONNABORTED || e == syscall.ECONNRESET {
			continue
		}
		if e != 0 {
			panic(e)
		}
		if n == uint32(unsafe.Sizeof(a)) && a.Family == afVsock && a.CID == hostCID {
			return os.NewFile(c, "control")
		}
		syscall.Close(int(c))
	}
}

func read(path string) string {
	b, e := os.ReadFile(path)
	check(e)
	return strings.TrimSpace(string(b))
}

func frozen() bool { return strings.Contains(read(cg+"cgroup.events"), "frozen 1") }

func freeze(want bool) {
	bit := "0"
	if want {
		bit = "1"
	}
	check(os.WriteFile(cg+"cgroup.freeze", []byte(bit), 0600))
	end := time.Now().Add(2 * time.Second)
	for frozen() != want {
		if time.Now().After(end) {
			panic("cgroup freezer timeout")
		}
		time.Sleep(time.Millisecond)
	}
	if want {
		syscall.Sync()
	}
}

func reseeds() int {
	b := make([]byte, 1<<20)
	n, e := syscall.Klogctl(3, b)
	check(e)
	return bytes.Count(b[:n], []byte("reseeded due to virtual machine fork"))
}

type identity struct {
	Op, ID, Sandbox, Instance, Command, Service string
	Generation                                  int
	Deadline                                    int64
}

type request struct {
	Action, Input, Hook, Witness string
	Time                         int64
	Identity                     identity
}

type agent struct {
	id             identity
	stdin, pending io.Writer
	stdout         *json.Decoder
	seq            int
	staged         bool
	hook           string
	baseline       int
	tasks          []string
	marker         string
	release        releaseState
}

func (a *agent) handle(r request) map[string]any {
	res := map[string]any{}
	deny := func(msg string) map[string]any { return map[string]any{"error": msg} }
	if r.Action != "status" && r.Action != "bind" && r.Action != "stage" && r.Identity != a.id {
		return deny("identity mismatch")
	}
	switch r.Action {
	case "status":
	case "bind":
		if a.id.Op != "" || r.Identity.ID != "parent" || r.Identity.Op == "" || r.Identity.Generation != 1 {
			return deny("already bound")
		}
		tv := syscall.NsecToTimeval(r.Time * 1e6)
		check(syscall.Settimeofday(&tv))
		a.id = r.Identity
	case "freeze":
		if a.id.Op == "" || frozen() || a.release.digest != "" {
			return deny("bad freeze")
		}
		freeze(true)
		if !slices.Equal(taskPIDs(), a.tasks) {
			return deny("incomplete freeze")
		}
		_, err := fmt.Fprintln(a.pending, a.id.Op)
		check(err)
		a.baseline = reseeds()
	case "stage":
		i := r.Identity
		if !frozen() || a.staged || i.ID == "parent" || i.Op != a.id.Op || i.Generation != 1 || i.Sandbox == a.id.Sandbox || i.Instance == a.id.Instance || i.Command == a.id.Command || i.Service == a.id.Service || i.Deadline != a.id.Deadline {
			return deny("bad stage")
		}
		if reseeds() <= a.baseline {
			return deny("kernel reseed unverified")
		}
		a.id = i
		a.seq = 0
		a.staged = true
	case "release":
		if a.id.Op == "" || r.Time >= a.id.Deadline {
			return deny("deadline expired")
		}
		err := a.release.apply(r.Witness, func() error {
			if !frozen() || !slices.Equal(taskPIDs(), a.tasks) || (a.id.ID == "parent" && reseeds() > a.baseline) {
				return errors.New("unverified clone or cgroup")
			}
			f, err := os.OpenFile(witnessPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0444)
			check(err)
			_, err = io.WriteString(f, r.Witness)
			check(err)
			check(f.Close())
			tv := syscall.NsecToTimeval(r.Time * 1e6)
			check(syscall.Settimeofday(&tv))
			freeze(false)
			if r.Hook != "" {
				cmd := unprivileged("hook", r.Hook)
				a.hook = "ok"
				if cmd.Run() != nil {
					a.hook = "failed"
				}
			}
			return nil
		})
		if err != nil {
			return deny(err.Error())
		}
	case "probe":
		if frozen() || a.id.Op == "" || r.Input == "" {
			return deny("probe refused")
		}
		var fg, bg observation
		_, e := fmt.Fprintln(a.stdin, r.Input)
		check(e)
		check(a.stdout.Decode(&fg))
		conn, e := net.Dial("unix", "/workspace/service.sock")
		check(e)
		check(json.NewDecoder(conn).Decode(&bg))
		conn.Close()
		a.seq++
		res["foreground"], res["background"] = fg, bg
	case "write":
		if frozen() || a.release.digest == "" {
			return deny("write before release")
		}
		for _, p := range []string{"/branch", "/workspace/branch"} {
			check(os.WriteFile(p, []byte(a.id.Instance), 0600))
		}
		syscall.Sync()
	case "read":
		res["root"], res["work"] = read("/branch"), read("/workspace/branch")
	default:
		return deny("unknown call")
	}
	res["identity"], res["seq"] = a.id, a.seq
	a.release.status(res)
	res["frozen"], res["hook"], res["reseeds"] = frozen(), a.hook, reseeds()
	res["writer"] = read("/workspace/active")
	res["tasks"], res["expected_tasks"], res["worker_marker"] = taskPIDs(), a.tasks, a.marker
	res["kernel"] = read("/proc/sys/kernel/osrelease")
	res["populated"] = strings.Contains(read(cg+"cgroup.events"), "populated 1")
	devices, err := os.ReadDir("/sys/class/net")
	check(err)
	for _, dev := range devices {
		if dev.Name() != "lo" {
			return deny("unexpected interface")
		}
	}
	return res
}

func unprivileged(args ...string) *exec.Cmd {
	c := exec.Command("/sbin/init", args...)
	c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: 65534, Gid: 65534}}
	return c
}

func taskPIDs() []string {
	pids := strings.Fields(read(cg + "cgroup.procs"))
	slices.Sort(pids)
	return pids
}

func launch(c *exec.Cmd) string {
	check(c.Start())
	check(os.WriteFile(cg+"cgroup.procs", []byte(fmt.Sprint(c.Process.Pid)), 0600))
	go c.Wait()
	return fmt.Sprint(c.Process.Pid)
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "worker":
			worker()
		case "foreground":
			foreground(os.Stdin, os.Stdout)
		case "background":
			background()
		case "hook":
			if os.Args[2] != "ok" {
				os.Exit(7)
			}
		default:
			panic("invalid mode")
		}
		return
	}
	if os.Getpid() != 1 {
		panic("fixture must be PID 1")
	}
	check(syscall.Mount("proc", "/proc", "proc", 0, ""))
	if !strings.Contains(read("/proc/cmdline"), "boxmyagent.proof=1") {
		panic("wrong image")
	}
	check(syscall.Mount("sysfs", "/sys", "sysfs", 0, ""))
	if _, err := os.Stat("/dev/vdb"); os.IsNotExist(err) {
		check(syscall.Mount("devtmpfs", "/dev", "devtmpfs", 0, ""))
	}
	check(syscall.Mount("/dev/vdb", "/workspace", "ext4", 0, ""))
	check(os.Chown("/workspace", 65534, 65534))
	check(syscall.Mount("none", "/sys/fs/cgroup", "cgroup2", 0, ""))
	check(os.Mkdir(cg, 0755))
	fg := unprivileged("foreground")
	in, e := fg.StdinPipe()
	check(e)
	out, e := fg.StdoutPipe()
	check(e)
	tasks := []string{launch(fg), launch(unprivileged("background"))}
	for {
		if _, err := os.Stat("/workspace/active"); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	job := unprivileged("worker")
	pending, err := job.StdinPipe()
	check(err)
	ready, err := job.StdoutPipe()
	check(err)
	tasks = append(tasks, launch(job))
	slices.Sort(tasks)
	var marker string
	_, err = fmt.Fscanln(ready, &marker)
	check(err)
	a := agent{stdin: in, stdout: json.NewDecoder(out), pending: pending, tasks: tasks, marker: marker}
	go func() {
		for range time.Tick(50 * time.Millisecond) {
			if d := deadline.Load(); d > 0 && time.Now().UnixMilli() >= d {
				check(os.WriteFile(cg+"cgroup.kill", []byte("1"), 0600))
				return
			}
		}
	}()
	fd := listen()
	for {
		conn := accept(fd)
		var req request
		if json.NewDecoder(io.LimitReader(conn, 4096)).Decode(&req) == nil {
			res := a.handle(req)
			deadline.Store(a.id.Deadline)
			_ = json.NewEncoder(conn).Encode(res)
		}
		conn.Close()
	}
}

var deadline atomic.Int64
