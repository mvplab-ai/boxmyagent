# CI and release rehearsals

Branch pushes and pull requests run `ci.yml` on a standard Ubuntu runner. The test job has read access to the source and uses no signing or cloud credentials. It runs the repository tests, including the Go race detector, Python and TypeScript SDKs, anonymous download helper, client fixtures, offline proofs and documentation checks. Hardware qualification is separate.

## Rehearse a release

Use the **Release** workflow's **Run workflow** button, or run this command with the GitHub CLI.

```sh
gh workflow run release.yml --repo mvplab-ai/boxmyagent --ref main -f version=v0.0.0-dry-run
```

Choose the branch or tag with `--ref`. The optional override above sets the version embedded in a rehearsal. The workflow validates the selected commit, runs CI, builds four candidates with `scripts/release.py`, and checks the final Linux asset set. A manual run never uploads artifacts or creates a release, even when the selected ref is a tag. Inspect the build log for the test results.

The x86-64 runner executes the Linux amd64 installer directly and the Linux arm64 installer with QEMU. Each check installs and verifies both client tools in a temporary directory, unpacks the kit, checks all four program identities and verifies a real SQLite backup and restore. The arm64 controller uses the cross compiler's glibc sysroot. The two macOS kits receive structural checks for Mach-O architectures, ZIP integrity and matching Linux controllers. These checks provide no macOS runtime or signing evidence.

The native Linux runner also runs the packaged installer demo and [prepared bytecode proof](../../proof/latency/local_cache.py). Both checks use temporary development controllers, bubblewrap and the runner’s system Python. They verify the failing cart, the corrected cart, collected XML and cleanup. Only the second check enables the read-only cache. The disposable Ubuntu build job loads a temporary AppArmor profile for these two non-root test processes to create user namespaces. The job removes it on exit. The installer does not set host policy.

## Review a release draft

A newly created upstream version tag such as `v1.2.3-rc.1` follows the same checks. The workflow transfers just these files to a separate job for up to one day. Actions artifacts in a public repository can be downloadable before a draft is published.

- `boxmyagent-install-linux-amd64` and `boxmyagent-install-linux-arm64`
- `boxmyagent-docs.zip` with the offline site rooted at `index.html`
- `install.sh` pinned to the tag and `SHA256SUMS` for all four assets

Only the draft job receives write access. It runs no repository code, verifies the tag still resolves to the tested commit, checks all four file hashes and creates a draft against the existing tag. It cannot create a missing tag or replace a published release. A hyphenated version is marked as a prerelease. Protect the release tag pattern against updates and deletion in repository rules. Review the draft and verify the downloaded bytes before approving publication.

## Optional signed Mac kits

Linux drafts are independent of Apple credentials. To include macOS, use the same clean commit on a Mac and a trusted copy of the five draft files. Keep signing credentials and the private work directory on the Mac. Follow the prerequisites in `scripts/sign_macos.py`.

```sh
python3 -I -B scripts/sign_macos.py --version "$TAG" --commit "$COMMIT" \
  --input "$LINUX_DRAFT" --work "$PRIVATE_WORK" --out "$SIGNED_RELEASE"
python3 -I -B scripts/sign_macos.py --verify --input "$SIGNED_RELEASE"
```

Require the verification step and native smoke tests to pass before adding the two signed installers and replacing the draft's checksum file with the signed set's manifest. Compare the Linux installer, helper and documentation hashes to the original draft. Publish only the reviewed set. Never upload the private signing workspace or unsigned candidates.
