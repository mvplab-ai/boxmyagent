package gateway

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

const fixtureHost = "downloads.example.org"
const synthetic = "Bearer synthetic-test-token"

func TestPolicyTransitions(t *testing.T) {
	p := Offline()
	hosts := []string{fixtureHost}
	if p.SetHTTP(hosts, p.PolicyVersion) == nil || p.httpsAllowed(fixtureHost) {
		t.Fatal("offline access")
	}
	if err := p.SetNetwork("public", nil); err != nil {
		t.Fatal(err)
	}
	if !p.httpsAllowed(fixtureHost) || p.httpAllowed(fixtureHost) {
		t.Fatal("public defaults")
	}
	for _, name := range []string{"*.example.org", "localhost", "127.0.0.1", "1.1.1.1", "x.invalid", "host.local", "bad:name.example.org"} {
		if p.SetHTTP([]string{name}, p.PolicyVersion) == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	v := p.PolicyVersion
	if err := p.SetHTTP(hosts, v); err != nil {
		t.Fatal(err)
	}
	end := *p.HTTPExpiresAt
	if d := time.Until(end); d > 10*time.Minute || d < 9*time.Minute || !p.httpAllowed(fixtureHost) {
		t.Fatal("invalid deadline")
	}
	if p.SetHTTP(hosts, v) == nil || *p.HTTPExpiresAt != end {
		t.Fatal("stale request extended access")
	}
	past := time.Now().Add(-time.Second)
	p.HTTPExpiresAt = &past
	if p.httpAllowed(fixtureHost) || !p.Expire() || p.PolicyVersion != v+2 || p.Expire() {
		t.Fatal("expiry")
	}
	if err := p.SetHTTP(hosts, p.PolicyVersion); err != nil {
		t.Fatal(err)
	}
	if err := p.SetNetwork("allowlist", hosts); err != nil {
		t.Fatal(err)
	}
	if p.HTTPExpiresAt != nil || len(p.HTTPHosts) != 0 || p.SetHTTP(hosts, p.PolicyVersion) == nil ||
		!p.httpsAllowed(fixtureHost) || p.httpsAllowed("other.example.org") {
		t.Fatal("allowlist leaked")
	}
}

func granted(t *testing.T) (Policy, []byte, map[string]Secret) {
	t.Helper()
	key := bytes.Repeat([]byte{0x23}, 32)
	hosts := []string{fixtureHost}
	s, err := Seal(key, "project", "pkg", synthetic, hosts, []string{"Authorization"})
	if err != nil {
		t.Fatal(err)
	}
	p := Offline()
	if err := p.SetNetwork("allowlist", hosts); err != nil {
		t.Fatal(err)
	}
	if err := p.Grant("pkg", Grant{Route: "https://" + fixtureHost + "/pkg", Method: "GET", Header: "Authorization", ExpiresAt: time.Now().Add(time.Hour)}, s, 7); err != nil {
		t.Fatal(err)
	}
	return p, key, map[string]Secret{"pkg": s}
}

func TestPersistedV1Secret(t *testing.T) {
	// Fixed ciphertext for the pre-rename fixture, independent of today's Seal.
	s := Secret{
		Name: "pkg", AllowedHosts: []string{"downloads.example.org"}, AllowedHeaders: []string{"Authorization"},
		Ciphertext: "AAECAwQFBgcICQoLlGDe7gGw97kQCtmv0AFwug/7T4ld93eELHwfCYswmWoxqR1ElyKTtwgegQ==",
	}
	value, err := s.open(bytes.Repeat([]byte{0x23}, 32), "project")
	if err != nil || value != synthetic {
		t.Fatal("cannot read a saved v1 secret")
	}
}

func TestCredentialBinding(t *testing.T) {
	p, key, secrets := granted(t)
	s := secrets["pkg"]
	encoded, err := json.Marshal(secrets)
	if err != nil || bytes.Contains(encoded, []byte(synthetic)) {
		t.Fatal("persistence exposed plaintext")
	}
	if _, err := s.open(key, "other"); err == nil {
		t.Fatal("wrong project")
	}
	s.AllowedHosts = []string{"other.example.org"}
	if _, err := s.open(key, "project"); err == nil {
		t.Fatal("changed destination")
	}
	if p.permitsGrant("pkg", p.Grants["pkg"], secrets["pkg"], 8) {
		t.Fatal("generation mismatch")
	}
	if !p.Revoke("pkg") || p.Revoke("pkg") {
		t.Fatal("revocation")
	}
}
