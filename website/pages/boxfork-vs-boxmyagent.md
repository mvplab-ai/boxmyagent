# Boxfork vs BoxMyAgent

Choose Boxfork to keep working in a Linux environment and preview an app. Choose BoxMyAgent to test agent fixes and recover the reports after cleanup.

Both are open source and free to self-host. You can install either project on its own. Start with what you want to do next.

## Which one should I use?

| I want to… | Start with | First step |
| --- | --- | --- |
| Edit a web app and check the running page in my browser | Boxfork | [Forward a port from the sandbox](https://github.com/mvplab-ai/boxfork/blob/v0.5.1/docs/guide.md#reach-a-port-in-a-sandbox). |
| Give each developer a copy of an environment with dependencies installed | Boxfork | [Keep a pool of sandboxes ready](https://github.com/mvplab-ai/boxfork/blob/v0.5.1/docs/internals/pools.md) from a prepared snapshot. |
| Keep data when a container goes away | Boxfork | [Mount a named volume](https://github.com/mvplab-ai/boxfork/blob/v0.5.1/docs/guide.md#volumes). |
| Check two proposed patches against the same tests | BoxMyAgent | [Submit each patch separately](compare-runs.md) and compare the saved XML reports. |
| Close my terminal after submitting a job | BoxMyAgent | [Detach the run](cli.md), save its ID and [reconnect](troubleshooting.md#i-lost-the-terminal) from an authorized client. |
| Let CI fetch a test report after deleting a temporary workspace | BoxMyAgent | [Collect the report](files-and-artifacts.md#download-after-removing-the-sandbox) and download it by run ID. |

## One checkout, two different questions

A checkout page leaves shipping out of the total. Two agents propose fixes. The team wants to inspect the page and check both calculations.

**Does the page look right?** Start the web server inside a [Boxfork workspace](https://boxfork.dev/start/quickstart/). Forward its port, open the page and change the shipping option. Keep the server running while you edit the page.

**Which patch calculates the right total?** A cart holds $12 of goods. One agent adds a fixed $3. Another adds the actual shipping charge. Both return $15 for paid shipping. Only the second returns $12 for free shipping. Follow the [BoxMyAgent comparison](compare-runs.md) to run both candidates and see the difference in the test reports.

The examples stand alone. If you use both tools, keep the source changes in version control. Each tool manages its own workspaces, IDs and credentials.

## What happens if I disconnect?

With Boxfork, a [foreground API command](https://github.com/mvplab-ai/boxfork/blob/v0.5.1/docs/guide.md#a-command-needs-its-client) ends when its request stops. You can start a background process and track its output yourself.

With BoxMyAgent, use a separately running controller. Submit with `--detach` and `--collect`, then save the run ID before disconnecting. Keep the controller and its storage available. The single-host controller retains collected artifacts for 24 hours. Download important reports before they expire. The temporary [installer demo](install.md#run-the-bundled-demo) removes its own controller when the demo ends.

## Does a fork keep a running program?

A [Boxfork fork](https://github.com/mvplab-ai/boxfork/blob/v0.5.1/docs/internals/snapshots-and-forks.md) creates new sandboxes from a filesystem snapshot. It excludes process memory and the contents of mounted volumes. BoxMyAgent also defaults to [files-only forks](files-vs-live.md). Its optional [live fork](live-forks.md) can continue a running process on a qualified offline Firecracker host.

## Try a project

- [Open the Boxfork guide](https://boxfork.dev/guide/#reach-a-port-in-a-sandbox) to prepare a workspace and preview a service.
- [Try the BoxMyAgent cart in your browser](start-here.md) or [run both fixes on Linux](compare-runs.md).
