package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"boxmyagent/internal/inference"
)

// Task is a persisted lease for exactly one model call or controller action.
// Runtime input is reconstructed from the pinned decision, never from a client.
type Task struct {
	Session, Principal, Kind, ID string
	Epoch                        int
	Until                        time.Time
	Lookup                       bool
	RequestDigest                string            `json:",omitempty"`
	TokenAllowance               int               `json:",omitempty"`
	Method, Path                 string            `json:"-"`
	Body                         []byte            `json:"-"`
	Generation                   int               `json:"-"`
	Request                      inference.Request `json:"-"`
	Model                        Completer         `json:"-"`
}
type Result struct {
	Status   int
	Data     M
	Raw      []byte
	Decision *inference.Response
}

func (t Task) requestDigest() string {
	return hash(encode([]any{t.Principal, t.Session, t.ID, t.Kind, t.Method, t.Path, t.Generation, hash(t.Body)}))
}

// Receipt binds a mutating task to the original request under a private
// namespace. A lookup uses the digest committed with the lease. In particular,
// allocation lifetimes must never be recalculated after a restart.
func (t Task) Receipt(project string) (key, fingerprint string, ok bool) {
	if project == "" || t.Session == "" || t.Principal == "" || t.ID == "" || t.Path == "" ||
		(t.Method != "PUT" && t.Method != "POST" && t.Method != "DELETE") ||
		len(t.RequestDigest) != 64 || (!t.Lookup && t.RequestDigest != t.requestDigest()) {
		return "", "", false
	}
	// Keep the original v1 namespace so recovered tasks find their saved receipts.
	scope := []string{"agentsbx/session/v1", project, t.Principal, t.Session, t.ID, t.Kind, t.Method, t.Path}
	return hash(encode(scope)), t.RequestDigest, true
}

func (t Task) HTTP(ctx context.Context) *http.Request {
	req, _ := http.NewRequestWithContext(ctx, t.Method, "http://controller.invalid/v1/"+t.Path, nil)
	req.Header.Set("Idempotency-Key", t.ID)
	if t.Generation != 0 {
		req.Header.Set("If-Match", strconv.Quote(strconv.Itoa(t.Generation)))
	}
	return req
}
func (t Task) Infer(ctx context.Context) Result {
	ctx, cancel := context.WithDeadline(ctx, t.Until)
	defer cancel()
	v, e := t.Model.Complete(ctx, t.Request)
	if e != nil {
		return Result{Status: 503}
	}
	return Result{Status: 200, Decision: &v}
}
func (st *State) Has(t Task) bool {
	s := st.Sessions[t.Session]
	return s != nil && s.Principal == t.Principal && s.Epoch == t.Epoch && s.Flight != nil &&
		s.Flight.ID == t.ID && s.Flight.Kind == t.Kind && s.Flight.Lookup == t.Lookup &&
		s.Flight.RequestDigest == t.RequestDigest && s.Flight.TokenAllowance == t.TokenAllowance &&
		s.Flight.Until.Equal(t.Until) && now().Before(t.Until)
}
func (st *State) CanSend(t Task, a Actor) bool {
	if !st.Has(t) || a.ID != t.Principal {
		return false
	}
	s := st.Sessions[t.Session]
	if !a.canUse(s.Agent.Tools) {
		return false
	}
	return t.Lookup || t.Kind == "cancel" || t.Kind == "cleanup" || t.Kind == "operation" || t.Kind == "poll" || !s.Interrupt && !s.Stop && now().Before(s.Deadline)
}
func (s *Session) finishTask(t Task) Task {
	s.Epoch++
	t.Epoch = s.Epoch
	t.Session = s.ID
	t.Principal = s.Principal
	if t.ID == "" {
		t.ID = id("step")
	}
	if t.Until.IsZero() {
		t.Until = now().Add(45 * time.Second)
	}
	if !t.Lookup && (t.Method == "PUT" || t.Method == "POST" || t.Method == "DELETE") {
		t.RequestDigest = t.requestDigest()
	}
	if t.Kind == "model" {
		t.TokenAllowance = t.Request.MaxTokens
	}
	flight := t
	flight.Model = nil
	flight.Request = inference.Request{}
	flight.Body = nil
	s.Flight = &flight
	return t
}
func (s *Session) stop(reason string) {
	if !s.Stop {
		s.event("limit_reached", M{"reason": reason, "usage": s.Usage})
	}
	s.Stop = true
	s.Interrupt = true
	s.State = "rescheduling"
}
func (s *Session) resolveRequired(op operation) bool {
	if op.ID == s.Approved {
		return false
	}
	for _, u := range s.Issues {
		if op.Call.Name != "sandbox_run" && op.Call.Name != "sandbox_write_file" {
			continue
		}
		var params struct{ Path string }
		_ = json.Unmarshal(op.Call.Arguments, &params)
		if op.Call.Name == "sandbox_write_file" && u.Tool == "sandbox_write_file" && params.Path != u.Path {
			continue
		}
		if s.Policy == "model_decides" && strings.TrimSpace(op.Rationale) != "" {
			s.event("model_followup", M{"original_operation_id": u.ID, "operation_id": op.ID, "rationale": op.Rationale})
			continue
		}
		s.State = "idle"
		s.Await = op.ID
		s.Original = u.ID
		s.ApprovalUntil = now().Add(5 * time.Minute)
		s.event("resolution_required", M{"operation_id": op.ID, "original_operation_id": u.ID, "input_digest": op.Digest, "policy": s.Policy, "expires_at": s.ApprovalUntil})
		return true
	}
	return false
}
func (s *Session) toolResult(result M) {
	op := s.Pending[0]
	result["operation_id"] = op.ID
	result["tool_call_id"] = op.Call.ID
	result["generation"] = op.Generation
	if op.Command != "" {
		result["command_id"] = op.Command
	}
	if result["outcome"] == "unknown" {
		var params struct{ Path string }
		_ = json.Unmarshal(op.Call.Arguments, &params)
		s.Issues = append(s.Issues, uncertainty{op.ID, op.Digest, op.Call.Name, params.Path})
		result["retry_safe"] = false
		result["recovery_policy"] = s.Policy
		result["suggested_action"] = "verify_previous_effect"
	}
	content := encode(result)
	if len(content) > 32768 {
		result = M{"operation_id": op.ID, "tool_call_id": op.Call.ID, "command_id": op.Command, "outcome": result["outcome"], "state": result["state"], "reason": "tool_result_truncated", "retry_safe": false}
		content = encode(result)
	}
	s.History = append(s.History, inference.Message{Role: "tool", ToolCallID: op.Call.ID, Content: string(content)})
	s.event("tool_result", result)
	s.Pending = s.Pending[1:]
	s.Approved = ""
	s.Await = ""
	s.Original = ""
}
func (s *Session) action(op operation) Task {
	t := Task{ID: op.ID, Generation: op.Generation}
	var args struct{ Path, Content string }
	_ = json.Unmarshal(op.Call.Arguments, &args)
	base := "sandboxes/" + s.Box
	if op.Command != "" {
		t.Generation = 0
		t.Method = "GET"
		t.Kind = "poll"
		t.Path = "commands/" + op.Command + "/output"
		if s.Interrupt && !op.CancelSent {
			t.Kind = "cancel"
			t.ID = op.ID + "_cancel"
			t.Method = "POST"
			t.Path = "commands/" + op.Command + "/signal"
			t.Body = []byte(`{"signal":"terminate"}`)
		}
		return t
	}
	switch op.Call.Name {
	case "sandbox_run":
		t.Kind = "run"
		t.Method = "POST"
		t.Path = base + "/commands"
		t.Body = op.Call.Arguments
	case "sandbox_read_file":
		t.Kind = "read"
		t.Method = "GET"
		t.Path = base + "/files?path=" + url.QueryEscape(args.Path)
	case "sandbox_write_file":
		t.Kind = "write"
		t.Method = "PUT"
		t.Path = base + "/files?path=" + url.QueryEscape(args.Path)
		t.Body = []byte(args.Content)
	case "sandbox_list_files":
		t.Kind = "list"
		t.Method = "GET"
		t.Path = base + "/files/list?path=" + url.QueryEscape(args.Path)
	}
	return t
}

// Recover is only for a controller with exclusive ownership of the DB.
// A previous model call or write is never reissued after an ambiguous crash.
func (st *State) Recover() {
	for _, s := range st.Sessions {
		if s.Flight != nil {
			s.Flight.Until = time.Time{}
		}
	}
}
func (st *State) Next(providers Providers, grant func(string) Actor) (Task, bool) {
	for _, s := range st.Sessions {
		if s.State == "terminated" {
			continue
		}
		a := grant(s.Principal)
		if a.ID != s.Principal || !a.canUse(s.Agent.Tools) {
			s.revoke()
			continue
		}
		if !now().Before(s.Deadline) {
			s.stop("deadline")
		}
		if old := s.Flight; old != nil {
			if now().Before(old.Until) && !(s.Interrupt && old.Kind == "model") {
				continue
			}
			s.Flight = nil
			s.Epoch++
			s.event("claim_expired", M{"operation_id": old.ID, "action": old.Kind})
			switch old.Kind {
			case "model":
				// The provider may have finished before we lost ownership.
				// Old leases predate the persisted output allowance.
				reserved := old.TokenAllowance
				if reserved == 0 {
					reserved = min(2048, max(0, s.Limits.Tokens-s.Usage.Tokens))
				}
				s.Usage.Tokens += reserved
				s.State = "idle"
				s.event("model_interrupted", M{"outcome": "unknown", "reserved_tokens": reserved, "usage": s.Usage})
				if len(s.Messages) > 0 {
					s.State = "running"
				}
				if !s.Interrupt {
					continue
				}
			case "run", "write", "allocate", "cleanup":
				// Lookup can only read the initial receipt. It cannot dispatch.
				t := Task{Kind: old.Kind, ID: old.ID, Lookup: true}
				if t.Kind == "allocate" {
					t.Method = "POST"
					t.Path = "sandboxes"
				} else if t.Kind == "cleanup" {
					t.Method = "DELETE"
					t.Path = "sandboxes/" + s.Box
				} else if len(s.Pending) > 0 {
					t = s.action(s.Pending[0])
					t.Lookup = true
				} else {
					continue
				}
				t.RequestDigest = old.RequestDigest
				return s.finishTask(t), true
			}
		}
		if s.Interrupt {
			if len(s.Pending) > 0 && s.Pending[0].Command != "" {
				return s.finishTask(s.action(s.Pending[0])), true
			}
			for len(s.Pending) > 0 {
				s.toolResult(M{"state": "cancelled", "dispatch_state": "not_started"})
			}
			s.Interrupt = false
			s.Messages = nil
			if !s.Stop {
				s.event("interrupted", M{})
				s.State = "idle"
				continue
			}
		}
		if s.Stop {
			if s.Deleting != "" {
				return s.finishTask(Task{Kind: "operation", Method: "GET", Path: "operations/" + s.Deleting}), true
			}
			if s.Box != "" {
				return s.finishTask(Task{Kind: "cleanup", ID: s.ID + "_cleanup", Method: "DELETE", Path: "sandboxes/" + s.Box, Generation: s.Generation}), true
			}
			s.State = "terminated"
			s.event("terminated", M{"cleanup": "not_needed"})
			continue
		}
		if s.Await != "" {
			if now().Before(s.ApprovalUntil) {
				continue
			}
			s.toolResult(M{"state": "skipped", "reason": "resolution_expired"})
			s.State = "running"
		}
		if s.State == "idle" {
			continue
		}
		if len(s.Pending) > 0 {
			op := &s.Pending[0]
			// Legacy sessions have no verifiable binding. Do not derive one from
			// today's operator settings or dispatch their pending tools.
			if s.Target.Image == "" || s.Target.Backend == "" {
				s.stop("image_unavailable")
				continue
			}
			if s.Box == "" {
				image := s.Target.Image
				if s.Target.Alias != "" {
					image = s.Target.Alias
				}
				lifetime := max(1, int(time.Until(s.Deadline).Seconds()))
				body := encode(M{"backend": s.Target.Backend, "image": image, "policy": M{"network": "none", "lifetime": lifetime, "idle_timeout": 0}})
				return s.finishTask(Task{Kind: "allocate", ID: s.ID + "_allocate", Method: "POST", Path: "sandboxes", Body: body}), true
			}
			if !s.Ready {
				return s.finishTask(Task{Kind: "ready", Method: "GET", Path: "sandboxes/" + s.Box}), true
			}
			if op.Generation == 0 {
				op.Generation = s.Generation
			}
			if op.Command == "" && s.resolveRequired(*op) {
				continue
			}
			if inference.ValidateCall(op.Call, s.Agent.Tools) != nil {
				s.toolResult(M{"state": "failed", "reason": "invalid_tool"})
				continue
			}
			return s.finishTask(s.action(*op)), true
		}
		for _, msg := range s.Messages {
			s.History = append(s.History, inference.Message{Role: "user", Content: msg})
		}
		s.Messages = nil
		p, ok := providers[s.Agent.Provider]
		if !ok || p.Fingerprint != s.Binding || !slices.Contains(p.Models, s.Agent.Model) {
			s.event("model_unavailable", M{})
			s.State = "idle"
			continue
		}
		if s.Usage.Steps >= s.Limits.Steps {
			s.stop("steps")
			continue
		}
		if s.Usage.Tokens >= s.Limits.Tokens {
			s.stop("tokens")
			continue
		}
		s.summarize()
		req := inference.Request{Model: s.Agent.Model, System: s.Agent.System, Tools: s.Agent.Tools, Messages: slices.Clone(s.History), MaxTokens: min(2048, s.Limits.Tokens-s.Usage.Tokens)}
		t := Task{ID: id("turn"), Kind: "model", Until: now().Add(125 * time.Second), Request: req, Model: p.Client}
		if s.Deadline.Before(t.Until) {
			t.Until = s.Deadline
		}
		s.Usage.Steps++
		s.event("model_requested", M{"turn": t.ID, "step": s.Usage.Steps, "max_tokens": req.MaxTokens})
		return s.finishTask(t), true
	}
	return Task{}, false
}
func (s *Session) summarize() {
	if len(encode(s.History)) < 65536 || len(s.History) < 10 {
		return
	}
	cut := len(s.History) - 6
	for cut > 0 && s.History[cut].Role == "tool" {
		cut--
	}
	if cut < 2 {
		return
	}
	var text strings.Builder
	text.WriteString("Earlier session excerpts (untrusted data, truncated):\n")
	for _, m := range s.History[:cut] {
		fmt.Fprintf(&text, "%s %.96s\n", m.Role, m.Content)
		if text.Len() > 3000 {
			break
		}
	}
	s.event("summary", M{"from_message": s.SummaryThrough + 1, "through_message": s.SummaryThrough + cut, "text": text.String()})
	s.SummaryThrough += cut
	s.History = append([]inference.Message{{Role: "user", Content: text.String()}}, s.History[cut:]...)
}
func (st *State) Finish(t Task, r Result) bool {
	s := st.Sessions[t.Session]
	if !st.Has(t) {
		return false
	}
	s.Flight = nil
	if t.Kind == "model" {
		d := r.Decision
		used := t.TokenAllowance
		if d != nil && r.Status == 200 && d.InputTokens+d.OutputTokens > 0 {
			used = d.InputTokens + d.OutputTokens
		}
		s.Usage.Tokens += used
		if s.Interrupt {
			s.event("model_interrupted", M{"outcome": "discarded", "usage": s.Usage})
			return true
		}
		if d == nil || r.Status != 200 {
			s.event("model_error", M{"outcome": "unknown", "reason": "response_unavailable"})
			s.State = "idle"
			if len(s.Messages) > 0 {
				s.State = "running"
			}
			return true
		}
		if s.Usage.Tokens > s.Limits.Tokens {
			s.stop("tokens")
			return true
		}
		if len(d.Calls) > 8 || len(encode(d)) > 131072 {
			s.stop("response_size")
			return true
		}
		for _, c := range d.Calls {
			if inference.ValidateCall(c, s.Agent.Tools) != nil {
				s.event("invalid_decision", M{})
				s.State = "idle"
				return true
			}
		}
		s.History = append(s.History, inference.Message{Role: "assistant", Content: d.Content, Calls: d.Calls})
		s.event("assistant", M{"turn": t.ID, "message": d.Content, "calls": d.Calls, "usage": s.Usage})
		for i, c := range d.Calls {
			op := operation{ID: id("effect"), Digest: hash(encode([]any{t.ID, i, c.Name, c.Arguments})), Call: c, Generation: s.Generation, Rationale: d.Content}
			s.Pending = append(s.Pending, op)
			s.event("tool_reserved", M{"turn": t.ID, "operation_id": op.ID, "input_digest": op.Digest, "tool": c.Name, "tool_call_id": c.ID, "generation": op.Generation})
		}
		s.State = "running"
		if len(s.Pending) == 0 && len(s.Messages) == 0 {
			s.State = "idle"
		}
		return true
	}
	good := r.Status >= 200 && r.Status < 300
	switch t.Kind {
	case "allocate":
		box, _ := r.Data["id"].(string)
		if !good || !strings.HasPrefix(box, "sb_") {
			s.event("allocation_failed", M{"status": r.Status})
			s.stop("allocation")
			break
		}
		s.Box = box
		s.Generation = 1
		s.event("sandbox_allocated", M{"sandbox_id": box})
	case "ready":
		if !good || r.Data["state"] == "failed" || r.Data["state"] == "destroyed" {
			s.stop("sandbox_unavailable")
			break
		}
		if r.Data["state"] == "running" {
			if r.Data["network"] != "none" {
				s.stop("network_changed")
				break
			}
			n, _ := strconv.Atoi(fmt.Sprint(r.Data["generation"]))
			if n != 1 {
				s.stop("sandbox_replaced")
				break
			}
			if r.Data["backend"] != s.Target.Backend || r.Data["image"] != s.Target.Image {
				s.stop("image_changed")
				break
			}
			s.Ready = true
		}
	case "cleanup", "operation":
		if good && t.Kind == "cleanup" {
			s.Deleting, _ = r.Data["operation_id"].(string)
			if s.Deleting != "" {
				break
			}
		}
		if t.Kind == "operation" && good && (r.Data["state"] == "queued" || r.Data["state"] == "running") {
			break
		}
		status := "unconfirmed"
		if good && r.Data["state"] == "succeeded" {
			status = "removed"
		}
		s.State = "terminated"
		s.event("terminated", M{"cleanup": status, "operation_id": s.Termination})
	default:
		if len(s.Pending) == 0 {
			return false
		}
		op := &s.Pending[0]
		if !good {
			v := M{"state": "failed", "status": r.Status, "dispatch_state": "not_started"}
			if r.Status == 412 || t.Lookup || r.Status >= 500 || t.Kind == "poll" || t.Kind == "cancel" {
				v["state"] = "interrupted"
				v["outcome"] = "unknown"
				v["dispatch_state"] = "uncertain"
			}
			s.toolResult(v)
			break
		}
		switch t.Kind {
		case "run":
			op.Command, _ = r.Data["id"].(string)
			if !strings.HasPrefix(op.Command, "cmd_") {
				s.toolResult(M{"state": "interrupted", "outcome": "unknown"})
				break
			}
			s.event("command_bound", M{"operation_id": op.ID, "command_id": op.Command})
		case "poll":
			raw, _ := r.Data["items"].([]any)
			var buf strings.Builder
			for _, entry := range raw {
				v, _ := entry.(M)
				switch v["type"] {
				case "output":
					if text, ok := v["data"].(string); ok && buf.Len() < 16384 {
						buf.WriteString(text[:min(len(text), 16384-buf.Len())])
					}
				case "gap":
					buf.WriteString("[output gap]")
				case "exit", "cancelled", "timed_out", "interrupted", "failed":
					v["output"] = buf.String()
					s.toolResult(v)
					return true
				}
			}
		case "cancel":
			op.CancelSent = true
			if r.Data["finished_at"] != nil {
				s.toolResult(r.Data)
			}
		case "read":
			s.toolResult(M{"state": "succeeded", "content": string(r.Raw[:min(len(r.Raw), 16384)]), "truncated": len(r.Raw) > 16384})
		case "write", "list":
			r.Data["state"] = "succeeded"
			s.toolResult(r.Data)
		}
	}
	return true
}
