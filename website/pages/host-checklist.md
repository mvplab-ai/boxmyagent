# Accept a self-hosted machine

Use this checklist to decide whether a specific host can accept the intended workload. Record the build, runtime, image, storage identity and test results together. A passing development demo applies only to that setup.

## Choose the least complicated runtime that fits

| Your requirement | Candidate | Stop if |
| --- | --- | --- |
| Trusted local editing and tests | Linux namespaces or the disposable Mac development VM | The job needs an independent kernel boundary, hard per-job quotas or outbound policy. |
| One private offline workspace | [Single-host gVisor service](self-host.md) | Docker cannot enforce resource limits, the workspace disk is unbounded or the reviewed runtime is missing. |
| A running interpreter must branch | [Firecracker](firecracker.md) on dedicated x86-64 KVM | Either side lacks live-fork support, the kernel lacks required features or the original workload contains secrets that cannot be copied. |
| CUDA execution | [Qualified NVIDIA host](gpu.md) | The driver, device isolation, exact image or compute witness fails. |
| Project-specific persistent volumes on multiple nodes | [Kubernetes](kubernetes.md) | You cannot independently establish a single writer, storage detachment, network enforcement and reclamation. |

If the profile fails a required gate, leave it disabled. Do not select a weaker backend to make a capability check pass. These procedures assume trusted operators and private access.

![Start from the required feature. Live process copies require qualified Firecracker and KVM. Dedicated CUDA requires gVisor with a proven card. Persistent cluster placement needs Kubernetes, exclusive CSI storage and fencing. A local namespace is limited to trusted development.](figures/runtime-choice.svg)
Check all requirements together. If a host cannot enforce a required capability, keep that workload off it.

## Gate 1 — identify the exact build

Use a reviewed source tree and a trusted Go module cache. First build the Linux controller as described in [self-hosting](self-host.md). Run the following before deployment. The installer tests use a temporary staging root and leave the running system untouched.

```sh
go mod verify
go version -m bin/boxmyagentd
python3 -I -B -m unittest discover -s deploy/install -v
```

Compare the compiler version and linked dependencies with your approved release. Verify the exact staged binaries and image digest on the execution host. Record the architecture, kernel, runtime version, guest image and intended profile. Repeat review if any of these change. See [testing](testing.md) for the broader verification commands.

**Hold admission** if you cannot establish the origin of a binary, reproduce the build or account for a changed image. Rebuild in a trusted environment before continuing.

## Gate 2 — check service identity and authority

On the Linux systemd profile, inspect the installed account, effective groups and startup command. The launcher checks again at every start. Run `--check` from the administrator-controlled release tree used for installation.

```sh
id boxmyagentd
sudo systemctl show boxmyagentd -p User -p Group -p ExecStart -p ReadWritePaths
sudo python3 -I -B scripts/install.py server --check
```

- Expect a unique non-root UID, a dedicated primary group and a non-login shell. The optional `docker` group gives the service host-level authority. Review group memberships and effective ACLs independently.
- Confirm private state at `/var/lib/boxmyagentd` with mode 0700 and root-controlled configuration at `/etc/boxmyagentd` with mode 0750. Keep the master outside the data directory.
- Ensure the only guest mounts are the intended workspace, cache and any independently qualified proxy channel. Protect the Docker socket, SSH identities, service credentials and backups.

**Keep the service stopped** if an unrelated account can read service credentials or write the startup path. Correct ownership at the source. Broadening permissions to pass a startup check invalidates the review.

## Gate 3 — prove storage boundaries

Inspect persistent mount configuration and the mounted filesystem after a reboot. Run the following on the installed single-host machine.

```sh
sudo findmnt --mountpoint /var/lib/boxmyagentd/data/boxes
sudo df -h /var/lib/boxmyagentd/data /var/lib/boxmyagentd/data/boxes
sudo df -i /var/lib/boxmyagentd/data /var/lib/boxmyagentd/data/boxes
```

Compare the device identity with the one you provisioned. Confirm separate storage for control data and the bounded workspace. The supplied one-slot profile checks a reported workspace capacity of 7168–10240 MiB. It needs enough free control storage for the 10240 MiB reservation, the 1024 MiB recovery reserve and continuing operational growth.

Verify encryption at rest outside the application. Make an [offline backup](backup-restore.md), restore it into isolation and compare a known file and its checkpoint boundary. Record any gap between the last verified state and later activity.

**Pause new jobs** if the mount is missing, the wrong device is present, free space is marginal or the restore fails. A directory at the expected path is insufficient evidence of a mounted volume.

## Gate 4 — verify the private client path

Use the actual client machine and the intended trust store. Verify the endpoint name and CA chain. Run these checks with the credentials intended for the trial.

```sh
boxmyagent --json doctor
boxmyagent --json backends
boxmyagent --json list
```

Compare the project, principal, scopes and expiry against the approved grant. Check the exact backend's capabilities and installed image alias. Test a second, unrelated workspace and a revoked key with the [access-control exercise](access-control.md). Keep the listener private even when TLS succeeds.

Confirm the baseline sandbox starts offline. If a task needs the network, qualify the proxy and firewall separately using [network policy](network-policy.md). Verify direct DNS and outbound traffic remain blocked outside the approved path.

If a revoked key still works, a client accepts the wrong issuer or a guest can bypass its network policy, isolate the machine and preserve the audit records. Review the [component boundaries](architecture.md) before repeating the test.

## Gate 5 — run a representative workload

1. Use a disposable project and synthetic inputs. Follow the [quickstart](quickstart.md) to exercise upload, execution, retained reports and deletion. Confirm the expected assertion failure, report checksum verification and an empty project afterward.
2. Repeat with the actual image, command shape and expected output size. Compare the guest identity, isolation mode and resource limits with your intended configuration.
3. Interrupt the client and reattach using the original IDs. Verify that output resumes without a second command. For a controlled recovery rehearsal, check stale-generation rejection and the handling of a lost exit.
4. Exercise the intended concurrency within the configured limit. At capacity, an extra request should be rejected without disturbing admitted work. Confirm that completed cleanup releases the original reservations.
5. Verify cleanup from both the API and the runtime. An empty project list cannot prove that an old process exited or that a backend volume disappeared.

## Make the admission decision

Record one decision for each capability. Include the time, operator, tested revision, approved limits, test evidence and conditions requiring a retest. Keep credentials and raw customer output out of the record.

| Decision | Operator action |
| --- | --- |
| Ready for this private workload | Admit only the tested profile and limits. Start the [operations runbook](operations.md). |
| Optional capability unavailable | Leave the capability off and identify the missing prerequisite. Continue only with workloads that do not need it. |
| Ownership, isolation or recovery uncertain | Stop new work. Preserve the host, disks, evidence and original IDs until the uncertainty is resolved. |

Repeat the affected gates after upgrades, certificate rotation, storage replacement, runtime changes or a recovery incident. Public exposure and mutually untrusted tenants require a separate assessment.
