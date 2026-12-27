# HTTP API reference

The self-hosted controller serves versioned JSON endpoints under `/v1`. [Download the OpenAPI contract](../../docs/openapi.json) for the exact request and response schemas. Use the service origin supplied by your operator.

## Start from a working request

Follow the [complete HTTP example](http-walkthrough.md) to create an offline sandbox, guard a file upload and retrieve a report after cleanup. For an integration, keep the [data model reference](api-models.md), [error guide](errors.md) and [output cursor rules](event-streams.md) beside the relevant route.

## Authentication

Use HTTPS and a project-scoped bearer key. For a scoped tool session, send the matching `X-Boxmyagent-Session` and `X-Boxmyagent-Tool` headers where required. Never pass credentials through a sandbox command.

```python
from boxmyagent import Client

client = Client()
health = client.request("GET", "/health")
print(health.project, health.backends)
```

The [Python SDK](sdk.md) supplies the API prefix and reads the URL and key from its environment. Inspect the [backend inventory](api-admin.md) before selecting a runtime.

## Mutations and retries

Keep one `Idempotency-Key` for an operation that requires it. Retry the original URL, body and generation guard exactly. Do not reuse a key with changed parameters. When the server accepts `If-Match`, send the current generation in double quotes. A stale generation requires a fresh read and a new decision.

A 202 response confirms admission. Follow the returned operation, run or command until it reaches a terminal state. A lost response is not evidence that a job never ran. See [failure recovery](troubleshooting.md).

## Endpoint groups

- [Sandboxes](api-sandboxes.md) for create, start, fork, resume and delete.
- [Runs and commands](api-runs.md) for execution, logs, control and reports.
- [Files and snapshots](api-files.md) for transfers, sync plans and checkpoints.
- [Projects and access](api-admin.md) for capabilities, grants, credentials and network policy.
- [Agents and sessions](api-agents.md) for managed tasks and their event streams.

## Common responses

| HTTP | Meaning | Next action |
| --- | --- | --- |
| 401 | No accepted authentication | Check your configured origin and credential |
| 403 | Grant does not cover the requested action | Inspect the project and allowed scopes |
| 409 | Conflict or unavailable capability | Inspect the specific error and resource state |
| 412 | Precondition failed | Re-read the generation and review intent |
| 429 | Capacity or rate limit | Review usage and any Retry-After header |
| 503 | A required backend or service is unavailable | Check provider state before retrying |
