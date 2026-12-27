# Self-hosted AI agent sandboxes

BoxMyAgent gives each AI agent an isolated Linux workspace on your own hardware. Run code, collect test reports, and branch a running process to try different inputs. The command-line tool and SDKs use the name `boxmyagent`.

## First time here?

For a real run, [download the macOS or Linux alpha](https://github.com/mvplab-ai/boxmyagent/releases/tag/v0.1.0-alpha.1) and [verify it](install.md#install-with-curl). Use [the bundled demo](install.md#run-the-bundled-demo) to run the trusted cart without installing, or install the client to connect to an existing project.

[Try the cart](start-here.md) in your browser. Change the shipping fee and predict which test fails. Then [watch the run](demos.md) or follow the [quickstart](quickstart.md) in a disposable workspace. You can complete the browser exercise without a server, API key or model.

Use the [diagrams](diagrams.md) to trace the files. If a command surprises you, [match the first error](first-error.md) before retrying. The [practice exercises](practice.md) include answers you can check yourself.

## Choose a path

| I want to… | Start here | Then try |
| --- | --- | --- |
| Get the client | [Verify and install](install.md#install-with-curl) | [Connect to your project](install.md#connect-to-a-private-controller) |
| Run a test | [CLI quickstart](quickstart.md) | [Compare two candidate fixes](compare-runs.md) |
| Connect an application | [Python](first-python.md) or [TypeScript](first-typescript.md) | [HTTP requests and retries](http-walkthrough.md) |
| Understand the system | [Architecture diagram](architecture.md) | [Follow the state transitions](lifecycle.md) |
| Train an agent | [Build an RL environment](rl-environment.md) | [Replay a trajectory](rl-replay.md) |
| Operate a service | [Host checklist](host-checklist.md) | [Run a restore drill](backup-restore.md) |
| Submit a change | [Contributor guide](contributing.md) | [Source tour](code-tour.md) and [first change](change-guide.md) |

Use the [ID glossary](glossary.md) to interpret a receipt, [error reference](errors.md) to investigate a failure or [agent guide](for-agents.md) to navigate the same documentation as Markdown.

## Run a checkout

Start at the top of the [unpacked kit](install.md#unpack-the-sample-and-sdks) or a source checkout. These examples use a configured controller and a private project key. The [quickstart](quickstart.md) walks through setup and the expected result.

```sh
cd examples/first-run
boxmyagent doctor
boxmyagent run --collect reports -- \
  python3 -B run_tests.py
```

The sample has one failing test. The cart totals 12 before shipping and should total 15 after shipping. **Exit code 1 is expected.** Keep the run ID and command ID from the output.

## Retrieve the report

The job can finish and its temporary workspace can disappear before you reconnect. Use the run ID for artifacts and the command ID for output. Replace the placeholders with the IDs you saved.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID --out ./test-results
cat ./test-results/reports/tests.xml
```

## Choose a runtime

| Runtime | Good for | Fork support |
| --- | --- | --- |
| Local namespaces | Trusted development on Linux | Files |
| Docker with gVisor | Isolated jobs on a qualified Linux host | Files |
| Firecracker | Offline processes on x86-64 Linux with KVM | Files and opt-in live forks |
| Kubernetes | Project namespaces with qualified persistent storage | Files |

Use `boxmyagent backends` to inspect the controller you are actually using. The local development runtime shares the host kernel. Read the [security model](security.md) before deciding which code to admit.

## Fork a running process

A [live fork](live-forks.md) copies a running command tree with its memory and open files. The copies get their own inputs, logs and writable disks. This requires a qualified host, explicit opt-in and an active offline command. A [files-only fork](files-vs-live.md) starts with a clean process instead.

## Next steps

- [Keep a workspace](workspaces.md) for incremental sync and repeated tests.
- [Run parallel RL rollouts](rl.md) using a separate sandbox for each episode.
- [Connect an MCP client](mcp.md) with a short-lived task grant.
- [Read the API reference](api.md) for authentication, operations and retries.
