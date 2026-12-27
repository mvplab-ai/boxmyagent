package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A backup is deliberately not a directly bootable installation.
const backupDB = "controller.backup"
const maxBackupIndex = 128 << 20
const backupIndex = "manifest.json"

type backupObject struct {
	Path   string
	Mode   fs.FileMode
	Bytes  int64
	SHA256 string
}

type backupManifest struct {
	Version      int
	ID           string
	At           time.Time
	Images       map[string]string
	AuditThrough int64
	Objects      []backupObject
}

func backupMAC(master, body []byte) []byte {
	h := hmac.New(sha256.New, master)
	// The original v1 prefix and NUL separator are part of the backup format.
	h.Write([]byte("agentsbx/offline-backup/v1\x00"))
	h.Write(body)
	return h.Sum(nil)
}

// A failed backup/restore never publishes a partial set. Require a new path
// under an existing trusted parent, outside the source tree.
func publishBackup(src, dst string, write func(string) error) error {
	if dst == "" || src == "" {
		return errors.New("source and fresh destination required")
	}
	abs, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return err
	}
	abs = filepath.Join(parent, filepath.Base(abs))
	source, err := filepath.Abs(src)
	if err != nil {
		return err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(source, abs); err != nil || filepath.IsLocal(rel) {
		return errors.New("destination must be outside source")
	}
	if _, err := os.Lstat(abs); !os.IsNotExist(err) {
		return errors.New("destination already exists or inaccessible")
	}
	stage, err := os.MkdirTemp(parent, ".boxmyagent-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = write(stage); err != nil {
		return err
	}
	if err = syncTree(stage); err != nil {
		return err
	}
	if _, err = os.Lstat(abs); !os.IsNotExist(err) {
		return errors.New("destination already exists or inaccessible")
	}
	if err = os.Rename(stage, abs); err != nil {
		return err
	}
	return syncDir(parent)
}

// Copy only regular files or directories. Recompute the digest from the exact
// bytes written, before parsing any restored SQLite data.
func copyObject(root *os.Root, stage, path string) (backupObject, error) {
	obj := backupObject{Path: path}
	if !fs.ValidPath(path) || path == "." {
		return obj, errors.New("invalid object name")
	}
	st, err := root.Lstat(path)
	if err != nil {
		return obj, err
	}
	target := filepath.Join(stage, path)
	if st.IsDir() {
		obj.Mode = os.ModeDir | 0700
		return obj, os.Mkdir(target, 0700)
	}
	if !st.Mode().IsRegular() {
		return obj, errors.New("nonregular backup object")
	}
	src, err := root.Open(path)
	if err != nil {
		return obj, err
	}
	defer src.Close()
	obj.Mode = 0600 | st.Mode().Perm()&0100
	dst, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, obj.Mode)
	if err != nil {
		return obj, err
	}
	h := sha256.New()
	obj.Bytes, err = io.Copy(io.MultiWriter(dst, h), src)
	if err == nil {
		err = dst.Sync()
	}
	if e := dst.Close(); err == nil {
		err = e
	}
	obj.SHA256 = hex.EncodeToString(h.Sum(nil))
	return obj, err
}

// Backup is offline: Open holds the process lock. mu also pins retention,
// captures and output indices until the manifest has been sealed.
func (s *Server) Backup(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unhealthy || len(s.live) != 0 || len(s.proxy) != 0 {
		return errors.New("backup requires a healthy offline controller")
	}
	return publishBackup(s.Dir, dir, func(stage string) error {
		manifest := backupManifest{Version: 1, ID: id("backup"), At: now(), Images: s.Images}
		dbName := filepath.Join(stage, backupDB)
		if _, err := s.db.Exec("VACUUM INTO ?", dbName); err != nil {
			return err
		}
		if err := os.Chmod(dbName, 0600); err != nil {
			return err
		}
		db, err := os.Open(dbName)
		if err != nil {
			return err
		}
		h := sha256.New()
		size, err := io.Copy(h, db)
		if err == nil {
			err = db.Sync()
		}
		db.Close()
		if err != nil {
			return err
		}
		manifest.Objects = append(manifest.Objects, backupObject{backupDB, 0600, size, hex.EncodeToString(h.Sum(nil))})
		// Enumerate the durable snapshot itself. An in-memory job may have
		// newer output cursors or unsaved cleanup state.
		u := url.URL{Scheme: "file", Path: dbName, RawQuery: "immutable=1&mode=ro"}
		index, err := sql.Open("sqlite3", u.String())
		if err != nil {
			return err
		}
		defer index.Close()
		projects, err := backupProjects(index)
		if err != nil {
			return err
		}
		if err = index.QueryRow("SELECT COALESCE(MAX(seq),0) FROM audit").Scan(&manifest.AuditThrough); err != nil {
			return err
		}
		root, err := os.OpenRoot(s.Dir)
		if err != nil {
			return err
		}
		defer root.Close()
		add := func(path string, size int64, hash string) error {
			obj, e := copyObject(root, stage, path)
			if e != nil {
				return e
			}
			if size >= 0 && (obj.Bytes != size || obj.SHA256 != hash) {
				return fmt.Errorf("damaged backup source %s", path)
			}
			manifest.Objects = append(manifest.Objects, obj)
			return nil
		}
		replica := &Server{Config: Config{Dir: stage, Master: s.Master}}
		for _, p := range projects {
			for _, sn := range p.Snapshots {
				if !namePattern.MatchString(sn.ID) || !strings.HasPrefix(sn.ID, "snap_") {
					return errors.New("invalid snapshot ID")
				}
				if err = fs.WalkDir(root.FS(), sn.ID, func(path string, d fs.DirEntry, e error) error {
					if e != nil {
						return e
					}
					return add(path, -1, "")
				}); err != nil {
					return err
				}
				// Reject a set already missing an encrypted chunk or an entire file.
				verify := filepath.Join(stage, ".verify")
				if err = replica.unpack(p, sn, verify); err != nil {
					return err
				}
				if err = os.RemoveAll(verify); err != nil {
					return err
				}
			}
			for _, j := range p.Jobs {
				for _, a := range j.Artifacts {
					if manifest.At.Before(a.Expires) {
						if err = add(a.ID, int64(a.Size), a.Hash); err != nil {
							return err
						}
					}
				}
			}
		}
		rows, err := index.Query("SELECT project,cmd,seq,size,hash FROM events ORDER BY project,cmd,seq")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var project, cmd, hash string
			var seq int
			var n int64
			if err = rows.Scan(&project, &cmd, &seq, &n, &hash); err != nil {
				return err
			}
			p := projects[project]
			if p == nil || p.Jobs[cmd] == nil {
				return errors.New("unowned output")
			}
			if err = add(filepath.Base(s.segment(p.Jobs[cmd], seq)), n, hash); err != nil {
				return err
			}
		}
		if err = rows.Err(); err != nil {
			return err
		}
		if err = syncTree(stage); err != nil {
			return err
		}
		body := encode(manifest)
		signed := encode(M{"manifest": json.RawMessage(body), "mac": backupMAC(s.Master, body)})
		if len(signed) > maxBackupIndex {
			return errors.New("backup manifest limit exceeded")
		}
		return durableFile(filepath.Join(stage, backupIndex), signed)
	})
}

func backupProjects(db *sql.DB) (map[string]*project, error) {
	rows, err := db.Query("SELECT id,doc FROM projects")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := map[string]*project{}
	for rows.Next() {
		var name string
		var doc []byte
		var p project
		if err = rows.Scan(&name, &doc); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(doc, &p); err != nil {
			return nil, err
		}
		if p.ID != name {
			return nil, errors.New("backup project mismatch")
		}
		for _, b := range p.Boxes {
			if b.State != "destroyed" && b.Checkpoint != "" {
				sn := p.Snapshots[b.Checkpoint]
				if sn == nil || sn.Box != b.ID || !sn.Auto || sn.Generation > b.Generation {
					return nil, errors.New("incomplete checkpoint reference")
				}
			}
		}
		projects[name] = &p
	}
	return projects, rows.Err()
}

func Restore(c Config, dir string) error {
	if len(c.Master) != 32 {
		return errors.New("original master key required")
	}
	return publishBackup(dir, c.Dir, func(stage string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		info, err := root.Lstat(backupIndex)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxBackupIndex {
			return errors.New("missing or invalid backup manifest")
		}
		data, err := root.ReadFile(backupIndex)
		if err != nil {
			return err
		}
		var signed struct {
			Manifest json.RawMessage
			MAC      []byte
		}
		var manifest backupManifest
		if json.Unmarshal(data, &signed) != nil || !hmac.Equal(signed.MAC, backupMAC(c.Master, signed.Manifest)) ||
			json.Unmarshal(signed.Manifest, &manifest) != nil || manifest.Version != 1 || len(manifest.Objects) == 0 || manifest.Objects[0].Path != backupDB {
			return errors.New("backup authentication or version check failed")
		}
		// The set is closed. Unindexed extras, including sidecar journals
		// and stale provider files, cannot be imported during restore.
		count := 0
		err = fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if path != "." && path != backupIndex {
				count++
			}
			return nil
		})
		if err != nil {
			return err
		}
		if count != len(manifest.Objects) {
			return errors.New("unexpected or missing backup objects")
		}
		for _, obj := range manifest.Objects {
			got, e := copyObject(root, stage, obj.Path)
			if e != nil {
				return e
			}
			if got != obj {
				return fmt.Errorf("backup object failed verification: %s", obj.Path)
			}
		}
		if err = os.Rename(filepath.Join(stage, backupDB), filepath.Join(stage, "controller.sqlite")); err != nil {
			return err
		}
		c.Dir = stage
		s, err := Open(c)
		if err != nil {
			return err
		}
		defer s.Close()
		return s.isolateBackup(manifest)
	})
}

func (s *Server) isolateBackup(manifest backupManifest) error {
	epoch := id("epoch")
	at := now()
	if _, err := s.db.Exec("PRAGMA secure_delete=ON; DELETE FROM retries"); err != nil {
		return err
	}
	for _, p := range s.projects {
		for _, k := range p.Keys {
			k.Hash = ""
			k.Revoked = true
		}
		clear(p.Secrets)
		p.Managed.Restore()
		for _, op := range p.Ops {
			if op.Live != nil {
				// A restored backup cannot authorize effects in the source VMs.
				op.Live = &liveFork{Decision: op.Live.Decision, Disabled: true}
			}
			if op.State == "running" || op.State == "queued" {
				op.State = "failed"
				op.Error = "backup_restored"
			}
		}
		pending := map[string][]string{}
		for _, j := range p.Jobs {
			if err := s.db.QueryRow("SELECT COALESCE(MIN(seq),1),COALESCE(MAX(seq)+1,1) FROM events WHERE project=? AND cmd=?", p.ID, j.ID).Scan(&j.First, &j.Next); err != nil {
				return err
			}
			if j.done() {
				continue
			}
			j.Finished = &at
			j.State, j.Dispatch, j.Outcome, j.Reason = "interrupted", "uncertain", "unknown", "backup_restored"
			j.Exit = nil
			j.Cleanup = "held"
			pending[j.Box] = append(pending[j.Box], j.ID)
		}
		for _, b := range p.Boxes {
			b.Policy.SetNetwork("none", nil)
			clear(b.Grantors)
			b.Owner, b.Instance, b.Expiry = "", "", nil
			b.KubeRetired, b.LocalCleanup = nil, false
			if b.State == "destroyed" {
				continue
			}
			if !namePattern.MatchString(b.ID) || !strings.HasPrefix(b.ID, "sb_") {
				return errors.New("invalid restored sandbox ID")
			}
			old := b.Generation
			b.Generation++
			b.State = "failed"
			b.Warning = "no verified checkpoint, operator review required"
			slices.Sort(pending[b.ID])
			b.Recovery = M{"restore_epoch": epoch, "backup_id": manifest.ID, "sandbox_id": b.ID, "generation": b.Generation, "previous_generation": old, "possible_data_loss": true, "interrupted_commands": pending[b.ID], "restored_from": "none"}
			if err := os.Mkdir(s.dir(b.ID), 0700); err != nil {
				return err
			}
			if b.Checkpoint == "" {
				continue
			}
			sn := p.Snapshots[b.Checkpoint]
			if sn == nil || sn.Box != b.ID || sn.Generation > old || !sn.Auto {
				return errors.New("missing or mismatched checkpoint")
			}
			if err := s.unpack(p, sn, s.root(b)); err != nil {
				return err
			}
			b.State = "stopped"
			b.Warning = "backup restored, independently fence former instances and review later writes before start"
			b.Recovery["restored_from"] = "workspace_checkpoint"
			b.Recovery["checkpoint_id"] = sn.ID
			b.Recovery["checkpoint_generation"] = sn.Generation
			b.Recovery["checkpoint_at"] = sn.At
			b.Recovery["journal_through_seq"] = sn.Seq
		}
		if err := s.save(p); err != nil {
			return err
		}
		s.audit(p.ID, M{"action": "backup_restore", "restore_epoch": epoch, "backup_id": manifest.ID, "backup_at": manifest.At})
		if s.unhealthy {
			return errors.New("restore audit failed")
		}
	}
	return nil
}
