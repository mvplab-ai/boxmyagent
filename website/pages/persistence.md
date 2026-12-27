# Persistence and recovery

After a restart, the controller has to answer three different questions. Did it accept the request? Which files reached durable storage? Can the old runtime still write? Each answer comes from a different record.

## Locate the authoritative records

`openStore` in `internal/server/store.go` takes a nonblocking exclusive lock on the data directory. It opens `controller.sqlite` in WAL mode with full synchronization, foreign keys and one database connection. It rejects an incompatible newer schema or a different master key. The service needs the original 32-byte key outside the data directory.

| Record | Contains | Important limit |
| --- | --- | --- |
| SQLite `projects` | Serialized project state, sandbox generations, operations, jobs, snapshots, grants and managed sessions | A job's submitted argument vector and environment are transient fields. |
| SQLite `retries` | Request scope, fingerprint, expiry, response and target | A pending entry may have no final response. |
| SQLite `events` | Output sequence, stream, size and digest | The actual output lives in separate segment files. |
| SQLite `audit` | Request, command and policy decisions | An audit entry alone cannot prove a guest's external effect. |
| `boxes/{sandbox_id}/workspace` | Working files or the provider's local mirror | A mirror can be behind an interrupted guest. |
| `boxes/{sandbox_id}/sync-{generation}` | Transfer baselines, plans, previews and rollback data | Each generation has a separate directory. |
| Snapshot and artifact objects | Checkpoint trees and collected reports outside the active workspace | A snapshot covers workspace files. It excludes the cache and running processes. |

Keep the entire data directory on protected storage. Snapshot file contents are encrypted, but workspaces, command output and artifacts can contain readable application data. Expose only the approved workspace and runtime mounts to each guest. Keep the database, saved output, master key and backups outside guest mounts.

## Trace an interrupted request

`request.retry` in `internal/server/http.go` reserves a row with status zero before a covered mutation. The project, key identity, method, path and idempotency key identify the request. The fingerprint also includes the raw query, body digest, generation guard and tool name. Even changing JSON whitespace can change the fingerprint.

`request.persistReceipt` writes the project document and the matching retry response in one SQLite transaction. Filesystem changes and runtime calls have their own completion points. For example, a fork reserves child IDs and capacity in its admission receipt before it starts a child. A caller can use the returned operation ID to check the later decision.

| Observation on an ordinary API retry | Interpretation | Next step |
| --- | --- | --- |
| Saved response | The original request has a receipt. | Follow the original IDs. A repeated key-creation response contains only the key ID. |
| 409 `retry_mismatch` | This scope already has different request bytes or guards. | Recover the exact request. Avoid changing the guard to force a retry. |
| 409 `outcome_unknown` | The reservation exists without a final receipt. | Inspect the sandbox, job and external effects before acting. |
| 410 `retry_expired` | The 24-hour replay window has elapsed. | Consult retained records. Expiry gives no evidence of failure. |

Stdin writes, sync plans and pull requests bypass this retry table. Managed tools use the separate `Task.Receipt` scope in `internal/agent/engine.go`. An ordinary request with a matching client key cannot settle a missing managed-tool result.

## Distinguish the two journals

The **sandbox journal** is an application-visible sequence of entries stored in the project document. A checkpoint records how far that sequence had advanced when the files were captured. Later journal entries can survive a rollback of the files.

The **sync journal** in `internal/workspace/journal.go` protects file replacement. Before changing the destination, `prepare` saves the originals, records newly created directories and publishes a private `pending` record. The new baseline ID is the commit point.

- If the baseline already contains the recorded commit ID, recovery keeps the new files and retires the journal.
- Otherwise, recovery verifies the saved originals, restores overwritten files and removes new paths. It retains the rollback data until the journal has been retired.
- A missing or damaged rollback file can prevent recovery. Preserve the journal and workspace together for investigation.

## Reconstruct a workspace at startup

`cmd/boxmyagentd/main.go` calls `Server.Reconcile` before starting the HTTP listener. In `internal/server/recover.go`, the controller reconstructs output cursors from the event index, records interrupted work and clears network grants. It retires abandoned creations and uncommitted fork children. A committed live fork with an unresolved release follows the [fork recovery rules](fork-recovery.md).

For a workspace eligible for restart, the controller first fences the old writer. It recovers the sync journal on an existing disk. If the workspace directory is missing, it tries automatic checkpoints from that generation, newest first. A successful replacement advances the generation and records the source in `last_recovery`. A failed fence leaves the writer quarantined. An unverifiable recovery source leaves the sandbox failed.

**Example from `TestWorkspaceCheckpointFallback` in `internal/server/workspace_test.go`.** Two successive checkpoints contain different files. The newest is damaged and the active directory is missing. Recovery verifies the earlier checkpoint and starts generation 2. Its `journal_through_seq` is 1, while the application journal still contains entry 2. Reconcile that second entry against the actual restored files before requesting another write.

`internal/server/snapshot.go` authenticates chunk contents against the snapshot identity, relative path, executable bit and chunk index. A keyed tree manifest also covers directories, including empty ones. Restore checks the manifest and byte count. File names alone cannot establish that a checkpoint is usable.

## Restore an offline backup

`Server.Backup` in `internal/server/backup.go` uses a consistent SQLite copy to enumerate snapshots, unexpired artifacts and indexed output segments. It verifies the objects and writes an authenticated `manifest.json`. Active workspace directories are outside the backup. Confirm important changes have reached a checkpoint before taking the service offline.

`Restore` verifies the manifest and object set in a fresh location. `isolateBackup` revokes copied keys, clears secrets and retry records, terminates managed sessions, and marks unfinished jobs interrupted with unknown outcomes. It increments the generation of each surviving sandbox. A usable referenced checkpoint yields a stopped workspace. A sandbox without one remains failed for review.

Before starting restored work, independently verify that the original instances cannot write, review changes after the checkpoint and issue fresh credentials. The restore itself cannot stop a separate machine. See [self-hosting](self-host.md) for the operator procedure and [command execution](command-execution.md) for interpreting an unknown outcome.
