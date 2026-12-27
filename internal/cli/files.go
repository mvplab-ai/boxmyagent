package cli

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"
	"time"

	"boxmyagent/internal/workspace"
)

const maxFile = 32 << 20

type entry struct {
	Path     string    `json:"path"`
	Type     string    `json:"type"`
	Mode     int       `json:"mode"`
	Size     int       `json:"size"`
	Hash     string    `json:"hash"`
	Modified time.Time `json:"modified_at"`
}
type tree struct {
	Manifest []entry  `json:"manifest"`
	Bytes    int      `json:"bytes"`
	Excluded []string `json:"excluded"`
}

func (t tree) digest() string {
	b, _ := json.Marshal(t.Manifest)
	digest, err := workspace.ManifestHash(b)
	if err != nil {
		return ""
	}
	return digest
}
func (t tree) index() map[string]entry {
	m := make(map[string]entry, len(t.Manifest))
	for _, v := range t.Manifest {
		m[v.Path] = v
	}
	return m
}
func (t tree) preview() object {
	top := append([]entry{}, t.Manifest...)
	sort.SliceStable(top, func(i, j int) bool { return top[i].Size > top[j].Size })
	return object{"files": len(t.Manifest), "bytes": t.Bytes, "largest": top[:min(5, len(top))], "excluded": t.Excluded, "manifest_hash": t.digest()}
}

// Open every directory separately. Even a concurrent link substitution must
// resolve to the same directory inode seen by Lstat within its parent.
func directory(root *os.Root, p string, create bool) (*os.Root, error) {
	d, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	if p == "." {
		return d, nil
	}
	if !workspace.SafePath(p) {
		d.Close()
		return nil, fmt.Errorf("unsafe directory %q", p)
	}
	for _, s := range strings.Split(p, "/") {
		st, e := d.Lstat(s)
		if create && errors.Is(e, fs.ErrNotExist) {
			e = d.Mkdir(s, 0755)
			if e == nil {
				st, e = d.Lstat(s)
			}
		}
		if e != nil {
			d.Close()
			return nil, e
		}
		if !st.IsDir() {
			d.Close()
			return nil, fmt.Errorf("not a real directory: %q", p)
		}
		next, e := d.OpenRoot(s)
		d.Close()
		if e != nil {
			return nil, e
		}
		now, e := next.Stat(".")
		if e != nil || !os.SameFile(now, st) {
			next.Close()
			return nil, fmt.Errorf("directory changed: %q", p)
		}
		d = next
	}
	return d, nil
}
func regularInput(st fs.FileInfo) bool {
	s, ok := st.Sys().(*syscall.Stat_t)
	return ok && s.Nlink == 1 && st.Mode().IsRegular() && st.Size() <= maxFile
}

func readLocal(root *os.Root, p string) (entry, []byte, error) {
	var item entry
	if !workspace.SafePath(p) {
		return item, nil, fmt.Errorf("unsafe path %q", p)
	}
	d, e := directory(root, path.Dir(p), false)
	if e != nil {
		return item, nil, e
	}
	defer d.Close()
	name := path.Base(p)
	st, e := d.Lstat(name)
	if e != nil {
		return item, nil, e
	}
	if !regularInput(st) {
		return item, nil, fmt.Errorf("expected a single-link regular file up to 32 MiB: %q", p)
	}
	f, e := d.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return item, nil, e
	}
	defer f.Close()
	now, e := f.Stat()
	if e != nil || !os.SameFile(now, st) || !regularInput(now) {
		return item, nil, fmt.Errorf("input changed: %q", p)
	}
	b, e := io.ReadAll(io.LimitReader(f, maxFile+1))
	if e != nil {
		return item, nil, e
	}
	end, e := f.Stat()
	if e != nil || !regularInput(end) || !end.ModTime().Equal(st.ModTime()) || int64(len(b)) != st.Size() || end.Mode() != st.Mode() {
		return item, nil, fmt.Errorf("input changed: %q", p)
	}
	mode := 0644
	if st.Mode()&0111 != 0 {
		mode = 0755
	}
	return entry{p, "file", mode, len(b), hash(b), st.ModTime().UTC()}, b, nil
}

type rule struct{ base, pattern string }

func excluded(p string, rules []rule) (bool, error) {
	for _, r := range rules {
		s := strings.TrimPrefix(p, r.base)
		pattern := strings.TrimSuffix(r.pattern, "/")
		if !strings.Contains(pattern, "/") {
			s = path.Base(s)
		}
		pattern = strings.TrimPrefix(pattern, "/")
		if strings.HasPrefix(pattern, "**/") {
			pattern = pattern[3:]
			for {
				match, e := path.Match(pattern, s)
				if match || e != nil {
					return match, e
				}
				if !strings.Contains(s, "/") {
					break
				}
				s = strings.SplitN(s, "/", 2)[1]
			}
			continue
		}
		if strings.Contains(pattern, "**") { // conservatively exclude the whole matching subtree
			pattern = strings.Split(pattern, "**")[0] + "*"
		}
		match, e := path.Match(pattern, s)
		if match || e != nil {
			return match, e
		}
	}
	return false, nil
}
func scan(excludes []string) (tree, error) {
	t := tree{Manifest: []entry{}, Excluded: []string{}}
	root, e := os.OpenRoot(".")
	if e != nil {
		return t, e
	}
	defer root.Close()
	rules := []rule{}
	for _, pat := range excludes {
		rules = append(rules, rule{"", pat})
	}
	var visit func(string, []rule) error
	visit = func(dir string, rules []rule) error {
		prefix := ""
		if dir != "." {
			prefix = dir + "/"
		}
		for _, name := range []string{".gitignore", ".agentsbxignore", ".boxmyagentignore"} {
			_, b, e := readLocal(root, prefix+name)
			if errors.Is(e, fs.ErrNotExist) {
				continue
			}
			if e != nil {
				return e
			}
			for _, line := range strings.Split(string(b), "\n") {
				line = strings.TrimSpace(line)
				if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
					continue
				}
				if strings.Contains(line, "\\") {
					return fmt.Errorf("ambiguous escape in %s%s", prefix, name)
				}
				rules = append(rules, rule{prefix, line})
			}
		}
		d, e := directory(root, dir, false)
		if e != nil {
			return e
		}
		entries, e := fs.ReadDir(d.FS(), ".")
		d.Close()
		if e != nil {
			return e
		}
		for _, v := range entries {
			p := prefix + v.Name()
			if dir != "." && v.Name() == ".git" {
				return fmt.Errorf("nested Git checkout at %s. Exclude it explicitly", dir)
			}
			ignore, e := excluded(p, rules)
			if e != nil {
				return e
			}
			// A retired checkout profile can contain settings that the new
			// client deliberately never interprets. Keep its contents local.
			if !workspace.SafePath(p) || ignore || strings.EqualFold(v.Name(), "agentsbx.toml") ||
				v.Name() == "node_modules" || v.Name() == ".venv" || v.Name() == "__pycache__" {
				t.Excluded = append(t.Excluded, p)
				continue
			}
			if v.IsDir() {
				if e = visit(p, rules); e != nil {
					return e
				}
				continue
			}
			item, _, e := readLocal(root, p)
			if e != nil {
				return e
			}
			t.Manifest = append(t.Manifest, item)
			t.Bytes += item.Size
			if len(t.Manifest) > 100000 {
				return errors.New("over 100,000 files. Add exclusions in .boxmyagentignore")
			}
		}
		return nil
	}
	e = visit(".", rules)
	sort.Slice(t.Manifest, func(i, j int) bool { return t.Manifest[i].Path < t.Manifest[j].Path })
	if e == nil && t.digest() == "" {
		return t, errors.New("unsupported path or conflicting case in checkout")
	}
	return t, e
}

func (c *client) clientID() string { return hash([]byte(c.state))[:32] }
func (c *client) push(box object, t tree, run string, exact, del, preview bool) (object, error) {
	args := object{"manifest": t.Manifest, "client_id": c.clientID(), "exact": exact, "delete": del}
	if run != "" {
		args["run_id"] = run
	}
	base := boxPath(box) + "/sync/"
	gen := integer(box["generation"])
	plan, e := c.call("POST", base+"plan", args, "", gen)
	if e != nil {
		return nil, e
	}
	if preview {
		return plan, nil
	}
	if a, _ := plan["conflicts"].([]any); len(a) > 0 {
		return nil, fmt.Errorf("sync_conflict: %v. Preview remote edits with boxmyagent pull %s --preview", a, field(box, "id"))
	}
	if a, _ := plan["preserved"].([]any); len(a) > 0 {
		c.progress("Remote edits preserved: %q", a)
	}
	root, e := os.OpenRoot(".")
	if e != nil {
		return nil, e
	}
	defer root.Close()
	files := map[string][]byte{}
	idx := t.index()
	total := 0
	needed, _ := plan["needed"].([]any)
	for _, p := range needed {
		name, ok := p.(string)
		if !ok || idx[name].Path == "" {
			return nil, errors.New("server requested unselected file")
		}
		item, b, e := readLocal(root, name)
		if e != nil {
			return nil, e
		}
		if item != idx[name] {
			return nil, fmt.Errorf("input changed during staging: %q", name)
		}
		total += len(b)
		if total > maxFile {
			return nil, errors.New("delta exceeds 32 MiB. Add exclusions in .boxmyagentignore")
		}
		files[name] = b
	}
	c.progress("Uploading %d files (%d bytes)", len(files), total)
	apply := object{"sync_id": plan["sync_id"], "files": files, "client_id": c.clientID(), "baseline_id": plan["baseline_id"]}
	if run != "" {
		apply["run_id"] = run
	}
	return c.call("POST", base+"apply", apply, "", gen)
}

type update struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Mode   int    `json:"mode"`
	Hash   string `json:"hash"`
	Data   []byte `json:"-"`
}

// Stage all data before publishing. Hard-link creation cannot replace an
// unexpected local file. Keep originals available for rollback until commit.
func install(root *os.Root, changes []update, before map[string]entry) (err error) {
	stage := ".boxmyagent-stage-" + nonce()
	if err = root.Mkdir(stage, 0700); err != nil {
		return err
	}
	d, e := root.OpenRoot(stage)
	if e != nil {
		return e
	}
	defer d.Close()
	type installed struct {
		dir          *os.Root
		name, backup string
		created      bool
	}
	var undo []*installed
	defer func() {
		clean := true
		for i := len(undo) - 1; i >= 0; i-- {
			u := undo[i]
			if err != nil {
				if u.created {
					_ = u.dir.Remove(u.name)
				}
				if u.backup != "" {
					if e := u.dir.Link(u.backup, u.name); e != nil {
						clean = false
						err = fmt.Errorf("%w. Original file retained at %s in the same directory", err, u.backup)
					} else {
						_ = u.dir.Remove(u.backup)
					}
				}
			} else if u.backup != "" {
				_ = u.dir.Remove(u.backup)
			}
			u.dir.Close()
		}
		if clean {
			root.RemoveAll(stage)
		}
	}()
	seen := map[string]bool{}
	for i, v := range changes {
		if !workspace.SafePath(v.Path) || seen[v.Path] {
			return fmt.Errorf("unsafe or repeated destination: %q", v.Path)
		}
		seen[v.Path] = true
		if v.Action == "delete" {
			continue
		}
		if v.Action != "add" && v.Action != "modify" {
			return errors.New("unknown change action")
		}
		if hash(v.Data) != v.Hash {
			return fmt.Errorf("checksum mismatch: %q", v.Path)
		}
		mode := fs.FileMode(0644)
		if v.Mode&0111 != 0 {
			mode = 0755
		}
		if e = d.WriteFile(fmt.Sprint(i), v.Data, mode); e != nil {
			return e
		}
	}
	for i, v := range changes {
		prev, exists := before[v.Path]
		if exists != (v.Action != "add") {
			return fmt.Errorf("unexpected local state for %q", v.Path)
		}
		dir, e := directory(root, path.Dir(v.Path), true)
		if e != nil {
			return e
		}
		u := &installed{dir: dir, name: path.Base(v.Path)}
		undo = append(undo, u)
		if exists {
			file, _, e := readLocal(dir, u.name)
			file.Path = v.Path
			if e != nil || prev != file {
				return fmt.Errorf("local file changed: %q", v.Path)
			}
			backup := ".boxmyagent-stage-" + nonce()
			if e = dir.Rename(u.name, backup); e != nil {
				return e
			}
			u.backup = backup
		}
		if v.Action != "delete" {
			// Link inside the pinned destination directory from a private temporary file.
			tmp := ".boxmyagent-stage-" + nonce()
			mode := fs.FileMode(0644)
			if v.Mode&0111 != 0 {
				mode = 0755
			}
			f, e := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
			if e != nil {
				return e
			}
			data, e := d.ReadFile(fmt.Sprint(i))
			if e == nil {
				_, e = f.Write(data)
			}
			if ce := f.Close(); e == nil {
				e = ce
			}
			if e == nil {
				e = dir.Link(tmp, u.name)
			}
			dir.Remove(tmp)
			if e != nil {
				return fmt.Errorf("cannot publish %q without overwriting an unexpected file: %w", v.Path, e)
			}
			u.created = true
		}
	}
	return nil
}

type previewRef struct {
	ID         string
	Generation int
	Paths      []string
	Digest     string
	Changes    string
}

func (c *client) pull(box object, paths []string, previewID string, excludes []string) (object, error) {
	t, e := scan(excludes)
	if e != nil {
		return nil, e
	}
	ref := previewRef{ID: field(box, "id"), Generation: integer(box["generation"]), Paths: paths, Digest: t.digest()}
	args := object{"client_id": c.clientID(), "manifest": t.Manifest, "paths": paths}
	if previewID != "" {
		var old previewRef
		if c.load("preview:"+previewID, &old) != nil || old.ID != ref.ID || old.Generation != ref.Generation || old.Digest != ref.Digest {
			return nil, errors.New("preview stale. Re-run pull --preview")
		}
		args["paths"] = old.Paths
		args["preview_id"] = previewID
		ref.Changes = old.Changes
	}
	m, e := c.call("POST", boxPath(box)+"/sync/pull", args, "", ref.Generation)
	if e != nil {
		return nil, e
	}
	b, _ := json.Marshal(m["changes"])
	if previewID == "" {
		if field(m, "preview_id") == "" {
			return nil, errors.New("missing preview ID")
		}
		ref.Changes = hash(b)
		return m, c.save("preview:"+field(m, "preview_id"), ref)
	}
	if field(m, "preview_id") != previewID || hash(b) != ref.Changes {
		return nil, errors.New("pull differs from preview. Re-run pull --preview")
	}
	if a, _ := m["conflicts"].([]any); len(a) > 0 {
		return nil, fmt.Errorf("pull conflicts: %v", a)
	}
	var changes []update
	if e = json.Unmarshal(b, &changes); e != nil {
		return nil, e
	}
	files, _ := m["files"].(map[string]any)
	for i, v := range changes {
		if v.Action == "delete" {
			continue
		}
		s, ok := files[v.Path].(string)
		if !ok {
			return nil, fmt.Errorf("missing download %q", v.Path)
		}
		changes[i].Data, e = base64.StdEncoding.DecodeString(s)
		if e != nil {
			return nil, e
		}
	}
	delete(m, "files")
	root, e := os.OpenRoot(".")
	if e != nil {
		return nil, e
	}
	defer root.Close()
	return m, install(root, changes, t.index())
}
func (c *client) artifacts(id, out string) (object, error) {
	base := "/runs/" + url.PathEscape(id) + "/artifacts"
	m, e := c.get(base)
	if e != nil || out == "" {
		return m, e
	}
	items, _ := m["items"].([]any)
	var changes []update
	total := 0
	for _, a := range items {
		v, _ := a.(map[string]any)
		data, e := c.raw("GET", base+"/"+url.PathEscape(field(v, "id")), nil, "", 0)
		if e != nil {
			return nil, e
		}
		total += len(data)
		if total > 64<<20 {
			return nil, errors.New("artifacts exceed 64 MiB download limit")
		}
		changes = append(changes, update{field(v, "path"), "add", 0644, field(v, "hash"), data})
	}
	if e = os.MkdirAll(out, 0755); e != nil {
		return nil, e
	}
	if info, e := os.Lstat(out); e != nil || !info.IsDir() {
		return nil, errors.New("expected a real output directory")
	}
	root, e := os.OpenRoot(out)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	return m, install(root, changes, nil)
}

func (c *client) file(o options, base string, gen int) (object, error) {
	q := url.Values{}
	if len(o.paths) > 0 {
		q.Set("path", o.paths[0])
	}
	if o.recursive {
		q.Set("recursive", "true")
	}
	if o.mode != "" {
		q.Set("mode", o.mode)
	}
	if o.expectedHash != "" {
		q.Set("expected_hash", o.expectedHash)
	}
	base += "/files"
	switch o.cmd {
	case "files list":
		return c.call("GET", base+"/list?"+q.Encode(), nil, "", gen)
	case "files delete":
		return c.call("DELETE", base+"?"+q.Encode(), nil, "", gen)
	case "files read":
		b, e := c.raw("GET", base+"?"+q.Encode(), nil, "", gen)
		if e != nil {
			return nil, e
		}
		if c.json {
			return object{"data": b, "encoding": "base64", "hash": hash(b), "size": len(b)}, nil
		}
		_, e = os.Stdout.Write(b)
		return nil, e
	default:
		b, e := io.ReadAll(io.LimitReader(os.Stdin, maxFile+1))
		if e != nil || len(b) > maxFile {
			return nil, errors.New("supply at most 32 MiB on stdin")
		}
		return c.call("PUT", base+"?"+q.Encode(), b, "", gen)
	}
}
