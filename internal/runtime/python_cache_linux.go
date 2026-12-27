package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Build only from the guest's system Python in a new, empty workspace. -I -S
// excludes site hooks and project imports. Recompile with source hash checks
// so correctness does not depend on the host image preserving mtimes.
const preparePython = `
import asyncio, csv, hashlib, json, pathlib, py_compile, runpy, sys, unittest
for module in tuple(sys.modules.values()):
    path = getattr(module, "__file__", None)
    if path and path.endswith(".py") and path.startswith(("/usr/lib/", "/usr/lib64/")):
        py_compile.compile(path, doraise=True,
                           invalidation_mode=py_compile.PycInvalidationMode.CHECKED_HASH)
if not pathlib.Path(unittest.__spec__.cached).is_file():
    raise RuntimeError("missing standard library cache")
`

// PreparePythonCache returns a controller-owned temporary directory for
// read-only guest mounts. The caller removes it after stopping all writers.
func PreparePythonCache(ctx context.Context, parent string) (string, error) {
	if os.Geteuid() == 0 || os.Getegid() == 0 {
		return "", errors.New("local requires a non-root user")
	}
	if !filepath.IsAbs(parent) {
		return "", errors.New("Python cache requires an absolute controller directory")
	}
	dir, err := os.MkdirTemp(parent, "boxmyagent-stdlib-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(dir)
		}
	}()
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := localCommand(ctx, Spec{Workspace: root}, Command{Argv: []string{
		"/usr/bin/python3", "-I", "-S", "-B", "-X", "pycache_prefix=/workspace", "-c", preparePython,
	}})
	if err = cmd.Run(); err != nil {
		return "", fmt.Errorf("preparing local Python bytecode: %w", err)
	}
	return root, nil
}
