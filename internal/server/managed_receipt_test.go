package server

import (
	"strings"
	"testing"

	"boxmyagent/internal/agent"
)

// Stop after the lease commits but before the agent records its result.
// Public API clients may legitimately use the same idempotency-key text.
func TestManagedReceiptIsolation(t *testing.T) {
	for _, stage := range []string{"allocation", "write", "write_mismatch", "expired", "malformed", "missing", "exact"} {
		t.Run(stage, func(t *testing.T) {
			s, token := freshServer(t)
			s.Models = agent.Providers{"openai": {Client: simulatedModel{}, Models: []string{"fixture"}, Fingerprint: "local"}}
			a := invoke(t, s, token, "POST", "agents", "register", M{"name": "test", "provider": "openai", "model": "fixture", "tools": []string{"sandbox_write_file"}}, 201)
			sID := invoke(t, s, token, "POST", "sessions", "create", M{"agent_id": a["id"], "message": "write once"}, 202)["id"].(string)
			p := s.projects["one"]
			claim := func() agent.Task {
				task, ok := p.Managed.Next(s.Models, func(id string) agent.Actor { return actor(p.Keys[id]) })
				if !ok {
					t.Fatal("expected task")
				}
				if err := s.save(p); err != nil {
					t.Fatal(err)
				}
				return task
			}
			s.runTask(p, claim())
			task := claim()
			if task.Kind != "allocate" {
				t.Fatal(task.Kind)
			}
			if stage == "allocation" {
				invoke(t, s, token, "POST", "sandboxes", task.ID, M{"name": "user-work", "disk_mb": 128}, 202)
			} else {
				s.runTask(p, task)
				s.runTask(p, claim())
				task = claim()
				if task.Kind != "write" {
					t.Fatal(task.Kind)
				}
				if stage == "write" {
					invoke(t, s, token, "PUT", task.Path, task.ID, M{"text": "independent user write"}, 200, "If-Match", `"1"`)
				} else if stage != "missing" {
					r := task.HTTP(s.ctx)
					path := strings.TrimPrefix(r.URL.Path, "/v1/")
					q := &request{Server: s, r: r, p: p, k: p.Keys[task.Principal], rid: id("req"), method: task.Method, path: path, route: strings.Split(path, "/"), body: task.Body, data: M{}, status: 200, sessionTask: &task}
					q.process()
					if q.status != 200 {
						t.Fatal(q.status)
					}
					if stage != "exact" {
						update := map[string]string{
							"write_mismatch": "UPDATE retries SET hash='unrelated' WHERE project=? AND scope=?",
							"expired":        "UPDATE retries SET expiry=0 WHERE project=? AND scope=?",
							"malformed":      "UPDATE retries SET result='null' WHERE project=? AND scope=?",
						}[stage]
						res, err := s.db.Exec(update, p.ID, q.scope)
						if err != nil {
							t.Fatal(err)
						}
						if n, _ := res.RowsAffected(); n != 1 {
							t.Fatal("missing receipt")
						}
					}
				}
			}
			cfg := s.Config
			s.Close()
			var err error
			s, err = open(cfg, testProvider())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err = s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			p = s.projects["one"]
			lookup := claim()
			if !lookup.Lookup || lookup.ID != task.ID {
				t.Fatal("repeated mutation instead of looking up its receipt")
			}
			s.runTask(p, lookup)
			session := p.Managed.Sessions[sID]
			if stage == "allocation" {
				if session.Box != "" || !session.Stop || len(p.Boxes) != 1 {
					t.Fatal("session adopted an unrelated public sandbox")
				}
				return
			}
			result := session.History[len(session.History)-1]
			if result.Role != "tool" {
				t.Fatal(result.Role)
			}
			if stage == "exact" {
				if !strings.Contains(result.Content, `"state":"succeeded"`) {
					t.Fatal("lost exact receipt", result.Content)
				}
			} else if !strings.Contains(result.Content, `"outcome":"unknown"`) || !strings.Contains(result.Content, `"retry_safe":false`) {
				t.Fatal("accepted an unverified write receipt", result.Content)
			}
		})
	}
}
