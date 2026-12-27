# Security and trust boundaries

Use a dedicated host, an authenticated private connection and the narrowest credential that can finish the task. The host administrator, controller, container engine and privileged VM supervisor can access sandbox data. Keep workloads with different trust requirements on separate infrastructure.

## Decide what the workload can trust

| Boundary | Control | Operator responsibility |
| --- | --- | --- |
| Controller and client | Bearer credentials, project permissions and generation checks | Verify TLS, protect the client and keep administrator keys out of agent sessions. |
| Local development | Offline Linux namespaces and a private workspace | Run trusted fixtures only. Processes share the kernel and lack hard per-job quotas. |
| gVisor | Explicit `runsc`, a non-root guest, a read-only root, dropped capabilities and resource limits | Qualify the runtime and the pinned image. Restrict the Docker socket as tightly as root access. |
| Firecracker | A jailed microVM with a private control channel and no guest network interface | Keep the supervisor socket private. Limit live forks to synthetic or equally trusted data on a qualified host. |
| Persistent data | Single-writer ownership, verified checkpoints and recovery records | Encrypt disks, protect backups and independently confirm that the previous writer has stopped. |

A successful `doctor` check covers the current service and credential. Host isolation, storage guarantees and application behavior need separate tests. This setup assumes trusted operators and private access. Public or mutually untrusted tenants need a separate assessment.

## Verify the endpoint and identity

Bind the API to loopback and use a private tunnel for remote clients. Verify the certificate chain and subject alternative name from the client. A loopback SSH forward still needs a certificate valid for the address the HTTPS client uses. Keep the HTTP development exception confined to disposable loopback sessions.

```sh
boxmyagent --json doctor
boxmyagent --json backends
boxmyagent sync-plan
```

Check the project, principal, scopes, expiry and enabled backends. Run `sync-plan` inside the checkout you intend to submit. Inspect the file selection and exclusions before the first upload. Keep private keys, client profiles, model credentials and database directories outside the checkout and every guest mount.

## Give one task limited access

A key scoped to a sandbox also needs access to its ancestors. Use immutable sandbox IDs. An empty list on an ordinary project key gives it project-wide reach, so never substitute an empty list for a missing ID.

This example gives a caller read access to one existing top-level sandbox for 15 minutes, checks its status and revokes the temporary key. Run it in a trusted operator process with the Python SDK on `PYTHONPATH`, administrator credentials in the environment and the sandbox ID in `SANDBOX_ID`. It prints no token.

```python
import os
from datetime import datetime, timedelta, timezone
from boxmyagent import Client

operator = Client()
box = os.environ["SANDBOX_ID"]
if not box.startswith("sb_"):
    raise ValueError("Use an immutable sandbox ID")

grant = operator.request(
    "POST",
    "/keys",
    {
        "name": "status-check",
        "sandbox_ids": [box],
        "scopes": ["read"],
        "expires_at": (datetime.now(timezone.utc) + timedelta(minutes=15)).isoformat(),
    },
)
try:
    reader = Client(api_key=grant.key)
    print(reader.sandbox(box).state)
finally:
    operator.request("DELETE", "/keys/" + grant.id)
```

An exact retry of a key creation returns only its ID. If the original response is lost, revoke that ID and issue a replacement. For MCP, give each session an expiring key, a unique `session_id`, a limited tool list and the necessary sandbox scopes. A command grant lets the process read the files and use the network access already present in the sandbox.

## Keep workloads offline by default

The local namespace and Firecracker profiles are offline. Leave `--verified-egress` off until the exact container host passes network isolation tests, including DNS, IPv6, host services and cloud metadata. A host firewall must also block infrastructure endpoints and the host's public NAT addresses.

For a qualified container, prefer an explicit HTTPS allowlist. The gateway inspects TLS and can read the request. Some pinned clients will reject it. A secret grant binds a credential to one exact host, method, path and header. The guest sends a placeholder and the gateway inserts the secret. An approved destination could still echo that value, so keep credentials short-lived and narrowly scoped.

Plain HTTP requires a separate versioned exception under public network policy. It permits GET and HEAD for up to ten minutes. Verify any download against an independently obtained digest. Changing the network policy clears the exception.

## Protect resources and recovery data

- Limit CPU, memory, process count and disk on the host. The API admits request bodies up to 64 MiB and reserves up to 256 MiB in aggregate. These limits cover input buffering only.
- Store the 32-byte master key separately from the database and its backups. Preserve the original key across upgrades. Protect the service identity, file permissions and effective ACLs.
- Treat logs, reports, cached files and snapshots as sensitive. Review output retention and revoke unused credentials. A live fork also copies application memory, buffers and open file state.
- If a command outcome is unknown, check its original receipt and external effects before submitting new work. Leave uncertain workspaces quarantined. Follow [fork recovery](fork-recovery.md) for interrupted clones.

## Recheck after changes

From a reviewed checkout, verify dependencies and run the regression tests. Use a C compiler, Go 1.26.12 or later, Python and a Node.js release with native TypeScript support.

```sh
go mod verify
make all test
go version -m bin/boxmyagentd
go test -race -count=3 ./internal/gateway
```

Scan the exact Linux executables and guest image before rollout. Requalify after changing the host kernel, engine, guest or policy. Test revocation, capacity exhaustion, interrupted commands and cleanup with synthetic inputs. Use the separate [GPU checks](gpu.md) and [Kubernetes checks](kubernetes.md) for those runtimes. Compare [file and live fork semantics](files-vs-live.md) before allowing a process to branch.
