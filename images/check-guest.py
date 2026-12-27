"""Exercise the guest as a real, non-root namespace init without Docker."""
import base64
import json
from pathlib import Path
import subprocess
import sys
import tempfile

guest = str(Path(sys.argv[1]).resolve(strict=True))
owner = "e" * 64
with tempfile.TemporaryDirectory() as workspace:
    args = [
        "unshare", "--user", "--map-current-user", "--net", "/usr/bin/bwrap",
        "--die-with-parent", "--unshare-pid", "--as-pid-1", "--unshare-user",
        "--disable-userns", "--unshare-ipc", "--unshare-uts", "--cap-drop", "ALL",
        "--ro-bind", "/usr/bin", "/usr/bin", "--ro-bind", "/usr/lib", "/usr/lib",
        "--ro-bind-try", "/usr/lib64", "/usr/lib64", "--symlink", "usr/lib", "/lib",
        "--symlink", "usr/lib64", "/lib64", "--symlink", "usr/bin", "/bin",
        "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--new-session",
        "--bind", workspace, "/workspace", "--chdir", "/workspace", "--clearenv",
        "--setenv", "PATH", "/usr/bin:/bin", "--ro-bind", guest, "/guest",
        "--", "/guest", owner, "false",
    ]
    with subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as agent:
        def send(kind, **kwargs):
            msg = dict(Kind=kind, Session=token, **kwargs)
            agent.stdin.write(json.dumps(msg).encode() + b"\n")
            agent.stdin.flush()

        def read():
            raw = agent.stdout.readline()
            assert raw, "unexpected guest EOF"
            msg = json.loads(raw)
            assert msg["Session"] == token
            return msg

        for index, script in enumerate([
            "test ! -r /proc/1/fd/0 && test ! -w /proc/1/fd/1 || exit 2; "
            "echo data > file; setsid sh -c 'sleep 4; touch leaked' >/dev/null 2>&1 & "
            "printf '{\"Kind\":\"exit\"}'; exit 125",
            "test -t 0 && test -t 1 && cat file",
            "sleep 4; test ! -e leaked && cat",
        ]):
            token = f"s{index}"
            send("health")
            assert read() == {"Kind": "ready", "Session": token, "Owner": owner}
            command = dict(ID=f"cmd{index}", Argv=["/bin/sh", "-c", script],
                           Terminal=index == 1)
            send("exec", Command=command)
            if index == 2:
                send("input", Data=base64.b64encode(b"input").decode())
            send("eof")
            output = b""
            while True:
                result = read()
                if result["Kind"] == "exit":
                    assert result.get("Exit", 0) == (125 if index == 0 else 0), result
                    break
                assert result["Kind"] == "stdout", result
                output += base64.b64decode(result["Data"])
            assert output.strip() == [b'{"Kind":"exit"}', b"data", b"input"][index], output
        token = "duplicate"
        send("health")
        assert read()["Kind"] == "ready"
        send("exec", Command=command)
        assert agent.wait(timeout=5) != 0
print("PASS guest PID1 channel, descriptor isolation, PTY, stdin, exit 125, descendants, duplicate rejection")
