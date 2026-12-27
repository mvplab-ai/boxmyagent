# Transfer files and keep reports after cleanup

Sync pushes a selected checkout into a sandbox. Pull brings reviewed remote edits back to that checkout. Artifact collection saves outputs under a run ID so you can download them after removing the workspace. This exercise uses all three paths and shows how to check exactly what moved.

## Prepare a small checkout

Use the [CLI](cli.md), a disposable project with an offline Python 3 guest and a key with `read`, `create`, `upload`, `files`, `exec`, `export` and `destroy` permissions. Run the blocks in the same POSIX shell. Start with a fresh directory so that no unrelated files are selected.

```sh
set -eu
umask 077
demo=$(mktemp -d)
mkdir "$demo/source"
cd "$demo/source"
mkdir scratch
printf 'local only\n' > scratch/draft.txt
printf 'scratch/\nreports/\n' > .boxmyagentignore
printf 'hello\n' > input.txt
boxmyagent config show --effective
boxmyagent --json sync-plan
```

The local plan scans files without uploading them. Inspect `files`, `bytes`, `largest`, `excluded` and `manifest_hash`. Expect `input.txt` among the selected files and `scratch` in the exclusions. Ignore files themselves can be selected. Keep credentials out of their contents.

![Sync sends input.txt from the client to the guest. A pull preview lets the developer review note.txt before writing it locally. A run separately collects reports/answer.txt for download after the guest is gone.](figures/file-transfer.svg)
Sync and pull update working copies. Collection saves a separate result that you retrieve with the run ID.

## Decide which files can travel

The scanner combines profile and checkout `sync.exclude` entries with ignore rules in every visited directory. It reads `.gitignore` and `.boxmyagentignore` and retains exclusions from older configurations during migration. Rules are additive. A line beginning with `!` cannot bring an excluded file back into scope. Patterns involving `**` can exclude a broader subtree than a Git user might expect.

- Automatic sync skips directories such as `node_modules`, `.venv` and `__pycache__`. Exclude the parent of a nested Git checkout explicitly.
- Paths must be relative to the workspace. Reserved metadata, common credential paths, names beginning with `.env` and private key extensions are blocked. Secret values inside an ordinary text file can still be transferred.
- Use regular, single-link files. Resolve symlinks, hard links, case collisions and files that shadow directory names before retrying a failed scan.
- Treat ignore rules as local selection rules. A guest can still create a remote report under an ignored directory. Inspect a pull preview and use explicit paths when bringing files back.

A manifest entry describes one selected file. This example represents the six bytes of `hello` followed by a newline.

```json
{
  "path": "input.txt",
  "type": "file",
  "size": 6,
  "mode": 420,
  "hash": "5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03"
}
```

The hash is lowercase SHA-256 of the file bytes. JSON modes are decimal. The CLI normalizes non-executable files to 420 (0644) and executable files to 493 (0755). The manifest digest uses the sorted paths, types, executable flags and content hashes. A timestamp change alone does not change that digest.

## Measure an incremental upload

Create an empty sandbox. Save its immutable ID and confirm that the remote plan requests your input before applying the transfer.

```sh
read_field() {
  python3 -c 'import json,sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"
}
receipt=$(boxmyagent --json create --network none)
box=$(printf '%s' "$receipt" | read_field id)
printf 'Sandbox %s\n' "$box"
boxmyagent --json sync-plan --id "$box"
boxmyagent --json sync --id "$box"
boxmyagent files read "$box" --path input.txt
```

Now change the file contents and then just its executable bit.

```sh
printf 'hello again\n' > input.txt
boxmyagent --json sync-plan --id "$box"
boxmyagent --json sync --id "$box"
chmod +x input.txt
boxmyagent --json sync-plan --id "$box"
boxmyagent --json sync --id "$box"
```

With no other edits, the first update transfers 12 bytes. The second updates the file mode with zero bytes of file content. Check the apply response's `bytes` and `written` fields. A metadata update can count as a write even when `needed` was empty.

## Understand the plan before applying it

The controller compares the local manifest and remote tree against the last shared baseline for this principal, client and sandbox generation. Keep the same checkout, service and credential while reviewing a change.

| Field | Meaning | Decision |
| --- | --- | --- |
| `needed` | Selected files whose contents must be uploaded | Check the paths and total size. |
| `preserved` | Changes made only on the remote side | Inspect them or pull them back. They can affect the next execution. |
| `to_delete` | Previously synced paths removed locally and approved for deletion | Review each path before applying `--delete`. |
| `conflicts` | The two versions disagree and cannot be reconciled automatically | Save both copies and resolve the difference first. |

A local deletion of an unchanged tracked remote file conflicts unless deletion is explicitly permitted. A remote-only edit normally survives a push. With `--exact` it becomes a conflict. Neither flag resolves two independent edits to the same path.

For API clients, send the manifest and a stable `client_id` to `POST /v1/sandboxes/{id}/sync/plan`. Keep the returned `sync_id`, `baseline_id` and expiry. Send the same generation to `POST /v1/sandboxes/{id}/sync/apply` with a fresh idempotency key and a `files` object mapping exactly the needed paths to base64-encoded bytes. If a run is waiting in `needs_sync`, include its `run_id` in both calls. The plan must match the manifest and flags accepted with that run.

A plan expires after ten minutes. A changed remote tree or baseline invalidates it earlier. After applying, compare `manifest_hash` with `input_hash`. The first describes the client selection. The second describes the realized workspace, including preserved guest edits. For [reproducible comparisons](compare-runs.md), retain both with the run ID.

## Pull one remote edit

Create a new file in the guest. Preview only this file and read the proposed changes before continuing.

```sh
boxmyagent exec "$box" -- python3 -c '
from pathlib import Path
Path("note.txt").write_text("ready")
'
preview=$(boxmyagent --json pull "$box" --path note.txt --preview)
printf '%s\n' "$preview"
```

Expect one addition named `note.txt` and no conflicts. If the plan differs, stop. When the change is correct, apply that exact preview.

```sh
preview_id=$(printf '%s' "$preview" | read_field preview_id)
boxmyagent pull "$box" --apply "$preview_id"
cat note.txt
```

The client checks the saved preview, checkout digest, sandbox ID, generation, change list and file hashes. If either copy changed, generate a new preview and review it. Only a later agreement on the file advances the shared baseline. Use `boxmyagent sync --id "$box"` to record that agreement after inspecting the file.

## Collect a result and detect a stale report

Run the existing remote files without another upload. The first command writes a new uppercase report. The second writes identical content to the same path.

```sh
program='from pathlib import Path
Path("reports").mkdir(exist_ok=True)
Path("reports/answer.txt").write_text(Path("input.txt").read_text().upper())'
first=$(boxmyagent --json run --id "$box" --no-sync --collect reports -- python3 -c "$program")
second=$(boxmyagent --json run --id "$box" --no-sync --collect reports -- python3 -c "$program")
run=$(printf '%s' "$first" | read_field run_id)
printf 'First run %s\n' "$run"
printf '%s' "$first" | read_field artifact_status
printf '%s' "$second" | read_field artifact_status
boxmyagent --json artifacts "$run"
```

Expect `saved` and then `stale`. Collection compares content hashes against the pre-command baseline. Rewriting identical content or changing a timestamp does not produce a fresh artifact. If every run must produce its own report, use a unique output path or include real run-specific data.

| Artifact status | Interpretation |
| --- | --- |
| `none` | No collection was requested or collection had not started. |
| `saved` | Fresh files matched the requested selections. |
| `partial` | Some files were saved, but a selection was missing or some matches were stale. |
| `stale` | All matching files retained their earlier content. |
| `missing` | No files matched. Check paths relative to the workspace. |
| `failed` | Collection or storage failed. Inspect status and keep the workspace if available. |

A guest can exit with a nonzero code and still provide fresh reports. A directory selection such as `reports` includes its descendants. Quote shell patterns such as `'reports/*.xml'` so the local shell leaves them intact.

## Download after removing the sandbox

Check that the first run lists `reports/answer.txt`. Preserve any other remote edits you need, then remove only the exercise sandbox. Download into a fresh directory outside the source tree.

```sh
boxmyagent rm "$box"
boxmyagent artifacts "$run" --out "$demo/download"
cat "$demo/download/reports/answer.txt"
```

Expect `HELLO AGAIN`. The CLI verifies the downloaded content against the recorded hash and refuses unexpected destination collisions. The single-host controller retains artifacts for 24 hours from collection. Check each item's `expires_at` and copy important results before that time or before shutting down a disposable installation.

| Limit | Applies to |
| --- | --- |
| 100,000 entries | Selected manifest |
| 32 MiB | Individual file and total changed content in one push |
| 64 MiB | One pull or one run's artifact collection |
| 64 MiB | Entire incoming HTTP request body, including encoded bytes and metadata |

If a transfer fails, retain the original run ID and review the [error guide](errors.md). For a byte-level upload and a verified HTTP download, see the [HTTP walkthrough](http-walkthrough.md).
