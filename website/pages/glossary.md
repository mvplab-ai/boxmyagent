# Concepts and IDs

Learn where code runs, which files come back and how to distinguish a run ID from a command ID.

## What happens to my files?

Imagine you have a Python project on your laptop. You want to run its tests and keep a report, even if the machine running the tests removes the temporary files afterward.

| Word | Meaning in the cart example |
| --- | --- |
| Checkout | The local folder containing the sample code, tests and settings. You choose which folder to send. |
| Terminal and shell | The terminal displays your commands and their output. The shell interprets what you type. |
| Client or CLI | The `boxmyagent` tool on your computer. It selects files and asks the service to perform work. |
| Controller | The `boxmyagentd` service. It checks permission, arranges the run, records its status and keeps requested reports. |
| Host | The machine providing the CPU, memory and storage for a sandbox. It can be a Linux virtual machine. |
| Sandbox | A separate environment for running a program. How much isolation it provides depends on the runtime. |
| Guest | The Linux environment inside the sandbox where the Python test runs. |
| Workspace | The files the guest can work on. A guest edit stays there until you explicitly bring it back. |
| Runtime or backend | The mechanism the service uses to run a sandbox, such as Linux namespaces, gVisor or Firecracker. |
| Sync | Send selected local files to a workspace. A plain `sync-plan` previews the selection without sending it. |
| Pull | Review changes from a workspace and explicitly apply chosen changes to your computer. |
| Artifact | A file saved separately from the working directory. The example saves a test report called `reports/tests.xml`. |
| XML | A text format for structured results. The cart report records test names, counts and failures. |
| Cleanup | Removing a temporary workspace and releasing its resources. A saved report can outlive the workspace. |

Use the [diagrams](diagrams.md) to follow the file path or [try the example](start-here.md) without installing a client.

## Why do I get two IDs?

A **command** is the program and arguments to execute, such as `python3 -B run_tests.py`. A **run** bundles the selected inputs, that command, report collection and cleanup. The **exit code** is the number an observed process returns. In the cart exercise, 1 means a test failed and 0 means the tests passed.

If someone sends you a failing evaluation, ask for its run ID first. Read the command ID from that record to inspect the output. The sandbox ID tells you which workspace was involved. A single workspace can host more than one command over its lifetime.

![A run record links to a sandbox and generation, the command that executed, and any collected artifacts. An operation ID tracks a lifecycle change separately. A direct exec can produce a command without a run.](figures/record-ids.svg)
Use the run ID for reports and the command ID for output. Compare the sandbox generation before editing its current files.

## Pick the right handle

The suffixes below are placeholders. Copy the complete identifier returned by your controller. Use the same project and a key with access to the relevant resource. An ID does not grant access.

| Handle | Question it answers | Where to look |
| --- | --- | --- |
| `sb_ID` | Which workspace held the files? | `boxmyagent status sb_ID` |
| `run_ID` | What happened to this checkout submission? | `boxmyagent status run_ID` |
| `cmd_ID` | What did the process print and how did it exit? | `boxmyagent logs cmd_ID` and `boxmyagent status cmd_ID` |
| `op_ID` | Did a lifecycle action such as creation or deletion finish? | `boxmyagent status op_ID` |
| `snap_ID` | Which saved state did a restore use? | `boxmyagent snapshots` and the snapshot record |
| `art_ID` | Which saved file should I retrieve? | `boxmyagent artifacts run_ID` and the artifact endpoint under the original run |
| `agent_ID` | Which registered model instructions and tool set did I choose? | `boxmyagent agents get agent_ID` and the saved version |
| `ses_ID` | Which conversation contains the decision or tool result? | `boxmyagent sessions get ses_ID` and `boxmyagent sessions events ses_ID` |

A direct `exec` has a command without a checkout run. A `run` associates a command with checkout and collection controls. When you request a run, its top-level `id` identifies the run. The command view uses the command ID there. Prefer the explicit `run_id`, `command_id` and `sandbox_id` fields when joining records.

### Example investigation

A teammate gives you a run ID and the name `cart-dev`. Start with the run ID. Read `sandbox_id` and `generation` from its response, then inspect the current sandbox. A name can be reused. If the named workspace has a different ID, it cannot establish what happened to the original input. If its generation changed, a current file may belong to a later reset.

For a completed checkout, use the original run's artifact list. An empty list can mean no files were collected, the collection failed or retention expired. Check the run's collection status before deciding. See [files and artifacts](files-and-artifacts.md).

## Separate identity from version

A **key** is a private credential presented to the controller. **Scopes** are the actions that key can request. A **policy** applies rules to a workspace, such as which network connections are permitted. Never paste an API key into a report or give it to the guest.

| Term | Meaning | Example of a stale assumption |
| --- | --- | --- |
| Project | The administrative scope selected by the credential | Another key may address a different project on the same host |
| Principal | The caller identity attached to a key | A replacement key cannot automatically recover the former key's retry result |
| Generation | A version of the sandbox workspace identity used to guard writes | A reset can invalidate an earlier write request even when the sandbox ID stays the same |
| Policy version | The version of the effective network policy | An approved upload may become stale if policy changes before commit |
| Runtime instance | The particular provider resource associated with an assignment | A new process with the same human-readable name cannot prove the previous writer stopped |
| Agent version | The definition captured for a managed session | Editing a local prompt cannot change a session already created from a stored definition |

For a guarded request the HTTP `If-Match` value is the quoted generation. On a mismatch, inspect the newer workspace before issuing a new write. Simply changing the number defeats the purpose of the check.

## Tell the recovery records apart

**Idempotency key.** The client's identifier for a single intended mutation. Reuse it only when recovering the same request under the same identity. Different body bytes or query parameters can change the fingerprint. A new key represents new work.

**Request ID.** A tracing handle for one request. Include it in a sanitized support report. A retry may have a different request ID even when it recovers the same accepted command.

**Receipt.** The controller's saved record of a request or effect. Its evidence may establish acceptance without establishing execution. The original create response can contain an operation ID that still needs to be polled.

**Cursor.** The last sequence number your consumer has processed. Save it after handling an event. Track each command or session independently. A missing interval cannot be reconstructed by starting another command. See [streams and cursors](event-streams.md).

## Interpret a job with four questions

1. **Did it reach execution?** Inspect `dispatch_state` and `outcome`. An unknown outcome requires investigation. The `retry_safe` field is narrowly tied to a finished command that did not dispatch.
2. **What did the process report?** An observed nonzero `exit_code` is different from a missing exit code. Preserve `reason` and the log tail if a service interruption occurred.
3. **Was the output saved?** Process output, a file in the workspace and a retained artifact are three ways to observe different data. Check `artifact_status` and the expected path.
4. **Who still owns the workspace?** Inspect `cleanup_status` and the sandbox record. A named workspace may be deliberately retained. A quarantined workspace requires an operator's attention.

## Terms used in the runbooks

- **Image.** The approved starting software for a guest. The cart needs Python 3 installed there.
- **Snapshot.** A saved state at a particular point. A files-only snapshot can restore workspace files without restoring the running program.
- **Checkpoint.** A saved recovery point. Changes after that point may be lost if a workspace must be restored.
- **Fence.** Establish that an old writer can no longer change the state being handed to a replacement.
- **Quarantine.** Prevent normal reuse while termination, ownership or exported contents remain unresolved.
- **Files-only fork.** Give a new workspace an independent copy of saved files with fresh processes.
- **Live fork.** On a specifically qualified provider, branch an active execution and give each child its own identity, input, output and writable state.
- **Replay.** In the RL guides this means rerunning recorded actions in a fresh environment to compare transitions. It is never authorization to repeat a command whose external effects are uncertain.

Test your understanding with [practice and answers](practice.md). Continue with [sandbox lifecycle](lifecycle.md), [storage and recovery](persistence.md) or the [error reference](errors.md).
