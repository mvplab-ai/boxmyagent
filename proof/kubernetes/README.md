# Phase 6 qualification

Run commands from the Go module root. Results apply only to the tested installation. Nothing here writes a qualification record or produces evidence of successful fencing.

## Local checks

```sh
proof/kubernetes/validate.sh
python3 -B -m unittest discover -s proof/kubernetes
go test -race -count=1 ./internal/kube
proof/kubernetes/kind.sh
```

The final command needs Go, Helm, kubectl, kind, OpenSSL, Python 3.10+ and a working rootless Podman environment. It may pull a kind node image if missing. It uses a new temporary kubeconfig, a random cluster name and its own teardown trap. It installs two releases in that cluster, impersonates each provider for server-side dry runs and tests the workload and provider permissions. The template exporter uses an intentionally unusable image and the fixture registers a RuntimeClass with **no backing runtime**. No sandbox Pod, claim or credential is provisioned. The real infrastructure gate must reject this cluster.

This exercise verifies admission only. Network enforcement, worker placement, attachment, storage, physical fencing and a true two-node workflow remain unqualified.

### Transport on two local workers

Use `proof/kubernetes/kind.sh --guests` with the Podman provider and a trusted, already cached `docker.io/library/ubuntu:24.04` for the host architecture. This opt-in variant creates a disposable control plane and two worker nodes in the same Podman machine. It runs the admission checks above before starting the transport test. The guest image contains the current Linux guest binary. The build runs with network access disabled and the Pods never pull the guest image.

On each worker the test cuts a transfer partway through a content record. It verifies refusal of an incomplete export before retrying the file upload. A second check drops the connection after the command has synced a receipt to disk and before it exits. The controller reconnects to retrieve the file, and a separate reader checks that each receipt appears once.

The test uses separate restricted namespaces, short-lived attach credentials and a dedicated local volume per worker. Each workload must run on its designated node. The driver verifies peer access denial, the Pod UID and owner handshake, file push, stdin, independent output streams, exit status, reattachment and workspace export. It then transfers a receipt to the other worker and checks that each command appended exactly once. After the original Pods exit, independent read-only Pods verify the executable bit, input and receipts without uploading any files. The driver waits for removal of the Pods, claims and volume objects before deleting the cluster.

These trusted fixtures use the default container runtime and the kind `standard` local-path StorageClass with `ReadWriteOnce`. A deleted volume object alone cannot prove that the storage backend erased the bytes. The test creates no qualification record and cannot certify a RuntimeClass, persistent CSI storage, independent physical fencing or network isolation. Keep the provider disabled here.

## Two-node operator checks

One tested configuration used two separate Ubuntu hosts running K3s, a gVisor RuntimeClass with networking disabled and OpenEBS LVM CSI. Each host had its own volume group. This tests cold recovery with node-local storage. Cross-node data recovery after permanent node loss requires a separate storage design and test.

On K3s, a kube-router accept rule can run before a node-local denial. Verify the effective order with one probe per worker and require the corresponding drop counter to increase. In the tested setup, a dedicated nftables input chain processed the denial before the kube-router rules. The observer correlated the Pod UID, running sandbox, workspace mount, claim and backing volume identity before removal, then checked the old runtime and mounts were gone. Reclaim additionally required the backing logical volume to disappear. A missing API object alone must never release a reservation.

1. Use two clean Linux workers in an isolated runtime pool and two disposable projects. Install a separate [project chart](../../deploy/helm/boxmyagent-project/README.md) and credential for each. Keep admin access for the review process, separate from API credentials and workloads. The operator kubeconfig must be authorized to inspect the policies and infrastructure and impersonate the matching service accounts for SubjectAccessReviews and dry runs. Never grant those privileges to the provider itself.
2. Derive the candidate resources from the provider build and run the read-only inventory and admission checks. Set the project, control namespace, provider, runtime and storage flags to match the release. Repeat with the roles of both projects reversed.

```sh
fixtures=$(mktemp -d)
BOXMYAGENT_KUBE_TEMPLATE_IMAGE="$GUEST_IMAGE" BOXMYAGENT_KUBE_TEMPLATE_OUT="$fixtures" \
  go test -count=1 -run '^TestRenderTemplates$' ./internal/kube
python3 -B proof/kubernetes/verify.py --fixtures "$fixtures" \
  --kubeconfig "$TEST_KUBECONFIG" --context "$TEST_CONTEXT" \
  --namespace boxmyagent-demo --project demo --peer-namespace boxmyagent-peer \
  --provider boxmyagent-controller-demo --runtime boxmyagent-isolated --storage csi-rwop
```

3. Verify the actual installed handler, sandbox identity, node firewall, CSI sidecars, absence of direct egress and isolation between the two projects independently. Test a competing attachment on an expendable volume and confirm that a second writer cannot mount it. Record the provider and CSI versions, RuntimeClass, sandbox image, selected worker nodes and independent observations. A declared RuntimeClass or NetworkPolicy alone cannot establish isolation. In particular, [traffic to a Pod's own node](https://kubernetes.io/docs/concepts/services-networking/network-policies/) needs additional controls.
4. Only after independent isolation checks, use a dedicated test controller with its own time-limited evidence record, external fence observer and offline guest. Provide BOXMYAGENT_URL, BOXMYAGENT_API_KEY and BOXMYAGENT_PEER_KEY via a trusted operator environment. Use two administrator keys for different projects on the same test controller. Start with an empty disposable primary namespace and no existing sandboxes. The two projects use the same approved image, RuntimeClass and StorageClass with distinct service accounts. Make the CLI and API server trust the operator's TLS certificates. Set SSL_CERT_FILE for a private controller CA if necessary. Have capacity for three simultaneous 1 GiB test claims. The shared smoke test also selects 1 GiB for each of its workspaces. Allow space for at least three host mirrors, their staging files, recovery reserve and the runtime. Put the CLI on PATH. Use a dedicated checkout with no real secrets. The following command **creates and removes disposable workspaces**. The smoke fixture expects Python 3 in the guest. A missed placement on the second node fails the check. The operator needs to arrange placement through the isolated worker pool.

```sh
BOXMYAGENT_DISPOSABLE_PROJECT=demo python3 -B proof/kubernetes/exercise.py \
  --fixtures "$fixtures" --kubeconfig "$TEST_KUBECONFIG" --context "$TEST_CONTEXT" \
  --namespace boxmyagent-demo --project demo --peer-namespace boxmyagent-peer \
  --provider boxmyagent-controller-demo --runtime boxmyagent-isolated --storage csi-rwop \
  --peer-project peer --peer-provider boxmyagent-controller-peer
```

Before creating any workspace, the exercise verifies the explicit context's API origin and exact CA PEM against the controller cluster fingerprint and checks the admin binding for both projects, including namespace, image and runtime. Use the same API URL and CA bytes on the provider and operator kubeconfig. Kubeconfig plugins never receive BoxMyAgent environment credentials. The harness compares the controller's Pod and claim UIDs with the cluster before launching the shared smoke test, verifies the namespace UID before cleanup and refuses to remove an unrecognized replacement. Inspect orphaned names manually when an operation did not return an ID.

The CLI and bundled Python SDK compare the controller generation with the live Pod label, require a bound volume and verify ReadWriteOncePod on the claim request and status. Cold resume must preserve the claim, volume and generation while rotating the Pod UID and instance. Suspend, resume and cleanup send the original generation as a precondition. A stale precondition requires review of the original identity.

The exercise checks CLI submission, XML collection, watch, pull, incremental transfer, foreign access denial, files-only forks, distinct Pod and claim UIDs, distinct bound volumes, placement, cold resume and cleanup. It does not intentionally sever a real worker or manipulate nodes. Preserve any pending cleanup IDs. Reconcile before trying again.

## Independent release evidence

Use a disposable maintenance window for the remaining infrastructure-specific trials. Keep admission disabled for all actual users until the evidence is complete.

| Trial | Required observation |
| --- | --- |
| Management channel | Validate TLS and API identity, the authenticated Pod UID, agent-only descriptors and safe reconnect. A fresh guest cannot access a provider token. |
| Network | On both workers, record denial against controlled test endpoints representing the peer project, local node, API, resolver, infrastructure and Internet. Check replacement. Reject all public and temporary HTTP requests on this offline provider. |
| Lost acknowledgment | Drop a create acknowledgment and restart the controller. Verify one matching Pod and one claim UID on adoption. Compare execution markers and output cursors before and after reconnect. |
| Worker loss | During a uniquely marked write, isolate an expendable node using the operator's existing fault facility. Block new writers until a trusted runtime observer proves process termination and storage reports detachment. Never treat Pod disappearance as that proof. Keep the command outcome unknown and verify that no duplicate executes. |
| Capacity and cleanup | Reach the project quota. Confirm a useful refusal, cancel an active command and drain a disposable node. Inspect the actual storage backend for verified deletion of temporary volumes and persistence of retained data. Match every observer challenge to its original Pod and claim. |

Use the [Kubernetes provider](../../internal/kube/) test suite for repeatable simulated lifecycle failures. Never publish a synthetic observer response as a live termination record. The scripts intentionally leave the final release decision to the operator who can inspect the runtime and storage system.
