package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
)

// The private journal is durable before the first rename. Publishing the
// baseline with a fresh ID is the sole commit point. Recovery itself can be
// interrupted, so keep backups until the journal has been retired.
type journal struct {
	Base      string
	Commit    string
	Originals tree
	NewDirs   []string
}

func Recover(root, meta string) error {
	m, e := os.OpenRoot(meta)
	if errors.Is(e, fs.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	defer m.Close()
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	return recoverSync(r, m)
}

func recoverSync(r, m *os.Root) error {
	var j journal
	if e := load(m, "pending", &j); e != nil {
		if errors.Is(e, fs.ErrNotExist) {
			return m.RemoveAll("backup")
		}
		return e
	}
	b, e := getBase(m, j.Base)
	if e != nil {
		return e
	}
	if j.Commit == "" || j.Originals == nil {
		return errors.New("corrupt workspace journal")
	}
	if b.ID != j.Commit {
		for p, item := range j.Originals {
			if !SafePath(p) {
				return errors.New("invalid journal path")
			}
			if e = restore(r, m, p, item, j.Commit); e != nil {
				return e
			}
		}
		for _, p := range j.NewDirs {
			if e = r.Remove(p); e != nil && !errors.Is(e, fs.ErrNotExist) {
				return e
			}
		}
	}
	if e = m.Remove("pending"); e != nil {
		return e
	}
	if e = syncDir(m); e != nil {
		return e
	}
	return m.RemoveAll("backup")
}

func restore(r, m *os.Root, p string, item entry, id string) error {
	d, e := directory(r, path.Dir(p), false)
	if errors.Is(e, fs.ErrNotExist) && item.Path == "" {
		return nil
	}
	if e != nil {
		return e
	}
	defer d.Close()
	temp := ".boxmyagent-stage-" + id
	if e = d.Remove(temp); e != nil && !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	if item.Path == "" {
		if e = d.Remove(path.Base(p)); e != nil && !errors.Is(e, fs.ErrNotExist) {
			return e
		}
		return syncDir(d)
	}
	data, e := m.ReadFile("backup/" + hash([]byte(p)))
	if e != nil || hash(data) != item.Hash {
		return errors.New("missing or damaged sync backup")
	}
	if e = replace(d, path.Base(p), data, item.Mode, temp); e != nil {
		return e
	}
	return d.Chtimes(path.Base(p), item.Modified, item.Modified)
}

func prepare(r, m *os.Root, j *journal, changes []change, remote tree) error {
	if e := m.Mkdir("backup", 0700); e != nil {
		return e
	}
	backup, e := m.OpenRoot("backup")
	if e != nil {
		return e
	}
	defer backup.Close()
	var size int
	dirs := map[string]bool{}
	for _, c := range changes {
		p := c.Path
		prior := remote[p]
		j.Originals[p] = prior
		if prior.Path == "" {
			// Do not treat a directory (including an empty one) as a missing file.
			if _, e = r.Lstat(p); !errors.Is(e, fs.ErrNotExist) {
				return conflict("unexpected destination")
			}
			for parent := path.Dir(p); parent != "." && !dirs[parent]; parent = path.Dir(parent) {
				st, e := r.Lstat(parent)
				if errors.Is(e, fs.ErrNotExist) {
					dirs[parent] = true
					continue
				}
				if e != nil || !st.IsDir() {
					return conflict("unexpected parent directory")
				}
				break
			}
			continue
		}
		item, data, e := read(r, p)
		if e != nil {
			return e
		}
		if !equal(item, prior) {
			return conflict("file changed during staging")
		}
		size += len(data)
		if size > maxExport {
			return errors.New("sync rollback limit exceeded (64 MiB)")
		}
		if e = replace(backup, hash([]byte(p)), data, 0600, ".tmp"); e != nil {
			return e
		}
	}
	j.NewDirs = slices.SortedFunc(maps.Keys(dirs), func(a, b string) int { return strings.Compare(b, a) })
	return save(m, "pending", j)
}

func applyOne(r *os.Root, c change, files map[string][]byte, j journal) error {
	p := c.Path
	d, e := directory(r, path.Dir(p), true)
	if e != nil {
		return e
	}
	defer d.Close()
	name := path.Base(p)
	prior := j.Originals[p]
	item, data, e := readAt(d, p)
	if prior.Path == "" {
		if !errors.Is(e, fs.ErrNotExist) {
			return conflict("unexpected file during apply")
		}
	} else if e != nil || !equal(item, prior) {
		return conflict("file changed during apply")
	}
	if c.Action == "delete" {
		if e = d.Remove(name); e != nil {
			return e
		}
		return syncDir(d)
	}
	if uploaded, ok := files[p]; ok {
		data = uploaded
	}
	if hash(data) != c.Hash {
		return conflict("invalid file payload")
	}
	return replace(d, name, data, c.Mode, ".boxmyagent-stage-"+j.Commit)
}

func commit(r, m *os.Root, base string, next baseline, changes []change, remote, local tree, files map[string][]byte) (input string, err error) {
	want := maps.Clone(remote)
	for _, c := range changes {
		if c.Action == "delete" {
			delete(want, c.Path)
		} else {
			want[c.Path] = local[c.Path]
		}
	}
	if e := checkNames(want); e != nil {
		return "", e
	}
	if len(changes) == 0 {
		return remote.digest(), save(m, base, next)
	}
	j := journal{Base: base, Commit: next.ID, Originals: tree{}}
	defer func() {
		if e := recoverSync(r, m); e != nil {
			err = fmt.Errorf("workspace recovery required: %w", e)
		}
	}()
	if err = prepare(r, m, &j, changes, remote); err != nil {
		return "", err
	}
	for _, c := range changes {
		if err = applyOne(r, c, files, j); err != nil {
			return "", err
		}
	}
	realized, e := scan(r, false)
	if e != nil {
		return "", e
	}
	input = realized.digest()
	if input != want.digest() {
		return "", conflict("committed files differed from plan")
	}
	return input, save(m, base, next)
}
