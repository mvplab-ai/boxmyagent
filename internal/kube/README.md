# Kubernetes provider · gated, offline

This optional provider uses the self-hosted SQLite controller, a namespace-scoped HTTPS client, the existing guest binary and a private Kubernetes attachment. Customer machines do not need Kubernetes credentials. Keep it disabled until the exact project, node pool, RuntimeClass, CSI driver and admission setup have passed the qualification checks. Only the Linux namespace provider was qualified for the local development flow.

## Prerequisites

1. Use the [project chart](../../deploy/helm/boxmyagent-project/) on a dedicated test cluster and run the [qualification suite](../../proof/kubernetes/). Confirm isolation on two distinct worker nodes. Check that the isolated RuntimeClass actually selects the reviewed runtime and pool. Check both cross-project and node-local network denial. The effective CNI policy must block ingress, outbound DNS, the API, Services, metadata and external traffic. Kubernetes NetworkPolicy alone may allow local-node traffic.
2. Verify one dedicated provider identity per project. The controller needs Pod and PVC get, list, create and delete, plus Pod attach. Keep credentials outside workload namespaces and guest mounts. No Secret reads, exec, privileged workloads, host access or user-configured control endpoints are required. Use tightly scoped, short-lived tokens and rotate the regular token files atomically. The controller reads them at request time.
3. Exercise a CSI StorageClass supporting ReadWriteOncePod and the Delete reclaim policy. Validate positive infrastructure evidence of process termination, disk detachment and final volume deletion. Set up the independent proof observer described below. A missing observer leaves cleanup unconfirmed.
4. Build the reviewed guest image for the target architecture with this revision's guest bridge. Include a filesystem-writable workspace mount for UID/GID 10001 and a readable /usr/local/bin/boxmyagent-guest. Verify the final admitted digest, API attachment, reconnect, interruption, workspace integrity and erasure behavior. A cluster role test or a dry-run manifest is insufficient.
5. Keep the configuration private, outside the checkout and every guest. Each project requires an explicit expiry and a reference to its reviewed evidence. The flags represent operator attestations. They are never set automatically by boxmyagent. The provider rejects missing or expired attestations and verifies its own scoped API access. Kubernetes administrators must validate external prerequisites separately.

Example operator configuration. The example is deliberately disabled. Use only actual evidence, approved digest pins and real private paths.

```json
{
  "server": "https://kube-api.example.org:6443",
  "ca_file": "/etc/boxmyagent/api-ca.pem",
  "fence_dir": "/var/lib/boxmyagent/private-fences",
  "projects": {
    "demo": {
      "token_file": "/etc/boxmyagent/demo.token",
      "namespace": "boxmyagent-demo",
      "runtime_class": "boxmyagent-isolated",
      "storage_class": "csi-rwop",
      "images": ["registry.invalid/guest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],
      "qualified_until": "2000-01-01T00:00:00Z",
      "evidence": "unqualified",
      "isolation": false,
      "admission": false,
      "private_attach": false,
      "network_policy": false,
      "node_firewall": false,
      "rwop": false,
      "reclaim_delete": false
    }
  }
}
```

Use mode 0600 for the configuration and token files, and 0700 for the private host proof directory. A single-project installation may put token_file at the top level. Multi-project installations require distinct token files and credentials. Scope permissions independently in RBAC. Supply the same approved image reference in the controller's image alias JSON. Once qualified, add `--backend kubernetes --kubernetes /etc/boxmyagent/kubernetes.json --images /etc/boxmyagent/images.json` to the normal [TLS server command](../../docs/self-host.md). Do not enable the web gateway, HTTP exceptions or GPUs for this provider.

## Identity, workspace and failure behavior

The controller saves the operation identity and a private file named kubernetes.json beside the sandbox workspace before calling Kubernetes. This file is outside the guest mount. The name of each resource is derived from the project and sandbox ID. Separate random ownership identifiers distinguish a claim and a Pod. A lost create response causes a lookup of the exact name and comparison against the approved template. Unknown ownership, a changed UID, a changed volume name, restart, pending claims and unconfirmed deletion prevent dispatch.

The read-only Binding method reports the qualified namespace, cluster fingerprint, image digest reference, RuntimeClass and StorageClass. Resources reads only the last atomically committed Pod and claim UIDs from a matching ready journal. Neither readout discloses a credential, signing material or host path. Compare these values against a fresh observation from the intended cluster before running infrastructure checks. Journals without the exact saved profile are quarantined.

The provider performs direct object reads at admission, before attachment, after the health handshake and after transfers. A disconnected request uses fresh reads on the next reconciliation. The adapter has no watch cache to trust or relaunch from. The WebSocket transport requires v5.channel.k8s.io. The non-TTY stream carries bounded newline-framed messages. Before releasing input the controller checks the session challenge, the instance owner and the Pod UID supplied to PID 1 by the downward API, then checks the control-plane records again. No workload input is interpreted as a control frame.

Developer sync, pull and checkpoints operate on the controller's private workspace mirror under the single writer claim. The [bridge](../bridge/) sends the exact bounded delta to the isolated volume before execution and imports guest changes after the process tree is quiescent. File bytes are revalidated. No user code can run after a partial import. File-only forks boot fresh child Pods and independent claims. There is no live process fork or post-crash command replay. A missing exit is uncertain even if the last workspace changes can be recovered.

A dropped attachment can leave an unfinished record on Pod stdin. Each new Kubernetes health handshake starts with a reserved tab. The guest discards an unfinished prefix only for the exact health record. A partially delivered command can never be completed by reconnecting. A new upload must finish before the guest can serve an export or execute work. Roll out the matching guest image with the controller for this recovery behavior.

An expired qualification stops new provisioning, uploads and execution. Recovery may still pull a previously modified workspace. The controller briefly retries an authenticated busy handshake while the original command finishes. It never sends that command again. A failed recovery pull keeps the claim quarantined.

## Independent termination and reclaim evidence

A trusted host-side integration with access to runtime and storage evidence must monitor the private fence directory. This integration is specific to the infrastructure. The Pod provider itself deliberately lacks node-administration rights. Do not place this directory under a guest or let the guest submit evidence.

- Normal termination uses a UID-preconditioned delete and polls for disappearance. The controller then publishes `fence-<challenge>.request.json`. The request includes Challenge, Cluster (SHA-256 of the normalized API origin, a NUL byte and the exact API CA PEM), Namespace, Name, Generation, PodUID, ClaimUID and Volume. The independent observer must verify that the exact runtime process tree is gone and the prior disk attachment is detached. Only after both checks succeed, atomically write the corresponding `.proof.json` file preserving the exact request identity with Stopped and Detached set to true. Use mode 0600. A missing Pod record, a node timeout and lease expiry are each insufficient.
- For a cold stop or suspend the claim survives. A later launch rotates the Pod and guest identity and checks the same claim. During reset or removal, a separate UID-preconditioned claim delete creates a `reclaim-<challenge>.request.json`. The observer must independently confirm that the precise volume was detached and reclaimed before issuing matching proof with Detached and Reclaimed set to true. PodUID is empty after a completed Pod fence. Do not infer physical erasure from the disappearance of a Kubernetes object.
- Treat a missed deadline, invalid proof or unsuccessful mirror pull as quarantine. Reconciliation reuses the outstanding challenge for the same object. No proof can override a dirty mirror. If reconciliation cannot establish the last verified workspace, preserve the disk and journal and review the operation and available checkpoints offline. Never issue a blanket success proof.

During a planned replacement, SQLite retains the generation and instance of the last confirmed retired writer. If startup is interrupted, recovery requires an exact match with the clean retired provider journal. An old or inconsistent record without the required evidence stays quarantined. After confirmed remote cleanup, a durable local cleanup marker lets a restart finish removing the mirror without contacting the provider again. A missing directory alone grants no authority.

The controller does not bundle an infrastructure-specific fencing service. In particular the local kind environment cannot supply independent CSI or runtime proof. The provider remains unavailable on that configuration.

## Verification

```sh
go test -race -count=3 -cover ./internal/kube
go vet ./internal/kube
fixtures=$(mktemp -d)
BOXMYAGENT_KUBE_TEMPLATE_OUT="$fixtures" go test -count=1 -run '^TestRenderTemplates$' ./internal/kube
```

The loopback HTTPS and WebSocket fixture uses the real transfer protocol and a simulated Kubernetes API and guest command. It exercises lost create and exit responses, instance replacement, unsafe admitted templates, credential rotation, a 97,000-byte file, independent proof checks, cold resume and a failed workspace pull. The controller integration test uses SQLite, a temporary HTTPS API, the provider and a fixed child process in the test guest directory. It verifies isolation checks, execution and artifact recovery after deletion and controller restart, and retains a quarantined claim after a dropped exit followed by a failed export. The template test separately writes pod.json and pvc.json into a fresh directory for server-side admission checks. These checks cannot qualify a live worker pool, scheduling, CSI volume operations, runtime isolation or network policy enforcement.

Implementation references include the Kubernetes [Pod API](https://kubernetes.io/docs/reference/kubernetes-api/core/pod-v1/), [WebSocket streaming transition](https://kubernetes.io/blog/2024/08/20/websockets-transition/), [remote-command stream constants](https://github.com/kubernetes/apimachinery/blob/master/pkg/util/remotecommand/constants.go), [persistent-volume access modes](https://kubernetes.io/docs/concepts/storage/persistent-volumes/), [delete preconditions](https://kubernetes.io/docs/reference/kubernetes-api/common-definitions/delete-options/) and [limits of forced deletion](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_delete/).
