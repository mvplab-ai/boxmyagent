# Firecracker service qualification

Use a disposable, dedicated Linux x86-64 KVM host and trusted workloads. This mode runs the normal controller, CLI and SDK against jailed microVMs. Each instance has a read-only root, a fresh writable ext4 workspace and no guest network interface. The controller imports and exports verified workspace files over a private vsock channel.

The default profile copies files only. [Live process forks](#live-process-forks) require two explicit switches on a qualified, disposable installation. Suspend and resume use a cold boot in both profiles. The [separate controller proof](../README.md) exercises a fixed counter workload and its own guest image. Keep public access, GPU allocation and outbound networking disabled on these VMs.

## Build the host and guest binaries

Use Go 1.26.12+ with a C compiler for the SQLite controller. From the module root on a trusted Linux amd64 build machine, run as an ordinary user.

```sh
set -eu
go mod verify
make all
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath \
  -o bin/boxmyagent-vmguest ./cmd/vmguest
go test -race ./cmd/vmguest ./internal/microvm ./internal/server
python3 -B -m unittest discover -s proof/firecracker -v
```

The Python tests use local socket pairs and simulated VM lifetimes. The live checks below require a host with `/dev/kvm`, cgroup v2, systemd, Python 3.11+, util-linux and e2fsprogs. Use encrypted local storage with room for the controller mirror, checkpoints and a root, kernel and workspace copy per concurrent VM. Allow at least three simultaneous VMs for the file-fork test.

## Prepare a dedicated host

Only the administrator prepares images and runs the supervisor. Use a separate unprivileged Linux account for the controller, illustrated here as `boxmyagentctl`. It must have its own UID of 1000 or above, a writable private home and no administrator or container-engine privileges. Reserve unused UIDs and GIDs 58001 through 58008 for the jailers, or choose a different unused range with `--uid` and `--slots`.

Follow the [kernel and jailer prerequisites](../README.md#prepare-a-disposable-test-machine). Verify the matching Firecracker and jailer release hashes, the uncompressed compatible guest kernel and your controller build before installation. Do not use symlinks or group/world-writable paths for supervisor assets.

The following Bash examples run as root from a reviewed copy of the module. Supply absolute paths in `FIRECRACKER`, `JAILER` and `VMLINUX`. Use a fresh installation path.

```bash
set -euo pipefail
umask 077
base=/opt/boxmyagent-fc
test ! -e "$base"
test -c /dev/kvm
test -r /sys/fs/cgroup/cgroup.controllers
id boxmyagentctl
install -d -m 0755 "$base" "$base/bin" "$base/proof" "$base/proof/firecracker" \
  "$base/sdk" "$base/sdk/python"
install -m 0755 "$FIRECRACKER" "$base/firecracker"
install -m 0755 "$JAILER" "$base/jailer"
install -m 0600 "$VMLINUX" "$base/vmlinux"
install -m 0755 bin/boxmyagentd bin/boxmyagent bin/boxmyagent-vmguest "$base/bin/"
install -m 0644 proof/firecracker/{supervisor,exercise,restart,live,reuse}.py "$base/proof/firecracker/"
install -m 0644 sdk/python/boxmyagent.py "$base/sdk/python/"
```

Build a clean guest filesystem with `skopeo` and `umoci`. Set `PYTHON_IMAGE` to a reviewed, digest-pinned Linux amd64 Python image reference such as `docker.io/library/python@sha256:<64 lowercase hex digits>`. Require a non-root-readable shell and core utilities including `sync`, `cat` and `sleep`, plus `python3` on the guest PATH. Never package controller configuration, project files, keys or the host socket. Image acquisition happens on the build host.

```bash
[[ "$PYTHON_IMAGE" =~ ^[a-z0-9._/:-]+@sha256:[a-f0-9]{64}$ ]]
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
skopeo copy --override-arch amd64 --override-os linux \
  "docker://$PYTHON_IMAGE" "oci:$tmp/oci:guest"
umoci unpack --image "$tmp/oci:guest" "$tmp/tree"
root="$tmp/tree/rootfs"
chmod 0755 "$root"
for dir in proc dev sys run tmp workspace; do
  test ! -L "$root/$dir"
  install -d -m 0755 "$root/$dir"
done
install -m 0755 "$base/bin/boxmyagent-vmguest" "$root/usr/sbin/boxmyagent-vmguest"
test -x "$root/sbin/boxmyagent-vmguest"
test -x "$root/bin/sh"
test -x "$root/usr/local/bin/python3" || test -x "$root/usr/bin/python3"
mkfs.ext4 -q -F -m 0 -d "$root" "$tmp/root.ext4" 512M
e2fsck -fn "$tmp/root.ext4"
install -m 0600 "$tmp/root.ext4" "$base/root.ext4"
sum=$(sha256sum "$base/root.ext4" | cut -d' ' -f1)
printf '{"python-tests":"sha256:%s"}\n' "$sum" >"$base/images.json"
chmod 0644 "$base/images.json"
```

This layout assumes a merged `/usr` root tree with a relative `/sbin` link to `usr/sbin`. Adapt the installation path to your reviewed image so that the kernel resolves `/sbin/boxmyagent-vmguest`. Increase the 512 MiB root image size if needed. The single entry in `images.json` pins the exact ext4 bytes.

## Start the privileged supervisor

Run as root with the same `base` path. The example applies a 40-minute runtime limit to the lab service. Set CPU, memory, I/O, disk and time limits appropriate to the host. The service's default aggregate guest RAM limit is 8192 MiB across at most eight slots. A single VM may request 1–4 vCPUs, 128–4096 MiB of RAM and 64–16384 MiB of workspace.

```bash
systemd-run --unit=boxmyagent-fc --collect --property=KillMode=control-group \
  --property=CPUQuota=350% --property=MemoryMax=10G --property=TasksMax=1024 \
  --property=RuntimeMaxSec=2400 \
  /usr/bin/python3 -I -B "$base/proof/firecracker/supervisor.py" \
  --controller-uid "$(id -u boxmyagentctl)" \
  --firecracker "$base/firecracker" --jailer "$base/jailer" \
  --kernel "$base/vmlinux" --rootfs "$base/root.ext4"
journalctl -u boxmyagent-fc --no-pager -n 8
```

Wait for the ready line and compare its digest with `images.json`. The default control socket is `/run/boxmyagent-fc/control.sock`. The supervisor checks the controller's kernel peer UID, and the controller verifies that the peer is root. Never forward, share or mount this socket into workloads. The supervisor creates its default private scratch directory at `/var/lib/boxmyagent-fc`. The optional `--socket` and `--work-dir` flags require absolute, root-controlled paths. On an existing host keep the original scratch directory, including its retirement records, and specify both paths explicitly. The controller and supervisor must use the same socket. On Linux a Unix socket path must fit in 107 bytes plus the terminating NUL. Leave room under the scratch directory for each jail’s API socket.

## Run the controller and acceptance tests

Use the **same unprivileged controller account** in both terminals. In terminal one, create a fresh state directory outside the checkout, initialize the disposable project and serve on loopback. Keep the master key outside the data directory.

```sh
set -eu
umask 077
base=/opt/boxmyagent-fc
export PATH="$base/bin:$PATH"
state="$HOME/boxmyagent-fc-check"
mkdir -m 0700 "$state"
boxmyagentd init --project demo --data "$state/data" --master-key "$state/master" \
  >"$state/admin.key"
boxmyagentd serve --dev --backend firecracker --listen 127.0.0.1:8787 \
  --data "$state/data" --master-key "$state/master" \
  --firecracker-socket /run/boxmyagent-fc/control.sock \
  --images "$base/images.json" --image python-tests
```

The Firecracker provider requires explicit `--dev`, a supervisor socket and exactly one approved image. It refuses `--verified-egress`, `--gpu-proof` and `--kubernetes`. A missing or unsuitable runtime fails closed. The example uses the loopback HTTP development exception. Keep the controller and credentials private.

In terminal two, run the service exercise with an **empty project** and its administrator key. The script only accepts an explicit IPv4 loopback URL and checks both the project ID and capabilities before creating workspaces.

```sh
set -eu
base=/opt/boxmyagent-fc
export PATH="$base/bin:$PATH"
export BOXMYAGENT_URL=http://127.0.0.1:8787
export BOXMYAGENT_API_KEY="$(cat "$HOME/boxmyagent-fc-check/admin.key")"
boxmyagent doctor
python3 -I -B "$base/proof/firecracker/exercise.py" --disposable-project demo
boxmyagent list
unset BOXMYAGENT_API_KEY BOXMYAGENT_URL
```

The exercise checks workload UID/GID 10001, no effective capabilities, seccomp, private management descriptors, no direct vsock or guest network, and a read-only root. It verifies rejection of public networking and live forks, two independent files-only children, idempotent retry, cold resume, interrupted work with unknown outcome, quarantine and confirmed removal.

Stop the first controller with Ctrl-C. Leave the supervisor running. As the same non-root UID, start the restart exercise in terminal two.

```sh
umask 077
export TMPDIR="$HOME/boxmyagent-fc-check"
python3 -I -B "$base/proof/firecracker/restart.py" \
  --images "$base/images.json" --socket /run/boxmyagent-fc/control.sock
```

This script creates its own private state, controller and ephemeral loopback endpoint. It kills **only its own controller** during a write, starts a fresh controller, checks that the confirmed workspace survives in a new generation and verifies the interrupted command was never replayed. It deletes both sandboxes, stops its controller and prints the private state path for inspection. The state contains credentials. Keep it private and remove it after confirming cleanup.

## Live process forks

Use a separate dedicated test installation with a reviewed kernel supporting cgroup v2, clone3 with CLONE_INTO_CGROUP, VMGenID notifications and vsock. Verify a normal boot, the checks above, resource limits and kernel compatibility first. Run with synthetic inputs. Process memory, buffers and open files may still contain data from the parent.

1. Stop the test API and supervisor after confirming all previous workloads are gone. Append `--live-fork` to the supervisor invocation. This starts the guest with its private freezer helper and an inaccessible cgroup for each VM's workload tree.
2. Append `--live-fork` to the controller's `serve` command as well. The loopback, `--dev`, image digest and private socket requirements still apply. Run the following with the same test credentials as the ordinary service exercise.

```sh
boxmyagent doctor
python3 -I -B "$base/proof/firecracker/reuse.py" --disposable-project demo
for children in 1 2 4
do
  python3 -I -B "$base/proof/firecracker/live.py" --disposable-project demo --count "$children"
done
```

3. After stopping the API, leave the supervisor running and exercise controller failure both before the release decision and after confirming the child releases.

```sh
for point in --live-fork --after-release
do
  python3 -I -B "$base/proof/firecracker/restart.py" "$point" \
    --images "$base/images.json" --socket /run/boxmyagent-fc/control.sock
done
```

Only a project-wide principal with read, create, exec, fork and export permissions may use this path. Terminal workloads also require terminal permission. Use `boxmyagent fork BOX --mode full --count 2` while an ordinary foreground command or interpreter is running. The API copies the entire command tree, including descendants, across one to four offline children. The child receives a new command ID with a parent reference, no run ID or operational grants, a fresh output cursor and the original absolute deadline. The controller temporarily refuses input during capture. Already consumed input and application buffers are part of the captured state. Client credentials and control-plane streams stay outside the image.

Check the operation's decision and per-command release acknowledgments. Never treat a committed decision with missing acknowledgments as a successful group. A lost release may have taken effect. Inspect the corresponding command and quarantine before deciding whether to delete the generation. Failed capture or uncertain release disables new live requests on that controller pending review. Keep files-only mode for idle workspaces, managed agent sessions, scoped task keys and all other backends. A full request is never silently downgraded.

## Failure handling and teardown

A disconnect ends the VM. An unconfirmed workspace export remains quarantined with an unknown command outcome. Never retry a potentially consequential command until its effects have been checked. An authorized deletion discards that generation only after the supervisor confirms the writer has stopped. A missing acknowledgment must leave cleanup pending. Inspect the recorded sandbox IDs before repeating a failed test.

After all controllers have stopped, run as root.

```sh
systemctl stop boxmyagent-fc
find /var/lib/boxmyagent-fc -mindepth 1 -maxdepth 1 ! -name .retired -print
pgrep -x firecracker || true
pgrep -x jailer || true
```

Expect no active jails or processes on the dedicated host. The private `.retired` directory preserves hashed tombstones across supervisor restarts and prevents delayed starts from reusing fenced owners. If other entries survive, quarantine the host and verify the exact old processes, jail roots and storage before reuse. Never clear existing tombstones to force a retry. Dispose of the isolated test host and its private volumes after verification.
