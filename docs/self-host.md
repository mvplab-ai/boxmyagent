# Self-hosting on one Linux host

Use an unprivileged service account, an encrypted private data volume and a separate master key. The controller is the only writer. Keep its data directory, master key, TLS key, build credentials and container daemon socket outside all guest mounts. Restrict access to trusted clients. The development provider shares the kernel and has no per-process cgroup or disk quota enforcement. Do not use it for untrusted tenants.

## Install and start

Install Go 1.26.12+ with CGO and a C toolchain. Use the [provider guide](../images/README.md) to verify the host. This example assumes a merged `/usr`, Python 3, util-linux, bubblewrap, enabled unprivileged namespaces and adequate disk space. Run from the module root. Keep the directory outside the source checkout.

```sh
set -eu
umask 077
go mod download
go mod verify
make all
export PATH="$PWD/bin:$PATH"
home="$HOME/.local/share/boxmyagent"
mkdir -p "$home"
chmod 700 "$home"
boxmyagentd init --data "$home/data" --master-key "$home/master" \
  --project dev > "$home/dev.key"
boxmyagentd serve --data "$home/data" --master-key "$home/master" \
  --backend local --dev --listen 127.0.0.1:8787
```

Run init once for each project while the server is offline. Repeating it issues another administrator key. Protect and escrow the original 32-byte master file independently. Never replace that file during an upgrade. The data directory must have mode 0700. The controller uses an exclusive directory lock and SQLite WAL with FULL synchronization. Use a local filesystem with working locks and atomic rename.

From another shell on that same machine, run the fixture. The smoke script uses its own clean client home. The test code handles the expected nonzero result.

```sh
export PATH="$PWD/bin:$PATH"
export BOXMYAGENT_URL=http://127.0.0.1:8787
export BOXMYAGENT_API_KEY="$(cat "$HOME/.local/share/boxmyagent/dev.key")"
boxmyagent doctor
sh examples/smoke.sh
python3 -B sdk/smoke.py
```

For a separate Mac client, use TLS or a loopback-only SSH forward. Install the Mac build of `bin/boxmyagent` on the client. The CLI accepts an API key from a secret manager or its interactive OS credential-store login. Never forward operator variables into jobs. See [client usage and task grants](../sdk/README.md).

### Qualified container host

The following configuration is conditional on independent host acceptance. First review and pin the image, provision quotas under `data/boxes`, verify runtime identity, descriptor isolation, fencing and the test suite, then supply an operator-owned image alias map. The map is a JSON object with alias keys and local SHA-256 image IDs or immutable repository digests. The server accepts only aliases in that map. Use a dedicated filesystem with enough space for the control reserve and checkpoints. Follow [container qualification](../images/README.md) before use.

```sh
boxmyagentd serve --data "$home/data" --master-key "$home/master" \
  --listen 127.0.0.1:8787 --tls-cert "$home/server.crt" --tls-key "$home/server.key" \
  --backend gvisor --images "$home/approved-images.json" --image python-tests \
  --cpu 4 --memory-mb 8192 --disk-mb 10240 --max-boxes 1 --reserve-mb 2048
```

Use a certificate matching the client host. TLS is mandatory outside explicit loopback development. Never disable verification. Plain Docker requires both `--backend docker` and `--dev`. Unavailable providers fail closed.

### Offline microVM host

Follow the [Firecracker service guide](../proof/firecracker/README.md) to build the guest, pin one root image, and start the independent supervisor on a disposable Linux x86-64 KVM host. The controller requires `--backend firecracker --dev --firecracker-socket PATH` and a loopback listener. Use trusted workloads only. Resume boots a new VM from a verified workspace. An interrupted export can quarantine the workspace. Confirm the original command outcome before deleting it. Egress and GPU allocation stay disabled. To qualify live process cloning, follow the [live fork checks](../proof/firecracker/README.md#live-process-forks) on a dedicated host.

### Egress and credentials

The default is offline. Leave `--verified-egress` absent on this Mac and its VM. Enable it only after the exact container host, firewall, quota, guest socket and CA path pass the checks. The development namespace backend always refuses it. [TLS inspection](../internal/gateway/README.md) allows the proxy to read guest HTTPS traffic. Pinned clients may fail. Public access can send source code outside the sandbox. Block host and infrastructure addresses independently at the host firewall.

Only public mode can receive a separate, version-checked HTTP exception. It expires after at most ten minutes. A network change clears it. A grant permits an exact HTTPS host, method, path and header only under allowlist policy. Set the credential through `boxmyagent secrets put NAME` with a JSON object on stdin supplied by a trusted secret manager. Use a short-lived value. Apply a grant with `boxmyagent grants put BOX NAME`. Send the entire placeholder as the permitted header value, for example `{{boxmyagent:pkg}}`. Never type a real secret in a command line. Rotation or deletion removes existing grants. A destination can still reflect sensitive content.

## Permissions, operations and retention

- The local operator creates projects. Admin keys manage other keys, audit, secrets and grants. Issue narrower keys through `POST /v1/keys`. An exact retry returns only its ID. If the response is lost, revoke the original key and use a new request key.
- Use read, exec, create, files, upload, export, journal, stop, destroy, fork, snapshot, terminal, network, http and secrets scopes according to need. Snapshot and fork also require export. Explicit task scopes cover ancestry. Set `sandbox_ids`, `tools`, a future RFC3339 `expires_at` and a trusted `session_id` for MCP. The adapter supplies the matching session and allowed tool name. One credential per session limits exposure.
- Use the same idempotency key for the same mutation for 24 hours. An expired marker returns 410. Changed input returns 409. Supply a quoted generation in If-Match where appropriate. A pending record with an unknown outcome requires inspection. Never resubmit an uncertain command automatically. Stdin is ephemeral. The host timeout is 60 seconds maximum.
- The controller holds an exclusive claim through input commit, execution and report collection. Uploads expire after ten minutes. Default idle suspend is five minutes. A verified planned wake retains its generation. Stop, reset and recovery have different semantics. After a replacement, re-read status and replan before writing. A files fork makes fresh offline workspaces and never copies live processes.
- Reports are retained for 24 hours. Output is limited to 10 MiB or 4,096 segments per command. Clients should handle gaps, including an unknown tail. Audit, metadata, retry markers, retained output, explicit snapshots and backups have no automatic age cutoff. Automatic checkpoints keep up to three per active generation during maintenance. Review older generations, backups, caches and destroyed sandboxes for retention needs. Do not edit SQLite or live volumes manually.
- Monitor storage, failed operations, suspended disks, missing artifacts, quarantined instances and backup age. Track total reservations via host budgets. Run on a dedicated machine with external resource limits and admission controls. Reserve capacity separately for backups and output. A control-store failure halts admission. Inspect provider ownership before removing anything.

### Optional project budgets

Pass `--project-limits /private/limits.json` to serve. Each project inherits omitted host ceilings. A per-project ceiling can only reduce the available budget. Scope capacity separately from the application that submits work.

```json
{"dev":{"sandboxes":2,"cpu":2,"memory_mb":2048,"disk_mb":20480,"writes_per_minute":120}}
```

The optional write limit counts new idempotency records in a sliding minute, including rejected attempts after reservation. Exact retries do not consume another slot. Reads, delete, stop, signal, cancellation and network-policy routes remain available for recovery. Apply independent transport limits at the service boundary.

## Optional agent sessions and compute

Add `--models /absolute/private/models.json` to serve to enable an explicitly allowed local model. See the [inference guide](../internal/inference/README.md) and [client examples](clients-phases4-6.md). The agents scope is for project-wide users and requires read plus the underlying tool scopes. For a command session grant agents, read, create, destroy, export and exec. Add files for file tools and upload for writes. Keep model credentials with the controller.

Use the gpu scope only with [verified hardware](../proof/gpu/README.md). A [Kubernetes installation](../internal/kube/README.md) requires the isolated runtime, project chart, volume driver, external observer and a current qualification. These capabilities default off.

## Offline backup and restore

First suspend or stop each workspace to capture a fresh checkpoint. Stop the controller. Backup includes the database, signed inventory, referenced encrypted snapshots, retained output and unexpired artifacts. Live workspace bytes outside checkpoints are excluded. Store the backup on encrypted storage and keep the master key separate.

```sh
boxmyagentd backup --data "$home/data" --master-key "$home/master" --backup "$home/backup-01"
boxmyagentd restore --data "$home/recovered-01" --master-key "$home/master" --backup "$home/backup-01"
boxmyagentd init --data "$home/recovered-01" --master-key "$home/master" --project dev > "$home/recovered.key"
```

Use fresh destination paths on a separate, isolated restore host. Transfer the master key separately. Supply the approved image map to backup when using containers. Reject incomplete sets. The restored installation invalidates prior keys, secrets, policy grants and pending retries. It marks pending work uncertain, leaves verified workspaces stopped and flags missing checkpoints for review. Independently fence old hosts, compare the journal with the restored checkpoint, review pending external effects and issue new grants before use. Never run the restored copy alongside a former writer. For upgrades retain the previous build and a tested backup. Roll back into a fresh path with its matching binary. Test the isolated restore before accepting new writes.
