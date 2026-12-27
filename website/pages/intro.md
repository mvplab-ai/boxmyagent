# Self-hosted AI agent sandboxes

BoxMyAgent lets you run agent code in Linux workspaces you control. Install a Mac or Linux client, connect to a controller and recover a test report.

**Boxfork or BoxMyAgent?** Choose [Boxfork](https://boxfork.dev/) to edit and preview a running app. Choose BoxMyAgent to check a patch and keep the report. [See both workflows](boxfork-vs-boxmyagent.md).

[Compare AI agent sandboxes](compare.md) or [check the measured CLI and SDK timings](sandbox-latency.md). Both guides explain when these results apply to your workload.

## First time here?

[Install the CLI in one command](install.md#one-line-install) to connect to your own controller, or [try the cart without installing](install.md#run-the-bundled-demo).

[Try the cart](start-here.md) in your browser. Change the shipping fee and predict which test fails. Then [watch the run](demos.md) or follow the [quickstart](quickstart.md) in a disposable workspace. You can complete the browser exercise without a server, API key or model.

Use the [diagrams](diagrams.md) to trace the files. If a command surprises you, [match the first error](first-error.md) before retrying. The [practice exercises](practice.md) include answers you can check yourself.

## Do I need a Linux server?

You need Linux to run a sandbox. A macOS or Linux client can connect to an existing controller over a private connection. The CLI and SDKs use the name `boxmyagent`. The client installer puts `boxmyagent` and `boxmyagent-mcp` in your user account. It starts no server.

| What you have | Where the code runs | How to start |
| --- | --- | --- |
| A browser | The shipping example runs only in the page | [Try the cart](start-here.md) without a service or project key. |
| A Mac and a project on a remote host | The project's Linux host | [Connect your client](install.md#connect-to-a-private-controller). No local VM is needed. |
| A Mac and no controller | Your prepared Podman Linux VM | [Try the demo](install.md#run-the-bundled-demo) with trusted code. |
| A Linux machine or cloud VM | Your own Linux host | [Choose development or a persistent service](self-host.md#choose-a-linux-setup). |

BoxMyAgent is free to self-host. You supply compute, storage and any model you choose to use. The cart tests need no AI model. Cloud infrastructure costs depend on your provider.

## Choose a path

| I want to… | Start here | Then try |
| --- | --- | --- |
| Get the client | [One-line install](install.md#one-line-install) | [Connect to your project](install.md#connect-to-a-private-controller) |
| Run a test | [CLI quickstart](quickstart.md) | [Compare two candidate fixes](compare-runs.md) |
| Connect an application | [Python](first-python.md) or [TypeScript](first-typescript.md) | [HTTP requests and retries](http-walkthrough.md) |
| Understand the system | [Architecture diagram](architecture.md) | [Follow the state transitions](lifecycle.md) |
| Train an agent | [Build an RL environment](rl-environment.md) | [Replay a trajectory](rl-replay.md) |
| Operate a service | [Host checklist](host-checklist.md) | [Run a restore drill](backup-restore.md) |
| Pick a task | [Roadmap and first issues](../../ROADMAP.md) | [Open tasks without a server](https://github.com/mvplab-ai/boxmyagent/labels/no%20server%20needed) |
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

The original XML should show `tests="2"` and `failures="1"`. A failed test can still have a saved report and a removed workspace. Check these outcomes separately in [the quickstart](quickstart.md#recover-the-report).

## Choose a runtime

| Runtime | Good for | Fork support |
| --- | --- | --- |
| Local namespaces | Trusted development on Linux | Files |
| Docker with gVisor | Isolated jobs on a qualified Linux host | Files |
| Firecracker | Offline processes on x86-64 Linux with KVM | Files and opt-in live forks |
| Kubernetes | Project namespaces with qualified persistent storage | Files |

Use `boxmyagent backends` to inspect the controller you are actually using. The local development runtime shares the Linux kernel and provides no hard per-job CPU or disk quotas. A passing demo does not qualify a host for unfamiliar code. Read the [security model](security.md) before deciding which code to admit.

## Fork a running process

A [live fork](live-forks.md) copies a running command tree with its memory and open files. The copies get their own inputs, logs and writable disks. This requires a qualified host, explicit opt-in and an active offline command. A [files-only fork](files-vs-live.md) starts with a clean process instead.

## Next steps

- [Keep a workspace](workspaces.md) for incremental sync and repeated tests.
- [Run parallel RL rollouts](rl.md) using a separate sandbox for each episode.
- [Connect an MCP client](mcp.md) with a short-lived task grant.
- [Read the API reference](api.md) for authentication, operations and retries.
