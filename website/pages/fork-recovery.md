# Recover an interrupted sandbox fork

A controller can stop before it commits a fork, while releasing the children or after the children begin working. Save the original operation ID. Its decision tells you whether release was authorized. Each command’s record tells you what the controller actually observed.

## Inspect the original operation first

With the original project credentials and the operation ID in `OPERATION`, run the following read-only commands. The API equivalent of the first command is `GET /v1/operations/{id}`.

```sh
boxmyagent --json status "$OPERATION"
boxmyagent --json list
```

Use the final operation record. An initial HTTP 202 means the controller accepted the request. While the state is `running`, wait and query the same ID again. If the original HTTP response was lost and you saved the request key, repeat the exact API request with the same principal, body, generation guard and idempotency key. A new CLI fork creates a new request.

| Operation record | What to check next |
| --- | --- |
| Failed with decision `abort` | Verify each staged child reached `destroyed`. Escalate any unconfirmed cleanup to the host operator. |
| Decision `commit`, missing release acknowledgment | A child may already have run. Inspect the command and retain the generation for review. |
| Succeeded with decision `commit` | Confirm every requested child has a command mapping with `released` set to true. Check each command’s outcome separately. |

For each entry under `commands`, copy its `sandbox_id` and `command_id` into `CHILD_BOX` and `CHILD_COMMAND`. Check that `parent_command_id` identifies the original command.

```sh
boxmyagent --json status "$CHILD_BOX"
boxmyagent --json status "$CHILD_COMMAND"
boxmyagent --json logs "$CHILD_COMMAND" --after-seq 0
```

A command with `outcome` set to `unknown` and `retry_safe` set to false may have written data before the reply was lost. Check any independent receipt for that effect. Keep the workspace quarantined until you know what can be discarded. A new generation of a different, clean workspace says nothing about the interrupted write.

![Read the original operation. An abort requires checking all staged children were destroyed. After a commit, inspect every release acknowledgment. Any missing reply leaves work uncertain. If all releases are confirmed, inspect each command outcome.](figures/fork-decision.svg)
A commit authorizes release. A missing acknowledgment can mean a child already ran, so inspect the original command before retrying.

## Reproduce both crash points on a disposable host

This exercise deliberately kills a controller process it creates. Reserve a dedicated [Firecracker test host](firecracker.md) with no other workloads. Run the [live fork exercise](live-forks.md) first. Stop the test API, leave the live-enabled supervisor running and use the same unprivileged controller account. The host needs four simultaneous slots for the clean guest, the busy parent and two children.

Run both tests with the example installation paths. Each invocation creates its own temporary controller data, key and loopback endpoint. The script prints the private directory for inspection. Keep it outside the checkout and restrict access to the operator.

```sh
set -eu
umask 077
base=/opt/boxmyagent-fc
export PATH="$base/bin:$PATH"
export TMPDIR="$HOME/boxmyagent-fc-check"
test -d "$TMPDIR"
test -S /run/boxmyagent-fc/control.sock
test -r "$base/images.json"
for point in --live-fork --after-release
do
  python3 -I -B "$base/proof/firecracker/restart.py" \
    --images "$base/images.json" \
    --socket /run/boxmyagent-fc/control.sock "$point"
done
```

Both trials save a confirmed file in the clean sandbox. Another process writes a marker, flushes it and keeps running. The script starts a full fork of that busy parent. The selected flag controls when the controller stops.

- **Before commit** — `--live-fork` verifies the operation is still pending, then kills the controller. After restart, the same fork request must return the original ID, an abort decision and both original children in the destroyed state.
- **After release** — `--after-release` waits for both positive acknowledgments before killing the controller. The restarted service must retain the same command mappings. Both interrupted children remain quarantined at generation one with unknown outcomes until the exercise deletes them.

In both cases the clean sandbox must return in generation two with its confirmed file intact. Resubmitting the original command request with its original key must return the same command ID. The script checks that the busy parent stays quarantined, removes the disposable workspaces and verifies the sandbox list is empty.

## Check the missing-reply case without a VM

The controller tests simulate a lost release reply and cancellation while a child is queued. From the repository root, run the following command with the Go toolchain and C compiler installed.

```sh
go test -count=1 -race -run '^TestLiveBranch(Decision|CrashBoundary)$' ./internal/server
```

The lost-reply case should retain the commit decision and report `live_release_unconfirmed`. It must never dispatch a second release. These tests cover controller accounting. The two host exercises above also run real guest processes.

If any check fails, stop new live forks and preserve the original records. Confirm the old VM and its writer have stopped before deleting an uncertain workspace. Deletion discards that generation’s unexported changes. Follow the [operator teardown procedure](firecracker.md) and dispose of the private test state once cleanup is confirmed.
