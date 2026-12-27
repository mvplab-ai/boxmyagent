package server

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"reflect"
	"slices"
	"time"

	"boxmyagent/internal/gateway"
)

// The VM runtime owns the observed processes and private disks. The
// controller owns branch identities, the durable decision and release
// receipts. No witness or device path belongs in the public operation view.
type liveFork struct {
	Decision      string
	Disabled      bool
	Parent        vmIdentity
	ParentWitness string
	Capture       *vmCapture
	Branches      []vmBranch
}
type vmIdentity struct {
	Op, ID, Sandbox, Instance, Command, Service string
	Deadline                                    int64
	Generation                                  int
}
type vmStatus struct {
	Identity               vmIdentity
	Frozen, Populated      bool
	Seq, Releases, Reseeds int
	Tasks                  []string
	ExpectedTasks          []string `json:"expected_tasks"`
	Marker                 string   `json:"worker_marker"`
	Writer                 string
	WitnessHash            string `json:"witness_sha256"`
}
type vmPart struct {
	Size       int64
	Hash, File string
}
type vmCapture struct {
	Status vmStatus
	Parts  map[string]vmPart
}
type vmBranch struct {
	Identity vmIdentity
	Stage    *vmCapture
	Witness  string
	Released bool
}

var vmComponents = [...]string{"root.ext4", "work.ext4", "state", "memory"}
var errForkState = errors.New("unverified VM fork transition")

func (v vmStatus) frozen() bool {
	return v.Frozen && v.Populated && v.Releases == 0 && v.WitnessHash == "" &&
		v.Marker != "" && v.Writer != "" && len(v.Tasks) == 3 && slices.Equal(v.Tasks, v.ExpectedTasks) &&
		v.Tasks[0] != "" && v.Tasks[1] != "" && v.Tasks[2] != "" && v.Tasks[0] != v.Tasks[1] && v.Tasks[0] != v.Tasks[2] && v.Tasks[1] != v.Tasks[2]
}
func (v vmStatus) sameWorkload(src vmStatus) bool {
	return v.Marker == src.Marker && v.Writer == src.Writer && slices.Equal(v.Tasks, src.Tasks)
}
func (v vmStatus) confirmed(witness string) bool {
	return !v.Frozen && v.Releases == 1 && witness != "" && v.WitnessHash == digest([]byte(witness))
}

// Bind all four immutable component digests to distinct backing files.
// File is the operator-observed device:inode pair, never a user path.
func (c vmCapture) verifyFiles(src map[string]vmPart, seen map[string]bool) bool {
	if len(c.Parts) != len(vmComponents) {
		return false
	}
	for _, name := range vmComponents {
		v, ok := c.Parts[name]
		if !ok || v.Size <= 0 || len(v.Hash) != 64 || v.File == "" || seen[v.File] {
			return false
		}
		if _, err := hex.DecodeString(v.Hash); err != nil {
			return false
		}
		if src != nil && (v.Hash != src[name].Hash || v.Size != src[name].Size) {
			return false
		}
		seen[v.File] = true
	}
	return true
}

func (p *project) reserveLiveFork(parent vmIdentity) (*operation, error) {
	if parent.ID != "parent" || !namePattern.MatchString(parent.Op) || !namePattern.MatchString(parent.Sandbox) ||
		!namePattern.MatchString(parent.Instance) || !namePattern.MatchString(parent.Command) || !namePattern.MatchString(parent.Service) ||
		parent.Command == parent.Service || parent.Generation < 1 || parent.Deadline <= now().UnixMilli() || p.Ops[parent.Op] != nil {
		return nil, errForkState
	}
	b := p.Boxes[parent.Sandbox]
	if b == nil || b.Backend != "firecracker" || b.State != "running" || b.Generation != parent.Generation ||
		b.Instance != parent.Instance || b.Policy.Network != "none" || len(b.GPU) > 0 {
		return nil, errForkState
	}
	g := &liveFork{Parent: parent, ParentWitness: rand.Text()}
	op := &operation{ID: parent.Op, Box: b.ID, Generation: b.Generation, Action: "fork", Request: parent.Op, State: "running", Live: g}
	p.Ops[op.ID] = op
	p.reserveForkChildren(op, b, 2)
	for n, sb := range op.Children {
		child := p.Boxes[sb]
		child.Instance = id("inst")
		child.Owner = op.ID
		ident := vmIdentity{Op: op.ID, ID: []string{"a", "b"}[n], Sandbox: sb, Generation: child.Generation, Instance: child.Instance,
			Command: id("cmd"), Service: id("cmd"), Deadline: parent.Deadline}
		for target, source := range map[string]string{ident.Command: parent.Command, ident.Service: parent.Service} {
			original := p.Jobs[source]
			if original == nil || original.Box != parent.Sandbox || original.Generation != parent.Generation ||
				original.State != "running" || original.done() || original.Deadline.UnixMilli() != parent.Deadline {
				return nil, errForkState
			}
			p.Jobs[target] = &job{ID: target, ParentCommand: source, Box: sb, Policy: child.Policy.PolicyVersion,
				Generation: child.Generation, Created: now(), Deadline: original.Deadline,
				State: "staged", Dispatch: "not_started", Outcome: "pending", First: 1, Next: 1}
		}
		g.Branches = append(g.Branches, vmBranch{Identity: ident})
	}
	return op, nil
}

func (g *liveFork) capture(parent vmCapture) error {
	v := parent.Status
	if g.Decision != "" || v.Identity != g.Parent || v.Seq != 1 || !v.frozen() || v.Reseeds < 0 ||
		!parent.verifyFiles(nil, map[string]bool{}) || g.Capture != nil && !reflect.DeepEqual(*g.Capture, parent) {
		return errForkState
	}
	g.Capture = &parent
	return nil
}

func (g *liveFork) commit(parent vmStatus, staged []vmCapture) error {
	if g.Decision != "" || g.Capture == nil || len(staged) != len(g.Branches) || len(staged) == 0 ||
		parent.Identity != g.Parent || !parent.confirmed(g.ParentWitness) || parent.Seq != g.Capture.Status.Seq ||
		parent.Reseeds != g.Capture.Status.Reseeds || now().UnixMilli() >= g.Parent.Deadline {
		return errForkState
	}
	files := map[string]bool{}
	if !g.Capture.verifyFiles(nil, files) {
		return errForkState
	}
	for n, stage := range staged {
		v := stage.Status
		if v.Identity != g.Branches[n].Identity || !v.frozen() || v.Seq != 0 || v.Reseeds <= g.Capture.Status.Reseeds ||
			!v.sameWorkload(g.Capture.Status) || !stage.verifyFiles(g.Capture.Parts, files) {
			return errForkState
		}
	}
	// Do not publish either permit until the entire project transaction is durable.
	for n := range g.Branches {
		g.Branches[n].Stage = &staged[n]
		g.Branches[n].Witness = rand.Text()
	}
	g.Decision = "commit"
	return nil
}

func (p *project) observeBranch(op *operation, observation vmStatus, ack bool) (string, error) {
	g := op.Live
	if g.Decision != "commit" || g.Disabled {
		return "", errForkState
	}
	for n := range g.Branches {
		branch := &g.Branches[n]
		if branch.Identity != observation.Identity {
			continue
		}
		b := p.Boxes[branch.Identity.Sandbox]
		if b == nil || b.Instance != branch.Identity.Instance || b.Generation != branch.Identity.Generation ||
			b.Policy.Network != "none" || len(b.Policy.Grants) > 0 || len(b.GPU) > 0 || branch.Stage == nil || branch.Witness == "" {
			return "", errForkState
		}
		v := branch.Identity
		for target, source := range map[string]string{v.Command: g.Parent.Command, v.Service: g.Parent.Service} {
			j := p.Jobs[target]
			if j == nil || j.ParentCommand != source || j.Box != v.Sandbox || j.Generation != v.Generation ||
				j.Deadline.UnixMilli() != v.Deadline || j.Run != "" || !branch.Released && (j.done() || j.State != "staged") {
				return "", errForkState
			}
		}
		if !ack {
			if branch.Released || b.State != "staged" || b.Owner != op.ID || now().UnixMilli() >= branch.Identity.Deadline ||
				!reflect.DeepEqual(branch.Stage.Status, observation) {
				return "", errForkState
			}
			return branch.Witness, nil
		}
		if !observation.confirmed(branch.Witness) || observation.Marker != branch.Stage.Status.Marker ||
			observation.Reseeds != branch.Stage.Status.Reseeds || observation.Seq != 0 {
			return "", errForkState
		}
		if branch.Released {
			return "", nil
		}
		if b.State != "staged" || b.Owner != op.ID {
			return "", errForkState
		}
		branch.Released = true
		b.Owner, b.State = branch.Identity.Command, "running"
		start := now()
		for _, target := range []string{v.Command, v.Service} {
			j := p.Jobs[target]
			j.State, j.Dispatch, j.Started = "running", "dispatched", &start
		}
		for _, other := range g.Branches {
			if !other.Released {
				return "", nil
			}
		}
		op.State = "succeeded"
		return "", nil
	}
	return "", errForkState
}

func (p *project) abortLiveFork(op *operation) error {
	g := op.Live
	if g.Disabled || g.Decision == "commit" {
		return errForkState
	}
	if g.Decision == "abort" {
		return nil
	}
	g.Decision = "abort"
	op.State, op.Error = "failed", "fork_aborted"
	end := now()
	for _, branch := range g.Branches {
		for _, target := range []string{branch.Identity.Command, branch.Identity.Service} {
			j := p.Jobs[target]
			if j == nil || j.State != "staged" || j.Box != branch.Identity.Sandbox {
				return errForkState
			}
			j.State, j.Outcome, j.Finished = "cancelled", "not_started", &end
			j.notifyCompletion()
		}
	}
	for _, id := range op.Children {
		p.Boxes[id].State = "retiring"
	}
	return nil
}

// Only the offline Firecracker supervisor can introduce a trial parent.
// Normal provider admission has no configuration that enables live fork.
func (p *project) trialParent(v vmIdentity) {
	deadline := time.UnixMilli(v.Deadline).UTC()
	for _, source := range []string{v.Command, v.Service} {
		p.Jobs[source] = &job{ID: source, Box: v.Sandbox, Generation: v.Generation,
			State: "running", Dispatch: "dispatched", Created: now(), Deadline: deadline, First: 1, Next: 1}
	}
	p.Boxes[v.Sandbox] = &box{ID: v.Sandbox, Backend: "firecracker", Image: "proof", State: "running", Owner: v.Command,
		Policy: gateway.Offline(), Generation: v.Generation, Instance: v.Instance, CPU: 1, Memory: 256, Disk: 96, Expiry: &deadline}
}
