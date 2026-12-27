#!/usr/bin/env python3
"""Offline, single-controller Firecracker host for a dedicated Linux machine."""
import argparse
import fcntl
import grp
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import pwd
import re
import secrets
import select
import shutil
import signal
import socket
import stat
import struct
import subprocess
import tempfile
import threading
import time


class Refused(Exception):
    pass


def require(condition, code):
    if not condition:
        raise Refused(code)


def safe_path(path, directory=False):
    require(path.is_absolute() and path.resolve(strict=True) == path, "unsafe_path")
    for entry in [path, *path.parents]:
        info = entry.lstat()
        kind = stat.S_ISDIR if entry != path or directory else stat.S_ISREG
        require(kind(info.st_mode) and info.st_uid == 0 and not info.st_mode & 0o022,
                "unsafe_asset")


def file_hash(path):
    with path.open("rb") as stream:
        return "sha256:" + hashlib.file_digest(stream, "sha256").hexdigest()


def peer(sock):
    _, uid, _ = struct.unpack("3i", sock.getsockopt(socket.SOL_SOCKET, socket.SO_PEERCRED, 12))
    return uid


def read_line(sock, limit):
    # Do not prefetch bytes from the guest protocol following this line.
    raw = bytearray()
    while len(raw) < limit:
        b = sock.recv(1)
        if b == b"\n":
            return bytes(raw)
        require(b, "short_request")
        raw.extend(b)
    raise Refused("line_limit")


def parse(raw, image, live=False):
    req = json.loads(raw)
    require(type(req) is dict, "bad_request")
    allowed = {"action", "owner", "image", "cpu", "memory_mb", "disk_mb"}
    action, owner = req.get("action"), req.get("owner", "")
    def identity(value):
        return type(value) is str and re.fullmatch("[a-f0-9]{64}", value)
    require((action == "check" and owner == "") or identity(owner), "bad_owner")
    if live and action in ("snapshot", "attach"):
        fields = {"action", "owner", "image", "op"}
        if action == "snapshot":
            fields.add("children")
            children = req.get("children")
            require(type(children) is list and 1 <= len(children) <= 4 and
                    all(identity(c) for c in children) and owner not in children and
                    len(set(children)) == len(children), "bad_children")
        require(req.keys() == fields and identity(req["op"]) and req["image"] == image,
                "bad_snapshot_request")
        return action, owner, req
    require(not req.keys() - allowed, "bad_request")
    require(action in ("check", "start", "fence"), "bad_action")
    if action == "start":
        require(req.get("image") == image, "image_mismatch")
        for key, low, high in (("cpu", 1, 4), ("memory_mb", 128, 4096), ("disk_mb", 64, 16384)):
            val = req.get(key)
            require(type(val) is int and low <= val <= high, "invalid_limits")
    elif action == "check":
        require(req.get("image", "") in ("", image), "image_mismatch")
    # A fence must remain possible after a configuration change.
    return action, owner, req


def reply(sock, **body):
    sock.sendall(json.dumps(body, separators=(",", ":")).encode() + b"\n")


def relay(client, guest, stopped, bind_timeout=None):
    client.settimeout(5)
    guest.settimeout(5)
    deadline = time.monotonic() + bind_timeout if bind_timeout else None
    while not stopped.is_set():
        require(deadline is None or time.monotonic() < deadline, "bind_timeout")
        readable, _, _ = select.select([client, guest], [], [], .15)
        for source in readable:
            data = source.recv(65536)
            if not data:
                return source is guest
            if source is client and deadline is not None and b"\n" in data:
                deadline = None
            (guest if source == client else client).sendall(data)
    return False


def sync_dir(path):
    fd = os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


PARTS = ("root.ext4", "work.ext4", "state", "memory")
HOST_ERRORS = (OSError, ValueError, Refused, subprocess.SubprocessError, http.client.HTTPException)
ATTACH_TIMEOUT = 90
ZERO_BLOCK = bytes(1 << 20)


def verified_copy(src, dst, limit, end, stop, expected=None, uid=None):
    """Copy one regular component into a fresh, unshared inode and check the bytes."""
    fd = os.open(src, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as inp, dst.open("x+b") as out:
        st = os.fstat(fd)
        require(stat.S_ISREG(st.st_mode) and st.st_nlink == 1 and 0 < st.st_size <= limit,
                "invalid_snapshot_component")
        # Preserve actual capacity for writable guest disks. Read-only roots,
        # sealed capture inputs and private memory mappings may stay sparse.
        if uid is not None and dst.name == "work.ext4":
            os.posix_fallocate(out.fileno(), 0, st.st_size)
        digest = hashlib.sha256()
        remaining = st.st_size
        while remaining:
            require(not stop.is_set() and time.monotonic() < end, "snapshot_timeout")
            block = inp.read(min(remaining, len(ZERO_BLOCK)))
            require(block, "short_snapshot_component")
            digest.update(block)
            if block == ZERO_BLOCK:
                out.seek(len(block), os.SEEK_CUR)
            else:
                out.write(block)
            remaining -= len(block)
        out.truncate(st.st_size)
        checksum = "sha256:" + digest.hexdigest()
        require(not inp.read(1) and (expected is None or checksum == expected),
                "snapshot_component_mismatch")
        out.flush()
        os.fsync(out.fileno())
        out.seek(0)
        copy_stat = os.fstat(out.fileno())
        require(os.path.samestat(copy_stat, dst.lstat()) and not os.path.samestat(st, copy_stat)
                and "sha256:" + hashlib.file_digest(out, "sha256").hexdigest() == checksum,
                "snapshot_copy_failed")
        if uid is not None:
            os.fchown(out.fileno(), uid, uid)
        os.fchmod(out.fileno(), 0o400 if uid is None or dst.name == "root.ext4" else 0o600)
    return checksum


class Capture:
    """Root-private immutable inputs shared only until every child has a private copy."""
    def __init__(self, cfg, req):
        self.path = Path(tempfile.mkdtemp(prefix="capture-", dir=cfg.work_dir))
        self.inode = self.path.stat()
        self.hashes = {}
        self.op = req["op"]
        self.pending = set(req["children"])
        self.lock = threading.Lock()

    def release(self, owner):
        with self.lock:
            require(owner in self.pending, "changed_owner")
            if len(self.pending) == 1:
                require(os.path.samestat(self.inode, self.path.lstat()), "changed_capture")
                shutil.rmtree(self.path)
                sync_dir(self.path.parent)
            self.pending.remove(owner)


class Ticket:
    def __init__(self, req):
        self.req = req
        self.result = dict(ok=False, owner=req["owner"], op=req["op"], parent_ready=False)
        self.done = threading.Event()


class VM:
    def __init__(self, cfg, uid, owner, req):
        self.cfg, self.uid, self.owner, self.req = cfg, uid, owner, req
        self.stop = threading.Event()
        self.done = threading.Event()
        self.booted = False
        self.paused = False
        self.directory = None
        self.proc = None
        self.capture = None
        self.pending = False
        self.claimed = threading.Event()
        self.disconnected = threading.Event()
        self.requested = threading.Event()
        self.ticket = None
        self.space = 0

    def api(self, path, method="PUT", **fields):
        require(not self.stop.is_set(), "cancelled")
        conn = http.client.HTTPConnection("localhost", timeout=5)
        conn.sock = socket.socket(socket.AF_UNIX)
        try:
            conn.sock.settimeout(15 if path == "/snapshot/create" else 5)
            conn.sock.connect(str(self.api_path))
            conn.request(method, path, json.dumps(fields), {"Content-Type": "application/json"})
            with conn.getresponse() as response:
                if response.status != 204:
                    print("Firecracker API", path, response.status, flush=True)
                    raise Refused("configuration_failed")
        finally:
            conn.close()

    def launch(self):
        cfg = self.cfg
        self.directory = Path(tempfile.mkdtemp(prefix="vm-", dir=cfg.work_dir))
        self.inode = self.directory.lstat()
        sync_dir(cfg.work_dir)
        ident = "fc" + str(self.uid)
        jail = self.directory / cfg.firecracker.name / ident / "root"
        self.jail = jail
        self.api_path = jail / "run/firecracker.socket"
        require(len(os.fsencode(self.api_path)) < 108, "path_length")
        require(not self.stop.is_set(), "cancelled")
        fsize = self.req["disk_mb"]
        if cfg.live_fork:
            fsize = max(fsize, self.req["memory_mb"])
        self.proc = subprocess.Popen(
            ["unshare", "--net", str(cfg.jailer), "--exec-file", str(cfg.firecracker),
             "--id", ident, "--uid", str(self.uid), "--gid", str(self.uid),
             "--cgroup-version", "2", "--chroot-base-dir", str(self.directory),
             "--resource-limit", "fsize=" + str(fsize << 20)],
            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
        # Retain only the end of the boot log, and only until the control
        # stream opens. The guest's command output never enters this log.
        self.log = bytearray()
        self.drain = threading.Thread(target=self.drain_log, daemon=True)
        self.drain.start()
        end = time.monotonic() + 5
        while not self.api_path.exists():
            require(self.proc.poll() is None and not self.stop.is_set() and time.monotonic() < end,
                    "jailer_start")
            time.sleep(.02)
        proc = Path("/proc") / str(self.proc.pid)
        fields = dict(line.split(":", 1) for line in (proc / "status").read_text().splitlines())
        require(all(int(fields[key].split()[1]) == self.uid for key in ("Uid", "Gid")),
                "jailer_credentials")
        require(not os.path.samefile(proc / "ns/net", "/proc/self/ns/net"), "network_namespace")

        if self.capture is not None:
            self.restore()
            return self.connect()
        for source, name, expected in ((cfg.kernel, "kernel", cfg.kernel_digest),
                                       (cfg.rootfs, "root.ext4", cfg.image)):
            require(not self.stop.is_set(), "cancelled")
            target = jail / name
            with source.open("rb") as src, target.open("xb") as dst:
                shutil.copyfileobj(src, dst, 1 << 20)
                dst.flush()
                os.fchmod(dst.fileno(), 0o444)
            require(file_hash(target) == expected, "changed_asset")
        volume = jail / "work.ext4"
        with volume.open("xb") as f:
            os.posix_fallocate(f.fileno(), 0, self.req["disk_mb"] << 20)
        subprocess.run(["mkfs.ext4", "-q", "-F", "-E", "nodiscard", str(volume)],
                       check=True, timeout=15, stdin=subprocess.DEVNULL)
        os.chown(volume, self.uid, self.uid)
        os.chmod(volume, 0o600)
        self.api("/machine-config", vcpu_count=self.req["cpu"], mem_size_mib=self.req["memory_mb"])
        self.api("/boot-source", kernel_image_path="/kernel",
                 boot_args="console=ttyS0 reboot=k panic=1 pci=off root=/dev/vda ro "
                           "init=/sbin/boxmyagent-vmguest abx.owner=" + self.owner +
                           (" abx.live=1" if cfg.live_fork else ""))
        for drive in ("root", "work"):
            self.api("/drives/" + drive, drive_id=drive, path_on_host="/" + drive + ".ext4",
                     is_root_device=drive == "root", is_read_only=drive == "root")
        self.api("/vsock", guest_cid=3, uds_path="/control")
        self.api("/actions", action_type="InstanceStart")
        return self.connect()

    def connect(self, timeout=15):
        end = time.monotonic() + timeout
        while not self.stop.is_set() and time.monotonic() < end:
            require(self.proc.poll() is None, "guest_exited")
            sock = socket.socket(socket.AF_UNIX)
            try:
                sock.settimeout(2)
                sock.connect(str(self.jail / "control"))
                sock.sendall(b"CONNECT 5060\n")
                if re.fullmatch(rb"OK [0-9]+", read_line(sock, 64)):
                    return sock
            except (OSError, Refused):
                pass
            sock.close()
            self.stop.wait(.075)
        raise Refused("guest_unavailable")

    def limits(self):
        return {"root.ext4": self.cfg.rootfs.stat().st_size, "work.ext4": self.req["disk_mb"] << 20,
                "state": 16 << 20, "memory": self.req["memory_mb"] << 20}

    def snapshot(self, capture):
        """The guest already froze its workload and disconnected the old stream."""
        end = time.monotonic() + 20
        paths = {part: part for part in PARTS}
        for part in ("state", "memory"):
            paths[part] += "-" + secrets.token_hex(16)
        limits = self.limits()
        try:
            self.paused = True
            self.api("/vm", "PATCH", state="Paused")
            self.api("/snapshot/create", snapshot_type="Full",
                     snapshot_path="/" + paths["state"], mem_file_path="/" + paths["memory"])
            for part in PARTS:
                source = self.jail / paths[part]
                require(part == "state" or source.lstat().st_size == limits[part], "snapshot_size")
                capture.hashes[part] = verified_copy(
                    source, capture.path / part, limits[part], end, self.stop,
                    self.cfg.image if part == "root.ext4" else None)
            sync_dir(capture.path)
        finally:
            # A lost PATCH reply can also mean a successful pause. Always try
            # to resume, even for a partial snapshot or a failed disk copy.
            try:
                self.api("/vm", "PATCH", state="Resumed")
                self.paused = False
            finally:
                for part in ("state", "memory"):
                    (self.jail / paths[part]).unlink(missing_ok=True)

    def restore(self):
        end = time.monotonic() + 20
        limits = self.limits()
        for part in PARTS:
            verified_copy(self.capture.path / part, self.jail / part, limits[part], end,
                          self.stop, self.capture.hashes[part], self.uid)
        sync_dir(self.jail)
        self.api("/snapshot/load", snapshot_path="/state", resume_vm=False,
                 mem_backend={"backend_type": "File", "backend_path": "/memory"})
        # The private memory mapping remains live. No path is retained for a
        # second restore after a controller disconnect or command timeout.
        for part in ("state", "memory"):
            (self.jail / part).unlink()
        self.release_capture()
        self.api("/vm", "PATCH", state="Resumed")

    def release_capture(self):
        if self.capture is not None:
            self.capture.release(self.owner)
            self.capture = None

    def drain_log(self):
        with self.proc.stdout as src:
            while chunk := src.read1(8192):
                if not self.booted:
                    self.log.extend(chunk)
                    del self.log[:-2048]

    def terminate(self):
        if self.proc is not None:
            if self.proc.poll() is None:
                self.proc.kill()
            self.proc.wait(timeout=5)
            if not self.booted and hasattr(self, "drain"):
                self.drain.join(timeout=1)
                if self.log:
                    text = self.log.decode(errors="replace").replace(self.owner, "[owner]")
                    print("boot failure", self.uid, json.dumps(text), flush=True)

    def remove(self):
        self.release_capture()
        if self.directory is not None:
            require(os.path.samestat(self.inode, self.directory.lstat()), "changed_directory")
            shutil.rmtree(self.directory)
            sync_dir(self.cfg.work_dir)


class Fleet:
    def __init__(self, cfg):
        self.cfg = cfg
        self.live = getattr(cfg, "live_fork", False)
        self.lock = threading.Lock()
        self.stopping = threading.Event()
        self.active = {}
        self.retired = cfg.work_dir / ".retired"
        self.retired.mkdir(mode=0o700, exist_ok=True)
        require(not self.retired.is_symlink() and self.retired.is_dir() and
                all(p == self.retired for p in cfg.work_dir.iterdir()), "orphaned_jails")

    def marker(self, owner):
        return self.retired / hashlib.sha256(owner.encode()).hexdigest()

    def retire(self, owner):
        # A late start must not resurrect a VM after an earlier fence.
        try:
            with self.marker(owner).open("xb") as f:
                os.fsync(f.fileno())
        except FileExistsError:
            pass
        sync_dir(self.retired)

    def reserve(self, owner, req, restoring=False):
        with self.lock:
            require(not self.stopping.is_set(), "shutting_down")
            require(not self.marker(owner).exists() and owner not in self.active, "duplicate_owner")
            used = {vm.uid for vm in self.active.values()}
            uid = next((n for n in range(self.cfg.uid, self.cfg.uid + self.cfg.slots)
                        if n not in used), None)
            require(uid is not None, "capacity")
            need = sum(v.req["memory_mb"] for v in self.active.values()) + req["memory_mb"]
            require(need <= self.cfg.memory_mb, "capacity")
            # Reserve capacity for concurrent starts before staging either
            # filesystem. Leave working space for journal writes and cleanup.
            reserve = sum(v.space for v in self.active.values())
            space = (req["disk_mb"] << 20) + self.cfg.asset_size
            if restoring:
                space += (req["memory_mb"] + 16) << 20
            reserve += space
            require(shutil.disk_usage(self.cfg.work_dir).free >= reserve + (1 << 30), "storage")
            vm = VM(self.cfg, uid, owner, req)
            vm.space = space
            self.active[owner] = vm
            return vm

    def finish(self, vm):
        try:
            with self.lock:
                require(self.active.get(vm.owner) is vm, "identity_mismatch")
                self.retire(vm.owner)
        finally:
            vm.terminate()
        vm.remove()
        with self.lock:
            del self.active[vm.owner]
            vm.done.set()

    def fence(self, owner):
        with self.lock:
            self.retire(owner)
            vm = self.active.get(owner)
            if vm is None:
                return
            vm.stop.set()
        require(vm.done.wait(20), "fence_unconfirmed")

    def cleanup(self, vm):
        try:
            self.finish(vm)
        except HOST_ERRORS as exc:
            print("cleanup unconfirmed, quarantine slot", vm.uid, type(exc).__name__, flush=True)

    def claim(self, owner, op):
        with self.lock:
            vm = self.active.get(owner)
            require(vm is not None and vm.pending and vm.capture.op == op and
                    not vm.stop.is_set() and not self.stopping.is_set(), "invalid_attachment")
            vm.pending = False
            vm.claimed.set()
            return vm

    def expire(self, vm):
        end = time.monotonic() + ATTACH_TIMEOUT
        while not vm.stop.is_set() and not self.stopping.is_set() and time.monotonic() < end:
            if vm.claimed.wait(.1):
                return
        with self.lock:
            if not vm.pending:
                return
            vm.pending = False
        self.cleanup(vm)

    def snapshot(self, req):
        # Only the thread which owns the parent's relay can pause the VM.
        # It can accept one request at a time, and only after guest EOF.
        ticket = Ticket(req)
        with self.lock:
            vm = self.active.get(req["owner"])
        if vm is None or not vm.disconnected.wait(3):
            return ticket.result
        with self.lock:
            if not vm.disconnected.is_set() or vm.stop.is_set() or vm.ticket is not None:
                return ticket.result
            vm.ticket = ticket
            vm.requested.set()
        if not ticket.done.wait(30):
            vm.stop.set()
            return dict(ok=False, owner=vm.owner, op=req["op"], parent_ready=False)
        return ticket.result

    def reconnect(self, vm, client):
        with self.lock:
            vm.disconnected.set()
        until = time.monotonic() + 10
        while not vm.stop.is_set() and time.monotonic() < until:
            if vm.requested.wait(.1) or select.select([client], [], [], 0)[0]:
                break
        with self.lock:
            vm.disconnected.clear()
            ticket, vm.ticket = vm.ticket, None
            vm.requested.clear()
        require(ticket is not None, "snapshot_timeout")
        children = []
        guest = None
        try:
            try:
                # Include space for both the VMM's transient files and the
                # immutable source before accepting any more reservations.
                with self.lock:
                    limits = vm.limits()
                    vm.space = sum(limits.values()) + limits["state"] + limits["memory"]
                for owner in ticket.req["children"]:
                    children.append(self.reserve(owner, vm.req | {"owner": owner}, restoring=True))
                capture = Capture(self.cfg, ticket.req)
                for child in children:
                    child.capture = capture
                vm.snapshot(capture)
                require(not any(v.stop.is_set() for v in children), "child_cancelled")
            except HOST_ERRORS as exc:
                print("capture refused", type(exc).__name__, getattr(exc, "errno", ""), flush=True)
                for child in children:
                    self.cleanup(child)
                children.clear()
            finally:
                with self.lock:
                    vm.space = 0
            require(not vm.paused and not vm.stop.is_set(), "parent_unavailable")
            guest = vm.connect(timeout=4)
            require(not select.select([client], [], [], 0)[0], "lost_controller")
            if children:
                with self.lock:
                    for child in children:
                        child.pending = True
                        threading.Thread(target=self.expire, args=(child,)).start()
                ticket.result.update(ok=True, children=ticket.req["children"])
            ticket.result["parent_ready"] = True
            return guest
        finally:
            if not ticket.result["parent_ready"]:
                if guest is not None:
                    guest.close()
                for child in children:
                    self.cleanup(child)
            ticket.done.set()

    def handle(self, sock):
        vm = None
        streaming = False
        try:
            sock.settimeout(5)
            require(peer(sock) == self.cfg.controller_uid, "forbidden")
            action, owner, req = parse(read_line(sock, 4096), self.cfg.image, self.live)
            if action in ("start", "attach"):
                attach = action == "attach"
                vm = self.claim(owner, req["op"]) if attach else self.reserve(owner, req)
                guest = vm.launch()
                with self.lock:
                    vm.booted = True
                    vm.space = 0
                bind_timeout = 15 if attach else None
                while True:
                    with guest:
                        require(not vm.stop.is_set(), "cancelled")
                        if not streaming:
                            reply(sock, ok=True, owner=owner, **({"op": req["op"]} if attach else {}))
                            streaming = True
                        if not relay(sock, guest, vm.stop, bind_timeout) or not self.live:
                            break
                    guest = self.reconnect(vm, sock)
                    bind_timeout = 15
            elif action == "snapshot":
                reply(sock, **self.snapshot(req))
            else:
                if action == "fence":
                    self.fence(owner)
                flags = {"live_fork": True} if self.live and action == "check" else {}
                reply(sock, ok=True, owner=owner, **flags)
        except HOST_ERRORS as exc:
            code = str(exc) if isinstance(exc, Refused) else "supervisor_error"
            print("request refused", code, type(exc).__name__, getattr(exc, "errno", ""), flush=True)
            if not streaming:
                try:
                    reply(sock, ok=False, error=code)
                except OSError:
                    pass
        finally:
            sock.close()
            if vm is not None:
                self.cleanup(vm)


def prepare(cfg):
    require(os.geteuid() == 0 and platform.system() == "Linux" and
            platform.machine() == "x86_64", "requires_root_amd64_linux")
    require(1000 <= cfg.controller_uid < 65534 and 1 <= cfg.slots <= 32 and
            1000 <= cfg.uid < 65534 - cfg.slots and cfg.memory_mb >= 128,
            "invalid_limits")
    pwd.getpwuid(cfg.controller_uid)
    for uid in range(cfg.uid, cfg.uid + cfg.slots):
        for lookup in (pwd.getpwuid, grp.getgrgid):
            try:
                lookup(uid)
            except KeyError:
                pass
            else:
                raise Refused("uid_in_use")
    for path in (cfg.jailer, cfg.firecracker, cfg.kernel, cfg.rootfs):
        safe_path(path)
    require(all(os.access(p, os.X_OK) for p in (cfg.firecracker, cfg.jailer)), "not_executable")
    with open("/dev/kvm", "r+b", buffering=0) as kvm:
        require(stat.S_ISCHR(os.fstat(kvm.fileno()).st_mode) and fcntl.ioctl(kvm, 0xAE00) == 12,
                "kvm_unavailable")
    require(Path("/sys/fs/cgroup/cgroup.controllers").is_file(), "cgroup_v2_required")
    cfg.image = file_hash(cfg.rootfs)
    cfg.kernel_digest = file_hash(cfg.kernel)
    cfg.asset_size = cfg.kernel.stat().st_size + cfg.rootfs.stat().st_size
    cfg.work_dir.mkdir(mode=0o700, exist_ok=True)
    if not cfg.socket.parent.exists():
        cfg.socket.parent.mkdir(mode=0o700)
        cfg.socket.parent.chmod(0o711)
    safe_path(cfg.work_dir, True)
    safe_path(cfg.socket.parent, True)
    require(cfg.work_dir.stat().st_mode & 0o777 == 0o700, "work_dir_must_be_private")
    require(cfg.socket.parent.stat().st_mode & 0o001, "socket_directory_not_traversable")
    require(len(os.fsencode(cfg.socket)) < 108, "path_length")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for key in ("firecracker", "jailer", "kernel", "rootfs", "work-dir", "socket"):
        parser.add_argument("--" + key, type=Path, required=key not in ("work-dir", "socket"),
                            default={"work-dir": Path("/var/lib/boxmyagent-fc"),
                                     "socket": Path("/run/boxmyagent-fc/control.sock")}.get(key))
    parser.add_argument("--controller-uid", type=int, required=True)
    parser.add_argument("--uid", type=int, default=58001)
    parser.add_argument("--slots", type=int, default=8)
    parser.add_argument("--memory-mb", type=int, default=8192)
    parser.add_argument("--live-fork", action="store_true",
                        help="allow live forks on an independently qualified offline host")
    cfg = parser.parse_args()
    os.environ.clear()
    os.environ.update(PATH="/usr/sbin:/usr/bin:/sbin:/bin", LC_ALL="C")
    os.umask(0o077)
    prepare(cfg)
    lock = os.open(cfg.work_dir, os.O_RDONLY | os.O_DIRECTORY)
    fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
    fleet = Fleet(cfg)
    for sig in (signal.SIGTERM, signal.SIGINT):
        signal.signal(sig, lambda *_: fleet.stopping.set())
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(str(cfg.socket))
        try:
            os.chown(cfg.socket, cfg.controller_uid, -1)
            os.chmod(cfg.socket, 0o600)
            listener.listen(16)
            listener.settimeout(.5)
            print("ready", cfg.socket, cfg.image, flush=True)
            while not fleet.stopping.is_set():
                try:
                    client, _ = listener.accept()
                except TimeoutError:
                    continue
                threading.Thread(target=fleet.handle, args=(client,)).start()
        finally:
            fleet.stopping.set()
            cfg.socket.unlink()
            with fleet.lock:
                for vm in fleet.active.values():
                    vm.stop.set()


if __name__ == "__main__":
    main()
