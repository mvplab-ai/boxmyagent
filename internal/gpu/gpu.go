// Package gpu gates NVIDIA compute on a matching, operator-owned hardware
// qualification. Device IDs and evidence paths must never be client inputs.
package gpu

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

var (
	ErrCapacity    = errors.New("no unreserved qualified GPU")
	ErrUnavailable = errors.New("NVIDIA compute requires a fresh matching hardware qualification on Docker with gVisor")
	uuid           = regexp.MustCompile(`^GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	pinned         = regexp.MustCompile(`^([a-z0-9][a-z0-9./:_-]*@)?sha256:[a-f0-9]{64}$`)
)

// Allocate must run inside the controller's exclusive admission transaction.
// used must include pending, retiring and quarantined claims across projects.
func Allocate(count int, eligible, used []string) ([]string, error) {
	if count == 0 {
		return nil, nil
	}
	if count < 0 {
		return nil, ErrUnavailable
	}
	ids := slices.Clone(eligible)
	slices.Sort(ids)
	free := []string{}
	for i, v := range ids {
		if !uuid.MatchString(v) || i > 0 && ids[i-1] == v {
			return nil, ErrUnavailable
		}
		if !slices.Contains(used, v) {
			free = append(free, v)
		}
	}
	if len(free) < count {
		return nil, ErrCapacity
	}
	return free[:count:count], nil
}

type Card struct{ UUID, Model, Driver string }
type Host struct {
	Architecture, Kernel, Engine, DaemonID, Runsc, RunscHash, Toolkit, ToolkitHash, HookHash string
	Args                                                                                     []string
	Cards                                                                                    []Card
}
type Evidence struct {
	Version     int
	TestedAt    time.Time
	Image       string
	Host        Host
	CPUIsolated bool
	// One successful exclusive CUDA computation per physical device.
	Verified []string
}

// Check requires positive verification for the exact host, all devices,
// software stack and immutable image. A backend label alone proves nothing.
func (e Evidence) Check(h Host, image string, at time.Time) ([]string, error) {
	if e.Version != 1 || !e.CPUIsolated || !pinned.MatchString(image) || e.Image != image ||
		at.Before(e.TestedAt) || at.Sub(e.TestedAt) > 7*24*time.Hour || !reflect.DeepEqual(h, e.Host) ||
		len(e.Verified) == 0 || len(h.Cards) != len(e.Verified) {
		return nil, ErrUnavailable
	}
	for i, d := range h.Cards {
		if e.Verified[i] != d.UUID {
			return nil, ErrUnavailable
		}
	}
	return Allocate(len(e.Verified), e.Verified, nil)
}

// Available never initializes a GPU for a CPU-only deployment.
func Available(ctx context.Context, proof, image, backend string) ([]string, error) {
	if backend != "gvisor" || !filepath.IsAbs(proof) || !pinned.MatchString(image) {
		return nil, ErrUnavailable
	}
	e, err := readEvidence(proof)
	if err != nil {
		return nil, ErrUnavailable
	}
	if e.Image != image {
		return nil, ErrUnavailable
	}
	h, err := Probe(ctx)
	if err != nil {
		return nil, ErrUnavailable
	}
	return e.Check(h, image, time.Now())
}

func readEvidence(path string) (Evidence, error) {
	var e Evidence
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return e, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 64<<10 {
		return e, ErrUnavailable
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 && int(stat.Uid) != os.Geteuid() {
		return e, ErrUnavailable
	}
	d := json.NewDecoder(io.LimitReader(f, 65537))
	d.DisallowUnknownFields()
	if d.Decode(&e) != nil || d.Decode(new(any)) != io.EOF {
		return e, ErrUnavailable
	}
	return e, nil
}

// Validate binds the exact reserved subset to the currently verified pool.
// Never pass "all", indexes, abbreviated UUIDs or MIG identifiers to Docker.
func Validate(ctx context.Context, proof, image, backend string, assigned []string) error {
	if len(assigned) == 0 {
		return nil
	}
	eligible, err := Available(ctx, proof, image, backend)
	if err != nil {
		return err
	}
	if _, err = Allocate(len(assigned), assigned, nil); err != nil {
		return err
	}
	for _, d := range assigned {
		if !slices.Contains(eligible, d) {
			return ErrUnavailable
		}
	}
	return nil
}

func validArgs(args []string) bool {
	enabled := false
	for _, a := range args {
		switch a {
		case "--nvproxy", "--nvproxy=true":
			enabled = true
		case "--platform=systrap", "--nvproxy-allowed-driver-capabilities=compute", "--nvproxy-allowed-driver-capabilities=compute,utility":
		default:
			return false
		}
	}
	return enabled
}

func supportedDriver(version, drivers string) bool {
	for _, line := range strings.Split(drivers, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == version {
			return true
		}
	}
	return false
}
