// Package runtime runs one writer at a time in a controller-owned workspace.
// Backends are selected explicitly. No call falls back to a weaker backend.
package runtime

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"

	"boxmyagent/internal/gpu"
)

type Spec struct {
	PythonCache string `json:"-"`
	// GPU contains the controller's exact, privately reserved UUIDs.
	GPU                                                              []string
	GPUProof                                                         string
	ID, Project, Backend, Image, Workspace, Cache, Gateway, Instance string
	Generation, CPU, MemoryMB, DiskMB                                int
}

type Command struct {
	ID, Cwd  string
	Argv     []string
	Env      map[string]string
	Terminal bool
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")
var variable = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_]*$")

// Validate checks command fields before durable admission and at the provider boundary.
func (c Command) Validate() error {
	if !identifier.MatchString(c.ID) || len(c.Argv) == 0 || c.Argv[0] == "" {
		return errors.New("command requires a valid ID and nonempty argv")
	}
	if c.Cwd != "" && (!filepath.IsLocal(c.Cwd) || strings.ContainsRune(c.Cwd, 0)) {
		return errors.New("cwd must be relative to the workspace")
	}
	for _, a := range c.Argv {
		if strings.ContainsRune(a, 0) {
			return errors.New("argv contains NUL")
		}
	}
	for k, v := range c.Env {
		if strings.HasPrefix(k, "NVIDIA_") || k == "CUDA_VISIBLE_DEVICES" {
			return errors.New("GPU visibility is controlled by the provider")
		}
		if !variable.MatchString(k) || strings.ContainsRune(v, 0) {
			return errors.New("invalid command environment")
		}
	}
	return nil
}

func (s Spec) validate() error {
	if !identifier.MatchString(s.ID) || s.Generation < 1 || s.Project == "" {
		return errors.New("invalid sandbox identity")
	}
	if os.Geteuid() == 0 || os.Getegid() == 0 {
		return errors.New("operate boxmyagent using a non-root uid and gid")
	}
	if s.PythonCache != "" && s.Backend != "local" {
		return errors.New("prepared Python cache requires local backend")
	}
	var mounts []string
	for _, dir := range []string{s.Workspace, s.Cache, s.Gateway, s.PythonCache} {
		if dir == "" && s.Workspace != "" {
			continue
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil || !filepath.IsAbs(dir) || dir == "/" || resolved != dir || strings.ContainsRune(dir, ',') {
			return fmt.Errorf("runtime requires a canonical private directory")
		}
		for _, other := range mounts {
			if dir == other || strings.HasPrefix(dir, other+"/") || strings.HasPrefix(other, dir+"/") {
				return errors.New("runtime mounts must be disjoint")
			}
		}
		mounts = append(mounts, dir)
		entry, err := os.Stat(dir)
		if err != nil || !entry.IsDir() {
			return errors.New("runtime mount is not a directory")
		}
	}
	if len(s.GPU) > 0 && (s.Backend != "gvisor" || s.Gateway != "") {
		return gpu.ErrUnavailable
	}
	if s.Backend == "local" && s.Gateway != "" {
		return errors.New("local development backend is offline only")
	}
	return nil
}

// Starter completes one sandbox boot after admission.
type Starter func(context.Context, Spec) error

// PrepareLocal performs the real namespace probe before reserving a fresh
// workspace. Only this create may use the result, even on a failed boot.
func PrepareLocal(id string) (Starter, error) {
	if err := Check("local"); err != nil {
		return nil, err
	}
	return checkedLocal(id), nil
}

func checkedLocal(id string) Starter {
	var used atomic.Bool
	return func(ctx context.Context, s Spec) error {
		if used.Swap(true) || s.Backend != "local" || s.ID != id || s.Generation != 1 {
			return errors.New("invalid local readiness result")
		}
		if err := validateStart(ctx, s); err != nil {
			return err
		}
		return ctx.Err()
	}
}

func validateStart(ctx context.Context, s Spec) error {
	if err := s.validate(); err != nil {
		return err
	}
	return gpu.Validate(ctx, s.GPUProof, s.Image, s.Backend, s.GPU)
}

func Start(ctx context.Context, s Spec) error {
	if err := validateStart(ctx, s); err != nil {
		return err
	}
	if err := Check(s.Backend); err != nil {
		return err
	}
	if s.Backend == "local" {
		return ctx.Err()
	}
	return startDocker(ctx, s)
}

// Fence refuses to treat loss of the runtime daemon as evidence of deletion.
func Fence(ctx context.Context, s Spec) error {
	if !identifier.MatchString(s.ID) {
		return errors.New("invalid sandbox ID")
	}
	switch s.Backend {
	case "local":
		return fenceLocal(s)
	case "docker", "gvisor":
		return fenceDocker(ctx, s)
	}
	return errors.New("unsupported provider")
}

func Run(ctx context.Context, s Spec, c Command, stdin io.Reader, stdout, stderr io.Writer) (int, error) {
	if err := ctx.Err(); err != nil {
		return -1, err
	}
	if err := s.validate(); err != nil {
		return -1, err
	}
	if err := gpu.Validate(ctx, s.GPUProof, s.Image, s.Backend, s.GPU); err != nil {
		return -1, err
	}
	if err := c.Validate(); err != nil {
		return -1, err
	}
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if c.Cwd == "" {
		c.Cwd = "."
	}
	switch s.Backend {
	case "local":
		return runLocal(ctx, s, c, stdin, stdout, stderr)
	case "docker", "gvisor":
		return runDocker(ctx, s, c, stdin, stdout, stderr)
	}
	return -1, errors.New("unsupported provider")
}
