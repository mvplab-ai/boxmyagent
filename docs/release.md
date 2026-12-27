# Build and verify a BoxMyAgent release

Use [the installer](../website/pages/install.md) to run the software. This page is for maintainers who produce release assets from source.

## Automated checks and release drafts

[GitHub Actions](../scripts/ci/README.md) runs the checks for pushes and pull requests. Use the manual release workflow to rehearse the build without publishing. A new upstream version tag stages the verified Linux installers, helper, checksums and offline documentation in a draft for maintainer review. Optional Mac signing uses an independent local step. Apple credentials do not belong on the Linux builder.

The `v0.1.0-alpha.5` prerelease updates both Linux architectures. The one-line installer updates client tools only and keeps macOS on `v0.1.0-alpha.2`. [Upgrade the Linux controller separately](install.md#verify-upgrade-and-roll-back) for the local readiness change and the [optional Python cache](../website/pages/runtime-contract.md#optional-local-python-bytecode-cache). Refresh the application’s Python SDK copy for the lighter reinforcement learning guest helper.

| Platform | arm64 | amd64 | Verification |
| --- | --- | --- | --- |
| Linux | [Linux arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.5/boxmyagent-install-linux-arm64) | [Linux amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.5/boxmyagent-install-linux-amd64) | [v0.1.0-alpha.5 SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.5/SHA256SUMS) |
| macOS | [Mac arm64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-arm64) | [Mac amd64](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/boxmyagent-install-darwin-amd64) | [v0.1.0-alpha.2 SHA256SUMS](https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.2/SHA256SUMS) |

Keep the single top-level `tag=` assignment in [install.sh](../scripts/install.sh). The builder rewrites it for each Linux candidate. The separate `mac_tag=` pin changes only after review of a new macOS release. Never combine the two manifests or fall back to a different release after a failed check.

## Inputs and boundaries

Use a clean checkout of the exact candidate commit on a Linux builder. The builder needs Git, Go 1.26.12, Python 3.12 or later, binutils, and the GNU C toolchains and glibc development files for arm64 and amd64. The default compiler names are `aarch64-linux-gnu-gcc` and `x86_64-linux-gnu-gcc`. Override them with `--arm64-cc` and `--amd64-cc` if necessary. Prepare the module cache from `go.sum`, then build with network access disabled.

```sh
go mod download
go mod verify
make test
make docs docs-test
python3 -I -B scripts/release.py --version v0.1.0-alpha.5 --out dist/candidates
python3 -I -B scripts/ci/stage_release.py --input dist/candidates \
  --output dist/v0.1.0-alpha.5 --version v0.1.0-alpha.5 --commit "$(git rev-parse HEAD)"
```

Use new output directories. Run staging as an ordinary user on Linux amd64 with `qemu-aarch64` and the arm64 sysroot at `/usr/aarch64-linux-gnu`. The packager reads tracked files from `HEAD`. It builds the native CLI, MCP adapter and installer without CGO. Each candidate kit includes a matching Linux controller with CGO SQLite and dynamically linked system glibc. Check the highest glibc version printed by the builder against the advertised minimum. The Mac kit places this controller under `bin/linux` for the Podman machine. The Linux kit adds the service launcher, preflight, systemd unit and the staging installer. No VM images or build caches are distributed.

Review the staged directory `dist/v0.1.0-alpha.5` for the Linux prerelease. It contains two Linux installers, `install.sh`, `boxmyagent-docs.zip` and `SHA256SUMS`. Keep the unsigned Mac candidates in `dist/candidates` out of the release. A later Mac release can use [local signing and notarization](../scripts/ci/README.md#optional-signed-mac-kits).

The helper script selects an installer using the operating system and CPU type and checks it against `SHA256SUMS`. Checksums catch corruption. A checksum served with a compromised asset could also be changed. Use trusted release origins and retain an independently reviewed copy of the hashes. The kit includes [LICENSE](../LICENSE) and [third-party notices](../THIRD_PARTY_NOTICES.md). Update the notices whenever toolchains, build inputs or included dependencies change.

## Candidate checks

1. From a fresh checkout, verify the source revision, ordinary build, tests, links and exported documentation. Inspect history and archive contents for private data. Confirm the repository owner and target commit before creating a release.
2. Download the complete asset set for each release to a separate empty directory. Run `sha256sum -c SHA256SUMS` on Linux or `shasum -a 256 -c SHA256SUMS` on macOS from that directory. For an individual installer, use [the filename-specific verification steps](../website/pages/install.md#download-and-verify-the-installer). Check `--version` on the installer, both installed tools and the Linux controller against the selected kit’s target platform, tag and full commit.
3. Use a regular user and an empty absolute prefix. Test installation, `--check`, an identical reinstall and refusal to overwrite drifted files without `--replace`. Confirm that a symlink or a mismatched checksum stops the operation.
4. Run `--unpack` into a new directory. Inspect all bundled paths. Run `--demo` on each available prepared host. Confirm the expected failure, retrieved XML, corrected result and removal of temporary data. Document any emulated targets and missing runtime coverage.
5. Stage the Linux service with `python3 -I -B scripts/install.py server --destdir "$stage"` from the extracted Linux kit. Use a new, private, absolute directory for `stage`. Repeat with `--check`. Live service upgrades require separate backup and restore evidence.
6. After uploading, download the complete release independently and compare every hash. Check the unauthenticated path from the installation guide. Document any signing or platform limitations in the release notes.

For alpha.5, also check the [local cache smoke test](../proof/latency/local_cache.py) on a prepared Linux development host. Verify an ordinary run with caching off, then check that the guest can read the prepared bytecode but cannot write to its mount. Confirm shutdown removes the prepared directory. Record controller startup separately from [repeated commands](../website/pages/sandbox-latency.md#local-startup-and-repeated-python-tests).

## Client rollback and removal

Close running commands and editor sessions before replacing the client. Keep the verified previous installer. Check the prefix and use `--replace` to install the previous version, then run that installer's `--check`. Check the reported version and the controller's supported capabilities before sending more work.

To uninstall, first run the matching installer's `--check` and confirm the exact location with `command -v boxmyagent` and `command -v boxmyagent-mcp`. Remove only those two verified files from that prefix. Leave credentials, profiles, the master key, workspace data and service units alone. See the [operator instructions](install.md) for a separate service deployment.
