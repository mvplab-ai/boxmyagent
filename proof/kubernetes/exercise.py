#!/usr/bin/env python3
"""Exercise the existing CLI against two disposable, operator-qualified projects.

The script never supplies a Kubernetes credential to BoxMyAgent, signs evidence,
partitions a host, modifies a Kubernetes object directly, or force-deletes it.
"""

import copy
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import NamedTuple

import verify

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "sdk/python"))
from boxmyagent import Client, Operation


class Mount(NamedTuple):
    pod_uid: str
    claim_uid: str
    volume: str
    node: str
    generation: int
    instance: str


def check(condition, failure):
    if not condition:
        raise RuntimeError(failure)


def invoke(env, *args, expected=0):
    proc = subprocess.run(
        ["boxmyagent", "--json", *args],
        env=env,
        cwd=env["HOME"],
        stdin=subprocess.DEVNULL,
        capture_output=True,
        text=True,
        timeout=600,
        check=False,
    )
    check(proc.returncode == expected, f"{args[0]} returned {proc.returncode}")
    return json.loads(proc.stdout)


def binding(opts, env):
    """Fail before creating a sandbox when endpoint or namespace identity drifts."""
    health = invoke(env, "doctor")
    check(health.get("project") == opts.project, "unexpected controller project")
    check(
        "admin" in (health.get("scopes") or []),
        "use a disposable project administrator key",
    )
    check(
        any(
            b.get("name") == "kubernetes"
            and b.get("available") is True
            and b.get("egress") is False
            and b.get("full_fork") is False
            and b.get("fork_modes") == ["files"]
            for b in health.get("backends", [])
        ),
        "requires the offline, files-only Kubernetes backend",
    )
    kube = health.get("kubernetes") or {}
    for key, expected in (
        ("cluster", opts.cluster),
        ("namespace", opts.namespace),
        ("image", opts.image),
        ("runtime_class", opts.runtime),
        ("storage_class", opts.storage),
    ):
        check(
            kube.get(key) == expected, "controller Kubernetes binding mismatch: " + key
        )
    check(verify.cluster_fingerprint(opts) == opts.cluster, "selected cluster changed")
    namespace = verify.read(opts, "namespace", opts.namespace)["metadata"]
    check(
        namespace["uid"] == opts.namespace_uid
        and namespace["labels"].get("boxmyagent.com/project") == opts.project
        and not namespace.get("deletionTimestamp"),
        "project namespace changed or terminating",
    )


def preflight(opts, env):
    opts.namespace_uid = verify.boundaries(opts)
    verify.check_rbac(opts)
    verify.check_admission(opts)
    opts.nodes = verify.prerequisites(opts)
    opts.image = verify.resources(opts)[0]["spec"]["containers"][0]["image"]
    binding(opts, env)


def inventory(opts):
    """Report unexpected resources in the dedicated test namespace without deleting them."""
    names = []
    for kind in ("pods", "persistentvolumeclaims"):
        for item in verify.read(opts, kind, "-n", opts.namespace)["items"]:
            names.append(kind + "/" + item["metadata"]["name"])
    return names


def require_empty(opts):
    items = inventory(opts)
    check(
        not items,
        "expected an empty disposable namespace; inspect " + ", ".join(items[:16]),
    )


def mounted(opts, sandbox):
    check(
        isinstance(sandbox, str) and re.fullmatch(r"sb_[0-9a-f]{32}", sandbox),
        "invalid sandbox ID",
    )

    def find(kind):
        items = verify.read(
            opts, kind, "-n", opts.namespace, "-l", "boxmyagent.com/id=" + sandbox
        )["items"]
        check(len(items) == 1, f"expected one {kind} per active sandbox")
        obj = items[0]
        meta = obj["metadata"]
        check(
            meta.get("name") == verify.object_name(opts.project, sandbox)
            and meta.get("namespace") == opts.namespace
            and meta.get("uid")
            and not meta.get("deletionTimestamp")
            and meta["labels"].get("boxmyagent.com/project") == opts.project
            and meta["labels"].get("boxmyagent.com/id") == sandbox
            and meta["labels"].get("app.kubernetes.io/name") == "boxmyagent",
            "unexpected project, sandbox or resource identity",
        )
        return obj

    pod, claim = find("pods"), find("persistentvolumeclaims")
    labels = pod["metadata"]["labels"]
    generation = labels.get("boxmyagent.com/generation")
    instance = labels.get("boxmyagent.com/instance")
    check(
        isinstance(generation, str) and re.fullmatch(r"[1-9][0-9]*", generation),
        "invalid Pod generation",
    )
    check(isinstance(instance, str) and instance.strip(), "missing Pod instance")
    name = claim["metadata"]["name"]
    check(pod["metadata"]["name"] == name, "pod and claim names diverged")
    check(claim["status"]["phase"] == "Bound", "claim not bound")
    check(
        claim["spec"].get("accessModes")
        == claim["status"].get("accessModes")
        == ["ReadWriteOncePod"],
        "wrong access mode",
    )
    volume = claim["spec"].get("volumeName")
    check(isinstance(volume, str) and volume.strip(), "missing bound volume")
    check(claim["spec"]["storageClassName"] == opts.storage, "wrong storage class")
    check(pod["spec"]["runtimeClassName"] == opts.runtime, "wrong runtime")
    check(pod["status"]["phase"] == "Running", "missing live Pod")
    check(pod["spec"]["nodeName"] in opts.nodes, "unexpected worker placement")
    check(pod["spec"]["automountServiceAccountToken"] is False, "projected API token")
    check(pod["spec"]["containers"][0]["image"] == opts.image, "wrong image")
    volumes = {v["name"]: v for v in pod["spec"]["volumes"]}
    check(
        volumes["workspace"]["persistentVolumeClaim"]["claimName"] == name,
        "foreign claim",
    )
    return Mount(
        pod["metadata"]["uid"],
        claim["metadata"]["uid"],
        volume,
        pod["spec"]["nodeName"],
        int(generation),
        instance,
    )


def confirmed(opts, env, box):
    observed = mounted(opts, box)
    status = invoke(env, "status", box)
    record = status.get("kubernetes") or {}
    check(
        status.get("id") == box
        and status.get("state") == "running"
        and status.get("backend") == "kubernetes"
        and status.get("network") == "none"
        and type(status.get("generation")) is int
        and status["generation"] == observed.generation
        and record.get("pod_uid") == observed.pod_uid
        and record.get("claim_uid") == observed.claim_uid,
        "controller and observed Kubernetes resources disagree",
    )
    return observed


def check_resume(initial, resumed):
    check(
        resumed.generation == initial.generation
        and resumed.claim_uid == initial.claim_uid
        and resumed.volume == initial.volume
        and resumed.pod_uid != initial.pod_uid
        and resumed.instance != initial.instance,
        "cold resume must rotate the Pod and instance while preserving generation and storage",
    )


def transition(env, box, generation, action):
    # CLI lifecycle commands resolve the current generation. This proof must
    # fail on a changed generation even if it occurs after the last observation.
    client = Client(env["BOXMYAGENT_URL"], env["BOXMYAGENT_API_KEY"], timeout=600)
    path = "/sandboxes/" + box
    if action == "delete":
        reply = client.request("DELETE", path, generation=generation)
    else:
        reply = client.request("POST", path + "/" + action, {}, generation=generation)
    operation = Operation(client, reply["operation_id"])
    result = operation.wait(600)
    check(
        result.get("state") == "succeeded"
        and result.get("operation_id") == operation.id
        and result.get("sandbox_id") == box
        and type(result.get("generation")) is int
        and result.get("generation") == generation,
        "unconfirmed sandbox " + action,
    )


def cleanup(opts, env, created):
    pending = []
    for box in reversed(created):
        try:
            binding(opts, env)
            check(
                confirmed(opts, env, box) == created[box],
                "resource changed before cleanup",
            )
            transition(env, box, created[box].generation, "delete")
        except (
            OSError,
            subprocess.SubprocessError,
            ValueError,
            RuntimeError,
            KeyError,
        ):
            pending.append(box)
    # Lost creation replies and partial fork failures have no proven identity.
    # Do not attempt to adopt or remove anything using an inventory diff.
    unknown = inventory(opts)
    check(
        not pending and not unknown,
        "quarantine and inspect cleanup: " + ", ".join([*pending, *unknown][:16]),
    )


def run(opts):
    check(not opts.policy_only, "cannot bypass the infrastructure check")
    check(
        os.getenv("BOXMYAGENT_DISPOSABLE_PROJECT") == opts.project,
        "set BOXMYAGENT_DISPOSABLE_PROJECT only for a disposable test project",
    )
    peer_key = os.environ["BOXMYAGENT_PEER_KEY"]
    check(
        os.environ["BOXMYAGENT_API_KEY"].strip()
        and peer_key.strip()
        and os.environ["BOXMYAGENT_API_KEY"] != peer_key,
        "two distinct project credentials required",
    )
    check(os.environ["BOXMYAGENT_URL"].strip(), "explicit controller URL required")
    verify.validate_options(opts)
    check(
        shutil.which("boxmyagent") is not None, "put the tested boxmyagent binary on PATH"
    )
    other = copy.copy(opts)
    other.project, other.peer_project = opts.peer_project, opts.project
    other.namespace, other.peer_namespace = opts.peer_namespace, opts.namespace
    other.provider, other.peer_provider = opts.peer_provider, opts.provider
    verify.validate_options(other)
    check(
        opts.project != other.project and opts.provider != other.provider,
        "distinct projects and controller accounts required",
    )
    opts.cluster = other.cluster = verify.cluster_fingerprint(opts)
    with tempfile.TemporaryDirectory(prefix="boxmyagent-accept-") as tmp:
        env = {k: os.environ[k] for k in ("PATH", "BOXMYAGENT_URL", "BOXMYAGENT_API_KEY")}
        env.update(
            HOME=tmp, XDG_CONFIG_HOME=tmp + "/config", BOXMYAGENT_SMOKE_DISK_MB="1024"
        )
        if os.environ.get("SSL_CERT_FILE"):
            env["SSL_CERT_FILE"] = os.environ["SSL_CERT_FILE"]
        peer = dict(env, BOXMYAGENT_API_KEY=peer_key)
        preflight(other, peer)
        preflight(opts, env)
        require_empty(opts)
        check(invoke(env, "list").get("items") == [], "use a clean disposable project")
        created = {}

        def remember(receipt):
            box = receipt["id"]
            check(box not in created, "duplicate sandbox ID")
            mount = confirmed(opts, env, box)
            check(
                type(receipt.get("generation")) is int
                and receipt["generation"] == mount.generation,
                "sandbox generation changed after creation",
            )
            created[box] = mount
            return box

        try:
            parent = remember(
                invoke(env, "create", "--backend", "kubernetes", "--disk-mb", "1024")
            )
            initial = created[parent]
            check(
                invoke(peer, "status", parent, expected=125)["error"]["code"]
                in ("not_found", "forbidden"),
                "foreign project returned unexpected metadata",
            )
            invoke(
                env,
                "exec",
                parent,
                "--",
                "python3",
                "-c",
                "from pathlib import Path; assert not Path('/var/run/secrets/kubernetes.io').exists(); "
                "Path('branch').write_text('parent')",
            )
            check(
                invoke(env, "fork", parent, "--mode", "full", expected=125)["error"][
                    "code"
                ]
                == "unsupported_fork",
                "full fork accepted",
            )
            result = invoke(env, "fork", parent, "--mode", "files", "--count", "2")
            for child in result["children"]:
                remember(child)
            check(len(set(created)) == 3, "expected independent children")
            active = list(created.values())
            for field in ("pod_uid", "claim_uid", "volume", "instance"):
                check(
                    len({getattr(v, field) for v in active}) == 3,
                    "shared Kubernetes " + field,
                )
            check(
                len({v.node for v in active}) >= 2,
                "two-node coverage missing, adjust pool placement",
            )
            for child in list(created)[1:]:
                check(invoke(env, "status", child)["network"] == "none", "child online")
                invoke(
                    env,
                    "exec",
                    child,
                    "--",
                    "python3",
                    "-c",
                    "import sys; from pathlib import Path; p=Path('branch'); "
                    "assert p.read_text()=='parent'; p.write_text(sys.argv[1])",
                    child,
                )
            for box in created:
                invoke(
                    env,
                    "exec",
                    box,
                    "--",
                    "python3",
                    "-c",
                    "import sys; from pathlib import Path; assert Path('branch').read_text()==sys.argv[1]",
                    "parent" if box == parent else box,
                )
            check(
                confirmed(opts, env, parent) == initial,
                "parent changed before suspend",
            )
            transition(env, parent, initial.generation, "suspend")
            transition(env, parent, initial.generation, "resume")
            resumed = confirmed(opts, env, parent)
            check_resume(initial, resumed)
            created[parent] = resumed
            invoke(
                env,
                "exec",
                parent,
                "--",
                "python3",
                "-c",
                "from pathlib import Path; assert Path('branch').read_text()=='parent'",
            )
        finally:
            cleanup(opts, env, created)
        binding(opts, env)
        require_empty(opts)
        try:
            subprocess.run(
                ["sh", str(ROOT / "examples/smoke.sh")],
                env=env,
                cwd=tmp,
                check=True,
                timeout=1200,
            )
        finally:
            require_empty(opts)
    print(
        "PASS application workflow, two-node placement, independent volumes, cold resume and cleanup"
    )
    print(
        "Separate firewall, handler, storage reclaim and partition evidence still required."
    )


if __name__ == "__main__":
    try:
        run(verify.parse(description=__doc__))
    except (
        KeyError,
        ValueError,
        OSError,
        RuntimeError,
        subprocess.SubprocessError,
    ) as err:
        sys.exit(str(err))
