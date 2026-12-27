# Sandbox snapshots, file forks and live forks

Save a snapshot to reuse a workspace later. Fork files to try edits in independent copies right away. Use a live fork when the next result depends on a running process, such as a Python interpreter holding an index that took time to build.

## What survives each operation?

The table describes the single-host API. A file operation needs a running sandbox with an idle workspace. A live fork needs an active command on a qualified Firecracker host.

| State | Files snapshot | Files fork | Live fork |
| --- | --- | --- | --- |
| Result | Saved workspace ID | 1–8 child sandboxes | 1–4 child microVMs |
| Workspace data | Captured at save time | Separate copies | Private disk copy per branch |
| Running process | Start a new command after restore | Start a new command in each child | Continue the captured process tree |
| Python variables and open file offsets | Lost on restart | Lost on restart | Preserved at capture |
| Logs and input | Fresh command on restore | Fresh command in each copy | New command IDs and output cursors, independent input |
| Network | Restored sandbox starts offline | Children start offline | Parent and children must be offline |

A saved snapshot and a fork have different lifetimes. A snapshot remains available until removed. A files fork creates the children immediately and cleans up its temporary staging data. You can choose different source versions for each by editing the parent between operations.

![The parent saves a snapshot with version set to first. Later it changes the file to second. Restoring the snapshot produces first while a files fork begins with second. Editing the child to third leaves the other copies unchanged.](figures/file-branches.svg)
A snapshot preserves an earlier version. A files fork starts from the parent’s current files. Neither transfers the running process.

## Compare a saved snapshot with a files fork

Use an empty disposable project on a single-host controller. The [quickstart](quickstart.md) covers connection and credentials. This example needs three sandbox slots, a shell and Python 3 on your client, and a shell in the guest. Use a test key with permission to create, run, read, export, snapshot, fork and remove these resources.

Run the blocks in the same shell. The helper reads IDs from JSON so the cleanup steps address only the resources created here.

```sh
set -eu
boxmyagent doctor
boxmyagent list
read_id() {
  python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])'
}
parent=$(boxmyagent --json create --memory-mb 384 --disk-mb 256 | read_id)
boxmyagent exec "$parent" -- sh -ec 'echo first > version'
snap=$(boxmyagent --json snapshot "$parent" --kind files | read_id)
printf 'Parent %s, snapshot %s\n' "$parent" "$snap"
```

Change the parent, then restore the earlier snapshot into a new sandbox. Make one files-only child from the current parent.

```sh
boxmyagent exec "$parent" -- sh -ec 'echo second > version'
saved=$(boxmyagent --json create --snapshot "$snap" --memory-mb 384 --disk-mb 256 | read_id)
child=$(boxmyagent --json fork "$parent" --mode files --count 1 |
  python3 -c 'import json,sys; print(json.load(sys.stdin)["operation"]["children"][0]["id"])')
printf 'Restored sandbox %s, files fork %s\n' "$saved" "$child"
```

The restored copy should contain `first`. Both the parent and the files fork should contain `second`. Write a third value inside the child and check that the other two keep their own values.

```sh
boxmyagent exec "$saved" -- sh -ec 'test "$(cat version)" = first'
boxmyagent exec "$child" -- sh -ec 'test "$(cat version)" = second; echo third > version'
boxmyagent exec "$parent" -- sh -ec 'test "$(cat version)" = second'
for box in "$saved" "$parent" "$child"
do
  boxmyagent exec "$box" -- cat version
done
```

Expect three lines in order.

```text
first
second
third
```

Remove the copies, snapshot and parent. If you stopped partway through, inspect `boxmyagent list` and `boxmyagent snapshots` before removing any resource.

```sh
boxmyagent rm "$child"
boxmyagent rm "$saved"
boxmyagent snapshot-rm "$snap"
boxmyagent rm "$parent"
boxmyagent list
boxmyagent snapshots
```

## Compare the result with a live fork

The commands above each launch a new shell. You can verify file contents this way, but the files alone cannot establish whether an interpreter survived. The [live Python exercise](live-forks.md) keeps an interpreter waiting for input, copies it and checks an in-memory random value and open file position in every branch.

Use files mode for an idle checkout, a managed session or a scoped task key. Use full mode only after [qualifying Firecracker](firecracker.md). A request for an unavailable mode fails explicitly. If you lose a response, [check the original operation](fork-recovery.md) before issuing another mutation.
