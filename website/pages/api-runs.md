# Runs and commands

Run a checkout or a command, follow output, and retrieve reports. A run ID and a command ID refer to different resources.

See [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).

## POST /v1/runs

Submit run.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Run](api-models.md#run)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `argv` | array of string | conditional | minimum items 1 |
| `shell` | string | conditional | — |
| `cwd` | string | optional | — |
| `env` | object | optional | map of string |
| `timeout` | integer | optional | minimum 1 · maximum 60 · default `60` |
| `sandbox_id` | string | optional | — |
| `name` | string | optional | — |
| `policy` | [Policy](api-models.md#policy) | optional | — |
| `policy_version` | integer | optional | — |
| `manifest` | array of [ManifestEntry](api-models.md#manifestentry) | optional | — |
| `image` | string | optional | — |
| `backend` | string | optional | — |
| `collect` | array of string | optional | — |
| `sync` | boolean | optional | default `true` |
| `keep` | boolean | optional | — |
| `exact` | boolean | optional | — |
| `delete` | boolean | optional | — |
| `disk_mb` | integer | optional | minimum 1 · Workspace ceiling in MiB for new sandboxes. |
| `gpu_count` | integer | optional | minimum 1 · Explicitly request this many exclusive compute devices on a new sandbox. Discovery and admission require a qualified GPU backend. Omit for CPU-only execution. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Job](api-models.md#job).

## GET /v1/runs/{rid}

Get run.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `rid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `X-Boxmyagent-Wait-Ms` | header | optional | Wait up to 200 ms for a terminal status. Completed jobs and uploads awaiting sync return immediately. A timeout returns the current state and leaves the job running. |

**HTTP 200** · Success `application/json`

Response fields in [Job](api-models.md#job).

## POST /v1/runs/{rid}/cancel

Cancel run.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `rid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Job](api-models.md#job).

## GET /v1/runs/{rid}/artifacts

List artifacts.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `rid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Artifact](api-models.md#artifact) | required | — |
| `artifact_status` | string | required | Collection result for the run. The list contains only unexpired artifacts. |

## GET /v1/runs/{rid}/artifacts/{aid}

Download artifact. Verify the SHA-256 hash before publishing the file.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `rid` | path | required | string |
| `aid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/octet-stream`

## GET /v1/sandboxes/{id}/commands

List commands.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `state` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Job](api-models.md#job) | required | — |

## POST /v1/sandboxes/{id}/commands

Exec command.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Command](api-models.md#command)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `argv` | array of string | conditional | minimum items 1 |
| `shell` | string | conditional | — |
| `cwd` | string | optional | — |
| `env` | object | optional | map of string |
| `timeout` | integer | optional | minimum 1 · maximum 60 · default `60` |
| `background` | boolean | optional | — |
| `wait` | boolean | optional | — |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Job](api-models.md#job).

## GET /v1/commands/{cid}

Get command.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `cid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `X-Boxmyagent-Wait-Ms` | header | optional | Wait up to 200 ms for a terminal status. Completed jobs and uploads awaiting sync return immediately. A timeout returns the current state and leaves the job running. |

**HTTP 200** · Success `application/json`

Response fields in [Job](api-models.md#job).

## GET /v1/commands/{cid}/output

Get output. Read retained output, gap notices and the final command event in sequence order. A follow stream ends after the final event.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `cid` | path | required | string |
| `after_seq` | query | optional | Exclusive lower bound. Resume with the last sequence number you processed. |
| `follow` | query | optional | Set to true to receive server-sent events instead of a JSON page. |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`, `text/event-stream`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Event](api-models.md#event) | required | — |
| `first_available_seq` | integer | required | minimum 1 · Earliest retained output sequence. An older cursor can receive a retention gap. |
| `next_seq` | integer | required | minimum 1 · One past the last published sequence, including any unknown tail and final event. |
| `state` | string | required | Current command state. |

## POST /v1/commands/{cid}/signal

Signal command.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `cid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `signal` | `interrupt`, `terminate`, `kill` | required | — |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Job](api-models.md#job).

## POST /v1/commands/{cid}/stdin

Write stdin. Ephemeral input. Never retry after a lost response.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `cid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `data` | string | optional | — |
| `close` | boolean | optional | — |

**HTTP 204** · No content

## GET /v1/sandboxes/{id}/terminal

Terminal.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 101** · WebSocket upgrade for binary terminal I/O.
