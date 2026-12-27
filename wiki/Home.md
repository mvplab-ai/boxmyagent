# BoxMyAgent developer wiki

How do you tell which agent change actually worked when the terminal disappears halfway through a test? Start with two disposable workspaces, save their IDs and compare the reports. These guides live beside the source so each checkout carries the instructions for its own revision.

[Install the CLI in one command](../website/pages/install.md#one-line-install), [try the cart without installing](../website/pages/install.md#run-the-bundled-demo) or [unpack the example kit](../website/pages/install.md#unpack-the-sample-and-sdks).

**New to sandboxes?** [Start with the browser exercise](../website/pages/start-here.md). [Watch the demos](../demos/README.md) or [follow the diagrams](../website/pages/diagrams.md), then [check your answers](../website/pages/practice.md). If a command fails, [start with the symptom](../website/pages/first-error.md).

| Your goal | Start here | You should finish with |
| --- | --- | --- |
| Make one verified run | [First run](../website/pages/quickstart.md) | Two tests and one intentional failure in a recovered XML file |
| Evaluate two patches | [Compare fixes](compare-fixes.md) | Two run IDs, two reports and a reason to choose one patch |
| Recover after a disconnect | [Recover a run](recover-a-run.md) | A known outcome or a clear reason to stop and investigate |
| Decide which isolation you need | [Choose a runtime](choose-a-runtime.md) | A list of host checks and supported fork modes |
| Repeat a policy evaluation | [Replay an evaluation](replay-an-evaluation.md) | A saved trajectory and a verified replay in a fresh workspace |

## Contribute to BoxMyAgent

Start with the [roadmap](../ROADMAP.md) or [good first issues](https://github.com/mvplab-ai/boxmyagent/labels/good%20first%20issue). Choose a language, check the issue for work in progress and use the [contributor guide](../CONTRIBUTING.md) to run a focused check. The introductory tasks need no controller or cloud account.

## Use the full handbook

The [guide index](../docs/README.md) links the tutorials and API reference. Start with the [architecture diagram](../website/pages/architecture.md) to follow a checkout, the [glossary](../website/pages/glossary.md) to decode a receipt or the [error guide](../website/pages/errors.md) to investigate an unexpected status. Use the [contributor walkthrough](../website/pages/contributing.md) to reproduce a bug and send a change for review.

## Where each piece runs

Your Mac or Linux client selects local files. The Linux controller tracks the project, credentials, workspaces, commands and collected reports. The guest runs the command in its own workspace. Copying output back to your checkout requires an explicit download or pull.

See [Linux service installation](../docs/install.md#linux-server) for the separate, administrator-managed controller. Read [self-hosting](../docs/self-host.md) for local development and [security](../SECURITY.md) before connecting real code. The [CLI guide](../website/pages/cli.md), [SDKs](../sdk/README.md), [MCP setup](../website/pages/mcp.md) and [API contract](../docs/openapi.json) cover individual calls.

## Improve these guides

Follow the [roadmap](../ROADMAP.md), search [existing issues](https://github.com/mvplab-ai/boxmyagent/issues) and use the [contributor guide](../CONTRIBUTING.md). Keep tutorial fixes in the same change as the behavior they describe.
