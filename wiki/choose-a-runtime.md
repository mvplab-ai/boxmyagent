# Choose a runtime and fork mode

[Developer wiki](Home.md) · [Deployment checks](../docs/security.md)

Choose the smallest environment that meets the workload's requirements. Run `boxmyagent doctor` and `boxmyagent backends` with the intended project key. An available command in the CLI says nothing about a particular host's capabilities.

| Job | Candidate setup | Check before use |
| --- | --- | --- |
| Test a trusted local checkout | Linux development namespaces, including a Podman VM on a Mac | [First run](../website/pages/quickstart.md). The kernel is shared and the development backend does not enforce per-process quotas. |
| Run a private container workload | Dedicated Linux machine with Docker and gVisor | [Approved image and runtime checks](../images/README.md), bounded workspace storage, guest identity and effective isolation |
| Preserve a running interpreter | Experimental offline Firecracker service | [Live fork checks](../proof/firecracker/README.md#live-process-forks) on x86-64 KVM with explicit opt-in on both controller and supervisor |
| Allocate an NVIDIA device | Qualified Docker and gVisor host | [Physical compute checks](../proof/gpu/README.md), project permission, supported driver and exclusive device availability |
| Keep files across Pod replacement | Qualified Kubernetes environment | [Two-node verification](../proof/kubernetes/README.md#two-node-operator-checks), exclusive storage and independent evidence of writer termination |

## What needs to survive?

**Only files.** Prepare an idle workspace, confirm capacity for each child and request `boxmyagent fork BOX --mode files --count 2`. Replace `BOX` with the sandbox ID. Each child starts offline with an independent file tree. Start a new process inside each. A files fork of a GPU workspace allocates CPU-only children.

**A running process.** On an explicitly qualified Firecracker host, request `boxmyagent fork BOX --mode full --count 2` during an active command. Each child retains process memory and open files, and receives an independent command ID and output cursor. Memory can contain sensitive data. Stay within one trust boundary. Inspect release acknowledgments before treating a group as ready.

**Only a test report.** Use `run --collect` and keep the run ID. You can [recover the report](recover-a-run.md) after the workspace disappears.

## Verify the choice

Compare time to the first correct result, setup cost and cleanup on the same workload. If a full request is refused, check host support and permissions. Choose files-only mode deliberately when the program can rebuild its in-memory state. See [files versus live forks](../website/pages/files-vs-live.md) for the detailed comparison.
