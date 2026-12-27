# Files and snapshots

Transfer files, plan a sync and manage checkpoints. Guard writes with the observed sandbox generation.

See [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).

## GET /v1/sandboxes/{id}/files

Read file.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `path` | query | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/octet-stream`

## PUT /v1/sandboxes/{id}/files

Write file.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `path` | query | required | string |
| `expected_hash` | query | optional | string |
| `mode` | query | optional | integer |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/octet-stream`

string

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `size` | integer | optional | — |
| `hash` | string | optional | — |

## DELETE /v1/sandboxes/{id}/files

Delete file.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `path` | query | required | string |
| `recursive` | query | optional | boolean |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 204** · No content

## GET /v1/sandboxes/{id}/files/list

List files.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `path` | query | optional | string |
| `recursive` | query | optional | boolean |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of object | required | — |

## POST /v1/sandboxes/{id}/sync/plan

Sync plan.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Plan](api-models.md#plan)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `root` | string | optional | — |
| `client_id` | string | optional | — |
| `manifest` | array of [ManifestEntry](api-models.md#manifestentry) | required | — |
| `baseline_id` | string | optional | — |
| `delete` | boolean | optional | — |
| `exact` | boolean | optional | — |
| `run_id` | string | optional | — |

**HTTP 200** · Success `application/json`

Response fields in [Delta](api-models.md#delta).

## POST /v1/sandboxes/{id}/sync/apply

Sync apply.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Apply](api-models.md#apply)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `sync_id` | string | required | — |
| `baseline_id` | string | optional | — |
| `run_id` | string | optional | — |
| `files` | object | required | map of string |

**HTTP 200** · Success `application/json`

Response fields in [Delta](api-models.md#delta).

## POST /v1/sandboxes/{id}/sync/pull

Sync pull.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Pull](api-models.md#pull)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `root` | string | optional | — |
| `client_id` | string | optional | — |
| `manifest` | array of [ManifestEntry](api-models.md#manifestentry) | required | — |
| `paths` | array of string | optional | — |
| `baseline_id` | string | optional | — |
| `preview_id` | string | optional | — |

**HTTP 200** · Success `application/json`

Response fields in [Delta](api-models.md#delta).

## POST /v1/sandboxes/{id}/snapshots

Create snapshot.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | optional | — |
| `kind` | `files`, `memory`, `disk` | required | — |

**HTTP 202** · Accepted. Poll the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## GET /v1/snapshots

List snapshots.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `sandbox_id` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Snapshot](api-models.md#snapshot) | required | — |

## GET /v1/snapshots/{sid}

Get snapshot.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `sid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

Response fields in [Snapshot](api-models.md#snapshot).

## DELETE /v1/snapshots/{sid}

Delete snapshot.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `sid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**HTTP 204** · No content

## GET /v1/sandboxes/{id}/journal

Read journal.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `after_seq` | query | optional | Exclusive lower bound. Resume with the last sequence number you processed. |
| `key` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of object | required | — |
| `last_recovery` | object or null | required | Latest sandbox recovery record, or null before the first recovery. |

## POST /v1/sandboxes/{id}/journal

Append journal.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `key` | string | optional | — |
| `value` | value | required | — |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `seq` | integer | optional | — |

## GET /v1/sandboxes/{id}/cache

Cache stats.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of object | required | — |

## DELETE /v1/sandboxes/{id}/cache

Purge cache.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `name` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 204** · No content
