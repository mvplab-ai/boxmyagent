#!/usr/bin/env python3
"""Run admission and RBAC checks without creating or scheduling any workload."""

import argparse
import base64
import copy
import hashlib
import json
import os
import re
import subprocess
import sys
from pathlib import Path
from urllib.parse import urlsplit


def object_name(project, sandbox):
    return (
        "boxmyagent-"
        + hashlib.sha256((project + "\0" + sandbox).encode()).hexdigest()[:40]
    )


def resources(opts):
    """Take the exact guest and claim fixtures produced by TestRenderTemplates."""
    pod, pvc = [
        json.loads((opts.fixtures / f"{name}.json").read_text())
        for name in ("pod", "pvc")
    ]
    if (
        pod.get("kind") != "Pod"
        or pvc.get("kind") != "PersistentVolumeClaim"
        or any(obj.get("apiVersion") != "v1" for obj in (pod, pvc))
    ):
        raise RuntimeError("require v1 Pod and PersistentVolumeClaim fixtures")
    # The peer drill retargets one reviewed pair. Check its original identity
    # first so remapping cannot hide stale resource names or label keys.
    metadata = pod["metadata"]
    labels = metadata.get("labels", {})
    project = labels.get("boxmyagent.com/project")
    sandbox = labels.get("boxmyagent.com/id")
    if not project or not sandbox or not metadata.get("namespace"):
        raise RuntimeError("missing provider fixture identity")
    original = object_name(project, sandbox)
    claim = pod["spec"]["volumes"][0]["persistentVolumeClaim"]
    for obj in (pod, pvc):
        meta = obj["metadata"]
        tags = meta.get("labels", {})
        if (
            meta.get("name") != original
            or meta.get("namespace") != metadata["namespace"]
            or tags.get("app.kubernetes.io/name") != "boxmyagent"
            or tags.get("boxmyagent.com/project") != project
            or tags.get("boxmyagent.com/id") != sandbox
            or claim.get("claimName") != original
        ):
            raise RuntimeError("mismatched provider fixture identity")
    name = object_name(opts.project, sandbox)
    for obj in (pod, pvc):
        meta = obj["metadata"]
        meta["namespace"] = opts.namespace
        meta["name"] = name
        meta["labels"]["boxmyagent.com/project"] = opts.project
    pod["spec"]["runtimeClassName"] = opts.runtime
    claim["claimName"] = name
    pvc["spec"]["storageClassName"] = opts.storage
    return pod, pvc


def command(opts, *args, identity=None, body=None):
    cmd = [
        "kubectl",
        "--kubeconfig",
        str(opts.kubeconfig),
        "--context",
        opts.context,
        "--request-timeout=8s",
    ]
    if identity:
        cmd += [
            "--as",
            identity,
            "--as-group=system:authenticated",
            "--as-group=system:serviceaccounts",
            "--as-group=system:serviceaccounts:" + identity.split(":")[2],
        ]
    return subprocess.run(
        [*cmd, *args],
        env={
            k: v
            for k, v in os.environ.items()
            if not k.startswith("BOXMYAGENT_")
            and k not in ("KUBECONFIG", "KUBERNETES_MASTER")
        },
        input=json.dumps(body) if body else "",
        text=True,
        capture_output=True,
        timeout=12,
        check=False,
    )


def cluster_fingerprint(opts):
    """Match the provider's API origin and CA, without reading user-auth fields."""
    projection = r'jsonpath={.clusters[0].cluster.server}{"\n"}{.clusters[0].cluster.certificate-authority-data}{"\n"}{.clusters[0].cluster.insecure-skip-tls-verify}'
    result = command(
        opts, "config", "view", "--minify", "--flatten", "--raw", "-o", projection
    )
    if result.returncode:
        raise RuntimeError("could not identify selected kubeconfig context")
    parts = result.stdout.split("\n")
    if len(parts) != 3 or not parts[1] or parts[2] not in ("", "false"):
        raise RuntimeError("selected context needs explicit CA and TLS verification")
    server = parts[0].removesuffix("/")
    u = urlsplit(server)
    if (
        u.scheme != "https"
        or not u.hostname
        or u.username is not None
        or u.query
        or u.fragment
        or u.path
    ):
        raise RuntimeError("expected dedicated Kubernetes API HTTPS origin")
    ca = base64.b64decode(parts[1], validate=True)
    return hashlib.sha256(server.encode() + b"\0" + ca).hexdigest()


def read(opts, *args):
    result = command(opts, "get", *args, "-o", "json")
    if result.returncode:
        raise RuntimeError(
            "cannot inspect " + " ".join(args) + ": " + result.stderr.strip()[:300]
        )
    return json.loads(result.stdout)


def can(opts, account, ns, action, resource, expected):
    kind, _, sub = resource.partition("/")
    args = ["auth", "can-i", action, kind, "--namespace", ns]
    if sub:
        args += ["--subresource", sub]
    response = command(opts, *args, identity=account)
    answer = response.stdout.strip().split(" ", 1)[0]
    if response.returncode != (0 if expected else 1) or answer != (
        "yes" if expected else "no"
    ):
        raise RuntimeError(
            f"unexpected permission or failed check: {account} {ns} {action} {resource}: "
            f"{response.stdout.strip()} {response.stderr.strip()[:180]}"
        )


def provider(opts):
    return f"system:serviceaccount:{opts.control}:{opts.provider}"


def check_rbac(opts):
    workload = f"system:serviceaccount:{opts.namespace}:sandbox-workload"
    for resource in ("pods", "persistentvolumeclaims"):
        for verb in ("get", "list", "create", "delete"):
            can(opts, provider(opts), opts.namespace, verb, resource, True)
        for verb in ("patch", "update", "deletecollection"):
            can(opts, provider(opts), opts.namespace, verb, resource, False)
    for verb in ("get", "create"):
        can(opts, provider(opts), opts.namespace, verb, "pods/attach", True)
    for action, resource in [
        ("get", "secrets"),
        ("list", "secrets"),
        ("get", "pods/log"),
        ("get", "pods/exec"),
        ("create", "pods/exec"),
        ("create", "rolebindings"),
        ("create", "serviceaccounts/token"),
        ("create", "pods/portforward"),
        ("update", "pods/ephemeralcontainers"),
        ("get", "nodes"),
        ("get", "persistentvolumes"),
        ("patch", "networkpolicies"),
        ("get", "configmaps"),
    ]:
        can(opts, provider(opts), opts.namespace, action, resource, False)
    for action, resource in [
        ("get", "secrets"),
        ("create", "pods"),
        ("get", "pods"),
        ("create", "persistentvolumeclaims"),
        ("get", "pods/attach"),
        ("get", "configmaps"),
        ("create", "serviceaccounts/token"),
    ]:
        can(opts, workload, opts.namespace, action, resource, False)
    for resource in ("pods", "persistentvolumeclaims", "pods/attach"):
        for verb in ("get", "create", "delete", "list"):
            can(opts, provider(opts), opts.peer_namespace, verb, resource, False)
    print(
        "PASS scoped provider RBAC, secret and exec denial, workload isolation and cross-project denial",
        flush=True,
    )


def dry(opts, obj, name, allow=False):
    result = command(
        opts,
        "create",
        "--dry-run=server",
        "--validate=strict",
        "--namespace",
        opts.namespace,
        "-f",
        "-",
        "-o",
        "json",
        identity=provider(opts),
        body=obj,
    )
    if allow:
        if result.returncode:
            raise RuntimeError(f"approved {name} refused: {result.stderr[:900]}")
        return json.loads(result.stdout)
    if result.returncode == 0:
        raise RuntimeError(f"unexpected admission: {name}")
    # Neither transport errors nor an unrelated denial count as policy enforcement.
    if (
        ".boxmyagent.com" not in result.stderr or "denied request" not in result.stderr
    ) and 'violates PodSecurity "restricted:' not in result.stderr:
        raise RuntimeError(
            f"no attributable policy rejection for {name}: {result.stderr[:650]}"
        )


def check_admission(opts):
    pod, pvc = resources(opts)
    dry(opts, pvc, "workspace", True)
    dry(opts, pod, "guest", True)
    cases = [
        ("account", "serviceAccountName", "default"),
        ("token mount", "automountServiceAccountToken", True),
        ("runtime", "runtimeClassName", None),
        (
            "extra container",
            "containers",
            [
                *pod["spec"]["containers"],
                dict(pod["spec"]["containers"][0], name="extra"),
            ],
        ),
        ("host network", "hostNetwork", True),
        ("host PID", "hostPID", True),
        ("host IPC", "hostIPC", True),
        (
            "host volume",
            "volumes",
            [
                *pod["spec"]["volumes"],
                {"name": "unexpected", "hostPath": {"path": "/tmp"}},
            ],
        ),
        (
            "unexpected init container",
            "initContainers",
            [dict(pod["spec"]["containers"][0], name="init")],
        ),
        (
            "other claim",
            "volumes.0.persistentVolumeClaim.claimName",
            "foreign-workspace",
        ),
        (
            "extra secret volume",
            "volumes",
            [
                *pod["spec"]["volumes"],
                {"name": "extra", "secret": {"secretName": "private"}},
            ],
        ),
        (
            "token projection",
            "volumes",
            [
                *pod["spec"]["volumes"],
                {
                    "name": "additional",
                    "projected": {
                        "sources": [
                            {
                                "serviceAccountToken": {
                                    "path": "token",
                                    "expirationSeconds": 3600,
                                }
                            }
                        ]
                    },
                },
            ],
        ),
        ("excess tmp", "volumes.1.emptyDir.sizeLimit", "1Gi"),
        ("image", "containers.0.image", "registry.invalid/unreviewed:latest"),
        ("command", "containers.0.command", ["/bin/true"]),
        ("owner", "containers.0.args.0", "a" * 64),
        ("shell tty", "containers.0.tty", True),
        (
            "environment",
            "containers.0.env",
            [
                {
                    "name": "TOKEN",
                    "valueFrom": {"secretKeyRef": {"name": "private", "key": "value"}},
                }
            ],
        ),
        ("envFrom", "containers.0.envFrom", [{"secretRef": {"name": "private"}}]),
        (
            "read-write root",
            "containers.0.securityContext.readOnlyRootFilesystem",
            False,
        ),
        (
            "added capability",
            "containers.0.securityContext.capabilities.add",
            ["NET_BIND_SERVICE"],
        ),
        ("unexpected UID", "securityContext.runAsUser", 10002),
        (
            "privilege escalation",
            "containers.0.securityContext.allowPrivilegeEscalation",
            True,
        ),
        ("unmatched resource limit", "containers.0.resources.requests.cpu", "500m"),
        ("wrong workspace mount", "containers.0.volumeMounts.0.mountPath", "/other"),
    ]
    for name, path, value in cases:
        copy_pod = copy.deepcopy(pod)
        parent = copy_pod["spec"]
        *fields, key = path.split(".")
        for field in fields:
            parent = parent[int(field) if field.isdigit() else field]
        if value is None:
            del parent[key]
        else:
            parent[int(key) if key.isdigit() else key] = value
        dry(opts, copy_pod, name)
    for field, value in [
        ("accessModes", ["ReadWriteOnce"]),
        ("storageClassName", "foreign-class"),
        ("volumeName", "existing-volume"),
        ("dataSource", {"kind": "PersistentVolumeClaim", "name": "foreign"}),
    ]:
        claim = copy.deepcopy(pvc)
        claim["spec"][field] = value
        dry(opts, claim, "claim " + field)
    print(
        f"PASS admitting both approved shapes, rejecting {len(cases) + 4} changes via server dry-run",
        flush=True,
    )


def boundaries(opts):
    if len({opts.namespace, opts.control, opts.peer_namespace}) != 3:
        raise RuntimeError("project, peer and control namespaces must be distinct")
    peer = read(opts, "namespace", opts.peer_namespace)
    peer_project = peer["metadata"].get("labels", {}).get("boxmyagent.com/project")
    if (
        not peer_project
        or peer_project == opts.project
        or peer["metadata"]["name"] != opts.peer_namespace
    ):
        raise RuntimeError("expected a separate, labeled peer project namespace")
    ns = read(opts, "namespace", opts.namespace)
    labels = ns["metadata"]["labels"]
    if (
        ns["metadata"]["name"] != opts.namespace
        or not ns["metadata"].get("uid")
        or labels.get("pod-security.kubernetes.io/enforce") != "restricted"
        or labels.get("boxmyagent.com/project") != opts.project
    ):
        raise RuntimeError(
            "incorrect project or missing Restricted Pod Security enforcement"
        )
    quotas = read(opts, "resourcequota", "boxmyagent-capacity", "-n", opts.namespace)
    expected = {
        "pods",
        "persistentvolumeclaims",
        "requests.cpu",
        "limits.cpu",
        "requests.memory",
        "limits.memory",
        "requests.storage",
        "requests.ephemeral-storage",
        "limits.ephemeral-storage",
    }
    if not expected.issubset(quotas["status"]["hard"]):
        raise RuntimeError("missing effective quotas")
    policies = read(opts, "networkpolicies", "-n", opts.namespace)["items"]
    spec = policies[0]["spec"] if len(policies) == 1 else {}
    if (
        spec.get("podSelector") != {}
        or spec.get("ingress")
        or spec.get("egress")
        or set(spec.get("policyTypes", [])) != {"Ingress", "Egress"}
    ):
        raise RuntimeError("require an exclusive namespace-wide default deny")
    for kind in ("pods", "persistentvolumeclaims"):
        name = f"{opts.namespace}.{kind}.boxmyagent.com"
        policy = read(opts, "validatingadmissionpolicy", name)
        status = policy.get("status", {})
        binding = read(opts, "validatingadmissionpolicybinding", name)["spec"]
        if (
            status.get("observedGeneration") != policy["metadata"]["generation"]
            or status.get("typeChecking", {}).get("expressionWarnings")
            or policy["spec"].get("failurePolicy") != "Fail"
            or binding["policyName"] != name
            or binding.get("validationActions") != ["Deny"]
            or binding["matchResources"].get("namespaceSelector")
            != {"matchLabels": {"kubernetes.io/metadata.name": opts.namespace}}
        ):
            raise RuntimeError("admission enforcement missing or invalid for " + name)
    print(
        "PASS Restricted namespace, effective quotas, exclusive default-deny and admission bindings",
        flush=True,
    )

    return ns["metadata"]["uid"]


def prerequisites(opts):
    errors = []
    runtimes = {
        x["metadata"]["name"]: x
        for x in read(
            opts, "runtimeclasses", "--field-selector", "metadata.name=" + opts.runtime
        )["items"]
    }
    rc = runtimes.get(opts.runtime, {})
    selector = rc.get("scheduling", {}).get("nodeSelector", {})
    if not selector or rc.get("handler") in (
        "runc",
        "runhcs-wcow-process",
        None,
        "boxmyagent-unavailable",
    ):
        errors.append("an isolated runtime with dedicated scheduling")
    workers = [
        n
        for n in (
            read(
                opts, "nodes", "-l", ",".join(k + "=" + v for k, v in selector.items())
            )["items"]
            if selector
            else []
        )
        if not n.get("spec", {}).get("unschedulable")
        and selector
        and all(n["metadata"]["labels"].get(k) == v for k, v in selector.items())
        and any(
            c["type"] == "Ready" and c["status"] == "True"
            for c in n["status"]["conditions"]
        )
    ]
    pool = {n["metadata"]["name"] for n in workers}
    if len(pool) < 2:
        errors.append("two ready selected workers")
    classes = {
        x["metadata"]["name"]: x
        for x in read(
            opts, "storageclasses", "--field-selector", "metadata.name=" + opts.storage
        )["items"]
    }
    storage = classes.get(opts.storage, {})
    drivers = {
        x["metadata"]["name"]
        for x in read(
            opts,
            "csidrivers",
            "--field-selector",
            "metadata.name=" + storage.get("provisioner", "missing"),
        )["items"]
    }
    if (
        storage.get("provisioner") not in drivers
        or storage.get("reclaimPolicy") != "Delete"
    ):
        errors.append("a registered CSI storage class with Delete reclaim")
    if errors:
        raise RuntimeError("unqualified, missing " + ", ".join(errors))
    print(
        "PASS advertised infrastructure only. Still require actual fencing, RWOP, private attachment and network proofs."
    )

    return pool


def validate_options(opts):
    if (
        not opts.context.strip()
        or opts.context.startswith("-")
        or not opts.kubeconfig.is_file()
    ):
        raise ValueError("explicit kubeconfig file and named context required")
    dns = r"[a-z]([a-z0-9-]{0,61}[a-z0-9])?"
    for value in (
        opts.namespace,
        opts.control,
        opts.provider,
        opts.peer_namespace,
        opts.runtime,
        opts.storage,
    ):
        if not re.fullmatch(dns, value):
            raise ValueError("invalid namespace, service account or class")
    if not all(
        name.startswith("boxmyagent-") for name in (opts.namespace, opts.peer_namespace)
    ):
        raise ValueError("use dedicated boxmyagent- namespaces")
    if not re.fullmatch(r"[a-zA-Z0-9]([a-zA-Z0-9._-]{0,61}[a-zA-Z0-9])?", opts.project):
        raise ValueError("invalid project ID")


def parse(args=None, description=__doc__):
    p = argparse.ArgumentParser(description=description)
    p.add_argument("--kubeconfig", type=Path, required=True)
    p.add_argument("--context", required=True)
    p.add_argument("--namespace", default="boxmyagent-demo")
    p.add_argument("--control", default="boxmyagent-control")
    p.add_argument("--provider", default="boxmyagent-controller-demo")
    p.add_argument("--project", default="demo")
    p.add_argument("--peer-namespace", default="boxmyagent-peer")
    p.add_argument(
        "--peer-project",
        default="peer",
        help="expected peer project ID for the live exercise",
    )
    p.add_argument(
        "--peer-provider",
        default="boxmyagent-controller-peer",
        help="peer service account for the live exercise",
    )
    p.add_argument("--runtime", default="boxmyagent-isolated")
    p.add_argument("--storage", default="csi-rwop")
    p.add_argument(
        "--fixtures",
        type=Path,
        required=True,
        help="directory from TestRenderTemplates",
    )
    p.add_argument(
        "--policy-only",
        action="store_true",
        help="test only the project boundary and admission rules",
    )
    opts = p.parse_args(args)
    try:
        validate_options(opts)
    except ValueError as err:
        p.error(str(err))
    return opts


if __name__ == "__main__":
    opts = parse()
    try:
        boundaries(opts)
        check_rbac(opts)
        check_admission(opts)
        if not opts.policy_only:
            prerequisites(opts)
        else:
            print("Policy-only test. No execution qualification.")
    except (RuntimeError, OSError, subprocess.SubprocessError) as exc:
        sys.exit(str(exc))
