// Command boxmyagent-install installs a self-contained, platform-specific release.
package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"boxmyagent/internal/buildinfo"
)

// The release builder stages a ZIP alongside the kit's README in a clean source copy.
//
//go:embed assets
var assets embed.FS

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "boxmyagent-install:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if handled, err := buildinfo.Report(os.Stdout, "boxmyagent-install", args); handled {
		return err
	}
	flags := flag.NewFlagSet("boxmyagent-install", flag.ContinueOnError)
	prefix := flags.String("prefix", "", "install under an absolute directory (default ~/.local)")
	check := flags.Bool("check", false, "verify both installed programs without changing files")
	replace := flags.Bool("replace", false, "replace different, user-owned client tools")
	dest := flags.String("unpack", "", "extract the complete kit to a new absolute directory")
	demo := flags.Bool("demo", false, "run the trusted cart example with a temporary Linux controller")
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "Usage: boxmyagent-install [--prefix DIR] [--check | --replace]\n       boxmyagent-install --unpack DIR | --demo | --version\n\nBy default only boxmyagent and boxmyagent-mcp are installed. No service is started.")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	empty := false
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			empty = true
		}
	})
	if empty || flags.NArg() != 0 || (*check && *replace) || (*demo && *dest != "") || ((*demo || *dest != "") && (*check || *replace || *prefix != "")) {
		return errors.New("unsupported arguments, see --help")
	}
	if os.Geteuid() == 0 {
		return errors.New("run as an ordinary user, without sudo")
	}
	payload, err := assets.ReadFile("assets/files.zip")
	if err != nil {
		return errors.New("this build has no payload. Use the installer from the matching release")
	}
	z, err := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		return err
	}
	if *dest != "" {
		if err := unpack(z, *dest); err != nil {
			return err
		}
		fmt.Println("Unpacked", *dest)
		return nil
	}
	var home string
	if *prefix == "" && (!*demo || runtime.GOOS == "darwin") {
		home, err = os.UserHomeDir()
		if err != nil {
			return err
		}
	}
	if *demo {
		// Podman shares the macOS user's home with the VM, but not every temporary directory.
		parent := ""
		if runtime.GOOS == "darwin" {
			parent = home
		}
		dir, err := os.MkdirTemp(parent, ".boxmyagent-demo-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		kit := filepath.Join(dir, "kit")
		if err := unpack(z, kit); err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		cmd := exec.CommandContext(ctx, "python3", "-I", "-B", "scripts/try-demo.py")
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
		cmd.WaitDelay = 40 * time.Second
		cmd.Dir = kit
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("demo failed: %w", err)
		}
		return nil
	}
	if *prefix == "" {
		*prefix = filepath.Join(home, ".local")
	}
	if err := install(z, *prefix, *check, *replace); err != nil {
		return err
	}
	fmt.Printf("Verified BoxMyAgent %s client and MCP adapter in %s\n", buildinfo.Version, filepath.Join(*prefix, "bin"))
	if !*check {
		fmt.Println("Add that directory to PATH, then run boxmyagent --version.")
	}
	return nil
}

func validate(z *zip.Reader) error {
	seen := make(map[string]bool)
	for _, f := range z.File {
		if f.Name == "." || !fs.ValidPath(f.Name) || !f.Mode().IsRegular() || seen[f.Name] {
			return fmt.Errorf("invalid kit member %q", f.Name)
		}
		seen[f.Name] = true
	}
	return nil
}

func owned(st os.FileInfo) bool {
	return st.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid()) && st.Mode().Perm()&0022 == 0
}

// Open one component at a time, never creating children through a link.
func directory(path string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return nil, errors.New("use a clean absolute directory path")
	}
	if runtime.GOOS == "darwin" {
		for _, alias := range []string{"/tmp", "/var"} {
			if path == alias || strings.HasPrefix(path, alias+"/") {
				path = "/private" + path
			}
		}
	}
	parent, err := os.OpenRoot("/")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(path[1:], "/") {
		st, err := parent.Lstat(part)
		if create && os.IsNotExist(err) {
			if err = parent.Mkdir(part, 0755); err == nil || os.IsExist(err) {
				st, err = parent.Lstat(part)
			}
		}
		if err != nil {
			parent.Close()
			return nil, err
		}
		if !st.IsDir() || (st.Mode().Perm()&0022 != 0 && st.Mode()&os.ModeSticky == 0) {
			parent.Close()
			return nil, fmt.Errorf("unsafe directory %s", filepath.Join(parent.Name(), part))
		}
		child, err := parent.OpenRoot(part)
		parent.Close()
		if err != nil {
			return nil, err
		}
		opened, err := child.Stat(".")
		if err != nil || !os.SameFile(st, opened) {
			child.Close()
			return nil, errors.New("directory changed during install")
		}
		parent = child
	}
	return parent, nil
}

func unpack(z *zip.Reader, dest string) (err error) {
	if err = validate(z); err != nil {
		return err
	}
	if dest != filepath.Clean(dest) {
		return errors.New("unclean unpack path")
	}
	parent, err := directory(filepath.Dir(dest), false)
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(dest)
	if err = parent.Mkdir(name, 0700); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, parent.RemoveAll(name))
		}
	}()
	kit, err := parent.OpenRoot(name)
	if err != nil {
		return err
	}
	defer kit.Close()
	for _, entry := range z.File {
		dir := filepath.Dir(entry.Name)
		if err := kit.MkdirAll(dir, 0755); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if dir == "bin" || dir == "bin/linux" {
			mode = 0755
		}
		r, err := entry.Open()
		if err != nil {
			return err
		}
		if err := errors.Join(write(kit, entry.Name, r, mode), r.Close()); err != nil {
			return err
		}
	}
	return nil
}

func write(dir *os.Root, path string, r io.Reader, mode os.FileMode) error {
	f, err := dir.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
}

type tool struct {
	name string
	want []byte
	old  os.FileInfo
}

func (t tool) inspect(bin *os.Root) (os.FileInfo, bool, error) {
	st, err := bin.Lstat(t.name)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() || !owned(st) || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, false, fmt.Errorf("refusing unsafe target %s", t.name)
	}
	if st.Mode() != 0755 || st.Size() != int64(len(t.want)) {
		return st, false, nil
	}
	data, err := bin.ReadFile(t.name)
	return st, bytes.Equal(data, t.want), err
}

func install(z *zip.Reader, prefix string, check, replace bool) error {
	if err := validate(z); err != nil {
		return err
	}
	var tools []tool
	for _, name := range []string{"boxmyagent", "boxmyagent-mcp"} {
		data, err := fs.ReadFile(z, "bin/"+name)
		if err != nil || len(data) == 0 {
			return fmt.Errorf("invalid payload for %s", name)
		}
		tools = append(tools, tool{name: name, want: data})
	}
	root, err := directory(prefix, !check)
	if err != nil {
		return err
	}
	defer root.Close()
	if st, err := root.Stat("."); err != nil || !owned(st) {
		return errors.New("choose a user-owned prefix")
	}
	if !check {
		if err := root.Mkdir("bin", 0755); err != nil && !os.IsExist(err) {
			return err
		}
	}
	st, err := root.Lstat("bin")
	if err != nil {
		return err
	}
	if !st.IsDir() || !owned(st) {
		return errors.New("unsafe bin directory")
	}
	bin, err := root.OpenRoot("bin")
	if err != nil {
		return err
	}
	defer bin.Close()
	lock, err := bin.Open(".")
	if err != nil {
		return err
	}
	defer lock.Close()
	if cur, err := lock.Stat(); err != nil || !os.SameFile(st, cur) {
		return errors.New("bin directory changed during installation")
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("cannot lock bin directory: %w", err)
	}

	var changes []tool
	for _, t := range tools {
		old, matches, err := t.inspect(bin)
		if err != nil {
			return err
		}
		if matches {
			continue
		}
		if check {
			return fmt.Errorf("missing or different file %s", t.name)
		}
		if old != nil && !replace {
			return fmt.Errorf("%s differs. Review the existing file before using --replace", t.name)
		}
		t.old = old
		changes = append(changes, t)
	}
	if len(changes) == 0 {
		return nil
	}
	return update(bin, changes)
}

// Stage the pair on the same filesystem. Roll back only files this operation published.
func update(bin *os.Root, changes []tool) (err error) {
	stage := ".boxmyagent-" + rand.Text()
	if err = bin.Mkdir(stage, 0700); err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			err = errors.Join(err, bin.RemoveAll(stage))
		}
	}()
	for _, t := range changes {
		if err := write(bin, stage+"/"+t.name, bytes.NewReader(t.want), 0755); err != nil {
			return err
		}
	}
	for _, t := range changes {
		next, backup := stage+"/"+t.name, stage+"/"+t.name+".bak"
		fresh, statErr := bin.Lstat(next)
		if statErr != nil {
			return statErr
		}
		if t.old == nil {
			if err := bin.Link(next, t.name); err != nil {
				return err
			}
		} else {
			current, _, err := t.inspect(bin)
			if err != nil {
				return err
			}
			if current == nil || !os.SameFile(t.old, current) {
				return fmt.Errorf("%s changed during install", t.name)
			}
			if err := bin.Link(t.name, backup); err != nil {
				return err
			}
			if err := bin.Rename(next, t.name); err != nil {
				return err
			}
		}
		// Capture the named result outside the scope of loop-local errors.
		defer func(t tool, fresh os.FileInfo, backup string) {
			if err == nil {
				return
			}
			current, restore := bin.Lstat(t.name)
			if restore == nil {
				if !os.SameFile(fresh, current) {
					restore = errors.New("file changed during rollback")
				} else if t.old == nil {
					restore = bin.Remove(t.name)
				} else {
					restore = bin.Rename(backup, t.name)
				}
			}
			if restore != nil {
				keep = true
				err = errors.Join(err, fmt.Errorf("rollback failed, inspect %s: %w", stage, restore))
			}
		}(t, fresh, backup)
		if t.old == nil {
			if err := bin.Remove(next); err != nil {
				return err
			}
		}
	}
	for _, t := range changes {
		if _, ok, err := t.inspect(bin); err != nil || !ok {
			return fmt.Errorf("verification failed for %s", t.name)
		}
	}
	return nil
}
