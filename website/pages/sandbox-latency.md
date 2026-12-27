# AI sandbox benchmarks on one Linux host

Compare workspace creation, command execution and the time to verify a fix. Measurements below come from two separate studies on one ARM64 Linux development VM.

## Local startup and repeated Python tests

Linux alpha.5 checks readiness once when creating a fresh local workspace, simplifies the Python reinforcement learning helper and adds an [optional read-only Python cache](runtime-contract.md#optional-local-python-bytecode-cache). Keep it off for short-lived controllers unless measurements on your own host justify the startup cost.

We measured these changes on December 27, 2026 with a development build before packaging alpha.5. The CLI was the same Linux alpha.4 client in both kits. These numbers describe trusted local workloads on one Fedora CoreOS 44 ARM64 VM with CPython 3.14.7. Each cell gives **median / p95** in milliseconds.

| Workload | Baseline | Development build | Pairs |
| --- | --- | --- | --- |
| Fresh local workspace, API request through successful operation | 18.8 / 22.0 | 12.2 / 15.6 | 40 |
| Existing workspace, `true` through completion over the API | 12.0 / 15.1 | 12.0 / 16.3 | 40 |
| Three Python tests, fresh CLI run, cache off | 222.6 / 239.8 | 213.2 / 230.1 | 40 |
| Three Python tests, fresh CLI run, cache prepared on the development build | 219.1 / 231.3 | 70.0 / 80.2 | 40 |
| Python SDK, reset, three actions and close, cache off | 485.1 / 525.0 | 410.9 / 428.7 | 30 |

The baseline used the alpha.4 controller and SDK. Each row has its own paired baseline. An existing workspace already skips creation, so there was little change in the shortest command. The SDK measurement includes the lighter guest helper and the workspace change. It excludes training and model inference.

**When does preparation pay off?** Importing `unittest` on this VM exposed stale bytecode for 54 modules. We compared the same development build with the cache off and on. Over 30 pairs, the [cart repair](sandbox-latency.md#two-reports-from-one-bug-fix) fell from **517.2 to 209.0 ms** at the median. Its p95 fell from 543.8 to 230.4 ms. We verified both XML reports and both workspace removals each time.

Controller startup was outside the repair timer. Preparation added a median 699 ms across 20 paired starts. Saving about 308 ms per repair offsets that cost around the third repair if one controller stays running. This estimate depends on the image and workload. A host with valid bytecode may see little improvement. Measure remote APIs and other isolation modes separately.

[Inspect the measurements and reproduction steps](https://github.com/mvplab-ai/boxmyagent/tree/v0.1.0-alpha.5/proof/latency/runtime) · [Read the technical article](https://x.com/deeponailabs/status/2137225425931878816)

## Earlier client study on alpha.2 and alpha.4

BoxMyAgent cut median time to fix a failing cart and verify both reports from 926 ms to 553 ms. A three-step reinforcement learning episode fell from 897 ms to 464 ms.

These are end-to-end client timings from December 27, 2026. We ran 900 CLI trials and 180 Python SDK trials on one ARM64 Linux VM. All completed as expected. Each row below uses 30 attempts per client unless noted. [Raw CLI samples](../../proof/latency/results/cli.json) · [Raw SDK samples](../../proof/latency/results/sdk.json) · [Reproduce the benchmark](https://github.com/mvplab-ai/boxmyagent/tree/main/proof/latency)

The tests compare [alpha.2](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) with the Linux alpha.4 candidate built from [96b738a](https://github.com/mvplab-ai/boxmyagent/commit/96b738aa17b4e2ecf293fd460c1490f6e2818638). Use the updated controller and client together. The prebuilt Mac client remains on alpha.2. Check your version with `boxmyagent --version`.

## What changed in the product?

In alpha.2 a client could check status just before the guest finished, sleep 200 ms and then discover a completed job. For a ten-millisecond command, the wait dominated the work.

The improved build lets a client [wait briefly for completion](command-execution.md#wait-for-a-short-command) on the original run ID. The controller releases its lock while the caller waits and checks permissions again before returning. The CLI and SDKs also back off between requests to older controllers. The command, its output and its cleanup still need the same durable evidence.

## Two reports from one bug fix

The [cart example](quickstart.md) has a free-shipping case and a paid order. The original function drops the shipping charge. The first run must fail exactly one assertion. The harness retrieves the saved XML, checks its hash and contents, edits a temporary copy, runs again and verifies the second report. Both temporary workspaces must be removed.

| Two-run transaction | Median | p95 | Unexpected failures |
| --- | --- | --- | --- |
| BoxMyAgent alpha.2 | 926.4 ms | 946.1 ms | 0 of 30 |
| BoxMyAgent improved build | 553.0 ms | 575.2 ms | 0 of 30 |

The median fell **40%**. Timing includes both submissions, uploads, guest commands, report downloads, verification and the edit. Copying the initial sample and removing the local temporary directory happen outside the timer. The first failed assertion is a required result. Only BoxMyAgent ran this transaction.

## BoxMyAgent vs Podman and Anthropic Sandbox Runtime

Each cell shows **median / p95** in milliseconds. Lower is better. The clock starts just before launching the CLI process and stops after it exits with captured output. Each client ran exactly the same guest arguments for the corresponding row.

| Fresh invocation | BoxMyAgent improved | BoxMyAgent alpha.2 | Podman run | Anthropic SRT |
| --- | --- | --- | --- | --- |
| `true` | 35.4 / 45.6 | 234.3 / 243.7 | 134.9 / 153.4 | 173.4 / 183.9 |
| Python startup, `pass` | 50.9 / 59.6 | 233.6 / 240.1 | 151.1 / 164.5 | 190.9 / 205.0 |
| Python prints 42 | 51.3 / 58.6 | 235.3 / 240.9 | 150.3 / 162.2 | 191.2 / 206.3 |
| Three Python assertions | 211.3 / 231.2 | 231.5 / 238.1 | 305.2 / 325.3 | 354.6 / 375.6 |

**The result depends on the workload.** On the calculation, the improved build took 78% less time than alpha.2. Importing Python’s test framework and running three assertions left less room for improvement. That median fell about 9%.

What “fresh” means here differs by tool.

- **BoxMyAgent** used an already-running local controller. Each `run --no-sync` created a workspace, launched the command in Linux namespaces and removed the workspace. The command carried its code in its arguments. No checkout upload was needed. We verified status and removal again after timing.
- **Podman 6.1.1** started a rootless container with `--network none --rm` using a cached Python 3.12.16 image. The timer includes invoking Podman and running the container to completion.
- **Anthropic Sandbox Runtime 0.0.84** launched the standalone [open-source srt CLI](https://github.com/anthropics/sandbox-runtime) and Node process for each invocation. The process used filesystem rules, the Linux sandbox and an empty network allowlist. Its working directory persisted. SRT wraps a process, so there is no separate workspace deletion step.

BoxMyAgent and SRT both used the host’s Python 3.14.7. The image and Python version differ for Podman. This compares the elapsed time a local CLI user observed. The isolation mechanisms, startup work and guarantees differ. **No model, Claude Code session or hosted Claude Platform request was timed.**

## Reusing a workspace

The timer here excludes creating the reusable environment. BoxMyAgent starts fresh Linux namespaces for each command in the same workspace. Podman starts a process in the same running container. There is no equivalent persistent-container test for the standalone SRT CLI.

| Existing workspace | BoxMyAgent improved | BoxMyAgent alpha.2 | Podman exec |
| --- | --- | --- | --- |
| `true` | 20.8 / 25.4 | 218.5 / 223.0 | 117.6 / 130.4 |
| Python startup, `pass` | 35.5 / 39.9 | 219.6 / 223.6 | 94.7 / 114.3 |
| Python prints 42 | 35.3 / 41.4 | 219.0 / 223.9 | 97.4 / 105.0 |
| Three Python assertions | 194.2 / 204.3 | 214.9 / 219.9 | 257.2 / 269.3 |

## Python SDK and reinforcement learning

A separate test used each kit’s Python SDK and its matching controller. Each SDK submitted a command in an existing workspace, waited for the original result, and checked the returned identity and exit code. The run test used the remote workspace directly. For the 30 `exec` trials, controller audit records showed 60 command-status reads on alpha.2 and 30 on the improved build.

| SDK workload | Alpha.2 median / p95 | Improved median / p95 |
| --- | --- | --- |
| `exec` through completion | 212.5 / 218.0 ms | 12.4 / 15.2 ms |
| Run through completion | 214.0 / 220.1 ms | 14.4 / 17.7 ms |
| Fresh episode including reset and close | 897.0 / 918.5 ms | 464.2 / 484.9 ms |
| Reset | 241.6 / 249.0 ms | 132.5 / 142.0 ms |
| One action, 90 samples | 216.0 / 223.7 ms | 108.7 / 116.5 ms |
| Close | 6.5 / 7.9 ms | 6.1 / 8.1 ms |

A seeded environment starts two squares from a target. The actions `+1`, `−1` and `+2` must return rewards of `−1`, `−2` and `10`, then terminate. Every episode verified state, rewards and cleanup. Episode latency fell **48%** at the median. Close time barely changed and its p95 rose slightly. This is environment overhead without model inference or training.

## How published benchmarks set our targets

We used two published protocols to choose workloads. Their numbers come from other environments and have no place in a ranking of this VM.

- [Wasmer’s September 2026 report](https://github.com/wasmerio/wasmer-sdk/blob/main/benchmarks/sandboxes/RESULTS-2026-09-01.md) and its [runner](https://github.com/wasmerio/wasmer-sdk/blob/main/benchmarks/sandboxes/benchmark.py) measure repeated minimal commands and Python startup. We used 30 sequential samples per cell and linear percentiles. Their Docker CLI median of 55.45 ms for an existing sandbox running Python `pass` gave us a target. Our local result reached 35.49 ms. Their native Wasmer result was lower at 24.92 ms. The hardware and runtimes differ.
- [AI Sandbox Bench](https://aisandboxbench.com/methodology/) measures from a remote create call to completion of `true`. Its 4-vCPU, 8-GiB track reports 100 attempts per provider from Florida. The published medians were 380 ms for Modal, 520 ms for Vercel, 740 ms for Daytona and 790 ms for E2B. Daytona had two failed attempts in that group. Our caller used loopback, with no internet round trip, and timed CLI exit. You cannot infer hosted performance from our results.

## Reproduce or challenge these numbers

For the earlier client study, the host was a Fedora CoreOS 44 ARM64 VM on Apple M5 Max with 9 virtual CPUs and 12 GiB configured memory. The two controllers used independent temporary projects on the same host. The local backend used Bubblewrap 0.11.0. The tests used trusted code with no external service calls. No client had a separate dedicated CPU allocation.

Each round randomly ordered the workloads, then randomly ordered the clients for each workload using seed 45. We ran one attempt at a time. Setup, installation and an earlier smoke test were outside the sample set. Caches could be warm. Every measured attempt is present in the linked JSON, including its order. There were zero unexpected failures. A single machine and 30 attempts per cell do not establish a fleet-wide performance guarantee.

See the [reproduction guide and benchmark source](https://github.com/mvplab-ai/boxmyagent/tree/main/proof/latency), [runtime comparison](compare.md), [load and live-fork tests](benchmarks.md) and [isolation guide](security.md). Repeat on the backend and network you actually use before setting latency budgets.
