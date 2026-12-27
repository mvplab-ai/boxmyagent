# Demo transcripts

Each film follows commands recorded in a real terminal. The video animates their entry, shortens waiting time and highlights the result. The terminal recording preserves the submitted commands and the order of the output. Its clock starts with the shell session. The video clock includes the introduction and extra reading time.

Recordings omit setup, shorten changing IDs and use local test helpers. Use the linked guide to try the workflow in a disposable project. A command that removes a named workspace can delete your work. Check the project and target first.

The capture label tells you what ran. A fixture exercises the implementation with controlled inputs. Archived hardware chapters inspect verified results from prior trials. Their terminal timings measure the inspection. Read the recorded measurements for the actual workload time.

On a computer with asciinema installed, download the terminal recording and run `asciinema play first-run.cast`. The player displays recorded text without executing it.

| Video | Time | Capture | Transcript |
| --- | --- | --- | --- |
| [Fix a failing cart test](first-run.mp4) | 00:42 | Linux terminal capture | [Read](#fix-a-failing-cart-test) |
| [Install and check the client](install.mp4) | 00:31 | Local terminal capture | [Read](#install-and-check-the-client) |
| [Start a private Linux controller](linux-host.mp4) | 00:32 | Linux terminal capture | [Read](#start-a-private-linux-controller) |
| [Resolve a generation mismatch](troubleshoot.mp4) | 00:32 | Linux terminal capture | [Read](#resolve-a-generation-mismatch) |
| [Compare two candidate fixes](compare.mp4) | 00:32 | Linux terminal capture | [Read](#compare-two-candidate-fixes) |
| [Sync and pull one file](workspace.mp4) | 00:38 | Linux terminal capture | [Read](#sync-and-pull-one-file) |
| [Protect a file from stale edits](file-ops.mp4) | 00:32 | Linux terminal capture | [Read](#protect-a-file-from-stale-edits) |
| [Verify a collected result](artifacts.mp4) | 00:31 | Linux terminal capture | [Read](#verify-a-collected-result) |
| [Restore a saved workspace](snapshot.mp4) | 00:39 | Linux terminal capture | [Read](#restore-a-saved-workspace) |
| [Try two edits in separate copies](files-fork.mp4) | 00:39 | Linux terminal capture | [Read](#try-two-edits-in-separate-copies) |
| [Branch a running Python process](live-fork.mp4) | 00:33 | Archived hardware evidence | [Read](#branch-a-running-python-process) |
| [Reconnect to a detached run](detach.mp4) | 00:33 | Linux terminal capture | [Read](#reconnect-to-a-detached-run) |
| [Give the cart tests a job name](jobs.mp4) | 00:31 | Linux terminal capture | [Read](#give-the-cart-tests-a-job-name) |
| [Catch a conflicting edit](watch.mp4) | 00:34 | Linux terminal capture | [Read](#catch-a-conflicting-edit) |
| [Send input to a running command](interactive.mp4) | 00:38 | Linux terminal capture | [Read](#send-input-to-a-running-command) |
| [Reconnect without duplicate events](streams.mp4) | 00:31 | Linux terminal capture | [Read](#reconnect-without-duplicate-events) |
| [Keep the report when CI fails](ci.mp4) | 00:30 | Linux terminal capture | [Read](#keep-the-report-when-ci-fails) |
| [Resume a run in a second process](python.mp4) | 00:32 | Linux terminal capture | [Read](#resume-a-run-in-a-second-process) |
| [Test a patch with TypeScript](typescript.mp4) | 00:39 | Linux terminal capture | [Read](#test-a-patch-with-typescript) |
| [Retry one HTTP request safely](http.mp4) | 00:42 | Linux terminal capture | [Read](#retry-one-http-request-safely) |
| [Give an editor read-only MCP access](mcp.mp4) | 00:32 | Linux terminal capture | [Read](#give-an-editor-read-only-mcp-access) |
| [Follow an agent through one tool call](agent.mp4) | 00:40 | Linux capture · model fixture | [Read](#follow-an-agent-through-one-tool-call) |
| [Train a two-action policy](rl-train.mp4) | 00:33 | Linux terminal capture | [Read](#train-a-two-action-policy) |
| [Teach a delivery agent to land exactly](rl-environment.mp4) | 00:40 | Linux terminal capture | [Read](#teach-a-delivery-agent-to-land-exactly) |
| [Find the first changed reward](rl-replay.mp4) | 00:43 | Linux terminal capture | [Read](#find-the-first-changed-reward) |
| [Limit access to one sandbox](access.mp4) | 00:31 | Recorded test fixture | [Read](#limit-access-to-one-sandbox) |
| [Test a single HTTPS grant](network.mp4) | 00:32 | Recorded test fixture | [Read](#test-a-single-https-grant) |
| [Restore a verified checkpoint](backup.mp4) | 00:34 | Recorded test fixture | [Read](#restore-a-verified-checkpoint) |
| [Recover a fork after a crash](recovery.mp4) | 00:31 | Archived hardware evidence | [Read](#recover-a-fork-after-a-crash) |
| [Measure 128 overlapping jobs](load.mp4) | 00:34 | Archived hardware evidence | [Read](#measure-128-overlapping-jobs) |
| [Check an offline microVM](firecracker.mp4) | 00:34 | Archived hardware evidence | [Read](#check-an-offline-microvm) |
| [Check two GPU assignments](gpu.mp4) | 00:39 | Archived hardware evidence | [Read](#check-two-gpu-assignments) |
| [Verify a two-node workspace](kubernetes.mp4) | 00:35 | Archived results + local fixture | [Read](#verify-a-two-node-workspace) |
| [Reproduce a pull conflict](contribute.mp4) | 00:24 | Recorded test fixture | [Read](#reproduce-a-pull-conflict) |

## Fix a failing cart test

Find the missing shipping charge, save the failed report and rerun the corrected cart. Linux terminal capture · 00:42

[Watch MP4](first-run.mp4) · [Recording](first-run.cast) · [Captions](first-run.vtt) · [Follow the guide](../website/pages/quickstart.md) · [Source](../website/pages/quickstart.md)

### 00:00 What will Linux receive?

```text
boxmyagent sync-plan | jq -r '.largest[].path'
```

**Recorded output**

```text
README.md
run_tests.py
tests/test_total.py
.boxmyagentignore
```

Free shipping hides the bug. Preview the files before sending the cart to a Linux sandbox.

### 00:12 The cart forgets shipping

```text
boxmyagent run --collect reports/tests.xml -- \
  python3 -B run_tests.py 2>&1 | tee ../run.log |
  grep -E 'Uploading|^AssertionError|^FAILED|exit 1'
```

**Recorded output**

```text
Uploading 4 files (4539 bytes)
AssertionError: 12 != 15
FAILED (failures=1)
run_A    failed    exit 1    artifacts saved    cleanup removed
```

Five plus seven is twelve. Shipping adds three. The failing assertion exposes the missing charge.

### 00:20 The report outlives the guest

```text
boxmyagent status "$run" |
  jq '{state, artifact_status, cleanup_status}'
```

**Recorded output**

```text
{
  "state": "failed",
  "artifact_status": "saved",
  "cleanup_status": "removed"
}
```

The process failed. The controller saved the XML and removed the temporary workspace.

### 00:27 Read the original report

```text
boxmyagent artifacts "$run" --out test-results >/dev/null
grep -oE 'tests="[0-9]+"|failures="[0-9]+"' \
  test-results/reports/tests.xml
```

**Recorded output**

```text
tests="2"
failures="1"
```

This XML came back from the run you just saw. Two tests ran and one failed.

### 00:34 Add shipping and rerun

```text
sed -i.bak 's/sum(prices)/sum(prices) + shipping/' \
  tests/test_total.py
boxmyagent run --collect reports/tests.xml -- \
  python3 -B run_tests.py 2>&1 | tail -4
```

**Recorded output**

```text
Ran 2 tests in 0.000s

OK
run_B    succeeded    exit 0    artifacts saved    cleanup removed
```

Both the paid order and the free order now pass. The new run has a separate report.

## Install and check the client

Install the CLI and MCP adapter in a temporary directory. Verify both before connecting to a controller. Local terminal capture · 00:31

[Watch MP4](install.mp4) · [Recording](install.cast) · [Captions](install.vtt) · [Follow the guide](../website/pages/install.md) · [Source](../scripts/install.py)

### 00:00 Choose a private destination

```text
dest=$(mktemp -d)
ls -1 bin/boxmyagent bin/boxmyagent-mcp
```

**Recorded output**

```text
bin/boxmyagent
bin/boxmyagent-mcp
```

Start at the checkout root. If the two executables are missing, run make cli first.

### 00:09 Install from the local build

```text
python3 -I -B scripts/install.py client \
  --prefix "$dest" | tail -1
ls -1 "$dest/bin"
```

**Recorded output**

```text
PASS client installation
boxmyagent
boxmyagent-mcp
```

The installer copies the tools under your chosen prefix. No administrator privileges are needed.

### 00:17 Check the installed bytes

```text
python3 -I -B scripts/install.py client \
  --prefix "$dest" --check
```

**Recorded output**

```text
PASS client installation
```

A successful check confirms the installed files match the selected build.

### 00:24 Use that exact executable

```text
"$dest/bin/boxmyagent" --help | sed -n '1p'
```

**Recorded output**

```text
boxmyagent [--json] COMMAND [options]
```

Keep this directory on PATH while testing. Use doctor after configuring the service URL and project key.

## Start a private Linux controller

Trace a trusted checkout through a disposable Linux controller, from private state to a saved test report. Linux terminal capture · 00:32

[Watch MP4](linux-host.mp4) · [Recording](linux-host.cast) · [Captions](linux-host.vtt) · [Follow the guide](../website/pages/self-host.md) · [Source](../website/pages/quickstart.md)

### 00:00 Isolate the controller state

```text
state=$(mktemp -d)
boxmyagentd init --data "$state/data" \
  --master-key "$state/master" > "$state/key"
ls -1 "$state/data"
```

**Recorded output**

```text
boxes
controller.sqlite
```

A new private directory holds the database. The project key stays outside the checkout.

### 00:09 Listen only on loopback

```text
boxmyagentd serve --backend local --dev \
  --data "$state/data" --master-key "$state/master" \
  --listen "$listen" > "$state/log" 2>&1 &
pid=$! && wait_ready
```

**Recorded output**

```text
LISTEN 127.0.0.1:PORT
local
development namespaces
```

The readiness helper checks the loopback listener and identifies the active Linux backend.

### 00:17 Check the upload selection

```text
cd source
boxmyagent --json doctor | jq -c '{ok,project}'
boxmyagent --json sync-plan | jq -c '{files,bytes}'
```

**Recorded output**

```text
{"ok":true,"project":"default"}
{"files":4,"bytes":4539}
```

Check the project and file count before uploading this trusted sample.

### 00:24 Inspect the intended failure

```text
boxmyagent --json run --collect reports/tests.xml -- \
  python3 -B run_tests.py |
  jq '{exit_code,artifact_status,cleanup_status}'
```

**Recorded output**

```text
{
  "exit_code": 1,
  "artifact_status": "saved",
  "cleanup_status": "removed"
}
```

The sample exits with code 1. Its report survives the automatic workspace cleanup.

## Resolve a generation mismatch

Use a harmless read to see why a stale request fails. Check the right generation before sending work. Linux terminal capture · 00:32

[Watch MP4](troubleshoot.mp4) · [Recording](troubleshoot.cast) · [Captions](troubleshoot.vtt) · [Follow the guide](../website/pages/troubleshooting.md) · [Source](../website/pages/http-walkthrough.md)

### 00:00 Read the current workspace

```text
boxmyagent --json status "$box" |
  jq '{id,state,generation,network}'
```

**Recorded output**

```text
{
  "id": "sb_A",
  "state": "running",
  "generation": 1,
  "network": "none"
}
```

Read the immutable ID and generation before using a guarded request.

### 00:09 Try the wrong generation

```text
python3 http-demo.py read "$box" --generation 2
```

**Recorded output**

```text
HTTP 412 Precondition Failed
generation_changed
```

The helper sends a read with If-Match set to generation 2. No files change during this test.

### 00:16 Repeat one verified submission

```text
python3 http-demo.py submit "$box" | tee first
python3 http-demo.py submit "$box" | tee again
cmp first again
```

**Recorded output**

```text
run_A cmd_A
run_A cmd_A
```

The helper submits identical input and a saved request key twice. Compare both job IDs before retrying.

### 00:24 Verify the saved answer

```text
boxmyagent rm "$box" >/dev/null
boxmyagent --json artifacts "$run" --out results |
  jq -r '.items[].path'
cat results/answer.txt
```

**Recorded output**

```text
Operation op_A
answer.txt
42
```

The CLI verifies downloaded bytes. The saved answer remains available after the sandbox is removed.

## Compare two candidate fixes

Test a flat shipping fee and the actual fee in separate workspaces, then compare the XML reports. Linux terminal capture · 00:32

[Watch MP4](compare.mp4) · [Recording](compare.cast) · [Captions](compare.vtt) · [Follow the guide](../website/pages/compare-runs.md) · [Source](../website/pages/compare-runs.md)

### 00:00 Prepare a flat shipping charge

```text
pair=$(mktemp -d)
python3 -B prepare.py "$pair"
file=tests/test_total.py
grep 'return sum' "$pair/flat/$file"
```

**Recorded output**

```text
    return sum(prices) + 3
```

The guide makes two copies of the same cart. The first candidate always adds 3, even for free shipping.

### 00:10 Use the shipping argument

```text
grep 'return sum' "$pair/actual/$file"
grep 'shipping=' "$pair/actual/$file"
```

**Recorded output**

```text
    return sum(prices) + shipping
        self.assertEqual(total([5, 7], shipping=0), 12)
        self.assertEqual(total([5, 7], shipping=3), 15)
```

The second candidate uses the supplied amount. Both copies have the same zero and three unit test cases.

### 00:18 Submit the two copies

```text
for name in flat actual; do
  boxmyagent run --detach --source "$pair/$name" \
    --collect reports/tests.xml -- python3 -B run_tests.py \
    2>"$name.log" | tee "$pair/$name.id"; done
```

**Recorded output**

```text
run_A
run_B
```

Each detached submission gets its own run ID. Keep each ID with the name of its patch.

### 00:25 Compare the failures and cleanup

```text
python3 -B compare.py "$pair"
```

**Recorded output**

```text
flat 1 ['test_free_shipping'] removed
actual 0 [] removed
```

The flat fee breaks free shipping. Using the supplied amount passes both tests. Both workspaces are gone.

## Sync and pull one file

Push a five-byte change to a named workspace, inspect a remote edit and bring it home. Linux terminal capture · 00:38

[Watch MP4](workspace.mp4) · [Recording](workspace.cast) · [Captions](workspace.vtt) · [Follow the guide](../website/pages/workspaces.md) · [Source](../examples/smoke.sh)

### 00:00 Warm up the checkout

```text
boxmyagent --json warmup --name cart |
  jq -M '{sandbox_id, written}'
```

**Recorded output**

```text
{
  "sandbox_id": "sb_A",
  "written": 4
}
```

Warmup copies the checkout into a named workspace that stays available for the next edit.

### 00:09 Send only the changed bytes

```text
printf local > note.txt
boxmyagent --json sync --id cart | jq -M '{bytes, written}'
```

**Recorded output**

```text
{
  "bytes": 5,
  "written": 1
}
```

The original four files are unchanged. Only the new five-byte file needs uploading.

### 00:16 Preview the guest edit

```text
boxmyagent --json exec cart -- \
  sh -c 'echo remote > note.txt' >/dev/null
plan=$(boxmyagent pull cart --preview)
jq -Mr '.preview_id, .changes[].path' <<< "$plan"
```

**Recorded output**

```text
preview_A
note.txt
```

The guest edits note.txt. Review its path and the preview ID before changing your local copy.

### 00:24 Apply the reviewed change

```text
id=$(jq -r .preview_id <<< "$plan")
boxmyagent pull cart --apply "$id" | jq -Mr '.changes[].path'
cat note.txt
```

**Recorded output**

```text
note.txt
remote
```

Use the returned preview ID to bring back exactly the change you inspected.

### 00:31 Release the workspace

```text
boxmyagent --json rm cart | jq -Mr .state
boxmyagent list | jq -M .items
```

**Recorded output**

```text
succeeded
[]
```

Remove the named workspace when the local copy is complete.

## Protect a file from stale edits

Edit a guest file, compare its version and see a stale write refused. Linux terminal capture · 00:32

[Watch MP4](file-ops.mp4) · [Recording](file-ops.cast) · [Captions](file-ops.vtt) · [Follow the guide](../website/pages/files-and-artifacts.md) · [Source](../website/pages/files-and-artifacts.md)

### 00:00 Write a short note

```text
boxmyagent --json create --name docs | jq -Mr .state
printf draft | boxmyagent files write docs --path note |
  jq -M '{size, hash: .hash[:10]}'
```

**Recorded output**

```text
succeeded
{
  "size": 5,
  "hash": "7743ce348d"
}
```

The write returns a size and a hash. Here we display the first ten characters to identify this version.

### 00:11 Require the original hash

```text
hash=$(printf draft | shasum -a 256 | cut -c1-64)
printf ready | boxmyagent files write docs \
  --path note --expected-hash "$hash" >/dev/null
boxmyagent files read docs --path note
```

**Recorded output**

```text
ready
```

The original hash matches, so the controller accepts the new contents.

### 00:18 Try a stale write

```text
printf stale | boxmyagent files write docs \
  --path note --expected-hash "$hash"
```

**Recorded output**

```text
workspace_error: expected_hash mismatch
```

The old hash now refers to an earlier version. The controller refuses to overwrite the new one.

### 00:25 Check the winning edit

```text
boxmyagent files read docs --path note && echo
boxmyagent --json rm docs | jq -Mr .state
```

**Recorded output**

```text
ready
succeeded
```

Read the current file before deciding whether another edit is still necessary.

## Verify a collected result

Keep a computed total after cleanup and compare the downloaded bytes with the recorded digest. Linux terminal capture · 00:31

[Watch MP4](artifacts.mp4) · [Recording](artifacts.cast) · [Captions](artifacts.vtt) · [Follow the guide](../website/pages/files-and-artifacts.md) · [Source](../website/pages/files-and-artifacts.md)

### 00:00 Collect the guest calculation

```text
result=$(boxmyagent --json run --collect total.txt -- \
  sh -c 'echo $((5+7+3)) > total.txt')
jq -M '{run_id, exit_code, cleanup_status}' <<< "$result"
```

**Recorded output**

```text
{
  "run_id": "run_A",
  "exit_code": 0,
  "cleanup_status": "removed"
}
```

The command writes its answer to a file. Collect it before the temporary sandbox is removed.

### 00:10 Read the saved inventory

```text
run=$(jq -r .run_id <<< "$result")
boxmyagent artifacts "$run" | jq -M '.items[] | {path,bytes}'
```

**Recorded output**

```text
{
  "path": "total.txt",
  "bytes": 3
}
```

The saved file has two digits and a newline. The inventory also records its SHA-256 hash.

### 00:17 Download to a fresh directory

```text
boxmyagent artifacts "$run" --out saved |
  jq -Mr '.items[].path'
cat saved/total.txt
```

**Recorded output**

```text
total.txt
15
```

The original sandbox is gone. The run ID still locates the collected file.

### 00:24 Check the bytes

```text
boxmyagent artifacts "$run" |
  jq -r '.items[] | "\(.hash)  saved/\(.path)"' |
  shasum -a 256 -c -
```

**Recorded output**

```text
saved/total.txt: OK
```

The checker reads the full digest from the artifact inventory and verifies the local file byte for byte.

## Restore a saved workspace

Capture a files snapshot, change the workspace and restore the saved version. Linux terminal capture · 00:39

[Watch MP4](snapshot.mp4) · [Recording](snapshot.cast) · [Captions](snapshot.vtt) · [Follow the guide](../website/pages/files-vs-live.md) · [Source](../website/pages/lifecycle.md)

### 00:00 Write the initial version

```text
boxmyagent --json create --name draft | jq -Mr .state
echo v1 | boxmyagent files write draft --path version \
  >/dev/null
boxmyagent files read draft --path version
```

**Recorded output**

```text
succeeded
v1
```

Start with one idle workspace and a known file value.

### 00:09 Capture the files

```text
snap=$(boxmyagent --json snapshot draft --kind files)
jq -M '{id, state}' <<< "$snap"
```

**Recorded output**

```text
{
  "id": "snap_A",
  "state": "succeeded"
}
```

Save the snapshot ID. It identifies the workspace files at this point in time.

### 00:16 Make a later change

```text
echo v2 | boxmyagent files write draft --path version \
  >/dev/null
boxmyagent files read draft --path version
```

**Recorded output**

```text
v2
```

The workspace now differs from the saved copy. Reset will discard this newer edit.

### 00:23 Restore the original value

```text
id=$(jq -r .id <<< "$snap")
boxmyagent --json reset draft --snapshot "$id" |
  jq -M '{state, generation}'
boxmyagent files read draft --path version
```

**Recorded output**

```text
{
  "state": "succeeded",
  "generation": 2
}
v1
```

The workspace keeps its ID and advances its generation. Refresh that number before the next write.

### 00:32 Retire both resources

```text
boxmyagent snapshot-rm "$id"
boxmyagent --json rm draft | jq -Mr .state
boxmyagent snapshots | jq -M .items
```

**Recorded output**

```text
{}
succeeded
[]
```

A snapshot has its own lifetime. Remove it separately from the workspace.

## Try two edits in separate copies

Create two file-only sandboxes from one parent and verify that all three keep independent changes. Linux terminal capture · 00:39

[Watch MP4](files-fork.mp4) · [Recording](files-fork.cast) · [Captions](files-fork.vtt) · [Follow the guide](../website/pages/files-vs-live.md) · [Source](../website/pages/files-vs-live.md)

### 00:00 Create the starting file

```text
boxmyagent --json create --name base | jq -Mr .id
echo base | boxmyagent files write base --path plan \
  >/dev/null
boxmyagent files read base --path plan
```

**Recorded output**

```text
sb_A
base
```

An idle parent and two free slots are enough for this experiment.

### 00:09 Fork the files twice

```text
fork=$(boxmyagent --json fork base --mode files --count 2)
jq -Mr '.children[] | [.id,.network] | join("  ")' <<< "$fork"
```

**Recorded output**

```text
sb_B  none
sb_C  none
```

The two IDs identify independent children. Each has networking set to none.

### 00:16 Choose a different edit in each

```text
echo blue | boxmyagent files write "$left" --path plan |
  jq -Mr .size
echo gold | boxmyagent files write "$right" --path plan |
  jq -Mr .size
```

**Recorded output**

```text
5
5
```

Use the first ID for left and the second for right. Each write stores four letters and a newline.

### 00:24 Read back all three values

```text
boxmyagent files read base --path plan
boxmyagent files read "$left" --path plan
boxmyagent files read "$right" --path plan
```

**Recorded output**

```text
base
blue
gold
```

The parent still holds its starting value. Each child kept only its own edit.

### 00:31 Remove the three workspaces

```text
boxmyagent --json rm "$left" | jq -Mr .state
boxmyagent --json rm "$right" | jq -Mr .state
boxmyagent --json rm base | jq -Mr .state
boxmyagent list | jq -M .items
```

**Recorded output**

```text
succeeded
succeeded
succeeded
[]
```

Match each child ID to its fork receipt before removing it. Remove the parent last.

## Branch a running Python process

A prior Firecracker trial sent different queries to a parent and two copies of the same running interpreter. Archived hardware evidence · 00:33

[Watch MP4](live-fork.mp4) · [Recording](live-fork.cast) · [Captions](live-fork.vtt) · [Follow the guide](../website/pages/live-forks.md) · [Source](../proof/firecracker/live.py)

### 00:00 Recorded evidence · Python fork

```text
log=archive/live.log
grep -m1 '^PASS booted' "$log"
grep -E '^(index|nonce) =' proof/firecracker/live.py |
  fold -s -w 58
```

**Recorded output**

```text
PASS booted offline microVM
index = {str(i):
hashlib.sha256(str(i).encode()).hexdigest() for i in
range(6000)}
nonce = os.urandom(24).hex()
```

The earlier KVM trial loaded a 6,000-entry Python index and a random value before the fork.

### 00:10 Check the branch decisions

```text
grep '^PASS committed' "$log"
```

**Recorded output**

```text
PASS committed 1 staged children in 20.310s
PASS committed 2 staged children in 21.394s
PASS committed 4 staged children in 24.212s
```

Two children took 21.394 seconds to commit in this run. These are individual observations.

### 00:17 Send different queries

```text
sed -n 's/^    queries =/queries =/p' \
  proof/firecracker/live.py
grep -A1 '^PASS committed 2' "$log" |
  tail -1 | fold -s -w 54
```

**Recorded output**

```text
queries = {box: str(n+300) for n, box in enumerate(jobs)}
PASS preserved PID, random memory, open file offsets
and index across independent stdin and logs
```

The test assigns 300 to the parent and 301 and 302 to its children. Each input uses a separate command.

### 00:25 Verify independent file writes

```text
sed -n '/check(c.read_file(box/s/^ *//p' \
  proof/firecracker/live.py | fold -s -w 49
grep -A2 '^PASS committed 2' "$log" | tail -1
```

**Recorded output**

```text
check(c.read_file(box, "result") ==
("start:"+q).encode(), "shared workspace")
PASS all live branches removed
```

The test checked each result file against its own query, then removed the parent and both children.

## Reconnect to a detached run

Start a job, save its run ID and recover output from the same command. Linux terminal capture · 00:33

[Watch MP4](detach.mp4) · [Recording](detach.cast) · [Captions](detach.vtt) · [Follow the guide](../website/pages/event-streams.md) · [Source](../website/pages/cli.md)

### 00:00 Start without waiting

```text
run=$(boxmyagent --json run --detach -- \
  sh -c 'echo started && sleep 3 && echo done' |
  jq -r .run_id)
printf '%s\n' "$run"
```

**Recorded output**

```text
run_A
```

Copy the run ID. The client can exit while the remote command continues.

### 00:09 Find the process

```text
state=$(boxmyagent status "$run")
jq -M '{state, command_id}' <<< "$state"
```

**Recorded output**

```text
{
  "state": "running",
  "command_id": "cmd_A"
}
```

Use the run ID for status and the command ID for output.

### 00:16 Rejoin the original run

```text
boxmyagent resume-run "$run" 2>&1 | tr -s ' '
```

**Recorded output**

```text
cmd_A boxmyagent logs cmd_A --follow
started
done
run_A succeeded exit 0 artifacts none cleanup removed
```

A new client follows the accepted run to completion without submitting the job again.

### 00:25 Read it again after cleanup

```text
cmd=$(jq -r .command_id <<< "$state")
boxmyagent logs "$cmd"
boxmyagent status "$run" | jq -M '{cleanup_status}'
```

**Recorded output**

```text
cmd_A    Ctrl+C detaches
started
done
{
  "cleanup_status": "removed"
}
```

The saved output remains readable after the temporary workspace is gone.

## Give the cart tests a job name

Put a repeatable command and its report path in boxmyagent.toml, then run the job by name. Linux terminal capture · 00:31

[Watch MP4](jobs.mp4) · [Recording](jobs.cast) · [Captions](jobs.vtt) · [Follow the guide](../website/pages/configuration.md) · [Source](../website/pages/configuration.md)

### 00:00 Read the local recipe

```text
cat boxmyagent.toml
```

**Recorded output**

```text
version = 1
[jobs.cart]
argv = ["python3", "-B", "run_tests.py"]
collect = ["reports/tests.xml"]
```

The cart job stores the Python argument list and the one report path to collect.

### 00:09 Review the effective settings

```text
boxmyagent config show --effective |
  jq -M '.effective | {network, reports: .jobs.cart.collect}'
```

**Recorded output**

```text
{
  "network": "none",
  "reports": [
    "reports/tests.xml"
  ]
}
```

Check the resolved job and network policy before starting a sandbox.

### 00:16 Launch by name

```text
log="$HOME/cart-job.log"
boxmyagent job run cart 2>&1 | tee "$log" |
  grep -E 'resume-run|AssertionError|exit 1' | tr -s ' '
```

**Recorded output**

```text
run_A boxmyagent resume-run run_A
AssertionError: 12 != 15
run_A failed exit 1 artifacts saved cleanup removed
```

The recipe ran the expected failing test. Save its run ID so you can inspect this attempt.

### 00:24 Find the report for this attempt

```text
run=$(grep 'resume-run' "$log" | cut -d' ' -f1)
boxmyagent artifacts "$run" |
  jq -Mr '.artifact_status, .items[].path'
```

**Recorded output**

```text
saved
reports/tests.xml
```

The saved run identifies this report. Running the job again creates another attempt.

## Catch a conflicting edit

Watch a local checkout while a guest edits the same file. Verify both versions survive the conflict. Linux terminal capture · 00:34

[Watch MP4](watch.mp4) · [Recording](watch.cast) · [Captions](watch.vtt) · [Follow the guide](../website/pages/workspaces.md) · [Source](../examples/smoke.sh)

### 00:00 Start from a common file

```text
echo original > note
boxmyagent --json warmup --name dev | jq -Mr .sandbox_id
boxmyagent files read dev --path note
```

**Recorded output**

```text
sb_A
original
```

Start with a shared baseline. The local checkout and the named workspace both contain the same word.

### 00:10 Watch in the background

```text
log=$(mktemp "$HOME/watch.XXXXXXXX")
boxmyagent watch --id dev -- \
  sh -c 'echo guest | tee note && sleep 3' >"$log" 2>&1 &
for n in {1..3}; do sleep 1; grep guest "$log" && break; done
```

**Recorded output**

```text
guest
```

Check the log for up to three seconds. Save your local edit as soon as you see the guest message.

### 00:18 Save a conflicting local edit

```text
echo local > note
for n in {1..8}; do
  sleep 1; grep -o '^sync_conflict: \[note\]' "$log" && break
done
```

**Recorded output**

```text
sync_conflict: [note]
```

Both sides changed note. Watch reports a sync conflict and stops before overwriting either version.

### 00:27 Compare before removing the demo

```text
cat note
boxmyagent files read dev --path note
boxmyagent --json rm dev | jq -Mr .state
```

**Recorded output**

```text
local
guest
succeeded
```

Both versions survived. Save any guest edits you need before removing a real workspace.

## Send input to a running command

Wait for a Python process to signal readiness, send one line and recover its response. Linux terminal capture · 00:38

[Watch MP4](interactive.mp4) · [Recording](interactive.cast) · [Captions](interactive.vtt) · [Follow the guide](../website/pages/event-streams.md) · [Source](../website/pages/event-streams.md)

### 00:00 Open a workspace

```text
boxmyagent --json create --name inbox | jq -M '{id,state}'
```

**Recorded output**

```text
{
  "id": "sb_A",
  "state": "succeeded"
}
```

Use a direct command for interactive input. A checkout run starts with its input closed.

### 00:09 Launch the reader

```text
cmd=$(boxmyagent exec inbox --detach -- \
  python3 -u -c 'print("ready")
print("received", input())')
printf '%s\n' "$cmd"
```

**Recorded output**

```text
sb_A    generation 1    network none
cmd_A
```

Keep the detached command ID. Python flushes the readiness message before it waits for input.

### 00:16 Check readiness

```text
boxmyagent logs "$cmd"
```

**Recorded output**

```text
cmd_A    Ctrl+C detaches
ready
```

Wait for this line before writing to the command.

### 00:23 Send exactly one line

```text
printf 'hello\n' | boxmyagent stdin "$cmd" --close
boxmyagent logs "$cmd" --follow
```

**Recorded output**

```text
{}
cmd_A    Ctrl+C detaches
ready
received hello
```

Closing input ends the stream. If a reply is lost, inspect the output before considering another send.

### 00:31 Confirm the exit

```text
boxmyagent status "$cmd" | jq -M '{exit_code}'
boxmyagent --json rm inbox | jq -Mr .state
```

**Recorded output**

```text
{
  "exit_code": 0
}
succeeded
```

The reader finished successfully. Release the workspace separately.

## Reconnect without duplicate events

Save command events in SQLite and run the same reader twice without duplicating the transcript. Linux terminal capture · 00:31

[Watch MP4](streams.mp4) · [Recording](streams.cast) · [Captions](streams.vtt) · [Follow the guide](../website/pages/event-streams.md) · [Source](../website/pages/event-streams.md)

### 00:00 Read from the first event

```text
boxmyagent --json logs "$COMMAND_ID" --after-seq 0 |
  jq -r '.items[] | [.seq, .type, .stream] | join(" ")'
```

**Recorded output**

```text
1 output stdout
2 exit
```

Start at zero for the HTTP example’s command. The output and exit share one ordered sequence.

### 00:09 Save both events in SQLite

```text
python3 -B reader.py
```

**Recorded output**

```text
Saved through sequence 2
1 output stdout
2 exit
succeeded exited 0
```

The guide’s reader stores each event with its sequence. It also checks the final command status.

### 00:16 Check the saved cursor

```text
sqlite3 -batch -list -noheader "$OUTPUT_DB" \
  "SELECT seq, json_extract(body, '$.type')
   FROM events ORDER BY seq DESC LIMIT 1"
```

**Recorded output**

```text
2|exit
```

The last row is the exit event. If a command is still active, resume after the last saved sequence.

### 00:23 Open the same transcript again

```text
python3 -B reader.py
sqlite3 -batch "$OUTPUT_DB" 'SELECT count(*) FROM events'
```

**Recorded output**

```text
Saved through sequence 2
1 output stdout
2 exit
succeeded exited 0
2
```

Running the reader again leaves exactly two rows. It did not repeat the command or duplicate the output.

## Keep the report when CI fails

Collect the XML before returning the guest exit code to the CI runner. Linux terminal capture · 00:30

[Watch MP4](ci.mp4) · [Recording](ci.cast) · [Captions](ci.vtt) · [Follow the guide](../website/pages/ci.md) · [Source](../website/pages/ci.md)

### 00:00 Keep the failing test result

```text
python3 -B check_cart.py | tee before.log |
  grep -E '^(Run |Verified )'
```

**Recorded output**

```text
Run run_A
Verified 2 tests with 1 failing
```

The CI script preserves the report before it returns the expected test failure to the runner.

### 00:09 Read the saved receipt

```text
jq '{exit_code, artifact_status, cleanup_status}' \
    "$out/submission.json"
```

**Recorded output**

```text
{
  "exit_code": 1,
  "artifact_status": "saved",
  "cleanup_status": "removed"
}
```

The guest exited with code 1. Report collection and workspace cleanup both succeeded.

### 00:16 Inspect the retained evidence

```text
ls "$out/files/reports"
grep -oE '(tests|failures|errors)="[0-9]+"' \
  "$out/files/reports/tests.xml"
```

**Recorded output**

```text
tests.xml
tests="2"
failures="1"
errors="0"
```

Two tests ran. The XML shows one failed assertion and no test runner errors.

### 00:23 Check the corrected formula

```text
file=examples/first-run/tests/test_total.py
sed -i.bak 's/return sum(prices)/& + shipping/' "$file"
python3 -B check_cart.py | grep -E '^(Run |Verified )'
```

**Recorded output**

```text
Run run_B
Verified 2 tests with 0 failing
```

Adding shipping in the disposable copy produces a new run. The runner now returns zero.

## Resume a run in a second process

Send the cart tests once, save the run ID and read the failing test after the workspace is gone. Linux terminal capture · 00:32

[Watch MP4](python.mp4) · [Recording](python.cast) · [Captions](python.vtt) · [Follow the guide](../website/pages/first-python.md) · [Source](../website/pages/first-python.md)

### 00:00 Save the run ID

```text
handoff=$(mktemp -d)
python3 -B submit_cart.py "$handoff"
cat "$handoff/run.id"
```

**Recorded output**

```text
Saved run_A
run_A
```

The first Python process saves the cart run ID. The file contains the same ID the script printed.

### 00:09 Let another process finish the job

```text
python3 -B read_cart.py "$handoff"
```

**Recorded output**

```text
failed 1 removed
Failing test test_shipping
```

Exit 1 is expected. The second process reads the result after the temporary workspace is removed.

### 00:16 Read the downloaded XML

```text
cd "$handoff/download"
ls reports
grep -oE '(tests|failures)="[0-9]+"' reports/tests.xml
```

**Recorded output**

```text
tests.xml
tests="2"
failures="1"
```

The saved report covers two tests. Its failure count confirms that one assertion needs attention.

### 00:24 Find the exact failing test

```text
python3 -c 'from xml.etree import ElementTree as ET
for case in ET.parse("reports/tests.xml").iter("testcase"):
    if case.find("failure") is not None:
        print(case.get("name"))'
```

**Recorded output**

```text
test_total.CartTests.test_shipping
```

The XML identifies the shipping test. This inspection reads a local file without submitting another run.

## Test a patch with TypeScript

Modify a temporary copy of the cart and verify the saved report against its SHA-256 digest. Linux terminal capture · 00:39

[Watch MP4](typescript.mp4) · [Recording](typescript.cast) · [Captions](typescript.vtt) · [Follow the guide](../website/pages/first-typescript.md) · [Source](../website/pages/first-typescript.md)

### 00:00 Inspect the original function

```text
node --version
cart=examples/first-run/tests/test_total.py
grep "return sum" "$cart"
```

**Recorded output**

```text
v26.14.0
    return sum(prices)
```

Use Node 22.18 or newer. The original cart adds the prices but drops the shipping charge.

### 00:09 Review the change to the copy

```text
grep -A1 '^await writeFile' verify-cart.mts | fold -s -w 40
```

**Recorded output**

```text
await writeFile(join(source, file),
  before.replace('return sum(prices)',
'return sum(prices) + shipping'));
```

The TypeScript script writes the corrected formula into its temporary checkout.

### 00:16 Submit and check the run

```text
node verify-cart.mts | tee check.log | grep '^Run '
run=$(awk '/^Run / {print $2}' check.log)
boxmyagent --json status "$run" |
  jq -c '[.state,.exit_code,.cleanup_status]'
```

**Recorded output**

```text
Run run_A
["succeeded",0,"removed"]
```

The patched checkout passes with exit code zero. The controller removed its temporary workspace.

### 00:24 Compare the SHA-256 digests

```text
boxmyagent --json artifacts "$run" |
  jq -r '.items[0].hash' | cut -c1-16
shasum -a 256 "$review/download/reports/tests.xml" |
  cut -c1-16
```

**Recorded output**

```text
ae54c71167d35679
ae54c71167d35679
```

These prefixes match. The script checks the entire digest of the downloaded file against the saved hash.

### 00:32 Verify the original stayed intact

```text
grep '^Two tests' check.log
grep 'return sum' "$cart"
```

**Recorded output**

```text
Two tests passed. Report verified. Original unchanged.
    return sum(prices)
```

The TypeScript check also compared the original file byte for byte. Only its temporary copy changed.

## Retry one HTTP request safely

Guard a write with the sandbox generation, recover a receipt and read the answer after deletion. Linux terminal capture · 00:42

[Watch MP4](http.mp4) · [Recording](http.cast) · [Captions](http.vtt) · [Follow the guide](../website/pages/http-walkthrough.md) · [Source](../website/pages/http-walkthrough.md)

### 00:00 Create an offline workspace

```text
grep -A2 '^created = request' create.py
python3 -B create.py
```

**Recorded output**

```text
created = request("POST", "/sandboxes", {
    "policy": {"network": "none", "lifetime": 600}
}, status=202)
Sandbox sb_A generation 1 operation op_A
```

These examples use the HTTP guide’s helper. Keep the sandbox ID, generation and creation operation.

### 00:10 Test a mismatched generation

```text
grep -A1 '^wrong = request' guard.py | fold -s -w 58
python3 -B guard.py
```

**Recorded output**

```text
wrong = request("GET", base, generation=generation + 1,
status=412)
if wrong["error"]["code"] != "generation_changed":
generation_changed
```

A deliberately wrong generation gets HTTP 412 on a read. The test leaves the workspace intact.

### 00:18 Retry the exact same request

```text
grep -E '^(first|again) = submit' submit.py
python3 -B submit.py
```

**Recorded output**

```text
first = submit()
again = submit()
Run run_A command cmd_A
Retry run_A cmd_A
Report saved
```

The guest doubles 21. Repeating the same request key, body and generation returns the original two IDs.

### 00:27 Confirm workspace removal

```text
grep '^removed = request' remove.py | fold -s -w 58
python3 -B remove.py
```

**Recorded output**

```text
removed = request("DELETE", base, status=202,
generation=generation)
Removal operation op_B
succeeded
```

The script follows the deletion operation to success. It uses the original sandbox generation.

### 00:35 Retrieve the saved answer

```text
grep '^listing = request' download.py
python3 -B download.py
```

**Recorded output**

```text
listing = request("GET", run_path + "/artifacts")
Verified answer 42
answer.txt 2 bytes
```

The run still holds answer.txt. The script verifies its bytes and SHA-256 digest after cleanup.

## Give an editor read-only MCP access

Limit a short-lived task to two inspection tools on one sandbox, then revoke its grant. Linux terminal capture · 00:32

[Watch MP4](mcp.mp4) · [Recording](mcp.cast) · [Captions](mcp.vtt) · [Follow the guide](../website/pages/mcp.md) · [Source](../website/pages/mcp.md)

### 00:00 Select one running sandbox

```text
boxmyagent --json status "$box" |
  jq '{id, state, generation}'
```

**Recorded output**

```text
{
  "id": "sb_A",
  "state": "running",
  "generation": 1
}
```

Use the immutable ID of a disposable workspace. The inspection script requires an administrator shell.

### 00:10 Limit the editor’s permissions

```text
grep -E '^tools =|"(sandbox_ids|scopes)":' check_mcp.py
```

**Recorded output**

```text
tools = ["sandbox_status", "sandbox_list_files"]
        "sandbox_ids": [box.id],
        "scopes": ["read", "files"],
```

The script binds two tools to one sandbox and session for 15 minutes. It keeps the administrator key private.

### 00:17 List the tools and read status

```text
python3 -B check_mcp.py "$box"
```

**Recorded output**

```text
['sandbox_list_files', 'sandbox_status'] running 1
```

The MCP adapter returns two inspection tools, the running state and generation 1.

### 00:24 Confirm the grant was revoked

```text
boxmyagent --json keys list |
  jq '.items[] | select(.name | startswith("inspect-"))
      | {revoked}'
boxmyagent --json status "$box" | jq -r .state
```

**Recorded output**

```text
{
  "revoked": true
}
running
```

The inspection grant is gone. The administrator can still verify that the sandbox is running.

## Follow an agent through one tool call

Watch a model fixture run a real Linux command, read the reply and release the workspace. Linux capture · model fixture · 00:40

[Watch MP4](agent.mp4) · [Recording](agent.cast) · [Captions](agent.vtt) · [Follow the guide](../website/pages/managed-agents.md) · [Source](../sdk/python/session_smoke.py)

### 00:00 Register the local model fixture

```text
boxmyagent --json agents create < agent.json > reg.json
id=$(jq -r .id reg.json)
boxmyagent --json agents get "$id" |
  jq -c '{version, model, tools}'
```

**Recorded output**

```text
{"version":1,"model":"fixture","tools":["sandbox_run"]}
```

The fixture can call just one tool. Its sandbox command runs in a real Linux workspace.

### 00:09 Follow the session until idle

```text
sid=$(python3 -B task.py)
boxmyagent --json sessions events "$sid" --follow > log.json
boxmyagent --json sessions get "$sid" |
  jq -c '{state, steps: .usage.steps}'
```

**Recorded output**

```text
{"state":"idle","steps":2}
```

The fixture needs two turns. After the reply, the idle session still owns its workspace.

### 00:17 Inspect the tool result

```text
jq '.items[] | select(.type == "tool_result")
    | {seq, exit_code: .data.exit_code,
       output: .data.output}' log.json
```

**Recorded output**

```text
{
  "seq": 8,
  "exit_code": 0,
  "output": "proof-from-sandbox\n"
}
```

Check the guest exit code and its output before trusting the assistant’s summary.

### 00:25 Read the reply after the tool

```text
boxmyagent --json sessions events "$sid" --after-seq "$seq" |
  jq -r '.items[] | select(.type=="assistant")
         | .data.message'
```

**Recorded output**

```text
verified proof-from-sandbox
```

The saved tool sequence lets the client read the assistant’s response without another tool call.

### 00:32 Terminate and confirm cleanup

```text
python3 -B finish.py "$sid"
boxmyagent --json list | jq '.items | length'
```

**Recorded output**

```text
Cleanup succeeded
Session terminated
0
```

The script waits for termination and checks the cleanup result. The project has no active sandboxes left.

## Train a two-action policy

Explore two choices in parallel and check the learned actions against a fresh seed. Linux terminal capture · 00:33

[Watch MP4](rl-train.mp4) · [Recording](rl-train.cast) · [Captions](rl-train.vtt) · [Follow the guide](../website/pages/rl.md) · [Source](../examples/rl/train.py)

### 00:00 Launch two training workers

```text
python3 -I -B examples/rl/train.py --workers 2 \
  --trajectory evaluation.json | tee train.log |
  fold -s -w 60 | sed 's/ *$//'
```

**Recorded output**

```text
PASS RL local, learned policy [1, 0], return 2, workers 2,
deterministic replay, truncation, five cleanups
```

Run the training example in an empty project. The first two episodes use seeds 0 and 1 in separate sandboxes.

### 00:12 Choose the better action

```text
grep 'policy = ' examples/rl/train.py
grep -o 'learned policy .*]' train.log
```

**Recorded output**

```text
    policy = [max(row, key=row.__getitem__) for row in q]
learned policy [1, 0]
```

The policy maps context 0 to action 1 and context 1 to action 0. The opposite number earns a point.

### 00:19 Evaluate on seed 42

```text
jq -c '{seed, actions: [.steps[].action],
  rewards: [.steps[].reward],
  score: ([.steps[].reward] | add)}' evaluation.json
```

**Recorded output**

```text
{"seed":42,"actions":[1,0],"rewards":[1,1],"score":2}
```

The context flips after the first step. The policy earns one point twice on a seed held out of training.

### 00:26 Check completion and cleanup

```text
jq -c '.steps[-1] | {terminated,truncated}' evaluation.json
boxmyagent --json list | jq -c '{active: (.items|length)}'
```

**Recorded output**

```text
{"terminated":true,"truncated":false}
{"active":0}
```

The evaluation ended naturally. Zero active sandboxes remain after training, replay and the budget test.

## Teach a delivery agent to land exactly

See how an overshoot, a successful delivery and an exhausted step budget produce different results. Linux terminal capture · 00:40

[Watch MP4](rl-environment.mp4) · [Recording](rl-environment.cast) · [Captions](rl-environment.vtt) · [Follow the guide](../website/pages/rl-environment.md) · [Source](../website/pages/rl-environment.md)

### 00:00 Reset the delivery task

```text
python3 -B -c 'from trial import *
with SandboxEnv(client, source) as env:
    print("Starting distance", env.reset(seed=7)[0])'
```

**Recorded output**

```text
Starting distance 3
```

trial.py contains the definitions from evaluate.py. The sandbox starts three squares away on seed 7.

### 00:09 Jump on every move

```text
python3 -B -c 'from trial import evaluate
evaluate(lambda distance: "jump", 3)'
```

**Recorded output**

```text
['jump', 'jump'] -6 True False False
```

Jumping costs 1 point, then overshooting costs another 5. The task ends without a delivery.

### 00:16 Walk the last square

```text
python3 -B -c 'from trial import evaluate
def careful(distance):
    return "jump" if distance >= 2 else "walk"
evaluate(careful, 3)'
```

**Recorded output**

```text
['jump', 'walk'] 4 True False True
```

A jump leaves one square. Walking lands on the target and earns 5 points, bringing the total to 4.

### 00:24 Limit the policy to one step

```text
python3 -B -c 'from trial import evaluate, careful
evaluate(careful, 1)'
```

**Recorded output**

```text
['jump'] -1 False True False
```

The same policy runs out of steps with one square left. Truncated is true and terminated is false.

### 00:31 Run all three checks

```text
python3 -B evaluate.py
```

**Recorded output**

```text
['jump', 'jump'] -6 True False False
['jump', 'walk'] 4 True False True
['jump'] -1 False True False
```

Read each row as actions, return, terminated, truncated and delivered. The guide checks each expected result.

## Find the first changed reward

Record three days of inventory decisions, replay them, then test whether an altered reward is detected. Linux terminal capture · 00:43

[Watch MP4](rl-replay.mp4) · [Recording](rl-replay.cast) · [Captions](rl-replay.vtt) · [Follow the guide](../website/pages/rl-replay.md) · [Source](../website/pages/rl-replay.md)

### 00:00 Record a three-day episode

```text
python3 -B record.py
```

**Recorded output**

```text
1 2 3 0
2 1 -1 1
1 2 3 0
Return 5
```

The rows show units ordered, demand, reward and stock left. Seed 7 fixes the demand schedule.

### 00:10 Inspect the saved trajectory

```text
jq -c '{seed, rewards: [.steps[].reward],
  total: ([.steps[].reward] | add)}' inventory.json
```

**Recorded output**

```text
{"seed":7,"rewards":[3,-1,3],"total":5}
```

The saved trace keeps the seed and all three rewards. Adding 3, minus 1 and 3 gives a return of 5.

### 00:17 Replay in a fresh workspace

```text
python3 -B -c 'from replay_inputs import *
with SandboxEnv(client, source, max_steps=3) as env:
    verified = env.replay(trace)
    print("Verified", len(verified["steps"]), "steps")'
```

**Recorded output**

```text
Verified 3 steps
```

replay_inputs.py loads the original trace and source as in verify.py. All three transitions match.

### 00:25 Change one expected reward

```text
python3 -B -c 'from replay_inputs import *
trace["steps"][0]["reward"] += 1
with SandboxEnv(client, source, max_steps=3) as env:
    env.replay(trace)' 2>&1 | tail -1
```

**Recorded output**

```text
ValueError: replay diverged at step 1
```

This expected error proves replay detects the first difference. Only the in-memory copy changed.

### 00:33 Check a shorter step budget

```text
python3 -B verify.py &&
boxmyagent --json list | jq -c '{active: (.items|length)}'
```

**Recorded output**

```text
Verified 3 steps
replay diverged at step 1
Truncated with one day remaining
{"active":0}
```

The guide repeats both checks and caps the last episode at two steps. One day remains when it stops.

## Limit access to one sandbox

Check that a scoped tool can read one sandbox, cannot read its neighbor and loses access after revocation. Recorded test fixture · 00:31

[Watch MP4](access.mp4) · [Recording](access.cast) · [Captions](access.vtt) · [Follow the guide](../website/pages/access-control.md) · [Source](../internal/server/admission_test.go)

### 00:00 Run the isolation fixture

```text
go test -count=1 -overlay="$trace" -v ./internal/server \
  -run '^TestProjectAndTaskIsolation$' |
  sed 's/.*TRACE //' | tee "$events" |
  grep -E '^=== RUN|^--- PASS'
```

**Recorded output**

```text
=== RUN   TestProjectAndTaskIsolation
--- PASS: TestProjectAndTaskIsolation (0.04s)
```

The log-only overlay records HTTP status and target, keeping credentials out of the trace.

### 00:10 Supply the allowed tool

```text
grep '^allowed target' "$events"
grep '^target .* 200 sandbox_status' "$events"
```

**Recorded output**

```text
allowed target [sb_A]
target sb_A 200 sandbox_status
```

The read returns 200 on its assigned sandbox. Compare the target against the grant.

### 00:17 Change only the target

```text
grep '^target [^/]* 403 sandbox_status' "$events"
grep '^403 GET /commands' "$events"
```

**Recorded output**

```text
target sb_B 403 sandbox_status
403 GET /commands sandbox_output
```

The other sandbox and its command output are both denied under the same grant.

### 00:24 Revoke and check again

```text
grep '^204 DELETE /keys' "$events"
grep '^target .* 401 sandbox_status' "$events"
```

**Recorded output**

```text
204 DELETE /keys
target sb_A 401 sandbox_status
```

A 204 confirms revocation. The original target now rejects the credential with 401.

## Test a single HTTPS grant

Follow a synthetic request through a local gateway fixture. Check the exact route, the audit event and revocation. Recorded test fixture · 00:32

[Watch MP4](network.mp4) · [Recording](network.cast) · [Captions](network.vtt) · [Follow the guide](../website/pages/network-policy.md) · [Source](../internal/gateway/proxy_test.go)

### 00:00 Exercise a controlled origin

```text
go test -count=1 -overlay="$trace" -v ./internal/gateway \
  -run '^TestSecretInjectionAndRevocation$' |
  sed 's/.*TRACE //' | tee "$events" |
  grep -E '^=== RUN|^--- PASS'
```

**Recorded output**

```text
=== RUN   TestSecretInjectionAndRevocation
--- PASS: TestSecretInjectionAndRevocation (0.03s)
```

A log-only overlay shows decisions from the local TLS fixture. The gateway uses a synthetic credential.

### 00:11 Check the exact grant

```text
grep '^GET /pkg .*200' "$events"
grep '^audit ' "$events"
```

**Recorded output**

```text
GET /pkg  HTTP 200
audit allowed  generation 7
```

The allowed GET used the complete placeholder. The audit records the decision and generation.

### 00:18 Change the query or method

```text
grep '^query other=1 ' "$events"
grep '^POST /pkg ' "$events" | head -1
```

**Recorded output**

```text
query other=1  HTTP 403
POST /pkg  HTTP 403
```

Adding other=1 to the query or switching to POST takes the request outside the grant.

### 00:25 Revoke the route

```text
grep '^grants ' "$events"
grep '^GET /pkg ' "$events" | tail -1
```

**Recorded output**

```text
grants before revoke 1
grants after revoke 0
GET /pkg  HTTP 403
```

The grant count drops to zero. Check that the original GET now returns 403.

## Restore a verified checkpoint

See what an offline restore recovers, how it handles later writes and why it refuses a damaged backup. Recorded test fixture · 00:34

[Watch MP4](backup.mp4) · [Recording](backup.cast) · [Captions](backup.vtt) · [Follow the guide](../website/pages/backup-restore.md) · [Source](../internal/server/backup_test.go)

### 00:00 Run the isolated restore test

```text
go test -count=1 -overlay="$trace" -v ./internal/server \
  -run '^TestBackupRestoreIsolated$' |
  sed 's/.*TRACE //' | tee "$events" |
  grep -E '^=== RUN|^--- PASS'
```

**Recorded output**

```text
=== RUN   TestBackupRestoreIsolated
--- PASS: TestBackupRestoreIsolated (0.18s)
```

The fixture saves a checkpoint, then changes a file. A log-only overlay shows the restored state.

### 00:11 Inspect the isolated restore

```text
grep -E '^(source generation|restored)' "$events"
grep '^old credential' "$events"
```

**Recorded output**

```text
source generation 3
restored generation 4
restored state stopped
restored network none
old credential HTTP 401
```

Generation 4 is stopped and offline. A restored copy must reject the old credential.

### 00:18 Find the recovery boundary

```text
grep -E '^(checkpoint|recovered|possible)' "$events"
```

**Recorded output**

```text
checkpoint through entry 1
recovered journal entries 2
possible data loss true
```

The files cover only the first journal entry. Inspect the later write before allowing more work.

### 00:25 Reject damaged backups

```text
go test -count=1 -v ./internal/server \
  -run '^TestBackupRejectsDamage$' |
  grep -E '^(    )?--- PASS:' | sed 's/^ *//'
```

**Recorded output**

```text
--- PASS: TestBackupRejectsDamage (0.26s)
--- PASS: TestBackupRejectsDamage/controller.backup (0.04s)
--- PASS: TestBackupRejectsDamage/manifest.json (0.03s)
--- PASS: TestBackupRejectsDamage/snap_A/program (0.03s)
--- PASS: TestBackupRejectsDamage/art_A (0.04s)
--- PASS: TestBackupRejectsDamage/cmd_A-1 (0.05s)
```

Each passing case means a damaged restore was refused. Keep the original backup intact.

## Recover a fork after a crash

Compare two prior KVM crash trials. A controller restart has different consequences before and after release. Archived hardware evidence · 00:31

[Watch MP4](recovery.mp4) · [Recording](recovery.cast) · [Captions](recovery.vtt) · [Follow the guide](../website/pages/fork-recovery.md) · [Source](../proof/firecracker/restart.py)

### 00:00 Recorded evidence · KVM restart

```text
grep '^PASS precommit' crash-check.log | fold -s -w 54
```

**Recorded output**

```text
PASS precommit controller death retired both children
and preserved the original operation
```

The controller stopped before commit. On restart, the original operation survived and both children retired.

### 00:09 Check a second crash after release

```text
grep '^PASS release receipts' patched-b.log |
  fold -s -w 54
```

**Recorded output**

```text
PASS release receipts retained, both interrupted
children quarantined without replay
```

In another trial, the controller had already authorized both children. It kept their receipts after restart.

### 00:16 Inspect the missing exit

```text
grep -h '^PASS lost exit' crash-check.log patched-b.log |
  sort | uniq -c | fold -s -w 52
```

**Recorded output**

```text
   2 PASS lost exit held as unknown, unexported
generation quarantined, no replay, deletion
confirmed
```

An interrupted write can have effects despite a missing exit. Neither trial repeated the command.

### 00:23 Compare clean-workspace recovery

```text
grep -h '^PASS controller SIGKILL' \
  crash-check.log patched-b.log | fold -s -w 54
```

**Recorded output**

```text
PASS controller SIGKILL, new microVM and retained
clean workspace in 12.862s
PASS controller SIGKILL, new microVM and retained
clean workspace in 3.618s
```

Both trials recovered the confirmed file in a fresh VM. The times describe those specific restarts.

## Measure 128 overlapping jobs

Read a prior 16-vCPU Linux namespace trial with 1,000 commands, duplicate deliveries and a deliberate overflow. Archived hardware evidence · 00:34

[Watch MP4](load.mp4) · [Recording](load.cast) · [Captions](load.vtt) · [Follow the guide](../website/pages/benchmarks.md) · [Source](../proof/load/stress.py)

### 00:00 Recorded evidence · Admission

```text
file=verification.json
jq -M '.load | {sandboxes, denial, backends}' "$file"
```

**Recorded output**

```text
{
  "sandboxes": 128,
  "denial": "capacity",
  "backends": [
    "local"
  ]
}
```

A previous Linux test filled all 128 slots. One extra sandbox request was refused.

### 00:10 Measure the common interval

```text
grep '^PASS all guest' logs/isolated-cleanup.log |
  fold -s -w 54
jq -M '.load | {sandboxes, overlap_ms}' "$file"
```

**Recorded output**

```text
PASS all guest readiness markers followed by live
command checks
{
  "sandboxes": 128,
  "overlap_ms": 19779.468
}
```

The first wave deliberately waited. All 128 jobs were running together for about 19.78 seconds.

### 00:18 Read the later command times

```text
jq -M '.load.commands_after_hold' "$file"
```

**Recorded output**

```text
{
  "p50_ms": 3797.18,
  "p95_ms": 4795.36,
  "p99_ms": 4825.38,
  "samples": 872
}
```

The next 872 commands had a median of 3.80 seconds. The 95th percentile was about 4.80 seconds.

### 00:26 Check retries and cleanup

```text
jq -M '.load |
  {commands, duplicate_requests, active_after}' "$file"
```

**Recorded output**

```text
{
  "commands": 1000,
  "duplicate_requests": 128,
  "active_after": 0
}
```

Duplicate requests used the original keys. The trial checked 1,000 commands and left no active workspaces.

## Check an offline microVM

A KVM trial verified guest isolation, file copies, cold resume and the response to an interrupted export. Archived hardware evidence · 00:34

[Watch MP4](firecracker.mp4) · [Recording](firecracker.cast) · [Captions](firecracker.vtt) · [Follow the guide](../website/pages/firecracker.md) · [Source](../proof/firecracker/exercise.py)

### 00:00 Recorded evidence · Guest checks

```text
testfile=proof/firecracker/exercise.py
grep -E '^assert .*(10001|CapEff|listdir|statvfs)' \
  "$testfile"
```

**Recorded output**

```text
assert os.getuid()==os.getgid()==10001
assert int(status['CapEff'],16)==0
assert os.listdir('/sys/class/net')==['lo']
assert os.statvfs('/').f_flag & os.ST_RDONLY
```

These assertions ran inside a prior KVM guest. They check its user, capabilities, network and root mount.

### 00:10 Verify the two refusals

```text
log=archive/vm.log
grep -oE 'unsupported_fork|network_denied' "$testfile"
grep '^PASS non-root' "$log" | fold -s -w 54
```

**Recorded output**

```text
unsupported_fork
network_denied
PASS non-root PID 1 channel, restricted workload, no
egress or live-fork fallback
```

In this offline profile, live forks and public networking were disabled. The test required both refusals.

### 00:18 Check files across a cold resume

```text
grep -E '^PASS (two independent|cold)' "$log" |
  fold -s -w 54
```

**Recorded output**

```text
PASS two independent child microVMs, retained source
and idempotent fork request
PASS cold resume, forced interruption, quarantine and
original command receipt
```

Two independent file copies kept the source intact. Cold resume verified the parent file at generation 1.

### 00:26 Inspect the interrupted export

```text
grep -E 'outcome==|state=="quarantined"' "$testfile" |
  fold -s -w 54
grep '^PASS removal' "$log"
```

**Recorded output**

```text
        check(result.state=="interrupted" and
result.outcome=="unknown" and not result.retry_safe,
        check(c.sandbox(parent).state=="quarantined",
"unexported state must stay quarantined")
PASS removal of all test sandboxes
```

The command had an unknown outcome. The service quarantined its workspace until verified removal.

## Check two GPU assignments

On a single host with two A100 cards, verify device isolation, capacity refusal, reuse and cleanup. Archived hardware evidence · 00:39

[Watch MP4](gpu.mp4) · [Recording](gpu.cast) · [Captions](gpu.vtt) · [Follow the guide](../website/pages/gpu.md) · [Source](../proof/gpu/multi.py)

### 00:00 Recorded evidence · Two A100s

```text
file=core-trial.json
jq -M '.runtime |
  {gpu_count, gpu_model, driver, mig}' "$file"
```

**Recorded output**

```text
{
  "gpu_count": 2,
  "gpu_model": "NVIDIA A100-PCIE-40GB",
  "driver": "580.105.08",
  "mig": "disabled"
}
```

Inspect the saved host inventory. These results apply only to the machine tested.

### 00:10 Test the third request

```text
jq -r '.observations[]' "$file" |
  grep 'third GPU' | fold -s -w 56
```

**Recorded output**

```text
PASS third GPU refused and CPU-only sandbox saw no
NVIDIA nodes
```

Two GPU jobs held both cards. A CPU sandbox could still run and saw no NVIDIA devices.

### 00:17 Measure independent work

```text
jq -r '.observations[]' "$file" | grep 'overlap'
jq -M '{workload_overlap_seconds}' "$file"
```

**Recorded output**

```text
PASS exclusive concurrent CUDA workloads, 14.294s overlap
{
  "workload_overlap_seconds": 14.294
}
```

The timing covers overlapping guest workloads on distinct cards, including waits between probes.

### 00:25 Release one card

```text
jq -r '.observations[]' "$file" | grep 'card reuse'
```

**Recorded output**

```text
PASS exact card reuse and stable sibling assignment
```

The replacement got the released card while the other workspace kept its original assignment.

### 00:32 Check both cards and cleanup

```text
jq -r '.observations[-2:][]' "$file" | fold -s -w 56
```

**Recorded output**

```text
PASS both cards in one job, 128 CUDA values per card,
non-GPU denial and cleanup
PASS no remaining sandbox containers or workspaces
```

One job used both GPUs. The trial checked 128 CUDA results per card, denied a restricted key and cleaned up.

## Verify a two-node workspace

A two-node Kubernetes trial checked project isolation, separate storage and recovery after a control link failed. Archived results + local fixture · 00:35

[Watch MP4](kubernetes.mp4) · [Recording](kubernetes.cast) · [Captions](kubernetes.vtt) · [Follow the guide](../website/pages/kubernetes.md) · [Source](../website/pages/kubernetes.md)

### 00:00 Recorded evidence · Two nodes

```text
logs=archive
grep -m1 '^PASS admitting' "$logs/kube-final.log" |
  fold -s -w 55
grep '^PASS competing' "$logs"/*preflight2.log | fold -s -w 50
```

**Recorded output**

```text
PASS admitting both approved shapes, rejecting 29
changes via server dry-run
PASS competing writer refused by scheduler for
ReadWriteOncePod
```

Both projects admitted the expected requests and rejected 29 changes. The scheduler denied a second writer.

### 00:11 Inspect the independent volumes

```text
grep -E '^PASS (application workflow|15 )' \
  "$logs/kube-final.log" | fold -s -w 54
```

**Recorded output**

```text
PASS application workflow, two-node placement,
independent volumes, cold resume and cleanup
PASS 15 independent receipts, empty project namespaces
```

In the recorded trial, a parent and two children had separate volumes. All 15 release checks passed.

### 00:18 Run the local resume check

```text
python3 -B -m unittest discover -s proof/kubernetes \
  -k test_cold_resume 2>&1 | grep -v '^--'
```

**Recorded output**

```text
.
Ran 1 test in 0.006s

OK
```

This portable test checks that only the Pod and instance rotate. The claim, volume and generation must stay.

### 00:26 Verify the interrupted write

```text
grep -E 'dropped packets|generation 2|partition-time' \
  "$logs/partition.log" | fold -s -w 56
```

**Recorded output**

```text
PASS isolated worker control channels while writing,
original Pod only, dropped packets 43
PASS original command interrupted and unknown,
generation 2 only after proof, retained claim and
exactly one durable receipt, stale request refused
PASS partition-time write recovered once
```

The recorded trial dropped 43 packets. Recovery waited for independent proof and kept one copy of the write.

## Reproduce a pull conflict

Turn an unexpected file change into a small regression test and a reviewable contribution. Recorded test fixture · 00:24

[Watch MP4](contribute.mp4) · [Recording](contribute.cast) · [Captions](contribute.vtt) · [Follow the guide](../website/pages/contributing.md) · [Source](../internal/cli/files_test.go)

### 00:00 Isolate the changed preview

```text
go test -count=1 -v -overlay="$trace" ./internal/cli \
  -run '^TestRejectUnapprovedPull$' | tee "$log" |
  sed -n 's/.*TRACE response path /path /p'
```

**Recorded output**

```text
path a
path b
```

This test logs the proposed path and the later response. Only file a was approved.

### 00:09 Verify the local result

```text
sed -n 's/.*TRACE result //p' "$log"
grep '^--- PASS:' "$log"
```

**Recorded output**

```text
stat b: no such file or directory
--- PASS: TestRejectUnapprovedPull (0.02s)
```

The client refused the changed path. Check the filesystem too, so a partial write cannot pass unnoticed.

### 00:16 Check rollback separately

```text
go test -count=1 -v -overlay="$trace" ./internal/cli \
  -run '^TestInstallRollback$' |
  sed -n -e 's/.*TRACE retained //p' -e '/^--- PASS/p'
```

**Recorded output**

```text
a = "original"
z = "do not replace"
--- PASS: TestInstallRollback (0.01s)
```

The first file returns to its original contents. Include both regression tests in the review.
