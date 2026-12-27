# Run CUDA jobs on dedicated GPUs

Reserve a whole NVIDIA card for one offline sandbox. Start with the client check if your operator has already qualified the host. The operator steps below cover the driver, isolation checks and GPU allocation test.

## Check your project

Connect the [CLI](cli.md) with a short-lived project key. You need `gpu` as well as permission to create, inspect, execute and remove a sandbox. The GPU permission is checked again when you dispatch a command or wake an existing workspace.

```sh
boxmyagent --json doctor
boxmyagent list
```

Find the entry named `gvisor` under `backends`. Expect `available: true`, `isolation: "runsc"`, `gpu: true` and a positive `gpu_count`. This count describes the devices visible to your project and key. Another job can still hold a reservation. A key without GPU permission sees zero cards.

![Sandbox A holds the first card while B holds the second. A third allocation is refused. After cleanup of A is confirmed, a new sandbox C can reuse its card while B keeps its original assignment.](figures/gpu-slots.svg)
A stopped or suspended sandbox still owns its card. The controller can reassign that device only after confirmed cleanup.

## Run a one-card check

Use a disposable project, a free card, 2 GiB of RAM and a guest image with Python 3 and the CUDA driver library. Run the examples from the same shell. The CLI prints an operation ID. Save it along with the sandbox ID so you can resolve an interrupted request.

```sh
set -eu
receipt=$(boxmyagent --json create --backend gvisor --network none \
  --gpu-count 1 --memory-mb 2048)
box=$(printf '%s' "$receipt" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
printf 'Sandbox %s\n' "$box"
boxmyagent status "$box"
```

Check for `state: "running"`, `network: "none"` and `gpu_count: 1`. Run this probe to initialize CUDA and count the devices visible inside the guest. It prints `Visible CUDA devices 1` on success.

```sh
boxmyagent exec "$box" -- /usr/bin/python3 -I -S -c '
import ctypes as c
driver = c.CDLL("libcuda.so.1")
count = c.c_int()
assert driver.cuInit(0) == 0
assert driver.cuDeviceGetCount(c.byref(count)) == 0
assert count.value == 1
print("Visible CUDA devices", count.value)
'
```

The sandbox holds the card between commands. When finished, remove the sandbox even if a command failed. If your shell exited, set `box` to the saved ID first. Confirm the removal operation succeeded and the ID has disappeared from the active list.

```sh
boxmyagent rm "$box"
boxmyagent list
```

Use `--gpu-count` only for a new sandbox, warmup or fresh run. Omit it to request CPU execution. Explicit zero is invalid. Device assignment belongs to the controller. A files-only fork receives no GPU or device state. GPU memory cannot be transferred through [live forks](live-forks.md).

## Qualify a host

Use a dedicated Linux machine with Docker Engine, an approved image and gVisor. Complete the [self-hosting checks](self-host.md) and review the [security model](security.md) first. Only a trusted operator should have access to the Docker socket. Never mount it into a guest.

- Use full T4, L4, A10G, A100 or H100 cards with MIG disabled or unavailable. Reserve the entire pool for one controller.
- Register the reviewed `runsc` binary directly in Docker. Enable `--nvproxy` and compute-only driver capabilities. Keep display, video, graphics and unsupported-driver overrides off.
- Install the NVIDIA container toolkit and runtime hook in legacy injection mode. Confirm the exact host driver appears in the local nvproxy support list. A successful inventory alone cannot enable GPU work.
- Use a digest-pinned image containing the matching guest binary, Python 3 at `/usr/bin/python3`, and the CUDA library and PTX compilation support provided by the approved runtime.

Run these commands from the source checkout as the unprivileged service user on the idle test host.

```sh
nvidia-smi --query-gpu=name,driver_version,mig.mode.current --format=csv
runsc nvproxy list-supported-drivers
go build -o bin/boxmyagent-gpu-check ./proof/gpu
bin/boxmyagent-gpu-check --check
```

Set `IMAGE_SHA256` to the reviewed local image ID including the `sha256:` prefix. Set `SCRATCH` to a private mode-0700 directory on a bounded filesystem reporting at most 8192 MiB. Set `EVIDENCE` to a new absolute filename in a private directory outside all guest mounts.

```sh
umask 077
bin/boxmyagent-gpu-check --image "$IMAGE_SHA256" \
  --work "$SCRATCH" --disk-mb 8192 --out "$EVIDENCE"
```

A successful run confirms that a CPU-only guest sees no GPU nodes. It checks the assigned device identity, executes a CUDA kernel and verifies 128 integer results per card. On multi-card hosts it also tests the complete set. After cleanup it checks the host again and writes a private evidence file containing hardware identifiers. Keep that file off client machines.

Add `--backend gvisor --images "$IMAGE_MAP" --gpu-proof "$EVIDENCE"` to the normal TLS server command. The default image alias in the map must resolve to the tested image. Leave outbound access off. The evidence expires after seven days. Requalify after changes to hardware, kernel, runtime, driver, toolkit or image. Stop affected workloads if isolation becomes uncertain.

## Verify the complete service

Use an empty test project with an explicit loopback URL or authenticated private tunnel. Provide its administrator key as `BOXMYAGENT_API_KEY` and a separate project key with read and execution permission but no GPU access as `BOXMYAGENT_NO_GPU_KEY`. Set `PROJECT_ID` to the disposable project. Use Python 3.10+ and Node 22.18+.

```sh
make cli
export PATH="$PWD/bin:$PATH"
python3 -I -B proof/gpu/service.py --disposable-project "$PROJECT_ID"
```

This checks the CLI and both SDKs. It requires a permission denial for the restricted key, correct CUDA output for the authorized job and confirmed removal of the original generation.

On a separate installation with exactly two qualified cards, three free sandbox slots and a 600-second lifetime allowance, also run the pair exercise. Allow at least three vCPUs and 6144 MiB of RAM. The standard single-slot systemd profile needs a separate test installation with a three-slot admission limit and independently enforced workspace quotas for this test. On a fleet worker, provide three independently bounded workspace slots and a project GPU ceiling of at least three so a third request tests physical capacity.

```sh
python3 -I -B proof/gpu/multi.py --disposable-project "$PROJECT_ID"
```

Two CUDA jobs must overlap on distinct cards. A third card request must fail while a CPU-only guest can still run. The test releases one card, checks its exact reuse, and then runs a single job on both cards. It verifies cleanup before reporting success.

## Interpret failures

| Symptom | Action |
| --- | --- |
| No GPU visible | Check the key, project policy, approved image and evidence expiry. |
| Capacity refused | Inspect existing reservations and pending cleanup. A lost response can leave a card reserved. |
| Driver check passes but the guest fails | Inspect the effective device list and CUDA libraries inside the approved guest. Stop admissions until the full test passes. |
| Deletion unconfirmed | Preserve the sandbox ID, journal and device reservation. Confirm the old runtime has stopped before reuse. |

## What the physical trials verified

On December 27, 2026, the self-hosted controller ran on a disposable Linux VM with two NVIDIA A100 PCIe 40 GB GPUs, MIG disabled, driver 580.105.08, Docker 29.9.2 and gVisor release 20261226.0. The CLI and both SDKs exercised an offline workload. The controller refused execution by a credential without GPU permission.

| Exercise | Observed result |
| --- | --- |
| Two requests for one GPU each | Separate guests used distinct cards. Their work intervals overlapped by 14.294 seconds |
| All GPUs allocated | A third GPU request was refused. A CPU-only guest could still run and saw no NVIDIA device nodes |
| Release and reuse | A new sandbox received exactly the released device. The other assignment stayed unchanged |
| Two devices in one job | The guest verified 128 CUDA outputs on each card. The controller confirmed cleanup |

Overlap measures guest work, including waits between checks. It does not quantify simultaneous kernel execution or training throughput. The VM was terminated. A sanitized result in `proof/gpu/acceptance.json` records the tested revision. It cannot enable GPU admission on another host.

An earlier single-L4 trial identified an unexpected display device in the generated device configuration. On the dedicated headless host, the operator removed the display entry and repeated the same isolation check. If your host fails a device check, keep GPU execution disabled until it meets the [host requirements](host-checklist.md).
