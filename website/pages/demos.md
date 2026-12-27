# Feature demos

Watch a real workflow with animated explanations, or choose **Play the terminal session** to see the captured commands and output. Start with the cart to see a failing test, retrieve its report and check the fix.

The videos shorten long waits and use sound effects without narration. Each one includes a transcript and a downloadable terminal recording. IDs are shortened and setup is omitted. Use the guide to try the example in a disposable project. Fixture recordings use controlled inputs. Hardware chapters inspect results from earlier trials.

[All transcripts](../../demos/README.md) · [Practice exercises](practice.md) · [Diagram library](diagrams.md)

## First run

[Fix a failing cart test](../../demos/first-run.mp4) · 00:42 · Linux terminal capture · [Recording](../../demos/first-run.cast) · [Guide](quickstart.md)

Find the missing shipping charge, save the failed report and rerun the corrected cart.

[Install and check the client](../../demos/install.mp4) · 00:31 · Local terminal capture · [Recording](../../demos/install.cast) · [Guide](install.md)

Install the CLI and MCP adapter in a temporary directory. Verify both before connecting to a controller.

[Start a private Linux controller](../../demos/linux-host.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/linux-host.cast) · [Guide](self-host.md)

Trace a trusted checkout through a disposable Linux controller, from private state to a saved test report.

[Resolve a generation mismatch](../../demos/troubleshoot.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/troubleshoot.cast) · [Guide](troubleshooting.md)

Use a harmless read to see why a stale request fails. Check the right generation before sending work.

[Compare two candidate fixes](../../demos/compare.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/compare.cast) · [Guide](compare-runs.md)

Test a flat shipping fee and the actual fee in separate workspaces, then compare the XML reports.

## Sandboxes and files

[Sync and pull one file](../../demos/workspace.mp4) · 00:38 · Linux terminal capture · [Recording](../../demos/workspace.cast) · [Guide](workspaces.md)

Push a five-byte change to a named workspace, inspect a remote edit and bring it home.

[Protect a file from stale edits](../../demos/file-ops.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/file-ops.cast) · [Guide](files-and-artifacts.md)

Edit a guest file, compare its version and see a stale write refused.

[Verify a collected result](../../demos/artifacts.mp4) · 00:31 · Linux terminal capture · [Recording](../../demos/artifacts.cast) · [Guide](files-and-artifacts.md)

Keep a computed total after cleanup and compare the downloaded bytes with the recorded digest.

[Restore a saved workspace](../../demos/snapshot.mp4) · 00:39 · Linux terminal capture · [Recording](../../demos/snapshot.cast) · [Guide](files-vs-live.md)

Capture a files snapshot, change the workspace and restore the saved version.

[Try two edits in separate copies](../../demos/files-fork.mp4) · 00:39 · Linux terminal capture · [Recording](../../demos/files-fork.cast) · [Guide](files-vs-live.md)

Create two file-only sandboxes from one parent and verify that all three keep independent changes.

[Branch a running Python process](../../demos/live-fork.mp4) · 00:33 · Archived hardware evidence · [Recording](../../demos/live-fork.cast) · [Guide](live-forks.md)

A prior Firecracker trial sent different queries to a parent and two copies of the same running interpreter.

## Running commands

[Reconnect to a detached run](../../demos/detach.mp4) · 00:33 · Linux terminal capture · [Recording](../../demos/detach.cast) · [Guide](event-streams.md)

Start a job, save its run ID and recover output from the same command.

[Give the cart tests a job name](../../demos/jobs.mp4) · 00:31 · Linux terminal capture · [Recording](../../demos/jobs.cast) · [Guide](configuration.md)

Put a repeatable command and its report path in boxmyagent.toml, then run the job by name.

[Catch a conflicting edit](../../demos/watch.mp4) · 00:34 · Linux terminal capture · [Recording](../../demos/watch.cast) · [Guide](workspaces.md)

Watch a local checkout while a guest edits the same file. Verify both versions survive the conflict.

[Send input to a running command](../../demos/interactive.mp4) · 00:38 · Linux terminal capture · [Recording](../../demos/interactive.cast) · [Guide](event-streams.md)

Wait for a Python process to signal readiness, send one line and recover its response.

[Reconnect without duplicate events](../../demos/streams.mp4) · 00:31 · Linux terminal capture · [Recording](../../demos/streams.cast) · [Guide](event-streams.md)

Save command events in SQLite and run the same reader twice without duplicating the transcript.

[Keep the report when CI fails](../../demos/ci.mp4) · 00:30 · Linux terminal capture · [Recording](../../demos/ci.cast) · [Guide](ci.md)

Collect the XML before returning the guest exit code to the CI runner.

## Connect a client

[Resume a run in a second process](../../demos/python.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/python.cast) · [Guide](first-python.md)

Send the cart tests once, save the run ID and read the failing test after the workspace is gone.

[Test a patch with TypeScript](../../demos/typescript.mp4) · 00:39 · Linux terminal capture · [Recording](../../demos/typescript.cast) · [Guide](first-typescript.md)

Modify a temporary copy of the cart and verify the saved report against its SHA-256 digest.

[Retry one HTTP request safely](../../demos/http.mp4) · 00:42 · Linux terminal capture · [Recording](../../demos/http.cast) · [Guide](http-walkthrough.md)

Guard a write with the sandbox generation, recover a receipt and read the answer after deletion.

[Give an editor read-only MCP access](../../demos/mcp.mp4) · 00:32 · Linux terminal capture · [Recording](../../demos/mcp.cast) · [Guide](mcp.md)

Limit a short-lived task to two inspection tools on one sandbox, then revoke its grant.

[Follow an agent through one tool call](../../demos/agent.mp4) · 00:40 · Linux capture · model fixture · [Recording](../../demos/agent.cast) · [Guide](managed-agents.md)

Watch a model fixture run a real Linux command, read the reply and release the workspace.

## Reinforcement learning

[Train a two-action policy](../../demos/rl-train.mp4) · 00:33 · Linux terminal capture · [Recording](../../demos/rl-train.cast) · [Guide](rl.md)

Explore two choices in parallel and check the learned actions against a fresh seed.

[Teach a delivery agent to land exactly](../../demos/rl-environment.mp4) · 00:40 · Linux terminal capture · [Recording](../../demos/rl-environment.cast) · [Guide](rl-environment.md)

See how an overshoot, a successful delivery and an exhausted step budget produce different results.

[Find the first changed reward](../../demos/rl-replay.mp4) · 00:43 · Linux terminal capture · [Recording](../../demos/rl-replay.cast) · [Guide](rl-replay.md)

Record three days of inventory decisions, replay them, then test whether an altered reward is detected.

## Operate a host

[Limit access to one sandbox](../../demos/access.mp4) · 00:31 · Recorded test fixture · [Recording](../../demos/access.cast) · [Guide](access-control.md)

Check that a scoped tool can read one sandbox, cannot read its neighbor and loses access after revocation.

[Test a single HTTPS grant](../../demos/network.mp4) · 00:32 · Recorded test fixture · [Recording](../../demos/network.cast) · [Guide](network-policy.md)

Follow a synthetic request through a local gateway fixture. Check the exact route, the audit event and revocation.

[Restore a verified checkpoint](../../demos/backup.mp4) · 00:34 · Recorded test fixture · [Recording](../../demos/backup.cast) · [Guide](backup-restore.md)

See what an offline restore recovers, how it handles later writes and why it refuses a damaged backup.

[Recover a fork after a crash](../../demos/recovery.mp4) · 00:31 · Archived hardware evidence · [Recording](../../demos/recovery.cast) · [Guide](fork-recovery.md)

Compare two prior KVM crash trials. A controller restart has different consequences before and after release.

[Measure 128 overlapping jobs](../../demos/load.mp4) · 00:34 · Archived hardware evidence · [Recording](../../demos/load.cast) · [Guide](benchmarks.md)

Read a prior 16-vCPU Linux namespace trial with 1,000 commands, duplicate deliveries and a deliberate overflow.

## Runtimes and development

[Check an offline microVM](../../demos/firecracker.mp4) · 00:34 · Archived hardware evidence · [Recording](../../demos/firecracker.cast) · [Guide](firecracker.md)

A KVM trial verified guest isolation, file copies, cold resume and the response to an interrupted export.

[Check two GPU assignments](../../demos/gpu.mp4) · 00:39 · Archived hardware evidence · [Recording](../../demos/gpu.cast) · [Guide](gpu.md)

On a single host with two A100 cards, verify device isolation, capacity refusal, reuse and cleanup.

[Verify a two-node workspace](../../demos/kubernetes.mp4) · 00:35 · Archived results + local fixture · [Recording](../../demos/kubernetes.cast) · [Guide](kubernetes.md)

A two-node Kubernetes trial checked project isolation, separate storage and recovery after a control link failed.

[Reproduce a pull conflict](../../demos/contribute.mp4) · 00:24 · Recorded test fixture · [Recording](../../demos/contribute.cast) · [Guide](contributing.md)

Turn an unexpected file change into a small regression test and a reviewable contribution.
