#!/bin/sh
# Exercise the installed CLI against a disposable local project. No network
# permission, pre-existing sandbox or repository configuration is required.
set -eu
: "${BOXMYAGENT_URL:?set the local service endpoint}"
: "${BOXMYAGENT_API_KEY:?set a disposable project key}"
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
exec python3 - "$here/first-run" <<'PY'
import json
import os
from pathlib import Path
import secrets
import shutil
import signal
import subprocess
import sys
import tempfile
import time
from xml.etree import ElementTree

cli = os.path.abspath(shutil.which("boxmyagent") or sys.exit("install boxmyagent on PATH"))
guest = os.getenv("BOXMYAGENT_SMOKE_PYTHON", "python3")
started = time.monotonic()
disk = os.getenv("BOXMYAGENT_SMOKE_DISK_MB")
extra = ["--disk-mb", str(int(disk))] if disk else []


def check(condition, message):
    if not condition:
        raise AssertionError(message)


def call(*args, code=0):
    reply = subprocess.run([cli, "--json", *args], capture_output=True, text=True, timeout=300)
    try:
        value = json.loads(reply.stdout)
    except ValueError:
        raise AssertionError(f"{args[0]} did not return one JSON object, exit {reply.returncode}")
    if reply.returncode != code or not isinstance(value, dict):
        raise AssertionError(f"{args[0]} exit {reply.returncode}, expected {code}. "
                             f"API error {value.get('error')} state {value.get('state')}")
    return value


def watch_smoke(box):
    # Observe the first process before making three rapid edits. The second
    # process changes the same input remotely, forcing a conflict on save 4.
    source = Path("watch.txt")
    source.write_text("initial")
    script = """from pathlib import Path
import time
p=Path('watch.txt')
v=p.read_text()
with open('seen','a') as f: f.write(v+'\\n')
if v=='latest': p.write_text('remote')
print('observed-'+v,flush=True)
time.sleep(2)
"""
    with tempfile.TemporaryFile() as stream:
        proc = subprocess.Popen([cli, "watch", "--id", box, "--", guest, "-c", script],
                                stdout=stream, stderr=subprocess.PIPE)

        def await_marker(value):
            deadline = time.monotonic() + 40
            while time.monotonic() < deadline:
                if value in os.pread(stream.fileno(), 4096, 0):
                    return
                if proc.poll() is not None:
                    raise AssertionError(f"watch exited early: {proc.stderr.read()!r}")
                time.sleep(0.05)
            raise AssertionError(f"missing watch marker {value!r}")

        try:
            await_marker(b"observed-initial")
            for v in ("first", "second", "latest"):
                source.write_text(v)
            await_marker(b"observed-latest")
            source.write_text("local")
            _, errors = proc.communicate(timeout=30)
            check(proc.returncode == 125 and b"sync_conflict" in errors, "watch failed to reject conflicting save")
        finally:
            if proc.poll() is None:
                proc.send_signal(signal.SIGINT)
                proc.wait(timeout=10)
    call("exec", box, "--", guest, "-c",
         "from pathlib import Path; assert Path('seen').read_text().splitlines()==['initial','latest']; "
         "assert Path('watch.txt').read_text()=='remote'")
    print("PASS watch coalescing and conflicting edit", flush=True)


with tempfile.TemporaryDirectory(prefix="boxmyagent-smoke-") as tmp:
    base = Path(tmp)
    home = base / "home"
    home.mkdir()
    os.environ.update(HOME=str(home), XDG_CONFIG_HOME=str(home / "config"))
    checkout = base / "checkout"
    shutil.copytree(sys.argv[1], checkout, ignore=shutil.ignore_patterns("__pycache__", ".pytest_cache", "reports", "test-results"))
    os.chdir(checkout)
    check(call("doctor")["ok"], "backend unavailable")
    check(call("sync-plan")["files"] >= 2, "fixture not selected")
    run = call("run", *extra, "--collect", "reports", "--", guest, "run_tests.py", code=1)
    check(run["exit_code"] == 1 and run["artifact_status"] == "saved", "missing fresh report")
    check(call("status", run["run_id"])["state"] == "failed", "run reattachment failed")
    logs = call("logs", run["command_id"], "--follow")
    check("12 != 15" in "".join(e.get("data", "") for e in logs["items"]), "missing failure in retained logs")
    check(run["cleanup_status"] == "removed", "temporary workspace still present")
    call("artifacts", run["run_id"], "--out", str(base / "recovered"))
    xml = ElementTree.parse(base / "recovered/reports/tests.xml").getroot()
    check(xml.get("tests") == "2" and xml.get("failures") == "1", "wrong XML")
    print(f"PASS first run, log reattachment and recovered XML in {time.monotonic()-started:.2f}s "
          f"(cleanup {run['cleanup_status']})", flush=True)
    box = None
    name = "smoke-" + secrets.token_hex(8)
    try:
        box = call("warmup", *extra, "--name", name)["sandbox_id"]
        check(call("status", name)["id"] == box, "name lookup changed")
        Path("input").write_text("local")
        sync = call("sync", "--id", name)
        check(sync["bytes"] == 5, "unexpected incremental upload")
        Path("input").chmod(0o755)
        check(call("sync", "--id", box)["bytes"] == 0, "mode change retransmitted content")
        call("exec", box, "--", guest, "-c",
             "from pathlib import Path; p=Path('input'); assert p.read_text()=='local' and p.stat().st_mode&0o111; "
             "p.write_text('remote'); Path('old.xml').write_text('prior report')")
        preview = call("pull", name, "--path", "input", "--preview")
        call("pull", name, "--apply", preview["preview_id"])
        check(Path("input").read_text() == "remote", "remote edit lost")
        stale = call("run", "--id", box, "--collect", "old.xml", "--", guest, "-c", "raise SystemExit(9)", code=9)
        check(stale["artifact_status"] == "stale" and stale["exit_code"] == 9, "stale report masked exit")
        check(not call("artifacts", stale["run_id"])["items"], "stale result downloadable")
        print("PASS warm sync, mode-only delta, exec, pull and stale artifacts", flush=True)
        watch_smoke(box)
    finally:
        if box:
            call("rm", box)
    print(f"PASS smoke completed in {time.monotonic()-started:.2f}s", flush=True)
PY
