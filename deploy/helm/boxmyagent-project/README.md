# BoxMyAgent project boundary

This optional Helm chart installs the policy and identity boundary for **one** Kubernetes project. Use a dedicated, empty namespace for each project and a trusted control namespace for Helm state and controller service accounts. The chart creates no guest Pod, workspace, RuntimeClass, driver, external endpoint or persistent credential.

Use Kubernetes 1.31 or newer with [ValidatingAdmissionPolicy](https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/), the [CEL quantity library](https://kubernetes.io/docs/reference/using-api/cel/), [Restricted Pod Security](https://kubernetes.io/docs/concepts/security/pod-security-standards/) and an enforcing network plugin. Validate your exact API server before issuing credentials. The chart uses the runtime's [scheduling rules](https://kubernetes.io/docs/concepts/containers/runtime-class/) for the isolated worker pool.

## Prepare an installation

A cluster administrator supplies the runtime and its isolated handler, dedicated worker pool, CSI volume driver, node-level firewall, trusted image and platform-specific termination and disk-detachment observer. Verify actual [ReadWriteOncePod support](https://kubernetes.io/docs/concepts/storage/persistent-volumes/#access-modes) and a Delete reclaim policy. The workload service account has no image-pull credentials. Use preloaded images or a trusted node credential provider. The [network policy](https://kubernetes.io/docs/concepts/services-networking/network-policies/) is an exclusive default deny. Node-local traffic requires separate host controls. Check the rendered rules against any additional admission webhooks or namespace automation.

Render without contacting the cluster from the repository's Go module root. Set `GUEST_IMAGE` to a reviewed full repository digest such as `registry.example.org/team/guest@sha256:…` using all 64 hexadecimal digits.

```sh
proof/kubernetes/validate.sh
helm template demo deploy/helm/boxmyagent-project --namespace boxmyagent-control \
  --set-string "images[0]=$GUEST_IMAGE"
```

After operator review, install on a dedicated test cluster with explicit context and kubeconfig. Change the account, release, project and workload namespace on each additional installation. The provider account must be unique per project. Protect the control namespace from untrusted workloads.

```sh
helm upgrade --install demo deploy/helm/boxmyagent-project \
  --kubeconfig "$TEST_KUBECONFIG" --kube-context "$TEST_CONTEXT" \
  --namespace boxmyagent-control --create-namespace \
  --set-string project=demo --set-string workspaceNamespace=boxmyagent-demo \
  --set-string providerAccount=boxmyagent-controller-demo \
  --set-string runtimeClass=boxmyagent-isolated --set-string storageClass=csi-rwop \
  --set-string "images[0]=$GUEST_IMAGE"
```

An empty approved-image list denies creation of both Pods and claims. Keep the provider credential unavailable until both admission policies have observed the latest generation and their bindings and role restrictions pass the [verification suite](../../../proof/kubernetes/README.md). Kubernetes applies release objects separately. Drain and revoke access before chart changes or uninstall. The namespace has Helm's keep annotation to reduce the risk of unintended volume deletion. Never leave running workloads or claims in an unmanaged namespace.

## Enforced contracts

- The provider can create, get, list and delete Pods and claims in this project. It can attach to Pods. It cannot execute arbitrary commands via the Kubernetes API, read Secrets, change roles or administer nodes. Prevent broader privileges through inherited cluster roles.
- The policy binds creation to the provider's authenticated service account. It verifies ownership labels, guest digest, command, UID field, security context, resource requests and limits, one matching claim, and bounded scratch space. The provider also verifies returned UIDs and admitted specs. The Pod and claim share the provider's deterministic name.
- Each guest receives only its own Pod UID via the downward API. The workload service account has no RoleBinding and no mounted API token. The policy refuses additional environment sources, containers, capabilities and unauthorized volumes. Keep privileged mutating admissions and third-party sidecars outside this namespace.
- The chart and provider currently support offline work only. Never add an allow-all policy to make attachment work. The guest channel travels via the authenticated Kubernetes API. If node isolation or private attachment cannot be demonstrated, keep the project disabled.
