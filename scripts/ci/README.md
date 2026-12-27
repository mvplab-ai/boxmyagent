# CI and release rehearsals

Branch pushes and pull requests run `ci.yml` on a standard Ubuntu runner. The test job has read access to the source and uses no signing or cloud credentials. It runs the repository tests, including the Go race detector, Python and TypeScript SDKs, anonymous download helper, client fixtures, offline proofs and documentation checks. Hardware qualification is separate.

## Rehearse a release

Use the **Release** workflow's **Run workflow** button, or run this command with the GitHub CLI.

```sh
gh workflow run release.yml --repo mvplab-ai/boxmyagent --ref main -f version=v0.0.0-dry-run
```

Choose the branch or tag with `--ref`. The dry-run value selects the checked-in SDK version. The workflow validates the selected commit, runs CI, builds four candidates with `scripts/release.py`, and checks the final Linux asset set. A manual run never uploads artifacts or creates a release, even when the selected ref is a tag. Inspect the build log for the test results.

The x86-64 runner executes the Linux amd64 installer directly and the Linux arm64 installer with QEMU. Each check installs and verifies both client tools in a temporary directory, unpacks the kit, checks all four program identities and verifies a real SQLite backup and restore. The arm64 controller uses the cross compiler's glibc sysroot. The two macOS kits receive structural checks for Mach-O architectures, ZIP integrity and matching Linux controllers. These checks provide no macOS runtime or signing evidence.

The native Linux runner also runs the packaged installer demo and [prepared bytecode proof](../../proof/latency/local_cache.py). Both checks use temporary development controllers, bubblewrap and the runner’s system Python. They verify the failing cart, the corrected cart, collected XML and cleanup. Only the second check enables the read-only cache. The disposable Ubuntu build job loads a temporary AppArmor profile for these two non-root test processes to create user namespaces. The job removes it on exit. The installer does not set host policy.

## Review a release draft

A newly created upstream version tag such as `v1.2.3-rc.1` follows the same checks. The workflow transfers just these files to a separate job for up to one day. Actions artifacts in a public repository can be downloadable before a draft is published.

- `boxmyagent-install-linux-amd64` and `boxmyagent-install-linux-arm64`
- `boxmyagent-docs.zip` with the offline site rooted at `index.html`
- Python wheel and source distribution, and the compiled npm tarball with TypeScript declarations
- `install.sh` pinned to the tag and `SHA256SUMS` for all seven assets

Only the draft job receives write access. It runs no repository code, verifies the tag still resolves to the tested commit, checks all seven file hashes and creates a draft against the existing tag. It cannot create a missing tag or replace a published release. A hyphenated version is marked as a prerelease. Protect the release tag pattern against updates and deletion in repository rules. Review the draft and verify the downloaded bytes before approving publication.

## Publish the SDKs and Python guest

1. Update `sdk/python/pyproject.toml`, the npm package and lockfile in `sdk/typescript`, the Linux pin in `scripts/install.sh`, its test and the guides. For Git tag `v0.1.0-alpha.6`, use npm and image version `0.1.0-alpha.6` and Python version `0.1.0a6`. Stable versions use the same three numbers everywhere. Prerelease markers `alpha`, `beta` and `rc` map to Python `a`, `b` and `rc`.
2. Rehearse `release.yml` on the candidate branch. The default dry run resolves the version from the npm manifest. An explicit version must match the package. The rehearsal builds both guest architectures without publishing. It tests SDK installation in clean environments and verifies the package contents, license and versions.
3. Push a new matching tag at the reviewed commit. Check the draft and all seven checksums. Install the wheel and npm tarball into empty directories outside the source checkout. Test submission, disconnection, report retrieval and cleanup on a disposable host.
4. Publish the draft with the maintainer account. GitHub's `release.published` event starts [packages.yml](../../.github/workflows/packages.yml). The workflow checks the release tag, commit and GitHub digests, then publishes the exact SDK archives. Each registry verifies the published artifact against the approved bytes. The [image workflow](../../.github/workflows/guest-image.yml) builds and tests non-root guests on native Linux runners and pushes a single image index with two platforms. The `alpha` tag tracks the alpha line. Prefer a reviewed digest for deployment.
5. Check the public PyPI version, npm tarball and anonymous registry pull independently. On first use, confirm the GHCR package is public and linked to this repository. Validate the matching image ID on the target host before adding it to the allowlist. Update the public installer and docs after checking the release.

Configure the PyPI and npm trusted publishers for `mvplab-ai/boxmyagent`, workflow `packages.yml` and respective GitHub environments `pypi` and `npm`. Restrict both environments to release tags. The upload jobs request short-lived identities. Never place registry tokens in this repository. For a new package, use PyPI’s pending publisher setup. Bootstrap npm with the verified public tarball from the maintainer account, then enable GitHub trusted publishing in the package settings. Keep the publish workflow at the registered filename. [npm requires a first successful trusted publish within two days](https://docs.npmjs.com/trusted-publishers/#trusted-publisher-configuration-expiry). Verifying an identical existing tarball does not exercise that permission. Check the binding before the next upload and renew an expired configuration if necessary.

To retry one registry after a failed upload, choose a published tag and one of `pypi`, `npm` or `ghcr`. For example, to verify or reconcile the alpha.6 PyPI files, run the following command.

```sh
gh workflow run packages.yml --repo mvplab-ai/boxmyagent --ref v0.1.0-alpha.6 -f target=pypi
```

If npm reports that a version is processing, let the workflow check for up to five minutes. It retries only the metadata read. Confirm the exact version and integrity before retrying a job. A retry must match the existing public artifacts. If the published version differs, investigate and cut a new version. Do not overwrite a published version or recreate a tag.

## Optional signed Mac kits

Linux drafts are independent of Apple credentials. To include macOS, use the same clean commit on a Mac and a trusted copy of the five draft files. Keep signing credentials and the private work directory on the Mac. Follow the prerequisites in `scripts/sign_macos.py`.

```sh
python3 -I -B scripts/sign_macos.py --version "$TAG" --commit "$COMMIT" \
  --input "$LINUX_DRAFT" --work "$PRIVATE_WORK" --out "$SIGNED_RELEASE"
python3 -I -B scripts/sign_macos.py --verify --input "$SIGNED_RELEASE"
```

Require the verification step and native smoke tests to pass before adding the two signed installers and replacing the draft's checksum file with the signed set's manifest. Compare the Linux installer, helper and documentation hashes to the original draft. Publish only the reviewed set. Never upload the private signing workspace or unsigned candidates.
