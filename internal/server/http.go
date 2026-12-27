package server

import (
	"boxmyagent/internal/agent"
	"bytes"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type fault struct {
	status        int
	code, message string
}

func fail(status int, code, msg string) { panic(fault{status, code, msg}) }
func bad(msg string)                    { fail(400, "invalid_request", msg) }
func deny()                             { fail(403, "forbidden", "grant does not cover this action and resource") }
func missing()                          { fail(404, "not_found", "resource unavailable") }
func conflict(code string)              { fail(409, code, "inspect the current sandbox state before retrying") }
func check(e error) {
	if e != nil {
		fail(503, "storage_unavailable", "check controller storage and logs")
	}
}

type request struct {
	sessionTask *agent.Task
	*Server
	r                                                   *http.Request
	p                                                   *project
	k                                                   *key
	target, rid, tool, path, method, scope, fingerprint string
	body                                                []byte
	data                                                M
	route                                               []string
	status                                              int
	pending                                             bool
	result                                              any
	stream                                              func(http.ResponseWriter)
}

func (q *request) require(scopes ...string) {
	for _, sc := range scopes {
		if !q.k.has(sc) {
			deny()
		}
	}
}
func (q *request) allow(b *box) {
	if b == nil {
		missing()
	}
	if !q.k.access(b) {
		deny()
	}
	q.target = b.ID
}
func (q *request) guard(b *box) {
	if h, ok := q.r.Header["If-Match"]; ok && (len(h) != 1 || h[0] != fmt.Sprintf("\"%d\"", b.Generation)) {
		fail(412, "generation_changed", "refresh sandbox identity and inspect recovery")
	}
}
func (q *request) resolve(v string) *box {
	b := q.p.Boxes[v]
	if b == nil && v != "" {
		for _, x := range q.p.Boxes {
			if x.Name == v && x.State != "destroyed" {
				b = x
				break
			}
		}
	}
	q.allow(b)
	q.guard(b)
	return b
}
func str(m M, k string) string {
	if m[k] == nil {
		return ""
	}
	v, ok := m[k].(string)
	if !ok {
		bad("expected string for " + k)
	}
	return v
}
func number(m M, k string, d int) int {
	if m[k] == nil {
		return d
	}
	f, ok := m[k].(float64)
	if !ok || f != float64(int(f)) || f > 1<<31 || f < 0 {
		bad("expected nonnegative integer for " + k)
	}
	return int(f)
}
func boolean(m M, k string, d bool) bool {
	if m[k] == nil {
		return d
	}
	v, ok := m[k].(bool)
	if !ok {
		bad("expected boolean for " + k)
	}
	return v
}
func list(m M, k string) []string {
	var a []string
	if m[k] != nil && json.Unmarshal(encode(m[k]), &a) != nil {
		bad("expected string array for " + k)
	}
	return a
}
func obj(m M, k string) M {
	if m[k] == nil {
		return M{}
	}
	v, ok := m[k].(M)
	if !ok {
		bad("expected object for " + k)
	}
	return v
}
func (q *request) part(i int) string {
	if len(q.route) > i {
		return q.route[i]
	}
	return ""
}
func (q *request) accepted(result any) any { q.status = 202; return result }
func (q *request) empty() any              { q.status = 204; return nil }
func (q *request) auth() {
	if q.sessionTask != nil {
		if !q.p.Managed.CanSend(*q.sessionTask, actor(q.k)) {
			deny()
		}
		if q.part(0) == "sandboxes" && q.part(1) != "" && !q.sessionTask.Lookup {
			b := q.p.Boxes[q.part(1)]
			if b == nil || b.Policy.Network != "none" || len(b.GPU) > 0 {
				deny()
			}
		}
		return
	}
	a := q.r.Header.Values("Authorization")
	if len(a) == 1 && strings.HasPrefix(a[0], "Bearer ") {
		hash := digest([]byte(a[0][7:]))
		for _, p := range q.projects {
			for _, k := range p.Keys {
				if k.valid() && subtle.ConstantTimeCompare([]byte(k.Hash), []byte(hash)) == 1 {
					q.p = p
					q.k = k
					break
				}
			}
		}
	}
	if q.k == nil {
		fail(401, "unauthorized", "a valid bearer key is required")
	}
	if q.k.SessionHash != "" && subtle.ConstantTimeCompare([]byte(q.k.SessionHash), []byte(digest([]byte(q.r.Header.Get("X-Boxmyagent-Session"))))) != 1 {
		deny()
	}
	if len(q.k.Tools) > 0 && q.path != "health" {
		if !slices.Contains(q.k.Tools, q.tool) || !toolRoute(q.tool, q.method, q.route) {
			deny()
		}
	}
}
func toolRoute(t, m string, path []string) bool {
	if len(path) < 1 {
		return false
	}
	root := path[0]
	action := ""
	if len(path) > 2 {
		action = path[2]
	}
	if m == "GET" && len(path) == 2 {
		switch root {
		case "sandboxes":
			return true
		case "operations":
			return slices.Contains([]string{"sandbox_create", "sandbox_stop", "sandbox_destroy", "sandbox_fork", "sandbox_snapshot"}, t)
		case "commands":
			return slices.Contains([]string{"sandbox_run", "sandbox_output", "sandbox_cancel"}, t)
		}
	}
	if root == "commands" {
		return (m == "GET" && action == "output" && (t == "sandbox_output" || t == "sandbox_run")) || (m == "POST" && action == "signal" && t == "sandbox_cancel")
	}
	if root != "sandboxes" {
		return false
	}
	switch t {
	case "sandbox_create":
		return m == "POST" && len(path) == 1
	case "sandbox_destroy":
		return m == "DELETE" && len(path) == 2
	case "sandbox_stop":
		return m == "POST" && action == "stop"
	case "sandbox_run":
		return m == "POST" && action == "commands"
	case "sandbox_write_file":
		return m == "PUT" && action == "files"
	case "sandbox_read_file":
		return m == "GET" && action == "files" && len(path) == 3
	case "sandbox_list_files":
		return m == "GET" && action == "files" && len(path) == 4
	case "sandbox_snapshot":
		return m == "POST" && action == "snapshots"
	case "sandbox_fork":
		return m == "POST" && action == "fork"
	case "journal_append":
		return m == "POST" && action == "journal"
	case "journal_read":
		return m == "GET" && action == "journal"
	}
	return false
}

// Persist a marker before an external effect. A crash across the file/SQL
// boundary leaves an explicit unresolved request, never a permission to retry.
func (q *request) retry() bool {
	if q.method == "GET" || q.part(2) == "stdin" || q.part(2) == "sync" && (q.part(3) == "plan" || q.part(3) == "pull") {
		return false
	}
	token := q.r.Header.Get("Idempotency-Key")
	if token == "" || len(token) > 256 {
		bad("supply Idempotency-Key")
	}
	if q.sessionTask != nil {
		var ok bool
		q.scope, q.fingerprint, ok = q.sessionTask.Receipt(q.p.ID)
		if !ok {
			fail(412, "outcome_unknown", "original managed request cannot be verified")
		}
	} else {
		q.scope = digest(encode([]any{q.k.ID, q.method, q.path, token}))
		q.fingerprint = digest(encode([]any{q.r.URL.RawQuery, digest(q.body), q.r.Header["If-Match"], q.tool}))
	}
	var hash string
	var expires int64
	var data []byte
	var status int
	err := q.db.QueryRow("SELECT hash,expiry,status,result,target FROM retries WHERE project=? AND scope=?", q.p.ID, q.scope).Scan(&hash, &expires, &status, &data, &q.target)
	if err == nil {
		if q.sessionTask != nil {
			var saved M
			if hash != q.fingerprint || now().Unix() >= expires || status < 200 || status >= 300 ||
				json.Unmarshal(data, &saved) != nil || saved == nil {
				fail(412, "outcome_unknown", "managed receipt cannot be verified")
			}
		}
		if q.target != "" {
			q.allow(q.p.Boxes[q.target])
		}
		if now().Unix() >= expires {
			fail(410, "retry_expired", "inspect the original operation")
		}
		if hash != q.fingerprint {
			conflict("retry_mismatch")
		}
		if status == 0 {
			conflict("outcome_unknown")
		}
		q.status = status
		q.result = json.RawMessage(data)
		return true
	}
	if !errors.Is(err, sql.ErrNoRows) {
		check(err)
	}
	if q.sessionTask != nil && q.sessionTask.Lookup {
		conflict("outcome_unknown")
	}
	q.rateLimit()
	_, err = q.db.Exec("INSERT INTO retries VALUES (?,?,?,?,0,NULL,'')", q.p.ID, q.scope, q.fingerprint, now().Add(24*time.Hour).Unix())
	check(err)
	q.pending = true
	return false
}
func (q *request) finish() {
	if !q.pending {
		return
	}
	result := q.result
	if q.path == "keys" && q.method == "POST" && q.status < 300 {
		result = M{"id": q.result.(M)["id"]}
	}
	if q.persistReceipt(q.status, result) != nil {
		q.unhealthy = true
	}
}

// A durable admission receipt and its resource reservations must become
// visible together. The synchronous result may supersede it at finish.
func (q *request) persistReceipt(status int, result any) error {
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	update := func(query string, args ...any) error {
		r, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		if n, err := r.RowsAffected(); err != nil || n != 1 {
			return errors.New("incomplete request transaction")
		}
		return nil
	}
	if err = update("UPDATE projects SET doc=? WHERE id=?", encode(q.p), q.p.ID); err != nil {
		return err
	}
	if err = update("UPDATE retries SET status=?,result=?,target=? WHERE project=? AND scope=?", status, encode(result), q.target, q.p.ID, q.scope); err != nil {
		return err
	}
	return tx.Commit()
}
func (q *request) process() {
	defer func() {
		if v := recover(); v != nil {
			f, ok := v.(fault)
			if !ok {
				q.unhealthy = true
				f = fault{500, "internal_error", "internal failure, admission halted"}
			}
			q.status = f.status
			q.result = M{"error": M{"request_id": q.rid, "code": f.code, "message": f.message}}
		}
		if q.k != nil {
			q.finish()
			entry := M{"action": strings.TrimSuffix(q.method+" "+q.part(0)+"/"+q.part(2), "/"), "principal": q.k.ID, "target": q.target, "request_id": q.rid, "result": q.status}
			if b := q.p.Boxes[q.target]; b != nil {
				entry["generation"] = b.Generation
			}
			if m, ok := q.result.(M); ok {
				for _, key := range []string{"operation_id", "command_id", "run_id"} {
					if v, ok := m[key].(string); ok {
						entry[key] = v
					}
				}
			}
			q.audit(q.p.ID, entry)
		}
		if q.unhealthy {
			q.status = 503
			q.result = M{"error": M{"request_id": q.rid, "code": "service_unavailable", "message": "admission halted"}}
			q.stream = nil
		}
	}()
	if q.unhealthy || q.ctx.Err() != nil {
		fail(503, "unavailable", "service stopped")
	}
	if !strings.HasPrefix(q.r.URL.Path, "/v1/") || q.r.URL.RawPath != "" {
		missing()
	}
	for _, part := range q.route {
		if !namePattern.MatchString(part) {
			missing()
		}
	}
	if len(q.route) == 3 && q.part(0) == "sandboxes" && q.part(2) == "sync" {
		missing()
	}
	if len(q.route) > 4 || len(q.route) == 4 && !(q.part(0) == "runs" && q.part(2) == "artifacts" || q.part(0) == "sandboxes" && (q.part(2) == "sync" || q.part(2) == "grants" || q.part(2) == "files" && q.part(3) == "list" && q.method == "GET")) {
		missing()
	}
	q.auth()
	if len(q.body) > 0 && !(q.method == "PUT" && q.part(2) == "files") {
		if json.Unmarshal(q.body, &q.data) != nil || q.data == nil {
			bad("expected a JSON object")
		}
	}
	if q.retry() {
		return
	}
	switch q.part(0) {
	case "agents", "sessions":
		q.result = q.managed()
	case "sandboxes":
		q.result = q.sandboxes()
	case "runs", "commands":
		q.result = q.jobs()
	case "snapshots":
		q.result = q.snapshots()
	case "operations":
		q.require("read")
		if v, ok := q.p.Managed.Operation(q.part(1), actor(q.k)); ok && q.method == "GET" && len(q.route) == 2 {
			q.result = v
			return
		}
		op := q.p.Ops[q.part(1)]
		if op == nil || len(q.route) != 2 || q.method != "GET" {
			missing()
		}
		q.allow(q.p.Boxes[op.Box])
		q.result = q.operationView(op)
	default:
		q.result = q.admin()
	}
}
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := strings.TrimPrefix(r.URL.Path, "/v1/")
	q := &request{Server: s, r: r, rid: id("req"), method: r.Method, path: path, route: strings.Split(path, "/"), tool: r.Header.Get("X-Boxmyagent-Tool"), status: 200, data: M{}}
	w.Header().Set("X-Request-ID", q.rid)
	var err error
	q.body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		http.Error(w, string(encode(M{"error": M{"code": "body_limit", "message": "request too large", "request_id": q.rid}})), 413)
		return
	}
	s.mu.Lock()
	q.process()
	if q.stream != nil {
		s.mu.Unlock()
		q.stream(w)
		return
	}
	data, raw := q.result.([]byte)
	if raw {
		w.Header().Set("Content-Type", "application/octet-stream")
	} else {
		w.Header().Set("Content-Type", "application/json")
		if q.status != 204 {
			data = encode(q.result)
		}
	}
	s.mu.Unlock()
	if q.status == 429 {
		w.Header().Set("Retry-After", "60")
	}
	w.WriteHeader(q.status)
	if len(data) > 0 {
		io.Copy(w, bytes.NewReader(data))
	}
}
func (q *request) cursor(name string) int {
	v := q.r.URL.Query().Get(name)
	if v == "" {
		return 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		bad("invalid " + name)
	}
	return n
}
