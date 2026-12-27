"""Two trusted guest transport fixtures, only inside kind.sh's disposable cluster."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys


def run(*args, data=None, limit=120):
    return subprocess.run(
        args, input=data, stdout=subprocess.PIPE, check=True, timeout=limit
    ).stdout


def check_retained(pod, volume, expected):
    """A different, read-only Pod checks the disk without a controller upload."""
    ns = pod["metadata"]["namespace"]
    cmd = ["kubectl", "-n", ns]
    run(*cmd, "delete", "pod/guest", "--timeout=45s", "--wait=true")
    pod["metadata"]["name"] = "reader"
    container = pod["spec"]["containers"][0]
    container["volumeMounts"][0]["readOnly"] = True
    container.update(command=["/bin/sh"], stdin=False, args=[
        "-ec", 'cd /workspace; test -x input; sha256sum input receipt once',
    ])
    run(*cmd, "create", "-f", "-", data=json.dumps(pod).encode())
    run(*cmd, "wait", "--for=jsonpath={.status.phase}=Succeeded", "pod/reader", "--timeout=45s")
    actual = run(*cmd, "logs", "reader").decode().splitlines()
    want = [hashlib.sha256(content).hexdigest() + "  " + path
            for path, content in (("input", b"sample\n" * 18000), ("receipt", expected), ("once", expected))]
    if actual != want:
        raise RuntimeError("retained workspace or original receipts changed")
    run(*cmd, "delete", "pod/reader", "pvc/workspace", "--timeout=45s", "--wait=true")
    run("kubectl", "wait", "--for=delete", "pv/" + volume, "--timeout=45s")
    if run(*cmd, "get", "pods,pvc", "-o", "name"):
        raise RuntimeError("unexpected remaining objects")
    print("PASS", ns, "read-only remount, input hash, executable bit, receipt and volume removal")


def prepare(directory, name):
    # Refuse an unrelated cluster even if this helper is invoked directly.
    if (not re.fullmatch(r"boxmyagent-test-[0-9a-f]{16}", name)
            or not re.fullmatch(r"/tmp/boxmyagent-kind\.[a-zA-Z0-9]{8}", str(directory))
            or os.environ.get("KUBECONFIG") != str(directory / "config")
            or os.environ.get("KIND_EXPERIMENTAL_PROVIDER") != "podman"
            or run("kubectl", "config", "current-context").decode().strip() != "kind-" + name):
        raise RuntimeError("requires the private kind.sh Podman fixture")
    config = json.loads(run("kubectl", "config", "view", "--minify", "--raw",
                            "-o", "jsonpath={.clusters[0].cluster}"))
    if not re.fullmatch(r"https://127\.0\.0\.1:[0-9]+", config["server"]):
        raise RuntimeError("expected loopback API")
    (directory / "ca.pem").write_bytes(base64.b64decode(config["certificate-authority-data"], validate=True))
    nodes = [name + "-worker", name + "-worker2"]
    run("kubectl", "wait", "--for=condition=Ready", "--timeout=90s",
        *["node/" + node for node in nodes])
    image = "localhost/boxmyagent-guest:" + name
    build = directory / "build"
    build.mkdir()
    subprocess.run(["go", "build", "-buildvcs=false", "-trimpath", "-o",
                    build / "guest", "./cmd/guest"], check=True, timeout=120,
                   env=dict(os.environ, GOOS="linux", CGO_ENABLED="0", GOPROXY="off"))
    # kind.sh keeps credentials at 0600. Only the guest executable must be
    # runnable by the non-root container user after COPY.
    (build / "guest").chmod(0o755)
    (build / "Containerfile").write_text(
        "FROM docker.io/library/ubuntu:24.04\n"
        "COPY guest /usr/local/bin/boxmyagent-guest\nUSER 10001:10001\n"
    )
    archive = directory / "guest.tar"
    run("podman", "build", "--pull=never", "--network=none", "-t", image, build)
    try:
        run("podman", "save", "--format", "docker-archive", "-o", archive, image)
        run("kind", "load", "image-archive", archive, "--name", name, "--nodes", ",".join(nodes))
    finally:
        run("podman", "image", "rm", "--no-prune", image)

    storage = json.loads(run("kubectl", "get", "storageclass", "standard", "-o", "json"))
    if (storage["provisioner"] != "rancher.io/local-path" or storage["reclaimPolicy"] != "Delete"
            or storage["volumeBindingMode"] != "WaitForFirstConsumer"):
        raise RuntimeError("requires disposable kind local-path storage")
    workspaces = {}
    for index, node in enumerate(nodes):
        ns = "guest-check-" + str(index)
        run("kubectl", "create", "namespace", ns)
        run("kubectl", "label", "namespace", ns, "pod-security.kubernetes.io/enforce=restricted")
        cmd = ["kubectl", "-n", ns]
        for sa in ("sandbox-workload", "test-driver"):
            run(*cmd, "create", "serviceaccount", sa)
        run(*cmd, "create", "role", "driver", "--resource=pods/attach", "--verb=get,create")
        run(*cmd, "create", "rolebinding", "driver", "--role=driver", "--serviceaccount=" + ns + ":test-driver")
        (directory / ns).write_bytes(run(*cmd, "create", "token", "test-driver", "--duration=10m"))
        pod = json.loads((directory / "fixtures/pod.json").read_bytes())
        spec = pod["spec"]
        # kind provides local RWO only. Never attest to CSI, RWOP or an
        # isolated runtime in this transport and persistence fixture.
        del spec["runtimeClassName"]
        claim = json.loads((directory / "fixtures/pvc.json").read_bytes())
        claim["metadata"] = {"name": "workspace", "namespace": ns}
        claim["spec"].update(storageClassName="standard", accessModes=["ReadWriteOnce"])
        run(*cmd, "create", "-f", "-", data=json.dumps(claim).encode())
        spec["volumes"][0]["persistentVolumeClaim"]["claimName"] = "workspace"
        spec["nodeSelector"] = {"kubernetes.io/hostname": node}
        spec["terminationGracePeriodSeconds"] = 1
        owner = secrets.token_hex(32)
        spec["containers"][0].update(image=image, imagePullPolicy="Never", args=[owner, "false"])
        pod["metadata"] = {"name": "guest", "namespace": ns}
        run(*cmd, "create", "-f", "-", data=json.dumps(pod).encode())
        try:
            run(*cmd, "wait", "--for=condition=Ready", "pod/guest", "--timeout=45s")
        except subprocess.CalledProcessError:
            subprocess.run([*cmd, "get", "events", "--field-selector=type=Warning"], timeout=15)
            raise
        subprocess.run([*cmd, "get", "pods", "-o", "wide"], check=True, timeout=15)
        status = json.loads(run(*cmd, "get", "pod/guest", "-o", "json"))
        if status["spec"]["nodeName"] != node or status["status"]["containerStatuses"][0]["restartCount"]:
            raise RuntimeError("guest node mismatch or unexpected restart")
        volume = run(*cmd, "get", "pvc/workspace", "-o", "jsonpath={.spec.volumeName}").decode()
        if not volume or volume in workspaces:
            raise RuntimeError("expected independent bound volumes")
        workspaces[volume] = pod
        (directory / (ns + ".json")).write_text(json.dumps({
            "Owner": owner, "Namespace": ns, "Name": "guest", "PodUID": status["metadata"]["uid"],
        }))
    subprocess.run(["go", "test", "-count=1", "-v", "-run", "^TestKindGuestStreams$",
                    "-timeout=90s", "./internal/kube"], check=True, timeout=130,
                   env=dict(os.environ, KUBECONFIG="", BOXMYAGENT_KIND_DIR=str(directory),
                            BOXMYAGENT_KIND_SERVER=config["server"]))
    expected = b""
    for volume, pod in workspaces.items():
        expected += pod["metadata"]["namespace"].encode() + b"\n"
        check_retained(pod, volume, expected)
    print("PASS two local workers and independent RWO volumes. No CSI or production qualification.")


if __name__ == "__main__":
    prepare(Path(sys.argv[1]), sys.argv[2])
