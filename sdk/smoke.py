"""Run against a disposable local boxmyagent project using an administrator key."""
import contextlib
import datetime as dt
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import uuid
import xml.etree.ElementTree as ET

ROOT = Path(__file__).resolve().parent
sys.path.insert(0, str(ROOT / "python"))
from boxmyagent import Client  # noqa: E402


def check(condition, message):
    if not condition:
        raise RuntimeError(message)


def call_mcp(token, session, *calls):
    frames = [
        {"jsonrpc": "2.0", "id": 0, "method": "initialize",
         "params": {"protocolVersion": "2025-11-25", "capabilities": {},
                    "clientInfo": {"name": "boxmyagent-smoke", "version": "1"}}},
        {"jsonrpc": "2.0", "method": "notifications/initialized"},
    ]
    for i, (tool, args) in enumerate(calls, 1):
        frames.append({"jsonrpc": "2.0", "id": i, "method": "tools/call",
                       "params": {"name": tool, "arguments": args}})
    p = subprocess.run(["boxmyagent", "mcp"], check=True, timeout=60, capture_output=True, text=True,
                       input="".join(json.dumps(frame) + "\n" for frame in frames),
                       env=dict(os.environ, BOXMYAGENT_API_KEY=token, BOXMYAGENT_SESSION_ID=session))
    check(token not in p.stdout + p.stderr, "MCP exposed the key")
    replies = [json.loads(line) for line in p.stdout.splitlines()]
    check(len(replies) == len(calls) + 1, "unexpected number of MCP replies")
    return replies[1:]


def check_report(client):
    with tempfile.TemporaryDirectory() as tmp:
        src = Path(tmp) / "source"
        shutil.copytree(ROOT.parent / "examples/first-run", src,
                        ignore=shutil.ignore_patterns("__pycache__", "reports"))
        (src / ".env").write_text("SYNTHETIC=must-not-upload\n")
        run = client.runs.submit(source=src, argv=["python3", "-B", "run_tests.py"],
                                 collect=["reports/tests.xml"], exact=True)
        result = client.runs.get(run.id).wait(60)
        check(result.state == "failed" and result.exit_code == 1, "expected one failing test")
        check(client.sandbox(result.sandbox_id).state == "destroyed", "temporary box leaked")
        out = Path(tmp) / "out"
        run.artifacts.download(out)
        check(ET.parse(out / "reports/tests.xml").getroot().get("failures") == "1", "missing XML failure")
        print("Python checkout and XML recovery after cleanup passed", flush=True)


def check_session(client):
    with contextlib.ExitStack() as cleanup:
        def new_box():
            op = client.create(disk_mb=256).wait(30)
            check(op.state == "succeeded", "create failed")
            cleanup.callback(lambda: client.lifecycle(op.sandbox_id, "destroy").wait(30))
            return op.sandbox_id

        a, b = new_box(), new_box()
        client.write_file(a, "hello", b"isolated")
        check(client.read_file(a, "hello") == b"isolated", "raw file round trip failed")
        wrong = client.exec(b, ["echo", "other-task"], wait=False)
        check(wrong.wait(30).exit_code == 0, "direct command failed")
        session = uuid.uuid4().hex
        grant = client.request("POST", "/keys", {
            "session_id": session,
            "name": "smoke-" + uuid.uuid4().hex, "scopes": ["read", "exec", "export"],
            "sandbox_ids": [a], "tools": ["sandbox_run", "sandbox_status", "sandbox_output"],
            "expires_at": (dt.datetime.now(dt.timezone.utc) + dt.timedelta(minutes=5)).isoformat()})
        try:
            wrong_session = call_mcp(grant.key, uuid.uuid4().hex, ("sandbox_status", {"sandbox_id": a}))[0]
            check("error" in wrong_session, "wrong session was accepted")
            launch = ("sandbox_run", {"sandbox_id": a, "argv": ["cat", "hello"]})
            run, other, unauthorized, hidden = call_mcp(
                grant.key, session, launch, ("sandbox_status", {"sandbox_id": b}),
                ("sandbox_output", {"command_id": wrong.id}), ("sandbox_destroy", {"sandbox_id": a}))
            result = run["result"]["structuredContent"]
            check(result["exit_code"] == 0 and "isolated" in json.dumps(result["output"]), "MCP failed")
            check("error" in other and "error" in hidden, "adapter allowed a different target or tool")
            check(unauthorized["result"]["isError"] and "other-task" not in json.dumps(unauthorized),
                  "controller leaked another task's command")
            retry = call_mcp(grant.key, session, launch)[0]
            check(retry["result"]["structuredContent"]["command_id"] == result["command_id"],
                  "replayed MCP command")
        finally:
            client.request("DELETE", "/keys/" + grant.id)
        revoked = call_mcp(grant.key, session, ("sandbox_output", {"command_id": result["command_id"]}))[0]
        check("error" in revoked, "revoked key reattached")
    print("MCP scoped dispatch, same-project denial, retry and revocation passed", flush=True)


if __name__ == "__main__":
    if not shutil.which("boxmyagent") or not shutil.which("node"):
        sys.exit("Put boxmyagent and Node >=22.18 on PATH")
    client = Client()
    check("admin" in client.request("GET", "/health").scopes, "use a disposable admin project")
    check_report(client)
    check_session(client)
    subprocess.run(["node", str(ROOT / "typescript/smoke.ts")], check=True, timeout=120)
