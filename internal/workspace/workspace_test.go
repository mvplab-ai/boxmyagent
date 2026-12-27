package workspace

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type env struct{ root, meta string }
type result = map[string]any

func testEnv(t testing.TB) env { return env{t.TempDir(), t.TempDir()} }
func must(t testing.TB, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func args(t testing.TB, v any) []byte { t.Helper(); b, e := json.Marshal(v); must(t, e); return b }
func (x env) call(t testing.TB, action string, q request) result {
	t.Helper()
	v, e := Sync(x.root, x.meta, action, args(t, q))
	must(t, e)
	return v.(result)
}
func (x env) reject(t testing.TB, action string, q request) {
	t.Helper()
	_, e := Sync(x.root, x.meta, action, args(t, q))
	if Status(e) != 409 {
		t.Fatalf("wanted conflict, got %v", e)
	}
}
func (x env) put(t testing.TB, name, body string) {
	t.Helper()
	_, e := File(x.root, "PUT", url.Values{"path": {name}}, []byte(body))
	must(t, e)
}
func (x env) get(t testing.TB, name string) string {
	t.Helper()
	data, e := File(x.root, "GET", url.Values{"path": {name}}, nil)
	must(t, e)
	return string(data.([]byte))
}
func file(p, data string) entry {
	return entry{Path: p, Type: "file", Size: len(data), Mode: 0644, Hash: hash([]byte(data))}
}

func TestRenamePrivateMetadata(t *testing.T) {
	x := testEnv(t)
	for _, p := range []string{".agentsbx/private", "nested/.AgEnTsBx/private", ".agentsbx-stage-tmp", "nested/.agentsbx-stage-tmp/private", ".boxmyagent/private", ".BoxMyAgent-stage-tmp"} {
		if _, err := File(x.root, "PUT", url.Values{"path": {p}}, []byte("synthetic")); err == nil {
			t.Errorf("file API accepted %q", p)
		}
		if _, err := ManifestHash(args(t, []entry{file(p, "synthetic")})); err == nil {
			t.Errorf("manifest accepted %q", p)
		}
	}
}
func (x env) first(t testing.TB, items map[string]string) request {
	q := request{Client: "dev"}
	files := map[string][]byte{}
	for name, data := range items {
		q.Manifest = append(q.Manifest, file(name, data))
		files[name] = []byte(data)
	}
	p := x.call(t, "plan", q)
	done := x.call(t, "apply", request{Sync: p["sync_id"].(string), Files: files})
	if done["input_hash"] != p["manifest_hash"] {
		t.Fatal("unexpected realized tree")
	}
	return q
}
func listEquals(t testing.TB, r result, name string, expected ...string) {
	t.Helper()
	if v := r[name].([]string); !slices.Equal(v, expected) {
		t.Fatalf("%s=%v, want %v", name, v, expected)
	}
}
func TestThreeWay(t *testing.T) {
	x := testEnv(t)
	q := x.first(t, map[string]string{"a": "1", "lib/b": "2", "c": "3", "d": "4"})
	x.put(t, "a", "remote")
	x.put(t, "extra", "new")
	must(t, os.Remove(filepath.Join(x.root, "d")))
	q.Manifest = []entry{file("a", "1"), file("lib/b", "local"), file("d", "4")}
	p := x.call(t, "plan", q)
	listEquals(t, p, "needed", "lib/b")
	listEquals(t, p, "preserved", "a", "d", "extra")
	listEquals(t, p, "conflicts", "c")
	q.Delete = true
	p = x.call(t, "plan", q)
	listEquals(t, p, "to_delete", "c")
	listEquals(t, p, "conflicts")
	applied := x.call(t, "apply", request{Sync: p["sync_id"].(string), Files: map[string][]byte{"lib/b": []byte("local")}})
	if applied["bytes"] != 5 || applied["deleted"] != 1 || applied["input_hash"] == p["manifest_hash"] {
		t.Fatal(applied)
	}
	if x.get(t, "a") != "remote" || x.get(t, "lib/b") != "local" {
		t.Fatal("changed preserved file")
	}
	for _, n := range []string{"c", "d"} {
		if _, e := os.Stat(filepath.Join(x.root, n)); !os.IsNotExist(e) {
			t.Fatal("expected deleted", n)
		}
	}
	q.Exact = true
	listEquals(t, x.call(t, "plan", q), "conflicts", "a", "d", "extra")
	q.Exact = false
	q.Manifest[0] = file("a", "different")
	q.Manifest[2] = file("d", "different")
	listEquals(t, x.call(t, "plan", q), "conflicts", "a", "d")
	q.Client = "other"
	listEquals(t, x.call(t, "plan", q), "conflicts", "a")
}

func TestStagedIntegrity(t *testing.T) {
	x := testEnv(t)
	q := request{Run: "run1", Manifest: []entry{file("a", "1")}}
	p := x.call(t, "plan", q)
	apply := request{Run: "run1", Sync: p["sync_id"].(string), Files: map[string][]byte{"a": []byte("0")}}
	x.reject(t, "apply", apply)
	apply.Files["a"] = []byte("1")
	apply.Run = "run2"
	x.reject(t, "apply", apply)
	apply.Run = q.Run
	nextGeneration := env{x.root, t.TempDir()}
	nextGeneration.reject(t, "apply", apply)
	x.put(t, "new", "unexpected")
	x.reject(t, "apply", apply)
	apply.Sync = x.call(t, "plan", q)["sync_id"].(string)
	other := apply
	other.Sync = x.call(t, "plan", q)["sync_id"].(string)
	x.call(t, "apply", apply)
	x.reject(t, "apply", other)
	if x.get(t, "a") != "1" {
		t.Fatal("wrong content")
	}
}

func TestPullRevalidatesBothTrees(t *testing.T) {
	x := testEnv(t)
	q := x.first(t, map[string]string{"a": "1", "b": "2"})
	x.put(t, "a", "remote")
	must(t, os.Remove(filepath.Join(x.root, "b")))
	x.put(t, "extra", "3")
	p := x.call(t, "pull", q)
	changes := p["changes"].([]change)
	if len(changes) != 3 || changes[0].Action != "modify" || changes[1].Action != "delete" || changes[2].Action != "add" {
		t.Fatal(changes)
	}
	q.Preview = p["preview_id"].(string)
	files := x.call(t, "pull", q)["files"].(map[string][]byte)
	if len(files) != 2 || string(files["a"]) != "remote" {
		t.Fatal(files)
	}
	q.Paths = []string{"b"}
	x.reject(t, "pull", q)
	q.Paths = nil
	q.Manifest = append(q.Manifest, file("local", "changed"))
	x.reject(t, "pull", q)
	q.Manifest = q.Manifest[:2]
	x.put(t, "a", "changed")
	x.reject(t, "pull", q)
	q.Preview = ""
	listEquals(t, x.call(t, "plan", q), "preserved", "a", "b", "extra")
}

func TestUnsafePathsAndExpectedHash(t *testing.T) {
	x := testEnv(t)
	x.put(t, "report.txt", "ok")
	dest := filepath.Join(t.TempDir(), "outside")
	must(t, os.WriteFile(dest, []byte("private"), 0600))
	must(t, os.Symlink(dest, filepath.Join(x.root, "link")))
	must(t, os.Symlink(".", filepath.Join(x.root, "alias")))
	must(t, os.Link(dest, filepath.Join(x.root, "hard")))
	for _, p := range []string{"link", "hard", "alias/report.txt", "../outside", ".git/config", "a//b", "/etc/passwd", ".env", ".ssh/id_rsa", "app.key", "a/../report.txt"} {
		for _, method := range []string{"GET", "PUT"} {
			if _, e := File(x.root, method, url.Values{"path": {p}}, []byte("oops")); e == nil {
				t.Fatalf("unexpected %s %q", method, p)
			}
		}
	}
	old, e := os.ReadFile(dest)
	must(t, e)
	if string(old) != "private" {
		t.Fatal("outside file modified")
	}
	q := url.Values{"path": {"report.txt"}, "expected_hash": {"bad"}}
	_, e = File(x.root, "PUT", q, []byte("bad"))
	if Status(e) != 409 || x.get(t, "report.txt") != "ok" {
		t.Fatal("did not protect remote edit")
	}
	q.Set("expected_hash", hash([]byte("ok")))
	_, e = File(x.root, "PUT", q, []byte("good"))
	must(t, e)
}
func TestArtifactStatus(t *testing.T) {
	x := testEnv(t)
	x.put(t, "reports/old.xml", "old")
	must(t, os.WriteFile(filepath.Join(x.root, "reports", ".env"), []byte("secret"), 0600))
	selected := []string{"reports"}
	before, e := Before(x.root, selected)
	must(t, e)
	files, s, e := Collect(x.root, selected, before)
	must(t, e)
	if s != "stale" || len(files) > 0 {
		t.Fatal(s, files)
	}
	x.put(t, "reports/new.xml", "new")
	files, s, e = Collect(x.root, selected, before)
	must(t, e)
	if s != "partial" || len(files) != 1 || string(files["reports/new.xml"]) != "new" {
		t.Fatal(s, files)
	}
	x.put(t, "reports/old.xml", "renewed")
	files, s, e = Collect(x.root, selected, before)
	must(t, e)
	if s != "saved" || len(files) != 2 {
		t.Fatal(s, files)
	}
	_, s, e = Collect(x.root, []string{"missing.xml"}, before)
	must(t, e)
	if s != "missing" {
		t.Fatal(s)
	}
	must(t, os.Symlink("new.xml", filepath.Join(x.root, "reports", "bad.xml")))
	if _, s, e = Collect(x.root, selected, before); e == nil || s != "failed" {
		t.Fatal("accepted symlink")
	}
}

func TestRecoverJournal(t *testing.T) {
	for _, committed := range []bool{false, true} {
		t.Run(fmt.Sprint(committed), func(t *testing.T) {
			x := testEnv(t)
			x.put(t, "file", "before")
			r, e := os.OpenRoot(x.root)
			must(t, e)
			defer r.Close()
			m, e := os.OpenRoot(x.meta)
			must(t, e)
			defer m.Close()
			remote, e := scan(r, false)
			must(t, e)
			j := journal{Base: "base", Commit: nonce(), Originals: tree{}}
			changes := []change{{Path: "file"}, {Path: "new/dir/file"}}
			must(t, prepare(r, m, &j, changes, remote))
			x.put(t, "file", "after")
			x.put(t, "new/dir/file", "created")
			if committed {
				must(t, save(m, j.Base, baseline{j.Commit, tree{}}))
			}
			for range 2 {
				must(t, Recover(x.root, x.meta))
			}
			_, e = os.Stat(filepath.Join(x.root, "new"))
			if committed {
				if x.get(t, "file") != "after" || e != nil {
					t.Fatal("rolled back committed transaction")
				}
			} else if x.get(t, "file") != "before" || !os.IsNotExist(e) {
				t.Fatal("did not roll back uncommitted transaction")
			}
		})
	}
}

func TestManifestValidation(t *testing.T) {
	for _, entries := range [][]entry{{file("a", ""), file("a", "")}, {file("A", ""), file("a", "")}, {file("a", ""), file("a/b", "")}, {file("../x", "")}, {file("a", ""), file("a/b", ""), file("a/c", "")}} {
		if _, e := ManifestHash(args(t, entries)); e == nil {
			t.Fatal(entries)
		}
	}
	m := []entry{file("z", "aa"), file("a", "bb")}
	h, e := ManifestHash(args(t, m))
	must(t, e)
	// The runtime and all clients must agree with pre-rename v1 checkpoints.
	const v1 = "f2fde41dd669a79d3d1f90af4a660b790785573ef26206ba710ab6f67edeb446"
	if h != v1 {
		t.Errorf("v1 manifest digest changed: %s", h)
	}
	x := testEnv(t)
	x.put(t, "z", "aa")
	x.put(t, "a", "bb")
	actual, e := InputHash(x.root)
	must(t, e)
	if actual != v1 {
		t.Errorf("v1 workspace digest changed: %s", actual)
	}
	slices.Reverse(m)
	h2, e := ManifestHash(args(t, m))
	must(t, e)
	if h != h2 {
		t.Fatal("digest depends on manifest order")
	}
}

func TestIncremental10000(t *testing.T) {
	if testing.Short() {
		t.Skip("10,000-file acceptance measurement")
	}
	x := testEnv(t)
	q := request{Client: "bench"}
	for i := range 10000 {
		p := fmt.Sprintf("f%05d", i)
		q.Manifest = append(q.Manifest, file(p, "before"))
		must(t, os.WriteFile(filepath.Join(x.root, p), []byte("before"), 0644))
	}
	for _, step := range []struct {
		name     string
		expected int
	}{{"agreement", 0}, {"content", 5}, {"mode", 0}} {
		files := map[string][]byte{}
		switch step.name {
		case "content":
			q.Manifest[0] = file("f00000", "after")
			files["f00000"] = []byte("after")
		case "mode":
			q.Manifest[0].Mode = 0755
		}
		start := time.Now()
		p := x.call(t, "plan", q)
		listEquals(t, p, "conflicts")
		if len(p["needed"].([]string)) != len(files) {
			t.Fatal("unexpected staged entries")
		}
		done := x.call(t, "apply", request{Sync: p["sync_id"].(string), Files: files})
		t.Logf("%s: files=10000, file payload=%d B, plan + apply=%s", step.name, done["bytes"], time.Since(start))
		if done["bytes"] != step.expected || done["input_hash"] != p["manifest_hash"] {
			t.Fatal("mismatched realized digest or bytes")
		}
	}
	st, e := os.Stat(filepath.Join(x.root, "f00000"))
	must(t, e)
	if st.Mode().Perm() != 0755 || x.get(t, "f00000") != "after" {
		t.Fatal("wrong final file mode/content")
	}
}

func TestSyncOwnerAndExpiry(t *testing.T) {
	x := testEnv(t)
	q := request{Manifest: []entry{file("a", "x")}}
	planResult, e := SyncAs(x.root, x.meta, "plan", args(t, q), "admin")
	must(t, e)
	id := planResult.(result)["sync_id"].(string)
	apply := args(t, request{Sync: id, Files: map[string][]byte{"a": []byte("x")}})
	if _, e = SyncAs(x.root, x.meta, "apply", apply, "runner"); Status(e) != 409 {
		t.Fatal("accepted another principal's plan", e)
	}
	m, e := os.OpenRoot(x.meta)
	must(t, e)
	defer m.Close()
	var p plan
	must(t, load(m, id, &p))
	p.Expires = time.Now().Add(-time.Second)
	must(t, save(m, id, p))
	if _, e = SyncAs(x.root, x.meta, "apply", apply, "admin"); Status(e) != 409 {
		t.Fatal("accepted expired plan", e)
	}
	if _, e = SyncAs(x.root, x.meta, "plan", []byte(`{"Run_Id":"different","manifest":[]}`), "admin"); e == nil {
		t.Fatal("accepted alias for controller field")
	}
}

func TestExactCannotIgnoreExcludedFiles(t *testing.T) {
	x := testEnv(t)
	must(t, os.WriteFile(filepath.Join(x.root, ".env"), []byte("synthetic"), 0600))
	x.reject(t, "plan", request{Exact: true})
}

func TestArtifactIgnoresUnrelatedLinks(t *testing.T) {
	x := testEnv(t)
	must(t, os.Symlink("/unrelated", filepath.Join(x.root, "unused")))
	patterns := []string{"reports"}
	before, e := Before(x.root, patterns)
	must(t, e)
	x.put(t, "reports/new", "new")
	files, status, e := Collect(x.root, patterns, before)
	must(t, e)
	if status != "saved" || string(files["reports/new"]) != "new" {
		t.Fatal(files, status)
	}
}
