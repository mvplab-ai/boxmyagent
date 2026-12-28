# BoxMyAgent

**Your coding agent says the tests pass. Keep the report after the sandbox is gone.**

Run code in disposable Linux sandboxes on your own machine. Save each test report, come back later with the run ID, and compare two agents' fixes by their saved reports. Apache-2.0, free to self-host.

[![The recorded demo catches missing shipping, recovers the report, fixes the copy and passes both tests.](demos/checkout.gif)](demos/first-run.mp4)

## Try it without installing

```sh
curl -fsSL https://get.boxmyagent.com | sh -s -- --demo
```

The demo needs Python 3.10+, a regular account, and a [prepared Linux host or Mac Podman machine](website/pages/install.md#run-the-bundled-demo). On Linux that host needs `/usr/bin/python3`, bubblewrap (`bwrap`), `unshare` from util-linux, and unprivileged user and network namespaces. On macOS, use a running Podman machine with those Linux prerequisites, the same CPU architecture as the installer, SSH access and a shared home directory. The packaged Linux controller needs glibc 2.34 or later. It starts a temporary controller, runs the trusted example and cleans up. The controller, reports and temporary keys disappear when the demo finishes.

[Watch the 42-second walkthrough](demos/first-run.mp4) · [Read the transcript](demos/README.md#fix-a-failing-cart-test) · [All 34 demos](demos/README.md) · [Run the steps yourself](website/pages/quickstart.md)

## Install the client

```sh
curl -fsSL https://get.boxmyagent.com | sh
```

macOS and Linux · ARM64 and x86-64 · No account, compiler or `sudo`. The client install starts no service.

Run `boxmyagent --version`. If your shell can’t find it, run `export PATH="$HOME/.local/bin:$PATH"`. The installer puts the CLI and MCP adapter in `~/.local/bin`. [Review the script](scripts/install.sh) or [verify a download yourself](website/pages/install.md#download-and-verify-the-installer).

[Linux alpha.6](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.6) · [Mac alpha.2](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.2) · [Connect a controller](website/pages/install.md#connect-to-a-private-controller) · [Repository guides](docs/README.md) · [Diagrams](website/pages/diagrams.md) · [Developer wiki](wiki/Home.md)

- Fresh sandbox for each run, cleaned up afterwards.
- The collected test report stays available by run ID after the sandbox is removed (24 hours on the single-host controller).
- Compare two fixes by their saved reports from the CLI, Python, TypeScript, or MCP.

**Alpha.** The development runtime shares the host kernel (use trusted examples, not untrusted code), ordinary commands time out after 60 seconds, and the single-host controller keeps collected reports for 24 hours. The Mac binaries have no Developer ID signature or notarization.

When to use something else: a managed fleet you do not operate, or untrusted multi-tenant code. [Compare with Claude Platform, E2B and other options](website/pages/compare.md).

[Website](https://boxmyagent.com/) · [Documentation](https://boxmyagent.com/docs/) · [Roadmap](ROADMAP.md) · [Good first issues](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue) · [Self-host on Linux](https://boxmyagent.com/docs/self-host/) · [Agent index](https://boxmyagent.com/llms.txt) · [OpenAPI JSON](https://boxmyagent.com/openapi.json)

[![PyPI](https://img.shields.io/pypi/v/boxmyagent?include_prereleases&label=PyPI)](https://pypi.org/project/boxmyagent/) [![npm](https://img.shields.io/npm/v/boxmyagent/alpha?label=npm)](https://www.npmjs.com/package/boxmyagent) [![GitHub Packages](https://img.shields.io/badge/GHCR-Python_guest-2256c9)](https://github.com/orgs/mvplab-ai/packages/container/package/boxmyagent-python)

## Install an SDK

Choose the client for your application. Both SDKs talk to a [Linux controller you operate](website/pages/self-host.md). Set `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` in the client environment. Direct API calls work without a local CLI. Checkout submission and report downloads use the matching CLI on your PATH.

| Client | Install alpha.6 | First example |
| --- | --- | --- |
| [Python 3.10+ on PyPI](https://pypi.org/project/boxmyagent/) | `python3 -m pip install boxmyagent==0.1.0a6` | [Python client and RL](website/pages/first-python.md) |
| [Node.js 22.18+ on npm](https://www.npmjs.com/package/boxmyagent) | `npm install boxmyagent@0.1.0-alpha.6` | [JavaScript and TypeScript](website/pages/first-typescript.md) |

For offline installs, download the verified wheel or npm tarball from [GitHub Releases](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.6). The [unpacked kit](website/pages/install.md#unpack-the-sample-and-sdks) still includes SDK source.

### Python sandbox image

On a prepared Linux host, pull the non-root Python guest for AMD64 or ARM64.

```sh
docker pull ghcr.io/mvplab-ai/boxmyagent-python:0.1.0-alpha.6
```

The [GitHub package](https://github.com/orgs/mvplab-ai/packages/container/package/boxmyagent-python) runs tests inside a sandbox. It needs a controller. [Verify and approve the image ID](website/pages/self-host.md#use-the-github-packages-image) before using it on a host.

## Start without a server

A shopping cart contains two items priced at $5 and $7. With $3 shipping, it should charge $15. The original code returns $12. What happens if shipping is free?

1. **Try it in your browser.** If you have the offline website, open its top-level `index.html`. From this checkout, run `make docs` with Python 3.10 or later and open `bin/docs/index.html`. Change shipping, compare the two totals and download a sample XML report. This simulation stays in your browser.
2. **Try it on paper.** Follow [the cart exercise](website/pages/practice.md) and check the answer key. You can do this without installing anything.
3. **Run the actual tests.** The [guided quickstart](website/pages/quickstart.md) covers a configured client, a Mac with a prepared Linux VM and a fresh Linux development setup. The first test failure is intentional. Use the [first error guide](website/pages/first-error.md) if you see something else.

Moving from an existing checkout? Review the [migration guide](docs/rename.md) before changing clients, credentials or service paths.

## Choose a starting point

| Goal | Follow |
| --- | --- |
| Finish a first evaluation | [Run a failing test](website/pages/quickstart.md), then [compare two candidate fixes](website/pages/compare-runs.md) |
| Integrate a client | [Python](website/pages/first-python.md), [TypeScript](website/pages/first-typescript.md), [HTTP](website/pages/http-walkthrough.md) or [MCP](website/pages/mcp.md) |
| Trace what happens to a job | [System diagram](website/pages/architecture.md), [state transitions](website/pages/lifecycle.md) and [command outcomes](website/pages/command-execution.md) |
| Operate a host | [Host checklist](website/pages/host-checklist.md), [permissions](website/pages/access-control.md), [operations](website/pages/operations.md) and [restore drill](website/pages/backup-restore.md) |
| Add a feature | [Source map](website/pages/code-tour.md), [first patch](website/pages/change-guide.md) and [testing guide](website/pages/testing.md) |

## Try a real failure

The [sample cart](examples/first-run/README.md) forgets to charge for shipping. With a configured client and a disposable Python 3 project, run this from the unpacked kit or checkout root.

```sh
cd examples/first-run
boxmyagent doctor
boxmyagent sync-plan
boxmyagent run --collect reports -- python3 -B run_tests.py
```

Expect exit code **1** and a mismatch of **12 versus 15**. Save the `run_` and `cmd_` IDs. [Recover the XML](wiki/recover-a-run.md) or [compare two fixes in independent sandboxes](wiki/compare-fixes.md). Run build commands from the checkout root. If you need a controller, start with the [Linux](#start-on-linux) or [macOS](#try-a-disposable-session-on-macos) setup.

## BoxMyAgent or Boxfork?

- **Choose BoxMyAgent** to [test two agent fixes](website/pages/compare-runs.md), disconnect and recover each report by run ID. Keep the controller running separately.
- **Choose [Boxfork](https://boxfork.dev/)** to keep a development workspace open, preview a web app and fork its files for another attempt.

Each project works on its own. [Compare the workflows, storage and fork options](website/pages/boxfork-vs-boxmyagent.md).

## Why use BoxMyAgent for coding agents?

Keep the test command, exit status, report and cleanup record together. Try [two independent fixes](website/pages/compare-runs.md), close the terminal and come back for each original report. For an existing installation, [upgrade the client and controller separately](website/pages/install.md#change-the-destination-or-update).

**Linux alpha.5** checks local readiness once per fresh workspace. The Python SDK also trims startup work from each reinforcement learning step. For repeated tests on a trusted Linux development machine, try the [optional read-only Python cache](website/pages/runtime-contract.md#optional-local-python-bytecode-cache).

[Compare with Claude Platform, E2B and other options](website/pages/compare.md) · [Results and limits](website/pages/sandbox-latency.md) · [Reproduce the tests](proof/latency/README.md)

## What happens to my code?

[![Input files move from the client into a guest. Pull brings changes back. Collected reports remain available after the workspace is removed.](website/pages/figures/file-transfer.svg)](website/pages/files-and-artifacts.md)

A **sandbox** is the working environment. A **run** connects an upload, a command and its reports. The **command** records the output and exit status. Keep the run ID to retrieve files and the command ID to follow output. The [ID guide](website/pages/glossary.md) explains why a disconnected client can come back later.

Follow the [architecture](website/pages/architecture.md), [lifecycle](website/pages/lifecycle.md) and [storage](website/pages/persistence.md) guides to see where state lives. Read [isolation and trust](website/pages/security.md) before running unfamiliar code. The local development example uses trusted inputs.

## Read the documentation

Run `make docs` and open `bin/docs/index.html` for the offline homepage or `bin/docs/docs/index.html` for the searchable documentation. Run `make docs-test` to check the site. Start with the [first run](website/pages/quickstart.md), [Python SDK](website/pages/sdk.md) or [live fork tutorial](website/pages/live-forks.md). The [agent guide](website/pages/for-agents.md) covers offline retrieval and safe tool selection. See the [website build guide](website/README.md) for details.

## Local startup measurements

On one ARM64 development VM with stale Python bytecode, a prototype cut the median cart repair loop from **517 ms to 209 ms** across 30 pairs. Preparing the cache added **699 ms** per controller. It stays off by default. [See the measurements and when to enable it](website/pages/sandbox-latency.md#local-startup-and-repeated-python-tests).

## Watch a feature

Open any MP4 below to follow the recorded commands with animated diagrams. For just the commands and output, open the offline demo library and select **Play the terminal session**. The [transcripts](demos/README.md) include the original terminal captures, timestamps, caption files and guides.

The first video starts with the cart in a browser, then follows the real test on Linux. Recordings shorten IDs and omit setup. Controlled fixtures are labeled. Hardware chapters inspect saved evidence from earlier trials.

| Task | Videos |
| --- | --- |
| First run | [Fix a failing cart test](demos/first-run.mp4) · [Install and check the client](demos/install.mp4) · [Start a private Linux controller](demos/linux-host.mp4) · [Resolve a generation mismatch](demos/troubleshoot.mp4) · [Compare two candidate fixes](demos/compare.mp4) |
| Sandboxes and files | [Sync and pull one file](demos/workspace.mp4) · [Protect a file from stale edits](demos/file-ops.mp4) · [Verify a collected result](demos/artifacts.mp4) · [Restore a saved workspace](demos/snapshot.mp4) · [Try two edits in separate copies](demos/files-fork.mp4) · [Branch a running Python process](demos/live-fork.mp4) |
| Running commands | [Reconnect to a detached run](demos/detach.mp4) · [Give the cart tests a job name](demos/jobs.mp4) · [Catch a conflicting edit](demos/watch.mp4) · [Send input to a running command](demos/interactive.mp4) · [Reconnect without duplicate events](demos/streams.mp4) · [Keep the report when CI fails](demos/ci.mp4) |
| Connect a client | [Resume a run in a second process](demos/python.mp4) · [Test a patch with TypeScript](demos/typescript.mp4) · [Retry one HTTP request safely](demos/http.mp4) · [Give an editor read-only MCP access](demos/mcp.mp4) · [Follow an agent through one tool call](demos/agent.mp4) |
| Reinforcement learning | [Train a two-action policy](demos/rl-train.mp4) · [Teach a delivery agent to land exactly](demos/rl-environment.mp4) · [Find the first changed reward](demos/rl-replay.mp4) |
| Operate a host | [Limit access to one sandbox](demos/access.mp4) · [Test a single HTTPS grant](demos/network.mp4) · [Restore a verified checkpoint](demos/backup.mp4) · [Recover a fork after a crash](demos/recovery.mp4) · [Measure 128 overlapping jobs](demos/load.mp4) |
| Runtimes and development | [Check an offline microVM](demos/firecracker.mp4) · [Check two GPU assignments](demos/gpu.mp4) · [Verify a two-node workspace](demos/kubernetes.mp4) · [Reproduce a pull conflict](demos/contribute.mp4) |

## Start on Linux

For the [temporary Linux quickstart](website/pages/quickstart.md#linux-without-a-controller), the unpacked kit supplies `bin/boxmyagentd`. For a persistent service, follow the [reviewed Linux installation](docs/install.md#linux-server).

Contributors can follow the [single-host guide](docs/self-host.md) to build with Go 1.26.12+ and CGO, initialize a private SQLite data directory and run the controller on loopback. Use the development provider only for trusted workloads. It shares the host kernel and does not enforce per-process resource quotas.

## Install or train an agent

- [Install a client or an HTTPS sandbox service](docs/install.md). The Linux installer stages the executable, verifies the pinned runtime and checks the restricted systemd profile.
- [Run reinforcement-learning episodes](docs/rl.md). The Python SDK supports seeded resets, observations, actions, rewards, time limits, parallel rollouts and deterministic replay. Try the [learning example](examples/rl/train.py) in an empty disposable project.
- [Measure concurrent sessions](proof/load/README.md) with admission, isolation, duplicate delivery and cleanup checks.

## Try a disposable session on macOS

Use the [bundled demo](website/pages/install.md#run-the-bundled-demo) to try the cart or [open a shell from the unpacked kit](website/pages/quickstart.md#mac-with-a-podman-machine) to run the commands yourself.

For a **source checkout**, use a running Podman machine with SSH access, bubblewrap, user namespaces, Python 3 and the cached Go build image specified in [the build script](scripts/linux-build.sh). Install Go with a C toolchain and a Node.js release that can run TypeScript directly.

```sh
go mod download
make demo
make local
```

The demo runs the CLI and clients against a temporary Linux controller. The shell opens a copy of [the sample project](examples/first-run). Run the following inside it. One test fails intentionally so you can inspect the collected report.

```sh
boxmyagent doctor
boxmyagent run --collect reports -- python3 -B run_tests.py
```

## Verify a checkout

- `make test` checks module integrity, runs Go vet and race tests, and exercises the SDKs and the VM proof harness.
- `make verify` adds the disposable sandbox demo, an agent session with a local model fixture, portable GPU and Kubernetes tests, and offline Helm validation.
- `make verify-linux` exercises the guest and filesystem bridge in the Podman machine.
- `make verify-kind` exercises real guest attachment, cross-worker file transfer and workspace remounts in a disposable [local Kubernetes cluster](proof/kubernetes/README.md#transport-on-two-local-workers).
- `make verify-ollama` uses a locally installed `qwen3.5:9b` model. Use `make agent-local` for an interactive session.

The experimental [offline Firecracker service](proof/firecracker/README.md) supports explicit files-only forks and opt-in live cloning of a running command tree on a dedicated x86-64 Linux KVM host. Both supervisor and loopback controller must opt in. The separate [fixed-workload proof](proof/README.md) exercises durable release decisions and failure injection.

## Interfaces and operator checks

Use the [runtime guide](wiki/choose-a-runtime.md) to choose a backend. Review the [private deployment checks](docs/security.md) before admitting work. Report sensitive findings through the [security process](SECURITY.md).

See the [client guide](sdk/README.md), [HTTP API](docs/openapi.json), [agent sessions](docs/clients-phases4-6.md) and [inference configuration](internal/inference/README.md).

Keep optional capabilities disabled until you qualify the target environment. The development demo cannot qualify a production runtime. See the [image and gVisor requirements](images/README.md), [Firecracker trials](proof/README.md), [NVIDIA checks](proof/gpu/README.md) and [Kubernetes checks](proof/kubernetes/README.md).

## Contribute

Our next goal is a [runnable comparison of two agent fixes](https://github.com/mvplab-ai/boxmyagent/issues/5). Submit both candidates, close the terminal and recover the original reports without repeating either job.

**First contribution?** Pick a [docs](https://github.com/mvplab-ai/boxmyagent/issues/1), [Go](https://github.com/mvplab-ai/boxmyagent/issues/2), [Python](https://github.com/mvplab-ai/boxmyagent/issues/3) or [TypeScript](https://github.com/mvplab-ai/boxmyagent/issues/4) task. All four start on a laptop without a controller. Check the issue for current work, then follow the [contributor guide](CONTRIBUTING.md) to run the relevant test and open a pull request.

[Roadmap](ROADMAP.md) · [Issues](https://github.com/mvplab-ai/boxmyagent/issues) · [Security](SECURITY.md) · [Apache 2.0 license](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
