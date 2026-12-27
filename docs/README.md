# BoxMyAgent documentation

Start with a real failing test in a disposable Linux workspace. You can inspect the output, recover the XML after cleanup and rerun the test with a patch. The development example needs a trusted fixture. Read the isolation requirements before you run unfamiliar code.

[Install the CLI in one command](../website/pages/install.md#one-line-install) or [try the cart without installing](../website/pages/install.md#run-the-bundled-demo).

**New to sandboxes?** [Start with the browser exercise](../website/pages/start-here.md). [Watch the demos](../demos/README.md) or [follow the diagrams](../website/pages/diagrams.md), then [check your answers](../website/pages/practice.md). If a command fails, [start with the symptom](../website/pages/first-error.md).

**[Quickstart](../website/pages/quickstart.md)** · **[Architecture](../website/pages/architecture.md)** · **[Contributing](../CONTRIBUTING.md)** · **[HTTP reference](../website/pages/api.md)** · **[Troubleshooting](../website/pages/troubleshooting.md)**

[Choose Boxfork or BoxMyAgent](../website/pages/boxfork-vs-boxmyagent.md) · [Compare sandboxes](../website/pages/compare.md) · [Local command and SDK benchmarks](../website/pages/sandbox-latency.md) · [Reproduce the measurements](../proof/latency/README.md)

## Choose your first exercise

| You have | Follow | What to verify |
| --- | --- | --- |
| A prepared Podman machine on macOS or a Linux development host | [Run the installer with `--demo`](../website/pages/install.md#run-the-bundled-demo) | The expected failure, two passing tests after the fix and confirmation of cleanup |
| A configured controller | [Run the cart tests](../website/pages/quickstart.md) | Two assertions, one failure, a saved report and a removed workspace |
| A dedicated Linux server | [Install the client](../website/pages/install.md) and [set up Linux](../website/pages/self-host.md) | The expected project and supported backend in `boxmyagent doctor` |
| Python and a separate collection process | [Hand off a run by ID](../website/pages/first-python.md) | The second process reads the original XML |
| A TypeScript project | [Verify a patch](../website/pages/first-typescript.md) | The download digest matches and the source stays unchanged |
| Two proposed fixes | [Compare independent checkouts](../website/pages/compare-runs.md) | The patch that hardcodes shipping fails the free-shipping case |
| A CI runner | [Keep reports when a job fails](../website/pages/ci.md) | The pipeline distinguishes a test failure from missing evidence |

## Follow one command through the service

[![Client, controller, storage, runtime and guest boundaries](../website/pages/architecture.svg)](../website/pages/architecture.md)

1. Start with the [architecture walkthrough](../website/pages/architecture.md) and the [glossary of IDs](../website/pages/glossary.md). Keep the run and command IDs together.
2. Trace a [workspace generation](../website/pages/lifecycle.md) and [command dispatch](../website/pages/command-execution.md). Identify when an accepted run still needs its input files.
3. Read [storage and recovery](../website/pages/persistence.md) and the [runtime contract](../website/pages/runtime-contract.md). Identify the last point at which a replacement writer can safely take over.
4. Review the [design decisions](../website/pages/decisions.md). Each calls out a test to run before changing a guarantee.

## Work with sandboxes

- [CLI command guide](../website/pages/cli.md) and [checkout configuration](../website/pages/configuration.md) cover job recipes and local settings.
- [Named workspaces](../website/pages/workspaces.md) and [file selection and artifacts](../website/pages/files-and-artifacts.md) explain sync plans, conflict handling and report retention.
- [Files versus live process state](../website/pages/files-vs-live.md), [live fork tutorial](../website/pages/live-forks.md) and [fork recovery](../website/pages/fork-recovery.md) explain what is copied and what to do after interruption. Live forks require a qualified offline x86-64 KVM host with explicit opt-in.

## Build a client or agent

| Interface | Guides |
| --- | --- |
| Python and TypeScript | [SDK layout](../sdk/README.md), [Python](../website/pages/sdk.md), [TypeScript](../website/pages/typescript.md) |
| HTTP | [End-to-end HTTP example](../website/pages/http-walkthrough.md), [streams and cursors](../website/pages/event-streams.md), [error handling](../website/pages/errors.md) |
| API definitions | [OpenAPI JSON](openapi.json), [authentication and retries](../website/pages/api.md), [fields and constraints](../website/pages/api-models.md) |
| Endpoint groups | [Sandboxes](../website/pages/api-sandboxes.md), [runs](../website/pages/api-runs.md), [files](../website/pages/api-files.md), [project access](../website/pages/api-admin.md), [agent sessions](../website/pages/api-agents.md) |
| Agent integration | [Guide for AI agents](../website/pages/for-agents.md), [MCP](../website/pages/mcp.md), [managed sessions](../website/pages/managed-agents.md), [model boundary](../website/pages/model-boundary.md) |

## Run a reproducible evaluation

Start with the [two-action policy](../website/pages/rl.md). The held-out result should be 2. Then [build a delivery environment](../website/pages/rl-environment.md) and distinguish a completed task from an exhausted step budget. The [replay guide](../website/pages/rl-replay.md) explains how to investigate a divergent trajectory. See also [the SDK contract](rl.md) and [runnable training script](../examples/rl/train.py).

## Operate and recover a host

| Decision | Documentation |
| --- | --- |
| Prepare a machine | [Host checklist](../website/pages/host-checklist.md), [service installer](install.md), [single-host setup](self-host.md), [migration](rename.md) |
| Choose a provider | [Images and gVisor](../images/README.md), [Firecracker](../website/pages/firecracker.md), [GPU](../website/pages/gpu.md), [Kubernetes](../website/pages/kubernetes.md) |
| Determine trust | [Isolation guide](../website/pages/security.md), [operator checks](security.md), [access control](../website/pages/access-control.md), [network and secrets](../website/pages/network-policy.md) |
| Keep the service healthy | [Operations](../website/pages/operations.md), [backup and restore](../website/pages/backup-restore.md), [benchmark interpretation](../website/pages/benchmarks.md) |
| Investigate trouble | [Troubleshooting](../website/pages/troubleshooting.md), [recovery checklist](../wiki/recover-a-run.md), [confidential reporting](../SECURITY.md) |

## Make a contribution

[Pick a roadmap task](../ROADMAP.md) by language or [browse good first issues](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue). Each issue links to the affected files, a starting test and the expected outcome.

Use the [contribution workflow](../CONTRIBUTING.md) and [first contribution guide](../website/pages/contributing.md). Follow the [code tour](../website/pages/code-tour.md), practice a [small CLI change](../website/pages/change-guide.md) and select a [test matrix](../website/pages/testing.md). The [roadmap](../ROADMAP.md) explains which evidence each milestone needs.

## Read offline

With Python 3.10 or newer and Make, run these commands from the repository root. They need no controller, model credentials or network access.

```sh
make docs
make docs-test
```

Open `bin/docs/index.html` for the product demo or `bin/docs/docs/index.html` for the handbook. Use `/` to search. Each chapter includes a Markdown alternative. The generated `llms.txt` lists articles, `llms-full.txt` contains the text, and `docs.json` indexes titles and URLs. Follow the [site build guide](../website/README.md) when editing the sources.
