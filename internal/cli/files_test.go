package cli

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if e := os.WriteFile(path, []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestScanUntrusted(t *testing.T) {
	t.Chdir(t.TempDir())
	if e := os.Mkdir(".git", 0700); e != nil {
		t.Fatal(e)
	}
	write(t, ".git/config", "[core]\n fsmonitor = ./should-never-run")
	write(t, ".gitignore", "*.tmp\n")
	write(t, ".boxmyagentignore", "skip\n")
	for _, p := range []string{"x.tmp", "skip", ".env.dev", "id_ed25519", "token.key", "code"} {
		write(t, p, "hello")
	}
	tree, err := scan(nil)
	if err != nil || len(tree.Manifest) != 3 || tree.index()["code"].Hash != hash([]byte("hello")) {
		t.Fatal(tree, err)
	}
	if err := os.Symlink("/etc/passwd", "outside"); err != nil {
		t.Fatal(err)
	}
	if _, e := scan(nil); e == nil {
		t.Fatal("allowed link")
	}
}

func TestRenameCheckoutExclusions(t *testing.T) {
	checkout(t)
	for _, dir := range []string{".agentsbx", ".boxmyagent", "src/.AGENTSBX", "src/.BoxMyAgent", "src/.agentsbx-stage-tmp"} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		write(t, dir+"/private", "synthetic")
	}
	write(t, ".agentsbxignore", "private-old\n")
	write(t, ".boxmyagentignore", "private-new\n!private-old\n")
	write(t, "src/.agentsbxignore", "hidden-old\n")
	write(t, "src/.boxmyagentignore", "hidden-new\n")
	for _, p := range []string{"private-old", "private-new", ".agentsbx-stage-stale", ".BoxMyAgent-stage-stale", "src/hidden-old", "src/hidden-new", "hidden-old", "src/code"} {
		write(t, p, "synthetic")
	}
	tree, err := scan(nil)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{"src/code": true, "hidden-old": true, ".agentsbxignore": true, ".boxmyagentignore": true, "src/.agentsbxignore": true, "src/.boxmyagentignore": true}
	for _, item := range tree.Manifest {
		if !allowed[item.Path] {
			t.Errorf("private path in upload manifest: %s", item.Path)
		}
	}
	for _, p := range []string{"src/code", "hidden-old"} {
		if _, ok := tree.index()[p]; !ok {
			t.Errorf("overbroad exclusion: %s", p)
		}
	}
}

func TestRenameProfileExclusionsOnly(t *testing.T) {
	checkout(t)
	dir, err := configDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(filepath.Dir(dir), "agentsbx")
	for _, p := range []string{dir, legacy} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	write(t, "agentsbx.toml", "version=1\nnetwork='public'\n[sync]\nexclude=['old-checkout']\ndelete=true\n")
	write(t, filepath.Join(legacy, "profile.toml"), "version=1\nnetwork='public'\n[sync]\nexclude=['old-global']\n")
	write(t, "boxmyagent.toml", "version=1\n[sync]\nexclude=['new-checkout']\n")
	write(t, filepath.Join(dir, "profile.toml"), "version=1\n[sync]\nexclude=['new-global']\n")
	private := []string{"old-checkout", "new-checkout", "old-global", "new-global"}
	for _, p := range private {
		write(t, p, "synthetic")
	}
	o := options{cmd: "run"}
	if err := o.configure(); err != nil {
		t.Fatal(err)
	}
	if o.network != "none" || o.del {
		t.Fatal("legacy privileges carried into the new client")
	}
	tree, err := scan(o.cfg.Sync.Exclude)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range private {
		if _, ok := tree.index()[p]; ok {
			t.Errorf("profile exclusion lost: %s", p)
		}
	}
	if _, ok := tree.index()["agentsbx.toml"]; ok {
		t.Fatal("retired local profile was sent with the checkout")
	}
}

func TestRenameUnreadableLegacyRules(t *testing.T) {
	checkout(t)
	write(t, "agentsbx.toml", "[sync]\nexclude = true\n")
	if err := (&options{cmd: "sync-plan"}).configure(); err == nil {
		t.Fatal("ignored invalid legacy exclusions")
	}
	write(t, ".gitignore", ".agentsbxignore\n")
	if err := os.Symlink(".gitignore", ".agentsbxignore"); err != nil {
		t.Fatal(err)
	}
	if _, err := scan(nil); err == nil {
		t.Fatal("followed or ignored a linked exclusion file")
	}
}

func TestRenamePrivateSourceRoot(t *testing.T) {
	for _, name := range []string{".agentsbx", ".boxmyagent", ".agentsbx-stage-copy", ".boxmyagent-stage-copy", "old-config"} {
		t.Run(name, func(t *testing.T) {
			checkout(t)
			source := filepath.Join(name, "private")
			if name == "old-config" {
				dir, err := configDir()
				if err != nil {
					t.Fatal(err)
				}
				source = filepath.Join(filepath.Dir(dir), "agentsbx", "state")
			}
			if err := os.MkdirAll(source, 0700); err != nil {
				t.Fatal(err)
			}
			o := options{cmd: "sync-plan", source: source}
			if err := o.configure(); err == nil {
				t.Fatal("accepted a private directory as the checkout")
			}
		})
	}
}

func TestRenameControlVariablesStayLocal(t *testing.T) {
	for _, name := range []string{"BOXMYAGENT_SESSION_ID", "AGENTSBX_SESSION_ID", "agentsbx_url"} {
		t.Setenv(name, "synthetic")
		if _, err := environment([]string{name}); err == nil {
			t.Errorf("forwarded %s", name)
		}
	}
}

func TestInstallRollback(t *testing.T) {
	t.Chdir(t.TempDir())
	write(t, "a", "original")
	write(t, "z", "do not replace")
	tree, _ := scan(nil)
	root, e := os.OpenRoot(".")
	if e != nil {
		t.Fatal(e)
	}
	defer root.Close()
	b := []byte("next")
	changes := []update{{"a", "modify", 0644, hash(b), b}, {"z", "add", 0644, hash(b), b}}
	before := tree.index()
	delete(before, "z")
	if install(root, changes, before) == nil {
		t.Fatal("overwrote unexpected local file")
	}
	for p, want := range map[string]string{"a": "original", "z": "do not replace"} {
		data, e := os.ReadFile(p)
		if e != nil || string(data) != want {
			t.Fatal(p, e, string(data))
		}
	}
}

func TestRejectLinkedInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	seed := t.TempDir() + "/outside"
	write(t, seed, "sensitive")
	if e := os.Link(seed, "inside"); e != nil {
		t.Fatal(e)
	}
	if _, e := scan(nil); e == nil {
		t.Fatal("accepted hardlinked file")
	}
}

func TestRejectUnapprovedPull(t *testing.T) {
	checkout(t)
	write(t, "a", "approved")
	c := &client{ctx: t.Context(), json: true, state: t.TempDir(), http: http.DefaultClient}
	compromised := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m object
		if e := json.NewDecoder(r.Body).Decode(&m); e != nil {
			t.Error(e)
		}
		path := "a"
		if m["preview_id"] != nil {
			path = "b"
		}
		_ = json.NewEncoder(w).Encode(object{"preview_id": "p", "files": map[string][]byte{path: []byte("edited")}, "changes": []update{{Path: path, Action: "add", Mode: 0644, Hash: hash([]byte("edited"))}}})
	}))
	defer compromised.Close()
	c.base = compromised.URL
	box := object{"id": "sb_x", "generation": 1}
	if _, e := c.pull(box, []string{"a"}, "", nil); e != nil {
		t.Fatal(e)
	}
	if _, e := c.pull(box, nil, "p", nil); e == nil {
		t.Fatal("unreviewed changes accepted")
	}
	if _, e := os.Stat("b"); !os.IsNotExist(e) {
		t.Fatal("published unreviewed file")
	}
}
