package server

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"boxmyagent/internal/agent"
)

func actor(k *key) agent.Actor {
	if !k.valid() || len(k.Tools) != 0 || len(k.Boxes) != 0 {
		return agent.Actor{}
	}
	return agent.Actor{ID: k.ID, Admin: k.has("admin"), Allowed: k.has}
}

func (s *Server) managedImage(alias string) agent.ImageBinding {
	if s.Backend == "local" {
		if alias != s.Image {
			return agent.ImageBinding{}
		}
		return agent.ImageBinding{Backend: s.Backend, Image: alias}
	}
	return agent.ImageBinding{Backend: s.Backend, Image: s.Images[alias], Alias: alias}
}

func (q *request) managed() any {
	images := agent.Images{Default: q.Image, Resolve: q.managedImage}
	status, v := q.p.Managed.Handle(q.Models, actor(q.k), q.method, q.route, q.r.URL.Query(), q.body, images)
	if status >= 400 {
		code := v["code"].(string)
		fail(status, code, strings.ReplaceAll(code, "_", " "))
	}
	q.status = status
	if q.method == "GET" && q.part(2) == "events" && q.r.URL.Query().Get("follow") == "true" {
		q.stream = func(w http.ResponseWriter) {
			agent.Stream(q.r.Context(), w, v, func(n int) M {
				q.mu.Lock()
				defer q.mu.Unlock()
				if q.ctx.Err() != nil {
					return nil
				}
				code, next := q.p.Managed.Handle(q.Models, actor(q.k), "GET", q.route, url.Values{"after_seq": {strconv.Itoa(n)}}, nil, images)
				if code != 200 {
					return nil
				}
				return next
			})
		}
	}
	return v
}
func (s *Server) manage() {
	ticker := time.NewTicker(150 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		s.mu.Lock()
		if s.unhealthy || s.ctx.Err() != nil {
			s.mu.Unlock()
			return
		}
		for _, p := range s.projects {
			if p.Managed.CheckGrants(func(id string) agent.Actor { return actor(p.Keys[id]) }) {
				s.save(p)
			}
			if !p.Managed.Wake() {
				continue
			}
			t, ok := p.Managed.Next(s.Models, func(k string) agent.Actor { return actor(p.Keys[k]) })
			if s.save(p) != nil {
				break
			}
			if ok {
				s.spawn(func() { s.runTask(p, t) })
			}
		}
		s.mu.Unlock()
	}
}
func (s *Server) runTask(p *project, t agent.Task) {
	s.mu.Lock()
	if s.unhealthy || s.ctx.Err() != nil {
		s.mu.Unlock()
		return
	}
	if !p.Managed.CanSend(t, actor(p.Keys[t.Principal])) {
		p.Managed.Abandon(t)
		s.save(p)
		s.mu.Unlock()
		return
	}
	session := p.Managed.Sessions[t.Session]
	var out agent.Result
	if t.Kind == "model" {
		s.mu.Unlock()
		ctx, cancel := context.WithCancel(s.ctx)
		out = t.Infer(ctx)
		cancel()
		s.mu.Lock()
	} else if t.Kind == "allocate" && !t.Lookup && session.Target != s.managedImage(session.Agent.Sandbox.Image) {
		// Resolve the alias again under the same lock as sandbox creation.
		// A recovered allocation may still read its original receipt.
		out.Status = http.StatusConflict
	} else {
		req := t.HTTP(s.ctx)
		path := strings.TrimPrefix(req.URL.Path, "/v1/")
		q := &request{Server: s, r: req, p: p, k: p.Keys[t.Principal], rid: id("req"), method: t.Method, path: path, route: strings.Split(path, "/"), status: 200, data: M{}, body: t.Body, sessionTask: &t}
		q.process()
		out = agent.DecodeResult(q.status, q.result)
	}
	defer s.mu.Unlock()
	if s.unhealthy {
		return
	}
	if p.Managed.CheckGrants(func(id string) agent.Actor { return actor(p.Keys[id]) }) {
		s.save(p)
	}
	if p.Managed.Finish(t, out) {
		s.audit(p.ID, M{"action": "session/" + t.Kind, "principal": t.Principal, "session_id": t.Session, "epoch": t.Epoch, "operation_id": t.ID, "result": out.Status})
		s.save(p)
	}
}
