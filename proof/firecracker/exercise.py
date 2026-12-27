"""Opt-in service acceptance on a dedicated, empty, loopback Firecracker project."""
import argparse
import os
from pathlib import Path
import re
import secrets
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk/python"))
from boxmyagent import APIError, Client, Operation

PROBE = """import errno,os,socket
assert os.getuid()==os.getgid()==10001
status=dict(line.split(':',1) for line in open('/proc/self/status') if ':' in line)
assert int(status['NoNewPrivs'])==1 and int(status['Seccomp'])==2
assert int(status['CapEff'],16)==0
assert os.listdir('/sys/class/net')==['lo']
assert os.statvfs('/').f_flag & os.ST_RDONLY
assert not os.access('/proc/1/fd/0',os.R_OK)
assert not os.access('/proc/cmdline',os.R_OK)
assert not os.getenv('BOXMYAGENT_API_KEY') and not os.getenv('BOXMYAGENT_POD_UID')
try:
    socket.socket(40,1)
except OSError as err:
    assert err.errno==errno.EPERM
else:
    raise AssertionError('management socket available')
from pathlib import Path
Path('branch').write_text('parent')
"""


def check(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def main(project):
    if not re.fullmatch(r"https?://127\.0\.0\.1:[0-9]+", os.environ["BOXMYAGENT_URL"]):
        raise RuntimeError("use an explicit loopback endpoint")
    c = Client(timeout=120)
    h = c.request("GET", "/health")
    check(h.ok and h.project == project and "admin" in h.scopes, "wrong project or role")
    check(any(b.name == "firecracker" and b.available and not b.egress and not b.full_fork
              for b in h.backends), "expected offline, files-only Firecracker")
    check(not c.request("GET", "/sandboxes")["items"], "project must be empty")
    owned = {}

    def record(box):
        check(box.id not in owned and box.generation == 1 and box.backend == "firecracker"
              and box.network == "none" and box.state == "running", "unexpected sandbox")
        owned[box.id] = box.generation

    def apply(box, action, data=None, key=None):
        path = "/sandboxes/" + box
        method = "POST"
        if action == "destroy":
            method = "DELETE"
        else:
            path += "/" + action
        receipt = c.request(method, path, data, request_key=key, generation=owned[box])
        op = Operation(c, receipt.operation_id).wait(120)
        check(op.state == "succeeded" and op.sandbox_id == box, "unconfirmed " + action)
        return op

    try:
        parent = c.create(backend="firecracker", disk_mb=1024,
                          policy={"network":"none","lifetime":480}).wait(90).sandbox_id
        record(c.sandbox(parent))
        check(c.exec(parent, ["python3","-I","-c",PROBE], generation=1).exit_code == 0,
              "guest isolation witness failed")
        for method, path, data, code in (
            ("POST", "fork", {"mode":"full","count":2}, "unsupported_fork"),
            ("PUT", "network", {"network":"public"}, "network_denied"),
        ):
            try:
                c.request(method, "/sandboxes/" + parent + "/" + path, data, generation=1)
            except APIError as exc:
                check(exc.code == code, "unexpected denial: " + exc.code)
            else:
                raise RuntimeError("unqualified capability enabled")
        print("PASS non-root PID 1 channel, restricted workload, no egress or live-fork fallback",flush=True)
        key = secrets.token_hex(16)
        payload = {"mode":"files", "count":2}
        op = apply(parent,"fork",payload,key)
        check(len(op.children)==2 and op.decision=="commit", "incomplete file fork")
        for child in op.children:
            record(child)
        check(apply(parent,"fork",payload,key).id==op.id, "fork was replayed")
        for box in list(owned)[1:]:
            check(c.read_file(box,"branch")==b"parent", "wrong source")
            command = c.exec(box,["sh","-ec",'echo -n "$1" >branch',"fixture",box],generation=1)
            check(command.exit_code==0, "child write failed")
        for box in owned:
            check(c.read_file(box,"branch")==("parent" if box==parent else box).encode(),
                  "workspace sharing")
        print("PASS two independent child microVMs, retained source and idempotent fork request",flush=True)
        apply(parent,"suspend",{})
        apply(parent,"resume",{})
        check(c.exec(parent,["sh","-ec",'test "$(cat branch)" = parent'],generation=1).exit_code==0,
              "lost suspended workspace")
        key=secrets.token_hex(16)
        args=["sh","-ec","echo uncertain >marker; sleep 15"]
        cmd=c.exec(parent,args,wait=False,generation=1,request_key=key,timeout=2)
        result=cmd.wait(25)
        check(result.state=="interrupted" and result.outcome=="unknown" and not result.retry_safe,
              "interrupted work not held")
        check(c.sandbox(parent).state=="quarantined", "unexported state must stay quarantined")
        check(c.exec(parent,args,wait=False,generation=1,request_key=key,timeout=2).id==cmd.id,
              "replayed an interrupted execution")
        print("PASS cold resume, forced interruption, quarantine and original command receipt",flush=True)
    finally:
        pending=[]
        for box in reversed(owned):
            try:
                apply(box,"destroy")
                check(c.sandbox(box).state=="destroyed","pending cleanup")
            except Exception:
                pending.append(box)
        check(not pending, "inspect pending cleanup for " + ", ".join(pending))
    check(not c.request("GET","/sandboxes")["items"],"leaked workspace")
    print("PASS removal of all test sandboxes")


if __name__ == "__main__":
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-project",required=True)
    main(parser.parse_args().disposable_project)
