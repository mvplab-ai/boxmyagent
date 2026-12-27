# Phase 5 · NVIDIA compute

GPU execution defaults off. Only a dedicated, independently reviewed Linux host running Docker Engine and gVisor can qualify. An NVIDIA device, a Docker runtime registration or a successful CPU test is insufficient. Keep this feature off on the development Mac, its Linux VM, Kubernetes, plain Docker and local namespace workers.

## Security and prerequisites

The [gVisor GPU guide](https://gvisor.dev/docs/user_guide/gpu/) explains the nvproxy boundary and its selected driver versions. CUDA requests still reach the host driver. Patch the host, review the driver and toolkit, and use a dedicated machine. Review [NVIDIA GPU enumeration](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/docker-specialized.html) and [Docker Engine device requests](https://docs.docker.com/reference/api/engine/version/v1.48/). Keep driver helpers, evidence, container daemon socket and controller keys outside all workspace mounts.

- Start with the [Linux provider prerequisites](../../images/README.md), including non-root execution, a private guest channel, enforced storage limits and independent CPU conformance. The GPU path requires the standard local Docker Engine socket, a reviewed, digest-pinned boxmyagent guest image with Python 3 at `/usr/bin/python3`, and a functional CUDA driver and PTX JIT injection path. No Python ML packages are needed.
- Register Docker's `runsc` runtime directly with root-owned `/usr/bin/runsc` or `/usr/local/bin/runsc`. Include `--nvproxy`. The deliberately narrow argument allowlist accepts systrap and compute-only or compute/utility nvproxy ceilings. Leave unsupported-driver overrides, display, graphics, video and privileged features disabled. The [Docker runtime integration](https://gvisor.dev/docs/user_guide/gpu/#docker) uses the NVIDIA toolkit's legacy injection path. This build expects the root-owned container CLI and runtime hook in `/usr/bin`. It does not modify any host config.
- All detected cards must be full NVIDIA T4, L4, A10G, A100 or H100 devices with MIG disabled or unavailable. Every driver must exactly match an entry from `runsc nvproxy list-supported-drivers`. Different devices, a changed kernel, Engine, runsc, toolkit, hook, runtime configuration, driver, image or expired evidence require a new trial. Keep unattended hardware and software changes blocked while qualified work is running.
- Use one controller for the entire GPU pool. Allocate a full card exclusively to one sandbox. Do not run an unrelated GPU workload on the same hardware. The controller retains the reservation through uncertain termination. Only verified cleanup releases it. Shared memory, graphics, video, MIG partitions, GPU suspend state, memory snapshots and live forks are outside this qualification. A files-only fork gets a CPU-only child.

### Headless L4 example

An offline trial used Ubuntu 24.04, a single L4, the kernel-matched 580.196.07 open server driver and gVisor release-20261226.0 with systrap and compute-only nvproxy. Check the exact installed driver against the local supported list before every qualification. Use a reviewed, supported combination for your host.

On this host the generated Container Device Interface (CDI) specification included `/dev/nvidia-modeset` even after the display modules were unloaded. The isolation check correctly rejected the workload. The dedicated headless host needed a compute-only device specification, with automatic display module loading and regeneration of the broader specification disabled. The only allowed NVIDIA nodes on that one-card host were `nvidia0`, `nvidiactl`, `nvidia-uvm` and `nvidia-uvm-tools`. Inspect the effective guest devices after any toolkit refresh. Exclude display nodes even when they cannot be opened. Always repeat the CPU control and CUDA qualification before admitting workloads.

## Operator qualification

Run on the idle, dedicated target as the unprivileged service user. Verify hardware and software versions without starting a workload.

```sh
go build -o bin/boxmyagent-gpu-check ./proof/gpu
bin/boxmyagent-gpu-check --check
```

A successful preflight does not authorize any devices. Prepare a private scratch directory on a quota-backed filesystem visible as at most 8192 MiB, and a separate private evidence directory outside all guest mounts. Replace the shell variables with reviewed absolute paths and the immutable local image ID.

```sh
umask 077
bin/boxmyagent-gpu-check --image "$IMAGE_SHA256" --work "$SCRATCH" --disk-mb 8192 --out "$EVIDENCE"
```

The harness uses fresh, offline, non-root containers with the real guest channel. It first verifies that a CPU-only sandbox has no GPU device nodes. For each card it checks exclusive enumeration by UUID, JIT loads a fixed CUDA kernel and checks 128 independent integer outputs from GPU memory. With multiple cards it repeats the computation on the complete set. The witness uses the [CUDA driver API](https://docs.nvidia.com/cuda/cuda-driver-api/) with isolated Python startup. Cleanup must be confirmed after each trial. The harness repeats host discovery before publishing a new mode-0600 JSON record. It never overwrites an existing proof. Treat the record as a trusted operator assertion. It contains private device identifiers and is not remote attestation.

Configure the single-host daemon with `--backend gvisor --images "$IMAGE_MAP" --gpu-proof "$EVIDENCE"` and the normal data, key and TLS flags. Set the approved default image alias to the tested digest. Keep networking disabled. The evidence must be an absolute path to a private regular file owned by root or the service user. It expires seven days after the successful test. A changed proof or host blocks subsequent starts and dispatches. Revoke the affected sandbox and explicitly stop running work if isolation becomes uncertain.

Require `gpu` to allocate, use or wake a GPU sandbox, including an existing one. Also grant the corresponding permissions for commands, terminals or file operations. Use an explicit count when creating a sandbox. Capability discovery returns counts. Never pass a host UUID through a client command or upload.

```sh
boxmyagent doctor
boxmyagent create --name compute-check --gpu-count 1
boxmyagent status compute-check
boxmyagent exec compute-check -- python3 -c 'import ctypes; assert ctypes.CDLL("libcuda.so.1").cuInit(0)==0'
boxmyagent rm compute-check
```

Check that an invalid image, missing qualification, or a second claim beyond capacity fails before execution. Docker receives the exact reserved UUID list through a compute-only device request. Every GPU boot runs the fixed witness before readiness. Recheck the daemon-reported device request on each new control session. No allocation silently downgrades to CPU.

## Opt-in service acceptance

Use an existing, qualified controller and an empty disposable project with one free card, 2 GiB of memory and at least five minutes of sandbox lifetime. Run from the module root with Node 22.18+ and Python 3.10+. Set `BOXMYAGENT_URL` to a trusted loopback service or private tunnel, for example `https://127.0.0.1:8787`. Use a certificate trusted by all three clients when using TLS. Supply two distinct credentials from the same project through your secret manager. Use an administrator key for `BOXMYAGENT_API_KEY` and a project-wide key with `read` and `exec` but no `gpu` or admin rights for `BOXMYAGENT_NO_GPU_KEY`. No keys are created or revoked.

```sh
make cli
export PATH="$PWD/bin:$PATH"
python3 -I -B proof/gpu/service.py --disposable-project "$PROJECT_ID"
```

The test checks both identities and capabilities before submitting a request. The Python SDK requests one short-lived offline GPU sandbox. The CLI verifies its backend, identity and GPU count. The restricted key must be able to read that sandbox and receive a permission denial on an attempted command. The TypeScript SDK then runs the fixed 128-cell CUDA computation. Device identity stays inside the guest. The test verifies command status, output and deletion of the same generation. On a lost creation reply or unconfirmed cleanup, inspect the printed temporary name before retrying. This test never changes runtime settings, writes qualification records or provisions infrastructure.

### Two-card scheduling

The [December 27, 2026 result](acceptance.json) records a real two-A100 trial of the single-host service at `da90efd`. Independent guest workloads overlapped for 14.294 seconds. The [GPU guide](../../website/pages/gpu.md#what-the-physical-trials-verified) explains the controls and limitations. The record contains no device IDs and cannot serve as a host proof.

Run this additional exercise on a dedicated, empty, single-host project with **exactly two** qualified GPUs. Use the same two keys and loopback endpoint as above. Provide capacity for three simultaneous sandboxes with one vCPU and 2048 MiB of memory each. Allow 600 seconds of lifetime per sandbox. The extra CPU-only sandbox proves that the rejected request was limited by devices rather than general capacity.

```sh
python3 -I -B proof/gpu/multi.py --disposable-project "$PROJECT_ID"
```

Two one-card jobs repeatedly run the 128-cell CUDA witness during overlapping intervals. A third card request must fail before allocation, while an offline CPU-only guest must see no NVIDIA nodes. After one owner is deleted the next request must receive that exact device. Its sibling must retain the original assignment. Finally one job computes on both cards and the restricted execution credential must be denied. The harness compares one-run salted device tags without writing hardware UUIDs to the controller. It requires a common host clock and verifies deletion of each named generation. If the connection is lost, inspect all printed names before retrying.

## Portable tests

`make verify-gpu-clients` runs the service acceptance workflow against a temporary SQLite controller with simulated inventory and a test provider. The CLI, both SDKs, API permissions, reservation, dispatch and cleanup are real. This check cannot qualify CUDA or any host.

```sh
go test -race -count=3 ./internal/gpu ./internal/runtime ./proof/gpu
make cli
python3 -B -m unittest discover -s proof/gpu -v
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o /dev/null ./proof/gpu
```

The Python fixture tests synthetic driver callbacks and deliberately wrong output, mismatched device identities and unexpected device nodes. The service tests use a loopback HTTP fixture with synthetic keys and real clients. They check request order, refusal before allocation, unexpected authorization, wrong output and cleanup. These tests create no hardware evidence. Linux tests independently check inventory parsing, restricted device requests, identity binding and refusal of unqualified claims.

To repeat the standalone diagnostic on an already assigned, disposable one-card machine with Python 3 and an NVIDIA driver, run `python3 -I -S proof/gpu/pod_probe.py` from the module root. The program runs the CUDA computation unprivileged, checks rejection of an unrelated UUID, and calls the strict guest test independently. Exit 2 means the direct computation passed but the strict guest check rejected the environment. Even exit 0 alone cannot enable a worker. Use the full operator qualification for that purpose.

### Additional offline CPU check

This optional test needs an already cached trusted Podman image and a reviewed runsc release with its matching `gvisor-bin` sidecars. Use a dedicated disposable Linux machine and a full local 64-hex Podman image ID. The script exports only that locally built image, replaces the guest entrypoint in a throwaway root filesystem and uses direct OCI pipes. It makes no GPU claim or host configuration change.

```sh
CGO_ENABLED=0 go build -trimpath -o bin/boxmyagent-guest ./cmd/guest
timeout 70 python3 -B proof/gpu/runsc_cpu.py --release "$RUNSC_RELEASE" \
  --image "$REVIEWED_LOCAL_IMAGE_ID" --guest "$PWD/bin/boxmyagent-guest"
```
