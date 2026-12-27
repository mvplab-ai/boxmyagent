package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const hello = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
`

func serve(t *testing.T, handler http.HandlerFunc, input string) []object {
	t.Helper()
	backend := httptest.NewServer(handler)
	defer backend.Close()
	t.Setenv("BOXMYAGENT_URL", backend.URL+"/v1")
	t.Setenv("BOXMYAGENT_API_KEY", "fixture-only")
	t.Setenv("BOXMYAGENT_SESSION_ID", "session-1")
	var out bytes.Buffer
	if err := Main(context.Background(), strings.NewReader(hello+input), &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "fixture-only") {
		t.Fatal("exposed bearer key")
	}
	var replies []object
	dec := json.NewDecoder(&out)
	for dec.More() {
		var m object
		if err := dec.Decode(&m); err != nil {
			t.Fatal(err)
		}
		replies = append(replies, m)
	}
	return replies[1:]
}

func health(w http.ResponseWriter, expiry time.Time, tools ...string) {
	json.NewEncoder(w).Encode(object{"principal_id": "k1", "project": "p", "tools": tools,
		"sandbox_ids": []string{"sb_a"}, "expires_at": expiry, "scopes": []string{"read", "exec", "export"}})
}

func TestGrantChecksAndGenerationFence(t *testing.T) {
	var mu sync.Mutex
	var posts []string
	var healthChecks int
	h := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer fixture-only" {
			t.Error("missing auth")
		}
		if r.URL.Path == "/v1/health" {
			healthChecks++
			expiry := time.Now().Add(time.Hour)
			if healthChecks >= 7 {
				expiry = time.Now().Add(-time.Second)
			}
			health(w, expiry, "sandbox_run")
			return
		}
		if r.Header.Get("X-Boxmyagent-Tool") != "sandbox_run" {
			t.Error("tool not set")
		}
		switch r.URL.Path {
		case "/v1/sandboxes/sb_a":
			fmt.Fprint(w, `{"id":"sb_a","generation":7}`)
		case "/v1/sandboxes/sb_a/commands":
			data, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || string(data) != `{"argv":["echo","hello"]}` || r.Header.Get("If-Match") != "\"7\"" {
				t.Errorf("missing guard, invalid body or method %s", data)
			}
			posts = append(posts, r.Header.Get("Idempotency-Key"))
			fmt.Fprint(w, `{"id":"cmd_1"}`)
		case "/v1/commands/cmd_1":
			fmt.Fprint(w, `{"state":"interrupted","outcome":"unknown","retry_safe":false,"reason":"sandbox_replaced"}`)
		case "/v1/commands/cmd_1/output":
			fmt.Fprint(w, `{"items":[{"type":"gap","seq":1}]}`)
		default:
			t.Errorf("unexpected endpoint %s", r.URL)
			http.Error(w, "denied", 403)
		}
	}
	run := `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_a","argv":["echo","hello"]}}}` + "\n"
	replies := serve(t, h, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_b","argv":["true"]}}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"sandbox_destroy","arguments":{"sandbox_id":"sb_a"}}}
{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_a","argv":["ls"],"url":"https://other.example"}}}
{"jsonrpc":"2.0","method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_a","argv":["true"]}}}
`+run+run+run)
	mu.Lock()
	defer mu.Unlock()
	if len(posts) != 2 || posts[0] == "" || posts[0] != posts[1] {
		t.Fatalf("idempotency %v", posts)
	}
	if len(replies) != 7 || healthChecks != 7 {
		t.Fatalf("reply/check count %d/%d", len(replies), healthChecks)
	}
	if len(replies[0]["result"].(map[string]any)["tools"].([]any)) != 1 {
		t.Fatal("advertised unauthorized tools")
	}
	for _, i := range []int{1, 2, 3, 6} {
		if replies[i]["error"] == nil {
			t.Fatalf("did not reject %v", replies[i])
		}
	}
	result := replies[4]["result"].(map[string]any)["structuredContent"].(map[string]any)
	if result["reason"] != "sandbox_replaced" || result["retry_safe"] != false || result["outcome"] != "unknown" || result["command_id"] != "cmd_1" {
		t.Fatalf("lost recovery metadata: %v", result)
	}
}
func TestReadAuthorizationRecheckedAfterDispatch(t *testing.T) {
	replies := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/health":
			health(w, time.Now().Add(time.Minute), "sandbox_run")
		case "/v1/sandboxes/sb_a":
			fmt.Fprint(w, `{"id":"sb_a","generation":9}`)
		case "/v1/sandboxes/sb_a/commands":
			fmt.Fprint(w, `{"id":"cmd_1"}`)
		case "/v1/commands/cmd_1":
			w.WriteHeader(403)
			fmt.Fprint(w, `{"error":{"code":"revoked"}}`)
		default:
			t.Error("read after revocation")
		}
	}, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_a","argv":["ls"]}}}`)
	result := replies[0]["result"].(map[string]any)
	if result["isError"] != true || result["structuredContent"].(map[string]any)["command_id"] != "cmd_1" {
		t.Fatalf("lost handle on error %v", result)
	}
}
func TestInvalidInputs(t *testing.T) {
	for _, input := range []object{{"sandbox_id": "..", "argv": []any{"ls"}}, {"sandbox_id": "sb_a", "argv": []any{}}, {"sandbox_id": "sb_a", "argv": []any{"true"}, "wait_s": float64(31)}} {
		if catalog[2].valid(input) {
			t.Errorf("accepted %+v", input)
		}
	}
	if catalog[5].valid(object{"sandbox_id": "sb_a", "path": "../secret"}) {
		t.Error("accepted traversal")
	}
	t.Setenv("BOXMYAGENT_URL", "http://untrusted.example.com")
	if err := Main(context.Background(), strings.NewReader(hello), io.Discard); err == nil {
		t.Fatal("accepted nonloopback http")
	}
}

func TestScopedToolCatalog(t *testing.T) {
	for _, tool := range catalog {
		scopes := append([]string{"read"}, strings.Fields(tool.scopes)...)
		if !tool.allowed([]string{tool.name}, scopes) {
			t.Fatal(tool.name, "missing")
		}
		if tool.allowed([]string{"other"}, scopes) || tool.allowed([]string{tool.name}, scopes[:len(scopes)-1]) {
			t.Fatal(tool.name, "too broad")
		}
	}
}

func TestReplacementReportsRecoveryWithoutReplay(t *testing.T) {
	var mu sync.Mutex
	posts := 0
	replies := serve(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/v1/health":
			health(w, time.Now().Add(time.Minute), "sandbox_run")
		case "/v1/sandboxes/sb_a":
			fmt.Fprint(w, `{"id":"sb_a","generation":9,"last_recovery":{"source":"checkpoint"}}`)
		case "/v1/sandboxes/sb_a/commands":
			posts++
			if r.Header.Get("If-Match") != "\"8\"" {
				t.Error("ignored supplied guard")
			}
			w.WriteHeader(412)
			fmt.Fprint(w, `{"error":{"code":"generation_changed"}}`)
		default:
			t.Error("unexpected route")
		}
	}, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"sandbox_run","arguments":{"sandbox_id":"sb_a","generation":8,"argv":["ls"]}}}`)
	mu.Lock()
	defer mu.Unlock()
	result := replies[0]["result"].(map[string]any)
	detail := result["structuredContent"].(map[string]any)
	if posts != 1 || result["isError"] != true || detail["last_recovery"].(map[string]any)["source"] != "checkpoint" {
		t.Fatalf("lost recovery on replacement %v", result)
	}
}
