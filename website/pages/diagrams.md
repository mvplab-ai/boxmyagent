# Diagram library

Pick a question and follow the arrows. Each drawing links to a full-size SVG. The text beneath it explains what to check in your own project.

Start with the [browser exercise](start-here.md) or [watch a demo](demos.md). For the complete service, follow the [architecture guide](architecture.md).

## Where does the code run?

![The client sends work to a controller. The controller records the request, manages storage and selects a runtime to run the code.](architecture.svg)
Keep the local checkout, the controller’s records and the guest workspace separate when you trace a failure.

## Where did the missing 3 go?

![The two items cost 5 and 7. Their subtotal is 12. The paid-shipping test expects 15, but the first run omits the 3 shipping fee. Adding the actual fee also keeps the free-shipping total at 12.](figures/cart-total.svg)
Compare both tests. A fixed surcharge would correct the paid order and break the free one.

[Read the guide to run a test and recover its report](quickstart.md)

## Choose a client for the task

![An interactive user can run the CLI. Python and TypeScript SDKs call the controller directly for remote work and delegate checkout uploads and artifact downloads to the matching CLI. An editor uses the MCP adapter with a scoped key.](figures/client-choice.svg)
Install the matching CLI when an SDK needs local files. Direct remote calls use the service origin and a project credential.

[Read the guide to install the CLI and SDKs](install.md)

## Follow a run by its IDs

![A run record links to a sandbox and generation, the command that executed, and any collected artifacts. An operation ID tracks a lifecycle change separately. A direct exec can produce a command without a run.](figures/record-ids.svg)
Use the run ID for reports and the command ID for output. Compare the sandbox generation before editing its current files.

[Read the guide to concepts and IDs](glossary.md)

## When does the workspace unlock?

![One command owns a sandbox from admission through upload, execution and artifact collection. The upload window lasts up to ten minutes. Ordinary execution has its own one to sixty second limit. A second writer waits until the first finishes.](figures/checkout-timeline.svg)
A workspace can be busy before the guest starts and after it exits. A client disconnect does not release the writer.

[Read the guide to command execution and output](command-execution.md)

## Which files travel where?

![Sync sends input.txt from the client to the guest. A pull preview lets the developer review note.txt before writing it locally. A run separately collects reports/answer.txt for download after the guest is gone.](figures/file-transfer.svg)
Sync and pull update working copies. Collection saves a separate result that you retrieve with the run ID.

[Read the guide to transfer files and keep reports after cleanup](files-and-artifacts.md)

## Resume from the last saved event

![A reader has saved events through sequence 7. A request with after_seq equal to 7 returns the available events starting at 8. When the saved page ends at sequence 10, next_seq is 11. Resume from 10 to avoid skipping 11.](figures/stream-cursor.svg)
Save each event before advancing. Here next_seq is 11, but the last saved event is 10. Resume with after_seq=10.

[Read the guide to reconnect to command output without replaying work](event-streams.md)

## Same sandbox, different generation

![A running sandbox at generation 1 can suspend and resume into generation 1. Stopping it and starting it again advances to generation 2. Both paths reboot and preserve the sandbox ID. Only confirmed destruction releases its reservation.](figures/sandbox-state.svg)
Choose resume for a verified suspended workspace. A start after stop changes the generation, so refresh the guard before writing.

[Read the guide to sandbox lifecycle](lifecycle.md)

## Three copies of one file

![The parent saves a snapshot with version set to first. Later it changes the file to second. Restoring the snapshot produces first while a files fork begins with second. Editing the child to third leaves the other copies unchanged.](figures/file-branches.svg)
A snapshot preserves an earlier version. A files fork starts from the parent’s current files. Neither transfers the running process.

[Read the guide to sandbox snapshots, file forks and live forks](files-vs-live.md)

## One Python process, three inputs

![Python builds a 6,000-entry index, chooses a random value and opens a file. After capture, the parent and two children retain that memory and the file offset. Queries 300, 301 and 302 then produce distinct file contents.](figures/live-branches.svg)
The common random value and open file position show what survived capture. The different suffixes show branch isolation.

[Read the guide to fork a running Python sandbox](live-forks.md)

## Did every child start?

![Read the original operation. An abort requires checking all staged children were destroyed. After a commit, inspect every release acknowledgment. Any missing reply leaves work uncertain. If all releases are confirmed, inspect each command outcome.](figures/fork-decision.svg)
A commit authorizes release. A missing acknowledgment can mean a child already ran, so inspect the original command before retrying.

[Read the guide to recover an interrupted sandbox fork](fork-recovery.md)

## What can this editor do?

![A read-only session is bound to sandbox A. Read and files scopes plus the status and list tool names allow checking A and listing its files. Checking B, downloading bytes or executing code fails for a different reason in each case.](figures/tool-grant.svg)
A tool call needs an active session, an allowed sandbox, an authorized tool and its API scopes. Here the editor can inspect status and filenames.

[Read the guide to connect an MCP client](mcp.md)

## How a tool call becomes a result

![A session sends a turn to its configured model. The controller checks any proposed tool and runs it in the sandbox. A recorded result returns to the next model turn. An uncertain effect takes a separate review path before work continues.](figures/session-loop.svg)
The controller records tool effects across turns. Inspect awaiting_operation whenever an idle session needs a recovery decision.

[Read the guide to managed agents](managed-agents.md)

## Two episodes teach one policy

![Two sandboxes explore actions zero and one in order. Seed zero yields rewards minus one and minus one. Seed one yields plus one and plus one. The learned rule chooses the opposite action to the observed context and earns two points on seed 42.](figures/parallel-rollouts.svg)
Every context and action pairing appears once in training. Keep the learned policy fixed for the held-out evaluation.

[Read the guide to run parallel reinforcement learning rollouts](rl.md)

## Where did replay diverge?

![The recorded actions are 1, 2 and 1. Rewards 3, minus 1 and 3 sum to 5. A fresh replay matches the original rewards. Changing the expected first reward to 4 makes the comparison stop at the very first step.](figures/replay-check.svg)
Replay uses a fresh workspace with the original seed and actions. A mismatch at step 1 ends the comparison there.

[Read the guide to build and replay a custom RL environment](rl-replay.md)

## Which host does this job need?

![Start from the required feature. Live process copies require qualified Firecracker and KVM. Dedicated CUDA requires gVisor with a proven card. Persistent cluster placement needs Kubernetes, exclusive CSI storage and fencing. A local namespace is limited to trusted development.](figures/runtime-choice.svg)
Check all requirements together. If a host cannot enforce a required capability, keep that workload off it.

[Read the guide to accept a self-hosted machine](host-checklist.md)

## When is a GPU free again?

![Sandbox A holds the first card while B holds the second. A third allocation is refused. After cleanup of A is confirmed, a new sandbox C can reuse its card while B keeps its original assignment.](figures/gpu-slots.svg)
A stopped or suspended sandbox still owns its card. The controller can reassign that device only after confirmed cleanup.

[Read the guide to run CUDA jobs on dedicated GPUs](gpu.md)

## Where does a secret enter a request?

![The guest sends a header placeholder. The gateway checks the exact allowed host and verifies the grant for the route, method, header, generation and deadline. Failure closes the route. On a match, the gateway inserts the credential for the upstream TLS request.](figures/egress-path.svg)
The trusted gateway can see the request. Use a short-lived grant because the destination may echo an inserted value.

[Read the guide to control outbound web access](network-policy.md)

## Which writes survived restore?

![A checkpoint captures file version A at journal entry 1. A later edit and entry 2 occur before backup. After restore the journal can still include entry 2 while the recovered workspace contains version A. Reconcile the later write before restarting.](figures/restore-boundary.svg)
Compare journal_through_seq with the retained journal. A later entry by itself cannot prove the corresponding file was captured.

[Read the guide to back up and restore a controller](backup-restore.md)
