// Package kube is the opt-in, offline Kubernetes sandbox provider. The
// controller retains the durable command and workspace metadata. No ambient
// kubeconfig, cluster admin token, kubectl helper or user URL is consulted.
package kube

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	errUnqualified = errors.New("Kubernetes project not qualified")
	errOwnership   = errors.New("Kubernetes object or instance ownership mismatch")
	errUnfenced    = errors.New("Kubernetes writer termination or volume detachment not proven")
	errUncertain   = errors.New("Kubernetes workspace requires verified recovery")
	errChannel     = errors.New("Kubernetes private guest channel unavailable")
	errPayload     = errors.New("Kubernetes response outside approved template")
	label          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,61}[A-Za-z0-9]$|^[A-Za-z0-9]$`)
	dns            = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)
	imageRef       = regexp.MustCompile(`^[a-z0-9][a-z0-9./:_-]+@sha256:[0-9a-f]{64}$`)
)

type Config struct {
	Server    string             `json:"server"`
	CAFile    string             `json:"ca_file"`
	TokenFile string             `json:"token_file"`
	FenceDir  string             `json:"fence_dir"`
	Projects  map[string]Project `json:"projects"`
}
type Project struct {
	TokenFile      string    `json:"token_file,omitempty"`
	Namespace      string    `json:"namespace"`
	RuntimeClass   string    `json:"runtime_class"`
	StorageClass   string    `json:"storage_class"`
	Images         []string  `json:"images"`
	QualifiedUntil time.Time `json:"qualified_until"`
	Evidence       string    `json:"evidence"`
	Isolation      bool      `json:"isolation"`
	Admission      bool      `json:"admission"`
	Attach         bool      `json:"private_attach"`
	NetworkPolicy  bool      `json:"network_policy"`
	Firewall       bool      `json:"node_firewall"`
	RWOP           bool      `json:"rwop"`
	Delete         bool      `json:"reclaim_delete"`
}
type Provider struct {
	cfg     Config
	tls     *tls.Config
	client  *http.Client
	cluster string
}

func digest(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }

func readPrivate(path string) ([]byte, error) {
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1<<20 {
		return nil, errors.New("expected private regular Kubernetes configuration file")
	}
	return os.ReadFile(path)
}
func jsonFile(path string, dst any) error {
	raw, e := readPrivate(path)
	if e != nil {
		return e
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		return errors.New("invalid Kubernetes configuration or state")
	}
	return nil
}

// Load requires an authenticated HTTPS origin and an explicit review record
// for every enabled project. A zero or expired qualification never enables work.
func Load(path string) (*Provider, error) {
	var c Config
	if err := jsonFile(path, &c); err != nil {
		return nil, err
	}
	u, err := url.Parse(c.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" && u.Path != "/" || len(c.Projects) == 0 {
		return nil, errUnqualified
	}
	c.Server = strings.TrimSuffix(c.Server, "/")
	for _, v := range []string{c.CAFile, c.FenceDir} {
		if !filepath.IsAbs(v) {
			return nil, errUnqualified
		}
	}
	ca, err := os.ReadFile(c.CAFile)
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(ca) {
		return nil, errors.New("invalid Kubernetes API CA")
	}
	if d, e := os.Lstat(c.FenceDir); e != nil || !d.IsDir() || d.Mode().Perm()&0077 != 0 {
		return nil, errors.New("private infrastructure proof directory required")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	p := &Provider{cfg: c, tls: cfg, cluster: digest(c.Server + "\x00" + string(ca)), client: &http.Client{Transport: &http.Transport{TLSClientConfig: cfg, DisableCompression: true, MaxIdleConnsPerHost: 4, IdleConnTimeout: 30 * time.Second}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	seen := map[string]bool{}
	credentials := map[string]bool{}
	for id, v := range c.Projects {
		if !label.MatchString(id) || seen[v.Namespace] || !dns.MatchString(v.Namespace) || !dns.MatchString(v.RuntimeClass) || !dns.MatchString(v.StorageClass) || len(v.Images) == 0 {
			return nil, errUnqualified
		}
		seen[v.Namespace] = true
		if len(c.Projects) == 1 && v.TokenFile == "" {
			v.TokenFile = c.TokenFile
		}
		if !filepath.IsAbs(v.TokenFile) {
			return nil, errUnqualified
		}
		token, e := v.token()
		if e != nil {
			return nil, e
		}
		fingerprint := digest(token)
		if credentials[fingerprint] {
			return nil, errors.New("Kubernetes projects require independent provider identities")
		}
		credentials[fingerprint] = true
		p.cfg.Projects[id] = v
		for _, image := range v.Images {
			if !imageRef.MatchString(image) {
				return nil, errUnqualified
			}
		}
	}

	return p, nil
}
func (v Project) token() (string, error) {
	b, e := readPrivate(v.TokenFile)
	s := strings.TrimSpace(string(b))
	if e != nil || s == "" || strings.ContainsAny(s, " \r\n\t") {
		return "", errors.New("invalid Kubernetes provider token file")
	}
	return s, nil
}
func (p *Provider) qualified(project, image string) error {
	v, ok := p.cfg.Projects[project]
	if !ok || !v.QualifiedUntil.After(time.Now()) || !label.MatchString(v.Evidence) || !v.Isolation || !v.Admission || !v.Attach || !v.NetworkPolicy || !v.Firewall || !v.RWOP || !v.Delete || !slices.Contains(v.Images, image) {
		return errUnqualified
	}
	_, e := v.token()
	return e
}

// CheckProject checks the reviewed profile and performs bounded, read-only
// namespace probes. Avoid advertising a dead API or a revoked credential.
func (p *Provider) CheckProject(project, image string) error {
	if err := p.qualified(project, image); err != nil {
		return err
	}
	v := p.cfg.Projects[project]
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	for _, kind := range []string{pods, claims} {
		var list struct {
			Kind  string
			Items []struct {
				Meta metadata `json:"metadata"`
			}
		}
		if _, err := p.api(ctx, v, "GET", "/api/v1/namespaces/"+v.Namespace+"/"+kind+"?limit=1", nil, &list); err != nil {
			return err
		}
		if kind == pods && list.Kind != "PodList" || kind == claims && list.Kind != "PersistentVolumeClaimList" || list.Items == nil {
			return errPayload
		}
		for _, vItem := range list.Items {
			if vItem.Meta.Namespace != v.Namespace {
				return errOwnership
			}
		}
	}
	return nil
}
func (p *Provider) Check(backend string) error {
	if backend == "kubernetes" {
		for id, v := range p.cfg.Projects {
			if p.qualified(id, v.Images[0]) == nil {
				return nil
			}
		}
	}
	return errUnqualified
}
func (p *Provider) api(ctx context.Context, v Project, method, path string, input any, out any) (int, error) {
	var body io.Reader
	if input != nil {
		b, e := json.Marshal(input)
		if e != nil {
			return 0, e
		}
		body = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, p.cfg.Server+path, body)
	if e != nil {
		return 0, e
	}
	token, e := v.token()
	if e != nil {
		return 0, e
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, e := p.client.Do(req)
	if e != nil {
		return 0, errors.New("Kubernetes API unavailable")
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return resp.StatusCode, fmt.Errorf("Kubernetes %s returned %d", method, resp.StatusCode)
	}
	if out != nil {
		const limit = 2 << 20
		raw, e := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if e != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
			return resp.StatusCode, errPayload
		}
	}
	return resp.StatusCode, nil
}
