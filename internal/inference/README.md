# Self-hosted inference adapters

The session controller supplies the model name, messages, tool grants and generation limits. This package translates one turn into one request. Only the operator configures the endpoint, exact model list and credential variable. A tool call is an untrusted proposal. The controller must still check the caller, workspace, generation and recovery policy before issuing an operation.

## Local model

With Ollama already running on the controller host and the named model installed locally, place this JSON in a private operator file with mode 0600 outside the checkout and guest mounts.

```json
{
  "openai": {
    "endpoint": "http://127.0.0.1:11434/v1/chat/completions",
    "models": ["qwen3.5:9b"]
  }
}
```

The provider name selects a wire format. This example uses the [Ollama compatibility endpoint](https://docs.ollama.com/api/openai-compatibility). No API key or account is required. From a separate Linux VM, 127.0.0.1 points to the VM. Run the model on that host or use a private loopback tunnel on the controller side. Do not expose the model listener to guests. Verify the target model is local and disable outbound traffic at the host if required. The adapter rejects explicit cloud tags, but cannot detect remote forwarding behind an arbitrary endpoint.

For a self-hosted [Chat Completions compatible server](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create), use the complete URL ending in `/chat/completions`. Loopback requests ask for `reasoning_effort=none` and temperature zero. For a self-hosted [Messages compatible server](https://platform.claude.com/docs/en/api/messages/create), select `anthropic` and a URL ending in `/messages`. The client requests version 2023-06-01 and groups each assistant turn's [tool results](https://platform.claude.com/docs/en/agents-and-tools/tool-use/handle-tool-calls) into one user message. If the endpoint requires authentication, set `key_env` in the operator file to the **name** of a controller environment variable. Keep its value outside prompts, logs and workspaces.

## Bounds and failure handling

- HTTP is limited to literal loopback IPs. Other endpoints require verified HTTPS. No ambient proxy, redirects, streaming, transport retries, or fallback to a different server.
- One call has a 120-second ceiling, bounded by the session's context and deadline. Serialized requests and responses are limited to 1 MiB each. The caller supplies an output limit from 1 to 32,768 tokens. At most 1,024 history messages and eight tool proposals per turn are accepted.
- Only text and validated function calls enter the transcript. Provider-specific thinking fields are discarded. Inline thinking tags, repeated JSON keys, unknown tool names, ungranted calls, unknown argument fields, duplicate IDs within a decision, unsafe relative paths, NUL arguments and incomplete result groups are rejected.
- `sandbox_run` takes an argv array with 1 to 256 strings. `sandbox_read_file` and `sandbox_list_files` take a relative path. Use `.` for a root listing. `sandbox_write_file` takes a relative path and up to 64 KiB of text. The workspace layer enforces its additional filesystem policy.
- A lost response can mean the server received the request. The adapter returns a generic error and never sends it again. Do not put sensitive data into model input. A model endpoint can see the submitted conversation and obtained tool results.

## Tests

Run these from the module root. The first command uses only temporary loopback fixtures and synthetic credentials. The optional final command invokes the named model already installed on this machine. It issues no sandbox command and supplies a synthetic file result.

```sh
go test -race -count=3 -cover ./internal/inference
go vet ./internal/inference
BOXMYAGENT_TEST_OLLAMA=qwen3.5:9b go test -count=1 -v -run '^TestLocalOllama$' ./internal/inference
```

On the development Mac, Ollama 0.40.23 and qwen3.5:9b (model ID prefix d63f830f28d5) completed two independent two-turn checks in 8.17 seconds and 0.61 seconds. Each reported 690 input and 36 output tokens. The model requested `proof.txt` and returned the marker it received. The Messages protocol was tested against a local fixture. No external inference service was contacted.
