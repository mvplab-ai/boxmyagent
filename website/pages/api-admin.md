# Projects and access

Check available backends, inspect the project, and manage access, credentials and outbound policies.

See [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).

## PUT /v1/sandboxes/{id}/network

Set network.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Network](api-models.md#network)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `network` | `none`, `public`, `allowlist` | required | — |
| `allowed_hosts` | array of string | optional | — |
| `policy_version` | integer | optional | — |

**HTTP 200** · Success `application/json`

Response fields in [PolicyState](api-models.md#policystate).

## PUT /v1/sandboxes/{id}/http-exception

Set http exception. Public mode only. An empty list revokes. A nonempty list grants named GET and HEAD requests for ten minutes.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `http_hosts` | array of string | required | — |
| `policy_version` | integer | required | — |

**HTTP 200** · Success `application/json`

Response fields in [PolicyState](api-models.md#policystate).

## GET /v1/backends

List backends.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [Backend](api-models.md#backend) | required | — |

## GET /v1/health

Get health.

**HTTP 200** · Success `application/json`

Response fields in [Health](api-models.md#health).

## GET /v1/audit

List audit.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `since` | query | optional | string |
| `action` | query | optional | string |
| `target` | query | optional | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of object | required | — |

## GET /v1/keys

List keys.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [KeyMetadata](api-models.md#keymetadata) | required | — |

## POST /v1/keys

Issue key. The key is returned only once. An identical retry returns the ID. Revoke and reissue if lost.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [Key](api-models.md#key)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | required | — |
| `scopes` | array of string | required | — |
| `session_id` | string | optional | Optional session binding checked against X-Boxmyagent-Session for MCP grants. |
| `sandbox_ids` | array of string | optional | — |
| `tools` | array of string | optional | — |
| `expires_at` | string | optional | format date-time |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `key` | string | optional | — |

## DELETE /v1/keys/{kid}

Revoke key.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `kid` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**HTTP 204** · No content

## GET /v1/secrets

List secrets.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |

**HTTP 200** · Success `application/json`

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [SecretMetadata](api-models.md#secretmetadata) | required | — |

## PUT /v1/secrets/{name}

Put secret.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `name` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [Secret](api-models.md#secret)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `value` | string | required | write only |
| `allowed_hosts` | array of string | required | — |
| `allowed_headers` | array of string | required | — |

**HTTP 200** · Success `application/json`

Response fields in [SecretMetadata](api-models.md#secretmetadata).

## DELETE /v1/secrets/{name}

Delete secret.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `name` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**HTTP 204** · No content

## PUT /v1/sandboxes/{id}/grants/{name}

Grant secret.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `name` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**Request body** · `application/json` · [Grant](api-models.md#grant)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | optional | — |
| `host` | string | optional | — |
| `route` | string | required | — |
| `method` | string | required | — |
| `header` | string | required | — |
| `expires_at` | string | required | format date-time |
| `generation` | integer | optional | — |

**HTTP 200** · Success `application/json`

Response fields in [Grant](api-models.md#grant).

## DELETE /v1/sandboxes/{id}/grants/{name}

Revoke secret.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `name` | path | required | string |
| `X-Boxmyagent-Tool` | header | optional | Required by session keys on all routes except health. Must name an authorized tool matching this route. |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |
| `If-Match` | header | optional | Optional quoted generation guard. A stale guard returns 412. |

**HTTP 204** · No content
