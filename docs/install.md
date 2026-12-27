# Install BoxMyAgent

Choose the [v0.1.0-alpha.2 installer](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) for a Mac or Linux client. The [Linux server procedure](#linux-server) separately sets up a private controller with Docker Engine, a qualified gVisor runtime and a loopback HTTPS listener. It uses a local image and exposes no public listener.

If you are reading this file in an extracted kit, use the [guide for this release](https://github.com/mvplab-ai/boxmyagent/blob/v0.1.0-alpha.2/docs/install.md) to follow links into the source tree.

## CLI and MCP server

The self-hosted alpha is intended for evaluation on your own infrastructure. Use the [release helper](../website/pages/install.md#install-with-curl) with `curl`, [verify the binary directly](../website/pages/install.md#download-and-verify-the-installer) or [download both files in a browser](../website/pages/install.md#download-in-a-browser). Review `install.sh` before running it. Never run the helper or native installer with `sudo`. It installs only `boxmyagent` and `boxmyagent-mcp` in `~/.local/bin`. You can [connect to a private controller](../website/pages/install.md#connect-to-a-private-controller) without a source checkout.

In the helper’s directory, use `sh install.sh --version` to identify the installer and `sh install.sh --check` to verify installed files. If you verified the binary directly, use `"$installer"` in place of `sh install.sh` in the same shell. For a custom location supply the same `--prefix /absolute/path` for both installation and verification. Review any existing copies you own before using `--replace`.

Try [the bundled demo](../website/pages/install.md#run-the-bundled-demo) with `--demo` to run the trusted sample on Linux or a prepared Mac Podman machine without installing a service. Use [`--unpack`](../website/pages/install.md#unpack-the-sample-and-sdks) to keep the sample and SDKs in a new directory.

### Build from source

Contributors can build as an ordinary user on the client machine. Use Go 1.26.12 or later, Make and Python 3.10 or later. The Python installer copies the local build and downloads nothing. To exercise the full client demo with a prepared Podman development VM, run `make demo` from the repository root.

```sh
make cli
python3 -I -B scripts/install.py client
export PATH="$HOME/.local/bin:$PATH"
python3 -I -B scripts/install.py client --check
```

The default destination is `~/.local/bin`. To choose another location, pass `--prefix /absolute/path` to both commands. The CLI and MCP server run on macOS and Linux. Keep credentials in the client credential store or a trusted secret manager.

## Linux server

Use a clean, dedicated systemd host with a working Docker Engine v1.48 API, a registered and independently checked `runsc`, and the [reviewed image and bounded storage setup](../images/README.md). The reference profile needs a service journal on encrypted storage, at least 11 GiB free there, and a **separate** 8–10 GiB workspace filesystem. Make the mount persist across boots. Use an existing private CA to issue an API certificate valid for the IP address `127.0.0.1`. The examples assume Ubuntu 24.04, Python 3.10+, OpenSSL and util-linux. Building from source also requires Go, Make and a C compiler for SQLite.

For a **prebuilt server**, [unpack the verified Linux installer](../website/pages/install.md#unpack-the-sample-and-sdks) as a regular user on the target architecture. The Linux kit supplies `bin/boxmyagentd`, `scripts/install.py`, `deploy/install/` and `deploy/systemd/`. The Mac kit's controller is for its Podman VM. Both packaged Linux controllers require glibc 2.34 or later. The client tools have no glibc requirement.

For a **source build**, run these commands as an ordinary user in the reviewed checkout on the target architecture.

```sh
go mod verify
make all
```

For either path, have the administrator review and stage the four paths above in a protected, administrator-controlled directory. Change to that directory before invoking the separate Python service installer. Never run privileged commands from a user-writable kit.

```sh
sudo python3 -I -B scripts/install.py server
```

The installer creates the non-login system account `boxmyagentd`, private state and configuration directories and a systemd unit. It never initializes a database, issues credentials, starts a daemon, or adds Docker privileges. Access to the local Docker socket is equivalent to host administrator access. Only grant it to the trusted service on its dedicated machine after reviewing the host and binary. Never expose it to the guests. The service requires an exclusive UID and primary group. Its only permitted supplementary group is `docker`. Review effective filesystem ACLs before enabling it.

Prepare `API_CERT` and `API_KEY_FILE` as absolute paths to the API server certificate chain and private key. Pin the exact reviewed local image ID. On a dedicated host using the Docker group, run the following once.

```sh
set -eu
umask 077
sudo usermod -aG docker boxmyagentd
image_id=$(sudo docker image inspect --format '{{.Id}}' boxmyagent-python:review)
sudo install -o root -g boxmyagentd -m 0640 "$API_CERT" /etc/boxmyagentd/tls.pem
sudo install -o root -g boxmyagentd -m 0640 "$API_KEY_FILE" /etc/boxmyagentd/tls.key
printf '{"python-tests":"%s"}\n' "$image_id" |
  sudo install -o root -g boxmyagentd -m 0640 /dev/stdin /etc/boxmyagentd/images.json
```

For a CA-issued certificate, also install the independently trusted API issuer bundle as `/etc/boxmyagentd/tls-ca.pem`, owned by root and group `boxmyagentd` with mode 0640. When present, the launcher requires that bundle to verify the chain. Without this file the launcher checks the configured leaf and loopback address. Verify trust separately in every client. The service accepts private files at mode 0400 or 0600 and group-readable configuration at mode 0440 or 0640 restricted to its primary group.

Initialize **only once** on a fresh installation. Each call to `init` issues a new administrator key. Keep the bootstrap output outside your source tree. Escrow the 32-byte master key separately from the database. An existing installation must retain both the database and the original key.

```sh
set -eu
umask 077
admin="$HOME/.local/share/boxmyagent-operator"
mkdir -m 0700 -p "$admin"
test ! -e "$admin/demo.key"
sudo test ! -e /var/lib/boxmyagentd/data/controller.sqlite
sudo test ! -e /var/lib/boxmyagentd/master
sudo -u boxmyagentd /usr/local/bin/boxmyagentd init --project demo \
  --master-key /var/lib/boxmyagentd/master --data /var/lib/boxmyagentd/data > "$admin/demo.key"
```

Have the storage administrator mount the dedicated workspace volume at `/var/lib/boxmyagentd/data/boxes`, using the previously verified filesystem identity. Keep journals and keys on the original volume. Check the mount **before** changing the mountpoint owner. The service verifies the effective filesystem capacity is 7168–10240 MiB after filesystem overhead.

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

The same preflight runs at every service start. It checks the exact service identity, private state, TLS key pair, certificate validity and IP, image digest, separate filesystem, Docker capabilities and runsc registration. A missing prerequisite blocks startup. The host administrator still needs to qualify actual isolation, kernel controls and quotas. Do not use this example as a multi-tenant deployment.

## Verify a first run

Connect locally or forward the loopback port using a trusted SSH host alias with `ssh -N -L 127.0.0.1:8787:127.0.0.1:8787 HOST`. Use normal verified TLS. On Linux set `SSL_CERT_FILE` to the private CA bundle if necessary. The macOS Go client uses the system trust store. Do not disable certificate verification. Supply the bootstrap key to the trusted operator only and replace it with narrower credentials for routine use.

```sh
set -eu
export BOXMYAGENT_URL=https://127.0.0.1:8787
export BOXMYAGENT_API_KEY="$(cat "$HOME/.local/share/boxmyagent-operator/demo.key")"
boxmyagent doctor
boxmyagent create --name install-check
boxmyagent exec install-check -- python3 -c 'import os; assert os.getuid() != 0; print("ready")'
boxmyagent rm install-check
unset BOXMYAGENT_API_KEY
```

Inspect `sudo journalctl -u boxmyagentd -n 30` for setup failures. If a workspace command is interrupted, inspect its status before attempting another command. See [operator recovery and access procedures](self-host.md).

## Verify, upgrade and roll back

From a source checkout, use a temporary empty directory to stage a Linux build without service accounts, Docker, root access, or a running service. A stage check verifies file contents and permissions. It cannot qualify the machine or start services.

```sh
set -eu
stage=$(mktemp -d)
python3 -I -B scripts/install.py server --destdir "$stage"
python3 -I -B scripts/install.py server --destdir "$stage" --check
python3 -I -B -m unittest discover -s deploy/install -v
```

For an actual service trial use **only a fresh disposable VM**. The following command creates an account with Docker access, a temporary certificate, a new project and a bind mount. Run as root after reviewing the script and preparing an empty 0700 scratch directory on the separate bounded filesystem. Supply the exact image ID and absolute scratch path. The script checks the same administrator key and a real offline command before and after reinstallation and restart. On success it stops the service and restores the empty directory. Destroy the test VM and all disks afterward. If cleanup is uncertain, inspect the original writer and volume before reuse.

```sh
umask 077
printf 'disposable\n' >/run/boxmyagent-install-trial
bash scripts/install-smoke.sh "$IMAGE_ID" "$EMPTY_SCRATCH"
```

For a real upgrade, stage and check the reviewed release first. Drain work, stop the unit and take an offline [backup](self-host.md) of the complete installation. Preserve the old release, mounts, service identity and escrowed keys. Run the same `server` install and `--check` commands again, then start the service and repeat the first-run checks. Identical files stay in place. Each changed program or unit is replaced atomically. Installation does not replace credentials or state. Keep the service stopped if an update fails midway. Reinstall the verified prior build, and restore its matching backup in isolation if the state format changed. Never downgrade a live database or automatically replay an uncertain job.
