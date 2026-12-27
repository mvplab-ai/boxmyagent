# Sandbox benchmarks and repeatable load tests

On a 16-vCPU Linux host, 128 lightweight sandbox commands overlapped for 19.779 seconds. The service completed 1,000 commands, recognized 128 duplicate requests and returned to zero active workspaces. Use the timings below to plan a test of your own workload.

For short commands, start with the [same-host latency study and raw results](sandbox-latency.md). It measures fresh invocations, workspace reuse, report collection and RL steps. This chapter covers a different question, how much work can run at once.

## What the 128-sandbox run measured

The controller used the local Linux namespace backend with trusted Python jobs. The first command in each sandbox printed a unique marker, waited 21 seconds and wrote a receipt to disk. Later commands checked the previous receipts, calculated a digest, appended one record and flushed it to disk.

The driver collected all 128 readiness markers and verified that every command was still running. Guest timestamps then established the interval shared by all 128 jobs. This proves concurrent execution of lightweight jobs. Most of the first wave was waiting. The result says little about sustained CPU throughput, GPU training or the number of microVMs a machine can run.

| Standalone run | Samples | Median | p95 | p99 |
| --- | --- | --- | --- | --- |
| Create and verify a workspace | 128 | 2.64 s | 2.66 s | 2.66 s |
| First command, including the 21 s hold | 128 | 22.25 s | 22.55 s | 22.57 s |
| Later commands | 872 | 3.80 s | 4.80 s | 4.83 s |
| Delete a workspace | 128 | 4.86 s | 4.91 s | 4.92 s |

The driver measures elapsed time from the client. Command times include submission, time spent waiting for other requests in the wave, queueing, execution and result polling. Creation includes an extra identity check. Each row reports individual operation latencies using the nearest-rank method. For example, approximately 95% of the 872 later commands finished within 4.80 seconds.

## What changed under competing load

A second run used the same concurrency profile while the host was also running VM and installation checks. Both runs rejected the 129th sandbox, verified every receipt and removed all test workspaces.

| Metric | Standalone | Mixed load |
| --- | --- | --- |
| Common overlap of the first 128 jobs | 19.779 s | 19.743 s |
| Later commands, median | 3.80 s | 4.69 s |
| Later commands, p95 | 4.80 s | 10.32 s |
| Later commands, p99 | 4.83 s | 10.34 s |

Tail latency more than doubled even though all 128 jobs still overlapped. Several background tasks changed together, so this comparison cannot pinpoint the cause. When choosing a concurrency limit, measure the slowest acceptable response under the mix of work that normally shares the host.

## Start with eight workspaces

Use a fresh, empty project on a disposable Linux host. The [self-hosting guide](self-host.md) covers the non-root service account, private storage, Go toolchain, bubblewrap and unprivileged namespaces. Keep the development API on loopback and use synthetic data. The logical CPU and memory budgets control admission. Enforce host resource limits independently.

Run from the source checkout with Python 3.10+ on the driver and Python 3 in the guest. The following commands start a new test controller. They create an administrator key in a private directory, so avoid shell tracing and keep that directory outside every checkout and guest mount.

```sh
set -eu
umask 077
make all
trial=$(mktemp -d)
printf 'Test state directory %s\n' "$trial"
bin/boxmyagentd init --data "$trial/data" --master-key "$trial/master" \
  --project demo > "$trial/demo.key"
bin/boxmyagentd serve --data "$trial/data" --master-key "$trial/master" \
  --dev --backend local --listen 127.0.0.1:8787 \
  --cpu 8 --max-boxes 8 --memory-mb 8192 --disk-mb 8192
```

In another terminal on the same host, set `trial` to the printed directory. Verify that `doctor` reports project `demo` and the local backend, and that `list` is empty. Stop if either check fails.

```sh
set -eu
export BOXMYAGENT_URL=http://127.0.0.1:8787
BOXMYAGENT_API_KEY=$(cat "$trial/demo.key")
export BOXMYAGENT_API_KEY
bin/boxmyagent --json doctor
bin/boxmyagent list
```

The harness creates eight workspaces and checks that the next allocation is refused. A larger configured limit will cause this test to fail.

```sh
python3 -I -B proof/load/stress.py --project demo \
  --sandboxes 8 --commands 32 --hold-seconds 6
bin/boxmyagent list
```

Expect a final `PASS` record with `commands: 32`, `duplicate_requests: 8` and `active_after: 0`. Exact retries must return the original command IDs. The independent file check rejects a repeated write, a missing receipt, a wrong digest or data copied from another workspace.

## Repeat the larger profile

First confirm the small test has cleaned up. Stop its controller in the first terminal. Check the machine's RAM, free disk, process and open-file limits. The measured run used a 16-vCPU host with a service task ceiling of 8,000 and an open-file limit of 32,768. Size both limits for your own workload.

Restart the same disposable installation in the first terminal, retaining its original state directory and key.

```sh
bin/boxmyagentd serve --data "$trial/data" --master-key "$trial/master" \
  --dev --backend local --listen 127.0.0.1:8787 \
  --cpu 128 --max-boxes 128 --memory-mb 8192 --disk-mb 8192
```

In the second terminal, run the larger profile. Each requested slot uses one logical CPU, 64 MiB of memory and 64 MiB of workspace. Allow extra storage for the control database, journals and cleanup.

```sh
python3 -I -B proof/load/stress.py --project demo \
  --sandboxes 128 --commands 1000 --hold-seconds 21 \
  --memory-mb 64 --disk-mb 64
bin/boxmyagent list
```

Save the final JSON with the host type, backend, image, software versions, limits and concurrent activity. Repeat each profile before drawing capacity conclusions. For a different backend, match the workspace slot size and memory requirements to the provider. Multiple workers need synchronized clocks for the overlap measurement.

## Measure live fork preparation separately

The [live fork exercise](live-forks.md) ran on an x86-64 Linux host with nested KVM and Firecracker. A Python parent built a 6,000-entry index, generated a random in-memory value, opened a file and waited for input. Each branch kept the parent's PID, memory and file offset, then accepted independent input and wrote a separate result.

| Children created together | Observed time |
| --- | --- |
| 1 | 20.310 s |
| 2 | 21.394 s |
| 4 | 24.212 s |
| 2, after the toolchain update | 22.036 s |

Each row is a single observation for the entire group. Timing starts at the fork request after parent startup and includes waiting for commit and verifying an idempotent retry. The subsequent checks of branch independence run outside that timer. No matching cold-start comparison was measured. To decide whether live forks help, time the same application from a fresh workspace and compare the time until every branch produces its first useful result.

## Check cleanup before leaving

If a run fails, save the printed trial prefix and operation IDs. The harness attempts to cancel unfinished work and delete its own generations. Inspect any remaining IDs before a retry. Treat an unknown command outcome as unresolved even if its output file exists. See [troubleshooting](troubleshooting.md) for recovery steps.

When the inventory is empty, stop the disposable controller, unset the test credentials in the client shell and retire the test storage according to your retention policy. The driver never deletes the host. An empty sandbox list does not stop infrastructure charges.
