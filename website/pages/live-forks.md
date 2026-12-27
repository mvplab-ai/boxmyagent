# Fork a running Python sandbox

A live fork lets you send different inputs to copies of the same running process. This exercise loads a Python index once, pauses for input, then continues in the parent and two independent Firecracker guests. You’ll verify that memory and file positions survived while each branch wrote its own result.

## Check the host and credentials

Complete the [Firecracker setup](firecracker.md) first. The live path requires a dedicated x86-64 Linux host with KVM, an approved guest image and a kernel with cgroup v2, VMGenID and vsock support. Enable `--live-fork` on both the supervisor and the loopback controller. The default profile provides [files-only forks](files-vs-live.md).

Use the unprivileged controller account and an empty disposable project. The scripts require the project’s administrator key, an explicit IPv4 loopback URL and Python 3 inside the guest. Keep the key on the client. Use synthetic inputs because copies inherit data already present in process memory.

The following commands assume the example installation and credentials from the host guide. Adapt the paths if your operator chose a different location.

```sh
set -eu
base=/opt/boxmyagent-fc
export PATH="$base/bin:$PATH"
export BOXMYAGENT_URL=http://127.0.0.1:8787
BOXMYAGENT_API_KEY=$(cat "$HOME/boxmyagent-fc-check/admin.key")
export BOXMYAGENT_API_KEY
boxmyagent --json doctor
boxmyagent --json list
```

Check that the project is `demo`, the Firecracker entry reports `available` and `full_fork` as true, `egress` is false and the sandbox list is empty. If you chose another disposable project at initialization, use its name in the commands below.

## Start with two children

Reserve room for three simultaneous VMs. The exercise requests one vCPU, 384 MiB of RAM and a 256 MiB workspace per VM. The host also needs room for the root images, memory snapshots and staging files. Run the reuse check first to catch problems with background processes left by earlier commands.

```sh
python3 -I -B "$base/proof/firecracker/reuse.py" --disposable-project demo
python3 -I -B "$base/proof/firecracker/live.py" --disposable-project demo --count 2
boxmyagent list
```

The first script runs 12 commands in one VM. Four leave descendants that must disappear before the next command. The second script creates a new parent, launches Python and waits for its first output. It submits a full fork, waits for the operation and repeats the identical request with the original key to confirm that it returns the same operation ID.

A successful run prints these checks, with the elapsed time from your host in the second line.

```text
PASS booted offline microVM
PASS committed 2 staged children in …s
PASS preserved PID, random memory, open file offsets and index across independent stdin and logs
PASS all live branches removed
```

![Python builds a 6,000-entry index, chooses a random value and opens a file. After capture, the parent and two children retain that memory and the file offset. Queries 300, 301 and 302 then produce distinct file contents.](figures/live-branches.svg)
The common random value and open file position show what survived capture. The different suffixes show branch isolation.

## How do you know Python kept running?

Before capture, the interpreter builds 6,000 lookup entries, generates a random 24-byte value, opens a file named `result`, writes `start:` and flushes it. The file stays open while Python waits for a query. Starting a fresh interpreter could produce the same guest PID, so the test checks the random value, index and file state as well.

| Process | Input after capture | Final contents of result | Output lines |
| --- | --- | --- | --- |
| Parent | 300 | `start:300` | Two, including the initial marker |
| First child | 301 | `start:301` | One |
| Second child | 302 | `start:302` | One |

The script verifies the lookup against the SHA-256 digest of each query. Each child retains its guest PID and the original random value, receives a fresh command ID linked to the parent and starts with an empty output stream. Reading each file back independently checks that later writes did not cross branches.

## Fork your own waiting command

Use a running sandbox whose foreground command has already signaled readiness. Set `BOX` to that sandbox’s ID. The example above removes its test sandboxes, so choose a separate workload for this step.

```sh
boxmyagent --json fork "$BOX" --mode full --count 2
```

The CLI waits for completion. Save `operation_id` and inspect `operation.commands`. Each entry maps a child sandbox and command to its parent command. Check `released` on every entry before sending input. With `CHILD_COMMAND` set to one child’s command ID, this example submits one line to a waiting interpreter.

```sh
printf '301\n' | boxmyagent stdin "$CHILD_COMMAND" --close
boxmyagent logs "$CHILD_COMMAND" --follow
boxmyagent --json status "$CHILD_COMMAND"
```

Choose the input your program expects. The controller temporarily refuses input during capture. Each child inherits the original absolute deadline, so prepare the inputs in advance. Use the [CLI guide](cli.md) to inspect and remove your own workspaces after collecting the results.

## Limits and interrupted work

Full forks accept one to four children. They require an active offline command and project-wide read, create, exec, fork and export permissions. Terminal commands also need terminal permission. Managed sessions, scoped task keys and GPU workloads cannot use this mode.

If a check fails, keep the operation ID and inspect `boxmyagent list` before running another test. Follow [fork recovery](fork-recovery.md) for missing release confirmations or uncertain commands. Once finished, clear the test credentials from your shell.

```sh
unset BOXMYAGENT_API_KEY BOXMYAGENT_URL
```
