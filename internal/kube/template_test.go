package kube

import (
	rt "boxmyagent/internal/runtime"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample() (Project, rt.Spec) {
	image := "registry.invalid/guest@sha256:" + strings.Repeat("a", 64)
	return Project{Namespace: "boxmyagent-demo", RuntimeClass: "boxmyagent-isolated", StorageClass: "csi-rwop", Images: []string{image}}, rt.Spec{ID: "sb_offline", Project: "demo", Instance: "inst_first", Generation: 1, Image: image, CPU: 1, MemoryMB: 1024, DiskMB: 1024, Backend: "kubernetes"}
}
func sampleBinding(pr Project, s rt.Spec) *binding {
	return &binding{Namespace: pr.Namespace, Name: "boxmyagent-" + digest(s.Project + "\x00" + s.ID)[:40], Generation: s.Generation, Instance: s.Instance, Owner: strings.Repeat("d", 64), ClaimOwner: strings.Repeat("e", 64)}
}

// TestRenderTemplates emits the exact pre-admission requests for the
// independent Helm policy dry-run suite. It never contacts an API server.
func TestRenderTemplates(t *testing.T) {
	dir := os.Getenv("BOXMYAGENT_KUBE_TEMPLATE_OUT")
	if dir == "" {
		t.Skip("optional dry-run manifest export")
	}
	files, e := os.ReadDir(dir)
	if e != nil || len(files) != 0 {
		t.Fatal("use a fresh empty output directory")
	}
	pr, s := sample()
	if ref := os.Getenv("BOXMYAGENT_KUBE_TEMPLATE_IMAGE"); ref != "" {
		if !imageRef.MatchString(ref) {
			t.Fatal("expected pinned digest")
		}
		s.Image = ref
	}
	b := sampleBinding(pr, s)
	for _, item := range []struct{ kind, name string }{{pods, "pod.json"}, {claims, "pvc.json"}} {
		file, e := os.OpenFile(filepath.Join(dir, item.name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			t.Fatal(e)
		}
		e = json.NewEncoder(file).Encode(b.template(item.kind, pr, s))
		if ce := file.Close(); e != nil || ce != nil {
			t.Fatal(e, ce)
		}
	}
}
