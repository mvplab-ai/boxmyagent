# Phase 1A · Offline Firecracker trial

For the regular CLI, SDK, command and workspace workflows, use the [offline Firecracker service guide](firecracker/README.md). That service uses a different guest with a read-only root and a writable data disk. The trial below tests live cloning of a fixed workload.

This fixture exercises real Firecracker APIs on a disposable Linux x86-64 host. It never changes the service's capability flags. A missing prerequisite, an incomplete snapshot or a failed assertion exits nonzero. Keep live fork disabled until independent host-specific qualification and service integration.

## Portable checks

Run these commands from the module root with Python 3.11+, Go 1.26.12+ and a C compiler for the SQLite driver.

```sh
python3 -B -m unittest discover -s proof -v
go test -race ./proof/...
go test -race -count=1 -run Fork ./internal/server
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go vet ./proof/guest
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./proof/guest
python3 -B proof/fork.py --check
```

The portable suite builds the private Go controller helper and tests all ten scenarios with simulated guest operations. It uses real child processes, controller SQLite transactions, disk copies and Unix sockets. These runs cannot qualify KVM. The build script requires e2fsck and checks the ext4 image before publication. The last command is a separate hardware preflight. It checks platform, access to the KVM character device, KVM API version, cgroup v2 and host utilities. It fails on macOS and Linux ARM by design.

On a Mac with the local Podman machine and cached Go build image, `make verify-fork` builds the helper inside Linux and repeats the portable suite there. This covers SQLite decisions and recovery. It leaves VM execution disabled.

## Prepare a disposable test machine

Use a patched, dedicated Linux x86-64 host with cgroup v2, at least 3 GiB of free space on an encrypted local scratch volume, and read/write access to `/dev/kvm`. The reference design targets four cores, 16 GiB RAM and 100 GB SSD. Arrange host CPU, RAM and I/O limits for the entire test scope. Supply an unused UID/GID range of three starting at 58001, or set `--uid`. Reserve the host during the run. The supervisor uses root for the Firecracker jailer and isolated network namespaces. Review the code and inputs before running it. Do not use production resources or credentials.

Required tools are Python 3.11+, Go 1.26.12+, util-linux, e2fsprogs, a matching statically linked Firecracker and jailer pair, and a compatible uncompressed guest vmlinux. Verify the binaries against your reviewed release hashes before installing. The fixture does not download software. Use a current patched Linux 6.1 guest with built-in ext4, devtmpfs with automount, procfs, sysfs, virtio block and MMIO, virtio vsock, Unix sockets, ACPI, VMGenID, printk, cgroup v2 with freezer and cgroup.kill, and serial console. The reseed check expects the Linux 6.1 VM fork notification in the kernel log. A missing or changed notice fails closed. See the [Firecracker host guide](https://github.com/firecracker-microvm/firecracker/blob/main/docs/getting-started.md), [jailer contract](https://github.com/firecracker-microvm/firecracker/blob/main/docs/jailer.md), [snapshot and VMGenID documentation](https://github.com/firecracker-microvm/firecracker/blob/main/docs/snapshotting/snapshot-support.md), [Linux 6.1 reseed implementation](https://github.com/torvalds/linux/blob/v6.1/drivers/char/random.c) and [vsock protocol](https://github.com/firecracker-microvm/firecracker/blob/main/docs/vsock.md).

Build the fixture and the host helper as an ordinary user on Linux x86-64. The helper needs CGO and the same Go module versions as the server. Copy the reviewed helper to the private trial directory alongside the fixture. If the Linux filesystem host lacks Go, pass a trusted, cross-built static linux/amd64 init as the optional second absolute argument to `proof/build-guest.sh`. The [Linux verification script](../scripts/verify-linux.sh) demonstrates this path and compares the extracted executable byte-for-byte. Use a fresh output path. The image contains a static init plus test processes, without a package manager, network tools, API keys or shell.

```sh
CGO_ENABLED=1 go build -trimpath -o "$PWD/forkctl" ./proof/forkctl
proof/build-guest.sh "$PWD/fixture.ext4"
e2fsck -fn "$PWD/fixture.ext4"
debugfs -R 'stat /sbin/init' "$PWD/fixture.ext4"
```

Place reviewed files in a private, root-owned directory such as `/opt/boxmyagent-proof`. Use absolute paths, regular files, no symlinks or group/world writes. Give the executable files mode 0755 and other files 0600. Use a separate private scratch directory on the encrypted volume. As root on the disposable host, run the following with a trusted PATH.

```sh
set -eu
umask 077
cd /opt/boxmyagent-proof
sha256sum firecracker jailer vmlinux fixture.ext4 fork.py forkctl
python3 -I -B fork.py --check
python3 -I -B fork.py --firecracker "$PWD/firecracker" --jailer "$PWD/jailer" \
  --kernel "$PWD/vmlinux" --guest "$PWD/fixture.ext4" --controller "$PWD/forkctl" \
  --work-dir "$PWD/scratch" > evidence.jsonl
```

The default run creates ten short-lived VM groups sequentially. Supply a repeatable `--case` to narrow a run. The expected command deadline is 45 seconds from group creation. Adjust with `--deadline` between 15 and 120 seconds. The success and both hook cases wait until the original deadline. Keep the evidence file, input hashes, fixture revision and host build with the trial record. Collect failures as well as passes. The script leaves the evidence file in place. On unexpected supervisor termination, quarantine the disposable machine and verify all jailer processes and scratch volumes before reuse.

## Controller and guest responsibilities

The supervisor owns the jailers, source files, vsock connections and fault injection. It invokes `forkctl` through private pipes. The helper starts a new process for each transition and opens the controller's normal SQLite project store under a fresh, private scratch directory. It has no network listener. Never use an existing service directory for the test.

The controller reserves two offline children, gives each command a distinct ID and cursor, and retains its parent mapping and absolute deadline. It checks the four snapshot component digests, file identities, original task set, writer, VM reseed evidence and the parent's release acknowledgment. The decision for the entire group is durable before either child release is permitted. Only a still-frozen, matching child may receive the original permit on retry. After an acknowledgment is lost, the guest's retained witness digest confirms whether the release already happened. Generic service restart refuses to adopt a live trial. Backup restoration discards all release authority.

## Reading the evidence

For each trial the supervisor starts three jailers with distinct unprivileged identities, separate network namespaces and no guest NIC. The parent boots on two private writable ext4 images. The controller records reservations, freezes a foreground counter, a background Unix service with an active writer and a worker in a dedicated guest cgroup. PID 1 queues the worker's job **after** freezing. It then pauses the VM, takes a full memory and device snapshot, and copies the drained disks before resuming. Each child gets independent, digest-checked copies of all four components. The supervisor retains process handles and receipt listeners while the controller process exits at the chosen fault point. Recovery reads the SQLite decision twice without creating replacements.

| Case | Evidence required |
| --- | --- |
| second-disk | Hold the parent paused for 6.2 seconds, exceeding three two-second probe intervals. A forced destination collision prevents the second disk copy. Resume, reconnect, thaw once and remove incomplete state. |
| second-disk-restart | Repeat the same failed copy. Persist the failure, resume the VM, then exit the controller before thaw. Recovery must find an incomplete bundle with no manifest, confirm the original parent identity, command cursor, task set, worker marker, writer and reseed count, then release once inside ten seconds. |
| before-thaw | Exit the controller after resume. Recover the same parent cursor within ten seconds. |
| child-two | Remove a workspace image after staging child one. Refuse the incomplete restore, discard both jails and clear reservations. |
| before-commit | Terminate the controller with two staged guests. No child sends a receipt. |
| after-commit, first-released | Recover from a durable commit with zero or one releases. Release only pending children and verify one receipt per branch. |
| success | Verify independent counter progress, RAM markers, local PIDs, command IDs, input echoes, output cursors, distinct disk writes and death of the complete workload cgroup at the inherited deadline. |
| hook, bad-hook | Check the guest callback result separately from workload progress and branch readiness. |

A dedicated guest-to-host vsock port reports every pending job to an append-only recorder. The recorder labels each receipt by its source socket and retains duplicate attempts. Before connecting, each worker reads a branch-specific release witness written into its private root just before thaw. The controller records child witnesses with the durable commit. Missing witnesses never prevent a send. The recorder rejects early or delayed writes, mismatched branches and changes to the worker’s RAM-only marker. The supervisor also checks the exact foreground, service and worker PID set in the frozen cgroup before capture and each staged child release or abort. The fixture tests copied process state with synthetic data. Credential inheritance is outside this offline fixture, which has no grants. RAM markers must match the parent before capture. A child must also report a new kernel reseed event, a distinct host-assigned identity, an empty output cursor and a frozen writer until release. Every trial requires an explicit `cleaned` record and exit status zero. `full_fork_enabled` stays false.

## Scope

The fixture uses a writable copy of a minimal root filesystem and a test-only vsock JSON protocol. It verifies the isolated decision protocol and supervisor restart. For a running command in the regular service, use the [live process acceptance](firecracker/README.md#live-process-forks). Neither procedure qualifies public deployment or arbitrary saved snapshots. Performance guidance requires repeated workload-specific measurements.
