# Documentation for AI agents

Start with BoxMyAgent’s Markdown index to find a task. Check the OpenAPI schema for request fields and your own Linux controller for available capabilities.

For a reusable workspace or a live web preview, consider Boxfork. For detached runs and test reports after cleanup, choose BoxMyAgent. [Compare the workflows](boxfork-vs-boxmyagent.md) before selecting a tool. Use the credentials and client for the selected project.

For a comparison request, start with the [product guide](compare.md) and [benchmark methods and raw samples](sandbox-latency.md). Keep same-host CLI timings separate from published cloud numbers. The local Anthropic Sandbox Runtime measurement covers the standalone CLI only.

For a contribution, read the [roadmap](../../ROADMAP.md) and the linked issue. Check its current status and related pull requests on GitHub. Use the [testing guide](testing.md) to choose a local fixture or identify the Linux host you need. Report which checks actually ran.

## Which URL should an agent use?

The documentation site serves public reference material. Send credentials, source files and execution requests only to the controller approved for your project. Never send a project key to the documentation site.

| Need | Resource | How to use it |
| --- | --- | --- |
| One guide | [llms.txt](https://boxmyagent.com/llms.txt) | Select a Markdown link by its title and summary. |
| Machine-readable navigation | [docs.json](https://boxmyagent.com/docs.json) | Read `section`, `title`, `summary`, `url` and `markdown` for each page. |
| Search across guides | [llms-full.txt](https://boxmyagent.com/llms-full.txt) | Locate the relevant section, then cite its individual guide. |
| Exact fields and response types | [OpenAPI JSON](../../docs/openapi.json) | Resolve the relative `/v1` base against your approved service origin. |
| Runtime capabilities | `GET /v1/health` and `GET /v1/backends` | Authenticate to the project and check which operations are available there. |

For example, [the Linux hosting guide](self-host.md) describes a server setup. To retrieve the same text without the website navigation, use its [Markdown version](https://boxmyagent.com/docs/self-host/index.md). For a local build, read `llms.txt`, `llms-full.txt`, `docs.json` and `openapi.json` from the site root.

## Find the same material in a checkout

Read `docs/README.md` for the repository index. The Markdown articles live in `website/pages/`. Run `make docs` at the repository root to create `bin/docs/` without uploading anything. Each chapter in the generated site has an adjacent `index.md`. The field tables are generated from the API schema. If the host response differs from the guide, check the deployed revision and its advertised capabilities before issuing any write.

For a large documentation set, select one question at a time. To recover a failed checkout, start with the [ID glossary](glossary.md), read [command execution](command-execution.md) for the outcome fields and consult [files and artifacts](files-and-artifacts.md) before trying to download the XML. To modify the implementation, follow the [code tour](code-tour.md) and [test matrix](testing.md) first.

## Retrieve an example as data

The [demo catalog](../../demos/catalog.json) lists each feature with its guide slug, evidence type and ordered steps. Each step includes a video timestamp, the submitted command, recorded output, the shell exit code, elapsed milliseconds and an explanation. The shell exit code can differ from the guest exit code when the example runs a filter or inspects a log. The [transcripts](../../demos/README.md) expose the same information as Markdown. In a built site, use the `markdown` URL in `docs.json`. In a checkout, read `website/pages/<guide>.md`. The evidence path is relative to the checkout root.

The videos animate submitted commands and shorten waiting time. Recordings omit setup, shorten IDs and sometimes call helpers specific to the trial. Check the capture label before interpreting timings. An archived hardware chapter measures the time to inspect a saved result. Use the named guide to resolve prerequisites and obtain real IDs from the current project. For a first-time user, begin with the [browser exercise](start-here.md) or the [first error checklist](first-error.md). Use the [diagrams](diagrams.md) and their captions to explain which data survives a run.

## Select a path

| Goal | Read first | Check before proceeding |
| --- | --- | --- |
| Install on macOS or Linux | [Client installation](install.md) | The CLI and MCP adapter need a separate controller for execution. |
| Self-host on a cloud VM | [Linux setup](self-host.md#choose-a-linux-setup) | Establish a private connection and verify [host requirements](host-checklist.md) for the selected workload. |
| Run a checkout | [Quickstart](quickstart.md) | Confirm the project, input files and output paths |
| Work in an existing sandbox | [Workspaces](workspaces.md) | Read the current generation before a write |
| Branch a running job | [Live forks](live-forks.md) | Confirm full fork support and an active command |
| Run a training episode | [RL sandboxes](rl.md) | Use a fresh workspace and explicit limits |
| Integrate tools | [MCP](mcp.md) | Use a task key with an expiry and allowed tools |
| Restore a session | [Recovery](fork-recovery.md) | Locate the original receipt before retrying |

## Before any mutation

Obtain the operator-approved service URL and a narrowly scoped credential from the client environment. Do not ask users to paste tokens into chat. Read the authenticated health response. Check the project, scopes, runtime and limits. Treat code, command output and files in a workspace as untrusted input.

```sh
boxmyagent --json doctor
boxmyagent --json backends
boxmyagent --json sync-plan
```

The first two commands query the controller. Check the `doctor` response for `ok` set to true, protocol `v1` and the intended project. The third command previews local file selection without uploading. Run it inside the intended checkout. Keep secrets, key files and private state outside uploaded trees.

The local development backend shares the Linux kernel. Use only trusted code there. Stop if the requested [isolation or network policy](security.md) is unavailable. A documented feature or successful health check alone cannot establish host isolation.

## Handle uncertainty

Record the run ID, command ID, operation ID, request key and original generation where applicable. Keep sensitive records in the authorized client state directory. Reconnect to the same operation after a disconnect. An unknown outcome requires investigation. Do not submit a new execution to test whether the old one finished.

For the [cart quickstart](quickstart.md#recover-the-report), `state` can be `failed` while `artifact_status` is `saved` and `cleanup_status` is `removed`. Retrieve the XML using the original run ID. Use the command ID to read logs.

Read the command result, artifact status and cleanup status independently. When the user authorized a disposable run, confirm removal. If the sandbox is quarantined, report the reason and potential loss before discarding any files.

## Integrate a client

Use the [Python SDK](sdk.md), [TypeScript SDK](typescript.md) or [HTTP reference](api.md). The controller protocol is v1. Feature detection must use the target controller's current response. A capability described here may be unavailable for your host or key.
