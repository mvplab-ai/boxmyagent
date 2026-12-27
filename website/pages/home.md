# Which patch passes?

BoxMyAgent is a free, self-hosted sandbox for AI coding agents. Run tests on your own Linux machine or cloud VM and keep reports after workspace cleanup.

Need a workspace for live previews? Try [Boxfork](https://boxfork.dev/) or [compare Boxfork and BoxMyAgent](boxfork-vs-boxmyagent.md).

[Start here](start-here.md) to try the cart in your browser, [watch a recorded demo](demos.md) or [trace the system](diagrams.md).

## Where does my code run?

Your Mac or Linux client sends selected files to a Linux controller you operate. The controller runs the command in a separate workspace. Give two agents the same starting files and [compare their fixes](compare-runs.md) using the collected reports. You supply the machine and storage. Your cloud provider may charge for those resources.

## Install the CLI

Run this as a regular user on macOS or Linux. You can [read the installer first](install.md#install-with-curl).

```sh
curl -fsSL https://get.boxmyagent.com | sh
```

Check the client with `boxmyagent --version`. The default install adds the CLI and MCP adapter under `~/.local/bin`. To run code, [connect to a private controller](install.md#connect-to-a-private-controller) or [set up a Linux host](self-host.md). A Mac connecting to a remote controller needs no local VM.

For an application, [choose a Python or TypeScript SDK](install.md#install-an-sdk). You can also [unpack both clients](install.md#unpack-the-sample-and-sdks) without using a package registry. Operators can [review and qualify the Python guest image](self-host.md#build-and-qualify-a-guest-image) separately.

## Try the prebuilt demo

The [macOS or Linux installer](install.md) has a one-time `--demo` option. It starts a temporary controller, runs the trusted shopping cart tests, checks the failure report, fixes the copy and runs the tests again. It removes the temporary reports and keys at the end.

Use Python 3.10 or later and a [prepared Linux machine or Mac Podman VM](install.md#run-the-bundled-demo). This development runtime shares the Linux kernel. Keep it limited to trusted code.

## Compare two runs

To keep the results yourself, use the [quickstart](quickstart.md). It uses a cart with two items costing 5 and 7. One implementation forgets the shipping charge. With shipping set to 3 it returns 12 instead of 15. The corrected implementation includes shipping and passes both tests.

Use the root of a checkout or [unpacked example kit](install.md#unpack-the-sample-and-sdks) with a configured controller and a Python 3 guest.

```sh
cd examples/first-run
boxmyagent doctor
boxmyagent run --collect reports -- python3 -B run_tests.py
```

The first run is expected to fail. Use the [CLI guide](cli.md) to reconnect by ID and retrieve `reports/tests.xml`, then change the calculation and run it again.

## Why use BoxMyAgent?

BoxMyAgent runs a test on a copy of your checkout and retains the selected output when the temporary workspace is removed. In a [same-host benchmark](sandbox-latency.md), the median time to run the failing cart, verify its XML, edit the copy and verify a passing report fell from 926 to 553 ms. Compare the [workflow and measured limits](compare.md) with Claude Platform, E2B, Daytona, OpenSandbox, Modal and Podman.

## Choose a workflow

- [Set up a Linux host](self-host.md) or [install a client](install.md).
- Connect with [Python](sdk.md), [TypeScript](typescript.md), [MCP](mcp.md) or the [HTTP API](api.md).
- [Branch a running process](live-forks.md) on qualified offline Firecracker hosts.
- [Run parallel rollouts](rl.md) and [check trajectory replay](rl-replay.md).
- [Review isolation and security](security.md) before admitting workloads.
- [Pick a roadmap issue](../../ROADMAP.md) or [prepare a first pull request](contributing.md).
- [Read the agent guide](for-agents.md) or open the [Markdown index](https://boxmyagent.com/llms.txt).
