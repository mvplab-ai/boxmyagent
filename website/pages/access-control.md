# Design project access

Start with the operation a caller needs and the data it may see. BoxMyAgent authenticates a key in one project, checks its scopes and then checks the target, ancestry and any session restriction. Each role below is a suggested combination of scopes.

## Choose a project boundary

Use separate projects for groups with different access to source, logs, credentials or model tools. Create a project with the `init` subcommand and `--project NAME` while the controller is offline, using the existing data and master-key paths. Every invocation issues another administrator key. Redirect the result to a protected operator file outside the checkout. Follow [single-host initialization](self-host.md) for the full command.

Project keys do not cross project boundaries. Two projects on one controller still share the host, runtime, storage capacity and operators. Use separate hosts for unrelated trust domains. Project separation alone cannot qualify hostile workloads.

## Build a key for a specific job

Start with these scopes for complete client workflows. Direct API methods may need fewer permissions than a CLI command that first resolves a name, waits on an operation or downloads output.

| Workflow | Suggested scopes | Boundary |
| --- | --- | --- |
| Inspect status | `read` | Includes visible sandbox, command, run and operation metadata. |
| Investigate results | `read`, `export` | Adds command output and collected artifacts. |
| Review remote files | `read`, `files`, `export` | Listing needs `files`. Reading bytes also needs `export`. |
| Upload a file | `read`, `files`, `upload` | Add `destroy` only if the task needs deletion. |
| Run a command in an existing sandbox | `read`, `exec`, `export` | Add `terminal` for a PTY and `gpu` to use an allocated GPU. |
| Submit a new checkout | `read`, `create`, `upload`, `exec`, `export` | Project-wide creation allocates capacity. Sync with deletion also needs `destroy`. |
| Manage a workspace | `read`, `stop` | Start, stop, suspend and resume. Reset and removal need `destroy`. |
| Save a files snapshot | `read`, `snapshot`, `export` | Reading a snapshot as a restore source also requires its ancestry. |
| Create files-only branches | `read`, `fork`, `export` | Use a project-wide key or an explicit MCP fork grant. Live forks have [additional requirements](live-forks.md). |

A command can read and change files through the guest process, even when its caller lacks the file API scopes. Treat `exec` as access to the workspace and its existing network policy. A key with `admin` has every scope in the project. Keep it with trusted operators.

## Restrict a key to a resource

Use the immutable `sb_` ID in `sandbox_ids`. A name can refer to another resource after deletion. For an ordinary key, omitting the list or sending an empty list allows project-wide access within its scopes. Reject an unexpectedly empty input in your provisioning code.

For a child, include its ID and every ancestor's ID. These entries can also authorize access to the parents. If the recipient must see only a sanitized result, export that result to a separate project. A successful scoped MCP files fork adds the new children to the same principal's authorized IDs and preserves the ancestry checks.

Keep `admin` and `secrets` project-wide. The `network` scope can change a running sandbox's base policy on a qualified host. The separate `http` scope can manage the temporary download exception. Secret storage requires `secrets`, while binding or revoking a gateway grant requires `admin`. Review [outbound policy](network-policy.md) before combining them.

## Verify authorization and revocation

Use an isolated project with two unrelated, top-level sandboxes. Set `ALLOWED_BOX` and `OTHER_BOX` to their immutable IDs. Load the [Python SDK](sdk.md) and supply the project administrator key to this trusted test process only. The example creates one expiring key, confirms the allowed target, checks the denied target, then revokes the key and verifies rejection.

```python
import os
import uuid
from datetime import datetime, timedelta, timezone
from boxmyagent import APIError, Client

admin = Client()
allowed = os.environ["ALLOWED_BOX"]
other = os.environ["OTHER_BOX"]
if allowed == other or any(admin.sandbox(i).id != i for i in (allowed, other)):
    raise ValueError("Supply two distinct sandbox IDs in this project")

def expect_denial(client, target, code):
    try:
        client.sandbox(target)
    except APIError as error:
        if error.code != code:
            raise
    else:
        raise RuntimeError("Unexpected access")

request_key = uuid.uuid4().hex
grant = admin.request("POST", "/keys", {
    "name": "scope-check",
    "sandbox_ids": [allowed],
    "scopes": ["read"],
    "expires_at": (datetime.now(timezone.utc) + timedelta(minutes=10)).isoformat(),
}, request_key=request_key)
reader = Client(api_key=grant.key)
try:
    if reader.sandbox(allowed).id != allowed:
        raise RuntimeError("Unexpected target")
    expect_denial(reader, other, "forbidden")
finally:
    admin.request("DELETE", "/keys/" + grant.id)
expect_denial(reader, allowed, "unauthorized")
print("Verified target isolation and revocation")
```

For durable provisioning, save the original request key, body and exact expiry before submission. The retry window is 24 hours. An identical retry of key creation returns only the key ID. If the token was lost, revoke that ID and issue a fresh key with a new request key. Changing the body while reusing the old key causes a retry conflict.

## Separate MCP grants from managed sessions

An [MCP grant](mcp.md) requires an explicit list of tool names and a future RFC3339 expiry. Supply target IDs or the `create` scope for a new workspace. Bind it to a unique `session_id` and pass the matching `BOXMYAGENT_SESSION_ID` to the trusted adapter. The server checks the tool name and route in addition to the key's scopes. Use a separate key for each session.

A [managed agent](managed-agents.md) uses an ordinary project-wide principal. It needs `agents` and `read`. Any tool-enabled agent also needs `create`, `destroy` and `export`. Command tools add `exec`, file tools add `files` and writes add `upload`. A different non-administrator principal cannot inspect the owner's session even if its scopes match.

## Respond to a lost key

Run the following with a separate administrator credential. Set `KEY_ID` to the key's identifier, never its bearer value. Check the project and name before revoking it.

```sh
boxmyagent --json doctor
boxmyagent --json keys list
boxmyagent keys revoke "$KEY_ID"
boxmyagent --json audit
```

Revocation blocks future authenticated requests and withdraws HTTP exceptions and secret grants issued by the revoked key. Independently inspect previously dispatched commands and managed sessions. Cancel active work where appropriate, rotate any exposed upstream credentials and verify the old key cannot reconnect. See the [operations runbook](operations.md) for uncertain outcomes.
