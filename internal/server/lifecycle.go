package server

import (
	"boxmyagent/internal/gateway"
	rt "boxmyagent/internal/runtime"
	"boxmyagent/internal/workspace"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"syscall"
	"time"
)

func isolation(backend string) string {
	return map[string]string{"local": "development namespaces", "docker": "development shared kernel", "gvisor": "runsc", "kubernetes": "qualified RuntimeClass", "firecracker": "Firecracker microVM"}[backend]
}
func (s *Server) free(mb int) bool {
	var st syscall.Statfs_t
	return syscall.Statfs(s.Dir, &st) == nil && uint64(st.Bavail)*uint64(st.Bsize)>>20 >= uint64(mb+s.ReserveMB)
}
func (q *request) admit(b *box, count int) rt.Starter {
	cpu, mem, disk, n := 0, 0, 0, 0
	for _, p := range q.projects {
		for _, x := range p.Boxes {
			if x.State == "destroyed" {
				continue
			}
			cpu += x.CPU
			mem += x.Memory
			disk += x.Disk
			n++
		}
	}
	if b.CPU <= 0 || b.Memory < 64 || b.Disk <= 0 {
		bad("invalid resource limits")
	}
	if n+count > q.MaxBoxes || cpu+b.CPU*count > q.MaxCPU || mem+b.Memory*count > q.MaxMemoryMB || disk+b.Disk*count > q.MaxDiskMB || !q.free(b.Disk*count) {
		fail(429, "capacity", "host budget or recovery reserve reached")
	}
	q.checkProject(b, count)
	if b.Backend == "kubernetes" && (q.claims == nil || q.claims.CheckProject(q.p.ID, b.Image) != nil) {
		conflict("kubernetes_unqualified")
	}
	if b.Backend == "local" && b.State == "creating" && len(b.Parents) == 0 && count == 1 && q.engine.prepareLocal != nil {
		start, err := q.engine.prepareLocal(b.ID)
		if err != nil || start == nil {
			fail(503, "backend_unavailable", "check provider prerequisites")
		}
		return start
	}
	if q.engine.check(b.Backend) != nil {
		fail(503, "backend_unavailable", "check provider prerequisites")
	}
	return q.engine.start
}
func (s *Server) spec(p *project, b *box) rt.Spec {
	x := rt.Spec{PythonCache: s.pythonCache, ID: b.ID, GPU: slices.Clone(b.GPU), GPUProof: s.GPUProof, Instance: b.Instance, Project: p.ID, Backend: b.Backend, Image: b.Image, Workspace: s.root(b), Cache: s.dir(b.ID, "cache"), Generation: b.Generation, CPU: b.CPU, MemoryMB: b.Memory, DiskMB: b.Disk}
	if s.Egress && len(b.GPU) == 0 {
		x.Gateway = s.dir(b.ID, "proxy")
	}
	return x
}
func (s *Server) boot(p *project, b *box) error {
	return s.bootWith(p, b, s.engine.start)
}

func (s *Server) bootWith(p *project, b *box, start rt.Starter) error {
	if b.Backend != s.Backend {
		return errors.New("pinned backend not enabled")
	}
	if b.Backend != "local" {
		found := false
		for _, v := range s.Images {
			if v == b.Image {
				found = true
			}
		}
		if !found {
			return errors.New("image no longer approved")
		}
	}
	b.Instance = id("inst")
	b.Updated = now()
	if err := s.save(p); err != nil {
		return err
	}
	spec := s.spec(p, b)
	if st, e := os.Lstat(spec.Workspace); e != nil || !st.IsDir() {
		return errors.New("missing workspace")
	}
	if err := os.MkdirAll(spec.Cache, 0700); err != nil {
		return err
	}
	if spec.Gateway != "" {
		if err := os.RemoveAll(spec.Gateway); err != nil {
			return err
		}
		if err := os.Mkdir(spec.Gateway, 0700); err != nil {
			return err
		}
		projectID, boxID := p.ID, b.ID
		proxy, err := gateway.Start(spec.Gateway, p.ID, b.Generation, s.Master, b.Policy, p.Secrets, func(d gateway.Decision) {
			entry := M{"at": now(), "action": "egress", "target": boxID, "decision": d}
			_, _ = s.db.Exec("INSERT INTO audit(project,entry) VALUES(?,?)", projectID, encode(entry))
		})
		if err != nil {
			return err
		}
		s.proxy[b.ID] = proxy
	} else if b.Policy.Network != "none" {
		return errors.New("gateway disabled")
	}
	timeout := 30 * time.Second
	if b.Backend == "kubernetes" {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	if err := start(ctx, spec); err != nil {
		s.disconnect(b)
		return err
	}
	b.KubeRetired = nil
	b.State = "running"
	return nil
}
func (s *Server) disconnect(b *box) {
	if v := s.proxy[b.ID]; v != nil {
		v.Close()
		delete(s.proxy, b.ID)
	}
}
func (s *Server) fence(p *project, b *box) error {
	s.disconnect(b)
	if b.Backend != s.Backend {
		b.State = "quarantined"
		return errors.New("original provider required for fencing")
	}
	if b.Instance == "" && (b.Backend == "kubernetes" || b.Backend == "firecracker") {
		return nil
	}
	timeout := 20 * time.Second
	if b.Backend == "kubernetes" {
		timeout = 45 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	spec := s.spec(p, b)
	var err error
	if prev := b.KubeRetired; b.Backend == "kubernetes" && prev != nil && (prev.Generation != b.Generation || prev.Instance != b.Instance) {
		if f, ok := s.claims.(replacementFencer); ok {
			err = f.FenceReplacement(ctx, spec, prev.Generation, prev.Instance)
		} else {
			err = errors.New("Kubernetes replacement recovery unavailable")
		}
	} else {
		err = s.engine.fence(ctx, spec)
	}
	if err != nil {
		b.State = "quarantined"
		b.Warning = "writer fencing unconfirmed"
		if fencedDirty(b, err) {
			b.Owner = ""
			b.Warning = "VM stopped, workspace export unconfirmed; deletion discards this generation"
		}
		return err
	}
	if b.Backend == "kubernetes" {
		b.KubeRetired = &retiredWriter{Generation: b.Generation, Instance: b.Instance}
	}
	return nil
}
func (s *Server) retire(p *project, b *box) error {
	if b.State == "destroyed" {
		return nil
	}
	if b.Backend != "kubernetes" || b.State != "retiring" || !b.LocalCleanup {
		b.State = "retiring"
		b.LocalCleanup = false
		if err := s.save(p); err != nil {
			return err
		}
		// Only retirement may discard a dirty mirror after the exact VM has
		// been positively fenced. Restart and reset still require clean data.
		if err := s.fence(p, b); err != nil && !fencedDirty(b, err) {
			return err
		}
		if err := s.reclaim(p, b); err != nil {
			return err
		}
		if b.Backend == "kubernetes" {
			// Removing this directory also removes the provider journal.
			// Preserve the confirmed cleanup in SQLite before unlinking it.
			b.LocalCleanup = true
			if err := s.save(p); err != nil {
				return err
			}
		}
	}
	if err := os.RemoveAll(s.dir(b.ID)); err != nil {
		return err
	}
	b.State = "destroyed"
	b.LocalCleanup = false
	b.KubeRetired = nil
	b.Owner = ""
	b.Policy.SetNetwork("none", nil)
	return nil
}
func (q *request) mayClone() bool {
	return q.brancher != nil && !q.liveDisabled && len(q.k.Boxes) == 0 && len(q.k.Tools) == 0 && q.k.has("fork") && q.k.has("read") && q.k.has("export") && q.k.has("create") && q.k.has("exec")
}
func (q *request) boxView(b *box) M {
	v := b.view()
	if q.mayClone() && b.Backend == "firecracker" && b.State == "running" && !b.SessionOwned && b.Policy.Network == "none" && len(b.Policy.Grants) == 0 && len(b.GPU) == 0 {
		v["capabilities"].(M)["full_fork"] = true
	}
	return v
}
func (b *box) view() M {
	warnings := []string{}
	if b.Backend == "firecracker" {
		warnings = append(warnings, "Offline qualification only. Network and GPU disabled.")
	}
	if b.Backend == "local" || b.Backend == "docker" {
		warnings = append(warnings, "development backend, shared host kernel")
	}
	if len(b.GPU) > 0 {
		warnings = append(warnings, "NVIDIA compute uses the host driver through the gVisor GPU proxy. Files forks exclude device memory.")
	}
	if b.Warning != "" {
		warnings = append(warnings, b.Warning)
	}
	return M{"gpu_count": len(b.GPU), "id": b.ID, "name": b.Name, "state": b.State, "generation": b.Generation, "image": b.Image, "backend": b.Backend, "isolation": isolation(b.Backend), "network": b.Policy.Network, "allowed_hosts": b.Policy.AllowedHosts, "policy_version": b.Policy.PolicyVersion, "http_hosts": b.Policy.HTTPHosts, "http_expires_at": b.Policy.HTTPExpiresAt, "expiry": b.Expiry, "last_recovery": b.Recovery, "warnings": warnings, "checkpoint": b.Checkpoint, "usage": M{"cpu": b.CPU, "memory_mb": b.Memory, "disk_mb": b.Disk}, "capabilities": M{"full_fork": false, "files_fork": true}}
}
func (q *request) operationView(op *operation) M {
	v := M{"id": op.ID, "operation_id": op.ID, "request_id": op.Request, "state": op.State, "sandbox_id": op.Box, "generation": op.Generation}
	if op.Error != "" {
		v["error"] = M{"code": op.Error}
	}
	if op.Action == "fork" {
		children := []M{}
		for _, x := range op.Children {
			b := q.p.Boxes[x]
			if q.k.access(b) {
				children = append(children, q.boxView(b))
			}
		}
		v["children"] = children
		v["mode"] = "files"
		if op.Memory {
			v["mode"] = "full"
		}
		if op.Live != nil {
			v["mode"] = "full"
			if op.Live.Decision != "" {
				v["decision"] = op.Live.Decision
			}
		} else if op.Memory && op.Committed {
			v["decision"] = "commit"
			acks := []M{}
			for _, id := range op.Copies {
				if j := q.p.Jobs[id]; j != nil && q.k.access(q.p.Boxes[j.Box]) {
					acks = append(acks, M{"command_id": id, "sandbox_id": j.Box, "parent_command_id": j.ParentCommand, "released": j.Released})
				}
			}
			v["commands"] = acks
		} else if op.State == "succeeded" {
			v["decision"] = "commit"
		} else if op.State == "failed" {
			v["decision"] = "abort"
		}
	}
	return v
}
func (q *request) newOperation(b *box, action string) *operation {
	op := &operation{ID: id("op"), Request: q.rid, Box: b.ID, Generation: b.Generation, Action: action, State: "running"}
	q.p.Ops[op.ID] = op
	q.target = b.ID
	return op
}
func (q *request) begin(b *box, action string) *operation {
	op := q.newOperation(b, action)
	check(q.save(q.p))
	return op
}
func (q *request) create() (*box, *operation) {
	q.require("create")
	if len(q.k.Boxes) > 0 {
		deny()
	}
	m := q.data
	name := str(m, "name")
	if name != "" {
		if !namePattern.MatchString(name) || strings.HasPrefix(name, "sb_") {
			bad("invalid sandbox name")
		}
		for _, b := range q.p.Boxes {
			if b.Name == name && b.State != "destroyed" {
				conflict("name_in_use")
			}
		}
	}
	backend := str(m, "backend")
	if backend == "" {
		backend = q.Backend
	}
	if backend != q.Backend {
		conflict("unsupported_backend")
	}
	image := str(m, "image")
	if image == "" {
		image = q.Image
	}
	if backend == "local" {
		if image != q.Image {
			conflict("image_denied")
		}
	} else {
		image = q.Images[image]
		if image == "" {
			conflict("image_denied")
		}
	}
	policy := obj(m, "policy")
	if m["http_hosts"] != nil || policy["http_hosts"] != nil || policy["grants"] != nil {
		bad("use an explicit network change")
	}
	if _, ok := m["restart_commands"]; ok && string(encode(m["restart_commands"])) != "[]" {
		conflict("restart_commands_unsupported")
	}
	b := &box{ID: id("sb"), Name: name, State: "creating", Image: image, Backend: backend, Generation: 1, Policy: gateway.Offline(), CPU: number(m, "cpu", 1), Disk: number(m, "disk_mb", 10240), Memory: number(m, "memory_mb", 1024), Idle: number(policy, "idle_timeout", 300), Updated: now()}
	if lifetime := number(policy, "lifetime", 0); lifetime > 0 {
		at := now().Add(time.Duration(lifetime) * time.Second)
		b.Expiry = &at
	}
	if nw := str(policy, "network"); nw != "" && nw != "none" {
		q.require("network")
		if !q.Egress {
			conflict("network_denied")
		}
		if err := b.Policy.SetNetwork(nw, list(policy, "allowed_hosts")); err != nil {
			bad(err.Error())
		}
	}
	var snap *snapshot
	if ref := str(m, "snapshot_id"); ref != "" {
		snap = q.source(ref)
		b.Parents = append(slices.Clone(q.p.Boxes[snap.Box].Parents), snap.Box)
		if b.Policy.Network != "none" {
			conflict("restore_offline_only")
		}
	}
	b.SessionOwned = q.sessionTask != nil
	q.reserveGPU(b)
	start := q.admit(b, 1)
	q.p.Boxes[b.ID] = b
	op := q.begin(b, "create")
	err := os.Mkdir(q.dir(b.ID), 0700)
	if err == nil {
		if snap != nil {
			err = q.unpack(q.p, snap, q.root(b))
		} else {
			err = os.Mkdir(q.root(b), 0700)
		}
	}
	if err == nil {
		err = q.bootWith(q.p, b, start)
	}
	if err != nil {
		op.State = "failed"
		op.Error = "create_failed"
		q.retire(q.p, b)
		fail(503, "create_failed", "verify storage, runtime and approved image")
	}
	if len(q.k.Tools) > 0 {
		q.k.Boxes = append(q.k.Boxes, b.ID)
	}
	op.State = "succeeded"
	return b, op
}
func (p *project) reserveForkChildren(op *operation, b *box, count int) {
	for range count {
		x := &box{ID: id("sb"), Generation: 1, State: "staged", Image: b.Image, Backend: b.Backend, Policy: gateway.Offline(), CPU: b.CPU, Memory: b.Memory, Disk: b.Disk, Idle: b.Idle, Expiry: b.Expiry, Parents: append(slices.Clone(b.Parents), b.ID)}
		p.Boxes[x.ID] = x
		op.Children = append(op.Children, x.ID)
	}
}

// Keep the encrypted staging bundle outside every workspace but inside a
// reserved child. Interrupted staging is removed by normal child retirement.
func (q *request) stageFiles(b *box, op *operation) error {
	for _, cid := range op.Children {
		if err := os.Mkdir(q.dir(cid), 0700); err != nil {
			return err
		}
	}
	sn := &snapshot{ID: filepath.Join(op.Children[0], "fork-staging"), Box: b.ID, Generation: b.Generation, Seq: len(b.Journal), At: now()}
	var err error
	sn.Hash, sn.Size, err = q.tree(q.p, sn, q.root(b), q.dir(sn.ID), false)
	if err != nil {
		return err
	}
	for _, cid := range op.Children {
		if err := q.unpack(q.p, sn, q.root(q.p.Boxes[cid])); err != nil {
			return err
		}
	}
	return os.RemoveAll(q.dir(sn.ID))
}

func (q *request) fork(b *box) any {
	q.require("fork", "export")
	if str(q.data, "mode") != "files" {
		conflict("unsupported_fork")
	}
	if len(q.k.Boxes) > 0 && (q.tool != "sandbox_fork" || !slices.Contains(q.k.Tools, q.tool)) {
		deny()
	}
	count := number(q.data, "count", 1)
	if count < 1 || count > 8 {
		bad("fork count must be 1..8")
	}
	q.admit(b, count)
	op := q.newOperation(b, "fork")
	q.p.reserveForkChildren(op, b, count)
	if err := q.persistReceipt(202, q.operationView(op)); err != nil {
		q.pending = false
		q.unhealthy = true
		check(err)
	}
	err := q.stageFiles(b, op)
	for _, cid := range op.Children {
		if err != nil {
			break
		}
		err = q.boot(q.p, q.p.Boxes[cid])
	}
	if err != nil {
		op.State = "failed"
		op.Error = "fork_failed"
		// retire persists the whole project before its first fence. Include
		// every sibling so a crash here cannot reboot a rejected child.
		for _, cid := range op.Children {
			q.p.Boxes[cid].State = "retiring"
		}
		for _, cid := range op.Children {
			q.retire(q.p, q.p.Boxes[cid])
		}
	} else {
		op.State = "succeeded"
		// A scoped fork gives the same principal access to the returned
		// children. Access still requires every source in the ancestry.
		if len(q.k.Boxes) > 0 {
			q.k.Boxes = append(q.k.Boxes, op.Children...)
		}
	}
	return q.accepted(q.operationView(op))
}
func (s *Server) pause(p *project, b *box, state string) error {
	if _, e := s.capture(p, b, true, "checkpoint"); e != nil {
		return e
	}
	hash, err := workspace.InputHash(s.root(b))
	if err != nil {
		return err
	}
	b.SuspendedHash = hash
	b.State = "stopping"
	if err := s.save(p); err != nil {
		return err
	}
	if err := s.fence(p, b); err != nil {
		return err
	}
	b.Policy.SetNetwork("none", nil)
	b.State = state
	return nil
}
func (s *Server) wake(p *project, b *box) error {
	if b.State != "suspended" {
		return errors.New("not suspended")
	}
	if e := s.fence(p, b); e != nil {
		return e
	}
	if err := s.verifySuspended(p, b); err != nil {
		return err
	}
	if e := s.clearPlans(b); e != nil {
		return e
	}
	b.State = "waking"
	if e := s.boot(p, b); e != nil {
		b.State = "failed"
		return e
	}
	return nil
}
func (q *request) lifecycle(b *box, a string) any {
	p := q.p
	if a == "fork" && str(q.data, "mode") == "full" && q.brancher != nil {
		return q.branch(b)
	}
	if b.Owner != "" {
		// A previously unavailable supervisor can be asked to fence again
		// on an authorized deletion of an interrupted, unchanged owner.
		j := p.Jobs[b.Owner]
		if a != "delete" || b.Backend != "firecracker" || b.State != "quarantined" ||
			j == nil || !j.done() || j.Box != b.ID || j.Generation != b.Generation || q.live[j.ID] != nil {
			conflict("workspace_busy")
		}
	}
	if a == "fork" {
		if b.State != "running" {
			conflict("not_running")
		}
		return q.fork(b)
	}
	if a == "delete" || a == "reset" {
		q.require("destroy")
	} else {
		q.require("stop")
	}
	if a == "start" || a == "resume" || a == "reset" {
		q.requireGPUAccess(b)
	}
	var sn *snapshot
	switch a {
	case "suspend", "stop":
		if b.State != "running" {
			conflict("not_running")
		}
	case "start":
		if b.State != "stopped" {
			conflict("not_stopped")
		}
	case "resume":
		if b.State != "suspended" {
			conflict("not_suspended")
		}
	case "reset":
		if v := str(q.data, "snapshot_id"); v != "" {
			sn = q.source(v)
			if sn.Box != b.ID {
				conflict("origin_mismatch")
			}
		}
	case "delete":
	default:
		missing()
	}
	op := q.begin(b, a)
	var err error
	switch a {
	case "delete":
		err = q.retire(p, b)
	case "resume":
		err = q.wake(p, b)
	case "stop", "suspend":
		state := "stopped"
		if a == "suspend" {
			state = "suspended"
		}
		err = q.pause(p, b, state)
	case "start", "reset":
		if err = q.fence(p, b); err != nil {
			break
		}
		if a == "reset" {
			if err = q.reclaim(p, b); err != nil {
				break
			}
		}
		b.State = "replacing"
		b.Generation++
		b.Checkpoint = ""
		b.Policy.SetNetwork("none", nil)
		check(q.save(p))
		if a == "reset" {
			next := q.dir(b.ID, "new-"+op.ID)
			if sn != nil {
				err = q.unpack(p, sn, next)
			} else {
				err = os.Mkdir(next, 0700)
			}
			prev := q.dir(b.ID, "old-"+op.ID)
			if err == nil {
				err = os.Rename(q.root(b), prev)
			}
			if err == nil {
				err = os.Rename(next, q.root(b))
			}
			if err == nil {
				err = os.RemoveAll(prev)
			}
			if err == nil {
				err = os.RemoveAll(q.dir(b.ID, "cache"))
			}
			if err == nil {
				b.Journal = append(b.Journal, M{"seq": len(b.Journal) + 1, "generation": b.Generation, "key": "reset", "at": now()})
			}
		}
		if err == nil {
			err = q.boot(p, b)
		}
		if err != nil {
			b.State = "failed"
		}
	}
	op.Generation = b.Generation
	op.State = "succeeded"
	if err != nil {
		op.State = "failed"
		op.Error = "transition_failed"
	}
	return q.accepted(M{"id": b.ID, "operation_id": op.ID, "generation": b.Generation})
}
func (q *request) sandboxes() any {
	if len(q.route) == 1 {
		if q.method == "POST" {
			if len(obj(q.data, "env")) != 0 {
				bad("provide environment per command")
			}
			b, op := q.create()
			return q.accepted(M{"id": b.ID, "operation_id": op.ID, "generation": b.Generation, "isolation": isolation(b.Backend)})
		}
		if q.method != "GET" {
			missing()
		}
		q.require("read")
		filters := q.r.URL.Query()
		ids := []string{}
		items := []M{}
		for _, b := range q.p.Boxes {
			if q.k.access(b) && b.State != "destroyed" && (filters.Get("name") == "" || filters.Get("name") == b.Name) && (filters.Get("state") == "" || filters.Get("state") == b.State) && b.ID > filters.Get("cursor") {
				ids = append(ids, b.ID)
			}
		}
		sort.Strings(ids)
		n := q.cursor("limit")
		if n == 0 || n > 100 {
			n = 100
		}
		cursor := ""
		if len(ids) > n {
			ids = ids[:n]
			cursor = ids[n-1]
		}
		for _, v := range ids {
			items = append(items, q.boxView(q.p.Boxes[v]))
		}
		return M{"items": items, "next_cursor": cursor}
	}
	b := q.resolve(q.part(1))
	a := q.part(2)
	if b.Policy.Expire() {
		q.refresh(q.p, b)
		check(q.save(q.p))
	}
	if a == "" && q.method == "GET" {
		q.require("read")
		v := q.boxView(b)
		if info, yes := q.claims.(projectIdentity); yes && b.State == "running" && q.k.has("admin") {
			if uid, err := info.Resources(q.spec(q.p, b)); err == nil {
				v["kubernetes"] = uid
			}
		}
		return v
	}
	if b.State == "staged" {
		conflict("fork_not_committed")
	}
	if b.State == "destroyed" {
		missing()
	}
	if a == "" && q.method == "DELETE" {
		return q.lifecycle(b, "delete")
	}
	if b.State == "quarantined" || b.State == "retiring" {
		conflict("writer_not_fenced")
	}
	if a == "journal" {
		q.require("journal")
		if q.method == "POST" {
			if len(q.body) > 65536 || q.data["value"] == nil {
				bad("bounded journal value required")
			}
			n := len(b.Journal) + 1
			b.Journal = append(b.Journal, M{"seq": n, "generation": b.Generation, "key": str(q.data, "key"), "value": q.data["value"], "at": now()})
			return M{"seq": n}
		}
		if q.method == "GET" {
			n := q.cursor("after_seq")
			k := q.r.URL.Query().Get("key")
			a := []M{}
			for i, v := range b.Journal {
				if i >= n && (k == "" || v["key"] == k) {
					a = append(a, v)
				}
			}
			return M{"items": a, "last_recovery": b.Recovery}
		}
		missing()
	}
	switch a {
	case "network", "http-exception", "grants":
		return q.policy(b)
	case "commands":
		if q.method == "GET" {
			q.require("read")
			items := []M{}
			for _, j := range q.p.Jobs {
				if j.Box == b.ID && (q.r.URL.Query().Get("state") == "" || q.r.URL.Query().Get("state") == j.State) {
					items = append(items, j.view(false))
				}
			}
			return M{"items": items}
		}
		if q.method == "POST" {
			return q.submit(b, false, false)
		}
	case "terminal":
		if q.method == "GET" {
			return q.terminal(b)
		}
	case "files", "sync":
		return q.files(b, a)
	case "cache":
		q.require("files")
		d := q.dir(b.ID, "cache")
		if q.method == "GET" {
			var size int64
			check(filepath.WalkDir(d, func(_ string, entry os.DirEntry, e error) error {
				if e != nil {
					return e
				}
				st, e := entry.Info()
				if e == nil && st.Mode().IsRegular() {
					size += st.Size()
				}
				return e
			}))
			return M{"items": []M{{"name": "private", "bytes": size, "last_use": b.Updated}}}
		}
		if q.method == "DELETE" {
			q.require("destroy")
			if b.Owner != "" {
				conflict("workspace_busy")
			}
			if n := q.r.URL.Query().Get("name"); n != "" && n != "private" {
				missing()
			}
			entries, e := os.ReadDir(d)
			check(e)
			for _, ent := range entries {
				check(os.RemoveAll(filepath.Join(d, ent.Name())))
			}
			return q.empty()
		}
	case "snapshots":
		if q.method != "POST" {
			missing()
		}
		q.require("snapshot", "export")
		if b.Owner != "" {
			conflict("workspace_busy")
		}
		if b.State != "running" {
			conflict("not_running")
		}
		if str(q.data, "kind") != "files" {
			conflict("unsupported_snapshot")
		}
		name := str(q.data, "name")
		op := q.begin(b, a)
		sn, e := q.capture(q.p, b, false, name)
		if e != nil {
			op.State = "failed"
			check(e)
		}
		op.State = "succeeded"
		return q.accepted(M{"id": sn.ID, "operation_id": op.ID})
	default:
		if q.method == "POST" && a != "delete" {
			return q.lifecycle(b, a)
		}
	}
	missing()
	return nil
}
func (q *request) files(b *box, a string) any {
	if b.State == "suspended" && (q.method == "PUT" || a == "sync" && q.part(3) == "plan") {
		q.requireGPUAccess(b)
		q.require("upload")
		if a == "files" {
			q.require("files")
		}
		if err := q.wake(q.p, b); err != nil {
			check(q.save(q.p))
			conflict("suspended_state_lost")
		}
		check(q.save(q.p))
	}
	if b.State != "running" {
		conflict("not_running")
	}
	root := q.root(b)
	var result any
	var e error
	if a == "files" {
		q.require("files")
		method := q.method
		if b.Owner != "" {
			conflict("workspace_busy")
		}
		if method == "GET" {
			if q.part(3) == "list" {
				method = "LIST"
			} else {
				q.require("export")
			}
		} else if method == "PUT" {
			q.require("upload")
		} else if method == "DELETE" {
			q.require("destroy")
		} else {
			missing()
		}
		result, e = workspace.File(root, method, q.r.URL.Query(), q.body)
		if e == nil && method == "DELETE" {
			return q.empty()
		}
	} else {
		if q.method != "POST" {
			missing()
		}
		action := q.part(3)
		rid := str(q.data, "run_id")
		if action == "pull" {
			q.require("files", "export")
		} else {
			q.require("upload")
		}
		if action == "plan" && boolean(q.data, "delete", false) {
			q.require("destroy")
		}
		if b.Owner != "" && rid == "" {
			conflict("workspace_busy")
		}
		var j *job
		if rid != "" {
			j = q.find(rid, true)
			if j.Box != b.ID || j.Principal != q.k.ID || j.ID != b.Owner || action == "pull" {
				deny()
			}
			if j.State != "needs_sync" || now().After(j.Deadline) || j.Generation != b.Generation || j.Policy != b.Policy.PolicyVersion {
				conflict("stale_run")
			}
			if action == "plan" {
				hash, err := workspace.ManifestHash(encode(q.data["manifest"]))
				if err != nil || hash != j.Manifest || boolean(q.data, "delete", false) != j.Delete || boolean(q.data, "exact", false) != j.Exact {
					conflict("manifest_changed")
				}
			}
		}
		result, e = workspace.SyncAs(root, q.meta(b), action, encode(q.data), q.k.ID)
		if e != nil && workspace.Recover(root, q.meta(b)) != nil {
			b.State = "quarantined"
			check(q.save(q.p))
		}
		if e == nil && action == "apply" && j != nil {
			j.Input = str(result.(M), "input_hash")
			j.State = "queued"
			q.dispatch(q.p, b, j)
		}
	}
	if e != nil {
		fail(workspace.Status(e), "workspace_error", fmt.Sprint(e))
	}
	b.Updated = now()
	return result
}
