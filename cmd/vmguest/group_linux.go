package main

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

func awaitEvent(group, event string) error {
	until := time.Now().Add(3 * time.Second)
	for {
		data, err := os.ReadFile(group + "/cgroup.events")
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(string(data), "\n"), event) {
			return nil
		}
		if time.Now().After(until) {
			return errors.New("cgroup did not reach " + event)
		}
		time.Sleep(time.Millisecond)
	}
}

// Check the host's absolute deadline on the corrected guest clock after
// identity verification, immediately before the privileged thaw write.
func releaseBefore(group string, deadline int64) error {
	control, err := os.OpenFile(group+"/cgroup.freeze", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer control.Close()
	if deadline <= time.Now().UnixMilli() || deadline >= 4102444800000 {
		return errors.New("live command deadline expired or invalid")
	}
	if _, err := control.WriteString("0"); err != nil {
		return err
	}
	return awaitEvent(group, "frozen 0")
}

// Only the kernel can enumerate this inaccessible leaf. Resolve every PID
// while the leaf is frozen, so no new task can be spawned during cleanup.
func workloadPIDs(data []byte) ([]int, error) {
	var pids []int
	for _, field := range strings.Fields(string(data)) {
		pid, err := strconv.ParseInt(field, 10, 32)
		if err != nil || pid <= 1 || int(pid) == os.Getpid() || int(pid) == os.Getppid() {
			return nil, errors.New("invalid workload PID")
		}
		pids = append(pids, int(pid))
	}
	slices.Sort(pids)
	return slices.Compact(pids), nil
}

// The same cgroup is reused by clone3 for subsequent commands. A group-wide
// kill can also affect later CLONE_INTO_CGROUP calls on older kernels. Freeze
// remaining descendants instead and kill only their verified process handles.
func retireTasks(group string) error {
	control := group + "/cgroup.freeze"
	if err := os.WriteFile(control, []byte("1"), 0); err != nil {
		return err
	}
	if err := awaitEvent(group, "frozen 1"); err != nil {
		return err
	}
	data, err := os.ReadFile(group + "/cgroup.procs")
	if err != nil {
		return err
	}
	pids, err := workloadPIDs(data)
	if err != nil {
		return err
	}
	for _, pid := range pids {
		proc, err := os.FindProcess(pid)
		if err != nil {
			return err
		}
		err = proc.Kill()
		proc.Release()
		if err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	}
	if err := awaitEvent(group, "populated 0"); err != nil {
		return err
	}
	if err := os.WriteFile(control, []byte("0"), 0); err != nil {
		return err
	}
	return awaitEvent(group, "frozen 0")
}
