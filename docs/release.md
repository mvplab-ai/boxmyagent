# Build and verify a BoxMyAgent release

Use [the installer](../website/pages/install.md) to run the software. This page is for maintainers who produce release assets from source.

## Automated checks and release drafts

[GitHub Actions](../scripts/ci/README.md) runs the checks for pushes and pull requests. Use the manual release workflow to rehearse the build without publishing. A new upstream version tag stages the verified Linux installers, helper, SDK packages, checksums and offline documentation in a draft for maintainer review. Optional Mac signing uses an independent local step. Apple credentials do not belong on the Linux builder.

The `v0.1.0-alpha.6` prerelease covers both Linux architectures. The one-line installer installs client tools only and keeps macOS on `v0.1.0-alpha.2`. [Upgrade the Linux controller separately](install.md#verify-upgrade-and-roll-back). The alpha.5 [local readiness and cache study](../website/pages/sandbox-latency.md#local-startup-and-repeated-python-tests) documents a previous development build.

| Platform | arm64 | amd64 | Verification |
| --- | --- | --- | --- |
| Linux | [Linux arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-install-linux-arm64) | [Linux amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-install-linux-amd64) | [v0.1.0-alpha.6 SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/SHA256SUMS) |
| macOS | [Mac arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-arm64) | [Mac amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-amd64) | [v0.1.0-alpha.2 SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/SHA256SUMS) |

Keep the single top-level `tag=` assignment in [install.sh](../scripts/install.sh). The builder rewrites it for each Linux candidate. The separate `mac_tag=` pin changes only after review of a new macOS release. Never combine the two manifests or fall back to a different release after a failed check.

## SDK and guest image releases

The [package workflow](../.github/workflows/packages.yml) runs on publication of a release or a manual dispatch. Check the workflow results and each registry separately. A draft or a successful installer build does not establish that a package can be installed publicly.

| Channel | Version for this release | What to verify outside the checkout |
| --- | --- | --- |
| PyPI | `boxmyagent==0.1.0a6` | Install in a clean virtual environment and import `Client` from `boxmyagent` and `SandboxEnv` from `boxmyagent_rl`. |
| npm | `boxmyagent@0.1.0-alpha.6` | Use an empty project, import `Client` in an ES module and check TypeScript declarations. |
| GitHub Container Registry | `ghcr.io/mvplab-ai/boxmyagent-python:0.1.0-alpha.6` | Check the source revision and both Linux platforms, pull by digest and [qualify the guest](../website/pages/self-host.md#build-and-qualify-a-guest-image) on each target host. |

Test the [documented install commands](../website/pages/install.md#install-an-sdk) without registry credentials. With a disposable project and matching CLI, check each SDK’s remote health call, checkout submission, artifact download and cleanup. Retain the version, commit and image digests. If one channel is unavailable, identify it explicitly and point users to the bundled SDK sources or local image build. Do not overwrite published artifacts.

## Inputs and boundaries

Use a clean checkout of the exact candidate commit on a Linux builder. The SDK stage needs Python venv support, pip, Node.js 24 and npm with access to the public build dependencies. The builder needs Git, Go 1.26.12, Python 3.12 or later, binutils, and the GNU C toolchains and glibc development files for arm64 and amd64. The default compiler names are `aarch64-linux-gnu-gcc` and `x86_64-linux-gnu-gcc`. Override them with `--arm64-cc` and `--amd64-cc` if necessary. Prepare the module cache from `go.sum`, then build with network access disabled.

```sh
go mod download
go mod verify
make test
make docs docs-test
python3 -I -B scripts/release.py --version v0.1.0-alpha.6 --out dist/candidates
python3 -I -B scripts/ci/stage_release.py --input dist/candidates \
  --output dist/v0.1.0-alpha.6 --version v0.1.0-alpha.6 --commit "$(git rev-parse HEAD)"
bash scripts/ci/stage_sdks.sh v0.1.0-alpha.6 dist/v0.1.0-alpha.6
```

Use new output directories. Run staging as an ordinary user on Linux amd64 with `qemu-aarch64` and the arm64 sysroot at `/usr/aarch64-linux-gnu`. The packager reads tracked files from `HEAD`. It builds the native CLI, MCP adapter and installer without CGO. Each candidate kit includes a matching Linux controller with CGO SQLite and dynamically linked system glibc. Check the highest glibc version printed by the builder against the advertised minimum. The Mac kit places this controller under `bin/linux` for the Podman machine. The Linux kit adds the service launcher, preflight, systemd unit and the staging installer. No VM images or build caches are distributed.

Review the staged directory `dist/v0.1.0-alpha.6` for the Linux prerelease. It contains two Linux installers, `install.sh`, `boxmyagent-docs.zip`, a Python wheel, a Python source archive, an npm tarball and `SHA256SUMS`. Follow the [registry release steps](../scripts/ci/README.md#publish-the-sdks-and-python-guest). Keep the unsigned Mac candidates in `dist/candidates` out of the release. A later Mac release can use [local signing and notarization](../scripts/ci/README.md#optional-signed-mac-kits).

The helper script selects an installer using the operating system and CPU type and checks it against `SHA256SUMS`. Checksums catch corruption. A checksum served with a compromised asset could also be changed. Use trusted release origins and retain an independently reviewed copy of the hashes. The kit includes [LICENSE](../LICENSE) and [third-party notices](../THIRD_PARTY_NOTICES.md). Update the notices whenever toolchains, build inputs or included dependencies change.

## Candidate checks

1. From a fresh checkout, verify the source revision, ordinary build, tests, links and exported documentation. Inspect history and archive contents for private data. Confirm the repository owner and target commit before creating a release.
2. Download the complete asset set for each release to a separate empty directory. Run `sha256sum -c SHA256SUMS` on Linux or `shasum -a 256 -c SHA256SUMS` on macOS from that directory. For an individual installer, use [the filename-specific verification steps](../website/pages/install.md#download-and-verify-the-installer). Check `--version` on the installer, both installed tools and the Linux controller against the selected kit’s target platform, tag and full commit.
3. Use a regular user and an empty absolute prefix. Test installation, `--check`, an identical reinstall and refusal to overwrite drifted files without `--replace`. Confirm that a symlink or a mismatched checksum stops the operation.
4. Run `--unpack` into a new directory. Inspect all bundled paths. Run `--demo` on each available prepared host. Confirm the expected failure, retrieved XML, corrected result and removal of temporary data. Document any emulated targets and missing runtime coverage.
5. Stage the Linux service with `python3 -I -B scripts/install.py server --destdir "$stage"` from the extracted Linux kit. Use a new, private, absolute directory for `stage`. Repeat with `--check`. Live service upgrades require separate backup and restore evidence.
6. After uploading, download the complete release independently and compare every hash. Check the unauthenticated path from the installation guide. Document any signing or platform limitations in the release notes.

Also check the [local cache smoke test](../proof/latency/local_cache.py) on a prepared Linux development host. Verify an ordinary run with caching off, then check that the guest can read the prepared bytecode but cannot write to its mount. Confirm shutdown removes the prepared directory. Record controller startup separately from [repeated commands](../website/pages/sandbox-latency.md#local-startup-and-repeated-python-tests).

## Client rollback and removal

Close running commands and editor sessions before replacing the client. Keep the verified previous installer. Check the prefix and use `--replace` to install the previous version, then run that installer's `--check`. Check the reported version and the controller's supported capabilities before sending more work.

To uninstall, first run the matching installer's `--check` and confirm the exact location with `command -v boxmyagent` and `command -v boxmyagent-mcp`. Remove only those two verified files from that prefix. Leave credentials, profiles, the master key, workspace data and service units alone. See the [operator instructions](install.md) for a separate service deployment.
