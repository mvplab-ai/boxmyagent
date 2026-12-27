package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestSessionCommands(t *testing.T) {
	checkout(t)
	for _, input := range []string{"agents get ../keys", "sessions get .", "agents get x --version 0", "sessions events ses_1 --after-seq -2", "sessions send", "sessions terminate --follow", "sessions interrupt ses_1 -- bash"} {
		if _, e := parse(strings.Fields(input)); e == nil {
			t.Errorf("accepted %q", input)
		}
	}
	type step struct{ cmd, method, path, body, reply string }
	steps := []step{
		{"agents create --request-key exact", "POST", "/agents", `{"name":"sample"}`, `{"id":"agent_1","version":2}`},
		{"agents get agent_1 --version 2", "GET", "/agents/agent_1?version=2", "", "{}"},
		{"sessions create --request-key exact", "POST", "/sessions", `{"agent_id":"agent_1","message":"start"}`, `{"id":"ses_1","state":"running"}`},
		{"sessions get ses_1", "GET", "/sessions/ses_1", "", "{}"},
		{"sessions send ses_1 --request-key exact", "POST", "/sessions/ses_1/events", `{"message":"again"}`, `{"seq":2}`},
		{"sessions interrupt ses_1 --request-key exact", "POST", "/sessions/ses_1/events", `{"interrupt":true}`, `{"seq":3}`},
		{"sessions events ses_1 --after-seq 3 --follow", "GET", "/sessions/ses_1/events?after_seq=3", "", `{"items":[{"seq":4,"type":"tool"}],"state":"running","next_seq":5}`},
		{"", "GET", "/sessions/ses_1/events?after_seq=4", "", `{"items":[{"seq":5,"type":"reply"}],"state":"idle","next_seq":6}`},
		{"sessions terminate ses_1 --request-key exact", "DELETE", "/sessions/ses_1", "", `{"operation_id":"op_1"}`},
	}
	requests := make(chan step, len(steps))
	for _, s := range steps {
		requests <- s
	}
	close(requests)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, ok := <-requests
		b, _ := io.ReadAll(r.Body)
		if !ok || s.method != r.Method || r.URL.RequestURI() != "/v1"+s.path || string(b) != s.body {
			t.Errorf("unexpected request %s %s body %s", r.Method, r.URL, b)
		}
		if r.Method != "GET" && r.Header.Get("Idempotency-Key") != "exact" {
			t.Error("missing retry identity")
		}
		fmt.Fprint(w, s.reply)
	}))
	defer srv.Close()
	t.Setenv("BOXMYAGENT_URL", srv.URL)
	t.Setenv("BOXMYAGENT_API_KEY", "test")
	stdin := os.Stdin
	defer func() { os.Stdin = stdin }()
	for _, s := range steps {
		if s.cmd == "" {
			continue
		}
		o, e := parse(strings.Fields("--json " + s.cmd))
		if e != nil {
			t.Fatal(e)
		}
		if s.body != "" {
			r, w, e := os.Pipe()
			if e != nil {
				t.Fatal(e)
			}
			os.Stdin = r
			defer r.Close()
			fmt.Fprint(w, s.body)
			w.Close()
		}
		m, e := dispatch(t.Context(), o)
		if e != nil {
			t.Fatal(e)
		}
		if o.follow && (len(m["items"].([]any)) != 2 || integer(m["next_seq"]) != 6) {
			t.Fatal("wrong cursor or lost events", m)
		}
	}
	if len(requests) > 0 {
		t.Fatal("not all requests issued")
	}
}

func TestExplicitGPURequests(t *testing.T) {
	checkout(t)
	for _, s := range []string{"run --disk-mb 0 -- true", "run --id dev --disk-mb 512 -- true", "create --gpu-count -1", "create --gpu-count 0", "run --id dev --gpu-count 1 -- true", "watch --id dev --gpu-count 2 -- echo", "exec dev --gpu-count 2 -- nvidia-smi"} {
		if _, e := parse(strings.Fields(s)); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	o, e := parse([]string{"run", "--disk-mb", "1024", "--gpu-count", "1", "--", "true"})
	if e != nil || o.gpu != 1 {
		t.Fatal(o, e)
	}
	write(t, "boxmyagent.toml", "gpu_count = 2")
	if e = o.configure(); e == nil || !strings.Contains(e.Error(), "unknown field") {
		t.Fatal("checkout enabled a GPU", e)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v object
		switch r.URL.Path {
		case "/v1/sandboxes":
			if json.NewDecoder(r.Body).Decode(&v) != nil || integer(v["gpu_count"]) != 2 {
				t.Errorf("missing GPU count %v", v)
			}
			fmt.Fprint(w, `{"id":"sb_1","operation_id":"op_1"}`)
		case "/v1/operations/op_1":
			fmt.Fprint(w, `{"state":"succeeded"}`)
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	}))
	defer srv.Close()
	t.Setenv("BOXMYAGENT_URL", srv.URL)
	t.Setenv("BOXMYAGENT_API_KEY", "test")
	create, e := parse([]string{"--json", "create", "--gpu-count", "2"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = dispatch(t.Context(), create); e != nil {
		t.Fatal(e)
	}
	c, e := newClient(t.Context(), true)
	if e != nil {
		t.Fatal(e)
	}
	for _, count := range []int{0, 1} {
		o.gpu = count
		s, e := c.newRun(o, nil, tree{})
		if e != nil {
			t.Fatal(e)
		}
		req, e := s.body()
		if e != nil {
			t.Fatal(e)
		}
		var body object
		if e = json.Unmarshal(req, &body); e != nil {
			t.Fatal(e)
		}
		if integer(body["disk_mb"]) != 1024 || integer(body["gpu_count"]) != count || count == 0 && body["gpu_count"] != nil {
			t.Fatal(body)
		}
	}
}
