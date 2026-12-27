package server

import (
	"strings"
	"testing"

	"boxmyagent/internal/agent"
)

func TestManagedImageThroughSQLiteRestart(t *testing.T) {
	for _, change := range []string{"stable", "digest", "backend"} {
		t.Run(change, func(t *testing.T) {
			s, key := freshServer(t)
			const alias = "reviewed"
			image := "sha256:" + strings.Repeat("a", 64)
			s.Backend = "gvisor"
			s.Images = map[string]string{alias: image}
			s.Models = agent.Providers{"openai": {Client: simulatedModel{}, Models: []string{"fixture"}, Fingerprint: "local"}}
			aid := invoke(t, s, key, "POST", "agents", "register", M{"name": "test", "provider": "openai", "model": "fixture", "tools": []string{"sandbox_write_file"}, "sandbox": M{"image": alias}}, 201)["id"]
			sid := invoke(t, s, key, "POST", "sessions", "session", M{"agent_id": aid, "message": "write once"}, 202)["id"].(string)
			cfg := s.Config
			s.Close()
			switch change {
			case "digest":
				cfg.Images = map[string]string{alias: "sha256:" + strings.Repeat("b", 64)}
			case "backend":
				cfg.Backend = "docker"
			}
			s, err := open(cfg, testProvider())
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			if err = s.Reconcile(); err != nil {
				t.Fatal(err)
			}
			p := s.projects["one"]
			for _, want := range []string{"model", "allocate"} {
				task, ok := p.Managed.Next(s.Models, func(id string) agent.Actor { return actor(p.Keys[id]) })
				if !ok || task.Kind != want {
					t.Fatalf("expected %s, got %s", want, task.Kind)
				}
				if err = s.save(p); err != nil {
					t.Fatal(err)
				}
				s.runTask(p, task)
			}
			sess := p.Managed.Sessions[sid]
			if change != "stable" {
				if !sess.Stop || sess.Box != "" || len(p.Boxes) != 0 {
					t.Fatal("allocation used a changed runtime or image")
				}
				return
			}
			if box := p.Boxes[sess.Box]; box == nil || box.Backend != "gvisor" || box.Image != image {
				t.Fatal("unchanged image could not be allocated")
			}
		})
	}
}
