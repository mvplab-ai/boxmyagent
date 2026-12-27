package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"boxmyagent/internal/mcp"
	"github.com/gorilla/websocket"
)

func Main(ctx context.Context, args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println(usage)
		return 0
	}
	o, err := parse(args)
	if err == nil {
		err = o.configure()
	}
	var m object
	if err == nil {
		m, err = dispatch(ctx, o)
	}
	code := 0
	switch o.cmd {
	case "run", "job run", "resume-run", "exec", "watch":
		if !o.detach {
			code = exitCode(m)
		}
	}
	if err != nil {
		code = 125
		if ctx.Err() != nil {
			code = 130
		}
		if !o.machine {
			fmt.Fprintln(os.Stderr, err)
			return code
		}
		if m == nil {
			m = object{}
		}
		var api *apiError
		if errors.As(err, &api) {
			m["error"] = api.Data["error"]
		} else {
			kind := "client_error"
			if prefix, _, ok := strings.Cut(err.Error(), ":"); ok && (prefix == "sync_conflict" || prefix == "approval_required") {
				kind = prefix
			}
			m["error"] = object{"code": kind, "message": err.Error()}
		}
	}
	if o.machine {
		if m == nil {
			m = object{}
		}
		if e := json.NewEncoder(os.Stdout).Encode(m); e != nil {
			return 125
		}
	} else if m != nil {
		switch o.cmd {
		case "logs", "watch":
		case "exec", "run", "job run", "resume-run":
			if o.detach {
				id := field(m, "run_id")
				if id == "" {
					id = field(m, "id")
				}
				fmt.Println(id)
			}
		default:
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			if err := enc.Encode(m); err != nil {
				return 125
			}
		}
	}
	return code
}

func dispatch(ctx context.Context, o options) (object, error) {
	switch o.cmd {
	case "mcp":
		return nil, mcp.Main(ctx, os.Stdin, os.Stdout)
	case "login":
		return nil, login(o.url)
	case "config show":
		return object{"effective": o.cfg, "sources": o.sources}, nil
	case "sync-plan":
		if o.target == "" {
			t, e := scan(o.cfg.Sync.Exclude)
			if e != nil {
				return nil, e
			}
			return t.preview(), nil
		}
	}
	c, err := newClient(ctx, o.machine)
	if err != nil {
		return nil, err
	}
	switch o.cmd {
	case "run", "watch", "job run", "resume-run", "pull":
		c.expireState()
	}
	id := url.PathEscape(o.target)
	switch o.cmd {
	case "doctor":
		h, e := c.get("/health")
		if e == nil && (h["ok"] != true || field(h, "protocol") != "v1" || field(h, "default_image") == "" || h["limits"] == nil || h["backends"] == nil) {
			return h, errors.New("health check failed. Inspect backend status")
		}
		return h, e
	case "agents create":
		return c.fromStdin("POST", "/agents", 0, o.requestKey)
	case "agents get":
		path := "/agents/" + id
		if o.version > 0 {
			path += fmt.Sprintf("?version=%d", o.version)
		}
		return c.get(path)
	case "sessions create":
		return c.fromStdin("POST", "/sessions", 0, o.requestKey)
	case "sessions get":
		return c.get("/sessions/" + id)
	case "sessions events":
		return c.sessionEvents(id, o.after, o.follow)
	case "sessions send":
		return c.fromStdin("POST", "/sessions/"+id+"/events", 0, o.requestKey)
	case "sessions interrupt":
		return c.call("POST", "/sessions/"+id+"/events", object{"interrupt": true}, o.requestKey, 0)
	case "sessions terminate":
		return c.call("DELETE", "/sessions/"+id, nil, o.requestKey, 0)
	case "backends", "audit", "snapshots":
		return c.get("/" + o.cmd)
	case "list":
		return c.get("/sandboxes")
	case "status":
		for prefix, path := range map[string]string{"run_": "runs", "cmd_": "commands", "op_": "operations", "snap_": "snapshots", "ses_": "sessions", "agent_": "agents"} {
			if strings.HasPrefix(o.target, prefix) {
				return c.get("/" + path + "/" + id)
			}
		}
		return c.box(o.target)
	case "run", "exec", "watch", "job run":
		return c.run(o)
	case "resume-run":
		return c.resume(o)
	case "cancel":
		return c.cancel(o.target)
	case "signal":
		return c.call("POST", "/commands/"+id+"/signal", object{"signal": o.name}, "", 0)
	case "stdin":
		data, e := io.ReadAll(io.LimitReader(os.Stdin, 65537))
		if e != nil || len(data) > 65536 {
			return nil, errors.New("supply up to 64 KiB on stdin")
		}
		return c.call("POST", "/commands/"+id+"/stdin", object{"data": string(data), "close": o.closeInput}, "", 0)
	case "logs":
		return c.logs(o)
	case "artifacts":
		return c.artifacts(o.target, o.out)
	case "keys list", "secrets list":
		return c.get("/" + strings.Fields(o.cmd)[0])
	case "keys revoke", "secrets delete", "snapshot-rm":
		return c.call("DELETE", "/"+map[string]string{"keys revoke": "keys", "secrets delete": "secrets", "snapshot-rm": "snapshots"}[o.cmd]+"/"+id, nil, "", 0)
	case "keys create":
		return c.fromStdin("POST", "/keys", 0, o.requestKey)
	case "secrets put":
		return c.fromStdin("PUT", "/secrets/"+id, 0, "")
	case "create", "warmup", "sync", "sync-plan":
		return c.prepare(o)
	}
	box, e := c.box(o.target)
	if e != nil {
		return nil, e
	}
	base, gen := boxPath(box), integer(box["generation"])
	switch o.cmd {
	case "files list", "files read", "files write", "files delete":
		return c.file(o, base, gen)
	case "pull":
		return c.pull(box, o.paths, o.apply, o.cfg.Sync.Exclude)
	case "terminal":
		return nil, c.terminal(base, gen)
	case "journal read":
		return c.get(fmt.Sprintf("%s/journal?after_seq=%d", base, o.after))
	case "journal append":
		return c.fromStdin("POST", base+"/journal", gen, "")
	case "grants put":
		return c.fromStdin("PUT", base+"/grants/"+url.PathEscape(o.name), gen, "")
	case "grants revoke":
		return c.call("DELETE", base+"/grants/"+url.PathEscape(o.name), nil, "", gen)
	case "cache stats":
		return c.get(base + "/cache")
	case "cache purge":
		return c.call("DELETE", base+"/cache", nil, "", gen)
	case "network":
		if o.network != "" {
			if o.network != "none" {
				c.progress("Warning: HTTPS requests are inspected by the gateway. Code can leave this sandbox.")
			}
			return c.call("PUT", base+"/network", object{"network": o.network, "allowed_hosts": o.hosts, "policy_version": box["policy_version"]}, "", gen)
		}
		if o.revoke {
			o.httpHosts = []string{}
		} else {
			c.progress("Warning: HTTP downloads are plaintext for up to ten minutes. Verify checksums.")
		}
		return c.call("PUT", base+"/http-exception", object{"http_hosts": o.httpHosts, "policy_version": box["policy_version"]}, "", gen)
	case "rm":
		return c.operation("DELETE", base, nil, gen)
	case "start", "stop", "suspend", "resume":
		return c.operation("POST", base+"/"+o.cmd, object{}, gen)
	case "reset":
		return c.operation("POST", base+"/reset", object{"snapshot_id": o.snapshot}, gen)
	case "snapshot":
		return c.operation("POST", base+"/snapshots", object{"kind": o.kind, "name": o.name}, gen)
	case "fork":
		return c.operation("POST", base+"/fork", object{"count": o.count, "mode": o.mode}, gen)
	}
	return nil, errors.New("unsupported command")
}

func (c *client) fromStdin(method, path string, gen int, key string) (object, error) {
	data, e := io.ReadAll(io.LimitReader(os.Stdin, 1<<20+1))
	var m object
	if e != nil || len(data) > 1<<20 || json.Unmarshal(data, &m) != nil || m == nil {
		return nil, errors.New("supply one JSON object up to 1 MiB on stdin")
	}
	return c.call(method, path, m, key, gen)
}

func (c *client) operation(method, path string, body any, gen int) (object, error) {
	m, e := c.call(method, path, body, "", gen)
	if e != nil {
		return nil, e
	}
	op := field(m, "operation_id")
	if op == "" {
		return m, errors.New("missing operation ID")
	}
	c.progress("Operation %s", op)
	var poll pollDelay
	for {
		start := time.Now()
		status, e := c.get("/operations/" + url.PathEscape(op))
		if e != nil {
			return m, e
		}
		if done(status) {
			m["operation"] = status
			m["state"] = status["state"]
			if field(status, "state") != "succeeded" {
				return m, fmt.Errorf("operation %s failed: %v", op, status["error"])
			}
			return m, nil
		}
		if e = poll.pause(c, start); e != nil {
			return m, e
		}
	}
}

func (c *client) prepare(o options) (object, error) {
	var t tree
	var e error
	if o.cmd != "create" {
		t, e = scan(o.cfg.Sync.Exclude)
		if e != nil {
			return nil, e
		}
	}
	if o.cmd == "create" || o.cmd == "warmup" {
		if o.network == "" {
			o.network = "none"
		}
		if o.network != "none" {
			c.progress("Warning: HTTPS requests are inspected by the gateway. Code can leave this sandbox.")
		}
		body := object{"policy": object{"network": o.network, "allowed_hosts": o.hosts}}
		for k, v := range map[string]string{"name": o.name, "snapshot_id": o.snapshot, "image": o.image, "backend": o.backend} {
			if v != "" {
				body[k] = v
			}
		}
		for k, v := range map[string]int{"gpu_count": o.gpu, "cpu": o.cpu, "memory_mb": o.memory, "disk_mb": o.disk} {
			if v > 0 {
				body[k] = v
			}
		}
		m, e := c.operation("POST", "/sandboxes", body, 0)
		if e != nil || o.cmd == "create" {
			return m, e
		}
		o.target = field(m, "id")
		c.progress("Created %s    %s", o.target, o.name)
	}
	box, e := c.box(o.target)
	if e != nil {
		return nil, e
	}
	result, e := c.push(box, t, "", o.exact, o.del, o.cmd == "sync-plan")
	if e != nil {
		return object{"sandbox_id": field(box, "id")}, e
	}
	result["sandbox_id"] = field(box, "id")
	if o.cmd == "sync-plan" {
		result["local"] = t.preview()
	}
	return result, nil
}

func (c *client) terminal(path string, gen int) error {
	u, _ := url.Parse(c.base + "/v1" + path + "/terminal")
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+c.token)
	h.Set("If-Match", fmt.Sprintf("\"%d\"", gen))
	conn, res, err := websocket.DefaultDialer.DialContext(c.ctx, u.String(), h)
	if err != nil {
		if res != nil {
			res.Body.Close()
			return fmt.Errorf("terminal unavailable: %s", res.Status)
		}
		return err
	}
	defer conn.Close()
	conn.SetReadLimit(1 << 20)
	stop := context.AfterFunc(c.ctx, func() { conn.Close() })
	defer stop()
	stty := func(args ...string) ([]byte, error) {
		cmd := exec.Command("stty", args...)
		cmd.Stdin = os.Stdin
		return cmd.Output()
	}
	if saved, e := stty("-g"); e == nil {
		if _, e = stty("raw", "-echo"); e != nil {
			return e
		}
		defer stty(strings.TrimSpace(string(saved)))
	}
	go func() {
		buf := make([]byte, 16384)
		for {
			n, e := os.Stdin.Read(buf)
			if n > 0 && conn.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				conn.Close()
				return
			}
			if e != nil {
				_ = conn.WriteMessage(websocket.BinaryMessage, []byte{4})
				return
			}
		}
	}()
	for {
		_, b, e := conn.ReadMessage()
		if websocket.IsCloseError(e, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
			return nil
		}
		if e != nil {
			return e
		}
		if _, e = os.Stdout.Write(b); e != nil {
			return e
		}
	}
}
