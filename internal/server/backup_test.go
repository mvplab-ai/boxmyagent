package server

import (
	"bytes"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"boxmyagent/internal/gateway"
)

func backupFixture(t *testing.T) (*Server, string, *box, *job) {
	t.Helper()
	s, token := freshServer(t)
	p := s.projects["one"]
	b := &box{ID: id("sb"), Backend: "local", Image: s.Image, Instance: id("inst"), Generation: 3, State: "running", Policy: gateway.Offline(), Disk: 1, Journal: []M{{"seq": 1}}}
	p.Boxes[b.ID] = b
	if err := os.MkdirAll(s.root(b), 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(s.root(b), "program")
	if err := os.WriteFile(file, []byte("checkpoint"), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.capture(p, b, true, "test"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("later write"), 0700); err != nil {
		t.Fatal(err)
	}
	b.Journal = append(b.Journal, M{"seq": 2})
	if err := b.Policy.SetNetwork("public", nil); err != nil {
		t.Fatal(err)
	}
	if err := b.Policy.SetHTTP([]string{"example.com"}, b.Policy.PolicyVersion); err != nil {
		t.Fatal(err)
	}
	p.Secrets["fixture"] = gateway.Secret{Name: "fixture", Ciphertext: "old-secret"}
	b.Grantors = map[string]string{"fixture": "old"}
	b.Policy.Grants["fixture"] = gateway.Grant{ID: "old", Generation: b.Generation}
	a := artifact{ID: id("art"), Size: 3, Hash: digest([]byte("xml")), Expires: now().Add(time.Hour)}
	if err := durableFile(s.dir(a.ID), []byte("xml")); err != nil {
		t.Fatal(err)
	}
	j := &job{ID: id("cmd"), Box: b.ID, Run: id("run"), Generation: b.Generation, State: "queued", Dispatch: "not_started", First: 1, Next: 1, Artifacts: []artifact{a}}
	b.Owner = j.ID
	p.Jobs[j.ID] = j
	p.Ops["op1"] = &operation{ID: "op1", Box: b.ID, State: "running"}
	if err := s.save(p); err != nil {
		t.Fatal(err)
	}
	if _, err := (&sink{s, p, j, "stdout"}).Write([]byte("text")); err != nil {
		t.Fatal(err)
	}
	return s, token, b, j
}

func TestPersistedV1BackupMAC(t *testing.T) {
	const saved = "a882e77260a64d4aa220258f452c2f58b77d9a095e95c80e6049d2723f76e4d5"
	mac := backupMAC(make([]byte, 32), []byte(`{"Version":1,"ID":"backup_test"}`))
	if hex.EncodeToString(mac) != saved {
		t.Fatal("v1 backup manifest signature changed")
	}
}

func TestBackupRestoreIsolated(t *testing.T) {
	s, token, b, j := backupFixture(t)
	dir := filepath.Join(t.TempDir(), "backup")
	if err := s.Backup(dir); err != nil {
		t.Fatal(err)
	}
	if _, e := os.Lstat(filepath.Join(dir, "controller.sqlite")); !os.IsNotExist(e) {
		t.Fatal("backup appears bootable")
	}
	if _, e := os.Lstat(filepath.Join(dir, "boxes")); !os.IsNotExist(e) {
		t.Fatal("live workspace included")
	}
	// Model an externally visible write and a revocation newer than the backup.
	receipt := filepath.Join(t.TempDir(), "receipt")
	if err := durableFile(receipt, []byte("one")); err != nil {
		t.Fatal(err)
	}
	for _, k := range s.projects["one"].Keys {
		k.Revoked = true
	}
	if err := s.save(s.projects["one"]); err != nil {
		t.Fatal(err)
	}
	cfg := s.Config
	cfg.Dir = filepath.Join(t.TempDir(), "fresh")
	if err := Restore(cfg, dir); err != nil {
		t.Fatal(err)
	}
	if err := Restore(cfg, dir); err == nil {
		t.Fatal("existing installation overwritten")
	}
	// An empty provider panics if recovery attempts a boot, fence, or dispatch.
	r, err := open(cfg, provider{})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for i := 0; i < 2; i++ {
		if err := r.Reconcile(); err != nil {
			t.Fatal(err)
		}
		r.tick()
	}
	p := r.projects["one"]
	x := p.Boxes[b.ID]
	if x.State != "stopped" || x.Instance != "" || x.Generation != b.Generation+1 || x.Owner != "" || x.Policy.Network != "none" || len(x.Policy.Grants)+len(x.Grantors)+len(p.Secrets)+len(x.Policy.HTTPHosts) != 0 {
		t.Fatalf("restore allowed live credentials or writer: %#v", x)
	}
	if x.Recovery["restore_epoch"] == nil || x.Recovery["journal_through_seq"] != float64(1) || x.Recovery["possible_data_loss"] != true || len(x.Journal) != 2 {
		t.Fatalf("missing checkpoint boundary: %v", x.Recovery)
	}
	v := p.Jobs[j.ID]
	if !v.done() || v.State != "interrupted" || v.Dispatch != "uncertain" || v.Outcome != "unknown" || v.view(false)["retry_safe"] != false || v.Next != 2 || p.Ops["op1"].State != "failed" {
		t.Fatalf("unsafe restored job: %+v", v)
	}
	for path, want := range map[string]string{receipt: "one", filepath.Join(r.root(x), "program"): "checkpoint", r.dir(v.Artifacts[0].ID): "xml", r.segment(v, 1): "text"} {
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("%s: %q %v", path, data, err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	if res.Code != 401 {
		t.Fatalf("old credential: %d", res.Code)
	}
	if _, err := r.Bootstrap("one"); err != nil {
		t.Fatal(err)
	}
	// The previous checkpoint was captured in the old epoch. A later
	// isolated backup must still be usable, with another fresh epoch.
	second := filepath.Join(t.TempDir(), "backup-again")
	if err := r.Backup(second); err != nil {
		t.Fatal(err)
	}
	cfg.Dir = filepath.Join(t.TempDir(), "another")
	if err := Restore(cfg, second); err != nil {
		t.Fatal(err)
	}
	again, err := open(cfg, provider{})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	latest := again.projects["one"].Boxes[b.ID]
	if latest.Generation != x.Generation+1 || latest.Recovery["restore_epoch"] == x.Recovery["restore_epoch"] || latest.Recovery["checkpoint_generation"] != float64(3) {
		t.Fatal("incorrect restore epoch or checkpoint boundary")
	}
}

func TestBackupRejectsDamage(t *testing.T) {
	s, _, b, j := backupFixture(t)
	for _, part := range []string{backupDB, backupIndex, b.Checkpoint + "/program", j.Artifacts[0].ID, filepath.Base(s.segment(j, 1))} {
		t.Run(part, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "backup")
			if err := s.Backup(dir); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, part)
			if part == b.Checkpoint+"/program" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, []byte("altered"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg := s.Config
			cfg.Dir = filepath.Join(t.TempDir(), "isolated")
			if err := Restore(cfg, dir); err == nil {
				t.Fatal("accepted damaged backup")
			}
			if _, e := os.Lstat(cfg.Dir); !os.IsNotExist(e) {
				t.Fatalf("partial restore published: %v", e)
			}
		})
	}
	dir := filepath.Join(t.TempDir(), "backup")
	if err := s.Backup(dir); err != nil {
		t.Fatal(err)
	}
	cfg := s.Config
	cfg.Dir = filepath.Join(t.TempDir(), "fresh")
	cfg.Master = bytes.Repeat([]byte{7}, 32)
	if err := Restore(cfg, dir); err == nil {
		t.Fatal("accepted wrong key")
	}
	if err := s.Backup(dir); err == nil {
		t.Fatal("replaced a backup")
	}
	if err := os.Remove(filepath.Join(s.dir(b.Checkpoint), "program")); err != nil {
		t.Fatal(err)
	}
	if err := s.Backup(cfg.Dir); err == nil {
		t.Fatal("published incomplete checkpoint")
	}
}
