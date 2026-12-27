# BoxMyAgent vs other AI agent sandboxes

BoxMyAgent is a good fit for short coding tasks on a Linux host you control. Run two patches, disconnect, and compare the original test reports after both workspaces are gone.

Need a running web app, a forwarded port or a pool of ready workspaces? [Compare Boxfork and BoxMyAgent](boxfork-vs-boxmyagent.md) using the same shopping cart example.

## Why use BoxMyAgent for patch evaluation?

Consider a shopping cart that forgets to include shipping. One agent adds a fixed fee. Another adds the actual shipping charge. Both pass the paid order. Only the second passes free shipping. You need the reports from the two original attempts to tell which agent fixed the bug.

1. Give both agents independent copies of the same [sample](quickstart.md) and submit the same test command with `--detach --collect reports/tests.xml`.
2. Save the two run IDs and close the client. A later client with the right permissions can retrieve the reports while the controller retains them.
3. Check `exit_code`, `artifact_status` and `cleanup_status` separately. A failing test can still have a complete report and a successfully removed workspace.
4. If a connection drops before the exit is confirmed, inspect the receipt. An unknown outcome is a reason to investigate before you repeat a write.

The [two-fix tutorial](compare-runs.md) walks through this exact test. The [latency measurements](sandbox-latency.md) show the cost of running a command and of verifying two XML reports. The single-host controller keeps artifacts for 24 hours, subject to the continued availability of its data. Copy important results to your own storage.

## BoxMyAgent vs Claude Platform

There are three different things people mean by a Claude sandbox. Choosing between them starts with who decides what code to run.

| You need | How Anthropic handles it | Where BoxMyAgent helps |
| --- | --- | --- |
| Claude works with files inside a conversation | The [Code Execution tool](https://platform.claude.com/docs/en/agents-and-tools/tool-use/code-execution-tool) runs Bash and file operations in an Anthropic-managed container. Reuse the container ID for up to 30 days from creation. The Files API handles uploaded and generated files. | Your test harness chooses the exact command and output paths. It can run the same test without a model request. |
| An application delegates a multi-step task | [Claude Managed Agents](https://platform.claude.com/docs/en/managed-agents/overview) coordinates sessions, tools and agent turns. Anthropic documents [cloud and customer-run workspaces](https://platform.claude.com/docs/en/managed-agents/choosing-an-environment) and a [self-hosted service](https://platform.claude.com/docs/en/managed-agents/self-hosted) available through the account team. | Keep an existing orchestrator, choose your own model or use plain CI. A single Linux installation can serve the CLI, SDKs and [MCP](mcp.md). |
| Restrict a local shell process | The open-source [Anthropic Sandbox Runtime](https://github.com/anthropics/sandbox-runtime) applies operating-system restrictions to commands. It can run independently of Claude. | Add a controller that owns the workspace lifecycle, records command status and collects reports. The local CLI comparison measures this specific runtime. |

[Claude Code’s optional shell sandbox](https://code.claude.com/docs/en/sandboxing) runs inside the coding client. The timing trial used the standalone SRT CLI. It did not run Claude Code.

If your application already works inside the Messages API, the Code Execution tool can save you the work of operating a service. If you want to keep Claude as the coding agent and move test execution to a machine you control, upload the checkout to an authorized workspace, then connect [Claude Code](https://code.claude.com/docs/en/mcp) to the [local stdio adapter](mcp.md) with a [scoped grant](access-control.md). Start by inspecting status before allowing execution.

## Open-source and hosted options

| Product | A reason to choose it | A reason to choose BoxMyAgent |
| --- | --- | --- |
| [E2B](https://docs.e2b.dev/sandbox/persistence) | Pause and resume a running environment. [E2B Embed](https://github.com/e2b-dev/runtime/blob/main/embed/README.md) also offers an open-source, single-host option. | You want a first test on a prepared Linux VM without KVM, followed by an explicit choice of a stronger runtime for unfamiliar code. |
| [Daytona](https://www.daytona.com/docs/process-execution) | Use a managed development environment with process sessions, logs and reconnection. | You want to inspect and operate the [controller source](https://github.com/mvplab-ai/boxmyagent) yourself and keep run evidence on your infrastructure. |
| [OpenSandbox](https://open-sandbox.ai/getting-started/installation) | Run a sandbox service on Docker or Kubernetes. Its [Harbor integration](https://open-sandbox.ai/examples/harbor-evaluation) also collects evaluation artifacts before teardown. | You want to compare two local checkouts from one CLI and recover each report by run ID without setting up an evaluation framework. |
| [Modal Sandboxes](https://modal.com/docs/guide/sandboxes) | [Scale out](https://modal.com/docs/guide/sandbox-scale) without maintaining the machines yourself. | Your team already operates suitable capacity and wants to keep project credentials, storage and scheduling local. |
| [Docker Sandboxes](https://docs.docker.com/sandboxes/architecture/) | Give an interactive agent a local microVM with its own Docker daemon. | Your main interaction is submitting short runs and retrieving evidence from another client later. |
| [Podman](https://docs.podman.io/en/latest/markdown/podman-run.1.html) | Run a particular OCI image directly and control its container lifecycle with familiar tools. | You want the controller to handle input selection, test reports, durable receipts and cleanup in a single checkout run. |

Self-hosting by itself is common. The practical question is how much application code you need to recover the right result after a failure. Compare that workflow alongside startup cost and isolation.

## When to use a different setup

- **You need a managed fleet.** With BoxMyAgent you operate the host, qualify the runtime, maintain storage and test backups. Self-hosting is free software. Compute and storage still cost money.
- **You run untrusted code.** The development backend shares the host kernel. Use the [runtime checklist](host-checklist.md) and qualify the actual environment first. Timing a trusted local process says nothing about whether a different isolation boundary is suitable.
- **You need a long training job.** Ordinary commands have a 60-second limit. The [RL example](rl.md) runs many short steps. Test your actual step duration and recovery requirements before committing to a backend.

## How to check the claims

Try the [one-command demo](install.md#run-the-bundled-demo), then run the [detached comparison](compare-runs.md) in a persistent project. Read both saved run IDs and compare the XML. Repeating that submission loop starts new work. To test retries separately, use the [HTTP exercise with a fixed request key](http-walkthrough.md). Measure from the client location you intend to use. The [benchmark protocol](sandbox-latency.md) lists the commands, sample counts, failures and measurement boundaries.

Product documentation was reviewed on December 27, 2026. The linked sources describe each product’s own behavior. Only the explicitly named local tools were run in our timing trial.
