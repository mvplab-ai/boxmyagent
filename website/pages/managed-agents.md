# Managed agents

Register a model and a set of tools as an agent. Start a session to give it a task, follow its decisions, and terminate the session to release its workspace. The controller keeps the conversation and tool results across client disconnects.

## Try the session loop

With the [local development prerequisites](quickstart.md) in place, run this from the repository root.

```sh
make agent-demo
```

This uses a deterministic model fixture and a real Linux sandbox. It checks that a tool executes, the model receives its result, and the workspace is removed. If you already run Ollama locally with `qwen3.5:9b` installed, use `make agent-ollama` to repeat the CLI exercise with that model. The test does not download the model.

![A session sends a turn to its configured model. The controller checks any proposed tool and runs it in the sandbox. A recorded result returns to the next model turn. An uncertain effect takes a separate review path before work continues.](figures/session-loop.svg)
The controller records tool effects across turns. Inspect awaiting_operation whenever an idle session needs a recovery decision.

## Allow a model on the controller

For a persistent installation, the operator chooses the inference endpoint and allowed model names. This example assumes a local service on the controller host that supports tool calls through the Chat Completions protocol.

```json
{
  "openai": {
    "endpoint": "http://127.0.0.1:11434/v1/chat/completions",
    "models": ["qwen3.5:9b"]
  }
}
```

Save the JSON as a private regular file owned by the service account, with mode `0600`, outside the checkout and guest mounts. Add `--models /absolute/private/path/models.json` to the existing `boxmyagentd serve` command when starting the controller. Keep its original data, master key, backend and TLS settings.

- The provider name selects the protocol. Use `openai` for endpoints ending in `/chat/completions` or `anthropic` for endpoints ending in `/messages`.
- HTTP requires a literal loopback IP. In a VM, `127.0.0.1` points to the VM. Other destinations require HTTPS.
- If the endpoint requires a credential, add `key_env` with the name of a controller environment variable. Keep its value out of prompts, agent definitions, guest files and logs.
- The endpoint receives conversation content and tool results. Verify where it forwards requests before letting it process private data.

## Choose the smallest tool grant

For a non-admin project key, managed sessions require `agents` and `read`. Sessions with tools also require `create`, `destroy` and `export`. Include the following scopes for each chosen tool. Use a regular project key for managed sessions. A [scoped MCP grant](mcp.md) serves a separate purpose.

| Tool | Additional scope | What the agent can do |
| --- | --- | --- |
| `sandbox_list_files` | `files` | List a directory, including `.` for the workspace root |
| `sandbox_read_file` | `files` | Read a workspace file |
| `sandbox_write_file` | `files`, `upload` | Write text to a relative path |
| `sandbox_run` | `exec` | Run an argument vector, including programs that can modify files |

An empty tool list supports a conversation without allocating a sandbox. For a tool-enabled session the controller resolves the image and backend at creation and allocates the sandbox on the first sandbox action. It starts with its own workspace. A developer's local checkout is never uploaded automatically. If the approved image or backend changes before allocation, review the new target and start a new session.

## Register an agent and complete one task

Set up the [Python SDK](sdk.md) and project environment. This example gives the model only the directory listing tool. It records the session ID immediately, shows each event type and confirms cleanup. Run it against the controller configured above.

```python
from boxmyagent import Client

client = Client()
agent = client.agents.create(
    "inspect",
    provider="openai",
    model="qwen3.5:9b",
    system="List the workspace once, then summarize only the entries you observed.",
    tools=["sandbox_list_files"],
)
print("Agent", agent.id, "version", agent.version)
session = client.sessions.create(
    agent.id,
    "List the files in the workspace root.",
    version=agent.version,
    limits={"max_steps": 6, "max_tokens": 32768, "timeout_s": 180},
    recovery_policy="verify_first",
)
print("Session ID", session.id, flush=True)
try:
    for event in session.follow(after_seq=0):
        print(event.seq, event.type)
        if event.type == "assistant":
            print(event.data.get("message", ""))
    status = session.status()
    print(status.state, status.usage, status.sandbox_id)
finally:
    operation = session.terminate()
    print("Cleanup ID", operation.id, flush=True)
    if operation.wait(timeout=60).state != "succeeded":
        raise RuntimeError("Inspect the cleanup operation")
```

Each registration currently creates a fresh ID at version `1`. Save the returned ID and version together. Use `client.agents.get(agent.id, agent.version)` to inspect that definition. Register another agent to change its instructions, model or tools. Existing sessions retain their original definition.

The model decides whether to call a granted tool. Inspect `sandbox_allocated` and `tool_result` events to confirm what actually ran. A session that never used a tool may have an empty `sandbox_id`.

## Resume an open session

For an interactive session, defer termination until you have finished all turns. The example above terminates its session automatically. For a session still open, resume with `client.sessions.get(session_id)` or use the [CLI](cli.md). Replace the ID and cursor below with your own.

```sh
session=ses_ID
boxmyagent sessions get "$session"
boxmyagent sessions events "$session" --after-seq 3 --follow
```

Save the last processed event's `seq`. Following ends at `idle` or `terminated`. An idle session can be waiting for a recovery decision, so check `awaiting_operation` before sending another message. When ready for a new turn, use `session.send("Summarize what you found.")`. Use `session.interrupt()` to request cancellation of the current work. Use `session.terminate()` and wait for its operation when finished.

## Set limits and resolve uncertain actions

The default session limits are 12 steps, 32,768 tokens and 300 seconds. The deadline applies to the whole session, including idle time. If the controller loses a model reply, it counts the reserved output allowance against the token limit. A wait timeout on your client does not reset the session.

When an earlier tool effect is uncertain, a later write or command may require a decision. Inspect the `resolution_required` event, its expiry and the original effect. Use the pending `data.operation_id` that matches `awaiting_operation`. Keep `data.original_operation_id` too, especially when several effects are unresolved.

| Policy | Response to uncertainty |
| --- | --- |
| `verify_first` | The default. Verify the effect. Choose `present` to skip repetition or `absent` to permit the pending action. |
| `require_approval` | Use `approve` only for the exact pending action you reviewed. |
| `model_decides` | A model can propose a follow-up with a rationale within the original grant. Review this choice carefully for commands with side effects. |

Use `deny` to refuse a pending action. For example, `session.resolve(pending_id, "deny", "Could not verify the earlier write", original_operation_id=original_id)` records the decision without repeating the write. Keep credentials and sensitive content out of the evidence. A lost reply alone cannot establish that an action failed.

Check [troubleshooting](troubleshooting.md) for recovery and [security](security.md) for the boundaries of self-hosted execution.
