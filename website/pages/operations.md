# Operate a running controller

Start each shift by checking which project you can see, what is still running and whether the controller can recover its state. This runbook covers a private single-host installation after the [host checklist](host-checklist.md) passes.

## Establish the baseline

Use a trusted operator terminal with the intended credentials. The examples use the [CLI](cli.md) in JSON mode so you can compare fields over time. Keep responses in protected storage if you need an incident record.

```sh
boxmyagent --json doctor
boxmyagent --json backends
boxmyagent --json list
boxmyagent --json snapshots
```

Check the project and principal before interpreting an empty list. A restricted key sees only accessible resources. Inspect `ok`, `default_image`, `limits`, the selected backend's `available` flag and any sandbox warnings. Compare the results with your approved configuration. An absent GPU count or live-fork capability can also reflect the caller's permissions.

An administrator key lists resources in **one project**. Repeat the inventory for every project on the host. The sandbox endpoint returns at most 100 entries per page. When `next_cursor` is nonempty, use `GET /v1/sandboxes?cursor=VALUE` with that cursor until it is empty. New activity can change the inventory during a scan.

## Find the work behind a reservation

Set `BOX_ID` to an immutable sandbox ID. Use the run and command IDs from the original submission when available. The sandbox identifies a workspace, the run tracks checkout and collection, and the command tracks execution.

```sh
boxmyagent --json status "$BOX_ID"
boxmyagent --json status "$RUN_ID"
boxmyagent --json status "$COMMAND_ID"
boxmyagent --json logs "$COMMAND_ID" --after-seq 0
```

| Observation | Next action |
| --- | --- |
| `needs_sync` | Check `upload_deadline`. Reconnect from the original checkout with the same principal. An incomplete upload holds the workspace until completion, cancellation or expiry. |
| `workspace_busy` | Inspect `GET /v1/sandboxes/{id}/commands` and the submitting client's run record. Wait for collection and cleanup before changing files. |
| `interrupted` with `outcome: unknown` | Preserve the command ID and check independent receipts for its effects. A replacement generation cannot establish what the prior process wrote. |
| Exit code present and `artifact_status` failed | Save the process result separately. Inspect the requested paths and any retained workspace before deciding whether to repeat the job. |
| `cleanup_status` pending or held | Keep the reservation. Check whether the runtime can prove termination and whether storage is still attached. |
| `quarantined` | Preserve the journal and disk. Verify the original writer and generation before any destructive cleanup. |

For a live output consumer, resume after the last processed event. A `gap` records missing sequences. An unknown tail means the controller cannot establish what was emitted after the last committed chunk. Save the gap in the incident record instead of treating the missing output as a successful exit.

Check the [workspace lifecycle](lifecycle.md) before using stop, suspend or reset to clear a reservation. Reset can replace the files you need to diagnose the incident.

## Diagnose capacity and storage

Inspect the response body as well as the HTTP status. A 429 with `rate_limit` means the project reached its sliding one-minute write budget. An exact retry can retrieve its existing receipt. A 429 with `capacity` can reflect host or project reservations, the recovery reserve, or the aggregate request-body budget. Check `Retry-After` and reduce concurrent submissions while investigating.

- Count stopped and suspended workspaces when checking reservations. CPU, memory, disk and slot limits count every sandbox that has not reached `destroyed`.
- Inspect both the control volume and the workspace volume. The installed one-slot profile reserves 10240 MiB for a new workspace plus 1024 MiB of free control space. Checkpoints, collected reports and staged writes also need room.
- Track failed checkpoints and repeated suspend warnings. Idle suspension defaults to five minutes. A failed checkpoint needs attention before the next maintenance window.
- Save needed reports before their 24-hour retention expires. Per-command output rolls over at 10 MiB or 4096 segments. Schedule separate retention reviews for explicit snapshots, audit history and backups.

The following Linux checks apply to the systemd profile. They require the installed unit and mounted service volumes. Compare the mounted device with your inventory and review service restarts. Do not remove files directly from the controller's data directory.

```sh
sudo systemctl is-active boxmyagentd
sudo journalctl -u boxmyagentd --since '1 hour ago' --no-pager
sudo df -h /var/lib/boxmyagentd/data /var/lib/boxmyagentd/data/boxes
sudo findmnt --mountpoint /var/lib/boxmyagentd/data/boxes
```

## Reconstruct an incident

An administrator can inspect `boxmyagent --json audit`. The API filters the most recent 1000 entries for the project. Narrow the results by `target`, `action` or `since` when using `GET /v1/audit`. For older investigations, retain protected audit exports on your own schedule.

Record the request ID, principal ID, operation ID, sandbox generation and any run or command IDs. Check `last_recovery` for the previous generation, recovery source and interrupted commands. If the workspace came from a checkpoint, compare its journal boundary with later entries. Never infer a committed file write from a journal entry alone.

## Plan a controlled restart

1. Pause automated submissions at the client or private access layer. Inventory running work and let jobs finish. If cancellation is authorized, use `boxmyagent cancel "$RUN_ID"` and check the final status.
2. Suspend or stop idle persistent workspaces to capture checkpoints. Wait for the operations to finish and record the checkpoint IDs. Investigate failed operations before shutting down.
3. Stop the service and create a [verified offline backup](backup-restore.md). Preserve the previous binary, image map, service files and original master key.
4. After the change, repeat the installation preflight and start one controller. Compare the project inventory with the baseline. Recovery resets networking to offline. Reauthorize only the [network policies](network-policy.md) still needed.
5. Run the [sample checkout](quickstart.md) in a disposable project. Verify its report and cleanup before resuming submissions.

If the controller refuses admission after a storage failure, retain the original evidence and resolve the storage problem first. Use [interrupted fork recovery](fork-recovery.md) for any unresolved branch. A fresh request key creates a separate request and can duplicate work.
