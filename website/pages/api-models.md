# API data models

Read the fields used by the [HTTP endpoints](api.md). The tables come from the same [OpenAPI document](../../docs/openapi.json) as the route reference. Optional fields can still depend on the selected operation or runtime.

For checkout submissions compare [Run](api-models.md#run) with the returned [Job](api-models.md#job). For command output, inspect [Event](api-models.md#event) and the [streaming guide](event-streams.md). For errors, start with the [error reference](errors.md).

A dotted field belongs to a nested object. A default is shown only when declared in the contract. A required field can hold null when the type explicitly allows it.

## Error

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `error` | object | required | — |
| `error.code` | string | required in parent | — |
| `error.message` | string | required in parent | — |
| `error.request_id` | string | required in parent | — |

## Policy

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `network` | `none`, `public`, `allowlist` | optional | — |
| `allowed_hosts` | array of string | optional | — |
| `lifetime` | integer | optional | — |
| `idle_timeout` | integer | optional | — |

## Sandbox

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `name` | string | optional | — |
| `generation` | integer | required | — |
| `state` | string | required | — |
| `image` | string | optional | — |
| `backend` | string | optional | — |
| `isolation` | string | optional | — |
| `network` | `none`, `public`, `allowlist` | required | — |
| `policy_version` | integer | required | — |
| `allowed_hosts` | array of string | optional | — |
| `http_hosts` | array of string | optional | — |
| `http_expires_at` | string or null | optional | — |
| `expiry` | string or null | optional | — |
| `last_recovery` | object or null | optional | — |
| `capabilities` | object | optional | — |
| `checkpoint` | string | optional | — |
| `warnings` | array of string | optional | — |
| `usage` | object | optional | — |
| `gpu_count` | integer | optional | minimum 0 |

## Create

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

## Accepted

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | optional | — |
| `operation_id` | string | required | — |
| `generation` | integer | optional | — |
| `children` | array of object | optional | — |
| `state` | string | optional | — |

## Operation

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `state` | `queued`, `running`, `succeeded`, `failed` | required | — |
| `request_id` | string | optional | — |
| `sandbox_id` | string | optional | — |
| `generation` | integer | optional | — |
| `children` | array of [Sandbox](api-models.md#sandbox) | optional | — |
| `decision` | string | optional | — |
| `mode` | string | optional | — |
| `error` | object | optional | — |
| `session_id` | string | optional | — |

## ManifestEntry

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `path` | string | required | — |
| `type` | `file` | required | — |
| `hash` | string | required | pattern `^[0-9a-f]{64}$` |
| `size` | integer | required | — |
| `mode` | integer | required | — |
| `modified_at` | string | optional | format date-time |

## Command

Use argv or shell. Poll the returned command ID for completion.

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `argv` | array of string | conditional | minimum items 1 |
| `shell` | string | conditional | — |
| `cwd` | string | optional | — |
| `env` | object | optional | map of string |
| `timeout` | integer | optional | minimum 1 · maximum 60 · default `60` |
| `background` | boolean | optional | — |
| `wait` | boolean | optional | — |

Exactly one of these shapes must match, together with the fields above.

- requires `argv`
- requires `shell`

## Run

A temporary sandbox is created when no target is supplied. Supply manifest unless sync is false. For needs_sync commit a plan and apply with this run_id before upload_deadline.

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

Exactly one of these shapes must match, together with the fields above.

- requires `argv`
- requires `shell`

## Job

Verify unknown outcomes before any new attempt. Keep command and run IDs to follow the original action.

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `command_id` | string | optional | — |
| `run_id` | string | optional | — |
| `sandbox_id` | string | optional | — |
| `state` | string | required | — |
| `generation` | integer | required | — |
| `policy_version` | integer | optional | — |
| `dispatch_state` | `not_started`, `dispatched`, `uncertain` | required | — |
| `outcome` | string | required | — |
| `retry_safe` | boolean | required | — |
| `exit_code` | integer or null | optional | — |
| `signal` | string or null | optional | — |
| `artifact_status` | string | optional | — |
| `cleanup_status` | string | optional | — |
| `reason` | string | optional | — |
| `manifest_hash` | string | optional | — |
| `input_hash` | string | optional | — |
| `upload_deadline` | string | optional | format date-time |
| `first_available_seq` | integer | optional | minimum 1 · Earliest retained output sequence. An older cursor can receive a retention gap. |
| `next_seq` | integer | optional | minimum 1 · One past the last published sequence, including any unknown tail and final event. |
| `created_at` | string | optional | format date-time |
| `started_at` | string or null | optional | — |
| `finished_at` | string or null | optional | — |
| `error` | object | optional | — |
| `parent_command_id` | string | optional | Original command for a live fork child, when present. |

## Event

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `seq` | integer | required | minimum 1 |
| `type` | `output`, `gap`, `exit`, `interrupted`, `cancelled`, `timed_out`, `failed` | required | — |
| `stream` | `stdout`, `stderr` | conditional | — |
| `data` | string | conditional | — |
| `reason` | string | conditional | — |
| `from_seq` | integer | conditional | minimum 1 |
| `to_seq` | integer or null | conditional | minimum 1 · Inclusive last missing sequence. An unknown tail has no known endpoint and uses null. |

Exactly one of these shapes must match, together with the fields above.

- `type` takes `output` · requires `stream`, `data`
- `type` takes `gap` · `reason` takes `retention`, `index_unavailable`, `damaged`, `unknown_tail` · requires `reason`, `from_seq`, `to_seq` · Record the gap and resume from its seq. The final event follows an unknown tail.
- [Job](api-models.md#job) · `type` takes `exit`, `interrupted`, `cancelled`, `timed_out`, `failed` · requires `command_id`, `sandbox_id`, `exit_code`, `first_available_seq`, `next_seq` · The final event includes the command status. The type is exit for every observed process exit, including nonzero codes. Otherwise the type is the final state and exit_code is null.

## Artifact

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `path` | string | required | — |
| `bytes` | integer | required | — |
| `hash` | string | required | — |
| `expires_at` | string | required | format date-time |

## Snapshot

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `sandbox_id` | string | required | — |
| `generation` | integer | required | — |
| `name` | string | optional | — |
| `kind` | string | required | — |
| `created_at` | string | optional | format date-time |
| `size_bytes` | integer | optional | — |
| `manifest` | string | optional | — |
| `journal_through_seq` | integer | optional | — |
| `automatic` | boolean | optional | — |

## Plan

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `root` | string | optional | — |
| `client_id` | string | optional | — |
| `manifest` | array of [ManifestEntry](api-models.md#manifestentry) | required | — |
| `baseline_id` | string | optional | — |
| `delete` | boolean | optional | — |
| `exact` | boolean | optional | — |
| `run_id` | string | optional | — |

## Apply

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `sync_id` | string | required | — |
| `baseline_id` | string | optional | — |
| `run_id` | string | optional | — |
| `files` | object | required | map of string |

## Pull

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `root` | string | optional | — |
| `client_id` | string | optional | — |
| `manifest` | array of [ManifestEntry](api-models.md#manifestentry) | required | — |
| `paths` | array of string | optional | — |
| `baseline_id` | string | optional | — |
| `preview_id` | string | optional | — |

## Delta

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `sync_id` | string | optional | — |
| `baseline_id` | string | optional | — |
| `manifest_hash` | string | optional | — |
| `input_hash` | string | optional | — |
| `preview_id` | string | optional | — |
| `expires_at` | string | optional | format date-time |
| `conflicts` | array of string | optional | — |
| `preserved` | array of string | optional | — |
| `needed` | array of string | optional | — |
| `to_delete` | array of string | optional | — |
| `changes` | array of object | optional | — |
| `files` | object | optional | map of string |
| `written` | integer | optional | — |
| `deleted` | integer | optional | — |
| `bytes` | integer | optional | — |

## Network

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `network` | `none`, `public`, `allowlist` | required | — |
| `allowed_hosts` | array of string | optional | — |
| `policy_version` | integer | optional | — |

## PolicyState

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `network` | `none`, `public`, `allowlist` | optional | — |
| `policy_version` | integer | optional | — |
| `allowed_hosts` | array of string | optional | — |
| `http_hosts` | array of string | optional | — |
| `http_expires_at` | string or null | optional | — |

## Grant

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | optional | — |
| `host` | string | optional | — |
| `route` | string | required | — |
| `method` | string | required | — |
| `header` | string | required | — |
| `expires_at` | string | required | format date-time |
| `generation` | integer | optional | — |

## Secret

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `value` | string | required | write only |
| `allowed_hosts` | array of string | required | — |
| `allowed_headers` | array of string | required | — |

## SecretMetadata

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | optional | — |
| `allowed_hosts` | array of string | optional | — |
| `allowed_headers` | array of string | optional | — |

## Key

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | required | — |
| `scopes` | array of string | required | — |
| `session_id` | string | optional | Optional session binding checked against X-Boxmyagent-Session for MCP grants. |
| `sandbox_ids` | array of string | optional | — |
| `tools` | array of string | optional | — |
| `expires_at` | string | optional | format date-time |

## KeyMetadata

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | optional | — |
| `name` | string | optional | — |
| `scopes` | array of string | optional | — |
| `sandbox_ids` | array of string | optional | — |
| `tools` | array of string | optional | — |
| `expires_at` | string | optional | format date-time |
| `revoked` | boolean | optional | — |

## Health

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `ok` | boolean | optional | — |
| `protocol` | string | optional | — |
| `project` | string | optional | — |
| `principal_id` | string | optional | — |
| `scopes` | array of string | optional | — |
| `sandbox_ids` | array or null | optional | — |
| `tools` | array or null | optional | — |
| `expires_at` | string or null | optional | — |
| `backends` | array of [Backend](api-models.md#backend) | optional | — |
| `limits` | object | optional | — |
| `default_image` | string | optional | — |

## Backend

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | required | — |
| `available` | boolean | required | — |
| `isolation` | string | optional | — |
| `gpu` | boolean | optional | — |
| `gpu_count` | integer | optional | minimum 0 |
| `full_fork` | boolean | optional | — |
| `fork_modes` | array of string | optional | — |
| `snapshot_kinds` | array of string | optional | — |
| `egress` | boolean | optional | — |
| `process_suspend` | boolean | optional | — |
| `persistent_storage` | boolean | optional | — |
| `reason` | string | optional | — |

## AgentConfig

The controller resolves the configured provider and credentials. Sandbox tools use a lazily allocated, offline image.

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `name` | string | required | pattern `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$` |
| `provider` | `openai`, `anthropic` | required | — |
| `model` | string | required | — |
| `system` | string | optional | — |
| `tools` | array of `sandbox_run`, `sandbox_read_file`, `sandbox_write_file`, `sandbox_list_files` | optional | maximum items 4 · unique values |
| `sandbox` | object | optional | — |
| `sandbox.image` | string | optional | — |

## AgentVersion

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `version` | integer | required | minimum 1 |

## Agent

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `version` | integer | required | minimum 1 |
| `name` | string | optional | pattern `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$` |
| `provider` | `openai`, `anthropic` | optional | — |
| `model` | string | optional | — |
| `system` | string | optional | — |
| `tools` | array or null | optional | maximum items 4 · unique values |
| `sandbox` | object | optional | — |
| `sandbox.image` | string | optional | — |

## SessionLimits

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `max_steps` | integer | optional | minimum 1 · maximum 64 · default `12` |
| `timeout_s` | integer | optional | minimum 1 · maximum 3600 · default `300` |
| `max_tokens` | integer | optional | minimum 1 · maximum 1048576 · default `32768` |

## SessionCreate

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `agent_id` | string | required | — |
| `version` | integer | optional | minimum 1 |
| `message` | string | required | minimum length 1 · A nonblank message, up to 16,384 UTF-8 bytes. |
| `recovery_policy` | `verify_first`, `require_approval`, `model_decides` | optional | default `"verify_first"` |
| `limits` | [SessionLimits](api-models.md#sessionlimits) | optional | — |

## Session

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `id` | string | required | — |
| `session_id` | string | optional | — |
| `agent_id` | string | required | — |
| `version` | integer | required | minimum 1 |
| `state` | `running`, `idle`, `rescheduling`, `terminated` | required | — |
| `status` | `running`, `idle`, `rescheduling`, `terminated` | optional | — |
| `recovery_policy` | `verify_first`, `require_approval`, `model_decides` | required | default `"verify_first"` |
| `sandbox_id` | string or null | optional | — |
| `limits` | [SessionLimits](api-models.md#sessionlimits) | required | — |
| `usage` | object | required | — |
| `usage.steps` | integer | optional | minimum 0 |
| `usage.tokens` | integer | optional | minimum 0 |
| `next_seq` | integer | required | minimum 1 |
| `owner_epoch` | integer | optional | minimum 0 |
| `generation` | integer | optional | minimum 0 |
| `deadline` | string | optional | format date-time |
| `awaiting_operation` | string | optional | — |

## SessionResolution

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `original_operation_id` | string | optional | Original unknown operation from the resolution_required event. Required when several unresolved operations exist. |
| `operation_id` | string | required | — |
| `decision` | `present`, `absent`, `approve`, `deny` | required | — |
| `evidence` | string | required | minimum length 1 · Nonblank evidence up to 2,048 UTF-8 bytes. |

## SessionInput

Exactly one of these shapes must match, together with the fields above.

- `message` takes string · requires `message`
- `interrupt` takes `true` · requires `interrupt`
- `resolution` takes [SessionResolution](api-models.md#sessionresolution) · requires `resolution`

## SessionEvent

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `seq` | integer | required | minimum 1 |
| `type` | string | required | — |
| `at` | string | required | format date-time |
| `data` | object | required | Event-specific fields, including message for assistant events and operation_id, output and outcome for tool results. |

## SessionPage

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `items` | array of [SessionEvent](api-models.md#sessionevent) | required | — |
| `next_seq` | integer | required | minimum 1 · One past the latest session event. Resume with the last processed event's seq. |
| `state` | `running`, `idle`, `rescheduling`, `terminated` | required | — |

## SessionReceipt

| Field | Type or values | Presence | Constraints and notes |
| --- | --- | --- | --- |
| `seq` | integer | required | minimum 1 |
| `state` | `running`, `idle`, `rescheduling`, `terminated` | optional | — |
