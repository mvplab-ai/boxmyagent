// Package workspace serves a single, controller-owned generation. The caller
// holds an exclusive workspace claim and fences guest writers before access.
// Metadata lives outside guest mounts and is never copied during files forks.
package workspace

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	maxFile    = 32 << 20
	maxExport  = 64 << 20
	maxEntries = 100000
)

type conflict string

func (e conflict) Error() string { return string(e) }

// Status maps an error to HTTP without exposing host paths to clients.
func Status(err error) int {
	var c conflict
	switch {
	case err == nil:
		return 200
	case errors.As(err, &c):
		return 409
	case errors.Is(err, fs.ErrNotExist):
		return 404
	case errors.Is(err, syscall.ENOSPC):
		return 507
	case errors.Is(err, fs.ErrPermission):
		return 403
	default:
		return 400
	}
}

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func nonce() string        { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

// PrivateMetadata identifies state and unfinished writes from either CLI.
func PrivateMetadata(name string) bool {
	name = strings.ToLower(name)
	return name == ".boxmyagent" || name == ".agentsbx" ||
		strings.HasPrefix(name, ".boxmyagent-stage-") || strings.HasPrefix(name, ".agentsbx-stage-")
}

// SafePath applies the same file policy on both sides of a transfer.
func SafePath(p string) bool {
	if p == "." || len(p) > 4096 || !fs.ValidPath(p) || strings.Contains(p, "\\") || strings.IndexFunc(p, unicode.IsControl) >= 0 {
		return false
	}
	for _, part := range strings.Split(strings.ToLower(p), "/") {
		switch part {
		case ".git", ".hg", ".svn", ".aws", ".ssh", ".gnupg", ".kube", ".docker", ".npmrc", ".pypirc", ".netrc", ".git-credentials", "credentials", "credentials.json", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519":
			return false
		}
		if len(part) > 255 || strings.HasPrefix(part, ".env") || PrivateMetadata(part) {
			return false
		}
		switch path.Ext(part) {
		case ".pem", ".key", ".p12", ".pfx", ".jks", ".kdbx":
			return false
		}
	}
	return true
}

// Pin each component and reject symlinks even when they point within the
// workspace. os.Root alone would follow in-tree aliases.
func directory(root *os.Root, p string, create bool) (*os.Root, error) {
	d, err := root.OpenRoot(".")
	if err != nil || p == "." {
		return d, err
	}
	if !SafePath(p) {
		d.Close()
		return nil, errors.New("unsafe directory")
	}
	for _, part := range strings.Split(p, "/") {
		st, e := d.Lstat(part)
		if create && errors.Is(e, fs.ErrNotExist) {
			if e = d.Mkdir(part, 0755); e == nil {
				e = syncDir(d)
			}
			if e == nil {
				st, e = d.Lstat(part)
			}
		}
		if e != nil {
			d.Close()
			return nil, e
		}
		if !st.IsDir() {
			d.Close()
			return nil, errors.New("not a real directory")
		}
		next, e := d.OpenRoot(part)
		d.Close()
		if e != nil {
			return nil, e
		}
		now, e := next.Stat(".")
		if e != nil || !os.SameFile(st, now) {
			next.Close()
			return nil, conflict("directory changed")
		}
		d = next
	}
	return d, nil
}
func syncDir(d *os.Root) error {
	f, e := d.Open(".")
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}

type entry struct {
	Path     string    `json:"path"`
	Type     string    `json:"type"`
	Mode     int       `json:"mode"`
	Size     int       `json:"size"`
	Hash     string    `json:"hash"`
	Modified time.Time `json:"modified_at,omitempty"`
}

func regular(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && s.Nlink == 1 && st.Mode().IsRegular() && st.Size() <= maxFile
}

func readAt(d *os.Root, p string) (entry, []byte, error) {
	var item entry
	name := path.Base(p)
	st, e := d.Lstat(name)
	if e != nil {
		return item, nil, e
	}
	if !regular(st) {
		return item, nil, fmt.Errorf("expected single-link regular file up to 32 MiB at %q", p)
	}
	f, e := d.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if e != nil {
		return item, nil, e
	}
	defer f.Close()
	now, e := f.Stat()
	if e != nil || !os.SameFile(now, st) || !regular(now) {
		return item, nil, conflict("file changed before opening")
	}
	data, e := io.ReadAll(io.LimitReader(f, maxFile+1))
	if e != nil {
		return item, nil, e
	}
	end, e := f.Stat()
	if e != nil || !regular(end) || int64(len(data)) != st.Size() || !end.ModTime().Equal(st.ModTime()) || end.Mode() != st.Mode() {
		return item, nil, conflict("file changed during read")
	}
	return entry{p, "file", int(st.Mode().Perm()), len(data), hash(data), st.ModTime().UTC()}, data, nil
}
func read(root *os.Root, p string) (entry, []byte, error) {
	if !SafePath(p) {
		return entry{}, nil, errors.New("unsafe file path")
	}
	d, e := directory(root, path.Dir(p), false)
	if e != nil {
		return entry{}, nil, e
	}
	defer d.Close()
	return readAt(d, p)
}

// replace writes to a fresh inode. Never truncate a guest-provided file.
func replace(d *os.Root, name string, data []byte, mode int, temp string) error {
	f, e := d.OpenFile(temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer d.Remove(temp)
	if _, e = f.Write(data); e == nil {
		e = f.Chmod(fs.FileMode(mode))
	}
	if e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e == nil {
		e = d.Rename(temp, name)
	}
	if e == nil {
		e = syncDir(d)
	}
	return e
}

func File(root, method string, q url.Values, body []byte) (any, error) {
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	p := q.Get("path")
	if method == "LIST" {
		if p == "" {
			p = "."
		}
		d, e := directory(r, p, false)
		if e != nil {
			return nil, e
		}
		defer d.Close()
		items := []entry{}
		e = walk(d, p, q.Get("recursive") == "true", false, func(_ *os.Root, p string, st fs.FileInfo) error {
			kind := "file"
			if st.IsDir() {
				kind = "directory"
			} else if !regular(st) {
				return fmt.Errorf("unsupported file at %q", p)
			}
			items = append(items, entry{Path: p, Type: kind, Size: int(st.Size()), Mode: int(st.Mode().Perm()), Modified: st.ModTime().UTC()})
			return nil
		})
		slices.SortFunc(items, func(a, b entry) int { return strings.Compare(a.Path, b.Path) })
		return map[string]any{"items": items}, e
	}
	if !SafePath(p) {
		return nil, errors.New("unsafe file path")
	}
	if method == "GET" {
		_, data, e := read(r, p)
		return data, e
	}
	if method != "PUT" && method != "DELETE" {
		return nil, errors.New("unsupported file method")
	}
	mode := 0644
	if m := q.Get("mode"); m != "" {
		mode, e = strconv.Atoi(m)
		if strings.HasPrefix(m, "0") || m == "644" || m == "755" || m == "600" || m == "700" {
			v, err := strconv.ParseUint(m, 8, 16)
			mode, e = int(v), err
		}
		if e != nil || mode < 0 || mode > 0777 {
			return nil, errors.New("invalid file mode")
		}
	}
	if len(body) > maxFile {
		return nil, errors.New("file exceeds 32 MiB")
	}
	expected := q.Get("expected_hash")
	d, e := directory(r, path.Dir(p), method == "PUT" && expected == "")
	if expected != "" && errors.Is(e, fs.ErrNotExist) {
		return nil, conflict("expected file missing")
	}
	if e != nil {
		return nil, e
	}
	defer d.Close()
	name := path.Base(p)
	st, e := d.Lstat(name)
	if e != nil && !errors.Is(e, fs.ErrNotExist) {
		return nil, e
	}
	if expected != "" {
		if st == nil {
			return nil, conflict("expected file missing")
		}
		item, _, err := readAt(d, p)
		if err != nil {
			return nil, err
		}
		if expected != item.Hash {
			return nil, conflict("expected_hash mismatch")
		}
	}
	if method == "DELETE" {
		if st == nil {
			return nil, fs.ErrNotExist
		}
		if st.IsDir() && q.Get("recursive") == "true" {
			e = d.RemoveAll(name)
		} else {
			e = d.Remove(name)
		}
		if e == nil {
			e = syncDir(d)
		}
		return nil, e
	}
	if st != nil && !regular(st) {
		return nil, errors.New("unsafe overwrite")
	}
	if e = replace(d, name, body, mode, ".boxmyagent-stage-"+nonce()); e != nil {
		return nil, e
	}
	return map[string]any{"size": len(body), "hash": hash(body)}, nil
}

// walk never opens a directory through a symlink. The entry budget covers
// ignored and empty directories as well as files.
func walk(d *os.Root, base string, recursive, exact bool, visit func(*os.Root, string, fs.FileInfo) error) error {
	remaining := maxEntries
	var descend func(*os.Root, string) error
	descend = func(dir *os.Root, prefix string) error {
		f, e := dir.Open(".")
		if e != nil {
			return e
		}
		names, e := f.ReadDir(remaining + 1)
		f.Close()
		if e != nil && !errors.Is(e, io.EOF) {
			return e
		}
		remaining -= len(names)
		if remaining < 0 {
			return errors.New("workspace entry limit exceeded")
		}
		for _, de := range names {
			p := path.Join(prefix, de.Name())
			if !SafePath(p) {
				if exact {
					return conflict("exact sync cannot verify excluded remote paths")
				}
				continue
			}
			st, e := dir.Lstat(de.Name())
			if e != nil {
				return e
			}
			if e = visit(dir, p, st); e != nil {
				return e
			}
			if recursive && st.IsDir() {
				child, e := directory(dir, de.Name(), false)
				if e != nil {
					return e
				}
				e = descend(child, p)
				child.Close()
				if e != nil {
					return e
				}
			}
		}
		return nil
	}
	return descend(d, base)
}
