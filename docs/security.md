# Private deployment checks

The supported deployment here uses dedicated hosts, trusted operators and an authenticated private network. This is an internal engineering review. A controller, root supervisor, container engine or host administrator can access sandbox data. Public or mutually untrusted tenants need independent review and separate infrastructure.

## What to verify before admitting work

1. Build with the patched Go version specified in `go.mod` or a newer supported security release. Run `make test`, verify the module hashes and scan both the exact executables and your chosen images. A source-only scan can miss vulnerabilities in the linked Go runtime.
2. Use the [installer](install.md) to check the dedicated service identity, private files, certificate, image and separate scratch filesystem. Keep the master outside controller storage. Encrypt the underlying volumes, cap scratch capacity, retain a separate protected backup, and test recovery before accepting irreplaceable work.
3. Bind the API to loopback behind a private transport. Validate the certificate chain and endpoint from the client. Use a short-lived project key with only the scopes needed. Keep TLS private keys, agent credentials, SSH material and controller logs out of guest mounts and shared backups.
4. Run the [gVisor conformance checks](../images/README.md) on the target host. Docker socket access is host administrative authority. Limit it to a dedicated execution account. Exclude it from guest mounts, and inspect effective group membership and storage mounts after service restart.
5. Start offline. Require independent qualification for [outbound access](../internal/gateway/README.md), [GPU compute](../proof/gpu/README.md), [Kubernetes](../proof/kubernetes/README.md) and [live forks](../proof/firecracker/README.md#live-process-forks). A live fork duplicates application memory, which may contain sensitive data. Never use it to cross a trust boundary. Repeat tests when the hardware, host kernel, runtime, image or provider configuration changes.
6. Reproduce the [concurrency exercise](../proof/load/README.md) for the actual workload and inspect the latency distribution and cleanup. The API caps request bodies at 64 MiB and reserves at most 256 MiB in aggregate for incoming bodies. Streaming requests of unknown length reserve the maximum. Limits control admitted payloads and do not bound total process memory. Apply host memory, CPU, disk and process limits separately.
7. Test failure handling with synthetic data. Confirm credential revocation, isolated execution, interrupted output, duplicate request refusal, and clean retirement. A lost acknowledgment must keep commands with ambiguous results marked unknown. Never release an unconfirmed workspace to a second writer.

## Regression commands

Run these from the module root. The optional scanner commands require an installed Trivy binary with a current database. Keep reports private.

```sh
go mod verify
make all test
go version -m bin/boxmyagentd
trivy fs --scanners secret,vuln --skip-dirs bin .
trivy rootfs --scanners vuln /path/to/staged-linux-binaries
```

Review findings against the specific build and repeat the scan after updates. Successful tests cover the named configuration only. They cannot certify a different host or replace an external assessment.
