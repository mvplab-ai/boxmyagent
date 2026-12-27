# Self-host on Linux

Start a development controller for a trusted checkout, or install an offline gVisor service on a dedicated host. The two setups use separate data directories and credentials. Choose one per machine.

## Build the Linux binaries

Run these commands as an ordinary user from the source root. Use Go 1.26.12 or later with CGO, a C compiler, Make and Python 3.10 or later. The controller uses SQLite and needs local storage that supports exclusive locks and atomic rename.

```sh
go mod download
go mod verify
CGO_ENABLED=1 make all
export PATH="$PWD/bin:$PATH"
```

## Local development

Use a merged `/usr` installation with `/usr/bin/unshare`, bubblewrap supporting `--disable-userns` and `--sync-fd`, and unprivileged user and network namespaces. The local provider shares the host kernel. Its admission budgets do not enforce process or disk quotas.

In terminal one, create a new directory outside your checkout. The first command group deliberately stops if that directory already exists. Every `init` issues a new administrator key.

```sh
set -eu
umask 077
state="$HOME/.local/share/boxmyagent-dev"
mkdir -p "$HOME/.local/share"
mkdir -m 0700 "$state"
bin/boxmyagentd init --project dev --data "$state/data" \
  --master-key "$state/master" >"$state/dev.key"
```

Start the controller in the foreground. On subsequent starts, reuse this block with the original state and master key.

```sh
state="$HOME/.local/share/boxmyagent-dev"
bin/boxmyagentd serve --data "$state/data" --master-key "$state/master" \
  --backend local --dev --listen 127.0.0.1:8787
```

In terminal two, from the same source root, verify the development project. The smoke script creates disposable workspaces, runs a deliberately failing sample test and checks report recovery.

```sh
export PATH="$PWD/bin:$PATH"
export BOXMYAGENT_URL=http://127.0.0.1:8787
BOXMYAGENT_API_KEY=$(cat "$HOME/.local/share/boxmyagent-dev/dev.key")
export BOXMYAGENT_API_KEY
boxmyagent doctor
sh examples/smoke.sh
```

Look for `PASS smoke completed`. Continue with the [quickstart](quickstart.md), or stop the controller with Ctrl-C and unset the client variables. Keep this HTTP listener on loopback.

## Plan a dedicated HTTPS service

The systemd profile runs one offline sandbox at a time. Use a fresh, dedicated Linux host. The following layout assumes Ubuntu 24.04, systemd, OpenSSL and util-linux.

| Resource | Requirement |
| --- | --- |
| Execution | Local Docker Engine API v1.48 with a reviewed gVisor `runsc` runtime and working CPU, memory and PID controls |
| Controller storage | Encrypted local disk with at least 11 GiB free for the default reservation, plus space for checkpoints, logs and backups |
| Workspace storage | A separate persistent filesystem mounted at `/var/lib/boxmyagentd/data/boxes` with 7168–10240 MiB effective capacity |
| HTTPS | A certificate with an IP subject alternative name for `127.0.0.1`, matching private key and trusted issuer bundle |
| Access | A trusted operator and private client transport, with the Docker socket kept out of every guest |

The server account has administrative power over the host through Docker. Use it only on a machine dedicated to this workload. Keep the database, master key and TLS private key off the workspace filesystem.

## Build and qualify a guest image

Set `APPROVED_BASE_DIGEST` to a reviewed, locally cached Debian 12, Debian 13 or Ubuntu 24.04 image reference pinned by repository and SHA-256 digest. Build for the host architecture. The builder installs packages from signed repositories over HTTPS. This build-time access is separate from guest networking.

```sh
images/build.sh "$APPROVED_BASE_DIGEST" boxmyagent-python:review /etc/ssl/certs/ca-certificates.crt
IMAGE_ID=$(docker image inspect --format '{{.Id}}' boxmyagent-python:review)
printf 'Reviewed image ID %s\n' "$IMAGE_ID"
go test -c -o bin/runtime.test ./internal/runtime
```

Verify the image and runtime on the target host. Run the following as an unprivileged test user with authorized access to the local Docker engine. Set `TEST_SCRATCH` to an empty, private directory on a bounded filesystem of at most 8192 MiB.

```sh
TMPDIR="$TEST_SCRATCH" BOXMYAGENT_TEST_BACKEND=gvisor \
  BOXMYAGENT_TEST_IMAGE="$IMAGE_ID" bin/runtime.test -test.v -test.run '^TestProviderConformance$'
```

Require an actual pass for the selected test. A skipped test or a registered runtime name alone cannot establish isolation. Repeat the check after changing the image, engine, kernel or runtime.

## Install the systemd service

Review the build and move it into an administrator-controlled tree before running the installer with privileges. Include `bin/boxmyagentd`, `scripts/install.py`, `deploy/install/` and `deploy/systemd/`. To check the files without altering a machine, use a temporary directory.

```sh
stage=$(mktemp -d)
python3 -I -B scripts/install.py server --destdir "$stage"
python3 -I -B scripts/install.py server --destdir "$stage" --check
```

On the target host, install the non-login account, service files and systemd unit. The installer leaves the service stopped on a fresh machine. The account needs an exclusive UID and primary group. Its only permitted supplementary group is `docker`. If this host grants Docker access through that group, authorize the service account explicitly.

```sh
sudo python3 -I -B scripts/install.py server
sudo usermod -aG docker boxmyagentd
```

Use absolute paths for `API_CERT`, `API_KEY_FILE` and `API_CA`. These refer to the TLS certificate chain, its private key and the trusted issuer bundle. Use the exact `IMAGE_ID` from the successful qualification. The comparison below stops the install if the local tag now refers to a different image.

```sh
set -eu
etc=/etc/boxmyagentd
sudo install -o root -g boxmyagentd -m 0640 "$API_CERT" "$etc/tls.pem"
sudo install -o root -g boxmyagentd -m 0640 "$API_KEY_FILE" "$etc/tls.key"
sudo install -o root -g boxmyagentd -m 0640 "$API_CA" "$etc/tls-ca.pem"
test "$(sudo docker image inspect --format '{{.Id}}' boxmyagent-python:review)" = "$IMAGE_ID"
printf '{"python-tests":"%s"}\n' "$IMAGE_ID" |
  sudo install -o root -g boxmyagentd -m 0640 /dev/stdin "$etc/images.json"
```

## Initialize once and mount storage

Run this block only for a new installation. It saves the administrator key in the operator's home directory and the master key outside the database directory. Escrow the original 32-byte master separately. Never regenerate it during an upgrade.

```sh
set -eu
umask 077
operator="$HOME/.local/share/boxmyagent-operator"
mkdir -p "$operator"
chmod 0700 "$operator"
test ! -e "$operator/demo.key"
sudo test ! -e /var/lib/boxmyagentd/data/controller.sqlite
sudo test ! -e /var/lib/boxmyagentd/master
set -C
(
  sudo -u boxmyagentd /usr/local/bin/boxmyagentd init --project demo \
    --data /var/lib/boxmyagentd/data --master-key /var/lib/boxmyagentd/master
) >"$operator/demo.key"
set +C
```

Configure a persistent mount by verified filesystem identity at the newly created `boxes` path. You can bind-mount an empty private directory from the bounded filesystem to keep filesystem metadata outside the workspace tree. Before changing ownership, compare the device and filesystem from `findmnt` with your storage inventory. Stop if they differ.

```sh
sudo findmnt --mountpoint /var/lib/boxmyagentd/data/boxes
```

```sh
set -eu
boxes=/var/lib/boxmyagentd/data/boxes
sudo mountpoint -q "$boxes"
sudo chown boxmyagentd:boxmyagentd "$boxes"
sudo chmod 0700 "$boxes"
sudo python3 -I -B scripts/install.py server --check
sudo systemctl enable --now boxmyagentd
sudo systemctl is-active boxmyagentd
```

The service repeats its startup checks on every boot. If the checks fail, inspect `sudo journalctl -u boxmyagentd -n 30` and correct the reported prerequisite before restarting.

## Verify a complete request

On the Linux host, run this as the operator with your CLI on `PATH`. Use the trusted CA bundle available to that user. The check verifies an authenticated command inside a non-root guest, then deletes the sandbox.

```sh
export SSL_CERT_FILE="$API_CA"
export BOXMYAGENT_URL=https://127.0.0.1:8787
BOXMYAGENT_API_KEY=$(cat "$HOME/.local/share/boxmyagent-operator/demo.key")
export BOXMYAGENT_API_KEY
boxmyagent doctor
boxmyagent create --name install-check
boxmyagent exec install-check -- python3 -c 'import os; assert os.getuid() != 0; print("ready")'
boxmyagent rm install-check
boxmyagent list
unset BOXMYAGENT_API_KEY
```

Expect `ready` and an empty sandbox list on a fresh project. Give routine users narrowly scoped credentials. If cleanup remains pending, inspect the recorded operation before issuing more commands. See [troubleshooting](troubleshooting.md).

## Back up and upgrade

Suspend or stop each [workspace](workspaces.md) to capture a checkpoint. Stop the controller before taking an offline backup. Set `BACKUP_PATH` to a new absolute destination under an existing encrypted directory writable by the service user, outside the data tree.

```sh
set -eu
sudo systemctl stop boxmyagentd
sudo -u boxmyagentd /usr/local/bin/boxmyagentd backup \
  --data /var/lib/boxmyagentd/data --master-key /var/lib/boxmyagentd/master \
  --images /etc/boxmyagentd/images.json --backup "$BACKUP_PATH"
```

Keep the previous build and test the backup on an isolated recovery host. The backup covers verified checkpoints, metadata, retained output and unexpired artifacts. Later live writes can be lost. Transfer the original master separately. On the recovery host, set `RESTORE_PATH` to a fresh destination outside the backup directory.

```sh
sudo -u boxmyagentd /usr/local/bin/boxmyagentd restore \
  --data "$RESTORE_PATH" --master-key /var/lib/boxmyagentd/master \
  --images /etc/boxmyagentd/images.json --backup "$BACKUP_PATH"
```

Restoring invalidates old credentials and grants. Confirm the old writer has stopped, inspect the recovered checkpoints and issue fresh credentials before bringing a replacement online.

For an upgrade, repeat the staged check, server installation and live `--check` using the reviewed new build. Keep the existing mounts, data and master key. Start with `sudo systemctl start boxmyagentd` and repeat the complete request. If any step fails, leave the unit stopped while you reconcile the installation.
