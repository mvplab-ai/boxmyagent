# Trace a run through the source

Follow a checkout through the CLI, controller and Linux guest. Find the functions that preserve the XML report after the workspace disappears.

## Start with one observable result

Use the [quickstart](quickstart.md) to prepare a disposable project and a clean copy of the cart sample. From the directory containing `run_tests.py`, run the following with the configured client.

```sh
boxmyagent sync-plan
boxmyagent run --collect reports -- python3 -B run_tests.py
```

Expect the program to exit with 1. Save the printed run and command IDs. The result we care about is a failed test, a freshly saved XML report and a removed temporary workspace. Losing any one of those facts changes what the user can safely do next.

The [architecture overview](architecture.md) describes the components. This tour follows the actual functions for a fresh, ordinary checkout run. All source paths below are relative to the repository root.

## Check which packages share the behavior

With the project's Go modules available, ask the local toolchain for the direct imports of three packages. This command needs no running controller.

```sh
go list -f '{{.ImportPath}} {{.Imports}}' ./internal/cli ./internal/server ./internal/workspace
```

Both the client and the server import `internal/workspace`. The CLI uses it for shared path checks and manifest handling. The server also uses it to commit changes and collect reports. A change to the common package therefore deserves a test on both sides. A change to terminal presentation belongs in the client.

The CLI uses the TOML decoder for profile settings. The server imports the SQLite driver for durable state. Both use the WebSocket library for interactive terminals. The ordinary checkout request below goes over the HTTP API. To isolate a transport issue, compare the [HTTP walkthrough](http-walkthrough.md) with the CLI path before tracing a terminal session.

## 1. Parse the command and select files

`cmd/boxmyagent/main.go` sets up cancellation and calls `cli.Main`. In `internal/cli/options.go`, `parse` separates CLI arguments from the guest command at `--`. The string `-B` therefore belongs to Python. The `configure` method resolves the source directory, checkout profile, protected user profile and applicable flags. Read its approval checks before adding a setting that forwards environment values, changes networking or enables deletion.

`internal/cli/main.go` routes commands through `dispatch`. A plain `sync-plan` takes a short path to `scan` and `tree.preview` before a connection is created. A run proceeds through `client.run` in `internal/cli/run.go`. Both operations use the scanner in `internal/cli/files.go`.

The scanner visits directories, applies exclusions, rejects unsafe inputs and builds a sorted manifest. `internal/workspace/files.go` contains the shared `SafePath` check. `internal/workspace/sync.go` defines `ManifestHash`. Changing a displayed preview count and changing which files participate in the digest have very different consequences. The [worked example](change-guide.md) keeps them separate.

**Read next.** `TestScanUntrusted` in `internal/cli/files_test.go` exercises file selection with synthetic credentials, ignored files and a linked input.

## 2. Save enough information to recover a lost response

Read `newRun`, `submission.save` and `submission.submit` in `internal/cli/run.go`. A new checkout run prepares the request body and saves a retry key and digest locally before calling `POST /v1/runs`. Forwarded environment values are removed from the saved request. If a pending request must be reconstructed, the original values have to reproduce the digest.

The client in `internal/cli/client.go` scopes its saved state to the endpoint, key and checkout directory. It adds the bearer credential, API prefix, idempotency key and applicable generation guard on the wire. After acceptance, the client records the run ID and just the information it still needs for upload and recovery.

**Why this matters.** The server might have accepted a run just before the socket closed. Retrying with a fresh key can create a second job. Inspect `TestReplayAndResume` in `internal/cli/run_test.go` and the [CLI recovery instructions](cli.md) before changing the local record format.

## 3. Admit the request and reserve a writer

`cmd/boxmyagentd/main.go` opens the controller, reconciles durable state before serving traffic and installs the request body budget from `internal/ingress/bodies.go`. In `internal/server/http.go`, `ServeHTTP` constructs a request. Its `process` method validates the route and authenticates the principal before retry handling and dispatch.

Follow these functions in order.

1. `request.retry` looks for a receipt in the scope of the project, principal, method, path and request key. A changed fingerprint is a conflict. An existing unresolved marker preserves uncertainty.
2. `request.jobs` and `request.submit` in `internal/server/jobs.go` validate options and access. A checkout submission requiring upload enters `needs_sync` with a ten-minute upload deadline.
3. For a new workspace, `request.create` in `internal/server/lifecycle.go` checks the approved backend and image, resource limits and policy. The job records its sandbox, generation and policy version. Its command ID owns the workspace during execution.
4. The HTTP completion path uses `persistReceipt` to update the project document and retry response in one SQLite transaction. Inspect the schema in `internal/server/store.go` to see what survives controller restart.

The service uses related identifiers for different jobs. Keep them separate when following a report.

| Identity | What it names | Useful inspection |
| --- | --- | --- |
| Request key | A specific mutation in its authorization scope | Check for a duplicate submission or changed input. |
| Run ID | The combined checkout, command, collection and cleanup result | Read `GET /v1/runs/{rid}`. |
| Command ID | One command and its output sequence | Read `GET /v1/commands/{cid}/output`. |
| Sandbox ID plus generation | The exact workspace incarnation | Inspect the current generation before any write. |

**Read next.** `TestLostResponseAndReplacement` and `TestWriterAndCancellation` in `internal/server/admission_test.go` cover replay and exclusive workspace ownership.

## 4. Transfer the selected checkout

When `client.follow` sees `needs_sync`, it calls `client.push` in `internal/cli/files.go`. The client sends a manifest to `/v1/sandboxes/{id}/sync/plan`. It checks the returned list of needed files against its selection, reads those files again and refuses a changed input. The apply request carries the plan, baseline, client identity and run ID.

On the controller, follow `request.files` in `internal/server/lifecycle.go` into `workspace.SyncAs` in `internal/workspace/sync.go`. This path checks the original run, generation, manifest and ownership. The controller supplies the authenticated principal to `SyncAs`. The metadata directory belongs to one generation. A plan from a different key or from a replaced workspace must not authorize a write. The filesystem journal in `internal/workspace/journal.go` handles incomplete writes. A successful apply records the input hash, moves the job to `queued` and dispatches it.

If a checkout appears to upload twice, distinguish plan requests from applied file changes. Inspect `TestWorkspaceFilesAndStalePlans` in `internal/server/workspace_test.go` and `TestSyncOwnerAndExpiry` in `internal/workspace/workspace_test.go`.

## 5. Cross the runtime boundary

`Server.execute` in `internal/server/jobs.go` checks generation, owner, policy, access and expiry again. It captures the pre-command artifact baseline and saves the running state with an uncertain dispatch marker before handing control to the provider. This is the point where a lost exit can leave an effect without a confirmed result.

`internal/server/providers.go` selects the provider when the controller opens. `internal/runtime/runtime.go` routes the local and container paths. Guest command handling lives in `internal/runtime/guest_linux.go`. The Kubernetes and Firecracker adapters have separate lifecycle logic in `internal/kube/` and `internal/microvm/`. For changes to guest file transfer, also inspect `internal/bridge/`.

A provider must prove the old writer has stopped before the controller can safely reuse a volume. The function `Server.fence` in `internal/server/lifecycle.go` handles that boundary. If the provider cannot establish termination, preserve quarantine and inspect the original generation. See [fork recovery](fork-recovery.md) for a concrete interrupted workload.

## 6. Keep output, reports and cleanup distinct

`internal/server/output.go` stores output segments and indexes each command's stream in SQLite. A cursor identifies a position within that command. An explicit gap tells a reconnecting reader that some output is unavailable. The [stream guide](event-streams.md) explains which cursor to retain.

`workspace.Before` and `workspace.Collect` in `internal/workspace/artifacts.go` compare selected files before and after the command. A matching file with unchanged content can be stale. The controller can save a fresh report even if the guest program failed. `Server.end` records the terminal result and handles automatic retirement separately.

For a concrete example, `TestArtifactStatus` in `internal/workspace/workspace_test.go` starts with an unchanged old report. Adding a new report alongside it produces `partial`. Replacing the old file with new content produces `saved`. The [artifact guide](files-and-artifacts.md) explains what a user should expect to download.

Return to your terminal and substitute the saved IDs.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID --out ./test-results
```

The artifact download path in `internal/cli/files.go` verifies the bytes before installing files in the destination. The [sample exercise](quickstart.md) expects two tests and one failure in `test-results/reports/tests.xml`. Use an unused output directory.

## Where to go when the symptom changes

| Symptom | First source to inspect | Regression to read |
| --- | --- | --- |
| A second request changes the original command ID | `internal/server/http.go` | `TestLostResponseAndReplacement` |
| A recovered stream skips the terminal event | `internal/server/output.go` | `TestOutputCursorAfterTerminal` |
| Yesterday's report appears to be fresh | `internal/workspace/artifacts.go` | `TestArtifactStatus` |
| A workspace is replaced during a write | `internal/server/recover.go` | `TestUncertainFenceAndDispatchGuards` |
| A copied command loses its parent reference | `internal/server/live.go` | `TestLiveBranchDecision` |

For an API change, review `docs/openapi.json`, `sdk/python/boxmyagent.py` and `sdk/typescript/boxmyagent.ts`. Python checkout submission and local report downloads also call the CLI. For a tool-driven action, follow the scoped MCP path in `internal/mcp/` or the managed session path in `internal/server/managed.go` and `internal/agent/`. The [test matrix](testing.md) explains how to move from these local checks to a real guest.
