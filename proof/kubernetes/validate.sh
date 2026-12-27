#!/bin/sh
# Offline validation. No kubeconfig or cluster permissions are required.
set -eu
cd "$(dirname "$0")/../.."
chart=deploy/helm/boxmyagent-project
image=registry.invalid/guest@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa
helm lint --strict "$chart"
helm template demo "$chart" -n boxmyagent-control --kube-version 1.31.0 --set-string "images[0]=$image" >/dev/null
manifest=$(helm template demo "$chart" -n boxmyagent-control --kube-version 1.37.0 --set-string "images[0]=$image")
# A syntactically valid chart can still have different identities from the
# provider. Check the rendered policy and binding names, not just Helm lint.
for expected in \
    'policyName: boxmyagent-demo.pods.boxmyagent.com' \
    'policyName: boxmyagent-demo.persistentvolumeclaims.boxmyagent.com' \
    'system:serviceaccount:boxmyagent-control:boxmyagent-controller-demo' \
    'boxmyagent.com/project: "demo"' \
    "object.metadata.name.matches('^boxmyagent-[0-9a-f]{40}$')" \
    "object.metadata.labels['boxmyagent.com/project']" \
    "object.metadata.labels['boxmyagent.com/id']" \
    "object.metadata.labels['boxmyagent.com/generation']" \
    "object.metadata.labels['boxmyagent.com/instance']" \
    "object.metadata.annotations['boxmyagent.com/owner']" \
    "variables.guest.command == ['/usr/local/bin/boxmyagent-guest']" \
    "variables.guest.env[0].name == 'BOXMYAGENT_POD_UID'"; do
    if ! printf '%s\n' "$manifest" | grep -Fq -- "$expected"; then
        echo "Missing deployment identity in rendered chart: $expected" >&2
        exit 1
    fi
done
reject() {
    if helm template demo "$chart" "$@" >/dev/null 2>&1; then
        echo "Invalid chart values were accepted: $*" >&2
        exit 1
    fi
}
reject --kube-version 1.29.0
reject --set-string 'images[0]=registry.invalid/guest:latest'
reject --set-string workspaceNamespace=kube-system
reject --set-string runtimeClass=../../invalid
reject --set quota.sandboxes=0
reject --set quota.memoryMi=0
reject -n boxmyagent-demo
echo 'PASS Helm render on 1.31 and 1.37, seven unsafe or unsupported settings refused'
