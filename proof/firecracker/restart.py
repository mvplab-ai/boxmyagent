"""Run as the designated non-root operator on a disposable KVM qualification host."""
import argparse
import os
from pathlib import Path
import secrets
import socket
import subprocess
import sys
import tempfile
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk/python"))
from boxmyagent import APIError, Client, Operation


def require(condition, why):
    if not condition:
        raise RuntimeError(why)


def main(images, supervisor, live=False, after_release=False):
    live = live or after_release
    require(os.geteuid() != 0, "use the dedicated unprivileged controller UID")
    os.umask(0o077)
    root = Path(tempfile.mkdtemp(prefix="boxmyagent-restart-"))
    print("Private qualification state", root, flush=True)
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        addr = f"127.0.0.1:{listener.getsockname()[1]}"
    options = ["--data", root / "data", "--master-key", root / "key"]
    token = subprocess.check_output(["boxmyagentd", "init", *options], text=True).strip()
    client = Client("http://" + addr, token, timeout=60)

    def launch():
        process = subprocess.Popen(["boxmyagentd", "serve", *options, "--listen", addr, "--dev",
                                    "--backend", "firecracker", "--firecracker-socket", supervisor,
                                    "--images", images, *(["--live-fork"] if live else [])], stdin=subprocess.DEVNULL)
        try:
            for _ in range(300):
                require(process.poll() is None, "controller exited")
                try:
                    if client.request("GET", "/health").ok:
                        return process
                except APIError as exc:
                    if exc.code != "transport_error":
                        raise
                time.sleep(.1)
            raise RuntimeError("readiness timeout")
        except BaseException:
            process.terminate()
            process.wait(timeout=15)
            raise

    server = launch()
    try:
        clean, busy = [client.create(memory_mb=384, disk_mb=256, policy={"lifetime": 240}).wait(60).sandbox_id
                       for _ in range(2)]
        require(client.exec(clean, ["sh", "-ec", "echo committed > receipt"], generation=1).exit_code == 0,
                "first command failed")
        key = secrets.token_hex(12)
        args = ["sh", "-ec", "echo pending >> change; sync change; echo recorded; sleep 55"]
        cmd = client.exec(busy, args, wait=False, generation=1, request_key=key)
        for _ in range(100):
            if any("recorded" in v.get("data", "") for v in cmd.output()["items"]):
                break
            time.sleep(.1)
        else:
            raise RuntimeError("missing execution marker")
        if live:
            fork_key = secrets.token_hex(12)
            path = f"/sandboxes/{busy}/fork"
            body = {"mode": "full", "count": 2}
            receipt = client.request("POST", path, body, generation=1, request_key=fork_key)
            time.sleep(.25)
            pending = client.request("GET", "/operations/" + receipt.operation_id)
            require(pending.state == "running" and "decision" not in pending and len(pending.children) == 2,
                    "missed precommit crash point")
            if after_release:
                ready = Operation(client, receipt.operation_id).wait(50)
                require(ready.state == "succeeded" and ready.decision == "commit"
                        and len(ready.commands) == 2 and all(x.released for x in ready.commands),
                        "no positive release receipts")
        server.kill()
        server.wait(timeout=5)
        started = time.monotonic()
        server = launch()
        latency = time.monotonic() - started
        if live:
            replay = client.request("POST", path, body, generation=1, request_key=fork_key)
            require(replay.operation_id == receipt.operation_id, "fork duplicated after restart")
            if after_release:
                recovered = Operation(client, replay.operation_id).wait(60)
                require(recovered.state == "succeeded" and recovered.commands == ready.commands,
                        "release receipts changed")
                for copy in recovered.commands:
                    box = client.sandbox(copy.sandbox_id)
                    child = client.command(copy.command_id).wait(30)
                    require(box.generation == 1 and box.state == "quarantined"
                            and child.parent_command_id == cmd.id and child.outcome == "unknown"
                            and not child.retry_safe, "unconfirmed child replayed or retired")
                    require(client.lifecycle(box.id, "destroy").wait(60).state == "succeeded",
                            "missing child retirement proof")
                print("PASS release receipts retained, both interrupted children quarantined without replay")
            else:
                aborted = Operation(client, replay.operation_id).wait(60)
                require(aborted.state == "failed" and aborted.decision == "abort"
                        and [x.id for x in aborted.children] == [x.id for x in pending.children]
                        and all(x.state == "destroyed" for x in aborted.children), "unfenced children")
                print("PASS precommit controller death retired both children and preserved the original operation")
        state = client.sandbox(clean)
        require(state.generation == 2 and state.state == "running"
                and client.read_file(clean, "receipt") == b"committed\n", "lost confirmed mirror")
        require(client.exec(clean, ["sh","-ec",'test "$(cat receipt)" = committed'],
                            generation=2).exit_code == 0, "recovered mirror missing inside guest")
        print(f"PASS controller SIGKILL, new microVM and retained clean workspace in {latency:.3f}s", flush=True)
        result = cmd.wait(30)
        require(result.state == "interrupted" and result.outcome == "unknown" and not result.retry_safe,
                "lost interruption outcome")
        require(client.sandbox(busy).state == "quarantined", "unexported mirror incorrectly available")
        require(client.exec(busy, args, wait=False, generation=1, request_key=key).id == cmd.id,
                "duplicate command after restart")
        for target, generation in [(busy, 1), (clean, 2)]:
            reply = client.request("DELETE", "/sandboxes/" + target, generation=generation)
            require(Operation(client, reply.operation_id).wait(60).state=="succeeded", "unconfirmed removal")
        require(not client.request("GET","/sandboxes")["items"], "leaked sandbox")
        print("PASS lost exit held as unknown, unexported generation quarantined, no replay, deletion confirmed")
    finally:
        server.terminate()
        server.wait(timeout=20)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--images", required=True)
    parser.add_argument("--socket", required=True)
    parser.add_argument("--live-fork", action="store_true")
    parser.add_argument("--after-release", action="store_true")
    args = parser.parse_args()
    main(args.images, args.socket, args.live_fork, args.after_release)
