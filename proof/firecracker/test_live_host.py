"""Real Unix relays, checkpoint bytes and cleanup with simulated jailers."""
import hashlib
import json
import os
from pathlib import Path
import socket
import tempfile
import threading
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

import supervisor as fc


FOREGROUND = "1" * 64
CHILDREN = [c * 64 for c in "abcd"]
OP = "f" * 64
DATA = {"root.ext4": b"immutable", "work.ext4": b"live-data", "state": b"state", "memory": b"in-memory"}
IMAGE = "sha256:" + hashlib.sha256(DATA["root.ext4"]).hexdigest()
START = dict(action="start", image=IMAGE, owner=FOREGROUND, cpu=1, memory_mb=128, disk_mb=64)
SNAPSHOT = dict(action="snapshot", image=IMAGE, owner=FOREGROUND, op=OP, children=CHILDREN)


def attach(owner, op=OP):
    return dict(action="attach", image=IMAGE, owner=owner, op=op)


def wire(req):
    return json.dumps(req).encode() + b"\n"


class LiveHost(unittest.TestCase):
    def setUp(self):
        root = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.config = SimpleNamespace(work_dir=root, live_fork=True, image=IMAGE, controller_uid=2002,
                                      uid=58001, slots=5, memory_mb=1024, asset_size=4096)
        self.fleet = fc.Fleet(self.config)
        self.clients, self.guests, self.calls, self.threads, self.loaded = [], {}, [], [], {}
        self.fault = ""

        def connect(vm, timeout=15):
            if self.fault == "reconnect":
                raise fc.Refused("reconnect")
            bridge, guest = socket.socketpair()
            guest.settimeout(3)
            self.guests[vm.owner] = guest
            return bridge

        def launch(vm):
            jail = vm.directory = vm.jail = root / vm.owner
            jail.mkdir()
            vm.inode = jail.stat()
            if vm.capture is None:
                for name in ("root.ext4", "work.ext4"):
                    (jail / name).write_bytes(DATA[name])
            else:
                vm.restore()
            return vm.connect()

        def api(vm, path, method="PUT", **body):
            self.calls.append((vm.owner, path, method, body.get("state")))
            if self.fault == "pause" and body.get("state") == "Paused":
                raise TimeoutError("pause reply lost")
            if self.fault == "resume" and body.get("state") == "Resumed":
                raise fc.Refused("failed resume")
            if path == "/snapshot/create":
                for k, part in (("snapshot_path", "state"), ("mem_file_path", "memory")):
                    (vm.jail / body[k].lstrip("/")).write_bytes(DATA[part])
                if self.fault == "disk":
                    (vm.jail / "work.ext4").unlink()
            if path == "/snapshot/load":
                self.loaded[vm.owner] = {
                    name: ((vm.jail / name).stat().st_ino, (vm.jail / name).read_bytes())
                    for name in fc.PARTS
                }
                # Keep inodes observable even after state and memory are unlinked.
                for name in ("memory", "state"):
                    os.link(vm.jail / name, vm.jail / (name + ".mapped"))

        self.enterContext(patch.object(fc, "peer", return_value=self.config.controller_uid))
        self.enterContext(patch.object(fc.VM, "launch", launch))
        self.enterContext(patch.object(fc.VM, "connect", connect))
        self.enterContext(patch.object(fc.VM, "api", api))
        self.enterContext(patch.object(fc.VM, "limits", return_value={k: len(v) for k, v in DATA.items()}))
        self.enterContext(patch.object(fc.os, "fchown"))
        self.allocate = self.enterContext(patch.object(fc.os, "posix_fallocate", create=True))
        self.addCleanup(self.stop)

    def stop(self):
        self.fleet.stopping.set()
        with self.fleet.lock:
            remaining = list(self.fleet.active.values())
        for vm in remaining:
            vm.stop.set()
        for client in self.clients:
            client.close()
        for thread in self.threads:
            thread.join(3)
            self.assertFalse(thread.is_alive())
        for vm in remaining:
            self.assertTrue(vm.done.wait(3))
        for guest in self.guests.values():
            guest.close()
        self.assertFalse(self.fleet.active)
        self.assertEqual(list(self.config.work_dir.iterdir()), [self.fleet.retired])

    def request(self, req):
        server, client = socket.socketpair()
        self.clients.append(client)
        client.settimeout(4)
        thread = threading.Thread(target=self.fleet.handle, args=(server,))
        self.threads.append(thread)
        if req is not None:
            client.sendall(wire(req))
        thread.start()
        return json.loads(fc.read_line(client, 4096))

    def begin(self):
        self.assertEqual(self.request(START), {"ok": True, "owner": FOREGROUND})
        client = self.clients[-1]
        self.freeze(client)
        return client

    def freeze(self, client):
        guest = self.guests[FOREGROUND]
        guest.sendall(b"final output\nfrozen\n")
        guest.close()
        self.assertEqual(fc.read_line(client, 40), b"final output")
        self.assertEqual(fc.read_line(client, 40), b"frozen")

    def check_stream(self, client, owner):
        client.sendall(b"bind\n")
        self.assertEqual(fc.read_line(self.guests[owner], 32), b"bind")
        self.guests[owner].sendall(b"new channel\n")
        self.assertEqual(fc.read_line(client, 32), b"new channel")

    def test_live_opt_in_and_request_identity(self):
        self.assertTrue(self.request(dict(action="check", image=IMAGE))["live_fork"])
        for req in (SNAPSHOT, attach(CHILDREN[0])):
            with self.assertRaises(fc.Refused):
                fc.parse(wire(req), IMAGE)
        for change in (dict(image="other"), dict(owner="../"), dict(path="/"), dict(op="old"),
                       dict(children=[]), dict(children=[FOREGROUND]), dict(children=[False]),
                       dict(children=CHILDREN + ["e" * 64]), dict(children=[CHILDREN[0]] * 2)):
            with self.subTest(change=change), self.assertRaises(fc.Refused):
                fc.parse(wire(SNAPSHOT | change), IMAGE, True)
        with patch.object(fc, "peer", return_value=303):
            # The kernel peer check must refuse without reading a single byte.
            self.assertFalse(self.request(None)["ok"])

    def test_restore_four_private_copies_and_repeat(self):
        parent = self.begin()
        self.assertEqual(self.request(SNAPSHOT), dict(ok=True, owner=FOREGROUND, op=OP,
                                                     children=CHILDREN, parent_ready=True))
        self.check_stream(parent, FOREGROUND)
        self.assertEqual(self.calls, [(FOREGROUND, "/vm", "PATCH", "Paused"),
                                      (FOREGROUND, "/snapshot/create", "PUT", None),
                                      (FOREGROUND, "/vm", "PATCH", "Resumed")])
        self.assertFalse(self.request(attach(CHILDREN[0], "e" * 64))["ok"])
        (self.fleet.active[FOREGROUND].jail / "work.ext4").write_bytes(b"post-fork")
        for owner in CHILDREN:
            self.assertEqual(self.request(attach(owner)), dict(ok=True, owner=owner, op=OP))
            self.check_stream(self.clients[-1], owner)
            self.assertFalse(self.request(attach(owner))["ok"])
            (self.fleet.active[owner].jail / "work.ext4").write_text(owner)
        self.assertEqual(len(self.loaded), 4)
        self.assertEqual(self.allocate.call_count, 4)
        for call in self.allocate.call_args_list:
            self.assertEqual(call.args[1:], (0, len(DATA["work.ext4"])))
        for part in fc.PARTS:
            self.assertEqual({c[part][1] for c in self.loaded.values()}, {DATA[part]})
            self.assertEqual(len({c[part][0] for c in self.loaded.values()}), 4)
        self.assertFalse(list(self.config.work_dir.glob("capture-*")))
        self.freeze(parent)
        # A rejected group must not retire a different, already active child.
        self.assertEqual(self.request(SNAPSHOT), dict(ok=False, parent_ready=True,
                                                     owner=FOREGROUND, op=OP))
        self.assertEqual(len(self.fleet.active), 5)
        self.check_stream(parent, FOREGROUND)

    def test_partial_copy_resumes_parent(self):
        self.fault = "disk"
        parent = self.begin()
        self.assertEqual(self.request(SNAPSHOT), dict(ok=False, parent_ready=True,
                                                     owner=FOREGROUND, op=OP))
        self.assertEqual(self.calls[-1][3], "Resumed")
        self.check_stream(parent, FOREGROUND)
        self.assertEqual(list(self.fleet.active), [FOREGROUND])
        self.assertFalse(list(self.config.work_dir.glob("capture-*")))
        self.assertFalse(self.request(attach(CHILDREN[2]))["ok"])

    def test_zero_component_and_partial_binding(self):
        with tempfile.TemporaryDirectory() as directory:
            src, dst = Path(directory) / "source", Path(directory) / "memory"
            payload = fc.ZERO_BLOCK + b"z" * len(fc.ZERO_BLOCK) + fc.ZERO_BLOCK
            src.write_bytes(payload)
            digest = fc.verified_copy(src, dst, len(payload), time.monotonic() + 3, threading.Event())
            self.assertEqual(dst.read_bytes(), payload)
            self.assertEqual(digest, fc.file_hash(src))
        a, b = socket.socketpair()
        c, d = socket.socketpair()
        with a, b, c, d:
            a.sendall(b"{")
            with self.assertRaisesRegex(fc.Refused, "bind_timeout"):
                fc.relay(b, c, threading.Event(), .05)

    def test_lost_pause_reply_still_resumes(self):
        self.fault = "pause"
        parent = self.begin()
        self.assertEqual(self.request(SNAPSHOT), dict(ok=False, parent_ready=True,
                                                     owner=FOREGROUND, op=OP))
        self.assertEqual(self.calls[-1][3], "Resumed")
        self.check_stream(parent, FOREGROUND)

    def test_failed_resume_retires_all(self):
        self.fault = "resume"
        parent = self.begin()
        self.assertEqual(self.request(SNAPSHOT), dict(ok=False, parent_ready=False,
                                                     owner=FOREGROUND, op=OP))
        self.assertEqual(parent.recv(1), b"")
        self.assertFalse(self.loaded)

    def test_tampered_component_blocks_restore_and_pending_fence(self):
        self.begin()
        self.assertTrue(self.request(SNAPSHOT)["ok"])
        a, *pending = CHILDREN
        capture = self.fleet.active[a].capture.path
        memory = capture / "memory"
        memory.chmod(0o600)
        memory.write_bytes(b"bad-bytes")
        self.assertFalse(self.request(attach(a))["ok"])
        self.assertFalse(self.loaded)
        for owner in pending:
            self.assertTrue(self.request(dict(action="fence", owner=owner))["ok"])
            self.assertFalse(self.request(attach(owner))["ok"])
        self.assertFalse(capture.exists())

    def test_unclaimed_expiry_and_controller_disconnect(self):
        parent = self.begin()
        with patch.object(fc, "ATTACH_TIMEOUT", .1):
            self.assertTrue(self.request(SNAPSHOT)["ok"])
            parent.close()
            until = time.monotonic() + 2
            while self.fleet.active and time.monotonic() < until:
                time.sleep(.02)
        self.assertFalse(self.fleet.active)
        self.assertFalse(list(self.config.work_dir.glob("capture-*")))


if __name__ == "__main__":
    unittest.main()
