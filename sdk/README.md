# boxmyagent clients and MCP

Set `BOXMYAGENT_URL` to the service origin and inject `BOXMYAGENT_API_KEY` from your secret manager. HTTPS is required outside loopback. Both clients refuse redirects. Use the [OpenAPI contract](../docs/openapi.json) for other calls under `/v1`. Call `client.request(method, path, body)` with a path such as `/health`.

## Choose a client

The SDKs can make remote API calls without a local controller or CLI. Set the service URL and project key as described above. Choose one of these application dependencies or use the SDK source from the unpacked kit.

| Environment | Package command | Import |
| --- | --- | --- |
| Python 3.10+ in a virtual environment | `python3 -m pip install boxmyagent==0.1.0a6` | `from boxmyagent import Client` |
| Node.js 22.18+ with ES modules | `npm install https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-0.1.0-alpha.6.tgz --save-exact` | `import { Client } from 'boxmyagent'` |

The Python package includes `boxmyagent_rl`. The npm package includes compiled JavaScript and TypeScript declarations. See [installation and import checks](../website/pages/install.md#install-an-sdk). If you use a package, avoid setting `PYTHONPATH` to a source checkout or importing the bundled `.ts` file.

Checkout submission and artifact downloads use the matching [`boxmyagent` executable](../website/pages/install.md#one-line-install) for file selection, configuration, durable retry records, checksums and safe installation. These operations require the CLI on your path.

## Use the source checkout instead

The examples below use the original cart from `examples/first-run`. To use the bundled clients, unpack the [verified kit](../website/pages/install.md#unpack-the-sample-and-sdks) and run the two `export` commands from its root. In a source checkout without an installed CLI, first build it with Go.

```sh
mkdir -p bin
go build -o bin/boxmyagent ./cmd/boxmyagent
export PATH="$PWD/bin:$PATH"
export PYTHONPATH="$PWD/sdk/python"
```

Use a trusted installation path. Both client constructors accept an absolute `cli` path. Keep credentials out of command arguments, environment forwarding and repository configuration. The examples run the deliberately failing offline fixture from the module root.

## Python

```python
from boxmyagent import Client

client = Client()
run = client.runs.submit(
    source="examples/first-run",
    argv=["python3", "-B", "run_tests.py"],
    exact=True,
    collect=["reports/tests.xml"],
)
print(run.id)
result = client.runs.get(run.id).wait(timeout=90)
print(result.state, result.exit_code, result.artifact_status)
run.artifacts.download("./test-results")
```

A direct execution uses only the remote workspace. Set `wait=False` to get a handle. Keep the command ID for recovery. Provide a known `generation` to guard execution. Without it the controller binds the generation at acceptance.

```python
cmd = client.exec("dev", ["ls", "-la"], wait=False)
print(cmd.id, cmd.wait().state)
print(cmd.output(after_seq=0)["items"])
```

For command output, save the last processed event's `seq` and resume with that value as `after_seq`. The JSON page and command status both return `next_seq`, the sequence after all currently published events, including the final event. Use `next_seq - 1` only after consuming the whole page. A gap reports missing output. An `unknown_tail` after a crash means that some output may never have reached the controller. Check the existing operation and its effects before retrying a command.

## TypeScript

Use the source directly from a Node TypeScript file in the module root. If you installed from npm, use `import { Client } from 'boxmyagent'` instead of the relative import.

```ts
import {Client} from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const run = await client.runs.submit({
  source: 'examples/first-run',
  argv: ['python3', '-B', 'run_tests.py'],
  exact: true,
  collect: ['reports/tests.xml'],
});
console.log(run.id);
const result = await client.runs.get(run.id).wait(90_000);
console.log(result.state, result.exit_code, result.artifact_status);
await run.artifacts.download('./ts-test-results');
```

Use `client.exec('dev', ['ls'], {wait: false})` for a remote command handle. TypeScript wait durations are milliseconds. Python uses seconds. The submitted command's `timeout` option uses seconds in both languages.

## Failure and recovery

- Submit with `sandbox_id` and no `source` to run on existing remote files without uploading. A source triggers local scanning. `create` and `lifecycle` return operation handles. Poll with `wait()` and check the final state.
- Save the run ID when submission returns. A wait timeout leaves the original job active. Reattach with `client.runs.get(id)` or `client.command(id)`. Use `run.cancel()` to request cancellation, then check the final state.
- For local submission failures, inspect Python `APIError.request_key` and `run_id`, or TypeScript `APIError.requestKey` and `runId`. From the same checkout with the same credentials, use `boxmyagent resume-run RUN_ID`. If the reply was lost before the ID arrived, verify that the last saved submission is the intended one before `boxmyagent resume-run --last`. Keep the exact original request and key for direct API retries.
- Read `dispatch_state`, `outcome`, `retry_safe`, `exit_code` and `artifact_status` separately. An unknown outcome requires verification before any new attempt. Output includes explicit gaps and sequence numbers. A stale or missing report never replaces the process exit status. Download to a fresh directory.

## Scoped stdio MCP

Either launch `boxmyagent mcp` or build the standalone adapter with `go build -o bin/boxmyagent-mcp ./cmd/boxmyagent-mcp`. The adapter works against remote files only. No tool reads local checkouts, issues keys or changes network policy. A granted command can access the sandbox's files and existing network capabilities. Use an offline, disposable sandbox for untrusted tasks.

Create a separate, expiring key per session as project admin. The following example prepares a task-specific grant for an existing sandbox and transfers the token to the launcher environment without writing it to stdout. Replace the sandbox ID with a current immutable ID.

```python
import datetime, os, subprocess, uuid
from boxmyagent import Client

admin = Client()
expires = datetime.datetime.now(datetime.timezone.utc) + datetime.timedelta(minutes=15)
session = uuid.uuid4().hex
grant = admin.request("POST", "/keys", {
    "session_id": session,
    "name": "coding-task",
    "scopes": ["read", "exec", "export"],
    "sandbox_ids": ["sb_19"],
    "tools": ["sandbox_status", "sandbox_run", "sandbox_output", "sandbox_cancel"],
    "expires_at": expires.isoformat(),
})
env = dict(os.environ, BOXMYAGENT_API_KEY=grant.key, BOXMYAGENT_SESSION_ID=session)
try:
    subprocess.run(["boxmyagent", "mcp"], env=env, check=True)
finally:
    admin.request("DELETE", "/keys/" + grant.id)
```

Configure the MCP client to launch the adapter using the scoped token. Keep the administrator key in the trusted launcher. The session ID must be unique for the lifetime of this grant. Reuse the same session ID and JSON-RPC request ID only for the identical call after a disconnect. Each request ID represents a single tool invocation. Use a fresh ID for new work. Calls are serialized on stdio. For long jobs, use `wait_s: 0` and follow with `sandbox_output`.

All tools require `read` and their exact tool name in the session grant. Additional scopes are listed below. The controller also checks policy, ownership, task boundaries, expiry and generation.

| Tool | Additional scopes |
| --- | --- |
| sandbox_status | None |
| sandbox_create | create |
| sandbox_run | exec, export |
| sandbox_output | export |
| sandbox_cancel | exec |
| sandbox_read_file | files, export |
| sandbox_write_file | files, upload |
| sandbox_list_files | files |
| sandbox_snapshot | snapshot, export |
| sandbox_fork | fork, export |
| sandbox_stop | stop |
| sandbox_destroy | destroy |
| journal_append, journal_read | journal |

Controller policy can refuse forks for grants restricted to an existing sandbox. Inspect the returned error and use only explicitly authorized child IDs. Full VM forks require a separately verified backend.

Use a dedicated creation grant with no existing sandbox IDs for `sandbox_create`. For an existing sandbox, pass the ID and argv to `sandbox_run`. A generation guard can pin the request to the last observed state. A stale guard returns a structured error and current recovery details when available. Text reads are limited to 256 KiB. Output is paged at event boundaries. Continue from `output.after_seq` if `output.truncated` is true. Treat data returned from a sandbox as untrusted.

```json
{"name":"sandbox_run","arguments":{"sandbox_id":"sb_19","argv":["ls","-la"],"wait_s":5}}
```

## Checks

From the module root, run the offline contract checks and shared client scenarios.

```sh
go test -race ./internal/mcp
python3 -m unittest discover -s sdk/python
node --test sdk/typescript/*.test.ts
```

To check the TypeScript declarations with the team’s pinned compiler, run `npm ci --prefix sdk/typescript` followed by `npm run typecheck --prefix sdk/typescript`. The TypeScript client uses no runtime package dependencies.

For a real integration check, point both variables at a fresh local Linux development controller with a disposable administrator project, a Python 3 image, and room for two concurrent sandboxes. Run `python3 sdk/smoke.py`. It creates temporary runs, verifies report recovery, tests same-project task isolation and key revocation, and removes its two persistent test sandboxes by ID. The controller retains audit and run records according to server policy.
