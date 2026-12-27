// Package mcp implements a remote-only MCP stdio adapter. The API checks
// the scoped project key on every request, including polls and retries.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type object map[string]any

type server struct {
	client               *http.Client
	base, token, session string
	ready, initialized   bool
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  struct {
		Version   string `json:"protocolVersion"`
		Name      string `json:"name"`
		Arguments object `json:"arguments"`
	} `json:"params"`
}

func Main(ctx context.Context, in io.Reader, out io.Writer) error {
	base := strings.TrimSuffix(strings.TrimRight(os.Getenv("BOXMYAGENT_URL"), "/"), "/v1")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery ||
		(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()))) {
		return errors.New("set BOXMYAGENT_URL to an HTTPS origin or loopback URL")
	}
	s := server{base: base + "/v1", token: os.Getenv("BOXMYAGENT_API_KEY"), session: os.Getenv("BOXMYAGENT_SESSION_ID"),
		client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if s.token == "" || s.session == "" {
		return errors.New("set BOXMYAGENT_SESSION_ID and a session-scoped BOXMYAGENT_API_KEY")
	}
	scan := bufio.NewScanner(in)
	scan.Buffer(nil, 2<<20)
	enc := json.NewEncoder(out)
	for scan.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		response := s.handle(ctx, scan.Bytes())
		if response != nil {
			if err := enc.Encode(response); err != nil {
				return err
			}
		}
	}
	return scan.Err()
}

func failure(id json.RawMessage, code int, msg string) object {
	return object{"jsonrpc": "2.0", "id": id, "error": object{"code": code, "message": msg}}
}

func (s *server) handle(ctx context.Context, line []byte) object {
	var r request
	if !json.Valid(line) {
		return failure(nil, -32700, "parse error")
	}
	if json.Unmarshal(line, &r) != nil || r.JSONRPC != "2.0" || r.Method == "" {
		return failure(nil, -32600, "invalid request")
	}
	if len(r.ID) == 0 {
		if r.Method == "notifications/initialized" && s.initialized {
			s.ready = true
		}
		return nil // Notifications, including malformed tool calls, must never have effects.
	}
	if r.ID[0] != '"' && !(r.ID[0] == '-' || (r.ID[0] >= '0' && r.ID[0] <= '9')) {
		return failure(nil, -32600, "invalid request ID")
	}
	ok := func(v object) object { return object{"jsonrpc": "2.0", "id": r.ID, "result": v} }
	switch r.Method {
	case "initialize":
		if s.initialized {
			return failure(r.ID, -32600, "already initialized")
		}
		version := r.Params.Version
		if !slices.Contains([]string{"2025-03-26", "2025-06-18", "2025-11-25"}, version) {
			version = "2025-11-25"
		}
		s.initialized = true
		return ok(object{"protocolVersion": version, "capabilities": object{"tools": object{}}, "serverInfo": object{"name": "boxmyagent", "version": "1.0.0"}})
	case "ping":
		return ok(object{})
	case "tools/list", "tools/call":
	default:
		return failure(r.ID, -32601, "method not found")
	}
	if !s.ready {
		return failure(r.ID, -32600, "initialize MCP first")
	}
	h, err := s.request(ctx, "", "", "GET", "/health", nil, 0)
	var grant struct {
		Principal string    `json:"principal_id"`
		Project   string    `json:"project"`
		Tools     []string  `json:"tools"`
		Scopes    []string  `json:"scopes"`
		Expires   time.Time `json:"expires_at"`
		Sandboxes []string  `json:"sandbox_ids"`
	}
	b, _ := json.Marshal(h)
	if err != nil || json.Unmarshal(b, &grant) != nil || grant.Principal == "" || grant.Project == "" || !grant.Expires.After(time.Now()) ||
		len(grant.Tools) == 0 || slices.Contains(grant.Scopes, "admin") || len(grant.Scopes) == 0 ||
		(len(grant.Sandboxes) == 0 && !slices.Contains(grant.Tools, "sandbox_create")) {
		return failure(r.ID, -32001, "requires an active, scoped session grant")
	}
	if r.Method == "tools/list" {
		tools := []object{}
		for _, t := range catalog {
			if t.allowed(grant.Tools, grant.Scopes) {
				tools = append(tools, t.schema())
			}
		}
		return ok(object{"tools": tools})
	}
	name, args := r.Params.Name, r.Params.Arguments
	index := slices.IndexFunc(catalog, func(t tool) bool { return t.name == name })
	if index < 0 || !catalog[index].allowed(grant.Tools, grant.Scopes) {
		return failure(r.ID, -32602, "unknown or unauthorized tool")
	}
	if !catalog[index].valid(args) {
		return failure(r.ID, -32602, "invalid tool arguments")
	}
	if id, _ := args["sandbox_id"].(string); id != "" && !slices.Contains(grant.Sandboxes, id) {
		return failure(r.ID, -32001, "target outside session grant")
	}
	identity, _ := json.Marshal([]any{grant.Project, grant.Principal, s.session, r.ID})
	key := fmt.Sprintf("mcp_%x", sha256.Sum256(identity))
	result, err := s.call(ctx, name, key, args, h)
	if err != nil {
		var api *apiError
		if errors.As(err, &api) {
			result = api.body
		} else {
			result = object{"error": object{"code": "adapter_error", "message": err.Error()}}
		}
		if result == nil {
			result = object{}
		}
		result["request_key"] = key
	}
	data, _ := json.Marshal(result)
	return ok(object{"isError": err != nil, "structuredContent": result, "content": []object{{"type": "text", "text": string(data)}}})
}

type apiError struct{ body object }

func (e *apiError) Error() string { return "API request failed" }

// request never accepts a model-provided URL, header, session ID or retry key.
func (s *server) request(ctx context.Context, tool, key, method, path string, body any, gen int) (object, error) {
	data, raw := body.([]byte)
	if body != nil && !raw {
		data, _ = json.Marshal(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.base+path, bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("invalid API request")
	}
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("X-Boxmyagent-Session", s.session)
	if tool != "" {
		req.Header.Set("X-Boxmyagent-Tool", tool)
	}
	if method != "GET" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != nil {
		if raw {
			req.Header.Set("Content-Type", "application/octet-stream")
		} else {
			req.Header.Set("Content-Type", "application/json")
		}
	}
	if gen > 0 {
		req.Header.Set("If-Match", fmt.Sprintf("\"%d\"", gen))
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, errors.New("API unreachable, verify state before retrying")
	}
	defer resp.Body.Close()
	max := 16 << 20
	if strings.Contains(path, "/output?") {
		max = 80 << 20
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(max+1)))
	if err != nil || len(b) > max {
		return nil, errors.New("unreadable or oversized API response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		var m object
		if json.Unmarshal(b, &m) == nil && m["error"] != nil {
			return nil, &apiError{m}
		}
		return nil, fmt.Errorf("API returned HTTP %d", resp.StatusCode)
	}
	if tool == "sandbox_read_file" && strings.Contains(path, "/files?") {
		if !utf8.Valid(b) {
			return nil, errors.New("expected a UTF-8 text file")
		}
		if len(b) > 256<<10 {
			return nil, errors.New("file exceeds 256 KiB tool limit")
		}
		return object{"content": string(b), "hash": fmt.Sprintf("%x", sha256.Sum256(b))}, nil
	}
	m := object{}
	if len(b) != 0 && (json.Unmarshal(b, &m) != nil || m == nil) {
		return nil, errors.New("invalid API response")
	}
	return m, nil
}
