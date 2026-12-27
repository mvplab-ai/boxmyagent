// Package inference translates an authorized conversation into exactly one
// bounded, nonstreaming request. A model can propose tools but cannot run them.
package inference

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxBytes  = 1 << 20
	maxCalls  = 8
	maxTokens = 32768
)

var (
	ErrInvalidRequest  = errors.New("invalid model input or tool grant")
	ErrInvalidResponse = errors.New("invalid model decision")
	ErrUnavailable     = errors.New("inference unavailable")
	ErrLimit           = errors.New("inference limit reached")
	modelName          = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.:/-]{0,191}$`)
)

// Only the operator supplies Config. Endpoint is the full URL, never a
// model-supplied base URL or a prefix to which paths will be appended.
type Config struct {
	Provider string `json:"provider"`
	Endpoint string `json:"endpoint"`
	APIKey   string `json:"-"`
}
type Client struct {
	cfg   Config
	http  *http.Client
	local bool
}
type Call struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
type Message struct {
	Role       string `json:"role"`
	Content    string `json:"content"`
	ToolCallID string `json:"tool_call_id,omitempty"`
	Calls      []Call `json:"calls,omitempty"`
}
type Request struct {
	Model     string    `json:"model"`
	System    string    `json:"system"`
	Tools     []string  `json:"tools"`
	Messages  []Message `json:"messages"`
	MaxTokens int       `json:"max_tokens"`
}
type Response struct {
	Content      string `json:"content"`
	Calls        []Call `json:"calls,omitempty"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
}

func New(cfg Config) (*Client, error) {
	u, e := url.Parse(cfg.Endpoint)
	if e != nil || u.User != nil || u.Hostname() == "" || u.Opaque != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(cfg.Endpoint, "#\\") {
		return nil, ErrInvalidRequest
	}
	// Never use an ambient HTTP proxy with model input or authentication.
	local := net.ParseIP(u.Hostname()).IsLoopback()
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, ErrInvalidRequest
	}
	if !(cfg.Provider == "openai" && strings.HasSuffix(u.Path, "/chat/completions") || cfg.Provider == "anthropic" && strings.HasSuffix(u.Path, "/messages")) {
		return nil, ErrInvalidRequest
	}
	if len(cfg.APIKey) > 4096 || strings.IndexFunc(cfg.APIKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, ErrInvalidRequest
	}
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout: 10 * time.Second, MaxResponseHeaderBytes: 32 << 10,
		DisableCompression: true, DisableKeepAlives: true,
	}
	return &Client{cfg: cfg, local: local, http: &http.Client{Transport: transport, Timeout: 120 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func validate(r Request) error {
	lower := strings.ToLower(r.Model)
	if !modelName.MatchString(r.Model) || strings.Contains(lower, ":cloud") || strings.Contains(lower, "-cloud") || !utf8.ValidString(r.System) || ValidateTools(r.Tools) != nil || len(r.Messages) == 0 || r.Messages[0].Role != "user" {
		return ErrInvalidRequest
	}
	if r.MaxTokens < 1 || r.MaxTokens > maxTokens || len(r.Messages) > 1024 || len(r.System) > maxBytes {
		return ErrLimit
	}
	total := len(r.System)
	pending := map[string]bool{}
	for _, m := range r.Messages {
		if !utf8.ValidString(m.Content) || len(m.Calls) > maxCalls || m.Role != "tool" && m.ToolCallID != "" || m.Role != "assistant" && len(m.Calls) > 0 {
			return ErrInvalidRequest
		}
		total += len(m.Content)
		if len(pending) > 0 && m.Role != "tool" {
			return ErrInvalidRequest
		}
		switch m.Role {
		case "user":
			if m.Content == "" {
				return ErrInvalidRequest
			}
		case "assistant":
			if m.Content == "" && len(m.Calls) == 0 {
				return ErrInvalidRequest
			}
			for _, call := range m.Calls {
				if ValidateCall(call, r.Tools) != nil || pending[call.ID] {
					return ErrInvalidRequest
				}
				pending[call.ID] = true
				total += len(call.Arguments)
			}
		case "tool":
			if !pending[m.ToolCallID] {
				return ErrInvalidRequest
			}
			delete(pending, m.ToolCallID)
		default:
			return ErrInvalidRequest
		}
		if total > maxBytes {
			return ErrLimit
		}
	}
	if len(pending) > 0 {
		return ErrInvalidRequest
	}
	return nil
}

func (c *Client) Complete(ctx context.Context, r Request) (Response, error) {
	var zero Response
	if e := validate(r); e != nil {
		return zero, e
	}
	var wire object
	if c.cfg.Provider == "openai" {
		wire = chatRequest(r, c.local)
	} else {
		wire = messagesRequest(r)
	}
	payload, e := json.Marshal(wire)
	if e != nil {
		return zero, ErrInvalidRequest
	}
	if len(payload) > maxBytes {
		return zero, ErrLimit
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint, bytes.NewReader(payload))
	if e != nil {
		return zero, ErrInvalidRequest
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.cfg.Provider == "anthropic" {
		req.Header.Set("anthropic-version", "2023-06-01")
		if c.cfg.APIKey != "" {
			req.Header.Set("x-api-key", c.cfg.APIKey)
		}
	} else if c.cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.cfg.APIKey)
	}
	res, e := c.http.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}
		return zero, ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return zero, ErrUnavailable
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if e != nil {
		return zero, ErrUnavailable
	}
	if len(b) > maxBytes {
		return zero, ErrLimit
	}
	if !uniqueJSON(b) {
		return zero, ErrInvalidResponse
	}
	var out Response
	if c.cfg.Provider == "openai" {
		out, e = parseChat(b)
	} else {
		out, e = parseMessages(b)
	}
	if e != nil {
		return zero, e
	}
	if out.InputTokens < 0 || out.InputTokens > 1<<24 || out.OutputTokens < 0 {
		return zero, ErrInvalidResponse
	}
	if out.OutputTokens > r.MaxTokens || len(out.Calls) > maxCalls {
		return zero, ErrLimit
	}
	// Vendors may include separate thinking fields. Parse only user-visible
	// text. Reject inline thinking tags rather than recording private traces.
	visible := strings.ToLower(out.Content)
	if strings.TrimSpace(out.Content) == "" && len(out.Calls) == 0 || strings.ContainsRune(visible, 0) || strings.Contains(visible, "<think>") || strings.Contains(visible, "</think>") {
		return zero, ErrInvalidResponse
	}
	ids := map[string]bool{}
	for _, call := range out.Calls {
		if ids[call.ID] || ValidateCall(call, r.Tools) != nil {
			return zero, ErrInvalidResponse
		}
		ids[call.ID] = true
	}
	// Refuse even a successful response echoing the controller credential.
	if c.cfg.APIKey != "" && containsSecret(out, c.cfg.APIKey) {
		return zero, ErrInvalidResponse
	}
	return out, nil
}

func containsSecret(out Response, key string) bool {
	if strings.Contains(out.Content, key) {
		return true
	}
	for _, call := range out.Calls {
		if strings.Contains(call.ID, key) || strings.Contains(call.Name, key) {
			return true
		}
		d := json.NewDecoder(bytes.NewReader(call.Arguments))
		for {
			token, err := d.Token()
			if err != nil {
				break
			}
			if s, ok := token.(string); ok && strings.Contains(s, key) {
				return true
			}
		}
	}
	return false
}
