"""Run a reviewed, local guest under rootless runsc without a GPU or Docker daemon.

The caller must supply an immutable image built from trusted sources, the
matching guest executable, and a trusted unpacked runsc release directory.
"""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import subprocess
import tempfile


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def config(owner):
    def tmp(path, size):
        return {"destination": path, "type": "tmpfs", "source": "tmpfs",
                "options": ["nosuid", "nodev", "noexec", "mode=1777", "size="+size]}

    return {
        "ociVersion": "1.1.0", "hostname": "boxmyagent",
        "root": {"path": "rootfs", "readonly": True},
        "process": {
            "terminal": False, "user": {"uid": 65534, "gid": 65534},
            "args": ["/usr/local/bin/boxmyagent-guest", owner, "false"],
            "env": ["HOME=/tmp", "PATH=/usr/local/bin:/usr/bin:/bin"],
            "cwd": "/workspace", "noNewPrivileges": True,
            "capabilities": {k: [] for k in ("bounding", "effective", "permitted",
                                              "inheritable", "ambient")}},
        "mounts": [{"destination": "/proc", "type": "proc", "source": "proc",
                    "options": ["nosuid", "noexec", "nodev"]},
                   {"destination": "/dev", "type": "tmpfs", "source": "tmpfs",
                    "options": ["nosuid", "mode=755", "size=64m"]},
                   tmp("/tmp", "64m"), tmp("/workspace", "64m")],
        "linux": {"namespaces": [{"type": k} for k in ("pid", "network", "ipc", "uts", "mount")]},
    }


def stage(image, binary, directory):
    root = directory / "rootfs"
    root.mkdir(mode=0o755)
    cid = subprocess.check_output(["podman", "create", "--pull=never", "--network=none",
                                   "--entrypoint", "/bin/true", image], text=True).strip()
    require(re.fullmatch("[a-f0-9]{64}", cid), "unexpected container identity")
    try:
        archive = directory / "image.tar"
        subprocess.run(["podman", "export", "--output", archive, cid], check=True)
        subprocess.run(["tar", "--no-same-owner", "--exclude=dev", "-xf", archive,
                        "-C", root], check=True)
    finally:
        subprocess.run(["podman", "rm", cid], check=True, stdout=subprocess.DEVNULL)
    for name in ("proc", "dev", "tmp", "workspace", "usr/local/bin"):
        path = root / name
        require(path.resolve() == path, "untrusted link in image")
        path.mkdir(exist_ok=True, parents=True)
    agent = root / "usr/local/bin/boxmyagent-guest"
    agent.unlink(missing_ok=True)
    agent.write_bytes(binary.read_bytes())
    agent.chmod(0o755)


def exercise(command, env, directory, owner):
    child = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                             env=env, cwd=directory)
    def send(kind, **extra):
        child.stdin.write(json.dumps(dict(Kind=kind, Session=token, **extra)).encode()+b"\n")
        child.stdin.flush()

    def read():
        line = child.stdout.readline(1 << 20)
        require(line, "guest control stream ended")
        response = json.loads(line)
        require(response["Session"] == token, "wrong session")
        return response

    verify = """
import glob, os
from pathlib import Path
assert os.getuid() == 65534
assert 'gvisor' in Path('/proc/version').read_text()
assert not glob.glob('/dev/nvidia*')
assert not Path('/var/run/docker.sock').exists()
assert not Path('/Users').exists()
assert not os.access('/proc/1/fd/0', os.R_OK) and not os.access('/proc/1/fd/1', os.W_OK)
assert all(l.split(':')[0].strip() == 'lo' for l in Path('/proc/net/dev').read_text().splitlines() if ':' in l)
Path('answer').write_text(str(6*7))
print('offline')
raise SystemExit(125)
"""
    try:
        for i, argv in enumerate((["/usr/bin/python3", "-I", "-S", "-c", verify],
                                  ["/bin/cat", "answer"])):
            token = secrets.token_hex(16)
            send("health")
            hello = read()
            require(hello.get("Owner") == owner and hello["Kind"] == "ready", "identity mismatch")
            send("exec", Command={"ID": f"offline_{i}", "Argv": argv})
            send("eof")
            output = b""
            while True:
                message = read()
                if message["Kind"] == "exit":
                    require(message.get("Exit", 0) == (125, 0)[i], "unexpected exit")
                    break
                require(message["Kind"] == "stdout", "unexpected command event")
                output += base64.b64decode(message["Data"], validate=True)
            require(output.strip() == (b"offline", b"42")[i], "guest result mismatch")
    finally:
        child.stdin.close()
        require(child.wait(timeout=10) == 0, "guest stopped abnormally")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--release", required=True, type=Path)
    parser.add_argument("--guest", required=True, type=Path)
    parser.add_argument("--image", required=True)
    args = parser.parse_args()
    require(os.geteuid() != 0, "run as a non-root user")
    require(re.fullmatch("[0-9a-f]{64}", args.image), "provide a reviewed local Podman image ID")
    release = args.release.resolve(strict=True)
    binary = release / "runsc"
    with tempfile.TemporaryDirectory(dir="/var/tmp", prefix="boxmyagent-runsc-") as private:
        folder = Path(private)
        env = {"PATH": "/usr/bin:/bin", "HOME": private,
               "GVISOR_SIDECAR_BINARIES_DIR": str(release / "gvisor-bin")}
        stage(args.image, args.guest, folder)
        owner = secrets.token_hex(32)
        container = "probe-" + secrets.token_hex(8)
        (folder / "config.json").write_text(json.dumps(config(owner)))
        base = [str(binary), "--root="+private+"/state", "--rootless",
                "--platform=systrap", "--network=none"]
        print("runsc SHA256", hashlib.sha256(binary.read_bytes()).hexdigest(), flush=True)
        exercise([*base, "run", "--bundle="+private, container], env, folder, owner)
        state = subprocess.check_output([*base, "list"], cwd=folder, env=env, text=True)
        require(container not in state, "sandbox cleanup pending")
        print("PASS rootless runsc CPU, guest PID 1, no egress, two command sessions, exit 125, result 42")


if __name__ == "__main__":
    main()
