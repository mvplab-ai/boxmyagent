package main

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, data string, extras ...string) *zip.Reader {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, name := range append([]string{"bin/boxmyagent", "bin/boxmyagent-mcp", "examples/first-run/.boxmyagentignore"}, extras...) {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(b.Bytes()), int64(b.Len()))
	if err != nil {
		t.Fatal(err)
	}
	return z
}
func TestInstallVerifyUpgradeRollback(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "user home")
	a, b := fixture(t, "one"), fixture(t, "two")
	if install(a, prefix, true, false) == nil {
		t.Fatal("verified missing installation")
	}
	if _, err := os.Stat(prefix); !os.IsNotExist(err) {
		t.Fatal("check created prefix")
	}
	for _, test := range []struct {
		kit                     *zip.Reader
		check, replace, success bool
	}{
		{a, false, false, true}, {a, false, false, true}, {a, true, false, true},
		{b, true, false, false}, {b, false, false, false}, {a, true, false, true},
		{b, false, true, true}, {b, true, false, true}, {a, false, true, true}, {a, true, false, true},
	} {
		if err := install(test.kit, prefix, test.check, test.replace); (err == nil) != test.success {
			t.Fatalf("%+v: %v", test, err)
		}
	}
	files, err := os.ReadDir(filepath.Join(prefix, "bin"))
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	if err := os.Chmod(filepath.Join(prefix, "bin", "boxmyagent"), 0644); err != nil {
		t.Fatal(err)
	}
	if install(a, prefix, true, false) == nil {
		t.Fatal("ignored drift")
	}
}
func TestUnsafeTargetDoesNotChangeSibling(t *testing.T) {
	for _, kind := range []string{"symlink", "hardlink", "writable", "directory", "linked-bin", "linked-prefix"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			prefix := filepath.Join(dir, "prefix")
			bin := filepath.Join(prefix, "bin")
			check := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			outside := filepath.Join(dir, "keep")
			check(os.WriteFile(outside, []byte("persist"), 0600))
			if kind == "linked-prefix" {
				check(os.Symlink(dir, prefix))
			} else {
				check(os.Mkdir(prefix, 0755))
			}
			if kind == "linked-bin" {
				check(os.Symlink(dir, bin))
			} else {
				check(os.Mkdir(bin, 0755))
			}
			dst := filepath.Join(bin, "boxmyagent-mcp")
			switch kind {
			case "symlink":
				check(os.Symlink(outside, dst))
			case "hardlink":
				check(os.Link(outside, dst))
			case "directory":
				check(os.Mkdir(dst, 0755))
			case "writable":
				check(os.WriteFile(dst, []byte("x"), 0600))
				check(os.Chmod(dst, 0777))
			}
			if install(fixture(t, "bad"), prefix, false, true) == nil {
				t.Fatal("unsafe target accepted")
			}
			if _, err := os.Lstat(filepath.Join(bin, "boxmyagent")); !os.IsNotExist(err) {
				t.Fatal("partial install")
			}
			if b, _ := os.ReadFile(outside); string(b) != "persist" {
				t.Fatal("outside modified")
			}
		})
	}
}
func TestKit(t *testing.T) {
	parent := t.TempDir()
	dst := filepath.Join(parent, "unpacked")
	z := fixture(t, "sample")
	if err := unpack(z, dst); err != nil {
		t.Fatal(err)
	}
	if err := unpack(z, dst); err == nil {
		t.Fatal("overwrote existing kit")
	}
	if data, err := os.ReadFile(filepath.Join(dst, "examples/first-run/.boxmyagentignore")); err != nil || string(data) != "sample" {
		t.Fatal(err)
	}
	for _, bad := range []string{"../escape", "/escape", "bin/boxmyagent"} {
		path := filepath.Join(parent, "unsafe")
		if unpack(fixture(t, "x", bad), path) == nil {
			t.Fatal("accepted", bad)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("left partial kit")
		}
	}
}

func TestRejectBadDestinationBeforeWriting(t *testing.T) {
	for _, opts := range [][]string{{"--prefix="}, {"--unpack="}, {"--unpack", "", "--replace"}} {
		if err := run(opts); err == nil || !strings.Contains(err.Error(), "argument") {
			t.Fatalf("invalid options: %v: %v", opts, err)
		}
	}
	dir := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, prefix := range []string{dir + "/link/escape", dir + "/nested/../escape", dir + "//escape"} {
		if install(fixture(t, "ok"), prefix, false, false) == nil {
			t.Fatal("unsafe install", prefix)
		}
		if unpack(fixture(t, "ok"), prefix) == nil {
			t.Fatal("unsafe extraction", prefix)
		}
	}
	items, err := os.ReadDir(dir)
	if err != nil || len(items) != 1 {
		t.Fatalf("partial files %v %v", items, err)
	}
	for _, bad := range []string{"../escape", "bin/boxmyagent", "bin/a/../boxmyagent"} {
		if install(fixture(t, "bad", bad), filepath.Join(dir, "prefix"), false, false) == nil {
			t.Fatal("invalid archive", bad)
		}
	}
}

func TestRollbackAfterSecondPublicationFails(t *testing.T) {
	dir := t.TempDir()
	bin, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer bin.Close()
	for _, name := range []string{"first", "second"} {
		if err := bin.WriteFile(name, []byte("original"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	old, err := bin.Lstat("first")
	if err != nil {
		t.Fatal(err)
	}
	// The second target appeared after preflight. The installer must preserve both.
	if update(bin, []tool{{"first", []byte("new"), old}, {"second", []byte("new"), nil}}) == nil {
		t.Fatal("replaced unexpected target")
	}
	for _, name := range []string{"first", "second"} {
		v, err := bin.ReadFile(name)
		if err != nil || string(v) != "original" {
			t.Fatalf("rollback %s %q %v", name, v, err)
		}
	}
}
