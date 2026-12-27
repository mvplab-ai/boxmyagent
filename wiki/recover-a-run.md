# Recover a run without repeating it

[Developer wiki](Home.md) · [CLI guide](../website/pages/cli.md)

A disconnected terminal tells you what happened to the connection. A run record tells you what happened to the work. Reopen the original record before submitting anything else.

## Start with the ID you have

Replace the sample ID in the relevant row with yours.

| You saved | Check | Inspect |
| --- | --- | --- |
| Run ID | `boxmyagent status run_ID` | Command ID, exit code, artifact and cleanup states |
| Command ID | `boxmyagent logs cmd_ID --follow` | Retained output and any missing ranges |
| Operation ID | `boxmyagent status op_ID` | Success or failure of creation, fork or deletion |
| Sandbox ID | `boxmyagent status sb_ID` | Current generation, state and recovery details |

For a known run, `boxmyagent resume-run run_ID` follows the accepted operation. If the first response was lost, use `boxmyagent resume-run --last` from the same checkout directory with the same controller and credentials. Check that no later submission replaced the saved one. Keep the original input files and forwarded variables unchanged. The retry window is 24 hours.

## Read three results independently

- **Command.** A reported exit code describes the guest program. A test failure can still produce a useful report. A missing exit and an unknown outcome require investigation.
- **Artifacts.** List them with `boxmyagent artifacts run_ID`. A stale report predates this command. Check its collection path before relying on it.
- **Cleanup.** A removed temporary workspace can still have saved reports. Pending removal needs confirmation. A named workspace remains available until it is explicitly removed or expires.

For a saved XML report from the cart example, choose a new output directory.

```sh
boxmyagent artifacts run_ID --out ./test-results
cat ./test-results/reports/tests.xml
```

The single-host service retains reports for 24 hours. Keep a private copy sooner if the controller is disposable. A log gap is missing evidence. It cannot tell you whether a write occurred.

## Stop when the result is uncertain

Record the last confirmed output, generation and any effect the command could have had. Inspect the destination of that effect independently. If the workspace was replaced, re-read its status before planning a write. Never resubmit a potentially consequential command solely because the client timed out.

If a sandbox is quarantined, ask its operator to establish that the former writer stopped. Deletion can discard changes that never reached the controller. See [troubleshooting](../website/pages/troubleshooting.md) and [fork recovery](../website/pages/fork-recovery.md).
