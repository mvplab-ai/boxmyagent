package server

import (
	"bytes"
	"testing"
	"time"
)

func proofParent() vmIdentity {
	return vmIdentity{Op: id("op"), ID: "parent", Sandbox: id("sb"), Generation: 1, Instance: id("inst"), Deadline: now().Add(60 * time.Second).UnixMilli(), Command: id("cmd"), Service: id("cmd")}
}

func trialMessage(t *testing.T, dir string, req trialAction) trialReply {
	t.Helper()
	r, err := forkTrial(dir, req)
	if err != nil {
		t.Fatal(req.Action, err)
	}
	return r
}
func testCapture(parent vmIdentity) vmCapture {
	c := vmCapture{Status: vmStatus{Identity: parent, Seq: 1, Frozen: true, Populated: true, Tasks: []string{"3", "5", "6"}, ExpectedTasks: []string{"3", "5", "6"}, Marker: "marker", Writer: "24", Reseeds: 1}, Parts: map[string]vmPart{}}
	for _, name := range vmComponents {
		c.Parts[name] = vmPart{Size: 100, Hash: digest([]byte(name)), File: "source-" + name}
	}
	return c
}
func stagedCopy(src vmCapture, who vmIdentity) vmCapture {
	c := vmCapture{Status: src.Status, Parts: map[string]vmPart{}}
	c.Status.Identity = who
	c.Status.Seq = 0
	c.Status.Reseeds++
	for k, v := range src.Parts {
		v.File = who.ID + "-" + k
		c.Parts[k] = v
	}
	return c
}

func TestVMForkDecisionAndLostReply(t *testing.T) {
	dir := t.TempDir()
	parent := proofParent()
	call := func(action string) trialAction { return trialAction{Action: action, Parent: parent} }
	reserved := trialMessage(t, dir, call("reserve"))
	if len(reserved.Children) != 2 || reserved.Decision != "" || reserved.Witness != "" {
		t.Fatal("premature commit")
	}
	if _, err := forkTrial(dir, call("commit")); err == nil {
		t.Fatal("committed without capture")
	}
	src := testCapture(parent)
	capture := call("capture")
	capture.Capture = src
	trialMessage(t, dir, capture)
	a, b := reserved.Children[0], reserved.Children[1]
	if a.Command == b.Command || a.Command == parent.Command || b.Service == parent.Service || a.Instance == b.Instance || a.Sandbox == b.Sandbox {
		t.Fatal("aliased branch")
	}
	commit := call("commit")
	commit.Observed = src.Status
	commit.Observed.Frozen = false
	commit.Observed.Releases = 1
	commit.Observed.WitnessHash = digest([]byte(reserved.ParentWitness))
	for _, bad := range []string{"missing", "disk", "digest", "reseed", "writer", "cursor", "identity", "unfrozen", "duplicate", "parent"} {
		r := commit
		r.Stages = []vmCapture{stagedCopy(src, a), stagedCopy(src, b)}
		s := &r.Stages[1]
		switch bad {
		case "missing":
			delete(s.Parts, "work.ext4")
		case "disk":
			s.Parts["root.ext4"] = r.Stages[0].Parts["root.ext4"]
		case "digest":
			p := s.Parts["memory"]
			p.Hash = digest([]byte("other"))
			s.Parts["memory"] = p
		case "reseed":
			s.Status.Reseeds--
		case "writer":
			s.Status.Writer = "25"
		case "cursor":
			s.Status.Seq = 1
		case "identity":
			s.Status.Identity.Command = parent.Command
		case "unfrozen":
			s.Status.Frozen = false
		case "duplicate":
			r.Stages[1] = r.Stages[0]
		case "parent":
			r.Observed.WitnessHash = "wrong"
		}
		if _, err := forkTrial(dir, r); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	release := call("release")
	release.Observed = stagedCopy(src, a).Status
	if _, err := forkTrial(dir, release); err == nil {
		t.Fatal("precommit release")
	}
	commit.Stages = []vmCapture{stagedCopy(src, a), stagedCopy(src, b)}
	trialMessage(t, dir, commit)
	if got := trialMessage(t, dir, call("inspect")); got.Decision != "commit" || got.Children[0] != a || got.Children[1] != b || got.Witness != "" {
		t.Fatal("lost commit or leaked witness")
	}
	if _, err := forkTrial(dir, call("abort")); err == nil {
		t.Fatal("reversed commit")
	}
	for _, who := range []vmIdentity{a, b} {
		release.Observed = stagedCopy(src, who).Status
		auth := trialMessage(t, dir, release)
		if auth.Witness == "" || trialMessage(t, dir, release).Witness != auth.Witness {
			t.Fatal("changed permit on retry")
		}
		ack := call("ack")
		ack.Observed = release.Observed
		ack.Observed.Frozen = false
		ack.Observed.Releases = 1
		ack.Observed.WitnessHash = digest([]byte("wrong"))
		if _, err := forkTrial(dir, ack); err == nil {
			t.Fatal("accepted foreign thaw")
		}
		ack.Observed.WitnessHash = digest([]byte(auth.Witness))
		trialMessage(t, dir, ack)
		trialMessage(t, dir, ack)
		if _, err := forkTrial(dir, release); err == nil {
			t.Fatal("renewed spent permit")
		}
	}
	got := trialMessage(t, dir, call("inspect"))
	if got.State != "succeeded" || got.Decision != "commit" || len(got.Released) != 2 {
		t.Fatal("incomplete operation")
	}
}

func TestVMForkAbortCannotChangeOrResurrect(t *testing.T) {
	dir := t.TempDir()
	parent := proofParent()
	req := trialAction{Parent: parent, Action: "reserve"}
	first := trialMessage(t, dir, req)
	if _, err := forkTrial(dir, req); err == nil {
		t.Fatal("reused trial store")
	}
	req.Action = "abort"
	for range 2 {
		got := trialMessage(t, dir, req)
		if got.Decision != "abort" || got.Children[0] != first.Children[0] {
			t.Fatal("lost reservation")
		}
	}
	req.Action = "capture"
	req.Capture = testCapture(parent)
	if _, err := forkTrial(dir, req); err == nil {
		t.Fatal("reopened aborted fork")
	}
	req.Action = "inspect"
	req.Parent.Generation++
	if _, err := forkTrial(dir, req); err == nil {
		t.Fatal("accepted wrong generation")
	}
}

func TestVMForkCommandOwnershipAndBackup(t *testing.T) {
	s, key := freshServer(t)
	p := s.projects["one"]
	parent := proofParent()
	p.trialParent(parent)
	original := p.Jobs[parent.Command]
	original.Next = 15
	original.Run = id("run")
	original.Terminal = true
	op, err := p.reserveLiveFork(parent)
	if err != nil {
		t.Fatal(err)
	}
	live := op.Live
	for _, branch := range live.Branches {
		b := branch.Identity
		for cmd, src := range map[string]string{b.Command: parent.Command, b.Service: parent.Service} {
			j := p.Jobs[cmd]
			if j == nil || j.Principal != "" || j.Next != 1 || j.Run != "" || j.Terminal || j.Deadline.UnixMilli() != parent.Deadline ||
				j.State != "staged" || j.Box != b.Sandbox || j.ParentCommand != src || j.view(false)["parent_command_id"] != src {
				t.Fatal("inherited run, stream, terminal, authority or deadline")
			}
		}
	}
	before := invoke(t, s, key, "GET", "operations/"+op.ID, "", nil, 200)
	if before["mode"] != "full" || before["decision"] != nil || before["state"] != "running" {
		t.Fatal("pending operation incorrectly decided")
	}
	src := testCapture(parent)
	if err := live.capture(src); err != nil {
		t.Fatal(err)
	}
	a := stagedCopy(src, live.Branches[0].Identity)
	b := stagedCopy(src, live.Branches[1].Identity)
	thawed := src.Status
	thawed.Frozen, thawed.Releases, thawed.WitnessHash = false, 1, digest([]byte(live.ParentWitness))
	if err := live.commit(thawed, []vmCapture{a, b}); err != nil {
		t.Fatal(err)
	}
	if err := s.save(p); err != nil {
		t.Fatal(err)
	}
	if err := s.Reconcile(); err == nil || p.Boxes[a.Status.Identity.Sandbox].State != "staged" {
		t.Fatal("generic restart stole a committed VM operation")
	}
	response := invoke(t, s, key, "GET", "operations/"+op.ID, "", nil, 200)
	if response["decision"] != "commit" || response["state"] != "running" {
		t.Fatal("commit hidden before release")
	}
	for _, secret := range []string{live.ParentWitness, live.Branches[0].Witness, live.Branches[1].Witness} {
		if bytes.Contains(encode(response), []byte(secret)) {
			t.Fatal("public operation exposed release material")
		}
	}
	child := p.Jobs[a.Status.Identity.Command]
	child.Deadline = child.Deadline.Add(time.Second)
	if _, err := p.observeBranch(op, a.Status, false); err == nil {
		t.Fatal("authorized extended deadline")
	}
	child.Deadline = original.Deadline
	if err := s.isolateBackup(backupManifest{ID: "test"}); err != nil {
		t.Fatal(err)
	}
	if op.Live == nil || !op.Live.Disabled || op.Live.ParentWitness != "" || len(op.Live.Branches) != 0 || op.Live.Decision != "commit" {
		t.Fatal("backup retains an active release permit")
	}
	if _, err := p.observeBranch(op, a.Status, false); err == nil {
		t.Fatal("restored backup can release child")
	}
}
