# Command execution and output

Use the run ID to find an uploaded checkout and its reports. Use the command ID to follow the actual process. If a connection drops, the original command record tells you whether the controller observed an exit, refused dispatch or lost the outcome.

## Find the writer

`request.submit` in `internal/server/jobs.go` creates one job with a command ID. A run also gets a run ID. Both refer to the same job. The sandbox's `Owner` field points to the command ID while the job holds the workspace. The controller can run work in separate sandboxes concurrently.

| Entry point | What the controller binds | Input |
| --- | --- | --- |
| `POST /v1/runs` with sync | Manifest, principal, sandbox, generation and policy version | The run waits for the matching upload. Its process receives closed stdin. |
| `POST /v1/runs` with `sync=false` | A run against the selected remote files | The controller computes the workspace input hash before dispatch. |
| `POST /v1/sandboxes/{id}/commands` | A command against an existing workspace | A running command can receive input while its pipe is open. |
| `GET /v1/sandboxes/{id}/terminal` | A shell job with a terminal and a WebSocket connection | Execution waits for the upgrade. A disconnect requests termination of an active terminal. |

The writer claim starts at admission. Even a job waiting for files can cause another command or lifecycle change to return `workspace_busy`. In `internal/server/lifecycle.go`, `request.files` accepts a run upload only for its owning principal and command. A changed manifest or changed `exact` or `delete` setting invalidates the plan. A successful apply records the input hash and queues the job.

![One command owns a sandbox from admission through upload, execution and artifact collection. The upload window lasts up to ten minutes. Ordinary execution has its own one to sixty second limit. A second writer waits until the first finishes.](figures/checkout-timeline.svg)
A workspace can be busy before the guest starts and after it exits. A client disconnect does not release the writer.

## Trace a command through dispatch

1. **Validate.** The server checks permissions and calls `Command.Validate` in `internal/runtime/runtime.go`. A command uses an argument vector or an explicit shell string. The shell form becomes `/bin/sh -c` inside the workload. The working directory must resolve within the workspace.
2. **Queue.** A checkout run can stay in `needs_sync` for up to ten minutes. The maintenance loop cancels an expired upload or one whose principal is no longer valid. This upload window is separate from the execution timeout.
3. **Check again.** `Server.execute` reacquires the controller lock and checks the generation, writer ID, policy version, permissions, GPU scope and expiry. It records a baseline for requested artifacts before launching the process.
4. **Mark uncertainty.** The server saves `state=running` and `dispatch_state=uncertain` before calling the runtime. A crash after this save may leave no evidence of how far the call progressed. The controller releases its mutex while the runtime runs.
5. **Record the outcome.** On a confirmed exit, the controller records the exit code. A run passes through `collecting` before finishing. On a provider error, the controller tries to stop the old writer before releasing the workspace.

Ordinary commands take a timeout of 1–60 seconds, defaulting to 60. A copied live command inherits an absolute deadline limited by the source sandbox's expiry. A live child uses `Resume` on the staged process. Dispatching its original arguments again would duplicate the work.

## Wait for a short command

An ordinary status request returns the current record immediately. For a busy command, the self-hosted controller also accepts `X-Boxmyagent-Wait-Ms` on `GET /v1/commands/{cid}` and `GET /v1/runs/{rid}`. Choose an integer from 0 to 200. For example, send the following header on an authenticated status request to your own controller.

```http
X-Boxmyagent-Wait-Ms: 200
```

The controller returns as soon as the job finishes or the requested wait expires. A run waiting for input upload returns immediately. A successful HTTP response can still describe a running job. Inspect the returned state and continue with the same ID. Keep the HTTP timeout above the wait plus the network round trip.

Only the reader waits. Closing the status connection leaves the job running. The controller checks access again after the wait. The CLI and both SDKs use bounded waits for attached commands and runs, with a short polling backoff for older controllers. Use the [event stream](event-streams.md) for incremental output.

## Interpret final state and uncertainty

Read `state`, `dispatch_state`, `outcome` and `retry_safe` together. The final state describes how the controller closed the job. It cannot, by itself, establish which application effects occurred.

| Observation | What is known | Safe next action |
| --- | --- | --- |
| Final job with `dispatch_state=not_started` | The controller records that it never dispatched this job. | Check the refusal reason and current generation before creating new work. |
| `outcome=exited` | The controller received an exit code, including nonzero codes. | Read output and artifact status. A failing test may have produced a useful report. |
| `cancelled` or `timed_out` with `outcome=unknown` | The process may have written data before termination. | Verify the affected state or a separate receipt before deciding whether to retry. |
| `interrupted` and `writer_not_fenced` | The controller lacks confirmation that the old writer stopped. | Preserve the workspace and follow the [runtime checks](runtime-contract.md). |
| `interrupted` and `workspace_export_unconfirmed` | The VM stopped but the controller cannot verify its final files. | Review the last confirmed copy. Deletion can discard the unexported generation. |

`job.view` sets `retry_safe` only for a finished job whose dispatch state is `not_started`. For an uncertain result, distinguish fetching the original receipt from submitting a second command. See [request durability](persistence.md).

## Resume a stream without skipping the last event

`GET /v1/commands/{id}/output?after_seq=0` reads JSON. Add `follow=true` for server-sent events. Both paths use `request.output` in `internal/server/output.go`. Persist each event's `seq` only after processing it. Reconnect with that number as `after_seq`. The server treats this cursor as exclusive.

The following example follows `TestOutputCursorAfterTerminal` in `internal/server/output_cursor_test.go`. The controller stored one output chunk before losing the exit reply.

| Sequence | Event | Meaning |
| --- | --- | --- |
| 1 | `output` | A stored stdout chunk is available. |
| 2 | `gap` with reason `unknown_tail` | More bytes might have been emitted. The upper bound is unknown. |
| 3 | `interrupted` | The final command record is available. |

Here `next_seq` is 4. A client that has consumed only the first chunk must reconnect with `after_seq=1`. Using 3 would skip the gap and the terminal record. For a confirmed exit after one chunk, the `exit` event occupies sequence 2 and `next_seq` is 3.

`sink.Write` persists each segment before inserting its index row. The retained window is bounded by 10 MiB and 4,096 chunks per command. The reader reports `retention` for evicted output, `damaged` for a missing or mismatched segment and `index_unavailable` for missing index ranges. Never stitch the text on either side of a gap into a supposedly complete record.

## Keep input and artifacts separate

Stdin is ephemeral. A write through `POST /v1/commands/{id}/stdin` accepts at most 64 KiB of data. A lost response can leave delivery uncertain. The input route bypasses the replay table. Avoid sending the same bytes again automatically. Live capture and an unreleased child can return `fork_in_progress`.

`Before` and `Collect` in `internal/workspace/artifacts.go` compare file contents. A report with an unchanged hash counts as stale even if its timestamp changed. Some fresh results alongside stale or absent selections can yield `partial`. Check the list of saved artifacts as well as `artifact_status`. The collection limit is 64 MiB per run, and the server assigns saved artifacts a 24-hour expiry.

The controller can remove a temporary sandbox after recording the job. The [sandbox lifecycle](lifecycle.md) and report retention have separate timelines. Save the run ID before waiting so a different client can retrieve the report.
