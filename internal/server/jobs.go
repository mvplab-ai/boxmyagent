package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	rt "boxmyagent/internal/runtime"
	"boxmyagent/internal/workspace"
	"github.com/gorilla/websocket"
)

type process struct {
	cancel context.CancelFunc
	input  *io.PipeWriter
	closed bool
}

func (j *job) view(run bool) M {
	id := j.ID
	if run {
		id = j.Run
	}
	m := M{"id": id, "command_id": j.ID, "run_id": j.Run, "sandbox_id": j.Box, "generation": j.Generation, "policy_version": j.Policy, "state": j.State, "dispatch_state": j.Dispatch, "outcome": j.Outcome, "retry_safe": j.done() && j.Dispatch == "not_started", "exit_code": j.Exit, "signal": nil, "reason": j.Reason, "created_at": j.Created, "started_at": j.Started, "finished_at": j.Finished, "artifact_status": j.ArtifactStatus, "cleanup_status": j.Cleanup, "manifest_hash": j.Manifest, "input_hash": j.Input, "first_available_seq": j.First, "next_seq": j.nextOutputSeq()}
	if j.ParentCommand != "" {
		m["parent_command_id"] = j.ParentCommand
	}
	if j.Signal != "" {
		m["signal"] = j.Signal
	}
	if j.State == "needs_sync" {
		m["upload_deadline"] = j.Deadline
	}
	if j.Reason != "" && j.Exit == nil {
		m["error"] = M{"code": j.Reason}
	}
	return m
}
func (q *request) find(v string, run bool) *job {
	j := q.p.Jobs[v]
	if run {
		j = nil
		for _, x := range q.p.Jobs {
			if x.Run == v && v != "" {
				j = x
				break
			}
		}
	}
	if j == nil {
		missing()
	}
	q.allow(q.p.Boxes[j.Box])
	return j
}

// A normal GET remains an immediate snapshot. An attached client can wait for
// completion without repeatedly taking the project lock and writing audit rows.
func (q *request) waitForCompletion(j *job) {
	values := q.r.Header.Values("X-Boxmyagent-Wait-Ms")
	if len(values) == 0 {
		return
	}
	ms, err := strconv.ParseUint(values[0], 10, 8)
	if len(values) != 1 || err != nil || ms > 200 {
		bad("X-Boxmyagent-Wait-Ms must be a single integer from 0 to 200")
	}
	if ms == 0 || j.done() || j.State == "needs_sync" {
		return
	}
	if j.completion == nil {
		j.completion = make(chan struct{})
	}
	completed := j.completion
	ctx := q.r.Context()
	q.mu.Unlock()
	select {
	case <-completed:
	case <-ctx.Done():
	case <-q.ctx.Done():
	case <-time.After(time.Duration(ms) * time.Millisecond):
	}
	q.mu.Lock()
	if q.unhealthy || q.ctx.Err() != nil {
		fail(503, "unavailable", "service stopped")
	}
	// Grants can expire or be revoked while the lock is released.
	if !q.k.valid() || q.p.Keys[q.k.ID] != q.k {
		fail(401, "unauthorized", "a valid bearer key is required")
	}
	q.require("read")
	q.allow(q.p.Boxes[j.Box])
}

// Called under the same mutex as registration. Observers must reacquire it
// before reading the outcome, including any automatic workspace retirement.
func (j *job) notifyCompletion() {
	if j.completion != nil {
		close(j.completion)
		j.completion = nil
	}
}

func (q *request) jobs() any {
	run := q.part(0) == "runs"
	if len(q.route) == 1 && run && q.method == "POST" {
		sb, name := str(q.data, "sandbox_id"), str(q.data, "name")
		if sb != "" && name != "" {
			bad("choose one target")
		}
		if sb == "" {
			sb = name
		}
		var b *box
		if sb != "" {
			b = q.resolve(sb)
		}
		return q.submit(b, true, false)
	}
	j := q.find(q.part(1), run)
	a := q.part(2)
	if q.method == "GET" {
		q.require("read")
		if a == "" {
			q.waitForCompletion(j)
			return j.view(run)
		}
		q.require("export")
		if run && a == "artifacts" {
			items := []artifact{}
			for _, v := range j.Artifacts {
				if now().Before(v.Expires) {
					if q.part(3) == v.ID {
						b, e := os.ReadFile(q.dir(v.ID))
						if e != nil || v.Hash != digest(b) {
							fail(410, "artifact_missing", "saved file missing or damaged")
						}
						return b
					}
					items = append(items, v)
				}
			}
			if q.part(3) != "" {
				missing()
			}
			return M{"items": items, "artifact_status": j.ArtifactStatus}
		}
		if !run && a == "output" {
			after := q.cursor("after_seq")
			if q.r.URL.Query().Get("follow") == "true" {
				q.stream = func(w http.ResponseWriter) { q.follow(w, j, after) }
				return nil
			}
			return q.output(j, after)
		}
	}
	if q.method == "POST" {
		q.require("exec")
		if !run && a == "stdin" {
			q.requireGPUAccess(q.p.Boxes[j.Box])
			p := q.live[j.ID]
			if q.p.capturing(j.Box) || j.BranchOp != "" && !j.Released {
				conflict("fork_in_progress")
			}
			if p == nil || p.closed {
				conflict("input_closed")
			}
			data := []byte(str(q.data, "data"))
			if len(data) > 64<<10 {
				bad("input too large")
			}
			closeInput := boolean(q.data, "close", false)
			if closeInput {
				p.closed = true
			}
			q.stream = func(w http.ResponseWriter) {
				if len(data) > 0 {
					if _, err := p.input.Write(data); err != nil {
						http.Error(w, "input delivery unknown", 409)
						return
					}
				}
				if closeInput {
					p.input.Close()
				}
				w.WriteHeader(204)
			}
			return nil
		}
		if run && a == "cancel" || !run && a == "signal" {
			sig := "terminate"
			if !run {
				sig = str(q.data, "signal")
				if !slices.Contains([]string{"interrupt", "terminate", "kill"}, sig) {
					bad("invalid signal")
				}
			}
			if !j.done() {
				j.Signal = sig
				if p := q.live[j.ID]; p != nil {
					p.cancel()
				} else {
					q.end(q.p, q.p.Boxes[j.Box], j, "cancelled", "cancelled")
				}
			}
			return q.accepted(j.view(run))
		}
	}
	missing()
	return nil
}
func (q *request) submit(b *box, run, term bool) any {
	q.require("exec")
	m := q.data
	if _, set := m["gpu_count"]; b != nil && set {
		bad("GPU allocation is available at sandbox creation only")
	}
	cmd := rt.Command{ID: id("cmd"), Cwd: str(m, "cwd"), Argv: list(m, "argv"), Terminal: term}
	if cmd.Cwd == "/workspace" {
		cmd.Cwd = "."
	} else {
		cmd.Cwd = strings.TrimPrefix(cmd.Cwd, "/workspace/")
	}
	if shell := str(m, "shell"); shell != "" {
		if len(cmd.Argv) > 0 {
			bad("choose shell or argv")
		}
		cmd.Argv = []string{"/bin/sh", "-c", shell}
	}
	if term {
		cmd.Argv = []string{"/bin/sh", "-i"}
	}
	if len(cmd.Argv) > 4096 || json.Unmarshal(encode(m["env"]), &cmd.Env) != nil || len(encode(cmd)) > 1<<20 {
		bad("invalid command or environment")
	}
	if err := cmd.Validate(); err != nil {
		bad(err.Error())
	}
	j := &job{ID: cmd.ID, Principal: q.k.ID, Tool: q.tool, State: "queued", Created: now(), Dispatch: "not_started", Outcome: "pending", First: 1, Next: 1, Timeout: number(m, "timeout", 60), command: cmd, Terminal: term, ArtifactStatus: "none", Cleanup: "retained"}
	if j.Timeout == 0 || j.Timeout > 60 {
		bad("timeout must be 1 to 60 seconds")
	}
	if run {
		j.Run = id("run")
		j.collect = list(m, "collect")
		if len(j.collect) > 0 {
			q.require("export")
		}
		j.Auto = b == nil && !boolean(m, "keep", false)
		if j.Auto {
			j.Cleanup = "pending"
		}
		j.Exact = boolean(m, "exact", false)
		j.Delete = boolean(m, "delete", false)
		if j.Delete {
			q.require("destroy")
		}
		if boolean(m, "sync", true) {
			q.require("upload")
			hash, e := workspace.ManifestHash(encode(m["manifest"]))
			if e != nil || m["manifest"] == nil {
				bad("a verified manifest is required")
			}
			j.Manifest = hash
			j.State = "needs_sync"
			j.Deadline = now().Add(10 * time.Minute)
		}
	}
	if b == nil {
		if q.r.Header.Get("If-Match") != "" || m["policy_version"] != nil {
			bad("guard requires an existing sandbox")
		}
		b, _ = q.create()
	}
	q.allow(b)
	q.requireGPUAccess(b)
	if b.Owner != "" {
		conflict("workspace_busy")
	}
	if number(m, "policy_version", b.Policy.PolicyVersion) != b.Policy.PolicyVersion {
		conflict("policy_changed")
	}
	if b.State == "suspended" {
		if err := q.wake(q.p, b); err != nil {
			conflict("suspended_state_lost")
		}
	}
	if b.State != "running" {
		conflict("not_running")
	}
	if b.Expiry != nil && !b.Expiry.After(now()) {
		conflict("expired")
	}
	j.Generation = b.Generation
	j.Policy = b.Policy.PolicyVersion
	j.Box = b.ID
	b.Owner = j.ID
	b.Updated = now()
	q.p.Jobs[j.ID] = j
	if j.State == "queued" && !term {
		q.dispatch(q.p, b, j)
	}
	return q.accepted(j.view(run))
}
func (s *Server) authorized(p *project, b *box, j *job) bool {
	k := p.Keys[j.Principal]
	return k.access(b) && k.has("exec") && k.canUseGPU(b) && (!j.Terminal || k.has("terminal")) && (len(k.Tools) == 0 || slices.Contains(k.Tools, j.Tool))
}
func (s *Server) dispatch(p *project, b *box, j *job) {
	s.spawn(func() { s.execute(p, b, j) })
}
func (s *Server) execute(p *project, b *box, j *job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if j.done() {
		return
	}
	if s.unhealthy || j.BranchOp != "" && (s.brancher == nil || !j.Deadline.After(now())) {
		if j.BranchOp != "" {
			s.end(p, b, j, "interrupted", "branch_unavailable")
		}
		return
	}
	if b.Policy.Expire() {
		s.refresh(p, b)
	}
	if b.Generation != j.Generation || b.Owner != j.ID || b.State != "running" || j.Policy != b.Policy.PolicyVersion {
		s.end(p, b, j, "interrupted", "generation_or_policy_changed")
		return
	}
	if !s.authorized(p, b, j) {
		s.end(p, b, j, "interrupted", "access_revoked")
		return
	}
	if s.ctx.Err() != nil {
		s.end(p, b, j, "interrupted", "controller_stopped")
		return
	}
	root := s.root(b)
	before, e := workspace.Before(root, j.collect)
	if e != nil {
		s.end(p, b, j, "failed", "collection_invalid")
		return
	}
	if j.Run != "" && j.Input == "" {
		j.Input, e = workspace.InputHash(root)
		if e != nil {
			s.end(p, b, j, "failed", "invalid_tree")
			return
		}
	}
	if !s.authorized(p, b, j) || b.Expiry != nil && !b.Expiry.After(now()) {
		s.end(p, b, j, "interrupted", "access_expired")
		return
	}
	spec := s.spec(p, b)
	t := now()
	if j.ParentCommand == "" {
		j.Deadline = t.Add(time.Duration(j.Timeout) * time.Second)
	}
	j.Started = &t
	j.State = "running"
	j.Dispatch = "uncertain"
	if s.save(p) != nil {
		if j.BranchOp != "" {
			_ = s.fence(p, b)
		}
		return
	}
	ctx, cancel := context.WithDeadline(s.ctx, j.Deadline)
	defer cancel()
	input, writer := io.Pipe()
	defer input.Close()
	defer writer.Close()
	s.live[j.ID] = &process{cancel: cancel, input: writer}
	if j.Run != "" {
		writer.Close()
	}
	s.mu.Unlock()
	stdout, stderr := &sink{s, p, j, "stdout"}, &sink{s, p, j, "stderr"}
	var code int
	var err error
	if j.BranchOp != "" {
		code, err = s.brancher.Resume(ctx, spec, j.ID, input, stdout, stderr, func() error { return s.confirmRelease(p, b, j) })
	} else {
		code, err = s.engine.run(ctx, spec, j.command, input, stdout, stderr)
	}
	s.mu.Lock()
	delete(s.live, j.ID)
	j.command = rt.Command{}
	if code < 0 || err != nil {
		if fenceErr := s.fence(p, b); fenceErr != nil {
			if fencedDirty(b, fenceErr) {
				if j.Auto {
					b.State = "retiring"
				}
				s.end(p, b, j, "interrupted", "workspace_export_unconfirmed")
				return
			}
			s.end(p, b, j, "interrupted", "writer_not_fenced")
			return
		}
		if b.Backend != "local" {
			b.State = "stopped"
			b.Policy.SetNetwork("none", nil)
		}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			j.Dispatch = "dispatched"
			s.end(p, b, j, "timed_out", "timeout")
		} else if j.Signal != "" {
			j.Dispatch = "dispatched"
			s.end(p, b, j, "cancelled", "cancelled")
		} else {
			s.end(p, b, j, "interrupted", "execution_uncertain")
		}
		return
	}
	j.Exit = &code
	j.Dispatch = "dispatched"
	j.Outcome = "exited"
	j.Signal = ""
	if j.Run != "" {
		j.State = "collecting"
		if s.save(p) != nil {
			return
		}
		files, status, err := workspace.Collect(root, j.collect, before)
		j.ArtifactStatus = status
		if err != nil {
			j.ArtifactStatus = "failed"
		} else {
			for path, data := range files {
				a := artifact{id("art"), path, len(data), digest(data), now().Add(24 * time.Hour)}
				if durableFile(s.dir(a.ID), data) != nil {
					j.ArtifactStatus = "failed"
					break
				}
				j.Artifacts = append(j.Artifacts, a)
			}
		}
	}
	state := "succeeded"
	if code != 0 {
		state = "failed"
	}
	s.end(p, b, j, state, "")
}
func (s *Server) end(p *project, b *box, j *job, state, reason string) {
	defer j.notifyCompletion()
	t := now()
	j.State = state
	j.command = rt.Command{}
	j.collect = nil
	j.Reason = reason
	j.Finished = &t
	if j.BranchOp != "" && !j.Released {
		if op := p.Ops[j.BranchOp]; op != nil {
			op.State, op.Error = "failed", "live_release_unconfirmed"
		}
		if j.Dispatch == "not_started" && b.Owner == j.ID && b.Generation == j.Generation {
			if s.fence(p, b) == nil {
				b.State = "stopped"
			}
		} else if j.Dispatch != "not_started" {
			s.liveDisabled = true
		}
	}
	if j.Dispatch == "not_started" {
		j.Outcome = "not_started"
	} else if j.Exit == nil {
		j.Outcome = "unknown"
	}
	s.audit(p.ID, M{"action": "command_finished", "principal": j.Principal, "target": j.Box, "generation": j.Generation, "command_id": j.ID, "run_id": j.Run, "result": state})
	if b.Owner == j.ID && b.State != "quarantined" {
		b.Owner = ""
		b.Updated = t
	}
	if s.save(p) != nil {
		return
	}
	if j.Auto && b.State != "quarantined" && b.Owner == "" {
		if s.retire(p, b) == nil {
			j.Cleanup = "removed"
		}
		s.save(p)
	}
}
func (q *request) terminal(b *box) any {
	q.require("terminal", "export", "exec")
	if !websocket.IsWebSocketUpgrade(q.r) || q.r.Header.Get("Origin") != "" {
		bad("native WebSocket required")
	}
	q.submit(b, false, true)
	j := q.p.Jobs[b.Owner]
	check(q.save(q.p))
	q.stream = func(w http.ResponseWriter) {
		ws, err := (&websocket.Upgrader{}).Upgrade(w, q.r, nil)
		q.mu.Lock()
		if err != nil {
			q.end(q.p, b, j, "cancelled", "upgrade_failed")
			q.mu.Unlock()
			return
		}
		q.dispatch(q.p, b, j)
		q.mu.Unlock()
		defer ws.Close()
		ws.SetReadLimit(65536)
		input := make(chan []byte, 1)
		gone := make(chan struct{})
		stop := make(chan struct{})
		defer close(stop)
		go func() {
			defer close(gone)
			for {
				_, d, e := ws.ReadMessage()
				if e != nil {
					return
				}
				select {
				case input <- d:
				case <-stop:
					return
				}
			}
		}()
		defer func() {
			q.mu.Lock()
			defer q.mu.Unlock()
			if v := q.live[j.ID]; v != nil {
				j.Signal = "terminate"
				v.cancel()
			}
		}()
		after := 0
		for {
			q.mu.Lock()
			if !q.authorized(q.p, b, j) {
				q.mu.Unlock()
				return
			}
			events := q.output(j, after)["items"].([]M)
			done := j.done()
			live := q.live[j.ID]
			if q.p.capturing(j.Box) {
				live = nil
			}
			q.mu.Unlock()
			for _, v := range events {
				after = v["seq"].(int)
				if v["type"] == "output" {
					ws.SetWriteDeadline(now().Add(3 * time.Second))
					if ws.WriteMessage(websocket.BinaryMessage, []byte(v["data"].(string))) != nil {
						return
					}
				}
			}
			if done {
				ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(1000, ""), now().Add(time.Second))
				return
			}
			if live == nil {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			select {
			case d := <-input:
				if _, e := live.input.Write(d); e != nil {
					return
				}
			case <-gone:
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
	return nil
}
