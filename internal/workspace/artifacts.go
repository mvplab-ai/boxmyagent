package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"
)

func validatePatterns(patterns []string) error {
	if len(patterns) > 256 {
		return errors.New("too many selections")
	}
	for _, p := range patterns {
		if !SafePath(p) {
			return errors.New("unsafe path selection")
		}
		if _, e := path.Match(p, ""); e != nil {
			return e
		}
	}
	return nil
}
func matches(pattern, p string) bool {
	if p == pattern || strings.HasPrefix(p, pattern+"/") {
		return true
	}
	if strings.HasPrefix(pattern, "**/") {
		pattern = strings.TrimPrefix(pattern, "**/")
		for {
			if ok, _ := path.Match(pattern, p); ok {
				return true
			}
			_, rest, ok := strings.Cut(p, "/")
			if !ok {
				return false
			}
			p = rest
		}
	}
	ok, _ := path.Match(pattern, p)
	return ok
}
func selected(patterns []string, p string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		if matches(pattern, p) {
			return true
		}
	}
	return false
}

// Before records content, not just mtime. A touched but identical old report
// is conservatively stale. A guest can change timestamps independently.
func Before(root string, patterns []string) (map[string]string, error) {
	before := map[string]string{}
	if len(patterns) == 0 {
		return before, nil
	}
	if e := validatePatterns(patterns); e != nil {
		return nil, e
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	e = walk(r, ".", true, false, func(d *os.Root, p string, st fs.FileInfo) error {
		if st.IsDir() || !selected(patterns, p) {
			return nil
		}
		item, _, e := readAt(d, p)
		if e == nil {
			before[p] = item.Hash
		}
		return e
	})
	return before, e
}

// Collect returns new reports independently of the process exit code. Never
// publish partial data from a failed read or exceed the per-run export limit.
func Collect(root string, patterns []string, before map[string]string) (map[string][]byte, string, error) {
	files := map[string][]byte{}
	if len(patterns) == 0 {
		return files, "none", nil
	}
	if before == nil {
		return nil, "failed", errors.New("missing artifact baseline")
	}
	if e := validatePatterns(patterns); e != nil {
		return nil, "failed", e
	}
	r, e := os.OpenRoot(root)
	if e != nil {
		return nil, "failed", e
	}
	defer r.Close()
	found := map[string]bool{}
	requested := map[string]bool{}
	for _, pat := range patterns {
		requested[pat] = true
	}
	stale := false
	total := 0
	e = walk(r, ".", true, false, func(d *os.Root, p string, st fs.FileInfo) error {
		if st.IsDir() {
			return nil
		}
		match := false
		for _, pat := range patterns {
			if matches(pat, p) {
				found[pat] = true
				match = true
			}
		}
		if !match {
			return nil
		}
		item, data, e := readAt(d, p)
		if e != nil {
			return e
		}
		if before[p] == item.Hash {
			stale = true
			return nil
		}
		total += len(data)
		if total > maxExport {
			return errors.New("artifacts exceed 64 MiB")
		}
		files[p] = data
		return nil
	})
	if e != nil {
		return nil, "failed", e
	}
	switch {
	case len(files) == 0 && stale:
		return files, "stale", nil
	case len(files) == 0:
		return files, "missing", nil
	case stale || len(found) < len(requested):
		return files, "partial", nil
	default:
		return files, "saved", nil
	}
}
