# Sandbox lifecycle

A sandbox can keep its ID through several boots. To decide whether a command can still run, check the generation, the current writer and the last lifecycle operation. A running sandbox can still be busy.

## Read the four identities

The controller keeps sandbox and operation records in the project defined in `internal/server/store.go`. The entry points for state changes are `request.create`, `request.lifecycle` and `Server.boot` in `internal/server/lifecycle.go`.

| Identity | What it tells you | When it changes |
| --- | --- | --- |
| Sandbox ID | Which logical workspace the caller selected | Creation or fork assigns a new ID. A name can be reused after destruction. |
| Generation | Which version of that workspace the caller observed | Starts at 1. Replacement, reset and recovery can advance it. |
| Instance | Which runtime writer the provider must identify and stop | Each boot assigns a fresh internal instance, including a planned resume. |
| Operation ID | Which lifecycle request the controller accepted | Each new operation gets an ID. An identical retry can recover the original receipt. |

Use `GET /v1/sandboxes/{id}` for the sandbox and `GET /v1/operations/{id}` for the operation. A 202 response means acceptance. Inspect the operation's `state` and `error` to see whether the transition finished. A generation guard such as `If-Match: "3"` rejects a replacement with HTTP 412 and `generation_changed`. The guard is checked in `request.resolve` and `request.guard` in `internal/server/http.go`.

## Follow creation through admission

1. The controller checks the project key, name, configured backend, image and network policy. The default network is `none`. Creating from a snapshot requires access to the source and an offline destination.
2. `request.admit` checks host and project limits, free disk space, provider availability and any Kubernetes project qualification. Project limits in `internal/server/limits.go` can lower a host ceiling. A capacity refusal returns HTTP 429.
3. The controller stores a `creating` record and an operation, prepares the workspace, then saves a new instance identity before calling the provider. It reports `running` only after startup succeeds.
4. On failure, the controller attempts retirement. Check the record if cleanup could not be confirmed. The name and reserved capacity can remain occupied.

The current single-host request path holds the server mutex through ordinary creation, including provider startup. A slow cold start can delay a list or status request for another sandbox. A client timeout alone tells you little about the outcome. Check the original request before submitting a new one.

**Capacity follows the sandbox record.** Admission counts each sandbox until it reaches `destroyed`. A stopped, suspended, failed or quarantined sandbox still consumes its reservation. The GPU allocator in `internal/server/providers.go` uses the same rule. Suspending a GPU sandbox will not make its card available for another allocation.

![A running sandbox at generation 1 can suspend and resume into generation 1. Stopping it and starting it again advances to generation 2. Both paths reboot and preserve the sandbox ID. Only confirmed destruction releases its reservation.](figures/sandbox-state.svg)
Choose resume for a verified suspended workspace. A start after stop changes the generation, so refresh the guard before writing.

## Choose the right transition

| Action | Required starting point | Successful result |
| --- | --- | --- |
| Suspend | Idle `running` workspace | Checkpoint files, record their input hash, fence the writer and enter `suspended`. |
| Resume | `suspended` with the expected files | Clear old transfer plans, boot a fresh instance and keep the generation. |
| Stop | Idle `running` workspace | Save a checkpoint, fence the writer and enter `stopped`. |
| Start | `stopped` | Confirm fencing, increment the generation and boot against the retained workspace. |
| Reset | Accessible workspace with no active owner | Increment the generation, replace files, discard the old cache and boot offline. |
| Delete | No active work, or an eligible interrupted writer undergoing cleanup | Retire the writer and storage, remove local files and enter `destroyed`. |

Suspend and stop clear network access. Resume is a cold boot. The running process, open descriptors and memory do not survive. A command submission, file upload or sync plan can trigger a planned wake. A stopped sandbox requires an explicit start.

**Reset without `snapshot_id` starts with an empty workspace.** Supply a snapshot from that same sandbox to restore its files. A different origin returns `origin_mismatch`. To build a separate workspace from another sandbox's snapshot, use creation with `snapshot_id`. See [snapshots and forks](files-vs-live.md) for the copy rules.

## Diagnose a refused wake

Consider generation 1 after a successful suspend. The backing workspace disappears before the next command arrives. In `internal/server/recover.go`, `verifySuspended` cannot match the saved input hash. If it restores a valid checkpoint, the sandbox becomes `stopped` at generation 2 with `possible_data_loss` set. The triggering command gets `suspended_state_lost` and never acquires a job record.

Inspect `last_recovery`, check the checkpoint and compare later journal entries before explicitly starting the sandbox. Fetch the generation again after start. If the workspace exists but its hash changed, the controller marks it `failed` for inspection instead of silently replacing it. The missing-workspace case is covered by `TestSuspendLossRefusesPendingCommand` in `internal/server/admission_test.go`.

## Understand forks and deletion

An ordinary files fork requires an idle writer and reserves all children before copying. The children start in `staged` with new IDs, independent workspaces, offline policies and no GPUs. A failed group moves its children toward retirement. `TestPartialForkReleasesChildren` covers a failed second boot. An opt-in [live fork](live-forks.md) instead needs an active command and a qualified Firecracker provider. Its commit and release checks are separate.

The two-second maintenance loop in `Server.tick` checks expiry, pending cleanup and idle time. The default idle threshold is 300 seconds. Setting `idle_timeout` to zero disables automatic suspension. A configured lifetime can expire while work is active. The controller requests cancellation before retiring an owned workspace.

Fencing means establishing that the previous writer can no longer change the workspace. A missing confirmation leaves the sandbox `quarantined`. Deleting the local directory by hand would discard evidence the provider needs. Review the [runtime contract](runtime-contract.md) and [recovery records](persistence.md) before cleanup. For a busy workspace, follow the [command owner](command-execution.md) first.
