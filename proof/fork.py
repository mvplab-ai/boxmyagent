#!/usr/bin/env python3
"""Disposable offline Firecracker trial with a private service decision journal."""
import argparse
from contextlib import closing
import fcntl
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import secrets
import select
import shutil
import signal
import socket
import sqlite3
import stat
import subprocess
import tempfile
import time
import traceback

PARTS = ("root.ext4", "work.ext4", "state", "memory")
NAMES = ("parent", "a", "b")
DISK_FAILURES = ("second-disk", "second-disk-restart")
ABORT = DISK_FAILURES + ("before-thaw", "child-two", "before-commit")
COMMIT_CRASHES = ("after-commit", "first-released")
CASES = ABORT + COMMIT_CRASHES + ("success", "hook", "bad-hook")
CRASH_CASES = (set(ABORT) - {"second-disk"}) | set(COMMIT_CRASHES)
CRASH = 72


def require(ok, why):
    if not ok:
        raise RuntimeError(why)


def now():
    return time.time_ns() // 1_000_000


def emit(event, **data):
    print(json.dumps({"time_ms": now(), "event": event, **data}, sort_keys=True), flush=True)


def digest(path):
    with path.open("rb") as src:
        return [os.fstat(src.fileno()).st_size, hashlib.file_digest(src, "sha256").hexdigest()]


def copy(source, target, uid, expected=None):
    # All input jails are private and contain only the reviewed fixture.
    with source.open("rb") as src, target.open("xb") as dst:
        shutil.copyfileobj(src, dst, 1 << 20)
        dst.flush()
        os.fchmod(dst.fileno(), 0o600)
        if uid != os.geteuid():
            os.fchown(dst.fileno(), uid, uid)
        os.fsync(dst.fileno())
    actual = digest(target)
    require(actual[0] and (expected is None or actual == expected),
            f"invalid snapshot component {target.name}")
    return actual


def preflight():
    require(platform.system() == "Linux" and platform.machine() == "x86_64",
            "Linux x86_64 required")
    with open("/dev/kvm", "r+b", buffering=0) as kvm:
        require(stat.S_ISCHR(os.fstat(kvm.fileno()).st_mode)
                and fcntl.ioctl(kvm, 0xAE00) == 12, "KVM API unavailable")
    require(Path("/sys/fs/cgroup/cgroup.controllers").is_file(), "cgroup v2 required")
    require(shutil.which("mkfs.ext4") and shutil.which("unshare"), "need mkfs.ext4 and unshare")
    cpu = Path("/proc/cpuinfo").read_text().split("\n\n")[0].splitlines()
    emit("preflight", host=platform.release(), cpu=[s for s in cpu if s.startswith(("model name", "flags"))],
         kvm=True, full_fork_enabled=False)


def identity(name, op, deadline):
    return dict(Op=op, ID=name, Sandbox="sb_" + secrets.token_hex(8), Generation=1,
                Deadline=deadline, Instance=secrets.token_hex(12),
                Command="cmd_" + secrets.token_hex(8), Service="cmd_" + secrets.token_hex(8))


class VM:
    def __init__(self, base, args, ident, uid):
        self.ident, self.uid = ident, uid
        self.controller = args.controller
        self.name = ident["ID"]
        self.root = base / args.firecracker.name / self.name / "root"
        self.api = self.root / "run/firecracker.socket"
        self.log = base / (self.name + ".log")
        require(len(os.fsencode(self.api)) < 108, "choose a shorter work directory")
        with self.log.open("xb") as log:
            self.proc = subprocess.Popen(
                ["unshare", "--net", str(args.jailer), "--exec-file", str(args.firecracker),
                 "--id", self.name, "--uid", str(uid), "--gid", str(uid),
                 "--cgroup-version", "2", "--chroot-base-dir", str(base),
                 "--resource-limit", "fsize=536870912"],
                stdin=subprocess.DEVNULL, stdout=log, stderr=subprocess.STDOUT)

    def ready(self):
        end = time.monotonic() + 5
        while not self.api.exists():
            require(self.proc.poll() is None and time.monotonic() < end, "jailer startup failed")
            time.sleep(.02)
        status = Path(f"/proc/{self.proc.pid}/status").read_text().splitlines()
        uid_line = next(line for line in status if line.startswith("Uid:"))
        require(int(uid_line.split()[2]) == self.uid, "jailer did not drop privileges")
        self.recorder = socket.socket(socket.AF_UNIX)
        path = self.root / "control_5061"
        self.recorder.bind(str(path))
        os.chown(path, self.uid, self.uid)
        self.recorder.listen(32)

    def stop(self):
        if self.proc.poll() is None:
            self.proc.kill()
        self.proc.wait(timeout=5)
        if hasattr(self, "recorder"):
            self.recorder.close()

    def call(self, path, method="PUT", **body):
        conn = http.client.HTTPConnection("localhost", timeout=6)
        conn.sock = socket.socket(socket.AF_UNIX)
        conn.sock.settimeout(6)
        try:
            conn.sock.connect(str(self.api))
            conn.request(method, path, json.dumps(body), {"Content-Type": "application/json"})
            with conn.getresponse() as response:
                require(response.status == 204, f"{path}: {response.status} {response.read(1024)!r}")
        finally:
            conn.close()

    def guest(self, action, **data):
        with socket.socket(socket.AF_UNIX) as s:
            s.settimeout(3)
            s.connect(str(self.root / "control"))
            s.sendall(b"CONNECT 5060\n")
            with s.makefile("rb") as rd:
                if not rd.readline(64).startswith(b"OK "):
                    raise ConnectionError("guest not listening")
                msg = dict(Action=action, Identity=self.ident, Time=now(), **data)
                s.sendall(json.dumps(msg).encode() + b"\n")
                reply = json.loads(rd.readline(8192))
        require("error" not in reply, f"{self.name} {action}: {reply.get('error')}")
        return reply

    def reconnect(self, expected, baseline=None):
        end = time.monotonic() + 8
        while True:
            try:
                status = self.guest("status")
                if baseline is None or status["reseeds"] > baseline:
                    break
            except (OSError, json.JSONDecodeError):
                pass
            require(time.monotonic() < end, "vsock reconnect or VMGenID verification failed")
            time.sleep(.05)
        if expected is not None:
            require(status["identity"] == expected, "unexpected guest identity")
        return status

    def boot(self, args):
        copy(args.kernel, self.root / "kernel", self.uid)
        copy(args.guest, self.root / "root.ext4", self.uid)
        subprocess.run(["mkfs.ext4", "-q", "-F", str(self.root / "work.ext4"), "32M"], check=True)
        os.chown(self.root / "work.ext4", self.uid, self.uid)
        self.call("/machine-config", vcpu_count=1, mem_size_mib=256)
        self.call("/boot-source", kernel_image_path="/kernel",
                  boot_args="console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda rw init=/sbin/init boxmyagent.proof=1")
        for name in ("root", "work"):
            self.call("/drives/" + name, drive_id=name, path_on_host=f"/{name}.ext4",
                      is_root_device=name == "root", is_read_only=False)
        self.call("/vsock", guest_cid=3, uds_path="/control")
        self.call("/actions", action_type="InstanceStart")
        self.reconnect(None)
        self.guest("bind")

    def resume(self):
        self.call("/vm", "PATCH", state="Resumed")

    def restore(self, snapshot, manifest, parent, frozen):
        self.copied = {}
        for part in PARTS:
            self.copied[part] = copy(snapshot / part, self.root / part, self.uid, manifest[part])
        self.call("/snapshot/load", snapshot_path="/state",
                  mem_backend={"backend_type": "File", "backend_path": "/memory"}, resume_vm=False)
        self.resume()
        status = self.reconnect(parent.ident, baseline=frozen["reseeds"])
        verify_frozen(status, frozen)
        status = self.guest("stage")
        require(status["identity"] == self.ident and status["seq"] == 0, "inherited stream or identity")


def controller(base, parent, action, **payload):
    # A fresh process reopens the controller on each action. No state or
    # witness is placed in argv, logs or a guest-accessible directory.
    request = dict(Action=action, Parent=parent.ident, **payload)
    result = subprocess.run([str(parent.controller)], cwd=base, input=json.dumps(request).encode(),
                            stdout=subprocess.PIPE, check=True, timeout=5)
    return json.loads(result.stdout)


def reserve(base, vms):
    parent, *children = vms
    group = controller(base, parent, "reserve")
    require(group["State"] == "running" and not group["Decision"] and group["ParentWitness"],
            "invalid initial reservation")
    for vm, ident in zip(children, group["Children"], strict=True):
        require(ident["ID"] == vm.name, "reservation order changed")
        vm.ident = ident
    record(base, start_ms=now(), reservations=[vm.ident for vm in vms],
           active=list(NAMES), witness={"parent": group["ParentWitness"]})


def snapshot_evidence(vm, status, hashes):
    parts = {}
    for part in PARTS:
        st = (vm.root / part).stat()
        size, digest_hex = hashes[part]
        require(st.st_size == size, "snapshot size changed")
        parts[part] = dict(Size=size, Hash=digest_hex, File=f"{st.st_dev}:{st.st_ino}")
    return dict(Status=status, Parts=parts)


def release_child(base, parent, child, case, status, inject_exit=False):
    if status["frozen"]:
        verify_frozen(status, record(base)["frozen"])
        permit = controller(base, parent, "release", Observed=status)["Witness"]
        require(permit, "controller withheld release")
        witnesses = record(base)["witness"]
        if child.name in witnesses:
            require(witnesses[child.name] == permit, "release witness changed")
        witnesses[child.name] = permit
        record(base, witness=witnesses)
        status = child.guest("release", Hook=hook(case), Witness=permit)
        if inject_exit and child.name == "a":
            crash(case, "first-released")
    # A lost release response is reconciled by the guest's retained digest.
    # Never issue a second thaw to a guest reporting an existing release.
    receipt = controller(base, parent, "ack", Observed=status)
    require(child.name in receipt["Released"], "missing durable acknowledgment")


def verify_frozen(status, reference=None):
    tasks = status.get("tasks", [])
    require(status["frozen"] and status["populated"] and status["releases"] == 0
            and len(set(tasks)) == 3 and tasks == status["expected_tasks"]
            and status.get("worker_marker"), "incomplete workload freeze")
    if reference is not None:
        require(tasks == reference["tasks"] and status["writer"] == reference["writer"]
                and status["worker_marker"] == reference["worker_marker"],
                "workload identity or writer changed during freeze")


def record(base, **update):
    with closing(sqlite3.connect(base / "decision.sqlite")) as db:
        db.execute("PRAGMA synchronous=FULL")
        db.execute("CREATE TABLE IF NOT EXISTS state (key TEXT PRIMARY KEY, value TEXT NOT NULL)")
        for key, value in update.items():
            db.execute("INSERT OR REPLACE INTO state VALUES (?,?)", (key, json.dumps(value)))
        db.commit()
        return {k: json.loads(v) for k, v in db.execute("SELECT * FROM state")}


def crash(case, step):
    if case == step:
        emit("controller_crash", step=step)
        os._exit(CRASH)


def thaw_parent(parent, status, state):
    frozen = state["frozen"]
    verify_frozen(status, frozen)
    require(status["identity"] == frozen["identity"] == parent.ident
            and status["seq"] == frozen["seq"]
            and status["reseeds"] == frozen["reseeds"], "parent identity or cursor changed")
    require(0 <= now() - state["start_ms"] < 10000, "parent recovery deadline")
    parent.guest("release", Witness=state["witness"]["parent"])
    elapsed = now() - state["start_ms"]
    require(0 <= elapsed < 10000, "parent recovery deadline")
    emit("parent_thawed", elapsed_ms=elapsed, seq=status["seq"], identity=parent.ident)


def capture(base, vms, case):
    parent, a, b = vms
    snapshot = base / "snapshot"
    snapshot.mkdir()
    frozen = parent.guest("freeze")
    verify_frozen(frozen)
    record(base, frozen=frozen)
    start = time.monotonic()
    parent.call("/vm", "PATCH", state="Paused")
    try:
        parent.call("/snapshot/create", snapshot_type="Full", snapshot_path="/state", mem_file_path="/memory")
        if case in DISK_FAILURES:
            time.sleep(6.2)
            (snapshot / PARTS[1]).mkdir()  # force a real failure opening disk two
        manifest = {}
        for part in PARTS:
            try:
                manifest[part] = copy(parent.root / part, snapshot / part, os.getuid())
            except (IsADirectoryError, FileExistsError):
                require(case in DISK_FAILURES and part == PARTS[1], "unexpected copy failure")
                record(base, disk_failure=part)
                emit("disk_copy_failed", disk=part)
                break
        else:
            record(base, manifest=manifest)
    finally:
        parent.resume()
    crash(case, "second-disk-restart")
    if case == "second-disk":
        return
    crash(case, "before-thaw")
    status = parent.reconnect(parent.ident)
    controller(base, parent, "capture", Capture=snapshot_evidence(parent, frozen, manifest))
    thaw_parent(parent, status, record(base))
    elapsed = time.monotonic() - start
    require(elapsed < 10, "parent capture deadline")
    emit("parent_resumed", elapsed_ms=int(elapsed * 1000), manifest=manifest)
    a.restore(snapshot, manifest, parent, frozen)
    record(base, staged=[a.name])
    if case == "child-two":
        (snapshot / "work.ext4").unlink()
        try:
            b.restore(snapshot, manifest, parent, frozen)
        except FileNotFoundError as e:
            require(e.filename == str(snapshot / "work.ext4"), "unexpected missing component")
            crash(case, "child-two")
        raise RuntimeError("incomplete snapshot accepted")
    b.restore(snapshot, manifest, parent, frozen)
    record(base, staged=[a.name, b.name])
    stages = []
    for child in (a, b):
        status = child.reconnect(child.ident)
        verify_frozen(status, frozen)
        stages.append(snapshot_evidence(child, status, child.copied))
    crash(case, "before-commit")
    group = controller(base, parent, "commit", Observed=parent.reconnect(parent.ident),
                       Stages=stages)
    require(group["Decision"] == "commit", "controller denied commit")
    # Crash before updating even the supervisor's local projection.
    crash(case, "after-commit")
    record(base, decision="commit", committed_at=now())
    for child in (a, b):
        release_child(base, parent, child, case, child.reconnect(child.ident), inject_exit=True)


def hook(case):
    return {"hook": "ok", "bad-hook": "failed"}.get(case, "")


def reconcile(base, vms, case):
    state = record(base)
    parent, *children = vms
    require([vm.ident for vm in vms] == state["reservations"], "lost reservations")
    group = controller(base, parent, "inspect")
    require(group["Children"] == state["reservations"][1:], "controller lost reservations")
    if "decision" in state:
        require(state["decision"] == group["Decision"], "decision mismatch")
    status = parent.reconnect(parent.ident)
    if status["frozen"]:
        thaw_parent(parent, status, state)
    else:
        require(status["releases"] == 1, "parent escaped the freeze")
    if group["Decision"] != "commit":
        # Verify precommit children while the evidence still exists. An
        # escaped worker could otherwise race teardown before sending a receipt.
        if state.get("decision") != "abort":
            for child in children:
                if child.name in state.get("staged", []):
                    verify_frozen(child.reconnect(child.ident), state["frozen"])
        controller(base, parent, "abort")
        for child in children:
            child.stop()
            if child.root.exists():
                shutil.rmtree(child.root)
        if (base / "snapshot").exists():
            shutil.rmtree(base / "snapshot")
        controller(base, parent, "discard")
        if state.get("decision") != "abort":
            record(base, decision="abort", released=[v.name for v in children], active=[parent.name])
        return [parent]
    if "decision" not in state:
        record(base, decision="commit", committed_at=now())
    for vm in children:
        release_child(base, parent, vm, case, vm.reconnect(vm.ident))
    final = controller(base, parent, "inspect")
    require(final["State"] == "succeeded" and final["Released"] == ["a", "b"],
            "controller did not confirm every release")
    return vms


def collect(base, listeners, seconds):
    end = time.monotonic() + seconds
    while listeners:
        ready, _, _ = select.select(list(listeners), [], [], max(0, end - time.monotonic()))
        if not ready:
            break
        for listener in ready:
            with listener.accept()[0] as conn:
                conn.settimeout(2)
                with conn.makefile("rb") as reader:
                    line = reader.readline(256)
                    require(line.endswith(b"\n"), "truncated worker receipt")
                    job, marker, witness = line.decode("ascii").split()
                receipt = dict(time_ms=now(), source=listeners[listener], job=job,
                               marker=marker, witness=witness, decision=record(base).get("decision"))
                with (base / "receipts.jsonl").open("a") as log:
                    log.write(json.dumps(receipt) + "\n")
                    log.flush()
                    os.fsync(log.fileno())
                emit("receipt", **{k: v for k, v in receipt.items() if k != "witness"})
                conn.sendall(b"1")


def check_receipts(receipts, names, op, marker, witnesses):
    require(sorted(r["source"] for r in receipts) == sorted(names), "missing or duplicate receipt")
    for r in receipts:
        require(r["job"] == op and r["marker"] == marker and r["witness"] == witnesses[r["source"]]
                and (r["source"] == "parent" or r["decision"] == "commit"),
                "unauthorized worker receipt")


def verify_probe(vm, initial, seq):
    nonce = secrets.token_hex(12)
    probe = vm.guest("probe", Input=nonce)
    require(probe["identity"] == vm.ident and probe["releases"] == 1
            and probe["seq"] == seq and probe["foreground"]["Input"] == nonce, "cross-branch control")
    for role in ("foreground", "background"):
        current, old = probe[role], initial[role]
        require(current["PID"] == old["PID"] and current["Marker"] == old["Marker"]
                and current["Count"] > old["Count"], f"{role}: state continuity failed")
    return probe


def supervise(base, vms, case):
    listeners = {v.recorder: v.name for v in vms}
    pid = os.fork()
    if pid == 0:
        try:
            # The controller knows no prior decisions on restart. The supervisor
            # retains only the Firecracker process handles and receipt sockets.
            for s in listeners:
                s.close()
            capture(base, vms, case)
            os._exit(0)
        except BaseException:
            traceback.print_exc()
            os._exit(1)
    try:
        end = time.monotonic() + 30
        while True:
            collect(base, listeners, .02)
            done, status = os.waitpid(pid, os.WNOHANG)
            if done:
                pid = None
                break
            require(time.monotonic() < end, "controller timeout")
    finally:
        if pid:
            os.kill(pid, signal.SIGKILL)
            os.waitpid(pid, 0)
    expected = CRASH if case in CRASH_CASES else 0
    require(os.waitstatus_to_exitcode(status) == expected, "unexpected controller outcome")
    if case in DISK_FAILURES:
        state = record(base)
        require(state.get("disk_failure") == PARTS[1] and "manifest" not in state
                and (base / "snapshot" / PARTS[0]).is_file(), "missing partial disk failure")
    collect(base, listeners, .15)
    live = reconcile(base, vms, case)
    require(len(live) == (1 if case in ABORT else 3), "wrong reconciliation decision")
    listeners = {vm.recorder: vm.name for vm in live}
    collect(base, listeners, .3)
    before = record(base)
    require(live == reconcile(base, vms, case) and before == record(base), "non-idempotent reconciliation")
    collect(base, listeners, .1)
    return live, listeners


def trial(args, base, case):
    op = "op_" + secrets.token_hex(8)
    emit("start", case=case, op=op)
    vms = []
    try:
        deadline = now() + args.deadline * 1000
        for i, name in enumerate(NAMES):
            vm = VM(base, args, identity(name, op, deadline), args.uid + i)
            vms.append(vm)
            vm.ready()
        parent = vms[0]
        parent.boot(args)
        initial = parent.guest("probe", Input="initial")
        require(initial["seq"] == 1 and initial["identity"] == parent.ident, "parent not ready")
        reserve(base, vms)
        require(len({vm.ident[key] for vm in vms for key in ("Command", "Service")}) == 6
                and all(len({vm.ident[key] for vm in vms}) == 3 for key in ("Sandbox", "Instance")),
                "aliased platform identity")
        require(initial["worker_marker"] and
                {str(initial[role]["PID"]) for role in ("foreground", "background")} < set(initial["tasks"]),
                "workload outside freezer")
        emit("reserved", op=op, generation=1, guests=[vm.ident for vm in vms], kernel=initial["kernel"])
        live, listeners = supervise(base, vms, case)
        if case in ABORT:
            require(all(v.proc.poll() is not None and not v.root.exists() for v in vms[1:])
                    and record(base)["released"] == ["a", "b"], "aborted child leaked")
        for vm in live:
            vm.guest("write")
        for vm in live:
            status = vm.guest("read")
            require(status["root"] == status["work"] == vm.ident["Instance"], "cross-branch disk write")
            require(status["hook"] == ("" if vm is parent else hook(case)), "hook outcome mismatch")
            seq = 2 if vm is parent else 1
            first = verify_probe(vm, initial, seq)
            time.sleep(.15)
            second = verify_probe(vm, first, seq + 1)
            emit("verified", sandbox=vm.name, identity=vm.ident, generation=1, seq=second["seq"],
                 hook=status["hook"], foreground=second["foreground"]["Count"],
                 background=second["background"]["Count"], kernel_reseeds=status["reseeds"])
        if case in ("success", "hook", "bad-hook"):
            # Use original wall-clock deadline even after the VM clock correction.
            while now() < deadline:
                collect(base, listeners, .1)
            time.sleep(.3)
            for vm in live:
                require(not vm.guest("status")["populated"], "workload outlived inherited deadline")
            emit("deadline_verified", deadline=deadline)
        collect(base, listeners, .2)
        receipts = [json.loads(s) for s in (base / "receipts.jsonl").read_text().splitlines()]
        expected = [vm.name for vm in live]
        state = record(base)
        require(state["active"] == expected, "stale or lost reservation")
        check_receipts(receipts, expected, op, initial["worker_marker"], state["witness"])
        peaks = {}
        for vm in live:
            lines = Path(f"/proc/{vm.proc.pid}/status").read_text().splitlines()
            peaks[vm.name] = next(int(line.split()[1]) for line in lines if line.startswith("VmHWM:"))
        emit("verified_decision", op=op, decision=record(base)["decision"], peak_rss_kib=peaks,
             disk_bytes=sum(p.stat().st_blocks * 512 for p in base.rglob("*") if p.is_file()),
             elapsed_ms=now() - record(base)["start_ms"])
    except BaseException:
        for vm in vms:
            if vm.log.exists():
                emit("diagnostic", sandbox=vm.name, tail=vm.log.read_bytes()[-1024:].decode(errors="replace"))
        raise
    finally:
        # Make a best effort to terminate every owned jailer even if the
        # first one cannot be stopped. Never publish a cleanup pass on error.
        failures = []
        for vm in vms:
            try:
                vm.stop()
            except (OSError, subprocess.TimeoutExpired):
                failures.append(vm.name)
        require(not failures and all(vm.proc.poll() is not None for vm in vms), "orphaned Firecracker")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("--firecracker", type=Path)
    parser.add_argument("--jailer", type=Path)
    parser.add_argument("--controller", type=Path, help="reviewed offline forkctl binary")
    parser.add_argument("--kernel", type=Path)
    parser.add_argument("--guest", type=Path)
    parser.add_argument("--case", choices=CASES, action="append")
    parser.add_argument("--work-dir", type=Path, default=Path("/var/lib/boxmyagent-proof"))
    parser.add_argument("--deadline", type=int, default=45)
    parser.add_argument("--uid", type=int, default=58001)
    args = parser.parse_args()
    preflight()
    if args.check:
        return
    require(os.geteuid() == 0, "jailer requires root on the disposable test machine")
    require(1000 <= args.uid <= 65530 and 15 <= args.deadline <= 120, "unsafe fixture parameters")
    paths = (args.firecracker, args.jailer, args.kernel, args.guest, args.controller)
    for path in paths:
        require(path and path.is_absolute() and path.is_file() and not path.is_symlink()
                and path.stat().st_uid == 0 and not path.stat().st_mode & 0o022,
                "supply absolute, root-owned, trusted inputs with no group/world writes")
    args.work_dir = args.work_dir.resolve(strict=True)
    require(args.work_dir.is_dir() and args.work_dir.stat().st_uid == 0
            and not args.work_dir.stat().st_mode & 0o077, "work directory must be private and root-owned")
    require(shutil.disk_usage(args.work_dir).free > 3 << 30, "need at least 3 GiB of free disk")
    os.umask(0o077)
    def interrupt(*_):
        raise KeyboardInterrupt
    signal.signal(signal.SIGTERM, interrupt)
    emit("build", firecracker=subprocess.check_output([args.firecracker, "--version"], text=True).strip(),
         assets={str(p): digest(p) for p in paths}, script=digest(Path(__file__)),
         egress="none", grants=[], trials=len(args.case or CASES))
    for case in args.case or CASES:
        with tempfile.TemporaryDirectory(prefix="sbx-", dir=args.work_dir) as scratch:
            trial(args, Path(scratch), case)
        require(not Path(scratch).exists(), "scratch directory leaked")
        emit("cleaned", case=case, passed=True, full_fork_enabled=False)


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        emit("failed", reason=str(exc), full_fork_enabled=False)
        raise SystemExit(1)
