"""Opt-in end-to-end check on an existing, qualified loopback GPU controller."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "sdk/python"))
from boxmyagent import APIError, Client, Operation  # noqa: E402


class Refused(Exception):
    """Only fixed, non-sensitive diagnostics may be printed."""


def check(ok, reason):
    if not ok:
        raise Refused(reason)


def capabilities(health, project):
    check(health.get("ok") is True and health.get("protocol") == "v1"
          and health.get("project") == project and health.get("principal_id"),
          "Wrong project, principal or protocol")
    rows = [b for b in health["backends"] if b.get("name") == "gvisor"]
    check(len(rows) == 1 and rows[0].get("available") is True
          and rows[0].get("isolation") == "runsc", "A qualified gVisor backend is required")
    return rows[0]


def exercise(project, home):
    url = os.environ["BOXMYAGENT_URL"].rstrip("/")
    check(re.fullmatch(r"https?://(127\.0\.0\.1|\[::1\]):[0-9]{1,5}", url),
          "Use an explicit loopback URL and port")
    key, limited = os.environ["BOXMYAGENT_API_KEY"], os.environ["BOXMYAGENT_NO_GPU_KEY"]
    check(key and limited and key != limited, "Two separate test keys are required")
    client, denied = Client(url, key), Client(url, limited)
    env = {k: os.environ[k] for k in ("PATH", "SSL_CERT_FILE", "NODE_EXTRA_CA_CERTS") if k in os.environ}
    env.update(HOME=home, BOXMYAGENT_URL=url, BOXMYAGENT_API_KEY=key)

    def invoke(*args):
        return subprocess.run(args, env=env, cwd=home, stdin=subprocess.DEVNULL,
                              capture_output=True, check=True, timeout=100).stdout

    helper = ROOT / "proof/gpu/service.mts"
    invoke("node", "--check", helper)
    health = json.loads(invoke("boxmyagent", "--json", "doctor"))
    backend = capabilities(health, project)
    check(backend.get("gpu") is True and type(backend.get("gpu_count")) is int
          and backend["gpu_count"] > 0, "No qualified GPU is available")
    check("admin" in (health.get("scopes") or []) or health.get("role") == "owner",
          "Use the disposable project's administrator key")
    other = denied.request("GET", "/health")
    opaque = capabilities(other, project)
    check(other["principal_id"] != health["principal_id"]
          and other.get("organization") == health.get("organization")
          and ({"read", "exec"} <= set(other.get("scopes") or []) or other.get("role") == "runner")
          and opaque.get("gpu") is False and opaque.get("gpu_count") == 0,
          "Expected a separate execution key without GPU access")
    check(client.request("GET", "/sandboxes")["items"] == [], "Use an empty disposable project")

    name = "gpu-check-" + secrets.token_hex(12)
    print("Temporary sandbox name", name, flush=True)
    created = client.request("POST", "/sandboxes", {
        "name": name, "gpu_count": 1, "backend": "gvisor", "memory_mb": 2048,
        "policy": {"network": "none", "lifetime": 300},
    })
    target = created["id"]
    check(re.fullmatch(r"sb_[a-f0-9]{32}", target), "Unexpected creation receipt")
    try:
        op = Operation(client, created["operation_id"]).wait(90)
        check(op.state == "succeeded" and op.sandbox_id == target, "GPU allocation failed")
        box = json.loads(invoke("boxmyagent", "--json", "status", target))
        check(box["id"] == target and box["name"] == name and box["generation"] == 1
              and box["state"] == "running" and box["network"] == "none"
              and box["backend"] == "gvisor" and box["isolation"] == "runsc"
              and box["gpu_count"] == 1, "Unexpected GPU allocation")
        check(denied.sandbox(target).id == target, "Restricted key cannot see the test sandbox")
        try:
            denied.exec(target, ["true"], generation=1, wait=False)
        except APIError as exc:
            check(exc.code == "forbidden", "Unexpected response to the permission check")
        else:
            raise Refused("A non-GPU key was allowed to dispatch")
        check(invoke("node", helper, target) == b"verified\n", "Unexpected TypeScript result")
    finally:
        # Never delete an unrelated sandbox or replacement generation.
        try:
            box = client.sandbox(target)
            check(box.id == target and box.name == name and box.generation == 1, "Ownership changed")
            if box.state != "destroyed":
                result = client.request("DELETE", "/sandboxes/" + target, generation=1)
                check(Operation(client, result.operation_id).wait(90).state == "succeeded", "Delete failed")
                check(client.sandbox(target).state == "destroyed", "Delete unconfirmed")
        except Exception:
            raise Refused("Cleanup unconfirmed. Inspect the temporary sandbox by name.") from None
    print("PASS one offline GPU, non-GPU denial, 128 CUDA results and confirmed cleanup")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-project", required=True)
    options = parser.parse_args()
    try:
        with tempfile.TemporaryDirectory() as directory:
            exercise(options.disposable_project, directory)
    except Refused as exc:
        sys.exit(str(exc))
    except Exception:
        sys.exit("GPU service check failed. Review the private controller and any printed sandbox name.")
