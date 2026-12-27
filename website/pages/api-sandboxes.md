# Sandbox lifecycle

Create, inspect, stop, resume, fork and retire a sandbox. Use the operation ID to follow asynchronous changes.

See [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).

## GET /v1/sandboxes

List sandboxes.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `name` | query | optional | string |
| `state` | query | optional | string |
| `limit` | query | optional | integer |
| `cursor` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Sandbox](api-models.md#sandbox) | required | — |
| `next_cursor` | string | required | Pass this value as cursor to request the next page. An empty string marks the end. |

## POST /v1/sandboxes

Create sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [Create](api-models.md#create)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | optional | — |
| `image` | string | optional | — |
| `backend` | string | optional | — |
| `cpu` | integer | optional | — |
| `memory_mb` | integer | optional | — |
| `disk_mb` | integer | optional | — |
| `snapshot_id` | string | optional | — |
| `policy` | [Policy](api-models.md#policy) | optional | — |
| `gpu_count` | integer | optional | minimum 1 · Explicitly request this many exclusive compute devices on a new sandbox. Discovery and admission require a qualified GPU backend. Omit for CPU-only execution. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## GET /v1/sandboxes/{id}

Get sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/json`

Response fields in [Sandbox](api-models.md#sandbox).

## DELETE /v1/sandboxes/{id}

Destroy sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/start

Start sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/stop

Stop sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/suspend

Suspend sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/resume

Resume sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/reset

Reset sandbox.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `snapshot_id` | string | optional | — |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## POST /v1/sandboxes/{id}/fork

Fork sandbox. Children start offline. Full forks require an opted-in Firecracker host, an active command and 1 to 4 children. Poll the operation until all releases are confirmed. A committed operation with a missing release acknowledgement must never be replayed. Unsupported modes return 409.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `mode` | `files`, `full` | required | — |
| `count` | integer | required | — |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## GET /v1/operations/{id}

Get operation.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

Response fields in [Operation](api-models.md#operation).
