package main

import (
	"errors"
	"runtime"
	"syscall"
	"unsafe"
)

// Constants in the Linux x86-64 seccomp and prctl UAPI.
const (
	prSetNoNewPrivs = 38
	sysSeccomp      = 317
	setModeFilter   = 1
	filterTSync     = 1
	auditX86_64     = 0xc000003e
	allow           = 0x7fff0000
	deny            = 0x00050000 | uint32(syscall.EPERM)
)

func restrictSockets() error {
	// No NIC exists. Permit Unix sockets and private loopback only.
	// Restrict both socket entry points, block alternate syscall ABIs
	// and disallow io_uring's independent socket creation interface.
	const (
		load = syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS
		jeq  = syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K
		jge  = syscall.BPF_JMP | syscall.BPF_JGE | syscall.BPF_K
		jgt  = syscall.BPF_JMP | syscall.BPF_JGT | syscall.BPF_K
		ret  = syscall.BPF_RET | syscall.BPF_K
	)
	filter := []syscall.SockFilter{
		{Code: load, K: 4}, // seccomp_data.arch
		{Code: jeq, K: auditX86_64, Jt: 1},
		{Code: ret, K: deny},
		{Code: load, K: 0}, // seccomp_data.nr
		{Code: jge, K: 0x40000000, Jf: 1},
		{Code: ret, K: deny},
		{Code: jge, K: 425, Jf: 2}, // io_uring_setup
		{Code: jgt, K: 427, Jt: 1}, // io_uring_register
		{Code: ret, K: deny},
		{Code: jeq, K: syscall.SYS_SOCKET, Jt: 1},
		{Code: jeq, K: syscall.SYS_SOCKETPAIR, Jf: 5},
		{Code: load, K: 16}, // seccomp_data.args[0] (domain), low 32 bits
		{Code: jeq, K: syscall.AF_UNIX, Jt: 3},
		{Code: jeq, K: syscall.AF_INET, Jt: 2},
		{Code: jeq, K: syscall.AF_INET6, Jt: 1},
		{Code: ret, K: deny},
		{Code: ret, K: allow},
	}
	prog := syscall.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	n, _, e := syscall.Syscall(sysSeccomp, setModeFilter, filterTSync, uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(filter)
	if e != 0 {
		return e
	}
	if n != 0 {
		return errors.New("unable to synchronize the workload socket filter")
	}
	return nil
}

func dropPrivileges() error {
	if _, _, e := syscall.AllThreadsSyscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); e != 0 {
		return e
	}
	if err := syscall.Setgroups(nil); err != nil {
		return err
	}
	if err := syscall.Setresgid(userID, userID, userID); err != nil {
		return err
	}
	if err := syscall.Setresuid(userID, userID, userID); err != nil {
		return err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_PRCTL, syscall.PR_SET_DUMPABLE, 0, 0); e != 0 {
		return e
	}
	if osID := syscall.Geteuid(); osID != userID || syscall.Getegid() != userID {
		return errors.New("unprivileged credentials required")
	}
	if err := restrictSockets(); err != nil {
		return err
	}
	fd, err := syscall.Socket(afVsock, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, 0)
	if err == nil {
		syscall.Close(fd)
	}
	if err != syscall.EPERM {
		return errors.New("vsock restriction not active")
	}
	return nil
}
