package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"boxmyagent/internal/inference"
)

func fixture(t *testing.T, policy string) (*State, *Session, Providers) {
	t.Helper()
	st := &State{}
	p := Providers{"openai": {Models: []string{"fixture"}, Fingerprint: "local"}}
	a := Actor{ID: "operator", Admin: true}
	images := Images{Default: "base", Resolve: func(alias string) ImageBinding { return ImageBinding{Backend: "local", Image: alias} }}
	code, v := st.Handle(p, a, "POST", []string{"agents"}, nil, encode(M{"name": "test", "provider": "openai", "model": "fixture", "tools": []string{"sandbox_run", "sandbox_write_file", "sandbox_read_file"}}), images)
	if code != 201 {
		t.Fatal(code, v)
	}
	code, v = st.Handle(p, a, "POST", []string{"sessions"}, nil, encode(M{"agent_id": v["id"], "message": "do something", "recovery_policy": policy}), images)
	if code != 202 {
		t.Fatal(code, v)
	}
	return st, st.Sessions[v["id"].(string)], p
}
func grant(string) Actor { return Actor{ID: "operator", Admin: true} }
func next(t *testing.T, st *State, p Providers, kind string) Task {
	t.Helper()
	v, ok := st.Next(p, grant)
	if !ok || v.Kind != kind {
		t.Fatalf("expected %s got %q", kind, v.Kind)
	}
	return v
}
func decide(t *testing.T, st *State, p Providers, text string, calls ...inference.Call) Task {
	t.Helper()
	task := next(t, st, p, "model")
	if !st.Finish(task, Result{Status: 200, Decision: &inference.Response{Content: text, Calls: calls, OutputTokens: 5}}) {
		t.Fatal("decision rejected")
	}
	return task
}
func writeCall() inference.Call {
	return inference.Call{ID: "call1", Name: "sandbox_write_file", Arguments: encode(M{"path": "a", "content": "1"})}
}
func runCall() inference.Call {
	return inference.Call{ID: "call2", Name: "sandbox_run", Arguments: encode(M{"argv": []string{"echo", "ok"}})}
}
func ready(t *testing.T, st *State, p Providers) {
	a := next(t, st, p, "allocate")
	if !st.Finish(a, Result{Status: 202, Data: M{"id": "sb_test"}}) {
		t.Fatal("allocate")
	}
	r := next(t, st, p, "ready")
	if !st.Finish(r, Result{Status: 200, Data: M{"state": "running", "generation": 1, "network": "none", "backend": "local", "image": "base"}}) {
		t.Fatal("ready")
	}
}
func TestDecisionBeforeEffectAndLostWrite(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	model := decide(t, st, p, "", writeCall())
	if s.Box != "" || s.Usage.Steps != 1 || len(s.Pending) != 1 || s.Pending[0].Digest == "" || s.Events[len(s.Events)-1].Type != "tool_reserved" {
		t.Fatal("effect not reserved before allocation")
	}
	if st.Finish(model, Result{}) {
		t.Fatal("accepted stale model decision")
	}
	ready(t, st, p)
	task := next(t, st, p, "write")
	if task.Method != "PUT" || task.Generation != 1 || task.Path != "sandboxes/sb_test/files?path=a" {
		t.Fatal(task)
	}
	var restored State
	if json.Unmarshal(encode(st), &restored) != nil {
		t.Fatal("invalid persisted state")
	}
	restored.Recover()
	lookup := next(t, &restored, p, "write")
	if !lookup.Lookup || lookup.ID != task.ID || lookup.Epoch <= task.Epoch || restored.Finish(task, Result{}) {
		t.Fatal("lost ownership was ignored")
	}
	restored.Finish(lookup, Result{Status: 200, Data: M{"hash": "recorded"}})
	again := next(t, &restored, p, "model")
	m := again.Request.Messages
	if len(m) != 3 || !strings.Contains(m[2].Content, "recorded") {
		t.Fatal("did not reattach to committed effect")
	}
}
func TestUnknownPolicies(t *testing.T) {
	for _, policy := range []string{"verify_first", "require_approval", "model_decides"} {
		t.Run(policy, func(t *testing.T) {
			st, s, p := fixture(t, policy)
			decide(t, st, p, "", writeCall())
			ready(t, st, p)
			original := next(t, st, p, "write")
			st.Recover()
			lookup := next(t, st, p, "write")
			if !lookup.Lookup {
				t.Fatal("ambiguous write sent twice")
			}
			st.Finish(lookup, Result{Status: 409})
			if !strings.Contains(s.History[2].Content, `"retry_safe":false`) {
				t.Fatal("unknown result suppressed")
			}
			decide(t, st, p, "inspect independent file", inference.Call{ID: "read", Name: "sandbox_read_file", Arguments: encode(M{"path": "status"})})
			read := next(t, st, p, "read")
			st.Finish(read, Result{Status: 200, Raw: []byte("read only")})
			decide(t, st, p, "new independent attempt", writeCall())
			if policy != "model_decides" {
				if _, ok := st.Next(p, grant); ok || s.Await == "" || s.Original != original.ID {
					t.Fatal("consequential repeat dispatched prematurely")
				}
				decision := "absent"
				if policy == "require_approval" {
					decision = "approve"
				}
				response := func(op string) int {
					code, _ := s.accept(encode(M{"resolution": M{"operation_id": op, "evidence": "reviewed", "decision": decision}}))
					return code
				}
				op := s.Await
				if response(original.ID) != 409 || response(op) != 200 || response(op) != 409 {
					t.Fatal("resolution was not exact and single use")
				}
			}
			repeat := next(t, st, p, "write")
			if repeat.ID == original.ID || repeat.Lookup {
				t.Fatal("operation identity reused")
			}
			if !strings.Contains(s.History[2].Content, `"outcome":"unknown"`) {
				t.Fatal("original result overwritten")
			}
		})
	}
}
func TestStopAndStaleModel(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	first := next(t, st, p, "model")
	s.accept(encode(M{"interrupt": true}))
	st.Next(p, grant)
	if st.Finish(first, Result{Status: 200, Decision: &inference.Response{Calls: []inference.Call{runCall()}}}) || s.State != "idle" || len(s.Pending) != 0 {
		t.Fatal("stale inference scheduled a command")
	}
	s.accept(encode(M{"message": "again"}))
	decide(t, st, p, "", runCall())
	ready(t, st, p)
	r := next(t, st, p, "run")
	st.Finish(r, Result{Status: 202, Data: M{"id": "cmd_1"}})
	s.accept(encode(M{"interrupt": true}))
	cancel := next(t, st, p, "cancel")
	st.Finish(cancel, Result{Status: 202, Data: M{"state": "running"}})
	poll := next(t, st, p, "poll")
	st.Finish(poll, DecodeResult(200, M{"items": []M{{"type": "cancelled", "state": "cancelled"}}}))
	if _, ok := st.Next(p, grant); ok || s.State != "idle" || len(s.Pending) != 0 {
		t.Fatal("cancel replayed or lost")
	}
}
func TestLimitsAndBinding(t *testing.T) {
	for _, kind := range []string{"deadline", "tokens", "steps", "model", "revoked"} {
		t.Run(kind, func(t *testing.T) {
			st, s, p := fixture(t, "verify_first")
			actor := grant
			switch kind {
			case "deadline":
				s.Deadline = now().Add(-time.Second)
			case "steps":
				s.Usage.Steps = s.Limits.Steps
			case "tokens":
				s.Usage.Tokens = s.Limits.Tokens
			case "model":
				p["openai"] = Provider{Fingerprint: "replacement", Models: []string{"fixture"}}
			case "revoked":
				actor = func(string) Actor { return Actor{} }
			}
			if _, ok := st.Next(p, actor); ok || s.Box != "" || s.State == "running" {
				t.Fatal("unavailable action was scheduled")
			}
		})
	}
}

func TestInterruptRejectsMessagesUntilSettled(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	decide(t, st, p, "", writeCall())
	ready(t, st, p)
	task := next(t, st, p, "write")
	s.accept(encode(M{"interrupt": true}))
	if status, _ := s.accept(encode(M{"message": "after"})); status != 409 {
		t.Fatal("accepted a message while discarding input")
	}
	if st.CanSend(task, grant("")) {
		t.Fatal("interrupted task allowed")
	}
	st.Abandon(task)
	st.Next(p, grant)
	if s.State != "idle" || s.Flight != nil || len(s.Issues) > 0 {
		t.Fatal("interrupted action not settled immediately")
	}
	if code, _ := s.accept(encode(M{"message": "new"})); code != 200 {
		t.Fatal(code)
	}
}
func TestReplacementNeverDeleted(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	decide(t, st, p, "", writeCall())
	st.Finish(next(t, st, p, "allocate"), Result{Status: 202, Data: M{"id": "sb_one"}})
	st.Finish(next(t, st, p, "ready"), Result{Status: 200, Data: M{"state": "running", "network": "none", "generation": 2}})
	task := next(t, st, p, "cleanup")
	if task.HTTP(t.Context()).Header.Get("If-Match") != `"1"` {
		t.Fatal("cleanup did not guard original generation")
	}
	st.Finish(task, Result{Status: 412})
	if s.State != "terminated" {
		t.Fatal("not terminated")
	}
	code, v := st.Handle(p, grant(""), "DELETE", []string{"sessions", s.ID}, nil, nil, Images{})
	if code != 202 || s.State != "terminated" || v["operation_id"] == "" {
		t.Fatal("terminated session resurrected")
	}
	if _, ok := st.Next(p, grant); ok {
		t.Fatal("cleanup retried against replacement")
	}
}
func TestVerifyAllUnknownEffects(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	decide(t, st, p, "", runCall())
	ready(t, st, p)
	s.Issues = []uncertainty{{ID: "first", Tool: "sandbox_write_file", Path: "a"}, {ID: "second", Tool: "sandbox_write_file", Path: "b"}}
	for _, id := range []string{"first", "second"} {
		if _, ok := st.Next(p, grant); ok || s.Original != id {
			t.Fatal("unresolved action was bypassed", id)
		}
		if code, _ := s.accept(encode(M{"resolution": M{"operation_id": s.Await, "original_operation_id": id, "decision": "absent", "evidence": "checked"}})); code != 200 {
			t.Fatal(code)
		}
	}
	next(t, st, p, "run")
}
func TestMessageDuringModelFailure(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	task := next(t, st, p, "model")
	s.accept(encode(M{"message": "another question"}))
	st.Finish(task, Result{Status: 503})
	nextTask := next(t, st, p, "model")
	if nextTask.Request.Messages[len(nextTask.Request.Messages)-1].Content != "another question" {
		t.Fatal("message lost")
	}
}

func TestImageBindingBeforeToolDispatch(t *testing.T) {
	st, s, p := fixture(t, "verify_first")
	status, reply := st.Handle(p, grant(""), "POST", []string{"sessions"}, nil,
		encode(M{"agent_id": s.Agent.ID, "message": "missing image"}), Images{})
	if status != 409 || reply["code"] != "image_unavailable" || len(st.Sessions) != 1 {
		t.Fatal("unresolved image accepted")
	}
	decide(t, st, p, "", runCall())
	s.Target = ImageBinding{} // Legacy database record with only a mutable alias.
	if _, ok := st.Next(p, grant); ok || !s.Stop || s.Box != "" {
		t.Fatal("unbound session dispatched work")
	}
	for _, field := range []string{"image", "backend"} {
		t.Run(field, func(t *testing.T) {
			st, s, p := fixture(t, "verify_first")
			decide(t, st, p, "", runCall())
			st.Finish(next(t, st, p, "allocate"), Result{Status: 202, Data: M{"id": "sb_test"}})
			result := M{"state": "running", "network": "none", "generation": 1, "image": "base", "backend": "local"}
			result[field] = "different"
			st.Finish(next(t, st, p, "ready"), Result{Status: 200, Data: result})
			if s.Ready || !s.Stop || next(t, st, p, "cleanup").Generation != 1 {
				t.Fatal("wrong environment exposed to session")
			}
		})
	}
}
