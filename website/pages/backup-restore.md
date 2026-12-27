# Back up and restore a controller

An offline backup preserves the controller's durable records and verified workspace checkpoints. Recover into an isolated destination, establish which writes survived and confirm the previous writer has stopped before reopening access.

## Know the recovery point

| Data | What the backup contains |
| --- | --- |
| Controller records | A SQLite copy named `controller.backup`, including project records, journal entries and audit history |
| Files | Referenced encrypted snapshots and automatic checkpoints, verified while the backup is built |
| Output | Retained command segments indexed by the database and artifacts that have not expired at backup time |
| Inventory | An authenticated `manifest.json` with the backup ID, timestamp, image map, audit boundary and object checksums |

Live workspace changes since the last checkpoint, running processes and volatile input are outside the recovery point. A saved files snapshot and the automatic checkpoint used to reconstruct a sandbox have different purposes. Inspect the sandbox's `checkpoint` before proceeding. See [persistence](persistence.md) for the storage layout.

Treat the entire backup as sensitive. Snapshot encryption does not cover every database field, command log or artifact. Use encrypted backup storage and a protected copy of the original 32-byte master key stored separately. Preserve compatible binaries, trusted guest images and host configuration independently.

![A checkpoint captures file version A at journal entry 1. A later edit and entry 2 occur before backup. After restore the journal can still include entry 2 while the recovered workspace contains version A. Reconcile the later write before restarting.](figures/restore-boundary.svg)
Compare journal_through_seq with the retained journal. A later entry by itself cannot prove the corresponding file was captured.

## Practice without starting a service

Run this disposable drill as an ordinary user from a checkout with `bin/boxmyagentd` built. It creates a private project in a temporary directory, backs it up, restores it, then verifies that a copy with an extra unlisted object is rejected. It opens no listener and removes the temporary files on exit.

```python
from pathlib import Path
import shutil
import subprocess
import tempfile

daemon = Path("bin/boxmyagentd").resolve(strict=True)
with tempfile.TemporaryDirectory(prefix="boxmyagent-drill-") as tmp:
    root = Path(tmp)
    master = root / "master"

    def offline(action, data, *extra):
        return subprocess.run(
            [daemon, action, "--data", root / data, "--master-key", master, *extra],
            stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, timeout=30,
        )

    offline("init", "original", "--project", "demo").check_returncode()
    offline("backup", "original", "--backup", root / "good").check_returncode()
    offline("restore", "recovered", "--backup", root / "good").check_returncode()
    if not (root / "recovered/controller.sqlite").is_file():
        raise RuntimeError("Restored database missing")
    shutil.copytree(root / "good", root / "changed")
    (root / "changed/unlisted").write_text("fixture")
    refusal = offline("restore", "rejected", "--backup", root / "changed")
    if refusal.returncode == 0 or (root / "rejected").exists():
        raise RuntimeError("Unexpected restore publication")
    print("Verified offline restore and rejection of an extra object")
```

To exercise a populated fixture, run the following from the source root. These tests cover checkpoint contents, retained output, changed components, a wrong master key, an interrupted job and refusal of old credentials.

```sh
go test -race -count=1 -run '^Test(BackupRestoreIsolated|BackupRejectsDamage)$' ./internal/server
```

## Capture a real installation

These commands use the [single-host systemd layout](self-host.md). First stop new submissions and wait for active commands, syncs and report collection to finish. For each idle running workspace you intend to preserve, use its immutable ID.

```sh
boxmyagent --json stop "$BOX_ID"
boxmyagent --json status "$BOX_ID"
```

Require a successful operation, a stopped workspace and a checkpoint ID. Keep the IDs and observed generations with the backup record. A busy or quarantined workspace needs [operator review](operations.md) before you proceed.

Set `BACKUP_PATH` to a fresh absolute path outside the data tree, under a trusted existing directory writable by the service account. Stop the controller. The backup command acquires the exclusive installation lock.

```sh
set -eu
sudo systemctl stop boxmyagentd
sudo -u boxmyagentd /usr/local/bin/boxmyagentd backup \
  --data /var/lib/boxmyagentd/data \
  --master-key /var/lib/boxmyagentd/master \
  --images /etc/boxmyagentd/images.json \
  --backup "$BACKUP_PATH"
sudo -u boxmyagentd test -s "$BACKUP_PATH/manifest.json"
sudo -u boxmyagentd test -s "$BACKUP_PATH/controller.backup"
```

The two size checks establish presence only. Verify the complete set by restoring it. Transfer the entire backup directory with modes intact. Keep notes and checksums outside the set. Extra files, missing components and modified bytes can all prevent restore.

## Restore in isolation

Use a separate machine or isolated recovery environment. Keep the service stopped. Transfer the original master key by a separate secure channel. Set `BACKUP_PATH` to the copied backup and `RESTORE_PATH` to a new absolute directory under an existing private parent. The destination must be absent.

```sh
sudo -u boxmyagentd /usr/local/bin/boxmyagentd restore \
  --data "$RESTORE_PATH" \
  --master-key /var/lib/boxmyagentd/master \
  --images /etc/boxmyagentd/images.json \
  --backup "$BACKUP_PATH"
```

Restore authenticates the manifest, checks the closed set of objects and validates the copied contents before publishing the directory. If it fails, preserve the original backup and the error. Check the key, permissions, destination, available storage and transport integrity. Never edit the manifest or fill in a missing file by hand.

## Verify before cutover

Restore revokes prior API keys, clears stored secrets and retry records, removes network permissions and terminates active managed sessions. Incomplete jobs have an unknown outcome and held cleanup. A restored controller has no previous retry receipt to protect against resubmitting one of those jobs.

Issue a fresh administrator key for an existing project while the recovered controller is offline. Set `PROJECT` to the correct project ID and `RECOVERY_KEY` to an unused path under a private operator directory outside the backup and restored tree.

```sh
set -eu
umask 077
set -C
(
  sudo -u boxmyagentd /usr/local/bin/boxmyagentd init \
    --project "$PROJECT" --data "$RESTORE_PATH" \
    --master-key /var/lib/boxmyagentd/master
) >"$RECOVERY_KEY"
set +C
```

Independently verify that the old installation cannot write. Prepare the restored data and bounded workspace mount at the service's configured paths. A blank mount over the restored `boxes` directory would hide its contents. Check the files and permissions after mounting. Bring up the recovered controller privately with submissions still paused.

- For a verified checkpoint, expect a new generation in `stopped` state. Compare `last_recovery.backup_id`, `restore_epoch`, `checkpoint_id` and `journal_through_seq` with your records.
- A workspace with no verified checkpoint can appear as `failed` with `restored_from` set to `none`. Investigate instead of resetting it to an empty workspace.
- Review each interrupted command and any external receipts. Preserve the uncertainty of effects that cannot be confirmed.
- Test a representative recovered workspace, inspect a retained report, and confirm an old key is refused. Record the elapsed recovery time and any lost writes.

Recreate only the [access grants](access-control.md) and [network policies](network-policy.md) the project still needs. Keep a drill isolated throughout and dispose of its credentials and storage when verification is complete.
