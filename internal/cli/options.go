package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"boxmyagent/internal/workspace"
	"github.com/BurntSushi/toml"
)

type job struct {
	Argv    []string `toml:"argv" json:"argv"`
	Collect []string `toml:"collect" json:"collect"`
}
type profile struct {
	Version int    `toml:"version" json:"version"`
	Image   string `toml:"image" json:"image"`
	Network string `toml:"network" json:"network"`
	Timeout int    `toml:"timeout_s" json:"timeout_s"`
	Sync    struct {
		Exclude []string `toml:"exclude" json:"exclude"`
		Exact   bool     `toml:"exact" json:"exact"`
		Delete  bool     `toml:"delete" json:"delete"`
	} `toml:"sync" json:"sync"`
	Env struct {
		Allow []string `toml:"allow" json:"allow"`
	} `toml:"env" json:"env"`
	Jobs map[string]job `toml:"jobs" json:"jobs"`
}

type options struct {
	cmd, target, job, source, url, image, backend, network, cwd, name, out, apply, mode, kind, snapshot, requestKey, expectedHash string
	timeout, count, after, cpu, memory, disk, gpu, version                                                                        int
	machine, keep, exact, del, noSync, detach, last, follow, preview, revoke, effective, closeInput, recursive                    bool
	argv, env, collects, paths, hosts, httpHosts                                                                                  []string
	cfg                                                                                                                           profile
	sources                                                                                                                       map[string]string
}

const usage = `boxmyagent [--json] COMMAND [options]
  login --url URL | doctor | backends | config show --effective
  sync-plan [--id BOX] | sync --id BOX | warmup --name NAME [--image NAME]
  run [--id BOX] [--collect PATH] [--keep] [--detach] -- COMMAND ...
  job run NAME [--id BOX] | watch --id BOX -- COMMAND ...
  exec BOX [--detach] -- COMMAND ... | terminal BOX
  resume-run --last | resume-run RUN | status ID | logs CMD [--follow] [--after-seq N]
  stdin CMD [--close] < input.txt
  artifacts RUN [--out DIR] | cancel RUN_OR_CMD | signal CMD interrupt|terminate|kill
  pull BOX [--path PATH] --preview | pull BOX --apply PREVIEW_ID
  create [--name NAME] | list | start|stop|suspend|resume|rm BOX | reset BOX [--snapshot ID]
  fork BOX --mode files|full [--count N] | snapshot BOX --kind files|disk|memory
  files list BOX [--path DIR] [--recursive] | files read BOX --path FILE
  files write BOX --path FILE [--mode 0755] [--expected-hash SHA256] < FILE
  files delete BOX --path PATH [--recursive] [--expected-hash SHA256]
  snapshots | snapshot-rm ID | cache stats|purge --id BOX
  network BOX --set none|public|allowlist [--allow-host HOST]
  network BOX --allow-http HOST | network BOX --revoke-http
  journal read BOX [--after-seq N] | journal append BOX < entry.json
  keys list | keys create [--request-key KEY] < key.json | keys revoke ID | audit
  secrets list | secrets put NAME < secret.json | secrets delete NAME
  grants put BOX NAME < grant.json | grants revoke BOX NAME
  agents create [--request-key KEY] < agent.json | agents get ID [--version N]
  sessions create [--request-key KEY] < session.json | sessions get ID
  sessions events ID [--after-seq N] [--follow] | sessions send ID < event.json
  sessions interrupt ID | sessions terminate ID
  mcp   (requires BOXMYAGENT_SESSION_ID and a scoped key)

Use --gpu-count N for create, warmup or a fresh run. Requires a qualified host.
Use --request-key KEY on session mutations to retrieve an earlier response.
Use --source DIR to select the checkout. Repeat --collect, --env NAME, --path,
--allow-host and --allow-http for multiple values. --timeout is in seconds.
--exact checks tree equality. --delete allows removal of unchanged synced files.
Public and allowlist networking use TLS inspection and can expose code.
Use BOXMYAGENT_URL and BOXMYAGENT_API_KEY or login for authentication.`

// Parse command-specific flags only. In particular, a misspelled preview
// must never turn into a mutation and flags after -- belong to the guest.
func parse(args []string) (options, error) {
	var o options
	var before []string
	for i, a := range args {
		if a == "--" {
			o.argv = args[i+1:]
			break
		}
		if a == "--json" {
			o.machine = true
			continue
		}
		before = append(before, a)
	}
	if len(before) == 0 {
		return o, errors.New("missing command")
	}
	o.cmd = before[0]
	rest := before[1:]
	take := func() string {
		if len(rest) == 0 || strings.HasPrefix(rest[0], "-") {
			return ""
		}
		s := rest[0]
		rest = rest[1:]
		return s
	}
	switch o.cmd {
	case "agents", "sessions", "files", "keys", "secrets", "grants", "journal", "cache", "config", "job":
		o.cmd += " " + take()
	}
	var flags string
	const input = "source exact delete"
	const compute = "image backend network allow-host gpu-count"
	const run = input + " " + compute + " disk-mb id cwd env timeout collect request-key keep detach no-sync"
	switch o.cmd {
	case "login":
		flags = "url"
	case "config show":
		flags = "effective source"
	case "doctor", "backends", "list", "audit", "snapshots", "keys list", "secrets list", "mcp":
	case "keys create", "agents create", "sessions create":
		flags = "request-key"
	case "create":
		flags = compute + " name snapshot cpu memory-mb disk-mb"
	case "warmup":
		flags = compute + " " + input + " name cpu memory-mb disk-mb"
	case "sync", "sync-plan":
		flags = input + " id"
	case "run", "watch":
		flags = run
	case "job run":
		o.job = take()
		flags = run
	case "cache stats", "cache purge":
		flags = "id"
	default:
		o.target = take()
		switch o.cmd {
		case "agents get":
			flags = "version"
		case "sessions get":
		case "sessions events":
			flags = "after-seq follow"
		case "sessions send", "sessions interrupt", "sessions terminate":
			flags = "request-key"
		case "resume-run":
			flags = "last source"
		case "pull":
			flags = "source path preview apply"
		case "status", "start", "stop", "suspend", "resume", "rm", "cancel", "snapshot-rm", "keys revoke", "secrets put", "secrets delete", "journal append", "terminal":
		case "journal read":
			flags = "after-seq"
		case "signal", "grants put", "grants revoke":
			o.name = take()
			if o.name == "" {
				return o, errors.New("missing name or signal")
			}
		case "exec":
			flags = "timeout env cwd detach request-key"
		case "fork":
			flags = "count mode"
		case "reset":
			flags = "snapshot"
		case "snapshot":
			flags = "kind name"
		case "network":
			flags = "set allow-host allow-http revoke-http"
		case "artifacts":
			flags = "out"
		case "files list":
			flags = "path recursive"
		case "files read":
			flags = "path"
		case "files write":
			flags = "path mode expected-hash"
		case "files delete":
			flags = "path recursive expected-hash"
		case "stdin":
			flags = "close"
		case "logs":
			flags = "follow after-seq"
		default:
			return o, fmt.Errorf("unknown command %q. See boxmyagent help", o.cmd)
		}
		if o.target == "" && o.cmd != "resume-run" {
			return o, errors.New("missing target")
		}
	}
	if len(o.argv) > 0 && o.cmd != "run" && o.cmd != "watch" && o.cmd != "exec" {
		return o, errors.New("unexpected guest command")
	}
	f := flag.NewFlagSet(o.cmd, flag.ContinueOnError)
	f.SetOutput(io.Discard)
	str := map[string]*string{"expected-hash": &o.expectedHash, "source": &o.source, "url": &o.url, "name": &o.name, "image": &o.image, "backend": &o.backend, "cwd": &o.cwd, "network": &o.network, "set": &o.network, "id": &o.target, "out": &o.out, "apply": &o.apply, "mode": &o.mode, "kind": &o.kind, "snapshot": &o.snapshot, "request-key": &o.requestKey}
	num := map[string]*int{"gpu-count": &o.gpu, "version": &o.version, "timeout": &o.timeout, "after-seq": &o.after, "count": &o.count, "cpu": &o.cpu, "memory-mb": &o.memory, "disk-mb": &o.disk}
	boolean := map[string]*bool{"recursive": &o.recursive, "close": &o.closeInput, "effective": &o.effective, "exact": &o.exact, "delete": &o.del, "detach": &o.detach, "keep": &o.keep, "last": &o.last, "follow": &o.follow, "preview": &o.preview, "revoke-http": &o.revoke, "no-sync": &o.noSync}
	multi := map[string]*[]string{"env": &o.env, "collect": &o.collects, "path": &o.paths, "allow-host": &o.hosts, "allow-http": &o.httpHosts}
	for _, k := range strings.Fields(flags) {
		switch {
		case str[k] != nil:
			f.StringVar(str[k], k, "", "")
		case boolean[k] != nil:
			f.BoolVar(boolean[k], k, false, "")
		case num[k] != nil:
			f.IntVar(num[k], k, map[string]int{"count": 1}[k], "")
		default:
			f.Func(k, "", func(v string) error {
				if v == "" {
					return errors.New("empty value")
				}
				*multi[k] = append(*multi[k], v)
				return nil
			})
		}
	}
	if e := f.Parse(rest); e != nil {
		return o, e
	}
	var invalid string
	f.Visit(func(v *flag.Flag) {
		if (v.Name == "version" || v.Name == "gpu-count" || v.Name == "disk-mb") && *num[v.Name] < 1 {
			invalid = v.Name
		}
	})
	if invalid != "" {
		return o, fmt.Errorf("--%s must be a positive integer", invalid)
	}
	if o.disk > 0 && o.target != "" {
		return o, errors.New("--disk-mb requires a new sandbox")
	}
	if o.gpu > 0 && o.target != "" {
		return o, errors.New("--gpu-count requires a new sandbox")
	}
	if f.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q. Use -- before a guest command", f.Arg(0))
	}
	if strings.HasPrefix(o.cmd, "files ") && (len(o.paths) > 1 || len(o.paths) == 0 && o.cmd != "files list") {
		return o, errors.New("specify one --path")
	}
	if o.cmd == "watch" && (o.machine || o.detach || o.noSync || o.requestKey != "") {
		return o, errors.New("watch needs foreground sync and generates its own retry keys. For JSON, use run")
	}
	if (o.cmd == "watch" || o.cmd == "sync" || strings.HasPrefix(o.cmd, "cache ")) && o.target == "" {
		return o, errors.New("missing --id")
	}
	if o.cmd == "warmup" && o.name == "" {
		return o, errors.New("warmup requires --name")
	}
	if o.cmd == "pull" && (o.preview == (o.apply != "") || o.apply != "" && len(o.paths) > 0) {
		return o, errors.New("use --preview [--path PATH] or --apply PREVIEW_ID")
	}
	if o.cmd == "resume-run" && o.last == (o.target != "") {
		return o, errors.New("use --last or a run ID")
	}
	if o.cmd == "fork" && (o.mode != "files" && o.mode != "full" || o.count < 1) {
		return o, errors.New("specify --mode files or full and a positive count")
	}
	if o.cmd == "snapshot" && o.kind == "" {
		return o, errors.New("specify --kind files, disk or memory")
	}
	if o.cmd == "network" && (o.network != "" && (o.revoke || len(o.httpHosts) > 0) || o.network == "" && o.revoke == (len(o.httpHosts) > 0)) {
		return o, errors.New("choose one of --set MODE, --allow-http HOST or --revoke-http")
	}
	if len(o.hosts) > 0 && o.network != "allowlist" {
		return o, errors.New("--allow-host requires allowlist mode")
	}
	if o.machine && (o.cmd == "terminal" || o.cmd == "login" || o.cmd == "mcp") {
		return o, errors.New("--json unavailable for interactive commands")
	}
	if o.timeout < 0 || o.after < 0 || o.cpu < 0 || o.memory < 0 || o.disk < 0 {
		return o, errors.New("negative argument")
	}
	for _, v := range []string{o.target, o.name, o.snapshot} {
		if v == "." || v == ".." || strings.ContainsAny(v, "/\\?#\r\n") {
			return o, errors.New("invalid target or name")
		}
	}
	return o, nil
}

func readProfile(file string, b []byte, p *profile, sources map[string]string) error {
	md, e := toml.Decode(string(b), p)
	if e != nil {
		return fmt.Errorf("%s: %w", file, e)
	}
	if keys := md.Undecoded(); len(keys) > 0 {
		k := keys[0]
		line := 1
		for i, s := range strings.Split(string(b), "\n") {
			if strings.Contains(strings.SplitN(s, "=", 2)[0], k[len(k)-1]) {
				line = i + 1
				break
			}
		}
		return fmt.Errorf("%s:%d: unknown field %s. Remove it or use a supported v1 setting", file, line, k)
	}
	if p.Version != 1 {
		return fmt.Errorf("%s: expected version = 1", file)
	}
	for _, k := range md.Keys() {
		sources[k.String()] = file
	}
	return nil
}

// Keep both versions' endpoint and submission state outside the upload
// tree. Read only regular profile files owned by the current account.
func userProfile(cwd, dir string) ([]byte, error) {
	resolved, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		resolved = dir
	} else if err != nil {
		return nil, err
	}
	if rel, err := filepath.Rel(cwd, resolved); err != nil || filepath.IsLocal(rel) {
		return nil, errors.New("choose a checkout outside the client configuration tree")
	}
	if rel, err := filepath.Rel(resolved, cwd); err != nil || filepath.IsLocal(rel) {
		return nil, errors.New("choose a checkout outside the client configuration tree")
	}
	st, err := os.Lstat(filepath.Join(dir, "profile.toml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !regularInput(st) || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("profile must be a private regular file")
	}
	user, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer user.Close()
	_, data, err := readLocal(user, "profile.toml")
	return data, err
}

func (o *options) configure() error {
	if o.source != "" {
		if e := os.Chdir(o.source); e != nil {
			return e
		}
	}
	switch o.cmd {
	case "warmup", "run", "watch", "job run", "config show", "sync-plan", "sync", "pull":
	default:
		return nil
	}
	p := profile{Version: 1, Network: "none", Timeout: 60}
	o.sources = map[string]string{"image": "server default", "network": "default", "timeout_s": "default"}
	root, e := os.OpenRoot(".")
	if e != nil {
		return e
	}
	defer root.Close()
	_, b, e := readLocal(root, "boxmyagent.toml")
	if e == nil {
		if e = readProfile("boxmyagent.toml", b, &p, o.sources); e != nil {
			return e
		}
	} else if !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	dir, e := configDir()
	if e != nil {
		return e
	}
	cwd, e := filepath.Abs(".")
	if e != nil {
		return e
	}
	cwd, e = filepath.EvalSymlinks(cwd)
	if e != nil {
		return e
	}
	for _, part := range strings.Split(cwd, string(filepath.Separator)) {
		if workspace.PrivateMetadata(part) {
			return errors.New("choose a checkout outside client metadata and staging directories")
		}
	}
	// Only the user's protected profile or flags may enable privileged options.
	trusted := profile{Version: 1}
	b, e = userProfile(cwd, dir)
	if e != nil {
		return e
	}
	if b != nil {
		file := filepath.Join(dir, "profile.toml")
		if e = readProfile(file, b, &trusted, o.sources); e != nil {
			return e
		}
		projectExcludes := slices.Clone(p.Sync.Exclude)
		if e = readProfile(file, b, &p, o.sources); e != nil {
			return e
		}
		p.Sync.Exclude = append(projectExcludes, trusted.Sync.Exclude...)
	}
	// Preserve historical exclusions without enabling old jobs, credentials,
	// environment forwarding, network settings or destructive sync options.
	oldProfile, e := userProfile(cwd, filepath.Join(filepath.Dir(dir), "agentsbx"))
	if e != nil {
		return e
	}
	_, oldProject, e := readLocal(root, "agentsbx.toml")
	if e != nil && !errors.Is(e, fs.ErrNotExist) {
		return e
	}
	for _, data := range [][]byte{oldProject, oldProfile} {
		if len(data) == 0 {
			continue
		}
		var previous struct{ Sync struct{ Exclude []string } }
		if _, e := toml.Decode(string(data), &previous); e != nil {
			return errors.New("cannot safely load previous sync exclusions. Check agentsbx.toml and the legacy profile")
		}
		p.Sync.Exclude = append(p.Sync.Exclude, previous.Sync.Exclude...)
	}
	if o.image != "" {
		p.Image = o.image
		o.sources["image"] = "flag"
	}
	if o.network != "" {
		p.Network = o.network
		o.sources["network"] = "flag"
	}
	if o.timeout > 0 {
		p.Timeout = o.timeout
		o.sources["timeout_s"] = "flag"
	}
	if o.exact {
		p.Sync.Exact = true
		o.sources["sync.exact"] = "flag"
	}
	if o.del {
		p.Sync.Delete = true
		o.sources["sync.delete"] = "flag"
	}
	if p.Timeout < 1 {
		return errors.New("timeout_s must be positive")
	}
	if o.cmd == "run" || o.cmd == "watch" || o.cmd == "job run" || o.cmd == "warmup" || o.cmd == "sync" {
		if p.Sync.Delete && !o.del && !trusted.Sync.Delete {
			return errors.New("approval_required: explicitly pass --delete or disable sync.delete")
		}
		if o.cmd != "sync" && o.target == "" && p.Network != "none" && o.network == "" && trusted.Network != p.Network {
			return errors.New("approval_required: explicitly pass --network or use --network none")
		}
		if o.target != "" && (o.network != "" || o.backend != "" || o.image != "") {
			return errors.New("use network or create to change settings on an existing target")
		}
		if o.cmd != "sync" && o.cmd != "warmup" {
			for _, name := range p.Env.Allow {
				if !slices.Contains(trusted.Env.Allow, name) && !slices.Contains(o.env, name) {
					return fmt.Errorf("approval_required: use --env %s or remove it from env.allow", name)
				}
			}
			o.env = append(o.env, p.Env.Allow...)
		}
	}
	o.cfg = p
	o.timeout, o.image, o.network, o.exact, o.del = p.Timeout, p.Image, p.Network, p.Sync.Exact, p.Sync.Delete
	if o.cmd == "job run" {
		j, ok := p.Jobs[o.job]
		if !ok {
			return fmt.Errorf("unknown job %q", o.job)
		}
		o.argv = j.Argv
		if len(o.collects) == 0 {
			o.collects = j.Collect
		}
	}
	return nil
}

func environment(names []string) (map[string]string, error) {
	env := map[string]string{}
	for _, name := range names {
		upper := strings.ToUpper(name)
		if strings.HasPrefix(upper, "BOXMYAGENT_") || strings.HasPrefix(upper, "AGENTSBX_") || strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") || strings.HasSuffix(upper, "KEY") {
			return nil, fmt.Errorf("refusing credential-like variable %q. Use a gateway grant", name)
		}
		v, ok := os.LookupEnv(name)
		if !ok {
			return nil, fmt.Errorf("missing environment variable %q", name)
		}
		env[name] = v
	}
	return env, nil
}
