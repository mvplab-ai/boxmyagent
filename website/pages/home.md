# A sandbox for every AI agent

BoxMyAgent runs code in isolated Linux workspaces on your own hardware. Give two agents the same checkout, try different fixes and collect both reports after the workspaces are gone.

[Start here](start-here.md) to try the cart in your browser, [watch a recorded demo](demos.md) or [trace the system](diagrams.md).

## Install the CLI

```sh
curl -fsSL https://get.boxmyagent.com | sh
```

## Try the prebuilt demo

Use the [macOS or Linux installer](install.md). With Python and a prepared Linux host or Podman machine, the `--demo` option runs the trusted cart without installing tools or compiling source. The [installer guide](install.md#run-the-bundled-demo) lists the host prerequisites.

## Compare two runs

The [quickstart](quickstart.md) uses a cart with two items costing 5 and 7. One implementation forgets the shipping charge. With shipping set to 3 it returns 12 instead of 15. The corrected implementation includes shipping and passes both tests.

```sh
cd examples/first-run
boxmyagent doctor
boxmyagent run --collect reports -- python3 -B run_tests.py
```

Run these commands from a configured checkout. The first run is expected to fail. Use the [CLI guide](cli.md) to reconnect by ID and retrieve `reports/tests.xml`, then change the calculation and run it again.

## Choose a workflow

- [Set up a Linux host](self-host.md) or [install a client](install.md).
- Connect with [Python](sdk.md), [TypeScript](typescript.md), [MCP](mcp.md) or the [HTTP API](api.md).
- [Branch a running process](live-forks.md) on qualified offline Firecracker hosts.
- [Run parallel rollouts](rl.md) and [check trajectory replay](rl-replay.md).
- [Review isolation and security](security.md) before admitting workloads.
- [Read the agent guide](for-agents.md) or open the generated `llms.txt` index.
