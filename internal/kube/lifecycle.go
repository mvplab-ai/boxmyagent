package kube

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"boxmyagent/internal/bridge"
	rt "boxmyagent/internal/runtime"
)

// binding is a write-ahead intent and an index of the observed UIDs. The
// controller keeps it next to the mirror, never inside the guest filesystem.
type binding struct {
	Cluster, Namespace, Name, Project, Sandbox string
	Image, RuntimeClass, StorageClass          string
	Generation                                 int
	Instance, Owner, ClaimOwner                string
	PodUID, ClaimUID, Volume                   string
	PendingPod, PendingClaim, Dirty            bool
	Request                                    string
	Phase                                      string
}

func nonce() string {
	var b [32]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
func save(path string, v any) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".kube-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = json.NewEncoder(f).Encode(v); err == nil {
		err = f.Sync()
	}
	ce := f.Close()
	if err != nil {
		return err
	}
	if ce != nil {
		return ce
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

type instance struct {
	*binding
	*Provider
	pr   Project
	spec rt.Spec
	file string
}

func (i *instance) persist() error { return save(i.file, i.binding) }
func (p *Provider) with(s rt.Spec, fn func(*instance) error) error {
	return p.journal(s, true, fn)
}

// Metadata readers can observe the last atomically published file even when
// a command holds the writer lock. Only a writer can create a new binding.
func (p *Provider) journal(s rt.Spec, writer bool, fn func(*instance) error) error {
	pr, ok := p.cfg.Projects[s.Project]
	if !ok || s.Backend != "kubernetes" || s.Generation < 1 || !label.MatchString(s.ID) || !strings.HasPrefix(s.ID, "sb_") || !label.MatchString(s.Instance) || !filepath.IsAbs(s.Workspace) || filepath.Base(s.Workspace) != "workspace" {
		return errOwnership
	}
	dir := filepath.Dir(s.Workspace)
	if root, e := filepath.EvalSymlinks(dir); e != nil || root != dir {
		return errOwnership
	}
	lock, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer lock.Close()
	if st, e := lock.Stat(); e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return errOwnership
	}
	if writer && syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errUnfenced
	}
	path := filepath.Join(dir, "kubernetes.json")
	name := "boxmyagent-" + digest(s.Project + "\x00" + s.ID)[:40]
	var b *binding
	if _, e := os.Lstat(path); !errors.Is(e, fs.ErrNotExist) {
		b = new(binding)
		if jsonFile(path, b) != nil || b.Cluster != p.cluster || b.Namespace != pr.Namespace || b.Project != s.Project || b.Sandbox != s.ID || b.Name != name || b.Generation > s.Generation || b.ClaimOwner == "" || b.Image != s.Image || b.RuntimeClass != pr.RuntimeClass || b.StorageClass != pr.StorageClass {
			return errOwnership
		}
	} else {
		if !writer {
			return errOwnership
		}
		b = &binding{Cluster: p.cluster, Namespace: pr.Namespace, Image: s.Image, StorageClass: pr.StorageClass, RuntimeClass: pr.RuntimeClass, Project: s.Project, Sandbox: s.ID, Name: name, ClaimOwner: nonce(), Phase: "absent"}
	}
	return fn(&instance{b, p, pr, s, path})
}

func (i *instance) read(ctx context.Context, kind string) (object, bool, error) {
	var ob object
	code, e := i.api(ctx, i.pr, "GET", i.path(kind), nil, &ob)
	if code == 404 {
		return ob, false, nil
	}
	if e != nil {
		return ob, false, e
	}
	return ob, true, i.validate(kind, i.pr, i.spec, ob)
}
func (i *instance) adopt(kind string, ob object) error {
	if ob.Meta.DeletionTimestamp != "" {
		return errOwnership
	}
	if kind == pods {
		i.PodUID = ob.Meta.UID
		i.PendingPod = false
	} else {
		i.ClaimUID = ob.Meta.UID
		i.PendingClaim = false
		if v, ok := ob.Spec["volumeName"].(string); ok && v != "" {
			i.Volume = v
		}
	}
	return i.persist()
}

// Read the original deterministic name after a lost response. Unknown
// resources are not recreated or deleted on the strength of a 404.
func (i *instance) provision(ctx context.Context, kind string) error {
	ob, exists, e := i.read(ctx, kind)
	if e != nil {
		return e
	}
	if exists {
		return i.adopt(kind, ob)
	}
	if err := i.qualified(i.spec.Project, i.spec.Image); err != nil {
		return err
	}
	if kind == pods {
		if i.PodUID != "" || i.PendingPod {
			return errUnfenced
		}
		i.PendingPod = true
	} else {
		if i.ClaimUID != "" || i.PendingClaim {
			return errUnfenced
		}
		i.PendingClaim = true
	}
	if e = i.persist(); e != nil {
		return e
	}
	code, e := i.api(ctx, i.pr, "POST", i.resource(kind), i.template(kind, i.pr, i.spec), &ob)
	if e != nil {
		// An explicit admission rejection was not accepted. Network failures and
		// 5xx errors leave the intent pending until this identity reappears.
		if code == 400 || code == 403 || code == 422 || code == 429 {
			if kind == pods {
				i.PendingPod = false
			} else {
				i.PendingClaim = false
			}
			if e2 := i.persist(); e2 != nil {
				return e2
			}
			return e
		}
		if ob, exists, e = i.read(ctx, kind); e != nil {
			return e
		}
		if !exists {
			return errUnfenced
		}
	}
	if e = i.validate(kind, i.pr, i.spec, ob); e != nil {
		return e
	}
	return i.adopt(kind, ob)
}
func (i *instance) ready(ctx context.Context) error {
	if i.PodUID == "" || i.ClaimUID == "" {
		return errOwnership
	}
	for _, kind := range []string{claims, pods} {
		v, exists, e := i.read(ctx, kind)
		if e != nil {
			return e
		}
		if !exists || v.Meta.DeletionTimestamp != "" {
			return errOwnership
		}
		if !v.ready(kind) {
			return errPending
		}
		if kind == claims && i.Volume == "" {
			if e = i.adopt(kind, v); e != nil {
				return e
			}
		}
	}
	return nil
}

var errPending = errors.New("Kubernetes placement or volume binding pending")

func (p *Provider) Start(ctx context.Context, s rt.Spec) error {
	if e := p.CheckProject(s.Project, s.Image); e != nil {
		return e
	}
	if s.Gateway != "" || len(s.GPU) > 0 || s.CPU < 1 || s.MemoryMB < 64 || s.DiskMB < 64 {
		return errUnqualified
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return p.with(s, func(i *instance) error {
		if i.Dirty {
			return errUncertain
		}
		switch i.Phase {
		case "absent", "destroyed", "fenced":
			if i.Phase != "absent" && i.Instance == s.Instance {
				return errOwnership
			}
			if i.Phase == "destroyed" {
				i.ClaimOwner = nonce()
			}
			i.Generation = s.Generation
			i.Instance = s.Instance
			i.Owner = nonce()
			i.Phase = "creating"
			i.Request = ""
			if e := i.persist(); e != nil {
				return e
			}
		case "creating", "ready":
			if i.Generation != s.Generation || i.Instance != s.Instance {
				return errOwnership
			}
		default:
			return errUnfenced
		}
		if err := i.provision(ctx, claims); err != nil {
			return err
		}
		if err := i.provision(ctx, pods); err != nil {
			return err
		}
		for {
			e := i.ready(ctx)
			if e == nil {
				break
			}
			if !errors.Is(e, errPending) {
				return e
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(250 * time.Millisecond):
			}
		}
		if err := bridge.Recover(s.Workspace); err != nil {
			return err
		}
		if err := i.push(ctx); err != nil {
			return err
		}
		i.Phase = "ready"
		return i.persist()
	})
}

// Evidence is written by a trusted, independent runtime / storage observer.
// Neither Pod absence nor an expired lease is evidence of writer termination.
// A private challenge per retirement prevents proof reuse across attempts.
type Evidence struct {
	Challenge, Cluster, Namespace, Name, PodUID, ClaimUID, Volume string
	Generation                                                    int
	Stopped, Detached, Reclaimed                                  bool
}

func (i *instance) ticket() Evidence {
	return Evidence{Challenge: i.Request, Cluster: i.Cluster, Namespace: i.Namespace, Name: i.Name, PodUID: i.PodUID, ClaimUID: i.ClaimUID, Volume: i.Volume, Generation: i.Generation}
}
func (i *instance) requireProof(ctx context.Context, kind string) error {
	mode := "fence"
	if kind == claims {
		mode = "reclaim"
	}
	prefix := filepath.Join(i.cfg.FenceDir, mode+"-"+i.Request)
	ticket := i.ticket()
	if err := save(prefix+".request.json", ticket); err != nil {
		return err
	}
	for {
		var ev Evidence
		if jsonFile(prefix+".proof.json", &ev) == nil {
			proof := ev
			proof.Stopped = false
			proof.Detached = false
			proof.Reclaimed = false
			if proof != ticket || !ev.Detached {
				return errUnfenced
			}
			if kind == claims {
				if !ev.Reclaimed {
					return errUnfenced
				}
			} else if !ev.Stopped {
				return errUnfenced
			}

			return nil
		}
		select {
		case <-ctx.Done():
			return errUnfenced
		case <-time.After(150 * time.Millisecond):
		}
	}
}
func (i *instance) remove(ctx context.Context, kind string) error {
	ob, exists, e := i.read(ctx, kind)
	if e != nil {
		return e
	}
	uid, pending := i.PodUID, i.PendingPod
	if kind == claims {
		uid, pending = i.ClaimUID, i.PendingClaim
	}
	if uid == "" && pending {
		if !exists {
			return errUnfenced
		}
		uid = ob.Meta.UID
		if kind == pods {
			i.PodUID = uid
			i.PendingPod = false
		} else {
			i.ClaimUID = uid
			i.PendingClaim = false
		}
	}
	if uid == "" {
		if exists {
			return errOwnership
		}
		return nil
	}
	if kind == claims && exists && i.Volume == "" {
		i.Volume, _ = ob.Spec["volumeName"].(string)
	}
	phase := "fencing"
	if kind == claims {
		phase = "reclaiming"
	}
	if i.Phase != phase {
		i.Phase = phase
		i.Request = nonce()
	}
	if e = i.persist(); e != nil {
		return e
	}
	if exists && ob.Meta.DeletionTimestamp == "" {
		del := map[string]any{"apiVersion": "v1", "kind": "DeleteOptions", "preconditions": map[string]string{"uid": uid}}
		if code, e := i.api(ctx, i.pr, "DELETE", i.path(kind), del, nil); e != nil && code != 404 {
			return e
		}
	}
	for exists {
		if _, exists, e = i.read(ctx, kind); e != nil {
			return e
		}
		if exists {
			select {
			case <-ctx.Done():
				return errUnfenced
			case <-time.After(200 * time.Millisecond):
			}
		}
	}
	return i.requireProof(ctx, kind)
}
func (p *Provider) Fence(ctx context.Context, s rt.Spec) error {
	return p.FenceReplacement(ctx, s, 0, "")
}

// FenceReplacement resolves a crash between the controller committing a new
// identity and Start recording its intent. The controller supplies the exact
// writer it previously fenced. No resource is deleted on a journal mismatch.
func (p *Provider) FenceReplacement(ctx context.Context, s rt.Spec, previousGeneration int, previousInstance string) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return p.with(s, func(i *instance) error {
		if i.Phase == "absent" {
			return errUnfenced
		}
		if i.Generation != s.Generation || i.Instance != s.Instance {
			// Planned wakes rotate only the instance. A replacement first
			// advances the generation and may then rotate the instance.
			if previousGeneration < 1 || !label.MatchString(previousInstance) ||
				i.Generation != previousGeneration || i.Instance != previousInstance ||
				s.Generation < i.Generation || s.Generation-i.Generation > 1 ||
				(i.Phase != "fenced" && i.Phase != "destroyed") ||
				i.Owner == "" || i.PodUID != "" || i.Request != "" || i.Dirty || i.PendingPod || i.PendingClaim ||
				(i.Phase == "destroyed" && (i.ClaimUID != "" || i.Volume != "")) {
				return errOwnership
			}
			i.Generation, i.Instance = s.Generation, s.Instance
			return i.persist()
		}
		if i.Phase == "reclaiming" || i.Phase == "destroyed" {
			return nil
		}
		if i.Phase == "fenced" {
			return nil
		}
		if i.Dirty && i.ready(ctx) == nil {
			// A completed command may have lost only its final response. The agent
			// accepts export only when quiescent. Never send Exec while recovering.
			if i.pull(ctx) == nil {
				i.Dirty = false
				if e := i.persist(); e != nil {
					return e
				}
			}
		}
		if err := i.remove(ctx, pods); err != nil {
			return err
		}
		// Independent stop and detach evidence proves no further writes.
		// It cannot prove that all prior writes reached the host mirror.
		if i.Dirty {
			return errUncertain
		}
		i.Phase = "fenced"
		i.PodUID = ""
		i.Request = ""
		return i.persist()
	})
}
func (p *Provider) Destroy(ctx context.Context, s rt.Spec) error {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	return p.with(s, func(i *instance) error {
		if i.Generation != s.Generation || i.Instance != s.Instance {
			return errOwnership
		}
		if i.Phase == "destroyed" {
			return nil
		}
		if i.Dirty {
			return errUncertain
		}
		if i.Phase != "fenced" && i.Phase != "reclaiming" {
			return errUnfenced
		}
		if e := i.remove(ctx, claims); e != nil {
			return e
		}
		i.Phase = "destroyed"
		i.ClaimUID = ""
		i.Volume = ""
		i.Request = ""
		return i.persist()
	})
}
