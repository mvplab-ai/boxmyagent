# Linux providers and image qualification

The portable CLI runs on a Mac. The providers run on Linux and never fall back to ordinary host execution. The controller must use a non-root account. Development backends require `--dev`. Use only disposable, trusted test inputs with them.

## Local development

Use a host with unprivileged user and network namespaces, `/usr/bin/unshare`, bubblewrap with `--disable-userns` and `--sync-fd`, and a merged `/usr` tree. The local provider exposes selected read-only system tools, a private temporary directory and a writable workspace and cache. It has no gateway, external network, custom root image, process-preserving suspend or memory fork. It shares the kernel. Admission budgets do not give individual processes cgroup limits here. Use a dedicated disposable VM with an external resource cap.

Run the tests on the target as the same non-root account used for the service.

```sh
BOXMYAGENT_TEST_BACKEND=local go test -count=1 -v ./internal/runtime
CGO_ENABLED=0 go build -o /tmp/boxmyagent-guest ./cmd/guest
timeout 30 python3 images/check-guest.py /tmp/boxmyagent-guest
```

The first test exercises direct argv, files, streams, exit 125, a PTY, cancellation, a busy writer and death of the process owning that writer. The second boots the guest as namespace PID 1 and verifies control descriptor isolation, rejection of a repeated command, detached child cleanup and separate framed output.

## Prebuilt Python test guest

The [GitHub package](https://github.com/orgs/mvplab-ai/packages/container/package/boxmyagent-python) supplies a Linux guest for a BoxMyAgent controller. It contains the non-root guest entrypoint, Debian 13, system Python, pytest, pip and Git. The controller supplies the workspace and the private command channel. Installing the CLI alone requires no container image.

From the matching release checkout, pull the image for the host and check the release identity and a real offline command.

```sh
version=0.1.0-alpha.6
image="ghcr.io/mvplab-ai/boxmyagent-python:$version"
docker pull "$image"
python3 -I -B images/check-image.py "$image" "$version" "$(git rev-parse "v$version^{commit}")"
docker image inspect --format '{{.Id}}' "$image"
```

The image check verifies the source and revision labels, launches the guest as PID 1 with no network, a read-only root and fresh temporary storage, and sends a pytest job through its command channel. For Podman, use `podman pull`, `ENGINE=podman` for the check and `podman image inspect`. Record the reviewed image ID in the controller's allowlist only after host qualification. The `alpha` tag moves with new prereleases. Use an exact reviewed image ID or digest in service configuration.

The [guest workflow](../.github/workflows/guest-image.yml) tests both Linux architectures natively. It pins the Debian base by manifest digest and [the public CA bundle](https://curl.se/docs/caextract.html) by date and checksum. Review and refresh both together when needed. Signed package indexes and packages come from Debian at build time, so a rebuild can have a different digest. The publication job checks the matching public release before uploading to GHCR. After the first publication, verify the package visibility and pull from a clean, signed-out client. A successful guest check does not qualify a host for gVisor, GPU, network or storage isolation.

## Reviewed images

Build on a trusted host for the **target architecture**. Supply a locally cached reviewed digest for Debian 12 or 13, or Ubuntu 24.04 on amd64 or arm64. The build uses a fresh context with the guest binary, reviewed build files and a public CA bundle. It replaces distribution sources with signed HTTPS repositories and fails if indexes or package installation fail. No registry push is performed. Rebuild before indexes expire. Record the base digest, actual final image ID, package versions and release results for each run.

```sh
images/build.sh "$APPROVED_BASE_DIGEST" boxmyagent-python:review /etc/ssl/certs/ca-certificates.crt
image_id=$(docker image inspect --format '{{.Id}}' boxmyagent-python:review)
printf '{"python-tests":"%s"}\n' "$image_id" > approved-images.json
go test -c -o /tmp/boxmyagent-runtime.test ./internal/runtime
ENGINE=docker images/check-packages.sh boxmyagent-python:review /tmp/boxmyagent-runtime.test
```

Set `ENGINE=podman` for local image building and package testing on Podman. The package script exports only a local reviewed image, then runs its guest binary under bubblewrap with loopback only. The test opens a real TLS-inspecting gateway, downloads jq via APT, downloads a wheel via pip and reads the Flask repository HEAD over HTTPS. It verifies rejection of offline and plaintext requests, direct network access and gateway loss. Use a disposable Linux host with space for two unpacked copies. No test credentials are required. This test does not prove Docker or gVisor isolation.

Custom images must be approved individually. Keep the exact guest binary at `/usr/local/bin/boxmyagent-guest`, a trusted shell, trusted PATH and no extra volumes, startup hooks, secrets or background services. A tag alone is refused. Pin by full local `sha256` image ID or `repository@sha256` digest. The reviewed image and its guest constitute a trust boundary.

## Docker and gVisor qualification

The adapter targets [Docker Engine API v1.48](https://docs.docker.com/reference/api/engine/version/v1.48/) on the local `/var/run/docker.sock`. It ignores remote Docker environment variables. Access to that socket is powerful and belongs only to the trusted controller. Do not mount it in guests. Configure a pinned runsc runtime and its helpers on the host, using the systrap platform when appropriate, and confirm its configuration independently. An engine registration called `runsc` is not proof of the deployed binary. The adapter checks the daemon's runtime list and resource support, explicitly selects runsc, checks the launched instance and refuses creation warnings. Plain Docker uses runc and requires `--backend docker --dev`.

Provision storage **before first launch**. Keep the controller database and recovery reserve on their own filesystem. Mount a private bounded filesystem at `<data>/boxes`. For a single-box proof use `--max-boxes 1`, a volume of at most 10 GiB and a request of 10240 MiB. For multiple boxes use externally managed quotas with the limits visible through statfs on each workspace. Cache must share the workspace filesystem and quota. The adapter cannot provision quotas. A reported filesystem capacity greater than the requested disk limit is rejected. A shared mount alone cannot guarantee per-box space reservations. Maintain free space for snapshots, staged writes and cleanup.

Start with `--backend gvisor --images approved-images.json` in addition to the normal controller flags. Run the common tests using a private temporary directory on a bounded filesystem of at most 8192 MiB, and record the host configuration with the results.

```sh
TMPDIR="$BOUNDED_TEST_VOLUME" BOXMYAGENT_TEST_BACKEND=gvisor BOXMYAGENT_TEST_IMAGE="$image_id" \
  go test -count=1 -v ./internal/runtime
```

The guest uses a bounded newline-delimited JSON protocol over a dedicated [Docker attach stream](https://docs.docker.com/reference/cli/docker/container/attach/). It runs as non-root PID 1 without capabilities and disables dumpability. Commands receive fresh pipes or a PTY. Scope is one active command per sandbox. The guest remembers up to 10,000 command IDs in that instance. An interrupted attachment results in fencing and an uncertain outcome. There is no gRPC interoperability, guest-side cursor replay or live workload adoption after controller loss.

Keep `--verified-egress` off until an independent end-to-end test on the exact runtime passes. A qualified host must support a private read-only bind of the instance proxy directory, same-UID socket access and a usable guest loopback. The directory contains only `proxy.sock` and the public instance `ca.crt`. Use a short data path to stay within the Unix socket path length. Host security policy or runsc may refuse the connection. A failed probe stops startup. Do not weaken host policy to work around it. All outward HTTP or HTTPS requires the gateway. HTTPS is inspected and the instance CA is installed only in the guest tooling. Pinned clients may fail.
