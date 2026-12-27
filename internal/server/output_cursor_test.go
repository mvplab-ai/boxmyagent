package server

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOutputCursorAfterTerminal(t *testing.T) {
	s, token := freshServer(t)
	sb := testBox(t, s, token)
	p := s.projects["one"]
	for _, tc := range []struct {
		dispatch, terminal string
		next               int
	}{{"dispatched", "exit", 3}, {"uncertain", "interrupted", 4}, {"not_started", "cancelled", 2}} {
		t.Run(tc.dispatch, func(t *testing.T) {
			j := &job{ID: id("cmd"), Box: sb, Next: 1, First: 1, State: "running"}
			p.Jobs[j.ID] = j
			if tc.dispatch != "not_started" {
				if _, err := (&sink{s, p, j, "stdout"}).Write([]byte("stored")); err != nil {
					t.Fatal(err)
				}
			}
			stored := j.Next
			if j.view(false)["next_seq"] != stored {
				t.Fatal("running output cursor moved past the next chunk")
			}
			finished := now()
			j.Finished, j.Dispatch, j.State = &finished, tc.dispatch, tc.terminal
			if tc.terminal == "exit" {
				j.State, j.Exit = "succeeded", new(int)
			}
			path := "commands/" + j.ID
			status := invoke(t, s, token, "GET", path, "", nil, 200)
			page := invoke(t, s, token, "GET", path+"/output", "", nil, 200)
			items := page["items"].([]any)
			if len(items) != tc.next-1 || j.Next != stored {
				t.Fatalf("unexpected stream or stored cursor: %+v, %d", page, j.Next)
			}
			last := items[len(items)-1].(M)
			if last["type"] != tc.terminal || last["seq"] != float64(tc.next-1) || last["next_seq"] != float64(tc.next) || status["next_seq"] != last["next_seq"] || page["next_seq"] != last["next_seq"] {
				t.Fatalf("terminal sequence disagrees with public cursor: %+v", page)
			}
			for _, after := range []int{tc.next - 2, tc.next - 1, tc.next + 1} {
				url := fmt.Sprintf("%s/output?after_seq=%d", path, after)
				reply := invoke(t, s, token, "GET", url, "", nil, 200)
				req := httptest.NewRequest("GET", "/v1/"+url+"&follow=true", nil)
				req.Header.Set("Authorization", "Bearer "+token)
				w := httptest.NewRecorder()
				s.ServeHTTP(w, req)
				if w.Code != 200 || w.Header().Get("Content-Type") != "text/event-stream" {
					t.Fatal(w.Code, w.Header())
				}
				tail := reply["items"].([]any)
				if after == tc.next-2 {
					want := fmt.Sprintf("id: %d\nevent: %s\n", tc.next-1, tc.terminal)
					if len(tail) != 1 || tail[0].(M)["type"] != tc.terminal || !strings.HasPrefix(w.Body.String(), want) || strings.Count(w.Body.String(), "event: ") != 1 {
						t.Fatal(tail, w.Body.String())
					}
				} else if len(tail) != 0 || w.Body.Len() != 0 {
					t.Fatal("terminal event replayed", tail, w.Body.String())
				}
			}
		})
	}
}

func TestOutputGapForMissingIndexRange(t *testing.T) {
	s, token := freshServer(t)
	sb := testBox(t, s, token)
	p := s.projects["one"]
	j := &job{ID: id("cmd"), Box: sb, Next: 1, First: 1}
	p.Jobs[j.ID] = j
	w := &sink{s, p, j, "stdout"}
	for range 3 {
		if _, err := w.Write([]byte("chunk")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.db.Exec("DELETE FROM events WHERE project=? AND cmd=? AND seq=2", p.ID, j.ID); err != nil {
		t.Fatal(err)
	}
	page := invoke(t, s, token, "GET", "commands/"+j.ID+"/output?after_seq=1", "", nil, 200)
	items := page["items"].([]any)
	if len(items) != 2 || items[0].(M)["type"] != "gap" || items[0].(M)["from_seq"] != float64(2) || items[0].(M)["to_seq"] != float64(2) || items[1].(M)["seq"] != float64(3) {
		t.Fatal(page)
	}
}
