package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func durableFile(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return syncDir(filepath.Dir(path))
}

type sink struct {
	s      *Server
	p      *project
	j      *job
	stream string
}

func (s *Server) segment(j *job, seq int) string { return s.dir(fmt.Sprintf("%s-%d", j.ID, seq)) }
func (w *sink) Write(data []byte) (int, error) {
	s, p, j := w.s, w.p, w.j
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unhealthy || j.done() {
		return 0, errors.New("output closed")
	}
	if len(data) == 0 {
		return 0, nil
	}
	seq := j.Next
	if e := durableFile(s.segment(j, seq), data); e != nil {
		return 0, e
	}
	tx, e := s.db.Begin()
	if e != nil {
		return 0, e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO events VALUES(?,?,?,?,?,?)", p.ID, j.ID, seq, w.stream, len(data), digest(data)); e != nil {
		return 0, e
	}
	var size int
	if e = tx.QueryRow("SELECT SUM(size) FROM events WHERE project=? AND cmd=?", p.ID, j.ID).Scan(&size); e != nil {
		return 0, e
	}
	first := j.First
	for size > 10<<20 || seq-first >= 4096 {
		var n int
		if e = tx.QueryRow("DELETE FROM events WHERE project=? AND cmd=? AND seq=? RETURNING size", p.ID, j.ID, first).Scan(&n); e != nil {
			return 0, e
		}
		size -= n
		first++
	}
	if e = tx.Commit(); e != nil {
		return 0, e
	}
	for i := j.First; i < first; i++ {
		os.Remove(s.segment(j, i))
	}
	j.First = first
	j.Next++
	return len(data), nil
}

// Next tracks only committed output chunks. The public stream also includes
// a possible unknown tail and the terminal event after the last chunk.
func (j *job) nextOutputSeq() int {
	if !j.done() {
		return j.Next
	}
	if j.Dispatch == "uncertain" {
		return j.Next + 2
	}
	return j.Next + 1
}

func (q *request) output(j *job, after int) M {
	items := []M{}
	gap := func(to int, reason string) {
		if to > after {
			items = append(items, M{"seq": to, "type": "gap", "from_seq": after + 1, "to_seq": to, "reason": reason})
			after = to
		}
	}
	gap(j.First-1, "retention")
	rows, e := q.db.Query("SELECT seq,stream,hash FROM events WHERE project=? AND cmd=? AND seq>? AND seq<? ORDER BY seq", q.p.ID, j.ID, after, j.Next)
	if e == nil {
		defer rows.Close()
		for rows.Next() {
			var n int
			var stream, hash string
			if rows.Scan(&n, &stream, &hash) != nil {
				break
			}
			gap(n-1, "index_unavailable")
			data, err := os.ReadFile(q.segment(j, n))
			if err != nil || digest(data) != hash {
				gap(n, "damaged")
				continue
			}
			items = append(items, M{"seq": n, "type": "output", "stream": stream, "data": string(data)})
			after = n
		}
	}
	// A failed query, truncated scan or missing index row cannot advance
	// callers past the terminal event or hide an unreported missing range.
	gap(j.Next-1, "index_unavailable")
	if j.done() {
		seq := j.Next
		if j.Dispatch == "uncertain" {
			if after < seq {
				items = append(items, M{"type": "gap", "seq": seq, "from_seq": seq, "to_seq": nil, "reason": "unknown_tail"})
			}
			seq++
		}
		if after < seq {
			event := j.view(false)
			event["type"] = j.State
			if j.Exit != nil {
				event["type"] = "exit"
			}
			event["seq"] = seq
			items = append(items, event)
		}
	}
	return M{"items": items, "first_available_seq": j.First, "next_seq": j.nextOutputSeq(), "state": j.State}
}
func (q *request) follow(w http.ResponseWriter, j *job, after int) {
	w.Header().Set("Content-Type", "text/event-stream")
	for {
		q.mu.Lock()
		if !q.k.access(q.p.Boxes[j.Box]) || !q.k.has("export") {
			q.mu.Unlock()
			return
		}
		items := q.output(j, after)["items"].([]M)
		done := j.done()
		q.mu.Unlock()
		for _, item := range items {
			after = item["seq"].(int)
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", after, item["type"], encode(item)); err != nil {
				return
			}
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if done {
			return
		}
		select {
		case <-q.r.Context().Done():
			return
		case <-q.ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}
