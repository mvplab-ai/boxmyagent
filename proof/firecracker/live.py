"""Exercise full forks on an isolated, explicitly configured controller."""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import sys
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk/python"))
from boxmyagent import Client, Operation


PROGRAM = """
import hashlib, json, os, sys
index = {str(i): hashlib.sha256(str(i).encode()).hexdigest() for i in range(6000)}
nonce = os.urandom(24).hex()
with open('result','w') as f:
    f.write('start:')
    f.flush()
    print(json.dumps([os.getpid(), nonce]), flush=True)
    query = input()
    answer = index[query]
    f.write(query)
    print(json.dumps([os.getpid(),nonce,query,answer]),flush=True)
"""


def check(ok, why):
    if not ok:
        raise RuntimeError(why)


def output(cmd):
    return "".join(item["data"] for item in cmd.output()["items"] if item.get("data"))


def main(project, count):
    import hashlib
    check(re.fullmatch(r"https?://127\.0\.0\.1:[0-9]+", os.environ["BOXMYAGENT_URL"]), "loopback only")
    c = Client()
    h = c.request("GET", "/health")
    check(h.project == project and "admin" in h.scopes and any(
        b.name == "firecracker" and b.available and b.full_fork and not b.egress for b in h.backends),
        "require the dedicated live-fork service")
    check(not c.request("GET", "/sandboxes")["items"], "require an empty disposable project")
    base = c.create(cpu=1, memory_mb=384, disk_mb=256, policy={"lifetime": 180}).wait(35)
    check(base.state == "succeeded", "parent launch")
    parent = base.sandbox_id
    print("PASS booted offline microVM", flush=True)
    cmd = c.exec(parent, ["python3", "-I", "-B", "-c", PROGRAM], wait=False, generation=1)
    for _ in range(120):
        initial = output(cmd)
        if initial.endswith("\n"):
            break
        time.sleep(.1)
    check(initial.endswith("\n"), "no pre-fork memory witness")
    pid, nonce = json.loads(initial)
    key = secrets.token_hex(12)
    path = "/sandboxes/" + parent + "/fork"
    body = {"mode": "full", "count": count}
    start = time.monotonic()
    reply = c.request("POST", path, body, generation=1, request_key=key)
    group = Operation(c, reply.operation_id).wait(60)
    check(group.state == "succeeded" and group.mode == "full" and group.decision == "commit"
          and len(group.children) == count, "incomplete full fork " + str(group.get("error")))
    check(c.request("POST", path, body, generation=1, request_key=key).operation_id == reply.operation_id,
          "duplicate fork operation")
    print(f"PASS committed {count} staged children in {time.monotonic()-start:.3f}s", flush=True)
    jobs = {parent: cmd}
    for child in group.children:
        check(child.network == "none" and child.id not in jobs, "child isolation")
        copies = c.request("GET", "/sandboxes/" + child.id + "/commands")["items"]
        check(len(copies) == 1 and copies[0].parent_command_id == cmd.id and copies[0].run_id == "",
              "wrong parent mapping")
        copied = c.command(copies[0].id)
        check(not output(copied), "inherited output")
        jobs[child.id] = copied
    check(len({j.id for j in jobs.values()}) == count+1, "reused command ID")
    queries = {box: str(n+300) for n, box in enumerate(jobs)}
    for box, active in jobs.items():
        for _ in range(50):
            if c.request("GET", active.path).state == "running":
                break
            time.sleep(.1)
        c.request("POST", active.path + "/stdin", {"data": queries[box]+"\n", "close": True})
    for box, active in jobs.items():
        final = active.wait(40)
        check(final.exit_code == 0 and final.state == "succeeded", "unexpected exit "+str(final.get("reason")))
        lines = output(active).splitlines()
        check(len(lines) == (2 if box == parent else 1), "duplicate output")
        q = queries[box]
        check(json.loads(lines[-1]) == [pid, nonce, q, hashlib.sha256(q.encode()).hexdigest()],
              "process identity, memory or output changed")
    for box, q in queries.items():
        check(c.read_file(box, "result") == ("start:"+q).encode(), "shared workspace")
    print("PASS preserved PID, random memory, open file offsets and index across independent stdin and logs")
    for box in jobs:
        check(c.lifecycle(box, "destroy").wait(30).state == "succeeded", "deletion failed")
    check(not c.request("GET", "/sandboxes")["items"], "unexpected remaining jobs")
    print("PASS all live branches removed")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-project", required=True)
    parser.add_argument("--count", type=int, default=2, choices=range(1,5))
    args = parser.parse_args()
    main(args.disposable_project, args.count)
