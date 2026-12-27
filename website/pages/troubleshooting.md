# Troubleshoot a sandbox run

Keep the run ID, command ID and sandbox generation. Check what the controller recorded before you retry, especially if a command might already have written data.

## My first run returned 1

The [quickstart](quickstart.md) intentionally fails one of two cart tests. Look for `12 != 15`. Replace the placeholders below with the IDs printed by the CLI.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID
```

If the result shows `exit_code` of 1, `artifact_status` of `saved` and `cleanup_status` of `removed`, the service ran the test and kept the report. Download it into a new directory with `boxmyagent artifacts run_ID --out ./test-results`. Correct the missing shipping charge in your local sample and start a fresh run.

## I cannot connect

```sh
boxmyagent doctor
boxmyagent backends
```

| Symptom | Next check |
| --- | --- |
| Missing API key or credential lookup failure | Confirm the service origin and credential store entry. If using environment variables, supply both `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` in the same shell. |
| TLS verification failure | Check the hostname, certificate validity and issuer. The macOS client uses the system trust store. On Linux, configure the private CA bundle if needed. Keep verification enabled. |
| `unauthorized` or `forbidden` | Check the intended project, key expiry, granted scopes and sandbox access. Ask the operator for the narrow permission you need. |
| `backend_unavailable` or `image_denied` | Ask the operator to verify the actual host runtime and approved image. Use the [installation checks](install.md) for a dedicated host. |
| `capacity` or HTTP 429 | Inspect your own active workspaces and project limits. Wait for capacity or remove unused sandboxes after checking their IDs. Respect any retry delay. |

A Mac client needs a Linux host or a running Podman machine for the local demo. If the demo fails before opening a shell, check SSH access to the VM, its cached Go build image, user namespaces and bubblewrap. See [Self-hosting](self-host.md) for the Linux prerequisites.

## I lost the terminal

If you know the ID, start with `boxmyagent status run_ID`. Use `boxmyagent resume-run run_ID` to follow that run. If the initial submission lost its response, use the same checkout, service origin and credential as before.

```sh
boxmyagent resume-run --last
```

The CLI can recover a pending submission with its original request key during the 24-hour retry window. Keep the original inputs and forwarded environment unchanged. If the upload is still pending and the manifest has changed, the CLI requests cancellation. Check its status before deciding what to do next.

For `outcome_unknown`, an interrupted command or a lost exit, inspect the original command, retained artifacts and any external effects. A retry can duplicate a write. Treat a gap in the output as missing evidence. A new command is safe only once you understand the earlier result.

## My files disagree

| Symptom | Safe next step |
| --- | --- |
| `approval_required` | Review `boxmyagent config show --effective` and the checkout's `boxmyagent.toml`. Remove unwanted network, deletion or environment settings. |
| `sync_conflict` | Use `boxmyagent pull BOX --preview` to inspect remote changes. Keep a copy of your local edits before resolving the conflict. |
| Stale preview | Generate a new preview in the same checkout. Review its changes before applying the new ID. |
| `workspace_busy` | Wait for upload, execution or artifact collection to finish. If you own the command and need to stop it, cancel it and confirm the final state. |
| `generation_changed` | Read `boxmyagent status BOX` and inspect the recovery information. Recompute the sync plan against the replacement. |
| Stale or missing report | Check that the command actually wrote a new file matching `--collect`. A prior report can be stale. Single-host artifacts expire after 24 hours. |

Replace `BOX` with the intended sandbox ID or name. The [workspace guide](workspaces.md) walks through a preview and a verified pull.

## A fork or deletion did not finish

Check `boxmyagent status op_ID` with the original operation ID. A full fork requires a qualified Firecracker host and an active command. `unsupported_fork` means the requested mode is unavailable. Choose files-only mode explicitly if you can restart the process from files. See [Live forks](live-forks.md) for release and recovery rules.

If the sandbox is quarantined or reports `writer_not_fenced`, stop issuing writes. An operator must verify that the original writer has stopped. Deleting a generation with an unconfirmed export can discard its last changes. Preserve the evidence before authorizing removal.

For ordinary support, share the client and host OS, backend, approximate UTC time, request ID, generation and sanitized status in a public issue after removing identifiers. For a security concern, contact an administrator confidentially using the reporting instructions in SECURITY.md. Omit keys, environment dumps, source files and raw logs. Review [Security](security.md) before sharing a reproduction.
