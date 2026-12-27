# Per-instance web gateway

Leave networking disabled until the provider has passed its channel and isolation tests. An enabled gateway terminates guest HTTPS. It can inspect the request and sends a separate TLS request to the verified destination. Pinned clients may fail. Public mode allows code uploads, so use offline mode for sensitive work.

## Host and guest boundary

The controller starts one proxy per live instance. Give it a fresh, empty 0700 directory and mount that directory read-only inside that instance with matching service UID. The mount contains only `proxy.sock` and `ca.crt`. The ephemeral signing key stays in the gateway process. Only sandbox tools should trust this CA.

The Linux guest relays HTTP proxy traffic from loopback to the Unix socket. Block direct Internet and DNS, including IPv6 and UDP, in the provider. Ensure infrastructure services and the host's public NAT addresses are unreachable through the host firewall. The gateway checks every DNS answer for private, special-use and local interface addresses and dials only a checked IP. It cannot infer a provider's arbitrary public NAT or service addresses.

Use the controller's policy update path for every policy, grant and credential change. This closes existing connections. Close the gateway before releasing the instance, including suspend and replacement. Any new instance needs its own listener. Set the deadline and policy version in the controller, store the idempotent response and retain the original absolute deadline on retries.

## Credential example

For a controlled client, bind a grant to a single exact host, method, path and header in allowlist mode. Supply the entire intended upstream header value when storing the secret, including any authentication scheme. Send this placeholder inside the authorized sandbox.

```sh
curl --fail -H 'Authorization: {{boxmyagent:pkg}}' https://downloads.example.org/pkg
```

The gateway denies substitutions in query strings and bodies. It rejects credentialed redirects and ambiguous routes. Plain HTTP downloads require an existing public policy and a matching unexpired exception. GET and HEAD are the only HTTP methods supported, with restricted headers and no redirects. The sender should check a separately supplied integrity hash. An approved HTTPS service may expose a credential in its response. Scope the credential accordingly.

Only HTTP/1.x is supported. Each connection serves one request. The limits are 16 simultaneous connections per instance, 30 minutes per flow, 64 KiB headers and 8 MiB per upload. HTTPS downloads without injected credentials may follow at most five verified HTTPS redirects with fresh headers. Errors and audit records omit request paths, bodies and credentials.

## Verification

Run `go test -race -count=3 ./internal/gateway` from the module root. The suite uses temporary private sockets, local TLS servers and synthetic tokens. It checks both TLS legs, blocked methods, HTTP exception expiry and stream revocation, exact grant matching and redirects. Test-only dialing routes requests to a local fixture. Verify live DNS, Internet isolation, package installation and provider-specific mounts separately on each target host before enabling egress.
