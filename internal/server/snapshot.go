package server

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
)

// The controller only enters this code with the exclusive writer barrier.
// Refuse symlinks, special files and partial copies. Each encrypted chunk
// authenticates its path, mode, offset and origin. A keyed manifest commits
// to the entire tree, including empty files and directories.
func (s *Server) tree(p *project, sn *snapshot, src, dst string, restore bool) (string, int64, error) {
	block, err := aes.NewCipher(s.Master)
	if err != nil {
		return "", 0, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return "", 0, err
	}
	h := hmac.New(sha256.New, s.Master)
	identity := encode([]any{"files-v1", p.ID, sn.Box, sn.ID, sn.Generation, sn.Seq, sn.At})
	h.Write(identity)
	var total int64
	const chunk = 256 << 10
	count := 0
	bufferSize := chunk
	if restore {
		bufferSize += aead.Overhead()
	}
	data := make([]byte, bufferSize)
	if err = os.Mkdir(dst, 0700); err != nil {
		return "", 0, err
	}
	err = fs.WalkDir(os.DirFS(src), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		count++
		if count > 100000 || !fs.ValidPath(path) {
			return errors.New("snapshot limit")
		}
		st, e := d.Info()
		if e != nil {
			return e
		}
		executable := st.Mode().Perm()&0111 != 0
		h.Write(encode([]any{path, d.IsDir(), executable}))
		target := filepath.Join(dst, path)
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !st.Mode().IsRegular() {
			return errors.New("nonregular entry")
		}
		in, e := os.Open(filepath.Join(src, path))
		if e != nil {
			return e
		}
		defer in.Close()
		mode := fs.FileMode(0600)
		if executable {
			mode = 0700
		}
		out, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if e != nil {
			return e
		}
		defer out.Close()

		for i := 0; ; i++ {
			n, e := io.ReadFull(in, data)
			if e == io.EOF {
				break
			}
			if e != nil && e != io.ErrUnexpectedEOF {
				return e
			}
			aad := append(slices.Clone(identity), encode([]any{path, executable, i})...)
			b := data[:n]
			if restore {
				b, e = aead.Open(nil, nil, b, aad)
				if e != nil {
					return e
				}
			}
			h.Write(encode([]any{i, len(b), digest(b)}))
			total += int64(len(b))
			if !restore {
				b = aead.Seal(nil, nil, b, aad)
			}
			if _, e = out.Write(b); e != nil {
				return e
			}
		}
		return out.Sync()
	})
	if err != nil {
		os.RemoveAll(dst)
		return "", 0, err
	}
	if err = syncTree(dst); err != nil {
		os.RemoveAll(dst)
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), total, nil
}
func syncTree(root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil || !d.IsDir() {
			return e
		}
		return syncDir(path)
	})
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func (s *Server) capture(p *project, b *box, auto bool, name string) (*snapshot, error) {
	if !s.free(b.Disk) {
		return nil, errors.New("snapshot reserve")
	}
	sn := &snapshot{ID: id("snap"), Name: name, Box: b.ID, Generation: b.Generation, Seq: len(b.Journal), At: now(), Auto: auto}
	dest := s.dir(sn.ID)
	var err error
	sn.Hash, sn.Size, err = s.tree(p, sn, s.root(b), dest, false)
	if err != nil {
		return nil, err
	}
	if err = syncDir(s.Dir); err != nil {
		os.RemoveAll(dest)
		return nil, err
	}
	p.Snapshots[sn.ID] = sn
	if auto {
		b.Checkpoint = sn.ID
		b.SnapshotAt = sn.At
	}
	return sn, nil
}
func (s *Server) unpack(p *project, sn *snapshot, dst string) error {
	if sn == nil {
		return errors.New("no checkpoint")
	}
	hash, n, e := s.tree(p, sn, s.dir(sn.ID), dst, true)
	if e != nil {
		return e
	}
	if hash != sn.Hash || n != sn.Size {
		os.RemoveAll(dst)
		return errors.New("snapshot failed integrity check")
	}
	return syncDir(filepath.Dir(dst))
}
func (s *Server) checkpoints(p *project, b *box) []*snapshot {
	var a []*snapshot
	for _, v := range p.Snapshots {
		if v.Box == b.ID && v.Auto && v.Generation == b.Generation {
			a = append(a, v)
		}
	}
	sort.Slice(a, func(i, j int) bool { return a[i].At.After(a[j].At) })
	return a
}
func (sn *snapshot) view() M {
	return M{"id": sn.ID, "sandbox_id": sn.Box, "name": sn.Name, "kind": "files", "generation": sn.Generation, "created_at": sn.At, "size_bytes": sn.Size, "manifest": sn.Hash, "journal_through_seq": sn.Seq, "automatic": sn.Auto}
}
func (q *request) source(id string) *snapshot {
	q.require("snapshot", "export")
	sn := q.p.Snapshots[id]
	if sn == nil || !q.k.access(q.p.Boxes[sn.Box]) {
		missing()
	}
	return sn
}
func (q *request) snapshots() any {
	q.require("snapshot")
	if len(q.route) > 2 {
		missing()
	}
	if q.part(1) == "" && q.method == "GET" {
		a := []M{}
		sb := q.r.URL.Query().Get("sandbox_id")
		for _, v := range q.p.Snapshots {
			if q.k.access(q.p.Boxes[v.Box]) && (sb == "" || sb == v.Box) {
				a = append(a, v.view())
			}
		}
		return M{"items": a}
	}
	v := q.source(q.part(1))
	q.target = v.Box
	if q.method == "GET" {
		return v.view()
	}
	if q.method == "DELETE" {
		q.require("destroy")
		if q.p.Boxes[v.Box].Checkpoint == v.ID {
			conflict("snapshot_in_use")
		}
		delete(q.p.Snapshots, v.ID)
		check(q.save(q.p))
		check(os.RemoveAll(q.dir(v.ID)))
		return q.empty()
	}
	missing()
	return nil
}
func (s *Server) root(b *box) string { return s.dir(b.ID, "workspace") }
func (s *Server) meta(b *box) string { return s.dir(b.ID, fmt.Sprintf("sync-%d", b.Generation)) }
