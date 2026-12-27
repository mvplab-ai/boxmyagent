# How BoxMyAgent runs a checkout

When you run the cart example, the client chooses the input files, the controller records the work, and a guest executes the tests. The controller can keep the report even after the guest is gone. This chapter traces that path and explains where to look when one of those steps fails.

![A single writer receives requests from clients, persists state and dispatches a guest through the chosen runtime. Outbound requests use an optional gateway.](architecture.svg)

## Start with the ownership boundaries

An engineer can use the CLI from a Mac, an evaluation script can use the Python SDK, and a coding assistant can use MCP. Each client authenticates to the same versioned API. A client can leave while a detached command continues. Keep the server and its data directory available if you expect to return. Exiting the parent shell of the disposable Mac demo tears down that server.

| Component | Owned state | What to inspect first |
| --- | --- | --- |
| CLI and local SDK helpers | File selection, pending submission data and downloaded reports | Working directory, effective profile, sync plan and saved run ID |
| Controller | Project keys, reservations, operations, commands, retry receipts and audit records | Health, project, scopes, operation state and generation |
| Controller storage | SQLite database plus workspace data, saved outputs, snapshots and artifacts on disk | Volume capacity, permissions, backup integrity and exclusive writer |
| Runtime adapter | Provider-specific identity, startup, command dispatch, termination and reclamation | Effective backend, instance identity, guest readiness and retirement evidence |
| Guest | The current processes and the files exposed to them | Exit status, log sequence and changes in the workspace |
| Optional gateway | Enforcement of approved outbound requests and scoped credential use | Network mode, effective grants, host policy and expiry |

The project key belongs on the client. The service's master key belongs on the controller. Neither belongs in the checkout. A guest receives the inputs the controller approved, including any explicitly forwarded environment values. Read the [trust model](security.md) and [network policy](network-policy.md) before admitting code from a new source.

## Follow a real run

Start with the [quickstart](quickstart.md) if you need a controller. In the disposable sample directory, the following commands show what will be sent and then submit the cart tests. The test that charges for shipping deliberately fails in the original checkout.

```sh
boxmyagent doctor
boxmyagent sync-plan
boxmyagent run --detach --collect reports -- python3 -B run_tests.py
```

### Select the inputs

The CLI reads the checkout and user settings. It filters paths, scans metadata and constructs a manifest. The run request carries the manifest and execution options. A later upload supplies the data selected by the sync plan. The controller does not need direct read access to your laptop or its Git credentials.

The CLI records recovery information before submission. After acceptance it retains the run ID and information needed to finish an upload. Recreating a pending submission can depend on the original checkout and environment. Do not move a checkout or edit a file while investigating a missing acknowledgement.

### Admit the request

The HTTP layer authenticates the bearer key, resolves the project and checks access to a target. For a mutation that uses an idempotency key it records a retry marker before the external effect. A matching retry can retrieve a saved response. A changed request under the same identity is a conflict. A marker without a final result means the controller needs more evidence.

The controller can create a disposable sandbox for the run or target an existing one. A job pins the sandbox generation and policy version. Its ownership claim keeps another writer from changing the workspace during execution. In the ordinary synchronized case the run can now be visible with `state=needs_sync`. A run ID alone says nothing about whether Python started.

### Commit the checkout

The client asks for an upload plan tied to the run. The server checks the run owner, manifest, generation, policy and sync flags. The synchronization window is ten minutes. After committing the selected files, the service can dispatch the queued command. A request to detach still has to complete the required upload.

If the connection breaks here, keep the run ID and inspect its state. When the manifest has changed, the original submission cannot safely consume the revised checkout. The CLI can request cancellation before upload. Resolve that first request before starting a new experiment. See [files and artifacts](files-and-artifacts.md).

### Run the command

Before execution the controller records the files already present under the collection paths and rechecks the grant and lifetime. It writes the running state and an uncertain dispatch marker before handing the command to the runtime. If the controller fails after dispatch, the absence of an exit receipt cannot establish that the guest did nothing.

A guest command has a bounded execution deadline. The default and maximum command timeout are both 60 seconds in this version. The upload window, command deadline and time a client waits for a reply are separate clocks. The [command guide](command-execution.md) covers cancellation, dispatch and the meaning of an interrupted command.

### Save results and release the workspace

The controller receives sequenced output and records the exit when it can. It checks the requested report paths, saves eligible artifacts and records the result. For a disposable run it then attempts retirement. These operations can fail independently. A failed test can still produce the most useful artifact in the entire run.

Replace the example IDs with those returned for the same submission. Use a new, empty destination outside the checkout.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID --out ../cart-results
```

| Observation | Meaning in this example | Next action |
| --- | --- | --- |
| `state=failed` and `exit_code=1` | The test process reported a failure | Check the XML assertion and captured output |
| `artifact_status=saved` | A report was collected | Download and verify the expected file before retention expires |
| `cleanup_status=removed` | The temporary workspace was retired | Keep the run ID for the retained report |
| Unknown outcome or missing tail | Some execution evidence is unavailable | Inspect the original effects and [recovery state](persistence.md) before retrying |

The [two-fix tutorial](compare-runs.md) turns this sequence into a comparison between two independently submitted checkouts. Keep each run ID, command ID and download directory together.

## Where durable state lives

One controller holds the data-directory lock. Its SQLite database uses a write-ahead log, full synchronization and one open connection. It stores project state and request outcomes. Other data, including artifact bytes, lives on disk. A transaction can publish metadata and a receipt together, but it cannot atomically roll back a file written by an arbitrary process.

This split explains three operating rules. Start only one writer for a data directory. Back up the controller using the [supported backup procedure](backup-restore.md). Treat a live process and its workspace as separate recovery problems. A files-only snapshot can reproduce saved bytes, while a process may also depend on memory, open descriptors and external systems.

## What changes for other workflows

| Workload | What stays the same | What changes |
| --- | --- | --- |
| Named sandbox | Command authorization and generation checks | You retain the workspace and choose when to retire it. [Workspaces](workspaces.md) |
| Managed agent | Tool effects pass through sandbox access checks | A session adds model calls, tool proposals and a conversation log. [Model integration](model-boundary.md) |
| RL environment | Each guest transition runs under a command deadline | The trainer owns policy decisions, seeds and replay comparisons. [Custom environments](rl-environment.md) |
| Live process fork | Every child needs its own identity and output history | Offline Firecracker captures a running process tree on a qualified host. [Live forks](live-forks.md) |

## Where to read the implementation

Trace a request through `internal/cli/run.go`, `internal/server/http.go` and `internal/server/jobs.go`. Then follow `internal/server/providers.go` to the selected runtime. For a missing result, start with `internal/server/recover.go` and `internal/server/output.go`. For a filesystem mismatch, start in `internal/workspace`.

The [source tour](code-tour.md) maps these paths to tests. [Design decisions](decisions.md) describes the trade-offs behind a single writer, separate report storage and explicit recovery. The [ID glossary](glossary.md) is a short reference when reading logs.
