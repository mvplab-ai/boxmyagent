package server

import (
	"boxmyagent/internal/gateway"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

func (q *request) admin() any {
	p, m := q.p, q.data
	if len(q.route) > 2 {
		missing()
	}
	name := q.part(1)
	switch q.part(0) {
	case "health", "backends":
		if name != "" || q.method != "GET" {
			missing()
		}
		ok := q.engine.check(q.Backend) == nil
		if q.Backend == "kubernetes" {
			ok = ok && q.claims != nil && q.claims.CheckProject(p.ID, q.Images[q.Image]) == nil
		}
		var cards []string
		if ok && q.k.has("gpu") {
			cards = q.gpuIDs(q.Images[q.Image])
		}
		backend := M{"name": q.Backend, "available": ok, "isolation": isolation(q.Backend), "fork_modes": []string{"files"}, "snapshot_kinds": []string{"files"}, "egress": q.Egress && ok, "full_fork": false, "gpu": len(cards) > 0, "gpu_count": len(cards), "process_suspend": false, "persistent_storage": true}
		if ok && q.mayClone() {
			backend["fork_modes"] = []string{"files", "full"}
			backend["full_fork"] = true
		}
		items := []M{backend}
		if q.Backend != "firecracker" {
			items = append(items, M{"name": "firecracker", "available": false, "full_fork": false, "reason": "dedicated KVM host and private supervisor required"})
		}
		if q.Backend != "kubernetes" {
			items = append(items, M{"name": "kubernetes", "available": false, "reason": "qualified project configuration required"})
		}
		if q.path == "backends" {
			return M{"items": items}
		}
		resp := M{"ok": ok, "protocol": "v1", "version": "v1", "backends": items, "project": p.ID, "principal_id": q.k.ID, "scopes": q.k.Scopes, "tools": q.k.Tools, "sandbox_ids": q.k.Boxes, "expires_at": q.k.Expires, "default_image": q.Image, "limits": q.limits(p.ID)}
		if info, yes := q.claims.(projectIdentity); yes && ok && q.k.has("admin") {
			if identity, err := info.Binding(p.ID, q.Images[q.Image]); err == nil {
				resp["kubernetes"] = identity
			}
		}
		return resp
	case "audit":
		q.require("admin")
		if q.method != "GET" || name != "" {
			missing()
		}
		rows, e := q.db.Query("SELECT entry FROM audit WHERE project=? ORDER BY seq DESC LIMIT 1000", p.ID)
		check(e)
		defer rows.Close()
		var items = []M{}
		filter := q.r.URL.Query()
		for rows.Next() {
			var b []byte
			check(rows.Scan(&b))
			var a M
			check(json.Unmarshal(b, &a))
			if filter.Get("action") != "" && a["action"] != filter.Get("action") || filter.Get("target") != "" && a["target"] != filter.Get("target") || str(a, "at") < filter.Get("since") {
				continue
			}
			items = append(items, a)
		}
		check(rows.Err())
		return M{"items": items}
	case "keys":
		q.require("admin")
		if q.method == "DELETE" && name != "" {
			k := p.Keys[name]
			if k == nil {
				missing()
			}
			k.Revoked = true
			for _, b := range p.Boxes {
				if b.HTTPActor == name && b.Policy.HTTPExpiresAt != nil {
					b.Policy.SetHTTP(nil, b.Policy.PolicyVersion)
					b.HTTPActor = ""
					q.refresh(p, b)
				}
				for n := range b.Policy.Grants {
					if b.Grantors[n] == name {
						b.Policy.Revoke(n)
						q.refresh(p, b)
					}
				}
			}
			return q.empty()
		}
		if name != "" {
			missing()
		}
		if q.method == "GET" {
			items := []key{}
			for _, k := range p.Keys {
				x := *k
				x.Hash = ""
				x.SessionHash = ""
				items = append(items, x)
			}
			return M{"items": items}
		}
		if q.method != "POST" {
			missing()
		}
		k := &key{Name: str(m, "name"), Scopes: list(m, "scopes"), Boxes: list(m, "sandbox_ids"), Tools: list(m, "tools")}
		if len(k.Scopes) == 0 || !namePattern.MatchString(k.Name) {
			bad("name and scopes required")
		}
		for _, sc := range k.Scopes {
			if !slices.Contains(strings.Fields("admin agents gpu read exec create export upload files journal stop destroy fork snapshot network http secrets terminal"), sc) {
				bad("unknown scope")
			}
		}
		if k.has("admin") && (len(k.Boxes) > 0 || len(k.Tools) > 0) || k.has("secrets") && len(k.Boxes) > 0 {
			bad("management grants must be project-wide")
		}
		expiry := str(m, "expires_at")
		if expiry == "" {
			expiry = str(m, "expiry")
		}
		if expiry != "" {
			at, e := time.Parse(time.RFC3339, expiry)
			if e != nil || !at.After(now()) {
				bad("use a future RFC3339 expiry")
			}
			k.Expires = &at
		}
		if len(k.Tools) > 0 && (k.Expires == nil || len(k.Boxes) == 0 && !k.has("create")) {
			bad("tool keys require expiry and explicit sandbox IDs or create permission")
		}
		if session := str(m, "session_id"); session != "" {
			if len(k.Tools) == 0 || len(session) > 256 {
				bad("session_id requires a tool grant")
			}
			k.SessionHash = digest([]byte(session))
		}
		for _, tool := range k.Tools {
			if !slices.Contains(strings.Fields("sandbox_status sandbox_create sandbox_run sandbox_output sandbox_cancel sandbox_read_file sandbox_write_file sandbox_list_files sandbox_snapshot sandbox_fork sandbox_stop sandbox_destroy journal_append journal_read"), tool) {
				bad("unknown tool")
			}
		}
		for _, sb := range k.Boxes {
			if p.Boxes[sb] == nil {
				missing()
			}
		}
		token := p.issue(k)
		return M{"id": k.ID, "key": token}
	case "secrets":
		q.require("secrets")
		if name == "" && q.method == "GET" {
			items := []gateway.Secret{}
			for _, x := range p.Secrets {
				x.Ciphertext = ""
				items = append(items, x)
			}
			return M{"items": items}
		}
		if name == "" {
			missing()
		}
		if q.method == "PUT" {
			x, e := gateway.Seal(q.Master, p.ID, name, str(m, "value"), list(m, "allowed_hosts"), list(m, "allowed_headers"))
			if e != nil {
				bad(e.Error())
			}
			p.Secrets[name] = x
		} else if q.method == "DELETE" {
			delete(p.Secrets, name)
		} else {
			missing()
		}
		for _, b := range p.Boxes {
			if b.Policy.Revoke(name) {
				q.refresh(p, b)
			}
		}
		if q.method == "DELETE" {
			return q.empty()
		}
		x := p.Secrets[name]
		x.Ciphertext = ""
		return x
	}
	missing()
	return nil
}
func (s *Server) refresh(p *project, b *box) {
	// Invalidate flows before exposing an updated policy. A restart always
	// clears grants. The live gateway independently enforces absolute expiry.
	if v := s.proxy[b.ID]; v != nil {
		v.Update(b.Policy, p.Secrets)
	}
}
func (q *request) policy(b *box) any {
	m := q.data
	if b.State != "running" {
		conflict("not_running")
	}
	if v := number(m, "policy_version", b.Policy.PolicyVersion); v != b.Policy.PolicyVersion {
		conflict("policy_changed")
	}
	switch q.part(2) {
	case "network":
		q.require("network")
		if q.method != "PUT" {
			missing()
		}
		if m["http_hosts"] != nil || m["http_expires_at"] != nil {
			bad("use http-exception")
		}
		if str(m, "network") != "none" && (q.proxy[b.ID] == nil || len(b.GPU) > 0 || b.SessionOwned) {
			conflict("network_denied")
		}
		if err := b.Policy.SetNetwork(str(m, "network"), list(m, "allowed_hosts")); err != nil {
			bad(err.Error())
		}
	case "http-exception":
		q.require("http")
		if q.method != "PUT" {
			missing()
		}
		if m["http_hosts"] == nil || m["policy_version"] == nil {
			bad("http_hosts and policy_version required")
		}
		if err := b.Policy.SetHTTP(list(m, "http_hosts"), number(m, "policy_version", 0)); err != nil {
			fail(409, "http_denied", err.Error())
		}
		b.HTTPActor = q.k.ID
		if q.k.Expires != nil && b.Policy.HTTPExpiresAt != nil && q.k.Expires.Before(*b.Policy.HTTPExpiresAt) {
			b.Policy.HTTPExpiresAt = q.k.Expires
		}
		q.audit(q.p.ID, M{"action": "http-exception", "target": b.ID, "generation": b.Generation, "actor": q.k.ID, "hosts": b.Policy.HTTPHosts, "deadline": b.Policy.HTTPExpiresAt, "request_id": q.rid})
	case "grants":
		q.require("admin")
		name := q.part(3)
		if name == "" {
			missing()
		}
		if q.method == "PUT" {
			var g gateway.Grant
			if json.Unmarshal(q.body, &g) != nil {
				bad("invalid grant")
			}
			if q.k.Expires != nil && g.ExpiresAt.After(*q.k.Expires) {
				bad("grant would outlive issuer")
			}
			if err := b.Policy.Grant(name, g, q.p.Secrets[name], b.Generation); err != nil {
				bad(err.Error())
			}
			if b.Grantors == nil {
				b.Grantors = map[string]string{}
			}
			b.Grantors[name] = q.k.ID
		} else if q.method == "DELETE" {
			b.Policy.Revoke(name)
		} else {
			missing()
		}
	}
	// A failed commit must never open new flows.
	if e := q.save(q.p); e != nil {
		q.disconnect(b)
		check(e)
	}
	q.refresh(q.p, b)
	if q.method == "DELETE" {
		return q.empty()
	}
	if q.part(2) == "grants" {
		return b.Policy.Grants[q.part(3)]
	}
	result := b.Policy
	result.Grants = nil
	return result
}
