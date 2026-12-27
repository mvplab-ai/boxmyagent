package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseWitness(t *testing.T) {
	var release releaseState
	calls := 0
	thaw := func() error { calls++; return nil }
	assertStatus := func(count int, digest string) {
		t.Helper()
		result := map[string]any{}
		release.status(result)
		raw, err := json.Marshal(result)
		if err != nil || result["releases"] != count || result["witness_sha256"] != digest || bytes.Contains(raw, []byte(`"abc"`)) {
			t.Fatal("invalid release acknowledgment")
		}
	}
	assertStatus(0, "")
	for _, invalid := range []string{"", "two words", strings.Repeat("x", 65)} {
		if release.apply(invalid, thaw) == nil {
			t.Fatal("accepted invalid witness")
		}
	}
	if release.apply("abc", func() error { return errors.New("thaw refused") }) == nil {
		t.Fatal("ignored failed thaw")
	}
	assertStatus(0, "")
	const digest = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	for range 2 {
		if err := release.apply("abc", thaw); err != nil {
			t.Fatal(err)
		}
		assertStatus(1, digest)
	}
	if release.apply("changed", thaw) == nil || calls != 1 {
		t.Fatal("changed witness or duplicate thaw")
	}
	assertStatus(1, digest)
}

func TestForeground(t *testing.T) {
	var out bytes.Buffer
	foreground(strings.NewReader("one\ntwo\n"), &out)
	dec := json.NewDecoder(&out)
	var a, b observation
	if dec.Decode(&a) != nil || dec.Decode(&b) != nil || a.Input != "one" || b.Input != "two" || a.Marker == "" || b.Marker != a.Marker || b.Count < a.Count {
		t.Fatalf("lost input or memory continuity: %+v %+v", a, b)
	}
}

func TestReceiptSamplesBeforeSend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "witness")
	before := pendingReceipt("op", "ram", path)
	if err := os.WriteFile(path, []byte("issued"), 0600); err != nil {
		t.Fatal(err)
	}
	after := pendingReceipt("op", "ram", path)
	if before != "op ram unreleased" || after != "op ram issued" {
		t.Fatal("an early worker may claim a later release")
	}
}
