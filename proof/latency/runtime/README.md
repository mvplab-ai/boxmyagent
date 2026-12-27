# Local sandbox performance study

The [results](../../../website/pages/sandbox-latency.md#local-startup-and-repeated-python-tests) and [engineering article](https://x.com/deeponailabs/status/2137225425931878816) refer to a December 27, 2026 experiment before Linux alpha.5 was packaged. The measurements are from a Fedora CoreOS 44 ARM64 Podman VM on an Apple M5 Max with 9 virtual CPUs, 12 GiB configured RAM, CPython 3.14.7 and bubblewrap 0.11.0. Both clients were the same Linux alpha.4 CLI. The controllers were built locally from the alpha.4 source and the development version of the alpha.5 changes. Each report identifies its inputs by SHA-256. The shipped release also includes a Python 3.15 compatibility fix. Expect different timings and executable hashes when testing release builds.

## Read the evidence

| Report | Comparison and timer |
| --- | --- |
| [Creation and warm commands](creation.json) | 40 pairs each. Loopback API submission through successful creation or terminal status. Output checks and deletion happen after the timer. |
| [Fresh commands](fresh.json) | 40 pairs each. CLI start through exit, including new workspace creation and automatic cleanup. No file sync. |
| [Prepared commands](prepared.json) | Same protocol as the fresh command test. Only the candidate controller prepares bytecode and only its Python invocations select the read-only cache. |
| [Repair](cart.json) | 30 pairs with the same candidate build on both sides. Upload the cart, verify a failing test and its saved report, edit locally, repeat with a passing run, check both deletions. Only the second configuration prepares and selects the cache. |
| [Preparation](setup.json) | 20 pairs on the same candidate. Server launch through authenticated readiness. Excludes initialization. Also records the host's import diagnostics. |
| [Reinforcement learning](episodes.json) | 30 pairs. The SDK resets a seeded environment, checks three transitions and closes it. The optional cache stays off. |
| [Discarded experiment](rejected.json) | An experimental launcher was slower for 32 of 40 warm `true` pairs. It was removed before release. This file documents the decision. |

The repair medians were 517 and 209 ms. Median paired preparation cost was 699 ms per controller. With that workload and machine, one controller would recover the cost around the third repair. The host's system bytecode was stale for 54 modules imported by `unittest`. Check your image first. Ordinary workloads may gain little. The timings exclude network trips to a remote provider, model calls and training.

## Repeat with released kits

Use a non-root account on a disposable Linux machine with [local development prerequisites](../../../website/pages/install.md#run-the-bundled-demo), CPython 3.10 or later and adequate space in `/var/tmp`. The scripts start temporary local controllers, run trusted code from both kits and use loopback networking. Use only verified release assets. Keep your own controller and credentials separate.

Download and verify the matching Linux installers for [alpha.4](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.4) and [alpha.5](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.5). Use each installer’s `--unpack` option to extract into a new directory. Set `BEFORE` and `AFTER` to the absolute paths of those directories. From the source checkout root, run one experiment at a time.

```sh
set -eu
export TMPDIR=/var/tmp
out=$(mktemp -d /var/tmp/boxmyagent-results.XXXXXXXX)
printf 'Reports in %s\n' "$out"
python3 -I -B proof/latency/local_cache.py "$AFTER"
python3 -I -B proof/latency/runtime/setup.py "$AFTER" 20 "$out/setup.json"
python3 -I -B proof/latency/runtime/cart.py "$AFTER" 30 "$out/cart.json"
python3 -I -B proof/latency/runtime/paired.py --before "$BEFORE" --after "$AFTER" --rounds 40 --seed 753 --output "$out/creation.json"
python3 -I -B proof/latency/runtime/fresh.py --before "$BEFORE" --after "$AFTER" --rounds 40 --seed 753 --output "$out/fresh.json"
python3 -I -B proof/latency/runtime/fresh.py --before "$BEFORE" --after "$AFTER" --rounds 40 --seed 753 --prepared --output "$out/prepared.json"
python3 -I -B proof/latency/sdk.py --before "$BEFORE" --after "$AFTER" --rounds 30 --seed 45 --output "$out/episodes.json"
```

Compare the two sides of each report separately. Check `cleanup_verified`, sample counts, receipt counts and failures before interpreting medians or p95. Keep aborted results out of performance claims. The checks run via `python3 -I -B -m unittest discover -s proof/latency`. They recompute summaries from the recorded samples without needing a running service.
