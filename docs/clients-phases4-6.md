# Agent sessions, GPU requests and Kubernetes clients

All clients use the same `/v1` service URL and project key. See [the client setup](../sdk/README.md) and [the API contract](openapi.json). No cloud account or payment setup is required. Use disposable, trusted workloads on the development provider.

## Managed sessions

The operator must enable an inference adapter on the controller and allow the chosen model. The provider name selects a protocol. For example, an operator running Ollama on the same machine as the controller can point the `openai` adapter at its local chat endpoint. Keep the operator configuration private (0600) and outside the checkout. The following example assumes the model is already installed and approved.

```json
{"openai":{"endpoint":"http://127.0.0.1:11434/v1/chat/completions","models":["qwen3.5:9b"]}}
```

Use `--models /private/path/models.json` with the controller. The endpoint is relative to the controller's network environment. When the controller runs inside a Linux VM, its loopback address is inside that VM. An Anthropic-compatible local endpoint uses the `anthropic` protocol and a URL ending in `/messages`. Keep any inference credentials with the operator.

Tool access is explicit. The available names are `sandbox_read_file`, `sandbox_list_files`, `sandbox_write_file` and `sandbox_run`. The last one authorizes arbitrary commands in the session's sandbox. Use a read-only tool list where possible. A new sandbox is allocated on the first sandbox action. The session has no automatic access to a developer's checkout.

When a session can use sandbox tools, the controller resolves the approved image and backend at session creation. Allocation remains lazy. If a restart changes that image alias or backend before allocation, the session stops. Review the configuration and start a new session. Older sessions without a stored image binding also stop before new tool dispatch. Sessions without tools require no sandbox.

### CLI

These commands register an agent, start a session and resume the event log. Copy the returned IDs into the shell variables. Give each new mutation a new request key. A request with the same key and identical body retrieves the earlier result.

```sh
boxmyagent doctor
boxmyagent agents create <<'JSON'
{"name":"inspect","provider":"openai","model":"qwen3.5:9b","system":"List workspace files once and summarize the result.","tools":["sandbox_list_files"]}
JSON
agent=agent_ID
boxmyagent agents get "$agent" --version 1
boxmyagent sessions create <<JSON
{"agent_id":"$agent","version":1,"message":"List the workspace.","limits":{"max_steps":6,"timeout_s":120,"max_tokens":32768}}
JSON
session=ses_ID
boxmyagent sessions get "$session"
boxmyagent sessions events "$session" --follow
```

Save the last displayed `seq`. Resume with `boxmyagent sessions events "$session" --after-seq 3 --follow`, replacing 3 with that cursor. Follow ends at idle or terminated. Use `--json` to collect one bounded response. The default follow mode prints each event as a separate JSON line. REST clients can use `GET /v1/sessions/{id}/events?follow=true&after_seq=3` for server-sent events.

```sh
printf '%s\n' '{"message":"Which files did you observe?"}' | boxmyagent sessions send "$session"
boxmyagent sessions interrupt "$session"
boxmyagent sessions terminate "$session"
boxmyagent status op_ID
```

Interrupt requests cancellation. Always inspect the committed result before repeating anything. Termination returns the cleanup operation. Check that operation for successful removal.

### Recovery

Managed actions use private receipts tied to the original session, principal, operation and request digest. A normal API request cannot satisfy a managed action's retry, even when both use the same request key. On restart, a missing, expired or mismatched receipt leaves the outcome uncertain. This also applies to outstanding actions from older installations without a saved request digest. Review their effects before issuing new work.

If the controller loses contact with an in-flight model request, the session counts the reserved output allowance against its token limit. This is a conservative estimate when actual usage is unavailable. The controller preserves reported usage when a reply arrives during an interruption and discards any proposed tools from that reply. A request rejected before dispatch consumes no token allowance.

Use `verify_first` by default. A tool with an uncertain outcome has `retry_safe=false`. Inspect the original effect before authorizing another operation. An event of type `resolution_required` identifies a pending action. Use its `data.operation_id`, the one shown as `awaiting_operation` in session status. Do not substitute a command ID or an earlier operation ID. Include the event's original_operation_id alongside operation_id if there is more than one unresolved effect. Verify each outstanding effect separately.

- Under `verify_first`, `present` records evidence that the effect exists and skips repetition. Use `absent` only with evidence that authorizes the pending action.
- Under `require_approval`, `approve` authorizes that exact pending operation.
- `deny` refuses a pending operation. Under `model_decides`, the model may propose a distinct action subject to the original tool grant.

Example for a verified existing effect, after reviewing the actual file and operation ID:

```sh
boxmyagent sessions send "$session" <<'JSON'
{"resolution":{"operation_id":"effect_ID","decision":"present","evidence":"I verified the expected file hash."}}
JSON
```

The session retains the original outcome. A previous decision cannot authorize a different pending operation. The default limits are 12 steps, 32,768 tokens and 300 seconds. Each session pins one immutable agent version.

### Python

```python
from boxmyagent import Client

client = Client()
agent = client.agents.create("inspect", provider="openai", model="qwen3.5:9b",
                             system="List files once.", tools=["sandbox_list_files"])
session = client.sessions.create(agent.id, "List the workspace.", version=agent.version)
print(session.id)
for event in session.follow(after_seq=0):
    print(event.seq, event.type)
print(session.wait(timeout=30).state)
cleanup = session.terminate()
print(cleanup.wait(timeout=30).state)
```

Use `client.sessions.get(session_id)` to reconnect. Session handles support `status()`, `events(after_seq)`, `send(message)`, `interrupt()`, and `resolve(operation_id, decision, evidence)`. Pass `request_key=` on mutations to set a stable request identifier.

### TypeScript

```ts
import { Client } from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const agent = await client.agents.create({
  name: 'inspect', provider: 'openai', model: 'qwen3.5:9b',
  system: 'List files once.', tools: ['sandbox_list_files'],
});
const session = await client.sessions.create({
  agent_id: agent.id, version: agent.version, message: 'List the workspace.',
});
console.log(session.id);
for await (const event of session.follow(0)) console.log(event.seq, event.type);
console.log((await session.wait(30_000)).state);
const cleanup = await session.terminate();
console.log((await cleanup.wait(30_000)).state);
```

Use `client.sessions.get(sessionId)` to reconnect. Handles support the same methods as Python. A request key is the optional final argument on mutations. Wait times use milliseconds in TypeScript and seconds in Python.

## Optional GPU and Kubernetes execution

Use `boxmyagent backends` and `boxmyagent doctor` to see available capabilities. GPU allocation needs explicit permission, a qualified Docker + gVisor host, a reviewed image and offline networking. A host without those prerequisites rejects the request. Use matching client and server releases. GPU allocation is requested only when creating a new sandbox.

```sh
boxmyagent create --name compute --gpu-count 1
boxmyagent run --gpu-count 1 -- python3 train.py
```

For a fresh checkout use Python `client.runs.submit(source=".", argv=["python3", "train.py"], gpu_count=1)` or TypeScript `client.runs.submit({source: ".", argv: ["python3", "train.py"], gpu_count: 1})`. The GPU flag is also available on `warmup`. The CLI rejects GPU settings in repository configuration and rejects allocation changes on an existing target. The host selects the device. Files-only forks do not copy GPU memory.

For an operator-qualified Kubernetes backend, continue using the existing `warmup`, `run`, `watch`, `pull` and `fork --mode files` commands. The client needs neither a kubeconfig nor Kubernetes access. A reported unavailable backend requires operator qualification. Do not interpret successful local namespace tests as a Kubernetes or GPU qualification.

## Verification

Run `go test -race ./internal/cli`, `python3 -B -m unittest discover -s sdk/python` and `node --test sdk/typescript/*.test.ts` from the module root. For live managed-session integration use a disposable loopback controller with the designated `fixture` model stub. Run `python3 -B sdk/python/session_smoke.py` and `node sdk/typescript/session_smoke.ts`. Both request one sandbox command, check its recorded output and the model's acknowledgment, then verify cleanup.
