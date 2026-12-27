# Run persistent sandboxes on Kubernetes

Each sandbox gets an offline Pod and its own persistent volume claim. The controller uses the authenticated Kubernetes API to attach to the guest. Developers use the same project key and CLI as on a single host. They never need a kubeconfig.

## Verify a workspace survives a cold resume

Use a disposable project on an already qualified controller. You need Python 3 on the client and in the approved guest, a 1 GiB workspace allowance and permission to create, inspect, execute, suspend, resume and destroy. See the [quickstart](quickstart.md) for authentication.

```sh
boxmyagent --json doctor
boxmyagent list
```

Check that `project` is the intended test project. In `backends`, the `kubernetes` entry should report `available: true`, `egress: false` and only `files` under `fork_modes`. An administrator can also compare the namespace, image, runtime and storage class in the Kubernetes binding with the approved values. That binding is hidden from restricted keys.

```sh
set -eu
receipt=$(boxmyagent --json create --backend kubernetes --disk-mb 1024)
box=$(printf '%s' "$receipt" | python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])')
printf 'Sandbox %s\n' "$box"
boxmyagent exec "$box" -- python3 -c '
from pathlib import Path
Path("result.txt").write_text("before suspend")
'
boxmyagent status "$box"
boxmyagent suspend "$box"
boxmyagent resume "$box"
boxmyagent status "$box"
boxmyagent exec "$box" -- python3 -c '
from pathlib import Path
text = Path("result.txt").read_text()
assert text == "before suspend"
print(text)
'
```

The last command should print `before suspend`. The planned resume starts a fresh Pod using the retained claim. A running interpreter and open sockets do not survive. An operator can verify the Pod UID changed while the claim UID and volume stayed the same.

Remove the example and verify that its ID is absent. If the shell exited early, first inspect the saved ID with `boxmyagent status`. Preserve any failed operation ID for the operator.

```sh
boxmyagent rm "$box"
boxmyagent list
```

## Prepare an isolated cluster

The optional provider runs through the [self-hosted controller](self-host.md). It requires a dedicated worker pool and an independent way to verify that a prior writer has stopped. Set up two disposable projects and two separate Linux workers for qualification. The attachment path must support WebSockets with the `v5.channel.k8s.io` subprotocol.

| Requirement | What the operator should verify |
| --- | --- |
| Kubernetes 1.31 or newer | Restricted Pod Security, ValidatingAdmissionPolicy and the required CEL quantity checks work on this API server. |
| RuntimeClass | The RuntimeClass has a node selector matching at least two Ready, schedulable workers. Its handler runs the reviewed isolation runtime. Check the running sandbox on each node. |
| Guest | Both workers can obtain the same digest-pinned image. Its guest binary matches the controller. UID and GID 10001 can write the workspace. |
| Networking | An enforcing network plugin and host firewall block cross-project, node-local, API, DNS, metadata and external traffic from guests. |
| Storage | The CSI driver enforces `ReadWriteOncePod` and `Delete` reclaim. A second writer is refused. An independent observer can inspect actual attachment and backing volume state. |
| Identity | Each project has one provider identity and workload namespace. Guests have no mounted Kubernetes API token. |

The provider needs get, list, create and delete access for its own Pods and claims, plus get and create on Pod attachment. Keep Secret access, Pod exec, node administration and impersonation out of the provider role. The operator's verification credential is separate.

## Render and install the project policies

From the source checkout, set `GUEST_IMAGE` to the full reviewed registry reference ending in `@sha256:` and 64 lowercase hexadecimal digits. The chart creates project policy, service accounts, RBAC and quota. Supply the runtime, image distribution, firewall, storage driver and observer separately.

```sh
set -eu
proof/kubernetes/validate.sh
helm template demo deploy/helm/boxmyagent-project \
  --namespace boxmyagent-control --set-string "images[0]=$GUEST_IMAGE"
```

Review the rendered objects. For the following commands, set `TEST_KUBECONFIG` and `TEST_CONTEXT` explicitly to a disposable cluster. The control namespace must be trusted. Use fresh workload namespaces. These commands create cluster and namespace resources.

```sh
kubectl --kubeconfig "$TEST_KUBECONFIG" --context "$TEST_CONTEXT" get nodes
for project in demo peer
do
  helm upgrade --install "$project" deploy/helm/boxmyagent-project \
    --kubeconfig "$TEST_KUBECONFIG" --kube-context "$TEST_CONTEXT" \
    --namespace boxmyagent-control --create-namespace \
    --set-string "project=$project" \
    --set-string "workspaceNamespace=boxmyagent-$project" \
    --set-string "providerAccount=boxmyagent-controller-$project" \
    --set-string runtimeClass=boxmyagent-isolated \
    --set-string storageClass=csi-rwop \
    --set-string "images[0]=$GUEST_IMAGE"
done
```

Keep provider credentials withheld while the admission policies and their bindings propagate. Use a separate operator kubeconfig authorized for policy review and service-account impersonation. Export the exact Pod and claim templates from the current build, then run server-side dry runs in each direction.

```sh
fixtures=$(mktemp -d)
BOXMYAGENT_KUBE_TEMPLATE_OUT="$fixtures" BOXMYAGENT_KUBE_TEMPLATE_IMAGE="$GUEST_IMAGE" \
  go test -count=1 -run '^TestRenderTemplates$' ./...
test -s "$fixtures/pod.json"
test -s "$fixtures/pvc.json"
for project in demo peer
do
  other=peer
  if [ "$project" = peer ]; then other=demo; fi
  python3 -B proof/kubernetes/verify.py --fixtures "$fixtures" \
    --kubeconfig "$TEST_KUBECONFIG" --context "$TEST_CONTEXT" \
    --project "$project" --namespace "boxmyagent-$project" \
    --provider "boxmyagent-controller-$project" \
    --peer-project "$other" --peer-namespace "boxmyagent-$other" \
    --peer-provider "boxmyagent-controller-$other" \
    --runtime boxmyagent-isolated --storage csi-rwop
done
```

Expect the approved Pod and claim to pass and altered resources to fail. These checks do not launch a workload. On each node separately, verify actual isolation, a private attachment, a blocked competing writer and positive evidence of volume removal. For node-local traffic, compare firewall drop counters before and after a controlled probe. An earlier accept rule can render a later denial ineffective.

## Connect the controller and the independent observer

Keep a private JSON configuration and short-lived provider token files at mode 0600. Keep the observer directory at mode 0700 outside guest mounts. The controller reads tokens for each request, so rotate them using atomic file replacement. Use one distinct token per project.

| Configuration | Required values |
| --- | --- |
| Top level | `server` as an HTTPS API origin, absolute `ca_file` and `fence_dir` paths, and a `projects` object keyed by project ID |
| Each project | Absolute `token_file`, `namespace`, `runtime_class`, `storage_class` and an `images` array of approved registry digests |
| Review record | `qualified_until` as a future UTC timestamp and `evidence` as the identifier of the actual review |
| Verified controls | `isolation`, `admission`, `private_attach`, `network_policy`, `node_firewall`, `rwop` and `reclaim_delete` |

Each control is a Boolean operator assertion. Set it to true only after observing the corresponding behavior. Use the same image digest in the controller's alias map. Add `--backend kubernetes --kubernetes "$PROVIDER_CONFIG" --images "$IMAGE_MAP"` to the regular TLS server invocation. Leave GPU and outbound networking disabled.

**Fencing prevents two writers from sharing a workspace.** The observer must match the controller's fresh challenge, cluster fingerprint, namespace, object name, generation, Pod UID, claim UID and volume to independent runtime and storage observations. For a stop, verify the prior process tree is gone and the disk detached. For deletion, verify the storage backend reclaimed that exact volume. The disappearance of a Pod or claim alone cannot establish either result.

## Run the two-node exercise

Use distinct, disposable administrator keys for the two projects in `BOXMYAGENT_API_KEY` and `BOXMYAGENT_PEER_KEY`. Set `BOXMYAGENT_URL` to the trusted controller, put the matching CLI on `PATH`, and retain the fixtures from the dry runs. Allow three simultaneous 1 GiB claims in the primary project and room for the controller's file mirrors. Use an empty project and a checkout free of secrets.

```sh
BOXMYAGENT_DISPOSABLE_PROJECT=demo python3 -B proof/kubernetes/exercise.py \
  --fixtures "$fixtures" --kubeconfig "$TEST_KUBECONFIG" --context "$TEST_CONTEXT" \
  --namespace boxmyagent-demo --project demo --provider boxmyagent-controller-demo \
  --peer-namespace boxmyagent-peer --peer-project peer --peer-provider boxmyagent-controller-peer \
  --runtime boxmyagent-isolated --storage csi-rwop
```

This creates real workspaces. Check that the peer cannot read the parent, both workers receive workloads, the file forks use independent claims, and a cold resume preserves the original file. Verify cleanup in the controller, both namespaces and the storage backend. Drain remaining workloads and revoke temporary credentials before removing a test release. Helm retains the workload namespace to protect existing claims.

## Recover from an interrupted command

Keep the original command ID. A reconnect can retrieve a committed file even when the command's exit status is unknown. Inspect the receipt and latest generation before doing anything that might repeat the write. Missing proof or an incomplete export keeps the workspace quarantined. Preserve its journal and storage for [operator review](troubleshooting.md).

In a two-node K3s trial with gVisor and node-local LVM, a control-link interruption dropped 43 packets. The recovered workspace held one copy of the marked write. Across the application and fault tests, the observer confirmed 14 stops with detachment and 11 backing volume removals. Permanent loss of the storage node requires a separate recovery design.
