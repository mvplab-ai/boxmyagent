# Build and verify a BoxMyAgent release

Use [the installer](../website/pages/install.md) to run the software. This page is for maintainers who produce release assets from source.

## Automated checks and release drafts

[GitHub Actions](../scripts/ci/README.md) runs the checks for pushes and pull requests. Use the manual release workflow to rehearse the build without publishing. A new upstream version tag stages the verified Linux installers, helper, checksums and offline documentation in a draft for maintainer review. Optional Mac signing uses an independent local step. Apple credentials do not belong on the Linux builder.

## Inputs and boundaries

Use a clean checkout of the exact candidate commit on a Linux builder. The builder needs Git, Go 1.26.12, Python 3.12 or later, binutils, and the GNU C toolchains and glibc development files for arm64 and amd64. The default compiler names are `aarch64-linux-gnu-gcc` and `x86_64-linux-gnu-gcc`. Override them with `--arm64-cc` and `--amd64-cc` if necessary. Prepare the module cache from `go.sum`, then build with network access disabled.

```sh
go mod download
go mod verify
make test
make docs-test
python3 -I -B scripts/release.py --version v0.1.0-alpha.2 --out dist/v0.1.0-alpha.2
```

The output directory must be new. The packager reads tracked files from `HEAD`. It builds the native CLI, MCP adapter and installer without CGO. Each kit includes a matching Linux controller with CGO SQLite and dynamically linked system glibc. Check the highest glibc version printed by the builder against the advertised minimum. The Mac kit places this controller under `bin/linux` for the Podman machine. The Linux kit adds the service launcher, preflight, systemd unit and the staging installer. No VM images or build caches are distributed.

The helper script selects an installer using the operating system and CPU type and checks it against `SHA256SUMS`. Checksums catch corruption. A checksum served with a compromised asset could also be changed. Use trusted release origins and retain an independently reviewed copy of the hashes. The kit includes [LICENSE](../LICENSE) and [third-party notices](../THIRD_PARTY_NOTICES.md). Update the notices whenever toolchains, build inputs or included dependencies change.

## Candidate checks

1. From a fresh checkout, verify the source revision, ordinary build, tests, links and exported documentation. Inspect history and archive contents for private data. Confirm the repository owner and target commit before creating a release.
2. In an empty download directory run `sha256sum -c SHA256SUMS` on Linux or `shasum -a 256 -c SHA256SUMS` on macOS. Check `--version` on the installer, both installed tools and the Linux controller. The target platform, tag and full commit must match.
3. Use a regular user and an empty absolute prefix. Test installation, `--check`, an identical reinstall and refusal to overwrite drifted files without `--replace`. Confirm that a symlink or a mismatched checksum stops the operation.
4. Run `--unpack` into a new directory. Inspect all bundled paths. Run `--demo` on each available prepared host. Confirm the expected failure, retrieved XML, corrected result and removal of temporary data. Document any emulated targets and missing runtime coverage.
5. Stage the Linux service with `python3 -I -B scripts/install.py server --destdir "$stage"` from the extracted Linux kit. Use a new, private, absolute directory for `stage`. Repeat with `--check`. Live service upgrades require separate backup and restore evidence.
6. After uploading, download the complete release independently and compare every hash. Check the unauthenticated path from the installation guide. Document any signing or platform limitations in the release notes.

## Client rollback and removal

Close running commands and editor sessions before replacing the client. Keep the verified previous installer. Check the prefix and use `--replace` to install the previous version, then run that installer's `--check`. Check the reported version and the controller's supported capabilities before sending more work.

To uninstall, first run the matching installer's `--check` and confirm the exact location with `command -v boxmyagent` and `command -v boxmyagent-mcp`. Remove only those two verified files from that prefix. Leave credentials, profiles, the master key, workspace data and service units alone. See the [operator instructions](install.md) for a separate service deployment.
