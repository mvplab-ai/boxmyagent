#!/bin/sh
# Disposable admission tests. --guests adds two trusted transport fixtures.
set -eu
umask 077
cd "$(dirname "$0")/../.."
case "$*" in
    ""|--guests) ;;
    *) echo 'usage: kind.sh [--guests]' >&2; exit 2 ;;
esac
proof/kubernetes/validate.sh
dir=$(mktemp -d /tmp/boxmyagent-kind.XXXXXXXX)
export KUBECONFIG="$dir/config"
name="boxmyagent-test-$(openssl rand -hex 8)"
context="kind-$name"
image=registry.invalid/guest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
export KIND_EXPERIMENTAL_PROVIDER="${KIND_EXPERIMENTAL_PROVIDER:-podman}"
cleanup() {
    if ! kind delete cluster --name "$name" --kubeconfig "$KUBECONFIG"; then
        echo "Inspect the disposable cluster $name with kubeconfig $KUBECONFIG" >&2
        return 1
    fi
    case "$dir" in /tmp/boxmyagent-kind.????????) rm -rf -- "$dir";; esac
}
trap cleanup EXIT
trap 'exit 130' INT HUP TERM
mkdir "$dir/fixtures"
BOXMYAGENT_KUBE_TEMPLATE_OUT="$dir/fixtures" go test -count=1 -run '^TestRenderTemplates$' ./internal/kube
cat > "$dir/nodes.yaml" <<'NODES'
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
networking:
  apiServerAddress: "127.0.0.1"
nodes:
- role: control-plane
NODES
if [ "${1:-}" = --guests ]; then
    printf '%s\n' '- role: worker' '- role: worker' >> "$dir/nodes.yaml"
fi
kind create cluster --name "$name" --kubeconfig "$KUBECONFIG" --config "$dir/nodes.yaml" --wait 120s
test "$(kubectl config current-context)" = "$context"
kubectl get nodes -o custom-columns='STATUS:.status.conditions[-1].status,VERSION:.status.nodeInfo.kubeletVersion'
# This handler intentionally does not exist. It is only a schema fixture so
# the API server can apply the complete RuntimeClass admission chain.
kubectl create -f - <<'CLASS'
apiVersion: node.k8s.io/v1
kind: RuntimeClass
metadata:
  name: boxmyagent-isolated
handler: boxmyagent-unavailable
CLASS
helm install demo deploy/helm/boxmyagent-project -n boxmyagent-control --create-namespace \
    --set-string "images[0]=$image"
helm install peer deploy/helm/boxmyagent-project -n boxmyagent-control \
    --set-string project=peer --set-string workspaceNamespace=boxmyagent-peer \
    --set-string providerAccount=boxmyagent-controller-peer --set-string "images[0]=$image"
for ns in boxmyagent-demo boxmyagent-peer; do
    for kind in pods persistentvolumeclaims; do
        kubectl wait --for=jsonpath='{.status.observedGeneration}'=1 --timeout=45s \
            "validatingadmissionpolicy/$ns.$kind.boxmyagent.com"
    done
    kubectl wait --for=jsonpath='{.status.hard.pods}'=8 --timeout=45s \
        -n "$ns" resourcequota/boxmyagent-capacity
done
python3 -B proof/kubernetes/verify.py --policy-only --kubeconfig "$KUBECONFIG" --context "$context" \
    --namespace boxmyagent-peer --project peer --provider boxmyagent-controller-peer \
    --peer-namespace boxmyagent-demo --fixtures "$dir/fixtures"
if python3 -B proof/kubernetes/verify.py --kubeconfig "$KUBECONFIG" --context "$context" \
    --fixtures "$dir/fixtures" > "$dir/check" 2>&1; then
    echo 'ERROR unqualified cluster accepted' >&2
    exit 1
fi
cat "$dir/check"
grep -q '^unqualified, missing an isolated runtime with dedicated scheduling, two ready selected workers, a registered CSI storage class with Delete reclaim' "$dir/check"
for ns in boxmyagent-demo boxmyagent-peer; do
    test -z "$(kubectl get pods,persistentvolumeclaims -n "$ns" -o name)"
done
echo 'PASS no sandbox Pods or claims created, infrastructure gate refused this cluster'

if [ "${1:-}" = --guests ]; then
    python3 -B proof/kubernetes/kind_guests.py "$dir" "$name"
fi
