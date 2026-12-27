package kube

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	rt "boxmyagent/internal/runtime"
)

func TestPrivateIdentityReadout(t *testing.T) {
	f := setup(t)
	config := f.p.cfg
	config.Server += "/"
	must(t, save(f.cfg, config))
	var err error
	f.p, err = Load(f.cfg)
	must(t, err)
	ca, err := os.ReadFile(config.CAFile)
	must(t, err)
	got, err := f.p.Binding(f.s.Project, f.s.Image)
	must(t, err)
	expected := map[string]any{"cluster": fmt.Sprintf("%x", sha256.Sum256(append([]byte(f.server.URL+"\x00"), ca...))), "namespace": f.pr.Namespace, "image": f.s.Image, "runtime_class": f.pr.RuntimeClass, "storage_class": f.pr.StorageClass}
	if !reflect.DeepEqual(got, expected) {
		t.Fatal("incorrect cluster identity or extra information")
	}
	for _, pair := range [][2]string{{"unapproved", f.s.Image}, {f.s.Project, "unapproved"}} {
		if row, e := f.p.Binding(pair[0], pair[1]); e == nil || row != nil {
			t.Fatal("unqualified binding")
		}
	}
	path := filepath.Join(filepath.Dir(f.s.Workspace), "kubernetes.json")
	if row, e := f.p.Resources(f.s); e == nil || row != nil {
		t.Fatal("reported absent resources")
	}
	if _, e := os.Stat(path); !os.IsNotExist(e) {
		t.Fatal("read created a journal")
	}
	f.start(t)
	before, e := os.ReadFile(path)
	must(t, e)
	must(t, f.p.with(f.s, func(*instance) error {
		v, e := f.p.Resources(f.s)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(v, map[string]any{"pod_uid": pods + "-uid-1", "claim_uid": claims + "-uid-1"}) {
			t.Fatal("unexpected resource readout")
		}
		return nil
	}))
	for _, change := range []func(*rt.Spec){
		func(s *rt.Spec) { s.Generation++ }, func(s *rt.Spec) { s.Instance = "inst_another" },
		func(s *rt.Spec) { s.ID = "sb_foreign" }, func(s *rt.Spec) { s.Project = "foreign" },
		func(s *rt.Spec) { s.Backend = "local" }, func(s *rt.Spec) { s.Image = "another" },
	} {
		spec := f.s
		change(&spec)
		if row, e := f.p.Resources(spec); e == nil || row != nil {
			t.Fatal("stale or foreign instance read")
		}
	}
	after, e := os.ReadFile(path)
	must(t, e)
	if !bytes.Equal(before, after) {
		t.Fatal("read mutated journal")
	}
	state := f.state(t)
	state.Phase = "fencing"
	must(t, save(path, state))
	if row, e := f.p.Resources(f.s); e == nil || row != nil {
		t.Fatal("retiring pod advertised as live")
	}
}
