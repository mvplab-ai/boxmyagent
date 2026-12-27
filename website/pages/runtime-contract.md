# Runtime provider contract

Every provider has to identify the exact writer for a sandbox, execute at most the requested work and prove when the old writer can no longer modify files. The controller uses that evidence to decide whether it can start a replacement.

## Find the boundary in the source

`internal/server/store.go` defines `provider` as a Go struct of function fields. `Open` in `internal/server/providers.go` selects the implementation at controller startup. `Server.spec` in `internal/server/lifecycle.go` builds the trusted `runtime.Spec` for a specific project, sandbox ID, generation and instance. The spec also carries the selected image, resource limits, workspace and cache paths, gateway path and any assigned GPU identities.

| Function | Required behavior | If it cannot establish success |
| --- | --- | --- |
| `check` | Verify that the configured runtime and required facilities are available. | Refuse admission. Never select a weaker runtime automatically. |
| `start` | Prepare exactly the requested instance, enforce its limits where supported and establish readiness. | Report failure. Expect a later fence even if startup only partially completed. |
| `run` | Bind a validated command to that instance. Carry stdin and both output streams under the supplied context. | Return an error when the exit or final workspace is unconfirmed. |
| `fence` | Establish that the exact old writer has stopped. Repeated calls after confirmed cleanup must be safe. | Return an error and preserve evidence for quarantine. |
| `devices` | Return the eligible device identities for a qualified GPU configuration. | Leave GPU admission unavailable. |

The controller saves a new instance ID before `start`. The ordinary startup timeout is 30 seconds. Kubernetes has two minutes. Fencing gets a separate cleanup context of 20 seconds, or 45 seconds for Kubernetes, so a cancelled command can still be stopped. A timeout is insufficient evidence of termination.

## Compare the implementations

| Backend | Where the workload runs | How the controller sees files |
| --- | --- | --- |
| `local` | A new Linux namespace environment for each command | A direct bind of the controller workspace |
| `docker` | A development container using `runc` | A quota-backed bind mount |
| `gvisor` | A Docker Engine container using `runsc` | A quota-backed bind mount with optional inspected gateway access |
| `firecracker` | An offline microVM on a qualified Linux x86-64 KVM host | A verified local mirror exchanged with the guest over vsock |
| `kubernetes` | A Pod in a qualified project namespace and RuntimeClass | A local mirror exchanged with the guest on an exclusive persistent claim |

The default backend is `gvisor`. The local, plain Docker and Firecracker paths require explicit development mode. Only the qualified gVisor path can allocate NVIDIA devices. Check `GET /v1/backends` with the intended caller's key. Capability reporting in `internal/server/admin.go` considers the configured provider and caller permissions. Admission still checks capacity and the target's current state.

## Local namespaces and containers

`internal/runtime/local_linux.go` runs a non-root probe using `unshare` and bubblewrap. Startup does not keep an idle guest process. Each command gets a fresh process environment, read-only system paths, a writable workspace and a separate network namespace. The command inherits a workspace lock. `fenceLocal` checks whether that lock can be acquired. Use this shared-kernel path for trusted development. The controller's resource reservations do not impose per-command CPU, memory or disk quotas here.

Starting in Linux alpha.5, the controller probes the host once for a new local workspace. That result is valid for one boot of that workspace at generation one. Restore, reset, wake and fork still follow the normal startup path. Every actual command still creates new namespaces and takes the writer lock.

## Optional local Python bytecode cache

Linux alpha.5 offers a read-only cache for repeated Python commands on a trusted [local development host](self-host.md#local-development). The option is off by default. Preparing the cache takes time at controller startup. If you start a controller for just one command, leave it off.

Check Python on the Linux host first. Look for modules with stale bytecode and check the cumulative time for `unittest` in microseconds. A system with valid bytecode may print no matching lines and see little benefit.

```sh
python3 -I -B -v -c 'import unittest' 2>&1 | grep 'bytecode is stale'
python3 -I -B -X importtime -c 'import unittest'
```

Add `--local-python-cache` to the controller’s existing `serve --dev --backend local` command. Startup prepares common standard library modules in a new, empty local guest. The controller stores the resulting files under a private directory in its data directory. It mounts those files read-only at `/tools/pycache` in local workspaces. No project files or project dependencies enter this cache. Python checks the source hash by default when loading these files. A preparation error prevents startup.

With a [configured client](install.md#connect-to-a-private-controller) connected to that controller, select the prepared bytecode explicitly for each Python command.

```sh
boxmyagent run --no-sync --disk-mb 128 -- python3 -I -B -X pycache_prefix=/tools/pycache -c 'print(__import__("unittest").__spec__.cached)'
```

Look for a path under `/tools/pycache/`. This shows where Python looks for the file. The [cache smoke test](https://github.com/mvplab-ai/boxmyagent/blob/v0.1.0-alpha.5/proof/latency/local_cache.py) checks actual use. Ordinary Python calls without the prefix keep their usual import path. [Measure the cost of preparation](sandbox-latency.md#local-startup-and-repeated-python-tests) before deciding. To revert, remove the guest prefix and restart the controller without the cache flag.

Normal shutdown removes the prepared directory. A forced kill can leave a private `boxmyagent-stdlib-*` directory in the controller data directory. A later controller creates a fresh directory and never reuses those leftovers. Do not modify active mounts.

## Docker and gVisor

`internal/runtime/docker_linux.go` checks Docker Engine capabilities and the selected runtime. Creation requires a digest-pinned image, a bounded workspace filesystem and a cache on that same filesystem. It requests a read-only root, dropped capabilities, no new privileges and network mode `none`. A separately approved gateway uses a private mount. The guest never needs the Docker socket.

The container name stays stable across generations. Its owner label binds the project, sandbox, generation, backend, workspace, instance and allocated GPUs. `inspect` checks the identity before deletion. `fenceDocker` removes the verified container by its engine ID and checks again for absence. A mismatched owner or an unavailable daemon blocks confirmation.

## Guest-controlled files and interrupted exports

The VM and Kubernetes paths share `internal/bridge/bridge.go` and `internal/bridge/mirror.go`. The sender offers a manifest. The receiver requests changed files, verifies their contents and applies the transfer using a private journal. Both sides check the resulting manifest. This process copies regular files and executable bits. Do not rely on the bridge to preserve empty directories, links or special files.

**Firecracker.** `internal/microvm/provider.go` checks the supervisor socket, authenticates its peer and verifies the guest's session challenge and owner. Before execution it writes `microvm.pending` beside the workspace. It clears that marker only after a confirmed exit and verified export. If the exact owner has stopped but its export is unresolved, `ErrFencedDirty` permits retirement of that generation. The controller keeps it unavailable for restart.

**Kubernetes.** `internal/kube/lifecycle.go` journals the Pod and claim identities. `internal/kube/attach.go` checks the owner and Pod UID through a fresh attachment and records a dirty workspace before execution. Recovery can retry the authenticated busy handshake and pull completed writes. It must never repeat the command to recover a lost reply.

For example, a Pod can disappear from the Kubernetes API before its volume detaches. The provider requires independent stop and detach evidence for the recorded writer. Deletion or reset additionally requires evidence of claim reclamation. The controller records `LocalCleanup` after that confirmation so recovery can finish removing local state without repeating the remote deletion. See [Kubernetes qualification](kubernetes.md).

## Add a provider without changing lifecycle guarantees

1. Specify where the authoritative workspace lives, how each generation identifies its writer and which independent observation proves termination. Define the behavior when a start reply is lost or a mount remains attached.
2. Wire the provider into `internal/server/providers.go` and the backend checks in `internal/server/store.go`. Review the backend flag in `cmd/boxmyagentd/main.go`, identity reporting in `internal/server/lifecycle.go` and capability reporting in `internal/server/admin.go`. Keep unsupported features disabled.
3. Validate the trusted spec and the command at the provider boundary. Preserve the distinction between a nonzero process exit and a transport failure. Close or cancel blocked reads and writes when the context ends. Confirm that background descendants cannot keep writing after completion.
4. Separate writer termination from storage deletion. The optional `volumes` and `replacementFencer` interfaces in `internal/server/providers.go` show how to check project qualification, reclaim storage and reconcile a previously fenced instance across a replacement.
5. Treat live cloning as an additional contract. `liveProvider` in `internal/server/live.go` separates preparing frozen children from releasing each committed copy. A files-only backend must reject a full fork. See [live fork recovery](fork-recovery.md) before exposing this capability.

## Verify the failure paths

`TestProviderConformance` in `internal/runtime/local_linux_test.go` exercises the shared Linux runtime entry points. It checks non-root execution, environment isolation, both streams, exit code 125, persistent files, terminal behavior and cancellation of a delayed writer. It requires an explicitly selected test backend. A skipped test provides no host qualification.

For other transports, adapt the scenarios to the actual provider. `TestExecutionUncertaintySurvivesFence` in `internal/microvm/provider_test.go` checks the pending marker. `TestQualificationExpiryDoesNotBlockRecoveryPull` in `internal/kube/expiry_test.go` checks recovery after authorization expires. `TestReconcilePostProofRemoval` in `internal/server/kube_restart_test.go` distinguishes durable cleanup evidence from a missing directory.

Use the [testing guide](testing.md) to select checks for the target host. Trace controller behavior through the [architecture](architecture.md), [sandbox lifecycle](lifecycle.md), [command execution](command-execution.md) and [persistence](persistence.md) chapters.
