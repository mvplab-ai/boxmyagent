# Concurrent sandbox acceptance

This opt-in test uses an existing, empty disposable project over loopback. It creates real offline workspaces and executes a fixed Python workload. The harness has no infrastructure credentials. Provision and retire the isolated host separately. Never point the test at an active user project.

## Requirements

- Use Python 3.10 or newer on the driver, Python 3 in the guest and a controller account with read, create, exec, files, export and destroy permissions. Set `BOXMYAGENT_URL` to the explicit loopback address and supply `BOXMYAGENT_API_KEY` privately. Use an authenticated tunnel when running from another machine.
- Set the project or host's sandbox limit to the exact requested count. The controller must refuse one additional allocation with a capacity or project limit. Reserve one CPU admission slot and at least 64 MiB of memory and disk for each guest. Allow sufficient space for the journal, output and recovery. Verify rate limits, process limits, file descriptor limits and host memory before testing. A fleet must be able to dispatch the entire wave concurrently. Size the fleet's output and artifact reservations for every concurrent command.
- This workload measures overlapping lightweight commands, durable execution and control-plane pressure. Most of the first wave waits. One hundred twenty-eight simultaneous commands do not imply 128 cores of sustained compute throughput. Use synchronized system clocks across workers. The program independently requires all readiness markers before checking each command is still running.

## Single-host example

For the trusted development workload on a disposable Linux machine, initialize the service as an unprivileged operator following the [self-hosting guide](../../docs/self-host.md). Use a dedicated private directory and a fresh project named `demo`. The Linux namespace backend requires working unprivileged user namespaces and bubblewrap. Set the service's logical admission limits explicitly for the trial.

```sh
boxmyagentd serve --data "$home/data" --master-key "$home/master" \
  --dev --backend local --listen 127.0.0.1:8787 \
  --cpu 128 --max-boxes 128 --memory-mb 8192 --disk-mb 8192
```

In a separate terminal, use the credentials from initialization and run from the core root.

```sh
python3 -I -B proof/load/stress.py --project demo --sandboxes 128 \
  --commands 1000 --hold-seconds 18
```

For a smaller smoke test on a controller with the default eight slots, use `--sandboxes 8 --commands 32 --hold-seconds 6`. A disposable fleet with four slots can use `--sandboxes 4 --commands 12 --hold-seconds 10`. Set `--disk-mb` to the exact workspace slot size on gVisor and increase `--memory-mb` as needed. Admission limits on the development host do not enforce hard workload resource isolation.

## Reading the result

Each workspace gets an independent random challenge. The first command writes a readiness marker to stdout and stays active for the requested interval. The driver must receive every marker, then observe every command running. It resubmits the first request with the same key and checks that the returned ID is unchanged. Subsequent waves run without the hold. A readback from every workspace verifies the exact command count, order, SHA-256 result and guest timing. A shared execution interval under 100 ms fails the run.

The final JSON reports nearest-rank p50, p95 and p99 wall-clock times in milliseconds for creation, held commands, subsequent commands and deletion. Command latency includes queueing, execution, cohort submission, and result polling. Creation includes a separate workspace identity check. Duplicate submissions are excluded from command counts. Keep the selected limits, host configuration and command line with the results.

The harness attempts to cancel outstanding commands, deletes only the sandbox IDs and generations it allocated and requires an empty final inventory. Every sandbox has a 1,200-second lifetime. On error use the printed trial prefix and service audit trail to reconcile any unconfirmed allocation or cleanup. The process exits nonzero on errors. A complete run ends with a `PASS` JSON record and `active_after` equal to zero.
