package inference

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const credential = "synthetic-inference-secret"
const readCall = `{"id":"one","type":"function","function":{"name":"sandbox_read_file","arguments":"{\"path\":\"proof.txt\"}"}}`

func fixture(t *testing.T, provider string, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	path := map[string]string{"openai": "/v1/chat/completions", "anthropic": "/v1/messages"}[provider]
	c, e := New(Config{Provider: provider, Endpoint: srv.URL + path, APIKey: credential})
	if e != nil {
		t.Fatal(e)
	}
	return c
}
func sample() Request {
	return Request{Model: "local-fixture", System: "fixture prompt", Tools: []string{"sandbox_read_file", "sandbox_list_files"}, MaxTokens: 256, Messages: []Message{{Role: "user", Content: "Read proof.txt"}}}
}
func decode(t *testing.T, request *http.Request) object {
	t.Helper()
	b, err := io.ReadAll(request.Body)
	var body object
	if err != nil || json.Unmarshal(b, &body) != nil || bytes.Contains(b, []byte(credential)) || request.Method != "POST" || body["stream"] != false || body["model"] != "local-fixture" {
		t.Error("invalid provider request")
	}
	return body
}

func TestChatCompletion(t *testing.T) {
	var turns atomic.Int32
	c := fixture(t, "openai", func(w http.ResponseWriter, r *http.Request) {
		body := decode(t, r)
		if r.Header.Get("Authorization") != "Bearer "+credential || r.Header.Get("x-api-key") != "" || body["max_completion_tokens"] != float64(256) || body["reasoning_effort"] != "none" || body["temperature"] != float64(0) {
			t.Error("chat authorization or limits")
		}
		tools := body["tools"].([]any)
		f := tools[0].(object)["function"].(object)
		if len(tools) != 2 || f["name"] != "sandbox_read_file" || f["parameters"].(object)["additionalProperties"] != false || f["strict"] != true {
			t.Error("unsafe tools")
		}
		msgs := body["messages"].([]any)
		if msgs[0].(object)["role"] != "system" || msgs[1].(object)["role"] != "user" {
			t.Error("unexpected prompt roles")
		}
		if turns.Add(1) == 1 {
			io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,"reasoning_content":"hidden","tool_calls":[`+readCall+`]}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
			return
		}
		prior := msgs[2].(object)["tool_calls"].([]any)[0].(object)
		if prior["function"].(object)["arguments"] != `{"path":"proof.txt"}` || msgs[3].(object)["tool_call_id"] != "one" || msgs[3].(object)["role"] != "tool" {
			t.Error("missing tool transcript")
		}
		io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"observed"}}],"usage":{"prompt_tokens":15,"completion_tokens":2}}`)
	})
	r := sample()
	a, e := c.Complete(t.Context(), r)
	if e != nil || len(a.Calls) != 1 || a.Content != "" || a.InputTokens != 10 || a.OutputTokens != 5 {
		t.Fatal("missing decision", e)
	}
	r.Messages = append(r.Messages, Message{Role: "assistant", Calls: a.Calls}, Message{Role: "tool", ToolCallID: "one", Content: "observed"})
	b, e := c.Complete(t.Context(), r)
	if e != nil || b.Content != "observed" || len(b.Calls) != 0 || turns.Load() != 2 {
		t.Fatal("missing final text", e)
	}
}

func TestMessages(t *testing.T) {
	var turns atomic.Int32
	c := fixture(t, "anthropic", func(w http.ResponseWriter, r *http.Request) {
		body := decode(t, r)
		if r.Header.Get("x-api-key") != credential || r.Header.Get("Authorization") != "" || r.Header.Get("anthropic-version") != "2023-06-01" || body["max_tokens"] != float64(256) || body["system"] != "fixture prompt" {
			t.Error("messages authorization or limits")
		}
		tools := body["tools"].([]any)
		if len(tools) != 2 || tools[0].(object)["input_schema"].(object)["additionalProperties"] != false {
			t.Error("schema")
		}
		msgs := body["messages"].([]any)
		if turns.Add(1) == 1 {
			io.WriteString(w, `{"role":"assistant","type":"message","stop_reason":"tool_use","content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"read"},{"type":"tool_use","id":"one","name":"sandbox_read_file","input":{"path":"proof.txt"}},{"type":"tool_use","id":"two","name":"sandbox_list_files","input":{"path":"."}}],"usage":{"input_tokens":7,"output_tokens":4}}`)
			return
		}
		if len(msgs) != 3 || msgs[2].(object)["role"] != "user" {
			t.Error("wrong result grouping")
		}
		prev := msgs[1].(object)["content"].([]any)
		if len(prev) != 3 || prev[1].(object)["input"].(object)["path"] != "proof.txt" || prev[1].(object)["type"] != "tool_use" {
			t.Error("wrong input or retained thinking")
		}
		results := msgs[2].(object)["content"].([]any)
		if len(results) != 2 || results[1].(object)["tool_use_id"] != "two" || results[0].(object)["type"] != "tool_result" {
			t.Error("missing results")
		}
		io.WriteString(w, `{"role":"assistant","type":"message","stop_reason":"end_turn","content":[{"type":"text","text":"done"}],"usage":{"input_tokens":18,"output_tokens":1}}`)
	})
	r := sample()
	a, e := c.Complete(t.Context(), r)
	if e != nil || len(a.Calls) != 2 || a.Content != "read" || a.InputTokens != 7 || a.OutputTokens != 4 {
		t.Fatal("missing decision", e)
	}
	r.Messages = append(r.Messages, Message{Role: "assistant", Calls: a.Calls, Content: a.Content}, Message{Role: "tool", ToolCallID: "one", Content: "observed"}, Message{Role: "tool", ToolCallID: "two", Content: "proof.txt"})
	b, e := c.Complete(t.Context(), r)
	if e != nil || b.Content != "done" || turns.Load() != 2 {
		t.Fatal("missing answer", e)
	}
}
func TestInvalidCalls(t *testing.T) {
	for _, v := range []struct {
		name, args string
		valid      bool
	}{
		{"sandbox_read_file", `{"path":"src/x"}`, true},
		{"sandbox_read_file", `{"path":"../x"}`, false},
		{"sandbox_read_file", `{"path":"x","p\u0061th":"y"}`, false},
		{"sandbox_read_file", `{"Path":"x"}`, false},
		{"sandbox_read_file", `{"path":"/root"}`, false},
		{"sandbox_read_file", `{"path":"a","env":{}}`, false},
		{"sandbox_write_file", `{"path":"x","content":""}`, true},
		{"sandbox_write_file", `{"path":"x","content":null}`, false},
		{"sandbox_list_files", `{"path":"."}`, true},
		{"sandbox_run", `{"argv":["sh","-c","echo hi"]}`, true},
		{"sandbox_run", `{"argv":["cmd",null]}`, false},
		{"sandbox_run", `{"argv":[]}`, false},
		{"sandbox_run", `{"argv":[""]}`, false},
		{"sandbox_run", `{"argv":["echo","a\u0000b"]}`, false},
		{"sandbox_run", `{"argv":["echo"],"sandbox_id":"other"}`, false},
		{"sandbox_run", `{"argv":["echo"]}{}`, false},
		{"sandbox_run", strings.Repeat("[", 50) + strings.Repeat("]", 50), false},
		{"secret_read", `{"path":"foo"}`, false},
	} {
		err := ValidateCall(Call{"one", v.name, []byte(v.args)}, []string{v.name})
		if (err == nil) != v.valid {
			t.Errorf("bad validation for %s %q", v.name, v.args)
		}
	}
	if ValidateCall(Call{"id", "sandbox_run", []byte(`{"argv":["true"]}`)}, sample().Tools) == nil {
		t.Fatal("ungranted tool")
	}
}
func TestTrustBoundary(t *testing.T) {
	for _, endpoint := range []string{"", "http://example.org/v1/chat/completions", "http://localhost/v1/chat/completions", "https://user:pass@example.org/v1/chat/completions", "https://example.org/v1/chat/completions?token=x", "https://example.org/v1/chat/completions#", "file:///v1/chat/completions", "https://example.org/v1/messages"} {
		if _, e := New(Config{Provider: "openai", Endpoint: endpoint}); e == nil {
			t.Error("unsafe endpoint accepted")
		}
	}
	if _, e := New(Config{Provider: "openai", Endpoint: "https://example.org/v1/chat/completions", APIKey: "header\rinjection"}); e == nil {
		t.Fatal("invalid credential")
	}
	c, e := New(Config{Provider: "openai", Endpoint: "https://example.org/v1/chat/completions"})
	if e != nil || c.local || chatRequest(sample(), c.local)["reasoning_effort"] != nil {
		t.Fatal("wrong remote configuration")
	}
	for _, name := range []string{"unknown", "openai", "anthropic"} {
		if ValidateTools([]string{"sandbox_run", name}) == nil {
			t.Fatal("unknown tool")
		}
	}
	if ValidateTools([]string{"sandbox_run", "sandbox_run"}) == nil {
		t.Fatal("duplicate grant")
	}
	for _, mod := range []func(*Request){
		func(r *Request) { r.Model = "example:cloud" },
		func(r *Request) { r.MaxTokens = 0 },
		func(r *Request) { r.Messages = nil },
		func(r *Request) { r.Messages[0].Content = strings.Repeat("a", maxBytes+1) },
		func(r *Request) { r.Messages = append(r.Messages, Message{Role: "tool", ToolCallID: "one"}) },
		func(r *Request) {
			r.Messages = append(r.Messages, Message{Role: "assistant", Calls: []Call{{"one", "sandbox_read_file", []byte(`{"path":"x"}`)}}})
		},
	} {
		req := sample()
		mod(&req)
		if validate(req) == nil {
			t.Fatal("invalid conversation accepted")
		}
	}
}
func TestFailClosed(t *testing.T) {
	valid := `{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":"done"}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
	call := `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","tool_calls":[` + readCall + `]}}],"usage":{"prompt_tokens":1,"completion_tokens":2}}`
	for _, item := range []struct {
		status int
		body   string
		want   error
	}{
		{307, credential, ErrUnavailable}, {302, credential, ErrUnavailable}, {429, credential, ErrUnavailable}, {503, credential, ErrUnavailable},
		{200, strings.Repeat("x", maxBytes+1), ErrLimit}, {200, "{", ErrInvalidResponse},
		{200, strings.Replace(valid, "stop", "length", 1), ErrLimit},
		{200, strings.Replace(valid, "done", credential, 1), ErrInvalidResponse},
		{200, strings.Replace(valid, "done", `a\u0000b`, 1), ErrInvalidResponse},
		{200, strings.Replace(valid, `"content":"done"`, `"Content":"first","content":"done"`, 1), ErrInvalidResponse},
		{200, strings.Replace(valid, "done", "<think>private</think>public", 1), ErrInvalidResponse},
		{200, strings.Replace(valid, "tokens\":2", "tokens\":400", 1), ErrLimit},
		{200, strings.Replace(call, readCall, readCall+","+readCall, 1), ErrInvalidResponse},
		{200, strings.Replace(call, "sandbox_read_file", "sandbox_run", 1), ErrInvalidResponse},
		{200, strings.Replace(call, "proof.txt", credential, 1), ErrInvalidResponse},
	} {
		var attempts atomic.Int32
		client := fixture(t, "openai", func(w http.ResponseWriter, r *http.Request) {
			attempts.Add(1)
			if item.status >= 300 && item.status < 400 {
				w.Header().Set("Location", "/redirected")
			}
			w.WriteHeader(item.status)
			io.WriteString(w, item.body)
		})
		res, err := client.Complete(t.Context(), sample())
		if !errors.Is(err, item.want) || attempts.Load() != 1 || res.Content != "" || len(res.Calls) > 0 || strings.Contains(err.Error(), credential) {
			t.Fatalf("got %v, wanted %v, attempts %d", err, item.want, attempts.Load())
		}
	}
}
func TestCancellation(t *testing.T) {
	c := fixture(t, "openai", func(w http.ResponseWriter, r *http.Request) { t.Error("sent cancelled request") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := c.Complete(ctx, sample()); !errors.Is(e, context.Canceled) {
		t.Fatal("lost cancellation", e)
	}
}
