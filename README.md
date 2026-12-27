# BoxMyAgent

Run code in a disposable Linux workspace on hardware you control. Give two agents the same checkout, let them try different fixes, then keep the test reports after both workspaces are gone.

BoxMyAgent is free to self-host. The CLI, Python and TypeScript SDKs, HTTP API and MCP server share the same run records. You can use the examples without an AI model, a GPU or a vendor account.

**[Download v0.1.0-alpha.1](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.1)** · [Installation](website/pages/install.md#install-with-curl) · [Start here](website/pages/start-here.md) · [First real run](website/pages/quickstart.md) · [All demos](demos/README.md) · [Diagrams](website/pages/diagrams.md) · [Documentation](docs/README.md) · [Developer wiki](wiki/Home.md)

[![Watch the 42-second demo. A test charges 12 instead of 15. Recover its report, fix the cart, and verify the second run.](demos/first-run.jpg)](demos/first-run.mp4)

**[Watch the first run · 0:42](demos/first-run.mp4)** · [Download the terminal recording](demos/first-run.cast) · [Read the transcript](demos/README.md#fix-a-failing-cart-test) · [Get the sample](examples/first-run/README.md)

## Install the client

The [self-hosted alpha](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.1) runs on macOS and Linux on arm64 or amd64. Use it to evaluate trusted examples on infrastructure you control. No account, Go toolchain or source checkout is required to download the client.

Use your regular account. Download the helper into a new temporary folder and read the script it prints. Stop if the download fails. Never run the helper or native installer with `sudo`.

```sh
download=$(mktemp -d /tmp/boxmyagent.XXXXXXXX) &&
  cd "$download" &&
  curl -fL --proto '=https' -o install.sh.part \
    https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.1/install.sh &&
  mv install.sh.part install.sh &&
  cat install.sh
```

The helper checks the matching installer's SHA-256 digest before executing it. After review, run the following in the same terminal.

```sh
sh install.sh &&
  export PATH="$HOME/.local/bin:$PATH" &&
  boxmyagent --version
```

This adds only `boxmyagent` and `boxmyagent-mcp` to `~/.local/bin`. [Connect to a controller](website/pages/install.md#connect-to-a-private-controller) or [unpack the sample and SDKs](website/pages/install.md#unpack-the-sample-and-sdks). You can also [verify the binary manually](website/pages/install.md#download-and-verify-the-installer) or [download in a browser](website/pages/install.md#download-in-a-browser). This alpha has no Apple Developer ID signature or notarization.

**Just want to try it?** After reviewing the helper, skip the install step and run `sh install.sh --demo`. The [trusted cart demo](website/pages/install.md#run-the-bundled-demo) uses a temporary Linux controller on your host or a prepared Mac Podman machine. The controller requires glibc 2.34 or later. The demo checks the original failure, the fix and both XML reports, then removes the temporary controller, keys and reports.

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

## What happens to my code?

[![Input files move from the client into a guest. Pull brings changes back. Collected reports remain available after the workspace is removed.](website/pages/figures/file-transfer.svg)](website/pages/files-and-artifacts.md)

A **sandbox** is the working environment. A **run** connects an upload, a command and its reports. The **command** records the output and exit status. Keep the run ID to retrieve files and the command ID to follow output. The [ID guide](website/pages/glossary.md) explains why a disconnected client can come back later.

Follow the [architecture](website/pages/architecture.md), [lifecycle](website/pages/lifecycle.md) and [storage](website/pages/persistence.md) guides to see where state lives. Read [isolation and trust](website/pages/security.md) before running unfamiliar code. The local development example uses trusted inputs.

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

## Read the documentation

Run `make docs` and open `bin/docs/index.html` for the offline homepage or `bin/docs/docs/index.html` for the searchable documentation. Run `make docs-test` to check the site. Start with the [first run](website/pages/quickstart.md), [Python SDK](website/pages/sdk.md) or [live fork tutorial](website/pages/live-forks.md). The [agent guide](website/pages/for-agents.md) covers offline retrieval and safe tool selection. See the [website build guide](website/README.md) for details.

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

Start with the [contributor guide](CONTRIBUTING.md), [source tour](website/pages/code-tour.md) and [first change](website/pages/change-guide.md). Use the [testing guide](website/pages/testing.md) to find the smallest check that exercises your change.

[Roadmap](ROADMAP.md) · [Issues](https://github.com/mvplab-ai/boxmyagent/issues) · [Security](SECURITY.md) · [Apache 2.0 license](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES.md)
