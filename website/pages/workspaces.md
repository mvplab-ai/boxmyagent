# Keep a workspace between runs

A named sandbox holds files between commands. Use it to sync local edits, inspect changes made by an agent and bring back only the files you choose.

## Prepare a named sandbox

Start from a trusted copy of the [sample checkout](quickstart.md) with your CLI connected to a disposable project. The examples use `cart-dev`. Choose another name if that one is already in use. Keep the returned sandbox ID for cleanup.

```sh
boxmyagent list
boxmyagent sync-plan
boxmyagent warmup --name cart-dev
boxmyagent status cart-dev
```

`warmup` creates a sandbox and uploads the selected files. Its workspace stays allocated until you remove it or its lifetime expires. Check the sandbox ID, generation and network policy in the status response. If the upload fails after creation, check the list for an allocated sandbox before repeating the command.

## Decide what crosses the boundary

The local scan starts in your working directory. It reads `.gitignore` and `.boxmyagentignore` and skips common credential paths, environment files, local dependency directories and version control metadata. Ignore rules are deliberately conservative. A pattern beginning with `!` cannot re-include a file. Exclude a nested checkout explicitly.

Keep secrets outside the source tree. The preview summarizes the selected files and exclusions. It cannot recognize a credential embedded in ordinary source code. See the [security guide](security.md) before working with private inputs.

## Push a local edit

Change the sample's `tests/test_total.py` locally. To fix the failing test, include `shipping` in the returned total. Compare your checkout with the remote workspace, then send the change and run the remote copy.

```sh
boxmyagent sync-plan --id cart-dev
boxmyagent sync --id cart-dev
boxmyagent exec cart-dev -- python3 -B run_tests.py
```

Use `run --id` instead when you want one operation to sync inputs, run the command and collect fresh artifacts. Use `exec` when you need to inspect exactly what is already in the guest. Keep the default sync behavior while you review remote edits. The `--exact` flag checks tree equality. The `--delete` flag permits removal of unchanged files that were previously synced.

## Review an agent's changes

Simulate a guest creating one file. Start with a disposable workspace and verify that `note.txt` is unused locally and remotely.

```sh
boxmyagent files list cart-dev
boxmyagent exec cart-dev -- python3 -c 'from pathlib import Path; Path("note.txt").write_text("ready")'
boxmyagent files read cart-dev --path note.txt
boxmyagent pull cart-dev --path note.txt --preview
```

Read the change list and check for conflicts. The preview leaves local files alone. Replace `PREVIEW_ID` with the returned `preview_id` only after reviewing the proposed change.

```sh
boxmyagent pull cart-dev --apply PREVIEW_ID
cat note.txt
```

The local file should contain `ready`. The CLI checks the sandbox ID, generation and checkout digest, then compares the remote changes with the saved preview. A changed checkout or replacement sandbox requires a new preview. If you see `sync_conflict`, preserve both versions and follow [Troubleshooting](troubleshooting.md).

## Suspend or branch

Finish the current command before suspending a workspace. A planned resume verifies the saved workspace. Check the generation again before writing.

```sh
boxmyagent suspend cart-dev
boxmyagent resume cart-dev
boxmyagent status cart-dev
```

If the host has room for two more workspaces, create two independent, offline copies of the files.

```sh
boxmyagent fork cart-dev --mode files --count 2
```

Each child has a new ID. Files-only forks start fresh processes. To branch an active process with its memory and open files, read [Live forks](live-forks.md) first. That mode requires an explicitly enabled Firecracker installation.

## Remove what you created

Download reports and pull the changes you want to keep. Run `boxmyagent list` and compare the IDs with your creation and fork receipts. If you created children, remove each one with `boxmyagent rm CHILD_ID`, replacing the placeholder with its exact ID. Remove the parent once you have confirmed its identity.

```sh
boxmyagent status cart-dev
boxmyagent rm cart-dev
boxmyagent list
```

Check each deletion result. A successful removal marks the sandbox as `destroyed` and hides it from the active list. If the list is paginated, check the exact ID with `boxmyagent status BOX_ID` instead of relying on the first page. A busy or quarantined workspace needs [recovery checks](troubleshooting.md) before deletion. Never remove its backing directory manually.
