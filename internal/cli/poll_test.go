package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// The transport runs synchronously in the caller's test clock. No real
// network, real-time latency threshold, or controller process is involved.
type pollTransport func(*http.Request) string

func (f pollTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f(r)))}, nil
}

func pollingClient(t *testing.T, respond pollTransport) *client {
	return &client{ctx: t.Context(), base: "http://fixture.invalid", http: &http.Client{Transport: respond}}
}

func TestLongPollDrainsAfterDurableCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var status, output int
		c := pollingClient(t, func(r *http.Request) string {
			wait := r.Header.Get("X-Boxmyagent-Wait-Ms")
			if r.Method != "GET" {
				t.Fatalf("unexpected mutation %s", r.Method)
			}
			switch r.URL.Path {
			case "/v1/commands/cmd_A":
				status++
				if wait != "200" {
					t.Errorf("JSON wait header %q", wait)
				}
				if status == 1 {
					time.Sleep(200 * time.Millisecond)
					return `{"state":"running"}`
				}
				return `{"state":"succeeded","next_seq":3}`
			case "/v1/commands/cmd_A/output":
				output++
				if wait != "" || r.URL.Query().Get("after_seq") != "0" || status != 2 {
					t.Fatal("expected final unmodified output request")
				}
				return `{"state":"succeeded","items":[{"seq":1,"data":"done"},{"seq":2,"type":"exit"}]}`
			default:
				t.Fatal(r.URL)
			}
			return ""
		})
		c.json = true
		got, err := c.logs(options{target: "cmd_A", follow: true})
		if err != nil || !done(got) || output != 1 || status != 2 || time.Since(start) != 200*time.Millisecond {
			t.Fatalf("logs %v, %v, %d reads, %d drains in %v", got, err, status, output, time.Since(start))
		}
	})
}

func TestOldControllerBackoffAndUnknownOutcome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var polls []time.Duration
		c := pollingClient(t, func(r *http.Request) string {
			if r.Method != "GET" || r.URL.Path != "/v1/runs/run_A" {
				t.Fatal("retry must only read original run", r.Method, r.URL)
			}
			polls = append(polls, time.Since(start))
			if len(polls) < 7 {
				return `{"state":"running"}`
			}
			return `{"state":"interrupted","dispatch_state":"uncertain","outcome":"unknown","retry_safe":false}`
		})
		c.json = true
		got, err := c.follow(options{cmd: "resume-run"}, "run_A", &submission{}, nil)
		if err != nil || got["run_id"] != "run_A" || got["outcome"] != "unknown" || got["retry_safe"] != false {
			t.Fatal(got, err)
		}
		for i, ms := range []int{0, 15, 45, 105, 225, 425, 625} {
			if polls[i] != time.Duration(ms)*time.Millisecond {
				t.Fatalf("unexpected compatibility cadence: %v", polls)
			}
		}
	})
}

func TestStreamingFirstReadAndFinalReceipt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var status int
		var cursors []string
		start := time.Now()
		c := pollingClient(t, func(r *http.Request) string {
			header := r.Header.Get("X-Boxmyagent-Wait-Ms")
			switch r.URL.Path {
			case "/v1/runs/run_A":
				status++
				if status == 1 && header != "" {
					t.Fatal("initial streaming read must be immediate")
				}
				if status == 2 && time.Since(start) != 0 {
					t.Error("slept before registering the first completion wait")
				}
				if status == 2 && header == "" {
					t.Fatal("subsequent reads should wait for changes")
				}
				if status <= 2 {
					return `{"state":"running","command_id":"cmd_A","next_seq":2}`
				}
				if status == 3 {
					return `{"state":"running","command_id":"cmd_A","next_seq":3}`
				}
				return `{"state":"failed","command_id":"cmd_A","exit_code":9,"cleanup_status":"removed","next_seq":4}`
			case "/v1/commands/cmd_A/output":
				if header != "" {
					t.Fatal("long-poll on output")
				}
				cursors = append(cursors, r.URL.Query().Get("after_seq"))
				if status == 1 {
					if time.Now() != start {
						t.Error("delayed first output")
					}
					return `{"state":"running","items":[{"seq":1,"type":"output","data":"hello"}]}`
				}
				if status == 3 {
					return `{"state":"failed","items":[{"seq":2,"type":"output","data":"world"},{"seq":3,"type":"exit"}]}`
				}
				return `{"state":"failed","items":[]}`
			default:
				t.Fatal(r.URL)
			}
			return ""
		})
		got, err := c.follow(options{cmd: "run"}, "run_A", &submission{}, nil)
		if err != nil || exitCode(got) != 9 || got["cleanup_status"] != "removed" || status != 4 {
			t.Fatal("missing durable result", got, err)
		}
		if !slices.Equal(cursors, []string{"0", "1", "3"}) {
			t.Fatalf("unexpected stream cursors %v", cursors)
		}
		if time.Since(start) != 15*time.Millisecond {
			t.Fatal("delayed durable status after terminal output")
		}
	})
}

func TestFailedStatusReadNeverResubmitsCommand(t *testing.T) {
	var writes, reads int
	c := pollingClient(t, func(r *http.Request) string {
		wait := r.Header.Get("X-Boxmyagent-Wait-Ms")
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/sandboxes/dev":
			if wait != "" {
				t.Fatal("wait on sandbox lookup")
			}
			return `{"id":"sb_A","generation":7,"network":"none"}`
		case "POST /v1/sandboxes/sb_A/commands":
			writes++
			if wait != "" || r.Header.Get("If-Match") != `"7"` || r.Header.Get("Idempotency-Key") != "same-key" {
				t.Fatal("changed command admission headers")
			}
			return `{"id":"cmd_A","state":"queued"}`
		case "GET /v1/commands/cmd_A":
			reads++
			if wait != "200" || reads > 1 {
				t.Fatal("unexpected status request")
			}
			return `{"state":`
		default:
			t.Fatal(r.Method, r.URL)
			return ""
		}
	})
	c.json = true
	_, err := c.run(options{cmd: "exec", target: "dev", argv: []string{"true"}, requestKey: "same-key"})
	if err == nil || writes != 1 || reads != 1 {
		t.Fatalf("error=%v writes=%d reads=%d", err, writes, reads)
	}
}

func TestDetachedStatusAndOperationPolling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		writes := 0
		reads := 0
		c := pollingClient(t, func(r *http.Request) string {
			if got := r.Header.Get("X-Boxmyagent-Wait-Ms"); got != "" {
				t.Fatal("unexpected wait header", r.URL, got)
			}
			switch r.URL.Path {
			case "/v1/runs/run_A":
				return `{"state":"running","command_id":"cmd_A"}`
			case "/v1/sandboxes":
				writes++
				return `{"id":"sb_A","operation_id":"op_A"}`
			case "/v1/operations/op_A":
				reads++
				if reads == 1 {
					time.Sleep(5 * time.Millisecond)
					return `{"state":"running"}`
				}
				return `{"state":"succeeded"}`
			default:
				t.Fatal(r.URL)
			}
			return ""
		})
		c.json = true
		start := time.Now()
		if _, err := c.get("/runs/run_A"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.follow(options{detach: true}, "run_A", &submission{}, nil); err != nil || time.Now() != start {
			t.Fatal("detached run waited", err)
		}
		if _, err := c.operation("POST", "/sandboxes", object{}, 0); err != nil {
			t.Fatal(err)
		}
		if writes != 1 || reads != 2 || time.Since(start) != 15*time.Millisecond {
			t.Fatalf("writes %d, reads %d in %v", writes, reads, time.Since(start))
		}
	})
}

func TestWaitingCancelsOriginalCommandOnly(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var signals int
		c := pollingClient(t, func(r *http.Request) string {
			switch r.URL.Path {
			case "/v1/commands/cmd_A":
				stop()
				return `{"state":"running"}`
			case "/v1/commands/cmd_A/signal":
				if r.Method != "POST" || r.Header.Get("X-Boxmyagent-Wait-Ms") != "" || r.Context().Err() != nil {
					t.Fatal("invalid cancellation")
				}
				signals++
				return `{"state":"cancelled"}`
			default:
				t.Fatal(r.URL)
			}
			return ""
		})
		c.ctx, c.json = ctx, true
		got, err := c.follow(options{cmd: "exec"}, "cmd_A", nil, nil)
		if err != nil || !errors.Is(ctx.Err(), context.Canceled) || got["state"] != "cancelled" || signals != 1 {
			t.Fatal(got, err, signals)
		}
	})
}
