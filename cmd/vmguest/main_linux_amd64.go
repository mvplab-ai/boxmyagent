package main

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	rt "boxmyagent/internal/runtime"
)

const (
	userID    = 10001
	afVsock   = 40
	hostCID   = 2
	guestPort = 5060
)

type vmAddr struct {
	Family, Reserved uint16
	Port, CID        uint32
	Pad              [4]byte
}

func listenHost() (int, error) {
	fd, err := syscall.Socket(afVsock, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return -1, err
	}
	local := vmAddr{Family: afVsock, Port: guestPort, CID: ^uint32(0)}
	if _, _, e := syscall.Syscall(syscall.SYS_BIND, uintptr(fd), uintptr(unsafe.Pointer(&local)), unsafe.Sizeof(local)); e != 0 {
		syscall.Close(fd)
		return -1, e
	}
	if err = syscall.Listen(fd, 1); err != nil {
		syscall.Close(fd)
		return -1, err
	}
	return fd, nil
}

func hostStream(fd int) (int, error) {
	for {
		var peer vmAddr
		n := uint32(unsafe.Sizeof(peer))
		conn, _, e := syscall.Syscall6(syscall.SYS_ACCEPT4, uintptr(fd), uintptr(unsafe.Pointer(&peer)), uintptr(unsafe.Pointer(&n)), syscall.SOCK_CLOEXEC, 0, 0)
		if e == syscall.EINTR || e == syscall.ECONNABORTED || e == syscall.ECONNRESET {
			continue
		}
		if e != 0 {
			return -1, e
		}
		if n == uint32(unsafe.Sizeof(peer)) && peer.Family == afVsock && peer.CID == hostCID {
			return int(conn), nil
		}
		syscall.Close(int(conn))
	}
}

func mount(source, target, kind string, flags uintptr, options string) error {
	st, err := os.Lstat(target)
	if err != nil || !st.IsDir() {
		return fmt.Errorf("missing real mount point %s", target)
	}
	if err := syscall.Mount(source, target, kind, flags, options); err != nil {
		return fmt.Errorf("mount %s: %w", target, err)
	}
	return nil
}

func prepareDisks() error {
	var root syscall.Statfs_t
	if syscall.Statfs("/", &root) != nil || root.Flags&syscall.MS_RDONLY == 0 {
		return errors.New("read-only root required")
	}
	const restricted = syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC
	if err := mount("sysfs", "/sys", "sysfs", restricted|syscall.MS_RDONLY, ""); err != nil {
		return err
	}
	devices, err := os.ReadDir("/sys/class/net")
	if err != nil {
		return err
	}
	for _, d := range devices {
		if d.Name() != "lo" {
			return errors.New("unexpected network device")
		}
	}
	if _, err := os.Stat("/dev/vdb"); os.IsNotExist(err) {
		if err = mount("devtmpfs", "/dev", "devtmpfs", syscall.MS_NOSUID, "mode=0755"); err != nil {
			return err
		}
	}
	for _, dir := range []string{"/dev/pts", "/dev/shm"} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	}
	if err := mount("devpts", "/dev/pts", "devpts", syscall.MS_NOSUID|syscall.MS_NOEXEC, "newinstance,ptmxmode=0666,mode=0620"); err != nil {
		return err
	}
	if err := syscall.Mount("/dev/pts/ptmx", "/dev/ptmx", "", syscall.MS_BIND, ""); err != nil {
		return fmt.Errorf("ptmx: %w", err)
	}
	for _, dir := range []string{"/tmp", "/dev/shm"} {
		if err := mount("tmpfs", dir, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, "mode=1777,size=64m"); err != nil {
			return err
		}
	}
	if err := mount("tmpfs", "/run", "tmpfs", restricted, "mode=0755,size=4m"); err != nil {
		return err
	}
	if err := mount("/dev/vdb", "/workspace", "ext4", syscall.MS_NOSUID|syscall.MS_NODEV, ""); err != nil {
		return err
	}
	if err := prepareFreshWorkspace("/workspace"); err != nil {
		return err
	}
	if err := os.Chmod("/workspace", 0700); err != nil {
		return err
	}
	return os.Chown("/workspace", userID, userID)
}

func maskBoot() error {
	// The guest command line identifies the controller. Keep it out of
	// workload-visible procfs and prevent access to the kernel boot log.
	if err := os.WriteFile("/proc/sys/kernel/dmesg_restrict", []byte("1"), 0600); err != nil {
		return err
	}
	const empty = "/run/empty"
	if err := os.WriteFile(empty, nil, 0000); err != nil {
		return err
	}
	for _, path := range []string{"/proc/cmdline", "/proc/1/cmdline", "/proc/1/environ"} {
		if err := syscall.Mount(empty, path, "", syscall.MS_BIND, ""); err != nil {
			return fmt.Errorf("mask %s: %w", path, err)
		}
	}
	return nil
}

func serve() error {
	if os.Getpid() != 1 || os.Geteuid() != 0 {
		return errors.New("must start as VM init")
	}
	if err := mount("proc", "/proc", "proc", syscall.MS_NOEXEC|syscall.MS_NODEV|syscall.MS_NOSUID, ""); err != nil {
		return err
	}
	line, err := os.ReadFile("/proc/cmdline")
	if err != nil {
		return err
	}
	owner, err := bootOwner(string(line))
	if err != nil {
		return err
	}
	live, err := liveBoot(string(line))
	if err != nil {
		return err
	}
	if err := prepareDisks(); err != nil {
		return err
	}
	if err := maskBoot(); err != nil {
		return err
	}
	os.Clearenv()
	if err := os.Setenv("PATH", "/usr/local/bin:/usr/bin:/bin"); err != nil {
		return err
	}
	if err := os.Setenv("BOXMYAGENT_POD_UID", owner); err != nil {
		return err
	}
	if err := os.Chdir("/workspace"); err != nil {
		return err
	}
	if live {
		return serveLive(owner)
	}
	// Ordinary guests never reconnect.
	listener, err := listenHost()
	if err != nil {
		return err
	}
	conn, err := hostStream(listener)
	syscall.Close(listener)
	if err != nil {
		return fmt.Errorf("vsock: %w", err)
	}
	for _, target := range []int{0, 1} {
		if err := syscall.Dup2(conn, target); err != nil {
			return err
		}
	}
	if conn > 2 {
		syscall.Close(conn)
	}
	if err := dropPrivileges(); err != nil {
		return fmt.Errorf("drop privileges: %w", err)
	}
	// ServeGuest requires an unprivileged PID 1 and rejects workloads
	// that can reopen its control descriptors. Disconnect is terminal.
	return rt.ServeGuest(owner, false)
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--freezer" {
		if err := runFreezer(); err != nil {
			fmt.Fprintln(os.Stderr, "boxmyagent guest freezer:", err)
		}
		os.Exit(1)
	}
	if err := serve(); err != nil {
		fmt.Fprintln(os.Stderr, "boxmyagent VM guest:", err)
	}
	// There is no reconnect on an abandoned owner. The host must observe
	// process termination before reusing or destroying any disks.
	os.Exit(1)
}
