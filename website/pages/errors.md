# Diagnose API errors and decide when to retry

Start with the HTTP status, then read `error.code`. A refusal before dispatch, a program that exited with an error and a request whose outcome is unknown each need a different next step.

## Save the evidence first

For a failed request, keep the method, sanitized path, UTC time, HTTP status and `X-Request-ID` response header. JSON error envelopes also include `error.request_id`. Keep any operation, sandbox, run and command IDs, the generation and the original request key in private client state. Never put a bearer token, private file contents or an environment dump in a support request.

A workspace conflict can look like this example.

```json
{
  "error": {
    "code": "workspace_busy",
    "message": "inspect the current sandbox state before retrying",
    "request_id": "req_example"
  }
}
```

An HTTP 202 response gives you a receipt. A later status request can return HTTP 200 with `state: "failed"`. Read `exit_code`, `outcome`, `reason`, `artifact_status` and `cleanup_status` independently. The [quickstart](quickstart.md) deliberately produces a failed test with a successful report download.

## Identify the operation that owns the work

Use the same project and credential as the original request. Replace the sample IDs with those you actually recorded. Each command below is a read.

```sh
boxmyagent --json doctor
boxmyagent --json status op_ID
boxmyagent --json status sb_ID
boxmyagent --json status run_ID
boxmyagent --json status cmd_ID
boxmyagent --json logs cmd_ID --after-seq 0
```

An operation tracks a lifecycle change such as creation or removal. A sandbox reports its current generation, policy and recovery information. A run owns its collected files. The command identifies the process and its output. A direct `exec` has a command ID even when there is no run ID.

## Authentication and request shape

| HTTP | Code | What to check |
| --- | --- | --- |
| 400 | `invalid_request` | Check the JSON types, required fields, command arguments, timeout and request key. Send one JSON object. Use either `argv` or `shell`. |
| 401 | `unauthorized` | Check the controller origin, expiry, revocation and the single `Authorization: Bearer` header. Reauthenticate through your trusted credential source. |
| 403 | `forbidden` | Confirm project membership, permitted sandbox IDs, scopes and any session and tool headers. Output and downloads require export permission as well as read access. |
| 404 | `not_found` | Verify the resource type, ID and project. Use a run ID for reports and a command ID for output. Check artifact expiry. |
| 413 | `body_limit` | The controller could not read the bounded request body. Keep the entire wire body within 64 MiB, including JSON and base64 expansion. Individual file and sync limits are smaller. |

A native terminal also requires a WebSocket upgrade without an `Origin` header. The [streaming guide](event-streams.md) explains why a standard browser WebSocket connection is unsuitable for that endpoint.

## Retry and generation conflicts

| HTTP | Code | Safe response |
| --- | --- | --- |
| 409 | `retry_mismatch` | The request key already identifies different input. Compare the exact query, body bytes, generation header and tool context with your saved request. |
| 409 | `outcome_unknown` | The controller cannot return a confirmed result for this request. Inspect the original resource, command output and durable effects. Hold all replacement writes. |
| 410 | `retry_expired` | The 24-hour retry window ended. Check the earlier result before deciding whether to start new work. |
| 412 | `generation_changed` | Read the sandbox again. Inspect its recovery record and compare files with your last known version. Replan against the replacement only after verifying intent. |
| 409 | `policy_changed` | A previously observed policy version no longer matches. Inspect current permissions and network policy before approving work under the new version. |
| 409 | `name_in_use` | Inspect the existing sandbox and original create receipt. Do not remove an existing workspace just to free the name. |

For an unanswered mutation that supports idempotency, preserve the original method, URL, body bytes, principal, request key, tool context and quoted generation. Use that exact request to recover a receipt within the retry window. If a definite rejection requires different input, record the correction as a new operation with a fresh key. A fresh key after an ambiguous timeout could repeat an external effect.

A lost key-creation response is special. An exact retry returns only the issued key ID. Revoke that ID before issuing a replacement. Standard input has no replay guarantee. Never resend a line automatically after a connection failure. See the [HTTP walkthrough](http-walkthrough.md) for a safe retry example.

## Workspace, sync and recovery

| HTTP | Code | Safe response |
| --- | --- | --- |
| 409 | `workspace_busy` | An upload, command, fork or collection owns the workspace. Wait for that work to finish. Cancel only a known job you own, then confirm its final state. |
| 409 | `not_running`, `not_stopped`, `not_suspended` | Read current state and choose the matching transition. A suspended workspace resumes. A stopped one starts. |
| 409 | `manifest_changed` | The upload differs from the accepted run. Recover the original checkout and flags. If that is impossible, cancel the pending run before submitting a different tree. |
| 409 | `stale_run` | Check `state`, `upload_deadline`, generation and policy. The original upload may have completed, expired or lost its right to write. |
| 409 | `workspace_error` | Inspect `error.message` for a changed baseline, expired plan, file hash mismatch or unresolved edits. Build a fresh preview before any write. |
| 409 | `writer_not_fenced` | Stop changes. Ask an operator to verify termination, ownership and storage detachment. Preserve the latest journal and checkpoint. |
| 409 | `fork_in_progress`, `fork_not_committed` | Wait for the original fork operation. Confirm the decision and release state before sending further input. |
| 409 | `input_closed` | Check command status. The input stream may be closed or the process may no longer be active. |
| 410 | `artifact_missing` | The controller could not read or verify a retained file. Preserve the run ID and expected hash for storage investigation. |

`workspace_error` also accompanies invalid file input (400), denied filesystem access (403), a missing path (404) and a full volume (507). A successful sync plan can still contain `conflicts`. The CLI may report a local `sync_conflict` before sending an apply request. Follow [files and artifacts](files-and-artifacts.md) to preserve both copies.

## Capacity and service availability

| HTTP | Code | Safe response |
| --- | --- | --- |
| 409 | `unsupported_backend`, `image_denied`, `unsupported_fork` | Check `boxmyagent backends`, approved image aliases and fork modes. Avoid silently switching to a weaker isolation mode. |
| 409 | `network_denied`, `http_denied` | Inspect the project's approved destinations and host qualification. Keep the workload offline until the operator resolves the policy. |
| 409 | `gpu_unavailable`, `kubernetes_unqualified` | Verify the requested provider and current host or cluster evidence. Changing only the request key cannot qualify a runtime. |
| 429 | `capacity`, `gpu_capacity` | Inspect active reservations, idle workspaces, disk reserve and occupied cards. Wait for a confirmed release or reduce the requested resources. |
| 429 | `rate_limit` | Respect `Retry-After`. Use bounded backoff with jitter for later submissions. Avoid polling through repeated writes. |
| 503 | `backend_unavailable`, `create_failed` | Have the operator check runtime health, image and storage. Confirm whether the original workspace still exists before another create. |
| 503 | `storage_unavailable`, `service_unavailable`, `unavailable` | Pause submissions. Verify controller health and durable state before resuming. An unavailable controller cannot prove that a command stopped. |

The single-host API sends `Retry-After: 60` on 429. Waiting alone may leave an occupied slot unchanged. An exact replay can return a recorded refusal, so distinguish receipt recovery from a new submission after a confirmed rejection.

## Decide whether another execution is safe

- `outcome: "not_started"` with `retry_safe: true` means the controller recorded no dispatch. Resolve the reported cause before submitting new work.
- `outcome: "exited"` means the guest returned an exit code. A nonzero result may still have changed files or written useful reports.
- `outcome: "unknown"` means the controller cannot establish the outcome. Inspect application receipts, outputs and any external side effects. Cancellation and timeout do not undo prior effects.

For unresolved cases, retain the original IDs and use [troubleshooting](troubleshooting.md). Operators can [trace the stored request and recovery records](persistence.md). If you need to share evidence, send only sanitized status fields and request IDs through an approved private channel.
