# Agents and sessions

Manage agent definitions and follow session events. Keep the session ID across retries.

See [authentication and retries](api.md) and the [full schema](../../docs/openapi.json).

## POST /v1/agents

Create agent.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [AgentConfig](api-models.md#agentconfig)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | required | pattern `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$` |
| `provider` | `openai`, `anthropic` | required | — |
| `model` | string | required | — |
| `system` | string | optional | — |
| `tools` | array of `sandbox_run`, `sandbox_read_file`, `sandbox_write_file`, `sandbox_list_files` | optional | maximum items 4 · unique values |
| `sandbox` | object | optional | — |
| `sandbox.image` | string | optional | — |

**HTTP 201** · Success `application/json`

Response fields in [AgentVersion](api-models.md#agentversion).

## GET /v1/agents/{aid}

Get agent.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `aid` | path | required | string |
| `version` | query | optional | integer |

**HTTP 200** · Success `application/json`

Response fields in [Agent](api-models.md#agent).

## POST /v1/sessions

Create session.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [SessionCreate](api-models.md#sessioncreate)

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `agent_id` | string | required | — |
| `version` | integer | optional | minimum 1 |
| `message` | string | required | minimum length 1 · A nonblank message, up to 16,384 UTF-8 bytes. |
| `recovery_policy` | `verify_first`, `require_approval`, `model_decides` | optional | default `"verify_first"` |
| `limits` | [SessionLimits](api-models.md#sessionlimits) | optional | — |

**HTTP 202** · Accepted. Follow the returned resource ID. `application/json`

Response fields in [Session](api-models.md#session).

## GET /v1/sessions/{id}

Get session.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |

**HTTP 200** · Success `application/json`

Response fields in [Session](api-models.md#session).

## DELETE /v1/sessions/{id}

Terminate session.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**HTTP 202** · Accepted. Follow the returned resource ID. `application/json`

Response fields in [Accepted](api-models.md#accepted).

## GET /v1/sessions/{id}/events

List session events. Read the session event log. A follow stream ends when the session becomes idle or terminates.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `after_seq` | query | optional | Exclusive lower bound. Resume with the last sequence number you processed. |
| `follow` | query | optional | Set to true to receive server-sent events instead of a JSON page. |

**HTTP 200** · Success `application/json`, `text/event-stream`

Response fields in [SessionPage](api-models.md#sessionpage).

## POST /v1/sessions/{id}/events

Append session event.

| Parameter | In | Use | Details |
| --- | --- | --- | --- |
| `id` | path | required | string |
| `Idempotency-Key` | header | required | Repeat exactly with the same body, URL and generation guard. Changed requests return 409. Expired keys return 410. |

**Request body** · `application/json` · [SessionInput](api-models.md#sessioninput)

[SessionInput](api-models.md#sessioninput)

**HTTP 200** · Success `application/json`

Response fields in [SessionReceipt](api-models.md#sessionreceipt).
