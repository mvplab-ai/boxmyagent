// Package gateway provides a forward proxy bound to one sandbox instance.
// The listener must only be reachable through that instance's private channel.
package gateway

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

type Policy struct {
	Network       string           `json:"network"`
	AllowedHosts  []string         `json:"allowed_hosts"`
	HTTPHosts     []string         `json:"http_hosts"`
	HTTPExpiresAt *time.Time       `json:"http_expires_at"`
	PolicyVersion int              `json:"policy_version"`
	Grants        map[string]Grant `json:"grants,omitempty"`
}

// Route is an exact origin path, with no query component or globs.
type Grant struct {
	ID         string    `json:"id"`
	Host       string    `json:"host"`
	Route      string    `json:"route"`
	Method     string    `json:"method"`
	Header     string    `json:"header"`
	ExpiresAt  time.Time `json:"expires_at"`
	Generation int       `json:"generation"`
}

// Secret is for persistence. Clear Ciphertext before returning metadata.
type Secret struct {
	Name           string   `json:"name"`
	AllowedHosts   []string `json:"allowed_hosts"`
	AllowedHeaders []string `json:"allowed_headers"`
	Ciphertext     string   `json:"ciphertext,omitempty"`
}

func Offline() Policy {
	return Policy{Network: "none", AllowedHosts: []string{}, HTTPHosts: []string{}, PolicyVersion: 1, Grants: make(map[string]Grant)}
}

// SetNetwork invalidates all grants, even when the caller re-applies the
// same base policy. Callers must check authorization and idempotency first.
func (p *Policy) SetNetwork(network string, hosts []string) error {
	if network != "public" && network != "allowlist" && network != "none" {
		return errors.New("network must be none, public or allowlist")
	}
	if (network == "allowlist") != (len(hosts) > 0) {
		return errors.New("only allowlist requires allowed_hosts")
	}
	h, err := names(hosts)
	if err != nil {
		return err
	}
	version := p.PolicyVersion + 1
	*p = Offline()
	p.Network, p.AllowedHosts, p.PolicyVersion = network, h, version
	return nil
}

func (p *Policy) SetHTTP(hosts []string, version int) error {
	p.Expire()
	if p.PolicyVersion != version {
		return errors.New("stale policy_version")
	}
	if p.Network != "public" {
		return errors.New("HTTP requires public mode")
	}
	h, err := names(hosts)
	if err != nil {
		return err
	}
	p.HTTPHosts, p.HTTPExpiresAt = h, nil
	if len(h) > 0 {
		t := time.Now().UTC().Add(10 * time.Minute)
		p.HTTPExpiresAt = &t
	}
	p.PolicyVersion++
	return nil
}

// Expire advances the persistent policy on the next read or reconciliation.
// The data plane checks absolute deadlines independently of this method.
func (p *Policy) Expire() bool {
	now := time.Now()
	changed := false
	if p.HTTPExpiresAt != nil && !p.HTTPExpiresAt.After(now) {
		p.HTTPExpiresAt = nil
		p.HTTPHosts = []string{}
		changed = true
	}
	for k, g := range p.Grants {
		if !g.ExpiresAt.After(now) {
			delete(p.Grants, k)
			changed = true
		}
	}
	if changed {
		p.PolicyVersion++
	}
	return changed
}

func (p *Policy) Grant(name string, g Grant, s Secret, generation int) error {
	g.Host = strings.ToLower(g.Host)
	if strings.HasPrefix(g.Route, "https://") {
		u, err := url.Parse(g.Route)
		if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (g.Host != "" && !strings.EqualFold(g.Host, u.Host)) {
			return errors.New("invalid HTTPS grant URL")
		}
		g.Host, g.Route = strings.ToLower(u.Host), u.EscapedPath()
	}
	g.Header = http.CanonicalHeaderKey(g.Header)
	g.Generation = generation
	if !p.permitsGrant(name, g, s, generation) {
		return errors.New("grant requires an allowed exact HTTPS host, route, method, header and future expires_at")
	}
	var id [16]byte
	rand.Read(id[:])
	g.ID = "grant_" + hex.EncodeToString(id[:])
	if p.Grants == nil {
		p.Grants = make(map[string]Grant)
	}
	p.Grants[name] = g
	p.PolicyVersion++
	return nil
}

func (p *Policy) Revoke(name string) bool {
	if _, ok := p.Grants[name]; !ok {
		return false
	}
	delete(p.Grants, name)
	p.PolicyVersion++
	return true
}

func (p Policy) httpsAllowed(host string) bool {
	return validHost(host) && (p.Network == "public" || p.Network == "allowlist" && slices.Contains(p.AllowedHosts, host))
}

func (p Policy) httpAllowed(host string) bool {
	return validHost(host) && p.Network == "public" && p.HTTPExpiresAt != nil && p.HTTPExpiresAt.After(time.Now()) && slices.Contains(p.HTTPHosts, host)
}

func (p Policy) permitsGrant(name string, g Grant, s Secret, gen int) bool {
	return p.Network == "allowlist" && p.httpsAllowed(g.Host) && gen > 0 && gen == g.Generation &&
		s.Name == name && s.Ciphertext != "" && secretName.MatchString(name) &&
		slices.Contains(s.AllowedHosts, g.Host) && slices.Contains(s.AllowedHeaders, g.Header) &&
		validHeader(g.Header) && g.ExpiresAt.After(time.Now()) && validMethod(g.Method) &&
		routePattern.MatchString(g.Route) && path.Clean(g.Route) == g.Route && len(g.Route) <= 4096
}

var (
	hostPattern   = regexp.MustCompile("^[a-z0-9-]+$")
	secretName    = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")
	routePattern  = regexp.MustCompile("^/[A-Za-z0-9._~@/+-]*$")
	headerPattern = regexp.MustCompile("^X-[A-Za-z0-9-]{1,60}$")
)

func validMethod(m string) bool {
	switch m {
	case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE":
		return true
	}
	return false
}

func validHeader(h string) bool {
	// Never authorize credentials in a forwarding, framing or routing field.
	if h == "Authorization" {
		return true
	}
	return headerPattern.MatchString(h) && !strings.HasPrefix(h, "X-Forwarded") &&
		!strings.HasPrefix(h, "X-Http-") && h != "X-Original-Url" && h != "X-Rewrite-Url" && h != "X-Real-Ip"
}

func names(list []string) ([]string, error) {
	if len(list) > 256 {
		return nil, errors.New("too many destinations")
	}
	out := make([]string, 0, len(list))
	for _, name := range list {
		h := strings.ToLower(name)
		if !validHost(h) {
			return nil, errors.New("expected an exact public DNS name")
		}
		out = append(out, h)
	}
	sort.Strings(out)
	return slices.Compact(out), nil
}

func validHost(h string) bool {
	if len(h) > 253 || !strings.Contains(h, ".") {
		return false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return false
	}
	for _, label := range strings.Split(h, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' || !hostPattern.MatchString(label) {
			return false
		}
	}
	last := h[strings.LastIndexByte(h, '.')+1:]
	if last[0] < 'a' || last[0] > 'z' {
		return false
	}
	for _, s := range []string{".localhost", ".local", ".localdomain", ".internal", ".home.arpa", ".onion", ".invalid", ".test", ".arpa"} {
		if strings.HasSuffix(h, s) {
			return false
		}
	}
	return true
}

func aead(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("a 32-byte gateway encryption key is required")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(b)
}

// Bind both identity and destinations to the authenticated ciphertext.
func (s Secret) aad(project string) []byte {
	// The v1 prefix authenticates existing ciphertext across product renames.
	b, _ := json.Marshal([]any{"agentsbx/secret/v1", project, s.Name, s.AllowedHosts, s.AllowedHeaders})
	return b
}

// Seal validates the value as a complete HTTP header value before encryption.
func Seal(key []byte, project, name, value string, hosts, headers []string) (Secret, error) {
	var s Secret
	if project == "" || !secretName.MatchString(name) || len(hosts) == 0 || len(headers) == 0 || len(headers) > 32 {
		return s, errors.New("a project, valid name, allowed_hosts and allowed_headers are required")
	}
	if len(value) == 0 || len(value) > 8192 || strings.TrimSpace(value) != value || strings.Contains(value, "{{boxmyagent:") {
		return s, errors.New("invalid header value")
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 32 || value[i] > 126 {
			return s, errors.New("invalid header value")
		}
	}
	h, err := names(hosts)
	if err != nil {
		return s, err
	}
	fields := make([]string, 0, len(headers))
	for _, header := range headers {
		field := http.CanonicalHeaderKey(header)
		if !validHeader(field) {
			return s, errors.New("expected Authorization or an approved X- header")
		}
		fields = append(fields, field)
	}
	sort.Strings(fields)
	c, err := aead(key)
	if err != nil {
		return s, err
	}
	s = Secret{Name: name, AllowedHosts: h, AllowedHeaders: slices.Compact(fields)}
	s.Ciphertext = base64.StdEncoding.EncodeToString(c.Seal(nil, nil, []byte(value), s.aad(project)))
	return s, nil
}

func (s Secret) open(key []byte, project string) (string, error) {
	c, err := aead(key)
	if err != nil {
		return "", err
	}
	b, err := base64.StdEncoding.DecodeString(s.Ciphertext)
	if err != nil {
		return "", errors.New("credential unavailable")
	}
	plain, err := c.Open(nil, nil, b, s.aad(project))
	if err != nil {
		return "", errors.New("credential unavailable")
	}
	return string(plain), nil
}
