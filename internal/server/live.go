package server

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"boxmyagent/internal/microvm"
	rt "boxmyagent/internal/runtime"
)

type liveProvider interface {
	Prepare(context.Context, rt.Spec, string, []microvm.Branch) error
	Resume(context.Context, rt.Spec, string, io.Reader, io.Writer, io.Writer, func() error) (int, error)
}

func (q *request) branch(b *box) any {
	q.require("read", "fork", "export", "exec", "create")
	if q.liveDisabled || b.Backend != "firecracker" || b.State != "running" || b.Policy.Network != "none" || len(b.GPU) > 0 || len(b.Policy.Grants) > 0 {
		conflict("unsupported_fork")
	}
	if len(q.k.Tools) > 0 || len(q.k.Boxes) > 0 || b.SessionOwned || q.sessionTask != nil {
		deny()
	}
	j := q.p.Jobs[b.Owner]
	if j == nil || j.done() || j.State != "running" || j.Generation != b.Generation || j.Box != b.ID || q.live[j.ID] == nil || j.Signal != "" {
		conflict("active_command_required")
	}
	if j.Terminal {
		q.require("terminal")
	}
	if !q.authorized(q.p, b, j) {
		deny()
	}
	for _, op := range q.p.Ops {
		if op.Box == b.ID && op.Memory && op.State == "running" {
			conflict("fork_in_progress")
		}
	}
	n := number(q.data, "count", 1)
	if n < 1 || n > 4 {
		bad("live fork count must be 1..4")
	}
	q.admit(b, n)
	deadline := j.Deadline
	if b.Expiry != nil && b.Expiry.Before(deadline) {
		deadline = *b.Expiry
	}
	if !deadline.After(now()) {
		conflict("expired")
	}
	op := q.newOperation(b, "fork")
	op.Memory = true
	q.p.reserveForkChildren(op, b, n)
	targets := make([]microvm.Branch, 0, n)
	for _, cid := range op.Children {
		child := q.p.Boxes[cid]
		child.Instance = id("inst")
		child.Owner = op.ID
		cmd := id("cmd")
		op.Copies = append(op.Copies, cmd)
		targets = append(targets, microvm.Branch{Spec: q.spec(q.p, child), Command: cmd})
	}
	// Persist capacity, all child IDs and the request key in one transaction
	// before asking the supervisor to touch the parent process.
	receipt := q.operationView(op)
	if e := q.persistReceipt(202, receipt); e != nil {
		q.pending = false
		q.unhealthy = true
		check(e)
	}
	q.pending = false
	s, p, key, src := q.Server, q.p, q.k.ID, q.spec(q.p, b)
	s.spawn(func() { s.prepareBranches(p, key, src, op, j, deadline, targets) })
	return q.accepted(receipt)
}

// Never hold the project lock while waiting for a guest. Previously emitted
// output must first be able to commit to the original command's cursor.
func (s *Server) prepareBranches(p *project, key string, src rt.Spec, op *operation, j *job, deadline time.Time, targets []microvm.Branch) {
	ctx, cancel := context.WithDeadline(s.ctx, deadline)
	defer cancel()
	var err error
	for _, target := range targets {
		if err = os.Mkdir(s.dir(target.Spec.ID), 0700); err != nil {
			break
		}
		if err = os.Mkdir(target.Spec.Workspace, 0700); err != nil {
			break
		}
		if err = os.Mkdir(target.Spec.Cache, 0700); err != nil {
			break
		}
	}
	if err == nil {
		err = s.brancher.Prepare(ctx, src, j.ID, targets)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, k := p.Boxes[src.ID], p.Keys[key]
	valid := err == nil && ctx.Err() == nil && !s.unhealthy && deadline.After(now()) && b.State == "running" &&
		b.Instance == src.Instance && b.Generation == src.Generation && j.Signal == "" && s.authorized(p, b, j) &&
		k.access(b) && k.has("fork") && k.has("export") && k.has("create") && k.has("exec") && (!j.Terminal || k.has("terminal"))
	for _, t := range targets {
		child := p.Boxes[t.Spec.ID]
		valid = valid && child.State == "staged" && child.Owner == op.ID && child.Instance == t.Spec.Instance && k.access(child)
	}
	if !valid {
		if err != nil {
			s.liveDisabled = true
		}
		op.State, op.Error = "failed", "live_fork_aborted"
		for _, cid := range op.Children {
			p.Boxes[cid].State = "retiring"
		}
		for _, cid := range op.Children {
			child := p.Boxes[cid]
			child.Owner = ""
			if s.retire(p, child) != nil {
				op.Error = "live_fork_cleanup_unconfirmed"
			}
		}
		s.save(p)
		return
	}
	for _, t := range targets {
		child := p.Boxes[t.Spec.ID]
		child.State, child.Owner, child.Updated = "running", t.Command, now()
		p.Jobs[t.Command] = &job{ID: t.Command, ParentCommand: j.ID, BranchOp: op.ID, Principal: key, Box: child.ID,
			Generation: child.Generation, Policy: child.Policy.PolicyVersion, Created: now(), Deadline: deadline,
			Timeout: j.Timeout, Terminal: j.Terminal, State: "queued", Dispatch: "not_started", Outcome: "pending",
			First: 1, Next: 1, ArtifactStatus: "none", Cleanup: "retained"}
	}
	// No child is allowed to thaw before this transaction. Recovery fences
	// uncertain generations and never issues a second release or a fresh exec.
	op.Committed = true
	if err := s.save(p); err != nil {
		s.unhealthy = true
		for _, cid := range op.Children {
			_ = s.fence(p, p.Boxes[cid])
		}
		return
	}
	for _, t := range targets {
		s.dispatch(p, p.Boxes[t.Spec.ID], p.Jobs[t.Command])
	}
}

// An acknowledged release is distinct from the earlier decision to release.
// Losing this write never authorizes sending the same release again.
func (s *Server) confirmRelease(p *project, b *box, j *job) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	op := p.Ops[j.BranchOp]
	if op == nil || !op.Committed || b.Owner != j.ID || b.Generation != j.Generation || j.Released || j.done() || s.unhealthy {
		return errors.New("stale live fork release")
	}
	j.Released = true
	complete := len(op.Copies) == len(op.Children)
	for _, cmd := range op.Copies {
		child := p.Jobs[cmd]
		complete = complete && child != nil && child.BranchOp == op.ID && child.Released
	}
	if complete && op.State == "running" {
		op.State = "succeeded"
	}
	return s.save(p)
}

func (p *project) capturing(box string) bool {
	for _, op := range p.Ops {
		if op.Memory && op.Box == box && op.State == "running" && !op.Committed {
			return true
		}
	}
	return false
}
