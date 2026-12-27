package inference

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

// No network traffic in the ordinary test suite. A local operator must name
// this exact installed model before the opt-in live check can run.
func TestLocalOllama(t *testing.T) {
	if os.Getenv("BOXMYAGENT_TEST_OLLAMA") != "qwen3.5:9b" {
		t.Skip("set BOXMYAGENT_TEST_OLLAMA=qwen3.5:9b to exercise an installed local model")
	}
	client, err := New(Config{Provider: "openai", Endpoint: "http://127.0.0.1:11434/v1/chat/completions"})
	if err != nil {
		t.Fatal(err)
	}
	request := Request{Model: "qwen3.5:9b", System: "You help with sandbox files. To read a file, call sandbox_read_file once. After getting the file contents, respond only with the file contents.", Tools: []string{"sandbox_read_file"}, MaxTokens: 256, Messages: []Message{{Role: "user", Content: "Read the file proof.txt using your tool and show its contents."}}}
	start := time.Now()
	decision, err := client.Complete(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(decision.Calls) != 1 || decision.Calls[0].Name != "sandbox_read_file" {
		t.Fatal("expected exactly one read tool")
	}
	var args struct{ Path string }
	call := decision.Calls[0]
	if json.Unmarshal(call.Arguments, &args) != nil || args.Path != "proof.txt" {
		t.Fatal("wrong tool path")
	}
	request.Messages = append(request.Messages, Message{Role: "assistant", Content: decision.Content, Calls: decision.Calls}, Message{Role: "tool", Content: "BOXMYAGENT_LOCAL_1749", ToolCallID: call.ID})
	answer, err := client.Complete(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Calls) != 0 || !strings.Contains(answer.Content, "BOXMYAGENT_LOCAL_1749") {
		t.Fatal("tool reply was not reflected in the answer")
	}
	t.Logf("two local model turns, validated read call, result consumed, elapsed=%s in=%d out=%d", time.Since(start), decision.InputTokens+answer.InputTokens, decision.OutputTokens+answer.OutputTokens)
}
