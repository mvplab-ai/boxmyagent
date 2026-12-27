# Install the CLI and SDKs

Install the BoxMyAgent CLI and MCP adapter on macOS or Linux. You don’t need a GitHub account, a compiler or administrator access.

## One-line install

```sh
curl -fsSL https://get.boxmyagent.com | sh
```

Run `boxmyagent --version` to check the installation. Expect [v0.1.0-alpha.6 on Linux](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.6) or [v0.1.0-alpha.2 on macOS](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2). If your shell can’t find it, run `export PATH="$HOME/.local/bin:$PATH"`.

The installer detects your platform and verifies the download. It starts no service. [Connect to your controller](install.md#connect-to-a-private-controller), [try the demo](install.md#run-the-bundled-demo) or [set up Linux](self-host.md).

Already installed? [Upgrade the CLI and controller separately](install.md#change-the-destination-or-update). For an application, [install an SDK](install.md#install-an-sdk) or use the [bundled source](install.md#unpack-the-sample-and-sdks). Operators can [select a Python guest image](self-host.md#build-and-qualify-a-guest-image) for a Docker or gVisor host.

## Install an SDK

Choose the client for your application. A direct API call needs a controller URL and project key. Submitting a local checkout or downloading artifacts also needs the matching `boxmyagent` CLI. SDK installation alone starts no controller and installs no CLI.

### Python from PyPI

In your application directory, use Python 3.10 or newer. Activate an existing virtual environment or create one as shown. The [Python package](https://pypi.org/project/boxmyagent/0.1.0a6/) includes the client and the reinforcement learning helper.

```sh
python3 -m venv .venv
. .venv/bin/activate
python3 -m pip install boxmyagent==0.1.0a6
python3 -c 'from boxmyagent import Client; from boxmyagent_rl import SandboxEnv; print(Client.__name__, SandboxEnv.__name__)'
```

Expect `Client SandboxEnv`. Continue with the [Python SDK](sdk.md). Run `deactivate` to leave the virtual environment.

### TypeScript from npm

Run these commands from your Node.js project with Node 22.18 or later. The [Node SDK](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.6) includes compiled ES modules and TypeScript declarations. This command installs the verified npm tarball directly from the release while the first registry upload awaits approval.

```sh
npm install https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-0.1.0-alpha.6.tgz --save-exact
node --input-type=module -e "import { Client } from 'boxmyagent'; console.log(Client.name)"
```

Expect `Client`. Continue with the [TypeScript SDK](typescript.md). The import checks above use no key and contact no controller.

If a registry does not list the pinned prerelease, use the [unpacked kit](install.md#unpack-the-sample-and-sdks) and [check its bundled SDKs](install.md#check-the-python-and-typescript-clients). The Python version `0.1.0a6` and npm version `0.1.0-alpha.6` refer to the same alpha.6 release. The macOS installer still bundles the alpha.2 clients.

## Choose a setup

For a no-install preview, try the [browser exercise](start-here.md) or [watch a demo](demos.md). To review the installer before running it, [save the script](install.md#install-with-curl).

The **CLI** is the `boxmyagent` command you type in a terminal. It selects local files and sends them to the **controller**, the service that prepares a workspace. The **guest** runs your command. Installing the client leaves the controller setup separate.

| You have | First step | Then |
| --- | --- | --- |
| A project on a private controller | [Install the client](install.md#one-line-install) | [Connect](install.md#connect-to-a-private-controller) and check your project. |
| A Mac with a prepared Podman machine or a Linux development machine | [Run the bundled demo](install.md#run-the-bundled-demo) | [Unpack the sample](install.md#unpack-the-sample-and-sdks) to run each step yourself. |
| A dedicated Linux server | [Plan a private controller](self-host.md) | Verify its HTTPS listener and an offline job before granting access. |
| A change to contribute | [Get the source](install.md#get-the-source) | [Build the client](install.md#build-and-install-the-client) and [test your change](testing.md). |

![An interactive user can run the CLI. Python and TypeScript SDKs call the controller directly for remote work and delegate checkout uploads and artifact downloads to the matching CLI. An editor uses the MCP adapter with a scoped key.](figures/client-choice.svg)
Install the matching CLI when an SDK needs local files. Direct remote calls use the service origin and a project credential.

## Run the bundled demo

```sh
curl -fsSL https://get.boxmyagent.com | sh -s -- --demo
```

This one-time command runs without installing. It needs at least 128 MiB for the workspace plus the controller’s 1 GiB free-space reserve on the temporary filesystem. Use `TMPDIR` to select a larger filesystem if necessary.

Use Python 3.10 or later and a regular account. The packaged Linux controller requires glibc 2.34 or later. The local demo also needs `/usr/bin/python3`, `unshare` from util-linux, bubblewrap (`bwrap`) and unprivileged user and network namespaces. On macOS, use a running Podman machine with these Linux prerequisites, the same CPU architecture as the installer, SSH access and your home directory shared. You can skip Go, Make and the build image.

The local development runtime shares the Linux kernel. Keep this exercise limited to the bundled example.

The demo starts a temporary Linux controller, runs two tests, verifies the saved XML, fixes the shipping calculation in a copy and repeats the run. Look for **Both tests passed** and **Demo complete**. The controller, reports and temporary keys disappear when the demo finishes. To retrieve the reports yourself, [unpack the sample](install.md#unpack-the-sample-and-sdks) and follow the [manual quickstart](quickstart.md).

## Unpack the sample and SDKs

To get the sample, tools and SDKs together, choose an unused directory. This works without downloading a separate script or installing the client first.

```sh
kit="$HOME/boxmyagent-kit"
curl -fsSL https://get.boxmyagent.com | sh -s -- --unpack "$kit" &&
  cd "$kit" && export PATH="$PWD/bin:$PATH"
```

The kit contains `examples/first-run/`, both client tools under `bin/`, the Python and TypeScript SDKs under `sdk/` and `scripts/try-demo.py`. Linux gets `bin/boxmyagentd` and the separate service installation files. macOS gets `bin/linux/boxmyagentd` for the Podman machine. Extraction starts no service.

Use [the quickstart](quickstart.md#choose-a-starting-point) from this directory. If you have a project on an existing service, [connect the client](install.md#connect-to-a-private-controller) first.

## Install with curl

Use a regular account on macOS or Linux. No GitHub account is required. The commands create an empty temporary folder, enter it and print the release helper for review. Stop on any error. Never use `sudo` with the helper or the native installer.

```sh
download=$(mktemp -d /tmp/boxmyagent.XXXXXXXX) &&
  cd "$download" &&
  curl -fL --proto '=https' --proto-redir '=https' -o install.sh.part \
    https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/install.sh &&
  mv install.sh.part install.sh &&
  cat install.sh
```

Read the script before continuing. The helper selects a release by operating system, downloads the matching installer and `SHA256SUMS` from that release, then verifies the digest before passing your options to the installer. Linux uses `v0.1.0-alpha.6`. macOS stays on the compatible `v0.1.0-alpha.2` kit. You can also [verify the executable directly](install.md#download-and-verify-the-installer) or [download in a browser](install.md#download-in-a-browser).

The macOS `v0.1.0-alpha.2` installer has no Apple Developer ID signature or notarization. If macOS blocks execution, leave its protections enabled and [check your options](first-error.md#the-installer-stopped).

To try the cart once without installing, skip the next block and [run the demo](install.md#run-the-bundled-demo). To keep the client, run this in the same terminal after review.

```sh
sh install.sh &&
  export PATH="$HOME/.local/bin:$PATH" &&
  boxmyagent --version
```

This installs only `boxmyagent` and `boxmyagent-mcp` in `~/.local/bin`. The tools have no glibc requirement. To find them in future terminals, add `export PATH="$HOME/.local/bin:$PATH"` to your shell profile.

The helper downloads the matching installer each time. In the same folder you can run `sh install.sh --check` or [unpack the sample](install.md#unpack-the-sample-and-sdks). Once finished, leave the temporary folder, check the path saved in `$download` and remove only the helper files you downloaded. If you verified the binary manually, use `"$installer"` in place of `sh install.sh` below.

## Install with GitHub CLI

If you already use `gh`, you can download the same helper with this command in a new empty directory. The helper itself uses `curl`. Review the file, then use the [client install step](install.md#install-with-curl) starting at `sh install.sh`, or [try the demo](install.md#run-the-bundled-demo).

```sh
gh release download v0.1.0-alpha.6 --repo mvplab-ai/boxmyagent --pattern install.sh &&
  cat install.sh
```

## Change the destination or update

In the helper's folder, use `sh install.sh --help` to see the options or `sh install.sh --version` to identify the installer. For a custom destination, run `sh install.sh --prefix "$HOME/tools"` after [reviewing the helper](install.md#install-with-curl). Supply the same absolute prefix for verification with `sh install.sh --prefix "$HOME/tools" --check`. Add `$HOME/tools/bin` to your search path.

If a different client is already present, review both files before choosing `sh install.sh --replace`. This explicitly replaces differing copies you own. Include the same prefix on upgrades and run `--check` afterward. Keep a verified copy of your previous installer if you need to switch back.

If you installed with the one-line command, own both tools and want to update them in the default location, use the current helper with `--replace`. Confirm the version afterward.

```sh
curl -fsSL https://get.boxmyagent.com | sh -s -- --replace &&
  "$HOME/.local/bin/boxmyagent" --version
```

A client update leaves your Linux service and application dependencies in place.

- **Controller.** [Unpack the matching Linux kit](install.md#unpack-the-sample-and-sdks) into a new directory. Verify `bin/boxmyagentd --version` before deploying it. For a dedicated service, [back up and upgrade the controller](self-host.md#back-up-and-upgrade) with its original state and keys. For trusted local development, restart with the new binary and your existing [development settings](self-host.md#local-development).
- **Python or TypeScript SDK.** [Install the pinned package](install.md#install-an-sdk) in your application and update its lockfile. If you use the unpacked kit, replace the bundled SDK copy instead. For Python reinforcement learning, keep `boxmyagent.py` and `boxmyagent_rl.py` together. Check for an old `PYTHONPATH` or relative TypeScript import that still points at the previous copy.

## Download and verify the installer

Choose this path to download and verify the native executable directly with `curl` without a sign-in. Never use `sudo`. If you use a browser, [choose your download](install.md#download-in-a-browser) first. For a one-time test without installing anything, read [Run the bundled demo](install.md#run-the-bundled-demo) before pasting.

Copy the whole block into one terminal. It selects the installer, downloads it and `SHA256SUMS` into a fresh private directory, and checks the exact filename before allowing execution. If any step fails, [check the error](first-error.md#the-installer-stopped) before continuing.

```sh
fetch_boxmyagent() (
  umask 077
  user_id=$(id -u) || exit 1
  [ "$user_id" != 0 ] || { echo 'Use a regular account.' >&2; exit 1; }
  system=$(uname -s) || exit 1
  machine=$(uname -m) || exit 1
  case "$system" in
    Darwin) os=darwin; version=v0.1.0-alpha.2 ;;
    Linux) os=linux; version=v0.1.0-alpha.6 ;;
    *) echo 'Unsupported OS.' >&2; exit 1 ;;
  esac
  case "$machine" in
    arm64|aarch64) arch=arm64 ;;
    x86_64|amd64) arch=amd64 ;;
    *) echo 'Unsupported CPU.' >&2; exit 1 ;;
  esac
  file=boxmyagent-install-$os-$arch
  tmp=$(mktemp -d /tmp/boxmyagent.XXXXXXXX) || exit 1
  cd "$tmp" || exit 1
  if [ "$#" -eq 0 ]; then
    base="https://github.com/mvplab-ai/boxmyagent/releases/download/$version"
    curl -fL --proto '=https' --proto-redir '=https' -o "$file" "$base/$file" || exit 1
    curl -fL --proto '=https' --proto-redir '=https' -o SHA256SUMS "$base/SHA256SUMS" || exit 1
  else
    cp "$1/$file" "$1/SHA256SUMS" . || exit 1
  fi
  awk -v file="$file" '
    $2 == file || $2 == "*" file {
      n++
      if (NF != 2 || length($1) != 64 || $1 ~ /[^0-9a-fA-F]/) bad=1
      print $1 "  " file
    }
    END { if (bad || n != 1) exit 1 }
  ' SHA256SUMS > selected.sha256 || { echo 'Check SHA256SUMS.' >&2; exit 1; }
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -c selected.sha256 >&2 || exit 1
  else
    shasum -a 256 -c selected.sha256 >&2 || exit 1
  fi
  chmod +x "$file" || exit 1
  printf '%s/%s\n' "$PWD" "$file"
)
installer=$(fetch_boxmyagent) &&
  "$installer" &&
  "$installer" --check &&
  export PATH="$HOME/.local/bin:$PATH"
```

Look for `OK` and a verification message for `~/.local/bin`. Run `boxmyagent --version`. The last line puts the two tools on your current shell’s search path.

Keep this terminal open. The variable `$installer` holds the full path to the verified file. Your working directory stays the same. To see the options, run `"$installer" --help`. After using the installer, you can remove the temporary download folder shown by `dirname "$installer"`. If the file is gone, download and verify a fresh copy. Continue with [unpacking the kit](install.md#unpack-the-sample-and-sdks) or [connecting to a project](install.md#connect-to-a-private-controller).

## Download in a browser

Run `uname -s` and `uname -m` in your terminal. Save **both files from the same row** in a new folder named `boxmyagent` inside Downloads. Keep their exact names. Each release has its own checksum file.

| Operating system | Processor | Installer | Checksums |
| --- | --- | --- | --- |
| Linux | aarch64 or arm64 | [boxmyagent-install-linux-arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-install-linux-arm64) | [SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/SHA256SUMS) |
| Linux | x86_64 or amd64 | [boxmyagent-install-linux-amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-install-linux-amd64) | [SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/SHA256SUMS) |
| Darwin (macOS) | arm64 | [boxmyagent-install-darwin-arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-arm64) | [SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/SHA256SUMS) |
| Darwin (macOS) | x86_64 | [boxmyagent-install-darwin-amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-amd64) | [SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/SHA256SUMS) |

In the [download block](install.md#download-and-verify-the-installer), change only `installer=$(fetch_boxmyagent)` to `installer=$(fetch_boxmyagent "$HOME/Downloads/boxmyagent")`. Keep the trailing `&&` and run the entire edited block. This uses the two local files and the same checksum check. If macOS blocks execution, stop and [check with your administrator](first-error.md#the-installer-stopped).

## Get the source

Contributors can build the tools from a checkout. If you have the release kit, skip to [connecting a client](install.md#connect-to-a-private-controller) or [running the sample](quickstart.md).

Use the public repository to work on the source. If you already have a reviewed checkout, start in the directory containing `go.mod`, `Makefile` and `sdk/`.

```sh
git clone https://github.com/mvplab-ai/boxmyagent.git
cd boxmyagent
git rev-parse HEAD
```

For a reproducible deployment, ask the operator for the approved commit ID. In a clean checkout, use `git checkout --detach "$REVISION"` after setting `REVISION` to that ID. Confirm that `git rev-parse HEAD` prints the expected commit. An operator-supplied source archive should come with its own integrity and revision information.

To build from the Linux release source, use `git checkout --detach v0.1.0-alpha.6` in a clean checkout. To match the pinned macOS kit, use `git checkout --detach v0.1.0-alpha.2`. Build the client as an ordinary user.

If you already have a matching CLI and a controller, skip ahead to [checking your connection](install.md#connect-to-a-private-controller).

## Build and install the client

Use Go 1.26.12 or later, Make and Python 3.10 or later. A controller build also needs a C compiler and CGO for SQLite. The installer copies local artifacts. Fetch the pinned Go modules first if the build machine does not have them cached.

```sh
go version
go mod download
go mod verify
make cli
python3 -I -B scripts/install.py client
export PATH="$HOME/.local/bin:$PATH"
python3 -I -B scripts/install.py client --check
command -v boxmyagent
command -v boxmyagent-mcp
boxmyagent --help
```

The default destination is `~/.local/bin`. Add it to your shell profile for future terminals. For a different destination, pass the same `--prefix /absolute/path` to both installer calls. The executables go into the prefix's `bin` directory. To run directly from the checkout, add `$PWD/bin` to `PATH` after `make cli`.

The installer check compares the installed tools with the build. `boxmyagent --help` should display available commands without asking for an API key. The client can now inspect a checkout locally.

```sh
boxmyagent sync-plan --source examples/first-run
```

You should see a summary containing `run_tests.py` and `tests/test_total.py` in the clean example. This check reads local files only. The next section verifies the connection to a service.

## Connect to a private controller

Ask your operator for the service origin, the trusted CA bundle when needed, and a key for the project you intend to use. If your operator supplied a reachable HTTPS address, skip the tunnel and substitute that address in the login command below. If the controller listens only on the remote machine's loopback address, the following example forwards a local port to it. Set `SSH_HOST` to your existing SSH alias for that host and keep the tunnel open in a separate terminal.

```sh
ssh -N -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 "$SSH_HOST"
```

Use the origin covered by the certificate. For this tunnel the certificate must cover the IP address `127.0.0.1`. The macOS Go client uses the system trust store. On Linux, set `SSL_CERT_FILE` to your trusted CA bundle if the issuer is private.

```sh
boxmyagent login --url https://127.0.0.1:8787
boxmyagent doctor
boxmyagent backends
```

Login prompts without echo and saves the key to macOS Keychain or the Linux secret service through `secret-tool`. For automation and SDKs, supply `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` through a secret manager. Keep the token out of source files and command arguments. Confirm the expected project, `protocol` of `v1`, available backend and scopes before uploading files.

Once `doctor` succeeds, [copy the sample and run the test](quickstart.md#choose-a-starting-point) using the existing controller path. For a refused connection or a certificate problem, [check the first error](first-error.md).

## Try a disposable session on macOS

For the [bundled demo](install.md#run-the-bundled-demo) and the [interactive kit](quickstart.md#mac-with-a-podman-machine), use a running Podman machine with the prerequisites above. The first two checks below apply to both paths.

The remaining steps are for a **source build**. Have Go 1.26.12 or later, Make, a C compiler and Python 3.10 or later available on the Mac.

The source build also needs access to the checkout and Go module cache. It uses a cached Go image with networking disabled.

```sh
podman machine inspect
podman machine ssh 'command -v bwrap && command -v unshare && python3 --version'
```

For a source build, check that the image is available.

```sh
podman image exists docker.io/library/golang:1.26.12
```

If the image is missing, obtain and review it before running the build. You can set `GO_BUILD_IMAGE` to an approved local image with the matching Go toolchain and a C compiler. From the checkout root, run the following.

```sh
export CART_ROOT="$PWD"
go mod download
make local
```

The new shell opens a temporary copy of the shopping cart project with the CLI and project key configured. Continue at [Check the project and upload selection](quickstart.md#check-the-project-and-upload-selection) in that shell. Do not start a second demo. Copy any reports you need elsewhere before typing `exit`. The helper stops the controller and removes its temporary state. For an automated check, run `make demo` from the checkout root with Node.js 22.18 or later installed. Use trusted examples only because the namespace provider shares the VM kernel.

## Check the Python and TypeScript clients

Use these checks for the SDKs bundled in the kit or source checkout. For a [registry install](install.md#install-an-sdk), check the client from your application with the [Python](sdk.md) or [Node.js](typescript.md) example instead. Start the bundled checks in the unpacked kit or checkout root. If you are in the demo shell, run `cd "$CART_ROOT"` first. The following read-only calls need both environment credentials even when the CLI has a saved login. Both clients add `/v1` to the service origin. Neither follows redirects. Checkout submission and artifact downloads also need the matching CLI on `PATH` or an absolute `cli` path in the client constructor.

Python 3.10 or later can load the module directly. Scope `PYTHONPATH` to the invocation so it does not affect unrelated applications.

```sh
PYTHONPATH="$PWD/sdk/python" python3 -B - <<'PY'
from boxmyagent import Client
health = Client().request("GET", "/health")
print(health.project, health.protocol, health.ok)
PY
```

For TypeScript, use Node.js 22.18 or later with native TypeScript support. No npm install is required for this call. If needed, set `NODE_EXTRA_CA_CERTS` to the trusted issuer bundle before starting Node.

```sh
node --input-type=module - <<'JS'
import {Client} from './sdk/typescript/boxmyagent.ts'
const health = await new Client().request('GET', '/health')
console.log(health.project, health.protocol, health.ok)
JS
```

Both checks should report the same project, `v1` and a true health value. Continue with [your first Python run](first-python.md) or [your first TypeScript run](first-typescript.md). See the [CLI guide](cli.md) for IDs and output or [troubleshooting](troubleshooting.md) for authentication or transport problems.
