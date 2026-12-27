package server

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// This adapter is linked by the offline qualification program. It does not
// expose an HTTP endpoint, boot a VM or trust a path from its input.
type trialAction struct {
	Action   string
	Parent   vmIdentity
	Capture  vmCapture
	Stages   []vmCapture
	Observed vmStatus
}

type trialReply struct {
	State, Decision        string
	Children               []vmIdentity
	Released               []string
	Witness, ParentWitness string
}

// RunForkTrial processes exactly one bounded request on a private pipe.
// The Python supervisor invokes a new process for every transition, so the
// decision must survive a complete controller restart before any release.
func RunForkTrial(input io.Reader, output io.Writer) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("require private trial directory")
	}
	raw, err := io.ReadAll(io.LimitReader(input, 65537))
	var r trialAction
	if err != nil || len(raw) > 65536 || json.Unmarshal(raw, &r) != nil {
		return errForkState
	}
	reply, err := forkTrial(dir, r)
	if err != nil {
		return err
	}
	return json.NewEncoder(output).Encode(reply)
}

func forkTrial(dir string, r trialAction) (trialReply, error) {
	var reply trialReply
	root := filepath.Join(dir, "fork-controller")
	key := filepath.Join(root, "trial.key")
	data := filepath.Join(root, "data")
	if r.Action == "reserve" {
		// Never initialize over an existing journal, even after a partial write.
		if err := os.Mkdir(root, 0700); err != nil {
			return reply, err
		}
		seed := make([]byte, 32)
		rand.Read(seed)
		if err := durableFile(key, seed); err != nil {
			return reply, err
		}
	} else {
		for _, path := range []string{root, data, filepath.Join(data, "controller.sqlite")} {
			st, err := os.Lstat(path)
			if err != nil || st.Mode()&os.ModeSymlink != 0 {
				return reply, errForkState
			}
		}
	}
	master, err := os.ReadFile(key)
	if err != nil || len(master) != 32 {
		return reply, errForkState
	}
	s, err := openStore(Config{Dir: data, Master: master, Backend: "firecracker"}, provider{})
	if err != nil {
		return reply, err
	}
	defer s.Close()
	const projectID = "fork-trial"
	if r.Action == "reserve" {
		if _, err = s.Bootstrap(projectID); err != nil {
			return reply, err
		}
	}
	p := s.projects[projectID]
	if p == nil {
		return reply, errForkState
	}
	op := p.Ops[r.Parent.Op]
	if r.Action == "reserve" {
		p.trialParent(r.Parent)
		op, err = p.reserveLiveFork(r.Parent)
		if err != nil {
			return reply, err
		}
		reply.ParentWitness = op.Live.ParentWitness
	}
	if op == nil || op.Live == nil || op.Live.Disabled || op.Live.Parent != r.Parent {
		return trialReply{}, errForkState
	}
	g := op.Live
	switch r.Action {
	case "reserve", "inspect":
	case "capture":
		err = g.capture(r.Capture)
	case "commit":
		err = g.commit(r.Observed, r.Stages)
	case "abort":
		err = p.abortLiveFork(op)
	case "release", "ack":
		reply.Witness, err = p.observeBranch(op, r.Observed, r.Action == "ack")
	case "discard":
		if g.Decision != "abort" {
			return trialReply{}, errForkState
		}
		for _, cid := range op.Children {
			b := p.Boxes[cid]
			b.State, b.Owner = "destroyed", ""
		}
	default:
		err = errForkState
	}
	if err != nil {
		return trialReply{}, err
	}
	if r.Action != "inspect" && r.Action != "release" {
		if err = s.save(p); err != nil {
			return trialReply{}, err
		}
	}
	reply.State, reply.Decision = op.State, g.Decision
	for _, v := range g.Branches {
		reply.Children = append(reply.Children, v.Identity)
		if v.Released {
			reply.Released = append(reply.Released, v.Identity.ID)
		}
	}
	return reply, nil
}
