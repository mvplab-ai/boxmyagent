# Connect a model without giving it the controller key

A managed session lets a model propose work while the controller decides which actions can run. This guide follows one tool call, explains what information reaches the model endpoint and shows how to test the integration before sending it a real task.

## Choose where the agent runs

| Integration | Who calls the model? | Who submits a sandbox action? | Good first check |
| --- | --- | --- | --- |
| Application using the SDK | Your application, if it needs a model | The application uses its project credential | [Run one known command](first-python.md) |
| External assistant using MCP | The host application | The MCP process presents a session-bound key | [Inspect the allowed tools](mcp.md) |
| Managed session | The controller uses an operator-approved endpoint | The controller checks the session's principal and proposed action | [Follow a managed session](managed-agents.md) |

An inference provider is independent of the sandbox backend. For example, a controller can send a conversation to an approved model on its own loopback interface while a Linux guest has no outbound network access. A guest's offline policy does not prevent the controller from sending tool results to that endpoint.

## Follow a directory listing through the controller

Consider the task “List the names in the workspace root.” Grant only `sandbox_list_files` and submit it to a new managed session. The [managed session example](managed-agents.md) includes the model file, required scopes, Python client and teardown.

1. The operator supplies a model configuration. The registered agent references an allowed model and the directory tool. The user creates a session using the selected definition and version.
2. The controller records the next model task. The inference adapter translates the authorized conversation and granted tool definitions into one bounded request to the configured endpoint.
3. A response can contain plain text or a set of proposed tool calls. The adapter validates names, call IDs and argument shapes. An example argument for the directory tool is `{"path":"."}`.
4. The session engine checks whether the task still belongs to the same session and whether the caller can still use the tools. The first permitted sandbox action can trigger allocation. The guest initially has its own workspace. The controller does not implicitly attach the client's current directory.
5. The controller performs the authorized listing. The tool result returns to the conversation and can be seen by the model on the next turn. A filename can itself carry sensitive information.
6. Inspect the event history and session status. A natural-language claim that the directory was read is insufficient evidence. Check for the actual tool result. Terminate the session when finished and wait for its operation to complete.

A model can answer without requesting any tool. If the answer matters, compare it with the recorded tool result. If your workflow requires executing a specific action every time, issue that action directly with the [CLI](cli.md) or SDK.

## Decide what may cross each boundary

| Data | Where it belongs | Example mistake to prevent |
| --- | --- | --- |
| Sandbox service key | Client credential store or protected environment | Inserting it into the system prompt or checkout |
| Model service key | Controller environment, referenced by name from the model configuration | Copying the value into a tool argument or a transcript |
| User prompt and conversation history | Approved model endpoint and session state | Including raw incident logs with secrets or customer data |
| Tool arguments and results | Session history, runtime when applicable and subsequent model turns | Assuming a read-only tool cannot disclose the contents of a private file |
| Downloaded reports | A reviewed client destination outside the next upload | Sending a previous job's report as context for an unrelated task |

The optional sandbox egress gateway controls guest requests. It does not mediate model requests from the controller. Review the inference service's actual routing, data handling and access policy independently. A local proxy can still forward traffic elsewhere.

## Configure the endpoint

The operator chooses the complete endpoint and model list. The two supported configuration labels select wire formats. `openai` uses an endpoint ending in `/chat/completions`. `anthropic` uses one ending in `/messages`. Use `key_env` only if the approved endpoint needs a key. The operator file holds the variable name.

Use a literal loopback address for HTTP development. Other endpoints require HTTPS. A loopback address inside a VM selects that VM. Confirm that the intended service is reachable from the controller. The client rejects redirects, so configure the final URL. A working text-only conversation does not demonstrate tool-call compatibility.

Keep a catalog of allowed model names and the exact spelling returned by your service. When rotating an endpoint or modifying its configuration, finish or investigate outstanding sessions first. A changed provider binding can prevent an earlier session from continuing safely.

## Keep the limits distinct

| Boundary | Current limit | Operational consequence |
| --- | --- | --- |
| Inference request or response | 1 MiB each | Reduce history or tool output before another controlled attempt |
| Tool proposals in one response | Up to 8 | Split a task with many independent operations into explicit steps |
| Requested model output | 1 to 32,768 tokens per call, within available budget | Save room for the result and the next turn |
| Model call | At most 120 seconds and bounded by the active context | A timeout can leave the outcome of the request uncertain |
| Sandbox command | 1 to 60 seconds on the single-host service | A longer session does not extend a guest command |
| Default session | 12 steps, 32,768 tokens and 300 seconds | Idle time counts against the deadline |

If a model response is lost, the controller can account for the reserved output allowance even when no answer was returned. The adapter does not silently send the same conversation to a fallback service. A deadline, an invalid decision and a failed tool have different recovery paths.

## Check the integration without a hosted model

Run these from the core checkout. The first checks the adapter with loopback fixtures. The second requires the [local development setup](install.md) and runs the managed-agent exercise with a deterministic model fixture and a real disposable Linux workspace.

```sh
go test -race -count=1 ./internal/inference
make agent-demo
```

Look for a completed tool call, a second turn that consumes the result, a recoverable event cursor and confirmed cleanup. The fixture verifies the controller and client workflow. Qualify any separately configured model with synthetic data before admitting sensitive inputs.

## Investigate a session that stops making progress

- **No sandbox ID.** Check whether the model requested a tool and whether the agent registered any tools. A conversation can complete without a guest.
- **A tool proposal is refused.** Check both the agent's tool list and the project grant. Inspect the argument contract. Adding a tool name alone cannot grant a missing project scope.
- **The session is idle with an unresolved operation.** Read `awaiting_operation` and its matching event. Inspect the original effect and follow the selected [recovery policy](managed-agents.md). A fresh prompt cannot settle an unknown write.
- **Output looks incomplete.** Check for a truncation indicator and use the matching authorized command or artifact ID to inspect the original evidence.
- **A test model works but the operator endpoint fails.** Check the protocol label, exact URL suffix, allowed model ID, TLS trust and credential variable on the controller. Avoid logging request headers or full conversations.

For implementation changes, follow the wire format in `internal/inference`, the task and receipt checks in `internal/agent` and the service integration in `internal/server/managed.go`. Use the [source tour](code-tour.md) to select the matching test suite.
