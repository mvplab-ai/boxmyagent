package gpu

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const one = "GPU-11111111-1111-1111-1111-111111111111"
const two = "GPU-22222222-2222-2222-2222-222222222222"

func fixture() Evidence {
	return Evidence{Version: 1, TestedAt: time.Now().UTC(), Image: "sha256:" + strings.Repeat("a", 64), Host: Host{Architecture: "amd64", Kernel: "6.1", Engine: "28", DaemonID: "private", Runsc: "20261201", RunscHash: "hash", Toolkit: "fixture", ToolkitHash: "abc", HookHash: "def", Args: []string{"--nvproxy"}, Cards: []Card{{one, "Tesla T4", "580.1"}, {two, "NVIDIA H100", "580.1"}}}, CPUIsolated: true, Verified: []string{one, two}}
}
func TestExclusiveAllocation(t *testing.T) {
	pool := []string{two, one}
	ids, e := Allocate(1, pool, nil)
	if e != nil || !slices.Equal(ids, []string{one}) || pool[0] != two {
		t.Fatal("selection changed pool")
	}
	next, e := Allocate(1, pool, ids)
	if e != nil || !slices.Equal(next, []string{two}) {
		t.Fatal("reserved device selected")
	}
	if _, e = Allocate(2, pool, ids); !errors.Is(e, ErrCapacity) {
		t.Fatal("partial claim")
	}
	if v, e := Allocate(0, nil, nil); e != nil || len(v) != 0 {
		t.Fatal("CPU allocation should be empty")
	}
	for _, pool := range [][]string{{"all"}, {"0"}, {"GPU-1111"}, {"MIG-" + one}, {one, one}} {
		if _, e = Allocate(1, pool, nil); e == nil {
			t.Fatal("accepted malformed inventory")
		}
	}
	if _, e = Allocate(-1, nil, nil); e == nil {
		t.Fatal("negative device count")
	}
}
func TestHardwareQualification(t *testing.T) {
	proof := fixture()
	host := proof.Host
	active := proof.TestedAt.Add(24 * time.Hour)
	ids, e := proof.Check(host, proof.Image, active)
	if e != nil || !slices.Equal(ids, proof.Verified) {
		t.Fatal("matching proof failed")
	}
	for _, change := range []func(*Evidence){
		func(e *Evidence) { e.Version++ }, func(e *Evidence) { e.TestedAt = active.Add(time.Minute) }, func(e *Evidence) { e.TestedAt = active.Add(-8 * 24 * time.Hour) }, func(e *Evidence) { e.Image = "python:latest" }, func(e *Evidence) { e.CPUIsolated = false }, func(e *Evidence) { e.Host.Cards[0].Driver = "999.999" }, func(e *Evidence) { e.Host.Cards[0].UUID = two }, func(e *Evidence) { e.Host.ToolkitHash = "wrong" }, func(e *Evidence) { e.Host.RunscHash = "wrong" }, func(e *Evidence) { e.Host.Args = append(e.Host.Args, "--nvproxy-allow-unsupported-driver") }, func(e *Evidence) { e.Verified = []string{one} }, func(e *Evidence) { e.Verified = []string{one, one} },
	} {
		alternate := fixture()
		change(&alternate)
		if _, e := alternate.Check(host, proof.Image, active); e == nil {
			t.Fatal("invalidated qualification accepted")
		}
	}
}
func TestOperatorFile(t *testing.T) {
	p := fixture()
	d := t.TempDir()
	f := filepath.Join(d, "proof.json")
	raw, _ := json.Marshal(p)
	if e := os.WriteFile(f, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readEvidence(f); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(f, f+".link"); e != nil {
		t.Fatal(e)
	}
	if _, e := readEvidence(f + ".link"); e == nil {
		t.Fatal("symlink trusted")
	}
	if e := os.Chmod(f, 0644); e != nil {
		t.Fatal(e)
	}
	if _, e := readEvidence(f); e == nil {
		t.Fatal("public evidence trusted")
	}
	if e := os.Chmod(f, 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(f, append(raw, []byte("{}")...), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := readEvidence(f); e == nil {
		t.Fatal("trailing data accepted")
	}
}
func TestGateRequiresHostAndEvidence(t *testing.T) {
	p := fixture()
	ctx := context.Background()
	for _, backend := range []string{"local", "docker", "gvisor", "kubernetes", "firecracker"} {
		if Validate(ctx, "", p.Image, backend, []string{one}) == nil {
			t.Fatal("admitted without evidence")
		}
		if Validate(ctx, "", "", backend, nil) != nil {
			t.Fatal("CPU request failed")
		}
	}
	if _, e := Available(ctx, "relative", p.Image, "gvisor"); e == nil {
		t.Fatal("relative path")
	}
	if _, e := Available(ctx, "/private/proof", "untagged", "gvisor"); e == nil {
		t.Fatal("unreviewed image")
	}
}
func TestDriverRestrictions(t *testing.T) {
	if !supportedDriver("580.105.08", "580.105.08\n580.123.04") || supportedDriver("580.105", "580.105.08") {
		t.Fatal("expected strict version comparison")
	}
	if !validArgs([]string{"--nvproxy", "--platform=systrap"}) {
		t.Fatal("normal runtime denied")
	}
	for _, args := range [][]string{{}, {"--nvproxy=false"}, {"--nvproxy", "--nvproxy-driver-version=555.555.55"}, {"--nvproxy", "--nvproxy-allow-unsupported-driver"}, {"--nvproxy", "--nvproxy-allowed-driver-capabilities=all"}, {"--nvproxy", "--nvproxy-allowed-driver-capabilities=compute,video"}} {
		if validArgs(args) {
			t.Fatal("accepted widened or unknown runtime settings", args)
		}
	}
	cmd := Workload([]string{one})
	if !slices.Equal(cmd[:4], []string{"/usr/bin/python3", "-I", "-S", "-c"}) || cmd[5] != one || !strings.Contains(cmd[4], "cuLaunchKernel") {
		t.Fatal("invalid workload")
	}
}
