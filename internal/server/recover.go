package server

import (
	"boxmyagent/internal/workspace"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Reconcile before accepting HTTP traffic. A development process has no
// reconnectable agent, so even a successful fence cannot prove its outcome.
func (s *Server) Reconcile() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A live fork can contain committed children that may already have
	// run. Files-only reconciliation must never retire or recreate them.
	for _, p := range s.projects {
		for _, op := range p.Ops {
			if op.Live != nil && !op.Live.Disabled {
				return errors.New("live fork requires isolated VM reconciliation")
			}
		}
	}
	for _, p := range s.projects {
		p.Managed.Recover()
		for _, op := range p.Ops {
			if op.State != "running" {
				continue
			}
			op.State = "failed"
			op.Error = "controller_interrupted"
			if op.Memory && op.Committed {
				op.Error = "live_release_unconfirmed"
				s.liveDisabled = true
				continue
			}
			if op.Action == "fork" {
				for _, cid := range op.Children {
					if b := p.Boxes[cid]; b != nil && b.State != "destroyed" {
						b.State = "retiring"
					}
				}
			}
		}
		for _, j := range p.Jobs {
			if err := s.db.QueryRow("SELECT COALESCE(MIN(seq),1),COALESCE(MAX(seq)+1,1) FROM events WHERE project=? AND cmd=?", p.ID, j.ID).Scan(&j.First, &j.Next); err != nil {
				return err
			}
		}
		for _, b := range p.Boxes {
			b.Policy.SetNetwork("none", nil)
			if b.State == "destroyed" || b.State == "stopped" || b.State == "suspended" || b.State == "failed" {
				continue
			}
			old := b.Generation
			interrupted := []string{}
			for _, j := range p.Jobs {
				if j.Box != b.ID {
					continue
				}
				if j.done() {
					if j.Auto && j.Cleanup == "pending" {
						b.State = "retiring"
					}
					continue
				}
				t := now()
				j.Finished = &t
				j.State = "interrupted"
				j.Outcome = "unknown"
				j.Reason = "controller_interrupted"
				if j.Dispatch == "not_started" {
					j.Outcome = "not_started"
				}
				if j.Exit != nil {
					j.State = "failed"
					if *j.Exit == 0 {
						j.State = "succeeded"
					}
					j.ArtifactStatus = "failed"
					j.Outcome = "exited"
				}
				interrupted = append(interrupted, j.ID)
				if j.Auto {
					b.State = "retiring"
				}
			}
			if b.State == "creating" || b.State == "staged" || b.State == "retiring" {
				if s.retire(p, b) == nil {
					for _, j := range p.Jobs {
						if j.Box == b.ID && j.Auto {
							j.Cleanup = "removed"
						}
					}
				}
				continue
			}
			if s.fence(p, b) != nil {
				continue
			}
			b.Owner = ""
			if b.State == "replacing" || b.State == "quarantined" {
				b.State = "failed"
				b.Warning = "operator review required"
				continue
			}
			source := "disk"
			through := len(b.Journal)
			if _, err := os.Stat(s.root(b)); os.IsNotExist(err) {
				source = ""
				for _, sn := range s.checkpoints(p, b) {
					if s.unpack(p, sn, s.root(b)) == nil {
						source = "workspace_checkpoint"
						through = sn.Seq
						b.Checkpoint = sn.ID
						break
					}
				}
			}
			if source == "" || source == "disk" && workspace.Recover(s.root(b), s.meta(b)) != nil {
				b.State = "failed"
				b.Warning = "no verified recovery source"
				continue
			}
			b.Generation++
			b.Recovery = M{"sandbox_id": b.ID, "previous_generation": old, "generation": b.Generation, "restored_from": source, "interrupted_commands": interrupted, "possible_data_loss": source != "disk" || len(interrupted) > 0, "checkpoint_id": b.Checkpoint, "journal_through_seq": through}
			b.State = "recovering"
			if err := s.save(p); err != nil {
				return err
			}
			if err := s.boot(p, b); err != nil {
				b.State = "failed"
				b.Warning = "recovery boot failed"
			}
		}
		if e := s.save(p); e != nil {
			return e
		}
	}
	return nil
}
func (s *Server) Maintain() {
	s.spawn(s.manage)
	s.spawn(func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-t.C:
				s.tick()
			}
		}
	})
}
func (s *Server) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unhealthy {
		return
	}
	for _, p := range s.projects {
		changed := false
		for _, j := range p.Jobs {
			if j.State == "needs_sync" && (now().After(j.Deadline) || !p.Keys[j.Principal].valid()) {
				s.end(p, p.Boxes[j.Box], j, "cancelled", "upload_expired")
			}
			for _, a := range j.Artifacts {
				if now().After(a.Expires) {
					os.Remove(s.dir(a.ID))
				}
			}
			b := p.Boxes[j.Box]
			if j.Auto && j.done() && j.Cleanup == "pending" && b != nil && (b.State == "retiring" ||
				(b.Backend == "firecracker" && b.State == "quarantined" && j.Generation == b.Generation &&
					(b.Owner == "" || b.Owner == j.ID) && s.live[j.ID] == nil)) {
				if s.retire(p, b) == nil {
					j.Cleanup = "removed"
					changed = true
				}
			}
		}
		for _, b := range p.Boxes {
			if b.Policy.Expire() {
				s.refresh(p, b)
				changed = true
			}
			if b.Expiry != nil && now().After(*b.Expiry) && b.State != "destroyed" {
				if v := s.live[b.Owner]; v != nil {
					v.cancel()
				} else if b.Owner == "" {
					s.retire(p, b)
					changed = true
				}
				continue
			}
			if b.Owner != "" || b.State != "running" {
				continue
			}
			if b.Idle > 0 && time.Since(b.Updated) > time.Duration(b.Idle)*time.Second {
				if s.pause(p, b, "suspended") != nil {
					b.Warning = "auto suspend failed"
					b.Updated = now()
				}
				changed = true
			} else if time.Since(b.SnapshotAt) > 5*time.Minute && b.Updated.After(b.SnapshotAt) && time.Since(b.Updated) > time.Second {
				if _, e := s.capture(p, b, true, "checkpoint"); e != nil {
					b.Warning = "checkpoint failed"
				}
				changed = true
			}
			for i, sn := range s.checkpoints(p, b) {
				if i >= 3 {
					delete(p.Snapshots, sn.ID)
					if s.save(p) == nil {
						os.RemoveAll(s.dir(sn.ID))
					}
				}
			}
		}
		if changed {
			s.save(p)
		}
	}
}
func (s *Server) clearPlans(b *box) error {
	dir := s.meta(b)
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sync_") || strings.HasPrefix(e.Name(), "preview_") {
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// A planned wake may reuse a generation only if its disk is unchanged.
// Recovery from a missing disk is a replacement and rejects the wake request.
func (s *Server) verifySuspended(p *project, b *box) error {
	hash, err := workspace.InputHash(s.root(b))
	if err == nil && hash != "" && hash == b.SuspendedHash {
		return nil
	}
	old := b.Generation
	b.State = "failed"
	b.Warning = "suspended workspace changed, inspect before reset"
	if _, e := os.Stat(s.root(b)); os.IsNotExist(e) {
		for _, sn := range s.checkpoints(p, b) {
			if s.unpack(p, sn, s.root(b)) != nil {
				continue
			}
			b.Generation++
			b.State = "stopped"
			b.Checkpoint = sn.ID
			b.Warning = "suspended disk lost, inspect recovery and explicitly start"
			b.Recovery = M{"sandbox_id": b.ID, "generation": b.Generation, "previous_generation": old, "restored_from": "workspace_checkpoint", "possible_data_loss": true, "checkpoint_id": sn.ID, "journal_through_seq": sn.Seq}
			break
		}
	}
	return errors.New("suspended state lost")
}
