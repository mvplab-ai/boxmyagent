# Run Firecracker microVMs

Use a dedicated Linux x86-64 host with KVM to run isolated, offline commands. Start with independent files-only forks. Enable live cloning separately if a workload needs to continue from a running process.

## Check the host

Use a disposable machine and trusted workloads with synthetic inputs. The controller and privileged supervisor run on the same host. Each microVM boots a read-only root, uses a private writable ext4 workspace and has no guest network interface. The controller transfers verified files over a private vsock channel. Suspend and resume use a cold boot in both modes.

| Component | Requirement |
| --- | --- |
| Host | Linux x86-64, read/write access to `/dev/kvm` for the supervisor, cgroup v2, systemd, util-linux and e2fsprogs |
| Build tools | Go 1.26.12 or later, CGO, a C compiler, Make, Python 3.11 or later, skopeo and umoci |
| Hypervisor | A matching, verified pair of statically linked Firecracker and jailer binaries |
| Guest kernel | Uncompressed `vmlinux` with built-in ext4, devtmpfs automount, procfs, sysfs, virtio block, MMIO, vsock, Unix sockets and serial console |
| Live forks | Guest cgroup v2 freezer and `cgroup.kill`, `clone3` with `CLONE_INTO_CGROUP`, ACPI and VMGenID notifications |
| Storage | Encrypted local storage for the controller mirror, checkpoints, per-VM disks and temporary memory snapshots |

Reserve three simultaneous VM slots for the files test, four for the live restart tests and five for the four-child live demonstration. Default supervisor ceilings are eight slots and 8192 MiB aggregate guest RAM. Each VM accepts 1–4 vCPUs, 128–4096 MiB RAM and a 64–16384 MiB workspace. Leave capacity for the host and snapshot staging.

## Build the controller and guest

As an ordinary user, build from the source root on Linux amd64.

```sh
set -eu
go mod download
go mod verify
CGO_ENABLED=1 make all
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false \
  -o bin/boxmyagent-vmguest ./cmd/vmguest
go test -race ./cmd/vmguest ./internal/microvm ./internal/server
python3 -B -m unittest discover -s proof/firecracker -v
```

The local tests cover protocol and recovery behavior. Run the host checks below as the administrator on the actual KVM machine. The preflight reports `full_fork_enabled=false` because it checks prerequisites without activating cloning.

```sh
python3 -I -B proof/fork.py --check
```

## Separate controller and supervisor privileges

Use an unprivileged account named `boxmyagentctl` with a private writable home, a unique UID of at least 1000 and no administrative or Docker privileges. Reserve unused UIDs and GIDs 58001–58008 for the jailers. Change the supervisor's `--uid` and `--slots` together if the default range is occupied.

In a root Bash shell, use a reviewed, administrator-controlled copy of the source and build artifacts. Set `FIRECRACKER`, `JAILER` and `VMLINUX` to absolute paths whose hashes you have verified against trusted release records. The example expects a fresh installation directory.

```bash
set -euo pipefail
umask 077
BASE=/opt/boxmyagent-fc
test ! -e "$BASE"
test ! -L "$BASE"
test "$(id -u boxmyagentctl)" -ge 1000
install -d -m 0755 "$BASE" "$BASE/bin" "$BASE/proof" "$BASE/proof/firecracker" \
  "$BASE/sdk" "$BASE/sdk/python"
install -m 0755 "$FIRECRACKER" "$BASE/firecracker"
install -m 0755 "$JAILER" "$BASE/jailer"
install -m 0600 "$VMLINUX" "$BASE/vmlinux"
install -m 0755 bin/boxmyagentd bin/boxmyagent bin/boxmyagent-vmguest "$BASE/bin/"
install -m 0644 proof/firecracker/{supervisor,exercise,restart,live,reuse}.py "$BASE/proof/firecracker/"
install -m 0644 sdk/python/boxmyagent.py "$BASE/sdk/python/"
```

## Build and pin the root disk

In the same root shell, set `PYTHON_IMAGE` to a reviewed Linux amd64 Python image pinned by repository and SHA-256 digest. Use a merged `/usr` image where `/sbin` points to `usr/sbin`. It needs a shell, Python 3 and the utilities `cat`, `sleep` and `sync`. Exclude host credentials, checkout files and configuration from the guest.

```bash
(
  [[ "$PYTHON_IMAGE" =~ ^[a-z0-9._/:-]+@sha256:[a-f0-9]{64}$ ]]
  tmp=$(mktemp -d)
  trap 'rm -rf -- "$tmp"' EXIT
  skopeo copy --override-arch amd64 --override-os linux \
    "docker://$PYTHON_IMAGE" "oci:$tmp/oci:guest"
  umoci unpack --image "$tmp/oci:guest" "$tmp/tree"
  root="$tmp/tree/rootfs"
  chmod 0755 "$root"
  for dir in proc dev sys run tmp workspace usr usr/sbin; do
    test ! -L "$root/$dir"
    install -d -m 0755 "$root/$dir"
  done
  test "$(readlink "$root/sbin")" = usr/sbin
  install -m 0755 "$BASE/bin/boxmyagent-vmguest" "$root/usr/sbin/boxmyagent-vmguest"
  test -x "$root/sbin/boxmyagent-vmguest"
  test -x "$root/bin/sh"
  test -x "$root/usr/local/bin/python3" || test -x "$root/usr/bin/python3"
  mkfs.ext4 -q -F -m 0 -d "$root" "$tmp/root.ext4" 512M
  e2fsck -fn "$tmp/root.ext4"
  install -m 0600 "$tmp/root.ext4" "$BASE/root.ext4"
)
sum=$(sha256sum "$BASE/root.ext4" | cut -d' ' -f1)
printf '{"python-tests":"sha256:%s"}\n' "$sum" >"$BASE/images.json"
chmod 0644 "$BASE/images.json"
```

Increase the 512 MiB image size if the reviewed root does not fit. The sole alias in `images.json` must pin the final ext4 bytes. Recompute it after every rebuild.

## Start in files-only mode

Run the supervisor as root. Keep this shell available to switch modes later. The example limits the lab unit to 40 minutes. Adjust the resource and time budgets for your machine.

```bash
start_supervisor() {
  systemd-run --unit=boxmyagent-fc --collect --property=KillMode=control-group \
    --property=CPUQuota=350% --property=MemoryMax=10G --property=TasksMax=1024 \
    --property=RuntimeMaxSec=2400 \
    /usr/bin/python3 -I -B "$BASE/proof/firecracker/supervisor.py" \
    --controller-uid "$(id -u boxmyagentctl)" \
    --firecracker "$BASE/firecracker" --jailer "$BASE/jailer" \
    --kernel "$BASE/vmlinux" --rootfs "$BASE/root.ext4" "$@"
}
start_supervisor --slots 8
journalctl -u boxmyagent-fc --no-pager -n 8
cat "$BASE/images.json"
```

Wait for `ready` and compare its digest with the image map. The controller and supervisor verify each other's Unix peer identities. Keep `/run/boxmyagent-fc/control.sock` at mode 0600. Never forward it or mount it in a guest.

In a second shell as `boxmyagentctl`, initialize a fresh project once and start the loopback API. Keep this shell available for the next phase.

```sh
umask 077
BASE=/opt/boxmyagent-fc
export PATH="$BASE/bin:$PATH"
STATE="$HOME/boxmyagent-fc-check"
mkdir -m 0700 "$STATE" &&
  boxmyagentd init --project demo --data "$STATE/data" \
    --master-key "$STATE/master" >"$STATE/admin.key"
```

```sh
start_controller() {
  boxmyagentd serve --backend firecracker --listen 127.0.0.1:8787 \
    --data "$STATE/data" --master-key "$STATE/master" \
    --firecracker-socket /run/boxmyagent-fc/control.sock \
    --images "$BASE/images.json" --image python-tests "$@"
}
start_controller --dev
```

The Firecracker profile requires loopback, explicit `--dev`, a private supervisor socket and exactly one approved image. Leave `--verified-egress`, `--gpu-proof` and `--kubernetes` unset.

## Verify file isolation and restart

Use another shell as the same unprivileged account. The exercise requires an empty disposable project. It checks guest restrictions, separate files in two children, duplicate request handling, cold resume, interruption and cleanup.

```sh
BASE=/opt/boxmyagent-fc
export PATH="$BASE/bin:$PATH"
export BOXMYAGENT_URL=http://127.0.0.1:8787
BOXMYAGENT_API_KEY=$(cat "$HOME/boxmyagent-fc-check/admin.key")
export BOXMYAGENT_API_KEY
boxmyagent doctor
python3 -I -B "$BASE/proof/firecracker/exercise.py" --disposable-project demo
boxmyagent list
```

Confirm that the project is empty. Stop the controller with Ctrl-C and leave the supervisor running. In the client shell, run the restart test. It creates its own controller, interrupts it during a write and checks that the clean workspace recovers while the uncertain command stays quarantined without replay.

```sh
export TMPDIR="$HOME/boxmyagent-fc-check"
python3 -I -B "$BASE/proof/firecracker/restart.py" \
  --images "$BASE/images.json" --socket /run/boxmyagent-fc/control.sock
```

## Enable live forks explicitly

Proceed only after the previous checks pass and all guests are gone. A live fork duplicates the running command tree, including in-memory secrets, buffered input and open file state. Keep branches inside a single trust boundary. See [files versus live forks](files-vs-live.md) to choose the right mode.

In the root shell, stop the old supervisor. Confirm the scratch directory contains no active jails before starting the live profile.

```bash
systemctl stop boxmyagent-fc
find /var/lib/boxmyagent-fc -mindepth 1 -maxdepth 1 ! -name .retired -print
```

If the search returned no entries, run the following in the root shell and wait for the new ready line.

```bash
start_supervisor --slots 8 --live-fork
journalctl -u boxmyagent-fc --no-pager -n 8
```

In the controller shell, use the same project, master key and image map.

```sh
start_controller --dev --live-fork
```

In the client shell, check that the Firecracker backend now reports `available` and `full_fork` as true and `egress` as false. Keep the project empty before each trial.

```sh
(
  set -eu
  boxmyagent --json doctor
  python3 -I -B "$BASE/proof/firecracker/reuse.py" --disposable-project demo
  for children in 1 2 4; do
    python3 -I -B "$BASE/proof/firecracker/live.py" \
      --disposable-project demo --count "$children"
  done
  boxmyagent list
)
```

Require successful removal of every branch. The [running Python example](live-forks.md) explains the memory witness and independent inputs. Before admitting work, stop the API and run both [controller interruption tests](fork-recovery.md) while the live supervisor is still active. A failed capture or uncertain release can disable new live requests. Inspect the existing operation and each command before retrying.

## Authorize a live fork

Use a project-wide principal with `read`, `create`, `exec`, `fork` and `export`. A terminal session also requires `terminal`. Tool-scoped keys, sandbox-scoped keys and managed agent sessions cannot request live copies.

With the live service running, set `BOX_ID` to an offline parent's immutable ID. The parent must have an active foreground command and no network grants or GPUs.

```sh
boxmyagent --json status "$BOX_ID"
boxmyagent --json fork "$BOX_ID" --mode full --count 2
```

Keep the operation ID. Check the decision and each release acknowledgment. Each child gets a fresh command ID, its own output cursor and the original absolute deadline. For idle workspaces, use `--mode files` instead. The controller never silently substitutes a files-only copy for a live request.

## Retire the test installation

After all controllers have stopped, run `unset BOXMYAGENT_API_KEY BOXMYAGENT_URL TMPDIR` in the client shell. Inspect the host as root.

```sh
systemctl stop boxmyagent-fc
find /var/lib/boxmyagent-fc -mindepth 1 -maxdepth 1 ! -name .retired -print
pgrep -x firecracker || true
pgrep -x jailer || true
```

Expect no jails or processes. Preserve `.retired` because it records identities that must never start again. If anything is still running, quarantine the host and reconcile ownership before reusing storage. Dispose of the test host, private disks and temporary controller credentials after confirmed cleanup.
