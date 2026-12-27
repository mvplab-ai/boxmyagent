// Package agent is the durable managed-session state machine. Its caller
// commits the enclosing project under a database writer lock.
// No model output may specify a controller URL, credential or target box.
package agent

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"boxmyagent/internal/inference"
)

type M = map[string]any
type Completer interface {
	Complete(context.Context, inference.Request) (inference.Response, error)
}
type Provider struct {
	Client      Completer
	Models      []string
	Fingerprint string
}
type Providers map[string]Provider

// The operator controls the complete endpoint and allowlist. Credentials
// never become part of a project, event, system prompt or guest environment.
func Load(file string) (Providers, error) {
	if file == "" {
		return nil, nil
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return nil, errors.New("use an operator-owned 0600 inference configuration")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var cfg map[string]struct {
		Endpoint string   `json:"endpoint"`
		Key      string   `json:"key_env"`
		Models   []string `json:"models"`
	}
	if !decode(raw, &cfg) || len(cfg) == 0 {
		return nil, errors.New("invalid inference settings")
	}
	out := Providers{}
	for name, v := range cfg {
		if name != "anthropic" && name != "openai" || len(v.Models) == 0 || len(v.Models) > 32 {
			return nil, errors.New("invalid inference provider or model list")
		}
		for _, model := range v.Models {
			if model == "" || strings.Contains(strings.ToLower(model), "cloud") {
				return nil, errors.New("select an explicit self-hosted model")
			}
		}
		key := ""
		if v.Key != "" {
			key = os.Getenv(v.Key)
			if key == "" {
				return nil, errors.New("operator inference key missing")
			}
		}
		client, err := inference.New(inference.Config{Provider: name, Endpoint: v.Endpoint, APIKey: key})
		if err != nil {
			return nil, errors.New("invalid inference endpoint")
		}
		out[name] = Provider{client, v.Models, hash([]byte(name + "\x00" + v.Endpoint))}
	}
	return out, nil
}

type Agent struct {
	ID       string   `json:"id"`
	Version  int      `json:"version"`
	Name     string   `json:"name"`
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	System   string   `json:"system"`
	Tools    []string `json:"tools"`
	Sandbox  struct {
		Image string `json:"image"`
	} `json:"sandbox"`
}

// ImageBinding records the approved execution target before the first model
// turn. Alias is set only when the allocation API requires the original alias.
type ImageBinding struct {
	Backend, Image, Alias string
}

type Images struct {
	Default string
	Resolve func(string) ImageBinding
}

type Limits struct {
	Steps   int `json:"max_steps"`
	Tokens  int `json:"max_tokens"`
	Timeout int `json:"timeout_s"`
}
type Usage struct {
	Steps  int `json:"steps"`
	Tokens int `json:"tokens"`
}
type Event struct {
	Seq  int       `json:"seq"`
	Type string    `json:"type"`
	At   time.Time `json:"at"`
	Data M         `json:"data"`
}
type operation struct {
	ID, Digest, Command, Rationale string
	Call                           inference.Call
	Generation                     int
	CancelSent                     bool
}
type uncertainty struct{ ID, Digest, Tool, Path string }
type Session struct {
	ID, Principal, State, Policy, Box, Binding string
	Agent                                      Agent
	Target                                     ImageBinding
	Limits                                     Limits
	Usage                                      Usage
	Deadline                                   time.Time
	Events                                     []Event
	History                                    []inference.Message
	Pending                                    []operation
	Issues                                     []uncertainty
	Epoch, Generation, SummaryThrough          int
	Flight                                     *Task
	Termination, Deleting                      string
	Ready                                      bool
	Stop, Interrupt                            bool
	Messages                                   []string
	Approved, Await, Original                  string
	ApprovalUntil                              time.Time
}
type State struct {
	Agents   map[string]Agent
	Sessions map[string]*Session
}
type Actor struct {
	ID      string
	Admin   bool
	Allowed func(scope string) bool
}

func (a Actor) canUse(tools []string) bool {
	if a.Admin {
		return true
	}
	if a.Allowed == nil || !a.Allowed("agents") || !a.Allowed("read") {
		return false
	}
	if len(tools) > 0 && (!a.Allowed("create") || !a.Allowed("destroy") || !a.Allowed("export")) {
		return false
	}
	for _, t := range tools {
		if t == "sandbox_run" && !a.Allowed("exec") || t != "sandbox_run" && !a.Allowed("files") || t == "sandbox_write_file" && !a.Allowed("upload") {
			return false
		}
	}
	return true
}
func id(prefix string) string {
	var b [16]byte
	rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}
func hash(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func now() time.Time          { return time.Now().UTC() }
func encode(v any) []byte     { b, _ := json.Marshal(v); return b }
func decode(raw []byte, v any) bool {
	if !json.Valid(raw) || bytes.Contains(raw, []byte(`\u0000`)) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil
}
func (s *Session) event(kind string, m M) int {
	n := len(s.Events) + 1
	s.Events = append(s.Events, Event{n, kind, now(), m})
	return n
}
func (s *Session) view() M {
	return M{"id": s.ID, "session_id": s.ID, "agent_id": s.Agent.ID, "version": s.Agent.Version, "recovery_policy": s.Policy, "state": s.State, "status": s.State, "next_seq": len(s.Events) + 1, "sandbox_id": s.Box, "generation": s.Generation, "usage": s.Usage, "limits": s.Limits, "deadline": s.Deadline, "awaiting_operation": s.Await, "owner_epoch": s.Epoch}
}
func resultError(status int, code string) (int, M) { return status, M{"code": code} }

var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")

func (st *State) Handle(providers Providers, actor Actor, method string, parts []string, query url.Values, raw []byte, images Images) (int, M) {
	if !actor.canUse(nil) {
		return resultError(403, "forbidden")
	}
	if len(parts) > 3 || len(parts) == 0 {
		return resultError(404, "not_found")
	}
	if len(raw) > 128<<10 {
		return resultError(413, "body_limit")
	}
	if st.Agents == nil {
		st.Agents = map[string]Agent{}
	}
	if st.Sessions == nil {
		st.Sessions = map[string]*Session{}
	}
	if parts[0] == "agents" {
		if len(parts) == 1 && method == "POST" {
			var a Agent
			if !decode(raw, &a) || a.ID != "" || a.Version != 0 || !namePattern.MatchString(a.Name) || len(a.System) > 16384 || inference.ValidateTools(a.Tools) != nil {
				return resultError(400, "invalid_agent")
			}
			p, ok := providers[a.Provider]
			if !ok || !slices.Contains(p.Models, a.Model) {
				return resultError(409, "model_unavailable")
			}
			if !actor.canUse(a.Tools) {
				return resultError(403, "forbidden")
			}
			if a.Sandbox.Image == "" {
				a.Sandbox.Image = images.Default
			}
			if !namePattern.MatchString(a.Sandbox.Image) {
				return resultError(400, "invalid_image")
			}
			a.ID = id("agent")
			a.Version = 1
			st.Agents[a.ID] = a
			return 201, M{"id": a.ID, "version": a.Version}
		}
		if len(parts) == 2 && method == "GET" {
			a, ok := st.Agents[parts[1]]
			if !ok || query.Get("version") != "" && query.Get("version") != "1" {
				return resultError(404, "not_found")
			}
			var m M
			_ = json.Unmarshal(encode(a), &m)
			return 200, m
		}
	} else if parts[0] == "sessions" {
		if len(parts) == 1 && method == "POST" {
			v := struct {
				Agent   string `json:"agent_id"`
				Version int    `json:"version"`
				Message string `json:"message"`
				Policy  string `json:"recovery_policy"`
				Limits  Limits `json:"limits"`
			}{Policy: "verify_first", Limits: Limits{12, 32768, 300}}
			if !decode(raw, &v) || !slices.Contains([]string{"verify_first", "require_approval", "model_decides"}, v.Policy) || strings.TrimSpace(v.Message) == "" || len(v.Message) > 16384 || v.Limits.Timeout < 1 || v.Limits.Timeout > 3600 || v.Limits.Steps < 1 || v.Limits.Steps > 64 || v.Limits.Tokens < 1 || v.Limits.Tokens > 1048576 {
				return resultError(400, "invalid_session")
			}
			a, ok := st.Agents[v.Agent]
			if !ok || v.Version != 0 && v.Version != a.Version {
				return resultError(404, "not_found")
			}
			provider, ok := providers[a.Provider]
			if !ok || !slices.Contains(provider.Models, a.Model) {
				return resultError(409, "model_unavailable")
			}
			if !actor.canUse(a.Tools) {
				return resultError(403, "forbidden")
			}
			active := 0
			for _, s := range st.Sessions {
				if s.State != "terminated" {
					active++
				}
			}
			if active >= 32 {
				return resultError(429, "session_limit")
			}
			var target ImageBinding
			if len(a.Tools) > 0 {
				if images.Resolve != nil {
					target = images.Resolve(a.Sandbox.Image)
				}
				if target.Image == "" || target.Backend == "" {
					return resultError(409, "image_unavailable")
				}
			}
			s := &Session{ID: id("ses"), Principal: actor.ID, Agent: a, Target: target, Binding: provider.Fingerprint, State: "running", Policy: v.Policy, Limits: v.Limits, Deadline: now().Add(time.Duration(v.Limits.Timeout) * time.Second)}
			s.event("created", M{"agent_id": a.ID, "version": a.Version, "recovery_policy": v.Policy})
			s.user(v.Message)
			st.Sessions[s.ID] = s
			return 202, s.view()
		}
		if len(parts) >= 2 {
			s := st.Sessions[parts[1]]
			if s == nil || !actor.Admin && s.Principal != actor.ID {
				return resultError(404, "not_found")
			}
			if !actor.canUse(s.Agent.Tools) {
				return resultError(403, "forbidden")
			}
			if len(parts) == 2 {
				switch method {
				case "GET":
					return 200, s.view()
				case "DELETE":
					if s.Termination == "" {
						s.Termination = id("op")
						if s.State == "terminated" {
							return 202, M{"operation_id": s.Termination, "id": s.ID, "state": s.State}
						}
						s.Interrupt = true
						s.Stop = true
						s.event("termination_requested", M{"operation_id": s.Termination})
						s.State = "rescheduling"
					}
					return 202, M{"operation_id": s.Termination, "id": s.ID, "state": s.State}
				}
			}
			if len(parts) == 3 && parts[2] == "events" {
				if method == "GET" {
					n := 0
					if v := query.Get("after_seq"); v != "" {
						i, err := strconv.Atoi(v)
						if err != nil || i < 0 {
							return resultError(400, "invalid_cursor")
						}
						n = i
					}
					return 200, M{"items": s.Events[min(n, len(s.Events)):], "next_seq": len(s.Events) + 1, "state": s.State}
				}
				if method == "POST" {
					return s.accept(raw)
				}
			}
		}
	}
	return resultError(404, "not_found")
}
func (s *Session) user(text string) int {
	s.Messages = append(s.Messages, text)
	return s.event("user_message", M{"message": text})
}
func (s *Session) accept(raw []byte) (int, M) {
	if s.Stop || s.State == "terminated" || !now().Before(s.Deadline) {
		return resultError(409, "session_closed")
	}
	if s.Interrupt {
		return resultError(409, "interrupt_pending")
	}
	var v struct {
		Message    string `json:"message"`
		Interrupt  bool   `json:"interrupt"`
		Resolution *struct {
			ID                 string `json:"operation_id"`
			Original           string `json:"original_operation_id"`
			Decision, Evidence string
		} `json:"resolution"`
	}
	if !decode(raw, &v) {
		return resultError(400, "invalid_event")
	}
	var seq int
	switch {
	case v.Interrupt && v.Message == "" && v.Resolution == nil:
		s.Interrupt = true
		s.State = "rescheduling"
		seq = s.event("interrupt", M{})
	case !v.Interrupt && v.Resolution == nil && strings.TrimSpace(v.Message) != "" && len(v.Message) <= 16384:
		if len(s.Messages) >= 8 || len(s.Events) > 512 || s.Await != "" {
			return resultError(409, "session_busy")
		}
		seq = s.user(v.Message)
		s.State = "running"
	case !v.Interrupt && v.Message == "" && v.Resolution != nil:
		r := v.Resolution
		if s.Await == "" || r.ID != s.Await || (r.Original != "" && r.Original != s.Original) || (len(s.Issues) > 1 && r.Original == "") || !now().Before(s.ApprovalUntil) || strings.TrimSpace(r.Evidence) == "" || len(r.Evidence) > 2048 {
			return resultError(409, "resolution_invalid")
		}
		if r.Decision != "deny" && !(s.Policy == "verify_first" && (r.Decision == "present" || r.Decision == "absent")) && !(s.Policy == "require_approval" && r.Decision == "approve") {
			return resultError(400, "invalid_decision")
		}
		seq = s.event("resolution", M{"operation_id": r.ID, "original_operation_id": s.Original, "decision": r.Decision, "evidence": r.Evidence})
		if r.Decision == "approve" {
			s.Approved = s.Await
		}
		if r.Decision == "present" || r.Decision == "absent" {
			s.Issues = slices.DeleteFunc(s.Issues, func(i uncertainty) bool { return i.ID == s.Original })
		}
		s.Await = ""
		s.Original = ""
		s.State = "running"
		if r.Decision == "present" || r.Decision == "deny" {
			s.toolResult(M{"state": "skipped", "reason": r.Decision, "evidence": r.Evidence})
		}
	default:
		return resultError(400, "invalid_event")
	}
	return 200, M{"seq": seq, "state": s.State}
}
