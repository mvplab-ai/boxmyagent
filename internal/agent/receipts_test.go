package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"boxmyagent/internal/inference"
)

func TestPersistedV1Receipt(t *testing.T) {
	task := Task{Session: "ses_first", Principal: "key_actor", ID: "effect_write", Kind: "write",
		Method: "PUT", Path: "sandboxes/sb_one/files?path=message", Generation: 1, Body: []byte("hello"),
		RequestDigest: "1aa28709c685a584b5290b6289b683b2d639a44aabc094d284518c8e8e5006d3"}
	const saved = "5d0b6df6570fe0f43f5c31a187b06dc2b1a78aa8ca3aaeb2534e3eae1984ecd0"
	for _, lookup := range []bool{false, true} {
		task.Lookup = lookup
		key, fingerprint, ok := task.Receipt("one")
		if !ok || key != saved || fingerprint != task.RequestDigest {
			t.Fatalf("v1 receipt mismatch on lookup=%t", lookup)
		}
	}
}

func TestReceiptIsBoundToOriginalFlight(t *testing.T) {
	for _, kind := range []string{"allocate", "write", "run", "cleanup"} {
		t.Run(kind, func(t *testing.T) {
			st, s, p := fixture(t, "verify_first")
			if kind == "run" {
				decide(t, st, p, "", runCall())
			} else {
				decide(t, st, p, "", writeCall())
			}
			if kind != "allocate" {
				ready(t, st, p)
			}
			if kind == "cleanup" {
				s.stop("test")
			}
			original := next(t, st, p, kind)
			key, signature, ok := original.Receipt("one")
			if !ok || key == "" || signature == "" {
				t.Fatal("missing original binding")
			}
			if other, _, _ := original.Receipt("two"); other == key {
				t.Fatal("shared receipt with another project")
			}
			for _, change := range []func(*Task){
				func(v *Task) { v.Path += "?other" },
				func(v *Task) { v.Method = "PATCH" },
				func(v *Task) { v.Generation++ },
				func(v *Task) { v.Body = []byte("different") },
				func(v *Task) { v.Session += "foreign" },
				func(v *Task) { v.Principal += "foreign" },
				func(v *Task) { v.ID += "foreign" },
			} {
				altered := original
				change(&altered)
				if _, _, ok := altered.Receipt("one"); ok {
					t.Fatal("accepted mutated dispatch")
				}
			}
			for range 2 {
				var restored State
				if json.Unmarshal(encode(st), &restored) != nil {
					t.Fatal("restore")
				}
				restored.Recover()
				retry := next(t, &restored, p, kind)
				actual, digest, valid := retry.Receipt("one")
				if !retry.Lookup || !valid || actual != key || digest != signature {
					t.Fatal("original receipt lost on recovery")
				}
				for _, change := range []func(*Task){
					func(v *Task) { v.Lookup = false },
					func(v *Task) { v.RequestDigest = strings.Repeat("a", 64) },
					func(v *Task) { v.Until = v.Until.Add(time.Minute) },
					func(v *Task) { v.Kind = "different" },
				} {
					altered := retry
					change(&altered)
					if restored.CanSend(altered, grant("")) || restored.Finish(altered, Result{Status: 200}) {
						t.Fatal("unbound completion accepted")
					}
				}
				st = &restored
			}
			st.Sessions[s.ID].Flight.RequestDigest = ""
			st.Recover()
			legacy := next(t, st, p, kind)
			if _, _, ok := legacy.Receipt("one"); !legacy.Lookup || ok {
				t.Fatal("legacy task dispatched or matched without original digest")
			}
		})
	}
}

func TestInterruptedModelAllowance(t *testing.T) {
	for _, how := range []string{"restart", "expired", "interrupt", "late_success", "before_dispatch"} {
		t.Run(how, func(t *testing.T) {
			st, s, p := fixture(t, "verify_first")
			s.Limits.Tokens = 300
			model := next(t, st, p, "model")
			expected := model.Request.MaxTokens
			switch how {
			case "restart":
				var after State
				if err := json.Unmarshal(encode(st), &after); err != nil {
					t.Fatal(err)
				}
				st = &after
				s = st.Sessions[s.ID]
				st.Recover()
			case "expired":
				s.Flight.Until = now().Add(-time.Second)
			case "before_dispatch":
				st.Abandon(model)
				if s.Usage.Tokens != 0 {
					t.Fatal("undispatched model counted")
				}
				return
			case "interrupt", "late_success":
				s.accept(encode(M{"interrupt": true}))
				if how == "late_success" {
					expected = 12
					st.Finish(model, Result{Status: 200, Decision: &inference.Response{InputTokens: 5, OutputTokens: 7, Calls: []inference.Call{runCall()}}})
				}
			}
			if _, ok := st.Next(p, grant); ok || len(s.Pending) > 0 || s.Usage.Tokens != expected {
				t.Fatal("wrong usage after interruption", s.Usage.Tokens, expected)
			}
			if st.Finish(model, Result{Status: 200, Decision: &inference.Response{OutputTokens: 1}}) || s.Usage.Tokens != expected {
				t.Fatal("counted or acted on a duplicate result")
			}
			if how == "restart" || how == "expired" {
				if status, _ := s.accept(encode(M{"message": "try again"})); status != 200 {
					t.Fatal(status)
				}
				if _, ok := st.Next(p, grant); ok || !s.Stop || s.Usage.Steps != 1 {
					t.Fatal("over-limit retry")
				}
			}
		})
	}
}
