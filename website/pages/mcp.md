# Connect an MCP client

Give an editor or coding agent a short-lived grant for one remote sandbox. Start with status and file listings. Add command execution only when the task requires it.

## Choose the tools

The adapter reads one JSON-RPC message per line on standard input and writes replies on standard output. It works with files already in the sandbox. Use the [CLI](cli.md) to upload a checkout first.

Every tool needs the `read` scope **and** its exact name in the grant's `tools` array. The table lists the additional scopes. A missing scope can hide a tool from `tools/list` even if the grant names it.

| Tool | Additional scopes |
| --- | --- |
| `sandbox_status` | None |
| `sandbox_list_files` | `files` |
| `sandbox_read_file` | `files`, `export` |
| `sandbox_write_file` | `files`, `upload` |
| `sandbox_run` | `exec`, `export` |
| `sandbox_output` | `export` |
| `sandbox_cancel` | `exec` |
| `sandbox_create` | `create` |
| `sandbox_snapshot` | `snapshot`, `export` |
| `sandbox_fork` | `fork`, `export` |
| `sandbox_stop` | `stop` |
| `sandbox_destroy` | `destroy` |
| `journal_append`, `journal_read` | `journal` |

**Command execution can read or change files through the guest process.** Even if you omit the file tools, a command can use the sandbox's existing files and network permissions. Review the [security model](security.md) before enabling `sandbox_run`.

![A read-only session is bound to sandbox A. Read and files scopes plus the status and list tool names allow checking A and listing its files. Checking B, downloading bytes or executing code fails for a different reason in each case.](figures/tool-grant.svg)
A tool call needs an active session, an allowed sandbox, an authorized tool and its API scopes. Here the editor can inspect status and filenames.

## Test a read-only grant

Use a trusted operator shell with an administrator key for a disposable project. Set `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` through your secret manager. Build the adapter and load the [Python SDK](sdk.md) from the repository root.

```sh
make cli
export PYTHONPATH="$PWD/sdk/python"
```

Save this as `check_mcp.py` in the repository root. Run `python3 -B check_mcp.py sb_ID` with the immutable ID of an existing, running [workspace](workspaces.md). The script checks the target, creates a 15-minute grant, lists its tools and reads the sandbox status. It passes only the task key to the adapter and revokes it when the check finishes.

```python
import datetime as dt
import json
import os
from pathlib import Path
import subprocess
import sys
import uuid
from boxmyagent import Client

admin = Client()
box = admin.sandbox(sys.argv[1])
if box.id != sys.argv[1] or box.state != "running":
    raise SystemExit("Use the ID of a running sandbox")
session = uuid.uuid4().hex
expires = dt.datetime.now(dt.timezone.utc) + dt.timedelta(minutes=15)
tools = ["sandbox_status", "sandbox_list_files"]
grant = admin.request(
    "POST",
    "/keys",
    {
        "name": "inspect-" + session,
        "session_id": session,
        "sandbox_ids": [box.id],
        "expires_at": expires.isoformat(),
        "scopes": ["read", "files"],
        "tools": tools,
    },
)
try:
    env = {
        "BOXMYAGENT_URL": os.environ["BOXMYAGENT_URL"],
        "BOXMYAGENT_API_KEY": grant.key,
        "BOXMYAGENT_SESSION_ID": session,
    }
    if "SSL_CERT_FILE" in os.environ:
        env["SSL_CERT_FILE"] = os.environ["SSL_CERT_FILE"]
    frames = [
        {
            "id": 1,
            "method": "initialize",
            "params": {
                "protocolVersion": "2025-11-25",
                "capabilities": {},
                "clientInfo": {"name": "inspection", "version": "1"},
            },
        },
        {"method": "notifications/initialized"},
        {"id": 2, "method": "tools/list"},
        {
            "id": 3,
            "method": "tools/call",
            "params": {
                "name": "sandbox_status",
                "arguments": {"sandbox_id": box.id},
            },
        },
    ]
    wire = "".join(json.dumps({"jsonrpc": "2.0", **f}) + "\n" for f in frames)
    proc = subprocess.run(
        [str(Path("bin/boxmyagent-mcp").resolve())],
        input=wire,
        env=env,
        text=True,
        capture_output=True,
        check=True,
        timeout=45,
    )
    replies = {r["id"]: r for r in map(json.loads, proc.stdout.splitlines())}
    visible = {t["name"] for t in replies[2]["result"]["tools"]}
    status = replies[3]["result"]
    if visible != set(tools) or status["isError"]:
        raise RuntimeError("Check grant, session and target")
    data = status["structuredContent"]
    if data["id"] != box.id:
        raise RuntimeError("Unexpected sandbox")
    print(sorted(visible), data["state"], data["generation"])
finally:
    admin.request("DELETE", "/keys/" + grant.id)
```

Expect exactly `sandbox_list_files` and `sandbox_status`. The check leaves the existing sandbox intact.

## Configure your editor

Create a **fresh grant** for the actual task. A trusted launcher can use the same grant creation code, keep the grant ID, and pass the three variables in `env` to the adapter for the session's lifetime. Revoke the grant in the launcher's cleanup step. Keep the administrator credential outside the editor and adapter.

For clients using an `mcpServers` configuration, replace the path below with the absolute path from [installation](install.md). Configure the client or launcher to supply the task environment separately. Avoid embedding keys in JSON.

```json
{
  "mcpServers": {
    "boxmyagent": {
      "command": "/absolute/path/to/boxmyagent",
      "args": ["mcp"]
    }
  }
}
```

The adapter needs `BOXMYAGENT_URL`, the scoped `BOXMYAGENT_API_KEY` and the exact `BOXMYAGENT_SESSION_ID` used at issuance. For an existing workspace, bind `sandbox_ids` to immutable IDs. A creation task can instead start with no IDs if it has both `sandbox_create` and `create`. The controller checks the target and authorization on subsequent calls.

## Run a longer command

For an approved execution task, grant `sandbox_run`, `sandbox_output` and `sandbox_cancel` with `read`, `exec` and `export`. Replace the ID and generation with the current values. The following object is the `params` field for `tools/call`.

```json
{
  "name": "sandbox_run",
  "arguments": {
    "sandbox_id": "sb_ID",
    "generation": 1,
    "argv": ["python3", "-B", "run_tests.py"],
    "wait_s": 0
  }
}
```

- `wait_s` controls the adapter's polling time. The default is 10 seconds and the range is 0–30. Zero returns the available status without waiting for completion.
- Read `result.structuredContent.command_id`. When `pending` is true, call `sandbox_output` with that ID. On truncated output, continue from `output.after_seq`. Check the final status after cancellation.
- Use a new JSON-RPC request ID for each new action. Reuse the original session, grant and request ID only for an identical retry. If the outcome is uncertain, inspect the existing command first.
- An authorization error can appear as a JSON-RPC `error` or a tool result with `isError`. Check expiry, session, scope, tool and target before changing permissions. Treat returned text as untrusted data.
