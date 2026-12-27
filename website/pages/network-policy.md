# Control outbound web access

Start offline and grant a sandbox the smallest set of destinations its task needs. A network policy controls which destinations a guest can reach. A separate secret grant controls when the gateway may insert a credential into an HTTPS request.

## Decide whether the host can enforce egress

The standard single-host systemd profile is offline. An operator can configure a qualified container runtime with `boxmyagentd serve --verified-egress` alongside its normal data, TLS and image flags. First prove that guests cannot reach the Internet, DNS, IPv6, UDP, host services or cloud metadata directly. Protect the host's public addresses and infrastructure endpoints with independent firewall rules.

The gateway terminates the guest's TLS connection and validates a second TLS connection to the destination. Only the guest tools should trust the per-instance CA. Clients that pin an upstream certificate may refuse the inspected connection. The guest receives a read-only mount with `proxy.sock` and `ca.crt`. Keep the signing key and the Docker socket outside every guest mount.

```sh
boxmyagent --json backends
boxmyagent --json status "$BOX_ID"
```

Require the installed backend to report `egress: true`. Use the immutable ID of a running, disposable CPU sandbox. The controller refuses online policy for managed session workspaces, GPU allocations and sandboxes without a live proxy. Keep local development, Firecracker and Kubernetes workloads offline.

## Choose a base policy

| Policy | What the guest can send | When to use it |
| --- | --- | --- |
| `none` | No outbound web requests | Offline tests, private inputs or any host still awaiting qualification |
| `allowlist` | HTTPS requests to the exact approved names | One or more known package or API origins, including secret grants |
| `public` | HTTPS requests to permitted public DNS destinations | A reviewed task that can disclose its input to external services |

The following examples use `downloads.example.org` as a documentation placeholder. Use a controlled test endpoint for actual traffic. The policy command itself changes configuration without making a download.

```sh
boxmyagent network "$BOX_ID" --set allowlist --allow-host downloads.example.org
boxmyagent --json status "$BOX_ID"
```

Check `allowed_hosts` and the new `policy_version`. Repeat `--allow-host` to set the complete list in one update. There is no wildcard or suffix matching. Supply up to 256 exact DNS names, without schemes, paths, credentials, ports or IP literals. The gateway refuses a mixed DNS response if any answer is private, special-use or local to the host.

The CLI reads the current sandbox before applying a network change. Direct API clients should send the observed `policy_version` and a quoted generation in `If-Match`. A stale policy or generation requires a fresh read and a new decision. Reapplying even the same base policy as a new mutation clears grants and HTTP exceptions and closes active gateway connections.

![The guest sends a header placeholder. The gateway checks the exact allowed host and verifies the grant for the route, method, header, generation and deadline. Failure closes the route. On a match, the gateway inserts the credential for the upstream TLS request.](figures/egress-path.svg)
The trusted gateway can see the request. Use a short-lived grant because the destination may echo an inserted value.

## Bind a synthetic credential

Use an isolated test project and administrator credentials. Confirm that the sandbox has the allowlist above and no unrelated grants. Export `BOX_ID` so Python can read it. The following example uses the [Python SDK](sdk.md) and a randomly named synthetic credential. It installs a five-minute grant and prints only its name and expiry. It never contacts the destination.

```python
import os
import secrets
from datetime import datetime, timedelta, timezone
from boxmyagent import Client

client = Client()
box = client.sandbox(os.environ["BOX_ID"])
host = "downloads.example.org"
if box.network != "allowlist" or box.allowed_hosts != [host]:
    raise RuntimeError("Check the sandbox and its allowlist")
name = "probe_" + secrets.token_hex(8)
print("Test secret name", name)
client.request("PUT", "/secrets/" + name, {
    "value": "Bearer synthetic-test-token",
    "allowed_hosts": [host],
    "allowed_headers": ["Authorization"],
})
grant = client.request("PUT", f"/sandboxes/{box.id}/grants/{name}", {
    "host": host,
    "route": "/pkg",
    "method": "GET",
    "header": "Authorization",
    "expires_at": (datetime.now(timezone.utc) + timedelta(minutes=5)).isoformat(),
    "policy_version": box.policy_version,
}, generation=box.generation)
print("Grant expires", grant.expires_at)
```

For a real credential, load the complete header value from your secret manager in the trusted operator process. Keep it out of shell history, task prompts, guest environments and uploaded files. The secret's host and header constraints form a ceiling. Each grant must further match the current sandbox generation, one exact method, header and path. A grant cannot outlive an expiring issuer key.

For a secret named `pkg`, the entire guest header value would be `{{boxmyagent:pkg}}`. Replace `pkg` with the actual name. Put any authentication scheme in the stored value. The gateway rejects partial substitutions, extra credentials, credentialed redirects, query strings on a granted route and placeholders in bodies. An authorized upstream can reflect a credential, so use a service you trust and a short-lived token.

## Rotate, revoke and close the route

Set `SECRET_NAME` to the exact test name printed above. On the same project, revoke its sandbox grant, delete the disposable secret and return the sandbox to offline mode.

```sh
boxmyagent grants revoke "$BOX_ID" "$SECRET_NAME"
boxmyagent secrets delete "$SECRET_NAME"
boxmyagent network "$BOX_ID" --set none
boxmyagent --json status "$BOX_ID"
```

If grant creation failed after secret storage, inspect `boxmyagent secrets list` and remove the unused test secret. Updating or deleting a project secret invalidates its grants across the project. During rotation, identify other consumers first and explicitly reissue each approved grant. Revocation cannot undo bytes already sent upstream.

## Handle legacy HTTP downloads

Plain HTTP requires a separate versioned exception while the base policy is `public`. It permits only GET or HEAD requests to listed hosts, with restricted headers, no body and no redirects. The exception ends after at most ten minutes or sooner if the issuing key expires. Expiry leaves the base public HTTPS policy in place.

Avoid switching an allowlisted sandbox to public mode for convenience. For an independently approved public sandbox, use `boxmyagent network "$BOX_ID" --allow-http "$HOST"` and inspect `http_expires_at`. Validate the result against a digest obtained through an independent trusted channel. Remove the exception with `boxmyagent network "$BOX_ID" --revoke-http`, then set `none` when outbound access is no longer needed.

Changing the network policy, suspending or stopping the workspace and restarting the controller all require a fresh review of grants. After a restart the controller resets the base policy to offline.

## Diagnose a refused request

| Symptom | Check |
| --- | --- |
| `network_denied` | Confirm backend capability, live proxy, sandbox ownership and GPU allocation. |
| `policy_changed` or `http_denied` | Read the generation, base policy, current version and expiry again. |
| Certificate failure | Verify the guest trust chain and inspect whether the client pins the original certificate. Keep verification enabled. |
| A credentialed request fails | Compare the exact host, path, method, header, placeholder, generation and deadline. Use a direct URL with no redirect. |
| A large upload fails | The gateway buffers at most 8 MiB per upload and enforces a 64 KiB header limit. |

Run the offline policy and credential-binding tests from the source root. These tests check policy transitions, expiry, project binding and revocation. Qualify actual DNS, mounts and firewall behavior separately using [host acceptance checks](host-checklist.md).

```sh
go test -race -count=1 -run '^Test(PolicyTransitions|CredentialBinding)$' ./internal/gateway
```
