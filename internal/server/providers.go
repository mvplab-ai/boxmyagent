package server

import (
	"context"
	"errors"
	"time"

	"boxmyagent/internal/gpu"
	"boxmyagent/internal/kube"
	"boxmyagent/internal/microvm"
	rt "boxmyagent/internal/runtime"
)

// The runtime owns termination, but persistent volume reclamation is a
// separate step. Never delete the local journal on an incomplete reclaim.
type projectIdentity interface {
	Binding(string, string) (map[string]any, error)
	Resources(rt.Spec) (map[string]any, error)
}

type volumes interface {
	CheckProject(string, string) error
	Destroy(context.Context, rt.Spec) error
}

type replacementFencer interface {
	FenceReplacement(context.Context, rt.Spec, int, string) error
}

func fencedDirty(b *box, err error) bool {
	return b.Backend == "firecracker" && errors.Is(err, microvm.ErrFencedDirty)
}

func Open(c Config) (*Server, error) {
	if c.LocalPythonCache && (c.Backend != "local" || !c.Dev) {
		return nil, errors.New("--local-python-cache requires --dev --backend local")
	}
	if c.LiveFork && c.Backend != "firecracker" {
		return nil, errors.New("live fork requires a Firecracker supervisor")
	}
	if c.Backend == "firecracker" {
		if !c.Dev || c.FirecrackerSocket == "" || c.GPUProof != "" || c.Kubernetes != "" || c.Egress || len(c.Images) != 1 {
			return nil, errors.New("Firecracker requires explicit offline qualification mode, a supervisor socket and one pinned image")
		}
		if c.Image == "" {
			c.Image = "python-tests"
		}
		vm, err := microvm.New(c.FirecrackerSocket, c.Images[c.Image])
		if err != nil {
			return nil, err
		}
		if c.LiveFork {
			err = vm.EnableLive()
		} else {
			err = vm.Check(c.Backend)
		}
		if err != nil {
			return nil, err
		}
		s, err := open(c, provider{check: vm.Check, start: vm.Start, run: vm.Run, fence: vm.Fence})
		if err != nil {
			return nil, err
		}
		s.closeVM = vm.Close
		if c.LiveFork {
			s.brancher = vm
		}
		return s, nil
	}
	if c.FirecrackerSocket != "" {
		return nil, errors.New("--firecracker-socket requires --backend firecracker")
	}
	engine := provider{prepareLocal: rt.PrepareLocal, check: rt.Check, start: rt.Start, fence: rt.Fence, run: rt.Run, devices: gpu.Available}
	var claims volumes
	if c.Backend == "kubernetes" {
		if c.Kubernetes == "" || c.Egress || c.GPUProof != "" {
			return nil, errors.New("Kubernetes requires qualified offline projects without GPUs")
		}
		p, err := kube.Load(c.Kubernetes)
		if err != nil {
			return nil, err
		}
		engine = provider{check: p.Check, start: p.Start, fence: p.Fence, run: p.Run}
		claims = p
	} else if c.Kubernetes != "" {
		return nil, errors.New("--kubernetes requires --backend kubernetes")
	}
	if c.GPUProof != "" && c.Backend != "gvisor" {
		return nil, errors.New("--gpu-proof requires --backend gvisor")
	}
	s, err := open(c, engine)
	if err != nil {
		return nil, err
	}
	s.claims = claims
	if c.LocalPythonCache {
		s.pythonCache, err = rt.PreparePythonCache(s.ctx, s.Dir)
		if err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}
func (s *Server) reclaim(p *project, b *box) error {
	if b.Backend != "kubernetes" || b.Instance == "" {
		return nil
	}
	if s.claims == nil {
		return errors.New("Kubernetes provider unavailable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := s.claims.Destroy(ctx, s.spec(p, b)); err != nil {
		b.State = "quarantined"
		b.Warning = "workspace volume reclamation not confirmed"
		return err
	}
	return nil
}
func (s *Server) gpuIDs(image string) []string {
	if s.GPUProof == "" || s.Backend != "gvisor" || s.engine.devices == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 6*time.Second)
	defer cancel()
	ids, err := s.engine.devices(ctx, s.GPUProof, image, s.Backend)
	if err != nil {
		return nil
	}
	return ids
}
func (s *Server) allocateGPU(count int, eligible []string) ([]string, error) {
	if len(eligible) == 0 {
		return nil, gpu.ErrUnavailable
	}
	var used []string
	for _, p := range s.projects {
		for _, b := range p.Boxes {
			if b.State != "destroyed" {
				used = append(used, b.GPU...)
			}
		}
	}
	return gpu.Allocate(count, eligible, used)
}
func (q *request) reserveGPU(b *box) {
	if _, set := q.data["gpu_count"]; !set {
		return
	}
	count := number(q.data, "gpu_count", 0)
	if count < 1 {
		bad("gpu_count must be positive when supplied")
	}
	q.require("gpu")
	if b.Backend != "gvisor" || b.Policy.Network != "none" {
		conflict("gpu_unavailable")
	}
	ids, err := q.allocateGPU(count, q.gpuIDs(b.Image))
	if errors.Is(err, gpu.ErrCapacity) {
		fail(429, "gpu_capacity", "not enough unreserved qualified GPUs")
	}
	if err != nil {
		conflict("gpu_unavailable")
	}
	b.GPU = ids
}

// A reservation belongs to the sandbox. Each principal that activates it
// or sends work must independently hold the GPU scope.
func (k *key) canUseGPU(b *box) bool { return len(b.GPU) == 0 || k.has("gpu") }

func (q *request) requireGPUAccess(b *box) {
	if !q.k.canUseGPU(b) {
		deny()
	}
}
