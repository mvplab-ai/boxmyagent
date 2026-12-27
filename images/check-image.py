"""Exercise the packaged guest through its real PID 1 protocol without a controller."""
import argparse
import base64
import json
import os
import secrets
import signal
import subprocess

ENGINE = os.getenv("ENGINE", "docker")
SOURCE = "https://github.com/mvplab-ai/boxmyagent"
SCRIPT = r"""
test "$(id -u):$(id -g)" = 65532:65532
test ! -e /var/run/docker.sock
test "$(pwd)" = /workspace
git --version
python3 -m pip --version
python --version
printf 'def test_cart():\n    assert sum([5, 7]) + 3 == 15\n' > test_cart.py
python3 -m pytest -q test_cart.py
echo 'guest-ok'
"""


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def check(image, version, revision):
    info, = json.loads(subprocess.check_output([ENGINE, "image", "inspect", image], timeout=30))
    config = info["Config"]
    labels = config["Labels"]
    require(config["User"] == "65532:65532" and config["WorkingDir"] == "/workspace" and
            config["Entrypoint"] == ["/usr/local/bin/boxmyagent-guest"], "unexpected guest config")
    require(labels["org.opencontainers.image.source"] == SOURCE and
            labels["org.opencontainers.image.version"] == version and
            labels["org.opencontainers.image.revision"] == revision, "unexpected release metadata")
    name = "boxmyagent-proof-" + secrets.token_hex(8)
    owner = secrets.token_hex(32)
    args = [ENGINE, "run", "-i", "--rm", "--name", name, "--pull=never", "--network=none",
            "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges",
            "--tmpfs=/workspace:rw,mode=1777,size=64m",
            "--tmpfs=/tmp:rw,mode=1777,size=64m", image, owner, "false"]
    with subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as guest:
        def send(kind, **fields):
            guest.stdin.write(json.dumps(dict(Kind=kind, Session="test", **fields)).encode() + b"\n")
            guest.stdin.flush()

        def receive():
            frame = json.loads(guest.stdout.readline())
            require(frame["Session"] == "test", "session mismatch")
            return frame

        try:
            signal.alarm(90)
            send("health")
            require(receive() == dict(Kind="ready", Session="test", Owner=owner), "bad handshake")
            send("exec", Command=dict(ID="cart", Argv=["/bin/sh", "-ec", SCRIPT]))
            send("eof")
            output = bytearray()
            while True:
                frame = receive()
                if frame["Kind"] == "exit":
                    require(frame.get("Exit", 0) == 0 and output.endswith(b"guest-ok\n"), "cart failed")
                    break
                require(frame["Kind"] in ("stdout", "stderr"), "unexpected frame")
                if frame["Kind"] == "stdout":
                    output.extend(base64.b64decode(frame["Data"], validate=True))
            guest.stdin.close()
            require(guest.wait(timeout=15) == 0, "guest did not exit cleanly")
        finally:
            signal.alarm(0)
            if guest.poll() is None:
                subprocess.run([ENGINE, "rm", "-f", name], stdout=subprocess.DEVNULL, timeout=20)
                guest.kill()
    print(output.decode().strip())
    print("PASS", info["Architecture"], version, "non-root guest, offline execution and pytest")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("image")
    parser.add_argument("version")
    parser.add_argument("revision")
    args = parser.parse_args()
    signal.signal(signal.SIGALRM, signal.default_int_handler)
    check(args.image, args.version, args.revision)
