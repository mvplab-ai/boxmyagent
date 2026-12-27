package workspace

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"
)

type tree map[string]entry

type request struct {
	Root     string            `json:"root"`
	Client   string            `json:"client_id"`
	Run      string            `json:"run_id"`
	Baseline string            `json:"baseline_id"`
	Manifest []entry           `json:"manifest"`
	Delete   bool              `json:"delete"`
	Exact    bool              `json:"exact"`
	Sync     string            `json:"sync_id"`
	Preview  string            `json:"preview_id"`
	Paths    []string          `json:"paths"`
	Files    map[string][]byte `json:"files"`
}

type baseline struct {
	ID      string
	Entries tree
}
type plan struct {
	Principal string
	Request   request
	Remote    string
	Expires   time.Time
}
type change struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	Hash   string `json:"hash"`
	Mode   int    `json:"mode"`
}
type diff struct {
	needed, deleted, preserved, conflicts []string
	changes                               []change
	next                                  tree
}

func checkManifest(entries []entry) (tree, error) {
	if len(entries) > maxEntries {
		return nil, errors.New("manifest exceeds entry limit")
	}
	t := make(tree, len(entries))
	for _, v := range entries {
		raw, e := hex.DecodeString(v.Hash)
		if !SafePath(v.Path) || v.Size < 0 || v.Size > maxFile || v.Mode < 0 || v.Mode > 0777 || v.Type != "file" || e != nil || len(raw) != 32 || strings.ToLower(v.Hash) != v.Hash {
			return nil, fmt.Errorf("invalid manifest entry %q", v.Path)
		}
		if _, ok := t[v.Path]; ok {
			return nil, fmt.Errorf("duplicate manifest path %q", v.Path)
		}
		v.Mode = normalMode(v.Mode)
		t[v.Path] = v
	}
	return t, checkNames(t)
}

// Reject file/directory and case aliases before publication. In particular,
// the receiving checkout may be on a case-insensitive filesystem.
func checkNames(t tree) error {
	names := map[string]string{}
	for name := range t {
		for p := name; p != "."; p = path.Dir(p) {
			if p != name && t[p].Path != "" {
				return fmt.Errorf("file shadows directory %q", p)
			}
			folded := strings.ToLower(p)
			if s := names[folded]; s != "" {
				if s != p {
					return fmt.Errorf("case collision at %q", p)
				}
				break
			}
			names[folded] = p
		}
	}
	return nil
}

func normalMode(mode int) int {
	if mode&0111 != 0 {
		return 0755
	}
	return 0644
}

func (t tree) digest() string {
	h := sha256.New()
	// This v1 domain is part of saved checkpoints and protocol receipts.
	h.Write([]byte("agentsbx/manifest/v1\x00"))
	for _, p := range slices.Sorted(maps.Keys(t)) {
		v := t[p]
		for _, field := range []string{p, v.Type, string([]byte{byte(normalMode(v.Mode) & 1)}), v.Hash} {
			var size [4]byte
			binary.BigEndian.PutUint32(size[:], uint32(len(field)))
			h.Write(size[:])
			h.Write([]byte(field))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ManifestHash and InputHash use the same representation. Timestamps are
// metadata only, so a touch alone does not require an upload.
func ManifestHash(manifest []byte) (string, error) {
	var entries []entry
	if e := json.Unmarshal(manifest, &entries); e != nil {
		return "", e
	}
	t, e := checkManifest(entries)
	if e != nil {
		return "", e
	}
	return t.digest(), nil
}
func scan(r *os.Root, exact bool) (tree, error) {
	t := tree{}
	e := walk(r, ".", true, exact, func(d *os.Root, p string, st fs.FileInfo) error {
		if st.IsDir() {
			return nil
		}
		item, _, e := readAt(d, p)
		if e != nil {
			return e
		}
		t[p] = item
		return nil
	})
	if e != nil {
		return nil, e
	}
	return t, checkNames(t)
}

func InputHash(root string) (string, error) {
	r, e := os.OpenRoot(root)
	if e != nil {
		return "", e
	}
	defer r.Close()
	t, e := scan(r, false)
	if e != nil {
		return "", e
	}
	return t.digest(), nil
}

func equal(a, b entry) bool {
	return a.Hash == b.Hash && a.Size == b.Size && normalMode(a.Mode) == normalMode(b.Mode)
}
func classify(local, remote, base tree, req request, pull bool) diff {
	d := diff{needed: []string{}, deleted: []string{}, preserved: []string{}, conflicts: []string{}, changes: []change{}, next: maps.Clone(base)}
	all := maps.Clone(base)
	maps.Copy(all, local)
	maps.Copy(all, remote)
	for _, p := range slices.Sorted(maps.Keys(all)) {
		l, r, b := local[p], remote[p], base[p]
		if pull && !selected(req.Paths, p) {
			continue
		}
		if equal(l, r) {
			if l.Path != "" {
				d.next[p] = l
			} else {
				delete(d.next, p)
			}
			continue
		}
		localChange, remoteChange := !equal(l, b), !equal(r, b)
		switch {
		case localChange && remoteChange:
			d.conflicts = append(d.conflicts, p)
		case pull:
			if remoteChange {
				action := "modify"
				if l.Path == "" {
					action = "add"
				} else if r.Path == "" {
					action = "delete"
				}
				d.changes = append(d.changes, change{p, action, r.Hash, r.Mode})
			}
		case remoteChange:
			if req.Exact {
				d.conflicts = append(d.conflicts, p)
			} else {
				d.preserved = append(d.preserved, p)
			}
		case l.Path == "" && !req.Delete:
			d.conflicts = append(d.conflicts, p)
		case l.Path == "":
			d.deleted = append(d.deleted, p)
			d.changes = append(d.changes, change{Path: p, Action: "delete"})
			delete(d.next, p)
		default:
			if l.Hash != r.Hash {
				d.needed = append(d.needed, p)
			}
			d.changes = append(d.changes, change{p, "write", l.Hash, l.Mode})
			d.next[p] = l
		}
	}
	return d
}

func save(d *os.Root, name string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return replace(d, name, b, 0600, ".tmp-"+nonce())
}
func load(d *os.Root, name string, v any) error {
	data, e := d.ReadFile(name)
	if e != nil {
		return e
	}
	return json.Unmarshal(data, v)
}
func getBase(m *os.Root, name string) (baseline, error) {
	var b baseline
	e := load(m, name, &b)
	if errors.Is(e, fs.ErrNotExist) {
		return baseline{Entries: tree{}}, nil
	}
	if e == nil && (b.ID == "" || b.Entries == nil) {
		return b, errors.New("invalid baseline")
	}
	return b, e
}

const ttl = 10 * time.Minute

func savePlan(m *os.Root, id string, p plan) error {
	// Bound pending plans even when the client disappears after preview.
	names, e := fs.ReadDir(m.FS(), ".")
	if e != nil {
		return e
	}
	var total int64
	for _, name := range names {
		if !strings.HasPrefix(name.Name(), "sync_") && !strings.HasPrefix(name.Name(), "preview_") {
			continue
		}
		st, e := name.Info()
		if e != nil {
			return e
		}
		if time.Since(st.ModTime()) > ttl {
			if e = m.Remove(name.Name()); e != nil {
				return e
			}
		} else {
			total += st.Size()
		}
	}
	if total > 128<<20 {
		return errors.New("too many pending plans")
	}
	return save(m, id, p)
}
func readPlan(m *os.Root, id, prefix string) (plan, error) {
	var p plan
	if !strings.HasPrefix(id, prefix) || len(id) != len(prefix)+32 {
		return p, conflict("invalid plan")
	}
	if _, e := hex.DecodeString(id[len(prefix):]); e != nil {
		return p, conflict("invalid plan")
	}
	if load(m, id, &p) != nil || !time.Now().Before(p.Expires) {
		return p, conflict("plan stale or expired")
	}
	return p, nil
}

// Sync performs one planning, apply or pull operation. The per-generation
// metadata directory binds plans to the sandbox even if its name is reused.
func Sync(root, meta, action string, body []byte) (any, error) {
	return SyncAs(root, meta, action, body, "")
}

// SyncAs binds both the baseline and issued plans to the authenticated key.
// The principal always comes from the controller, never the request body.
func SyncAs(root, meta, action string, body []byte, principal string) (any, error) {
	// The controller resolves fields by exact name in a JSON map. Go's
	// struct decoder otherwise also accepts case-folded aliases.
	var fields map[string]json.RawMessage
	if e := json.Unmarshal(body, &fields); e != nil {
		return nil, e
	}
	for name := range fields {
		switch name {
		case "root", "client_id", "run_id", "baseline_id", "manifest", "delete", "exact", "sync_id", "preview_id", "paths", "files":
		default:
			return nil, errors.New("unknown sync field")
		}
	}
	var req request
	if e := json.Unmarshal(body, &req); e != nil {
		return nil, e
	}
	if action != "apply" && req.Delete && req.Manifest == nil {
		return nil, errors.New("deletion requires an explicit manifest")
	}
	if req.Root != "" && req.Root != "." && req.Root != "/workspace" {
		return nil, errors.New("only the workspace root is supported")
	}
	if len(req.Client) > 256 || len(req.Paths) > 256 {
		return nil, errors.New("invalid sync scope")
	}
	if e := validatePatterns(req.Paths); e != nil {
		return nil, e
	}
	if e := os.MkdirAll(meta, 0700); e != nil {
		return nil, e
	}
	m, e := os.OpenRoot(meta)
	if e != nil {
		return nil, e
	}
	defer m.Close()
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	if e = recoverSync(r, m); e != nil {
		return nil, e
	}
	var saved plan
	pull := action == "pull"
	confirm := pull && req.Preview != ""
	apply := action == "apply"
	switch {
	case apply:
		saved, e = readPlan(m, req.Sync, "sync_")
		if e != nil {
			return nil, e
		}
		s := saved.Request
		if s.Run != req.Run || req.Client != "" && s.Client != req.Client || req.Baseline != "" && s.Baseline != req.Baseline {
			return nil, conflict("sync scope mismatch")
		}
		s.Files = req.Files
		s.Sync = req.Sync
		req = s
	case confirm:
		saved, e = readPlan(m, req.Preview, "preview_")
		if e != nil {
			return nil, e
		}
		s := saved.Request
		if s.Client != req.Client || !slices.Equal(s.Paths, req.Paths) || s.Run != req.Run {
			return nil, conflict("pull scope mismatch")
		}
	case !pull && action != "plan":
		return nil, errors.New("unsupported sync action")
	}
	if (apply || confirm) && principal != saved.Principal {
		return nil, conflict("plan owner changed")
	}
	if !apply && len(req.Files) > 0 {
		return nil, errors.New("unexpected staged data")
	}
	local, e := checkManifest(req.Manifest)
	if e != nil {
		return nil, e
	}
	baseName := "base_" + hash([]byte(principal+"\x00"+req.Client))
	b, e := getBase(m, baseName)
	if e != nil {
		return nil, e
	}
	if req.Baseline != "" && req.Baseline != b.ID || (apply || confirm) && saved.Request.Baseline != b.ID {
		return nil, conflict("stale baseline")
	}
	req.Baseline = b.ID
	remote, e := scan(r, req.Exact)
	if e != nil {
		return nil, e
	}
	remoteHash, localHash := remote.digest(), local.digest()
	if (apply || confirm) && saved.Remote != remoteHash {
		return nil, conflict("remote tree changed")
	}
	if confirm {
		before, e := checkManifest(saved.Request.Manifest)
		if e != nil || before.digest() != localHash {
			return nil, conflict("local tree changed")
		}
	}
	d := classify(local, remote, b.Entries, req, pull)
	expires := time.Now().UTC().Add(ttl)
	result := map[string]any{"manifest_hash": localHash, "baseline_id": b.ID, "conflicts": d.conflicts}
	if pull {
		result["changes"] = d.changes
		if !confirm {
			id := "preview_" + nonce()
			result["preview_id"] = id
			result["expires_at"] = expires
			return result, savePlan(m, id, plan{principal, req, remoteHash, expires})
		}
		if len(d.conflicts) > 0 {
			return nil, conflict("pull has unresolved conflicts")
		}
		files := map[string][]byte{}
		total := 0
		for _, c := range d.changes {
			if c.Action == "delete" {
				continue
			}
			item, data, e := read(r, c.Path)
			if e != nil {
				return nil, e
			}
			if !equal(item, remote[c.Path]) {
				return nil, conflict("remote tree changed")
			}
			total += len(data)
			if total > maxExport {
				return nil, errors.New("pull exceeds 64 MiB")
			}
			files[c.Path] = data
		}
		// A lost download is not an acknowledgement. The next agreement advances
		// the baseline, so a retry never writes stale local data back to the guest.
		result["files"] = files
		result["preview_id"] = req.Preview
		return result, nil
	}
	if !apply {
		id := "sync_" + nonce()
		result["sync_id"] = id
		result["expires_at"] = expires
		result["needed"] = d.needed
		result["to_delete"] = d.deleted
		result["preserved"] = d.preserved
		return result, savePlan(m, id, plan{principal, req, remoteHash, expires})
	}
	if len(d.conflicts) > 0 {
		return nil, conflict("unresolved sync conflicts")
	}
	if len(req.Files) != len(d.needed) {
		return nil, conflict("staged files differ from plan")
	}
	total := 0
	for _, p := range d.needed {
		data, ok := req.Files[p]
		if !ok || len(data) != local[p].Size || hash(data) != local[p].Hash {
			return nil, conflict("staged data changed")
		}
		total += len(data)
		if total > maxFile {
			return nil, errors.New("delta exceeds 32 MiB")
		}
	}
	next := baseline{nonce(), d.next}
	input, e := commit(r, m, baseName, next, d.changes, remote, local, req.Files)
	if e != nil {
		return nil, e
	}
	// The controller persists apply request outcomes. Keeping the spent plan
	// would consume staging space for every watch iteration.
	_ = m.Remove(req.Sync)
	result["written"] = len(d.changes) - len(d.deleted)
	result["deleted"] = len(d.deleted)
	result["bytes"] = total
	result["baseline_id"] = next.ID
	result["input_hash"] = input
	return result, nil
}
