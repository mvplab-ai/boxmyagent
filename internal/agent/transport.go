package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// Wake avoids opening a transaction for idle sessions in a single-writer
// deployment.
func (st *State) Wake() bool {
	for _, s := range st.Sessions {
		if s.State == "terminated" {
			continue
		}
		if s.Flight != nil && now().Before(s.Flight.Until) && !s.Interrupt {
			continue
		}
		if s.State != "idle" || now().After(s.Deadline) || s.Await != "" && now().After(s.ApprovalUntil) {
			return true
		}
	}
	return false
}
func (st *State) Operation(id string, a Actor) (M, bool) {
	for _, s := range st.Sessions {
		if s.Termination == id && id != "" && (s.Principal == a.ID || a.Admin) && a.canUse(s.Agent.Tools) {
			state := "running"
			if s.State == "terminated" {
				state = "succeeded"
				if len(s.Events) > 0 {
					last := s.Events[len(s.Events)-1]
					if last.Data["cleanup"] != "removed" && last.Data["cleanup"] != "not_needed" {
						state = "failed"
					}
				}
			}
			return M{"id": id, "state": state, "session_id": s.ID}, true
		}
	}
	return nil, false
}
func DecodeResult(status int, v any) Result {
	r := Result{Status: status, Data: M{}}
	if b, ok := v.([]byte); ok {
		r.Raw = b
		return r
	}
	if json.Unmarshal(encode(v), &r.Data) != nil || r.Data == nil {
		r.Data = M{}
	}
	return r
}
func Stream(ctx context.Context, w http.ResponseWriter, first M, next func(cursor int) M) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	for page := first; page != nil; {
		items, _ := page["items"].([]Event)
		for _, v := range items {
			if _, e := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", v.Seq, v.Type, encode(v)); e != nil {
				return
			}
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if page["state"] == "terminated" || page["state"] == "idle" {
			return
		}
		cursor, ok := page["next_seq"].(int)
		if !ok {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(250 * time.Millisecond):
		}
		page = next(cursor - 1)
	}
}

// Restored copies cannot send tools under superseded credentials.
func (st *State) Restore() {
	for _, s := range st.Sessions {
		if s.State != "terminated" {
			s.State = "terminated"
			s.Epoch++
			s.Flight = nil
			s.event("terminated", M{"reason": "backup_restored", "cleanup": "held"})
		}
	}
}

// Abandon invalidates a task rejected under the writer lock before dispatch.
// Never use this shortcut after a worker or model might have seen the request.
func (st *State) Abandon(t Task) {
	if st.Has(t) && !t.Lookup {
		s := st.Sessions[t.Session]
		s.Flight = nil
		s.Epoch++
		s.event("dispatch_refused", M{"operation_id": t.ID, "action": t.Kind})
	}
}
func (st *State) CheckGrants(grant func(string) Actor) bool {
	changed := false
	for _, s := range st.Sessions {
		if s.State == "terminated" {
			continue
		}
		a := grant(s.Principal)
		if a.ID != s.Principal || !a.canUse(s.Agent.Tools) {
			s.revoke()
			changed = true
		}
	}
	return changed
}
func (s *Session) revoke() {
	s.State = "terminated"
	s.Epoch++
	s.Flight = nil
	s.event("terminated", M{"reason": "principal_revoked", "cleanup": "host_expiry"})
}
