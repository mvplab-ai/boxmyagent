# Reproduce the sandbox latency measurements

The [results and limitations](../../website/pages/sandbox-latency.md) describe two serial experiments. The first compares four local CLIs and a two-report workflow. The second compares two Python SDKs against their own controllers. Neither contacts a hosted execution service or runs a model.

## Verify the optional local Python cache

For Linux alpha.5, [verify and unpack the installer](../../website/pages/install.md#download-and-verify-the-installer) for your architecture. Set `KIT` to the absolute path of the unpacked directory. Run this check from the repository root on a disposable Linux machine as a regular user. The proof imports the kit’s demo helpers and needs the [local development runtime](../../website/pages/runtime-contract.md#optional-local-python-bytecode-cache), CPython 3.10+ and temporary storage with room for a 128 MiB workspace plus the 1 GiB recovery reserve. No Podman image or provider key is needed.

```sh
TMPDIR=/var/tmp python3 -I -B proof/latency/local_cache.py "$KIT"
```

The proof rejects invalid cache options, then starts a loopback controller with `--dev --backend local --local-python-cache`. It runs the bundled cart before and after a shipping fix in separate workspaces. In both guests it checks that CPython loaded checked-hash bytecode for `unittest` from `/tools/pycache`, rejected a write to that mount and produced the expected report. It verifies both XML files and their hashes after cleanup, stops the controller with SIGTERM and checks that the cache directory is gone. Expect one `PASS` line. This checks correctness. The timings below describe earlier builds.

## Evidence

| Input | Measured version |
| --- | --- |
| Before | [v0.1.0-alpha.2](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2), public Linux ARM64 kit at `18cbef9` |
| After | [96b738a](https://github.com/mvplab-ai/boxmyagent/commit/96b738aa17b4e2ecf293fd460c1490f6e2818638), local release build stamped `v0.1.0-alpha.4` |
| Host | Fedora CoreOS 44, Linux 7.1.8, ARM64 Podman VM, Apple M5 Max, 9 virtual CPUs and 12 GiB configured memory |
| Local backend | Python 3.14.7, Bubblewrap 0.11.0, offline network namespaces, 128 MiB requested workspace |
| Anthropic Sandbox Runtime | [Standalone CLI](https://github.com/anthropics/sandbox-runtime) 0.0.84, Node 24.24.0, ripgrep 15.1.0, socat 1.8.1.1, host Python 3.14.7 |
| Podman | Rootless 6.1.1, `docker.io/library/python:3.12-slim`, Python 3.12.16, platform image ID `f5ebb705d755eab74aae1a83976d33fba8d116e3019f21d3b96c8bf6f5331c8c` |

The [CLI JSON](results/cli.json) and [SDK JSON](results/sdk.json) include raw samples and SHA-256 digests of the timed executables. The exact source revision and hashes identify the measured build even when a later release packages it alongside newer documentation. The code for the benchmark is in this directory. Use this checkout for the harness and two separate directories for the kits.

## Prepare a disposable Linux machine

Use a non-root account, working user and network namespaces, `bwrap`, `unshare`, Python 3.10+, rootless Podman and the [local runtime prerequisites](../../website/pages/self-host.md). Keep adequate disk space for the two controller databases and recovery reserves. The controllers listen on loopback. This is a trusted workload test. The local development runtime shares the kernel. Use a dedicated machine without sensitive data or unrelated workloads.

1. Get the previous release's Linux installer and `SHA256SUMS` from the release above. Verify the matching filename and digest before running the program. The [installation guide](../../website/pages/install.md#download-and-verify-the-installer) describes the steps. Use the exact tag of the binary being tested.
2. For the measured candidate, create a separate clean checkout at `96b738aa17b4e2ecf293fd460c1490f6e2818638` on a [release builder](../../docs/release.md). Run `python3 -I -B scripts/release.py --version v0.1.0-alpha.4 --out dist/trial` from that revision and verify the new kit's hashes. To compare a published kit or a later patch instead, record its exact version and digest.
3. On the test host, run each verified installer with `--unpack` and a different unused absolute destination. Set `BEFORE` and `AFTER` to those two paths. Supply complete kits, including their scripts, SDKs, sample, CLI and controller. The harness imports code from both kits, so only use trusted releases.
4. Prepare a local Python image. The captured ARM64 run used `docker.io/library/python@sha256:d85015f061f0c189e6cc615135bf107d344b9eedcfaaf9d13c45aca0377c6a35`. Image pulls happen outside the timer. Use a reviewed equivalent for a different architecture. Set `IMAGE` to the corresponding local tag, digest or ID. Verify with `podman image inspect "$IMAGE"`. The driver uses `--pull=never`.

## Prepare the external SRT comparator

The CLI trial requires an actual copy of Anthropic's Linux sandbox runtime. No Claude API key is used. Setup needs Node.js, npm, ripgrep, socat, Bubblewrap and access to the npm registry. Run these commands from the repository root.

```sh
export TMPDIR=/var/tmp
SRT_RUN=$(bash proof/latency/srt/prepare.sh) || exit 1
SRT_DIR=$(dirname "$SRT_RUN")
"$SRT_RUN" /usr/bin/python3 -I -B probe.py
```

The preparation script builds a disposable test directory with the exact locked npm packages in [lock.json](srt/lock.json) and lifecycle scripts disabled. These tools are external comparison inputs. BoxMyAgent has no dependency on them. Review the [settings](srt/settings.json) and [wrapper](srt/run-srt). The probe checks temporary file access, Linux seccomp mode, socket policy, loopback visibility and the empty proxy allowlist. Always call the wrapper by absolute path. A command named `srt` on an existing system may be unrelated software.

## Time the same commands

Run on the Linux machine itself, with the images and tools already present. Set `TMPDIR` to a local filesystem with spare capacity. Pick unused result filenames.

```sh
python3 -I -B proof/latency/bench.py \
  --before "$BEFORE" --after "$AFTER" \
  --srt "$SRT_DIR" --image "$IMAGE" \
  --rounds 30 --seed 45 --cart --output cli-trial.json

python3 -I -B proof/latency/sdk.py \
  --before "$BEFORE" --after "$AFTER" \
  --rounds 30 --seed 45 --output sdk-trial.json
```

The CLI test launches two fresh controller processes on loopback and keeps them up for the trial. It measures each client process from launch through exit and capture of its output. It checks command identity, outcome and cleanup outside the timer. Each fresh BoxMyAgent invocation creates an empty workspace with `--no-sync` and automatically removes it. Podman uses `run --rm --network none` with a preloaded image. The SRT wrapper starts its CLI each time in a reusable directory. Existing-workspace trials use `boxmyagent exec` or `podman exec` after setup. BoxMyAgent still launches new namespaces on each command. The default credential and isolation settings of these tools differ.

The four guest payloads are `true`, `python3 -c pass`, `python3 -I -B -c 'print(6*7)'` and three deterministic assertions using `unittest`. The optional cart transaction includes uploading the sample twice, the expected failure, a targeted file edit, the passing result and the two XML downloads and hash checks. It excludes copying the initial fixture. This workflow is specific to BoxMyAgent.

The SDK trial runs remote commands in a reused workspace, then creates a fresh environment for each three-action episode. It measures submission, waiting, reset, steps and close. It checks the returned states, rewards and final workspace inventory. Outside the timer, the harness reads the controller audit log to count status requests.

Each workload is paired across clients in a shuffled order. Setup and an earlier smoke test were outside the sample set. No measured runs were dropped. Percentiles use linear interpolation at `(n - 1) × q`. The scripts preserve observed failures and return a failing process status. Only compare a complete report with `cleanup_verified` set. Inspect any failed cleanup before rerunning. Remove just the temporary SRT directory and the two test kits when finished.

Run `python3 -I -B -m unittest discover -s proof/latency` to check the harness and captured results without starting services.
