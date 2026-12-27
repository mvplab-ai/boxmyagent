package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Persist the exact serialized fields (including the original manifest order)
// before acceptance. Forwarded values are reconstructed and checked, not saved.
type submission struct {
	Request             map[string]json.RawMessage
	Variables, Excludes []string
	Hash, Key, Run      string
	Generation          int
	Expires             time.Time
}

func (s *submission) save(c *client) error {
	if s.Run != "" {
		// Once accepted, recovery only needs the pinned ID and upload inputs.
		// Retire argv, retry key and variable names as soon as possible.
		accepted := submission{Run: s.Run, Excludes: s.Excludes, Expires: s.Expires, Request: map[string]json.RawMessage{}}
		for _, name := range []string{"manifest", "exact", "delete", "sync", "sandbox_id"} {
			if raw, ok := s.Request[name]; ok {
				accepted.Request[name] = raw
			}
		}
		if err := c.save("run:"+s.Run, accepted); err != nil {
			return err
		}
		return c.save("last", accepted)
	}
	return c.save("last", s)
}

func (s *submission) body() (json.RawMessage, error) {
	if s.Request == nil || s.Key == "" || s.Run != "" {
		return nil, errors.New("no reproducible pending submission")
	}
	env, err := environment(s.Variables)
	if err != nil {
		return nil, err
	}
	s.Request["env"], err = json.Marshal(env)
	if err != nil {
		return nil, err
	}
	defer delete(s.Request, "env")
	b, err := json.Marshal(s.Request)
	if err == nil && hash(b) != s.Hash {
		return nil, errors.New("saved request cannot be reproduced. Check forwarded environment variables")
	}
	return b, err
}

func (s *submission) submit(c *client) (object, error) {
	b, err := s.body()
	if err != nil {
		return nil, err
	}
	m, err := c.call("POST", "/runs", b, s.Key, s.Generation)
	if err != nil {
		return nil, err
	}
	s.Run = field(m, "run_id")
	if s.Run == "" {
		return nil, errors.New("missing run ID. Recover with resume-run --last")
	}
	c.progress("%s    boxmyagent resume-run %s", s.Run, s.Run)
	if err = s.save(c); err != nil {
		return m, err
	}
	return m, nil
}

func (c *client) newRun(o options, box object, t tree) (submission, error) {
	s := submission{Key: o.requestKey, Variables: o.env, Excludes: o.cfg.Sync.Exclude, Expires: time.Now().UTC().Add(replayWindow)}
	if s.Key == "" {
		s.Key = nonce()
	}
	env, err := environment(o.env)
	if err != nil {
		return s, err
	}
	payload := object{"argv": o.argv, "env": env, "sync": !o.noSync, "exact": o.exact, "delete": o.del, "keep": o.keep, "timeout": o.timeout, "collect": o.collects, "cwd": o.cwd}
	if !o.noSync {
		payload["manifest"] = t.Manifest
	}
	if box != nil {
		s.Generation = integer(box["generation"])
		payload["sandbox_id"] = field(box, "id")
		payload["policy_version"] = integer(box["policy_version"])
		if s.Generation < 1 || payload["sandbox_id"] == "" || payload["policy_version"] == 0 {
			return s, errors.New("missing generation or policy version")
		}
	} else {
		if o.disk > 0 {
			payload["disk_mb"] = o.disk
		}
		if o.gpu > 0 {
			payload["gpu_count"] = o.gpu
		}
		payload["policy"] = object{"network": o.network, "allowed_hosts": o.hosts}
		if o.image != "" {
			payload["image"] = o.image
		}
		if o.backend != "" {
			payload["backend"] = o.backend
		}
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return s, err
	}
	if strings.Contains(string(b), c.token) && len(c.token) >= 12 {
		return s, errors.New("refusing to submit an API key")
	}
	s.Hash = hash(b)
	if err = json.Unmarshal(b, &s.Request); err != nil {
		return s, err
	}
	delete(s.Request, "env")
	return s, s.save(c)
}

func (c *client) waitTick(d time.Duration) error {
	select {
	case <-c.ctx.Done():
		return c.ctx.Err()
	case <-time.After(d):
		return nil
	}
}

const maxPoll = 200 * time.Millisecond

// The first streaming read is immediate. A JSON wait only needs the final
// result, so the controller can hold its first GET until completion.
type pollDelay time.Duration

func (p pollDelay) status(c *client, path string) (object, error) {
	wait := time.Duration(p)
	if c.json {
		wait = maxPoll
	}
	return decodeObject(c.request("GET", path, nil, "", 0, wait))
}

func (p *pollDelay) nextRead(c *client, start time.Time) error {
	// The first streaming read is a snapshot. Arm the first bounded wait
	// immediately, then use the usual backoff if the server returns early.
	if !c.json && *p == 0 {
		*p = pollDelay(15 * time.Millisecond)
		return c.ctx.Err()
	}
	return p.pause(c, start)
}

func (p *pollDelay) pause(c *client, start time.Time) error {
	// Older controllers ignore the wait header. Back off for them without
	// sleeping again for time already spent waiting on the server.
	interval := max(15*time.Millisecond, time.Duration(*p))
	*p = pollDelay(min(2*interval, maxPoll))
	if left := interval - time.Since(start); left > 0 {
		return c.waitTick(left)
	}
	return c.ctx.Err()
}

func (p pollDelay) needOutput(status object, after int) bool {
	// Only skip a known-empty intermediate page. Always drain final events
	// and tolerate controllers without next_seq.
	return p == 0 || done(status) || integer(status["next_seq"]) != after+1
}

func done(m object) bool {
	switch field(m, "state") {
	case "succeeded", "failed", "interrupted", "cancelled", "timed_out", "exited", "completed":
		return true
	}
	return false
}

func exitCode(m object) int {
	if m["exit_code"] != nil && integer(m["exit_code"]) >= 0 {
		return integer(m["exit_code"])
	}
	switch field(m, "state") {
	case "cancelled":
		return 130
	case "timed_out":
		return 124
	case "interrupted", "failed":
		return 125
	}
	return 0
}

func (c *client) output(cmd string, after int) (object, int, error) {
	m, e := c.get("/commands/" + url.PathEscape(cmd) + "/output?after_seq=" + fmt.Sprint(after))
	if e != nil {
		return nil, after, e
	}
	events, _ := m["items"].([]any)
	if events == nil {
		events, _ = m["events"].([]any)
	}
	for _, item := range events {
		ev, _ := item.(map[string]any)
		after = max(after, integer(ev["seq"]))
		if field(ev, "type") == "gap" || field(ev, "event") == "gap" || field(ev, "stream") == "gap" {
			c.progress("output_gap: %v", ev)
			after = max(after, integer(ev["to_seq"]))
			continue
		}
		if c.json {
			continue
		}
		dest := os.Stdout
		if field(ev, "stream") == "stderr" {
			dest = os.Stderr
		}
		if _, e = fmt.Fprint(dest, field(ev, "data")); e != nil {
			return nil, after, e
		}
	}
	return m, after, nil
}

func (c *client) logs(o options) (object, error) {
	after := o.after
	c.progress("%s    Ctrl+C detaches", o.target)
	var poll pollDelay
	for {
		start := time.Now()
		var status object
		var err error
		if o.follow {
			status, err = poll.status(c, "/commands/"+url.PathEscape(o.target))
			if err != nil {
				return nil, err
			}
		}
		if !o.follow || done(status) || !c.json && poll.needOutput(status, after) {
			m, seq, e := c.output(o.target, after)
			if e != nil {
				return nil, e
			}
			if !o.follow || done(status) {
				return m, nil
			}
			advanced := seq > after
			after = seq
			if advanced && done(m) {
				continue
			}
		}
		if err = poll.nextRead(c, start); err != nil {
			return nil, err
		}
	}
}

func (c *client) cancel(id string) (object, error) {
	if strings.HasPrefix(id, "run_") {
		return c.call("POST", "/runs/"+url.PathEscape(id)+"/cancel", object{}, "", 0)
	}
	return c.call("POST", "/commands/"+url.PathEscape(id)+"/signal", object{"signal": "terminate"}, "", 0)
}

func (c *client) interrupted(id string, detach bool) (object, error) {
	m := object{"id": id}
	if strings.HasPrefix(id, "run_") {
		m["run_id"] = id
	}
	if detach {
		c.progress("Detached. Check boxmyagent status %s", id)
		return m, c.ctx.Err()
	}
	copy := *c
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	copy.ctx = ctx
	status, err := copy.cancel(id)
	for err == nil {
		if done(status) {
			return status, nil
		}
		if copy.waitTick(100*time.Millisecond) != nil {
			break
		}
		base := "/commands/"
		if strings.HasPrefix(id, "run_") {
			base = "/runs/"
		}
		status, err = copy.get(base + url.PathEscape(id))
	}
	c.progress("Cancellation pending. Check boxmyagent status %s", id)
	m["cancellation"] = "pending"
	return m, fmt.Errorf("cancellation not confirmed. Check boxmyagent status %s", id)
}

// Follow one durable run or command. No failed poll starts a replacement.
func (c *client) follow(o options, id string, s *submission, t *tree) (m object, err error) {
	isRun := s != nil
	path := "/commands/" + url.PathEscape(id)
	if isRun {
		path = "/runs/" + url.PathEscape(id)
	}
	after := 0
	cmd := ""
	committed := false
	var poll pollDelay
	defer func() {
		if err != nil && c.ctx.Err() != nil {
			m, err = c.interrupted(id, o.cmd == "watch" || o.cmd == "resume-run")
		}
	}()
	for {
		start := time.Now()
		var status object
		var e error
		if o.detach {
			status, e = c.get(path)
		} else {
			status, e = poll.status(c, path)
		}
		if e != nil {
			return m, e
		}
		m = status
		if isRun {
			m["run_id"] = id
			if field(m, "state") == "needs_sync" && !committed {
				if t == nil {
					var original []entry
					if e = json.Unmarshal(s.Request["manifest"], &original); e != nil {
						return m, errors.New("original manifest unavailable. No upload was attempted")
					}
					scanned, scanErr := scan(s.Excludes)
					if scanErr != nil || scanned.digest() != (tree{Manifest: original}).digest() {
						_, _ = c.cancel(id)
						return m, errors.New("inputs changed since submission. Cancellation requested before upload")
					}
					t = &scanned
				}
				box := object{"id": m["sandbox_id"], "generation": m["generation"]}
				if field(box, "id") == "" || integer(box["generation"]) < 1 {
					return m, errors.New("missing sync target")
				}
				c.progress("%s    sandbox %s    generation %d", id, m["sandbox_id"], integer(m["generation"]))
				if _, e = c.push(box, *t, id, string(s.Request["exact"]) == "true", string(s.Request["delete"]) == "true", false); e != nil {
					var api *apiError
					if errors.As(e, &api) || strings.HasPrefix(e.Error(), "sync_conflict") || strings.HasPrefix(e.Error(), "input changed") {
						_, _ = c.cancel(id)
					}
					return m, e
				}
				committed = true
				continue
			}
		}
		if cmd == "" {
			cmd = id
			if isRun {
				cmd = field(m, "command_id")
			}
			if cmd != "" {
				c.progress("%s    boxmyagent logs %s --follow", cmd, cmd)
			}
		}
		if o.detach && (!isRun || committed || string(s.Request["sync"]) == "false" || done(m) || field(m, "state") == "running") {
			return m, nil
		}
		if cmd != "" && !c.json && poll.needOutput(m, after) {
			page, seq, e := c.output(cmd, after)
			if e != nil {
				if done(m) {
					c.progress("Output unavailable: %s", e)
					return m, nil
				}
				return m, e
			}
			advanced := seq > after
			after = seq
			if advanced && done(page) && !done(m) {
				// An output event can race the status read. Fetch the durable
				// result, including cleanup and artifacts, before returning.
				continue
			}
		}
		if done(m) {
			if isRun {
				c.progress("%s    %s    exit %v    artifacts %v    cleanup %v", id, field(m, "state"), m["exit_code"], m["artifact_status"], m["cleanup_status"])
			}
			if m["error"] != nil {
				c.progress("%v", m["error"])
			}
			return m, nil
		}
		if o.detach {
			e = c.waitTick(maxPoll)
		} else {
			e = poll.nextRead(c, start)
		}
		if e != nil {
			return m, e
		}
	}
}

func (c *client) resume(o options) (object, error) {
	var s submission
	key := "run:" + o.target
	if o.last {
		key = "last"
	}
	if e := c.load(key, &s); e != nil {
		if o.last || !errors.Is(e, os.ErrNotExist) {
			return nil, errors.New("saved submission unavailable for this checkout and principal")
		}
		s.Run = o.target
	}
	if s.Run == "" {
		if time.Now().After(s.Expires) {
			return nil, errors.New("local retry window expired. Verify the prior result")
		}
		if _, err := s.submit(c); err != nil {
			return nil, err
		}
	}
	return c.follow(o, s.Run, &s, nil)
}

func (c *client) run(o options) (object, error) {
	if len(o.argv) == 0 {
		return nil, errors.New("missing guest command. Pass -- COMMAND [ARGS...]")
	}
	var box object
	var err error
	if o.target != "" {
		box, err = c.box(o.target)
		if err != nil {
			return nil, err
		}
		c.progress("%s    generation %d    network %s", field(box, "id"), integer(box["generation"]), field(box, "network"))
	}
	if o.cmd == "exec" {
		env, e := environment(o.env)
		if e != nil {
			return nil, e
		}
		body := object{"argv": o.argv, "cwd": o.cwd, "env": env, "wait": false, "background": o.detach}
		if o.timeout > 0 {
			body["timeout"] = o.timeout
		}
		m, e := c.call("POST", boxPath(box)+"/commands", body, o.requestKey, integer(box["generation"]))
		if e != nil || o.detach {
			return m, e
		}
		if field(m, "id") == "" {
			return nil, errors.New("missing command ID")
		}
		return c.follow(o, field(m, "id"), nil, nil)
	}
	if box == nil && o.network != "" && o.network != "none" {
		c.progress("Warning: HTTPS requests are inspected by the gateway. Code can leave this sandbox.")
	}
	if o.cmd == "watch" {
		var previous submission
		if c.load("last", &previous) == nil && string(previous.Request["sandbox_id"]) == fmt.Sprintf("%q", field(box, "id")) {
			if previous.Run == "" {
				return nil, errors.New("prior submission unconfirmed. Inspect boxmyagent resume-run --last before restarting watch")
			}
			last, e := c.get("/runs/" + url.PathEscape(previous.Run))
			if e != nil {
				return nil, e
			}
			if !done(last) || field(last, "dispatch_state") == "uncertain" {
				return nil, fmt.Errorf("prior run %s requires review. Use boxmyagent status %s", previous.Run, previous.Run)
			}
		}
	}
	last := ""
	for {
		var t tree
		if !o.noSync {
			t, err = scan(o.cfg.Sync.Exclude)
			if err != nil {
				return nil, err
			}
			if last == t.digest() {
				if err = c.waitTick(350 * time.Millisecond); err != nil {
					return nil, err
				}
				continue
			}
			last = t.digest()
		}
		if o.cmd == "watch" {
			current, e := c.box(field(box, "id"))
			if e != nil {
				return nil, e
			}
			if field(current, "id") != field(box, "id") || current["generation"] != box["generation"] || current["policy_version"] != box["policy_version"] {
				return nil, errors.New("sandbox or policy changed. Review status and restart watch explicitly")
			}
		}
		s, e := c.newRun(o, box, t)
		if e != nil {
			return nil, e
		}
		accepted, e := s.submit(c)
		if e != nil {
			return accepted, e
		}
		m, e := c.follow(o, s.Run, &s, &t)
		if e != nil || o.cmd != "watch" || field(m, "state") == "interrupted" || field(m, "dispatch_state") == "not_started" {
			return m, e
		}
		// Rescan only after the previous run is terminal. Intermediate edits collapse
		// into one pending tree and no local watcher queue can grow without bound.
	}
}
