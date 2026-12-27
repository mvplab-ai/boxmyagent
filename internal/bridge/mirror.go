package bridge

import (
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	"boxmyagent/internal/workspace"
)

// File selection, mode normalization, exclusions, case collisions and paths
// are validated by the same workspace package as ordinary v1 sync.
type entry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int    `json:"size"`
	Mode int    `json:"mode"`
	Hash string `json:"hash"`
}

func read(root string, f entry) ([]byte, error) {
	v, err := workspace.File(root, "GET", url.Values{"path": {f.Path}}, nil)
	if err != nil {
		return nil, err
	}
	b := v.([]byte)
	if len(b) != f.Size {
		return nil, errChanged
	}
	return b, nil
}
func unchanged(root, hash string) error {
	got, err := workspace.InputHash(root)
	if err != nil {
		return err
	}
	if got != hash {
		return errChanged
	}
	return nil
}
func manifest(root string) ([]entry, string, error) {
	v, err := workspace.File(root, "LIST", url.Values{"recursive": {"true"}}, nil)
	if err != nil {
		return nil, "", err
	}
	raw, err := json.Marshal(v)
	if err != nil || len(raw) > 2*maxManifest {
		return nil, "", errLimit
	}
	var listed struct {
		Items []entry `json:"items"`
	}
	if err = json.Unmarshal(raw, &listed); err != nil {
		return nil, "", err
	}
	files := make([]entry, 0, len(listed.Items))
	for _, f := range listed.Items {
		if f.Type == "directory" {
			continue
		}
		b, e := read(root, f)
		if e != nil {
			return nil, "", e
		}
		f.Hash = digest(b)
		files = append(files, f)
	}
	raw, err = json.Marshal(files)
	if err != nil || len(raw) > maxManifest {
		return nil, "", errLimit
	}
	hash, err := workspace.ManifestHash(raw)
	if err != nil {
		return nil, "", err
	}
	return files, hash, unchanged(root, hash)
}

// The mirror's parent is private controller storage, never a workload mount.
// The guest instead uses a fresh scratch path outside the persistent claim.
func journal(root string) (string, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || root == "/" {
		return "", errProtocol
	}
	st, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if !st.IsDir() {
		return "", errProtocol
	}
	return filepath.Join(filepath.Dir(root), ".boxmyagent-bridge-"+digest([]byte(filepath.Base(root)))), nil
}

// Recover commits or rolls back an interrupted host-side transfer. Only a
// directory created specifically for this workspace may be reclaimed.
func Recover(root string) error {
	meta, err := journal(root)
	if err != nil {
		return err
	}
	st, err := os.Lstat(meta)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return errProtocol
	}
	marker := filepath.Join(meta, "owner")
	fi, err := os.Lstat(marker)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != 64 {
		return errProtocol
	}
	value, err := os.ReadFile(marker)
	if err != nil || string(value) != digest([]byte(root)) {
		return errProtocol
	}
	if err = workspace.Recover(root, meta); err != nil {
		return err
	}
	return os.RemoveAll(meta)
}

type plan struct {
	Sync      string   `json:"sync_id"`
	Need      []string `json:"needed"`
	Conflicts []string `json:"conflicts"`
}

// Establish the receiver's current tree as the bounded transaction baseline,
// then apply the sender's authoritative tree. Never accept a remote baseline,
// destination or deletion list. The caller must hold the workspace barrier.
func stage(root, meta string, items []entry) (plan, error) {
	var p plan
	body, err := json.Marshal(map[string]any{"manifest": items, "exact": true, "delete": true})
	if err != nil {
		return p, err
	}
	v, err := workspace.Sync(root, meta, "plan", body)
	if err != nil {
		return p, err
	}
	raw, err := json.Marshal(v)
	if err != nil || json.Unmarshal(raw, &p) != nil || p.Sync == "" || len(p.Conflicts) > 0 {
		return p, errChanged
	}
	return p, nil
}
func apply(root, meta, syncID string, files map[string][]byte, hash string) error {
	raw, err := json.Marshal(map[string]any{"sync_id": syncID, "files": files})
	if err != nil {
		return err
	}
	result, err := workspace.Sync(root, meta, "apply", raw)
	if err != nil {
		return err
	}
	if result.(map[string]any)["input_hash"] != hash {
		return errChanged
	}
	return nil
}
func (l link) receive(root string, guest bool) (string, error) {
	raw, err := l.get("manifest", maxManifest)
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || raw[0] != '[' {
		return "", errProtocol
	}
	hash, err := workspace.ManifestHash(raw)
	if err != nil {
		return "", err
	}
	var items []entry
	if json.Unmarshal(raw, &items) != nil {
		return "", errProtocol
	}
	local, before, err := manifest(root)
	if err != nil {
		return "", err
	}
	var meta string
	if guest {
		meta, err = os.MkdirTemp("", ".boxmyagent-bridge-")
		if err == nil {
			defer os.RemoveAll(meta)
		}
	} else {
		meta, err = journal(root)
		if err == nil {
			// Publish ownership before touching any destination file.
			var temp string
			temp, err = os.MkdirTemp(filepath.Dir(root), ".boxmyagent-receive-")
			if err == nil {
				defer os.RemoveAll(temp)
				err = os.WriteFile(filepath.Join(temp, "owner"), []byte(digest([]byte(root))), 0600)
				if err == nil {
					err = os.Rename(temp, meta)
				}
			}
		}
	}
	if err != nil {
		return "", err
	}
	initial, err := stage(root, meta, local)
	if err != nil {
		return "", err
	}
	if len(initial.Need) > 0 {
		return "", errChanged
	}
	if err = apply(root, meta, initial.Sync, nil, before); err != nil {
		return "", err
	}
	p, err := stage(root, meta, items)
	if err != nil {
		return "", err
	}
	byPath := make(map[string]entry, len(items))
	for _, f := range items {
		byPath[f.Path] = f
	}
	size := 0
	for _, name := range p.Need {
		f, ok := byPath[name]
		if !ok || f.Size > maxContent-size {
			return "", errLimit
		}
		size += f.Size
	}
	need, err := json.Marshal(p.Need)
	if err != nil {
		return "", err
	}
	if err = l.put("need", need, maxManifest); err != nil {
		return "", err
	}
	content, err := l.get("content", size)
	if err != nil {
		return "", err
	}
	if len(content) != size {
		return "", errProtocol
	}
	files := make(map[string][]byte, len(p.Need))
	for _, name := range p.Need {
		f := byPath[name]
		b := content[:f.Size]
		if digest(b) != f.Hash {
			return "", errProtocol
		}
		files[name] = b
		content = content[f.Size:]
	}
	if err = l.ctx.Err(); err != nil {
		return "", err
	}
	if err = apply(root, meta, p.Sync, files, hash); err != nil {
		return "", err
	}
	if !guest {
		if err = Recover(root); err != nil {
			return "", err
		}
	}
	return hash, l.write(frame{Kind: "applied", Hash: hash})
}
