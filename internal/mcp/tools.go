package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type tool struct{ name, scopes, description, required, optional string }

var catalog = []tool{
	{"sandbox_create", "create", "Create a new offline sandbox from the default image.", "", "name"},
	{"sandbox_status", "", "Read current sandbox state, policy and recovery details.", "sandbox_id", ""},
	{"sandbox_run", "exec export", "Run argv against remote files. Wait up to wait_s seconds, default 10. No local upload.", "sandbox_id argv", "generation timeout wait_s"},
	{"sandbox_output", "export", "Read command status and bounded output after the selected cursor.", "command_id", "after_seq"},
	{"sandbox_cancel", "exec", "Request termination. Check pending before assuming termination.", "command_id", ""},
	{"sandbox_read_file", "files export", "Read a workspace text file up to 256 KiB.", "sandbox_id path", "generation"},
	{"sandbox_write_file", "files upload", "Write UTF-8 text, optionally checking the current hash.", "sandbox_id path content", "generation expected_hash"},
	{"sandbox_list_files", "files", "List workspace files.", "sandbox_id", "generation path recursive"},
	{"sandbox_snapshot", "snapshot export", "Capture a snapshot of the requested kind.", "sandbox_id kind", "generation"},
	{"sandbox_fork", "fork export", "Create children with an explicit mode. Children start offline without grants.", "sandbox_id mode count", "generation"},
	{"sandbox_stop", "stop", "Stop the sandbox and retain workspace files.", "sandbox_id", "generation"},
	{"sandbox_destroy", "destroy", "Destroy the named sandbox and remove its workspace.", "sandbox_id", "generation"},
	{"journal_append", "journal", "Append a JSON value to the sandbox journal.", "sandbox_id value", "generation key"},
	{"journal_read", "journal", "Read journal progress and recovery details.", "sandbox_id", "after_seq key"},
}

var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,128}$")

func fieldSchema(k string) object {
	switch k {
	case "argv":
		return object{"type": "array", "items": object{"type": "string"}, "minItems": 1}
	case "value":
		return object{}
	case "mode":
		return object{"type": "string", "enum": []string{"files", "full"}}
	case "kind":
		return object{"type": "string", "enum": []string{"memory", "disk", "files"}}
	case "recursive":
		return object{"type": "boolean"}
	case "generation", "count", "timeout":
		return object{"type": "integer", "minimum": 1}
	case "after_seq":
		return object{"type": "integer", "minimum": 0}
	case "wait_s":
		return object{"type": "integer", "minimum": 0, "maximum": 30}
	default:
		return object{"type": "string"}
	}
}

// Reject a partial grant before performing a write that cannot be followed.
func (t tool) allowed(names, scopes []string) bool {
	if !slices.Contains(names, t.name) || !slices.Contains(scopes, "read") {
		return false
	}
	for _, scope := range strings.Fields(t.scopes) {
		if !slices.Contains(scopes, scope) {
			return false
		}
	}
	return true
}

func (t tool) schema() object {
	props := object{}
	for _, k := range strings.Fields(t.required + " " + t.optional) {
		props[k] = fieldSchema(k)
	}
	return object{"name": t.name, "description": t.description, "inputSchema": object{"type": "object",
		"properties": props, "required": strings.Fields(t.required), "additionalProperties": false}}
}
func (t tool) valid(args object) bool {
	required := strings.Fields(t.required)
	for _, k := range required {
		if _, ok := args[k]; !ok {
			return false
		}
	}
	for k, v := range args {
		if !slices.Contains(required, k) && !slices.Contains(strings.Fields(t.optional), k) {
			return false
		}
		field := fieldSchema(k)
		switch field["type"] {
		case "array":
			a, ok := v.([]any)
			if !ok || len(a) == 0 || a[0] == "" {
				return false
			}
			for _, x := range a {
				if _, ok := x.(string); !ok {
					return false
				}
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return false
			}
		case "integer":
			n, ok := v.(float64)
			if !ok || n != float64(int(n)) || int(n) < field["minimum"].(int) || (k == "wait_s" && n > 30) {
				return false
			}
		case "string":
			s, ok := v.(string)
			if !ok {
				return false
			}
			if vals, ok := field["enum"].([]string); ok && !slices.Contains(vals, s) {
				return false
			}
			if (k == "sandbox_id" || k == "command_id") && !identifier.MatchString(s) {
				return false
			}
			if k == "path" && (!fs.ValidPath(s) || strings.Contains(s, "\\")) {
				return false
			}
		}
	}
	return true
}

func number(m object, k string) int { n, _ := m[k].(float64); return int(n) }
func finished(v any) bool {
	state, _ := v.(string)
	return slices.Contains([]string{"succeeded", "failed", "cancelled", "interrupted", "timed_out", "exited", "completed"}, state)
}
func bounded(m object) object {
	items, _ := m["items"].([]any)
	total := 0
	for i, item := range items {
		b, _ := json.Marshal(item)
		total += len(b)
		if total > 256<<10 {
			m["truncated"] = true
			m["items"] = items[:i]
			break
		}
		if e, ok := item.(map[string]any); ok {
			m["after_seq"] = e["seq"]
		}
	}
	return m
}

func (s *server) call(ctx context.Context, tool, key string, a, h object) (object, error) {
	id, _ := a["sandbox_id"].(string)
	cmd, _ := a["command_id"].(string)
	base := "/sandboxes/" + id
	get := func(path string) (object, error) { return s.request(ctx, tool, key, "GET", path, nil, 0) }
	poll := func(path string, seconds int) (object, error) {
		deadline := time.Now().Add(time.Duration(seconds) * time.Second)
		for {
			m, err := get(path)
			if err != nil || finished(m["state"]) || !time.Now().Before(deadline) {
				return m, err
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(150 * time.Millisecond):
			}
		}
	}
	includeHealth := func(m object) object {
		for _, k := range []string{"backends", "limits", "default_image"} {
			if h[k] != nil {
				m[k] = h[k]
			}
		}
		return m
	}
	var box object
	if id != "" {
		var err error
		box, err = get(base)
		if err != nil {
			return nil, err
		}
		if box["id"] != id || number(box, "generation") < 1 {
			return nil, errors.New("sandbox identity unavailable")
		}
	}
	gen := number(a, "generation")
	if gen == 0 {
		gen = number(box, "generation")
	}
	api := func(method, path string, body any) (object, error) {
		m, err := s.request(ctx, tool, key, method, path, body, gen)
		var apiErr *apiError
		if id != "" && errors.As(err, &apiErr) {
			failure, _ := apiErr.body["error"].(map[string]any)
			if failure["code"] == "generation_changed" {
				if current, e := get(base); e == nil {
					apiErr.body["generation"] = current["generation"]
					apiErr.body["last_recovery"] = current["last_recovery"]
				}
			}
		}
		return m, err
	}
	pick := func(keys ...string) object {
		m := object{}
		for _, k := range keys {
			if v, ok := a[k]; ok {
				m[k] = v
			}
		}
		return m
	}
	query := func(keys ...string) string {
		q := url.Values{}
		for k, v := range pick(keys...) {
			q.Set(k, fmt.Sprint(v))
		}
		return q.Encode()
	}
	var result object
	var err error
	switch tool {
	case "sandbox_status":
		return includeHealth(box), nil
	case "sandbox_create":
		result, err = api("POST", "/sandboxes", pick("name"))
	case "sandbox_run", "sandbox_output":
		wait := 0
		if tool == "sandbox_run" {
			accepted, err := api("POST", base+"/commands", pick("argv", "timeout"))
			if err != nil {
				return nil, err
			}
			cmd, _ = accepted["id"].(string)
			if !identifier.MatchString(cmd) {
				return nil, errors.New("missing accepted command ID")
			}
			wait = 10
			if a["wait_s"] != nil {
				wait = number(a, "wait_s")
			}
		}
		path := "/commands/" + cmd
		status, err := poll(path, wait)
		if err != nil {
			return nil, withID(err, "command_id", cmd)
		}
		status["command_id"] = cmd
		if !finished(status["state"]) {
			status["pending"] = true
		}
		out, err := get(path + "/output?after_seq=" + strconv.Itoa(number(a, "after_seq")))
		if err != nil {
			return nil, withID(err, "command_id", cmd)
		}
		status["output"] = bounded(out)
		if status["state"] == "interrupted" {
			if boxID, ok := status["sandbox_id"].(string); ok && identifier.MatchString(boxID) {
				if current, e := get("/sandboxes/" + boxID); e == nil {
					status["last_recovery"] = current["last_recovery"]
				}
			}
		}
		return status, nil
	case "sandbox_cancel":
		path := "/commands/" + cmd
		if _, err := api("POST", path+"/signal", object{"signal": "terminate"}); err != nil {
			return nil, err
		}
		m, err := poll(path, 2)
		if err != nil {
			return nil, withID(err, "command_id", cmd)
		}
		m["pending"] = !finished(m["state"])
		return m, nil
	case "sandbox_read_file":
		return api("GET", base+"/files?"+query("path"), nil)
	case "sandbox_write_file":
		return api("PUT", base+"/files?"+query("path", "expected_hash"), []byte(a["content"].(string)))
	case "sandbox_list_files":
		return api("GET", base+"/files/list?"+query("path", "recursive"), nil)
	case "sandbox_snapshot":
		result, err = api("POST", base+"/snapshots", pick("kind"))
	case "sandbox_fork":
		result, err = api("POST", base+"/fork", pick("mode", "count"))
	case "sandbox_stop":
		result, err = api("POST", base+"/stop", object{})
	case "sandbox_destroy":
		result, err = api("DELETE", base, nil)
	case "journal_append":
		return api("POST", base+"/journal", pick("key", "value"))
	case "journal_read":
		m, err := api("GET", base+"/journal?"+query("after_seq", "key"), nil)
		if err == nil {
			m["last_recovery"] = box["last_recovery"]
		}
		return m, err
	default:
		return nil, errors.New("unsupported tool")
	}
	if err != nil {
		return nil, err
	}
	op, _ := result["operation_id"].(string)
	if !identifier.MatchString(op) {
		return nil, errors.New("missing lifecycle operation ID")
	}
	state, err := poll("/operations/"+op, 10)
	if err != nil {
		return nil, withID(err, "operation_id", op)
	}
	result["operation"] = state
	if tool == "sandbox_fork" {
		result["warning"] = "Children start offline. Review copied credentials and pending work before enabling network."
	}
	if tool == "sandbox_create" {
		includeHealth(result)
		if id, ok := result["id"].(string); ok && identifier.MatchString(id) && state["state"] == "succeeded" {
			created, err := get("/sandboxes/" + id)
			if err != nil {
				return nil, withID(err, "sandbox_id", id)
			}
			result["sandbox"] = created
		}
	}
	return result, nil
}

func withID(err error, k, id string) error {
	var e *apiError
	if !errors.As(err, &e) {
		e = &apiError{object{"error": object{"code": "adapter_error", "message": err.Error()}}}
	}
	e.body[k] = id
	return e
}
