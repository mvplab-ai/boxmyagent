# Use the boxmyagent CLI

Choose between running a local checkout and executing inside an existing sandbox. Keep the IDs the CLI returns so you can get the result after a disconnect.

## Connect and check capabilities

The CLI runs on macOS and Linux. The sandbox runs on Linux. Follow [Installation](install.md) for the client and [Self-hosting](self-host.md) for the controller. Use the same service origin, credentials and checkout directory throughout a task.

Set `BOXMYAGENT_URL` and supply `BOXMYAGENT_API_KEY` through a trusted secret manager. Use HTTPS outside loopback. Keep keys out of command arguments, project files, guest environments and bug reports.

```sh
boxmyagent --help
boxmyagent doctor
boxmyagent backends
boxmyagent config show --effective
```

`doctor` checks the controller and reports the project, scopes and defaults. `backends` lists provider capabilities. `config show --effective` resolves settings from the checkout, user profile and applicable flags. Review the effective network and sync settings before sending code.

## Pick the right command

| Task | Command | What changes |
| --- | --- | --- |
| Inspect a local checkout | `boxmyagent sync-plan` | Scans local files without uploading them. |
| Run a checkout once | `boxmyagent run -- python3 -B run_tests.py` | Uploads selected inputs, runs the program and normally removes the new workspace. |
| Prepare a named workspace | `boxmyagent warmup --name cart-dev` | Creates a sandbox and uploads selected inputs. |
| Update and run | `boxmyagent run --id cart-dev -- python3 -B run_tests.py` | Syncs local changes into the named workspace before execution. |
| Run only the remote files | `boxmyagent exec cart-dev -- python3 -B run_tests.py` | Executes in the existing workspace without syncing the checkout. |
| Remove the named workspace | `boxmyagent rm cart-dev` | Requests deletion and waits for the operation result. |

The examples use the [cart project](quickstart.md). Put CLI flags before `--`. Everything after it belongs to the guest program. Use `--source DIR` on checkout commands to choose a different local directory. For a project that needs a shell, invoke it explicitly.

## Follow a detached run

From the sample checkout, run the following to return after submission and any required upload. The printed run ID identifies the work already accepted by the controller.

```sh
boxmyagent run --detach --collect reports -- python3 -B run_tests.py
```

Substitute the printed ID for `run_ID`. Read `command_id` from the status response and use it in place of `cmd_ID`.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID
```

The first command reports the run state. The second follows the command output. The third lists saved artifacts without downloading them. If the run is still active, wait for collection to finish before listing reports.

## Know which ID to keep

| Identifier | Use it for |
| --- | --- |
| `sb_` | Address a specific sandbox. A name can be reused after deletion. |
| `run_` | Check a run, resume following it, or retrieve its saved reports. |
| `cmd_` | Read logs, send input or request termination of a command. |
| `op_` | Inspect a lifecycle operation such as a fork after losing the response. |

If you lose the terminal, `boxmyagent resume-run run_ID` follows the existing run. If you lost the initial response, use `boxmyagent resume-run --last` from the same checkout and principal. See [recovery limits](troubleshooting.md) before retrying uncertain work.

## Write scripts against JSON

```sh
boxmyagent --json doctor
boxmyagent --json run --collect reports -- python3 -B run_tests.py
```

Read `state`, `exit_code`, `artifact_status` and `cleanup_status` independently. Foreground commands still return the guest exit code when available, including the cart's expected 1. Capture stdout even when the command fails. Use the [SDKs](sdk.md) for structured error handling and programmatic polling.

## Stop work deliberately

Ctrl+C while following logs detaches that reader. Ctrl+C during an ordinary foreground run or execution requests cancellation. To cancel a known job, use `boxmyagent cancel run_ID` or `boxmyagent cancel cmd_ID`, then check status. Cancellation cannot undo an effect that already happened. Check for remote edits before [deleting a workspace](workspaces.md).
