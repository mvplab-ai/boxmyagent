"""Offline supervisor tests. No root permission or machine rental required."""
import json
import os
import sys
from pathlib import Path
from types import SimpleNamespace
import socket
import tempfile
import threading
import unittest
from unittest.mock import Mock, patch

import supervisor as fc

IMAGE = "sha256:" + "b" * 64
OWNER = "a" * 64
START = dict(action="start", owner=OWNER, image=IMAGE, cpu=1, memory_mb=256, disk_mb=128)


def wire(data):
    return json.dumps(data).encode() + b"\n"


class HostChecks(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.cfg = SimpleNamespace(work_dir=Path(scratch.name), image=IMAGE, controller_uid=2002,
                                   uid=58001, slots=2, memory_mb=512, asset_size=1024000)
        self.fleet = fc.Fleet(self.cfg)

    def test_default_socket_paths(self):
        argv = ["supervisor.py", "--controller-uid", "2002", "--firecracker", "/opt/firecracker",
                "--jailer", "/opt/jailer", "--kernel", "/opt/vmlinux", "--rootfs", "/opt/root.ext4"]
        # Stop at the privilege boundary. No jail is created and no socket is bound.
        with patch.object(sys, "argv", argv), patch.object(os, "environ", {}), patch.object(os, "umask"), \
                patch.object(fc, "prepare", side_effect=fc.Refused("fixture")) as prepare:
            with self.assertRaisesRegex(fc.Refused, "fixture"):
                fc.main()
        cfg = prepare.call_args.args[0]
        self.assertEqual(cfg.work_dir, Path("/var/lib/boxmyagent-fc"))
        self.assertEqual(cfg.socket, Path("/run/boxmyagent-fc/control.sock"))
        jail = cfg.work_dir / "vm-12345678" / cfg.firecracker.name / "fc65533" / "root"
        for path in (cfg.socket, jail / "run/firecracker.socket", jail / "control"):
            self.assertLess(len(os.fsencode(path)), 108, path)

    def test_bad_input(self):
        self.assertEqual(fc.parse(wire(START), IMAGE)[1], OWNER)
        for invalid in (dict(path="/"), dict(action="other"), dict(image="latest"),
                        dict(memory_mb=0), dict(cpu=True), dict(cpu=8), dict(disk_mb=2**31),
                        dict(owner="../a"), dict(owner="A" * 64)):
            with self.subTest(invalid=invalid), self.assertRaises(fc.Refused):
                fc.parse(wire(START | invalid), IMAGE)

    def test_scope_and_late_start(self):
        vm = self.fleet.reserve(OWNER, START)
        self.assertNotEqual(vm.uid, self.fleet.reserve("c" * 64, START).uid)
        with self.assertRaisesRegex(fc.Refused, "duplicate_owner"):
            self.fleet.reserve(OWNER, START)
        with self.assertRaisesRegex(fc.Refused, "capacity"):
            self.fleet.reserve("d" * 64, START)
        self.fleet.fence("e" * 64)
        self.assertFalse(vm.stop.is_set())
        self.fleet.finish(vm)
        self.fleet.fence(OWNER)
        restarted = fc.Fleet(self.cfg)
        for fenced in (OWNER, "e" * 64):
            with self.assertRaisesRegex(fc.Refused, "duplicate_owner"):
                restarted.reserve(fenced, START)

    def test_unknown_jail_refuses_startup(self):
        jail = self.cfg.work_dir / "vm-orphan"
        jail.mkdir()
        with self.assertRaisesRegex(fc.Refused, "orphaned_jails"):
            fc.Fleet(self.cfg)
        self.assertTrue(jail.exists())

    def test_do_not_remove_replaced_directory(self):
        vm = self.fleet.reserve(OWNER, START)
        vm.directory = self.cfg.work_dir / "vm"
        vm.directory.mkdir()
        vm.inode = vm.directory.stat()
        vm.directory.rename(self.cfg.work_dir / "previous")
        vm.directory.mkdir()
        with self.assertRaisesRegex(fc.Refused, "changed_directory"):
            self.fleet.finish(vm)
        self.assertTrue(vm.directory.is_dir())
        self.assertFalse(vm.done.is_set())

    def test_storage_error_cannot_leave_a_writer_running(self):
        vm = self.fleet.reserve(OWNER, START)
        vm.proc = Mock()
        vm.proc.poll.return_value = None
        with patch.object(self.fleet, "retire", side_effect=OSError("ENOSPC")):
            with self.assertRaises(OSError):
                self.fleet.finish(vm)
        vm.proc.kill.assert_called_once()
        vm.proc.wait.assert_called_once()
        self.assertFalse(vm.done.is_set())
        self.assertIs(self.fleet.active[OWNER], vm)

    def request(self, obj, uid=2002):
        server, client = socket.socketpair()
        client.settimeout(3)
        with client, patch.object(fc, "peer", return_value=uid):
            client.sendall(wire(obj))
            self.fleet.handle(server)
            return json.loads(fc.read_line(client, 256))

    def test_peer_and_digest_gate(self):
        self.assertEqual(self.request(dict(action="check", owner=OWNER)), dict(ok=True, owner=OWNER))
        self.assertFalse(self.request(START, uid=2003)["ok"])
        self.assertFalse(self.request(START | {"image": "unrelated"})["ok"])
        self.assertFalse(self.fleet.active)

    def test_controller_disconnect_and_explicit_fencing(self):
        for fence, owner in ((True, OWNER), (False, "c" * 64)):
            with self.subTest(fence=fence):
                server, client = socket.socketpair()
                bridge, guest = socket.socketpair()
                guest.settimeout(3)
                client.settimeout(3)
                with client, guest, patch.object(fc, "peer", return_value=self.cfg.controller_uid), \
                        patch.object(fc.VM, "launch", return_value=bridge):
                    th = threading.Thread(target=self.fleet.handle, args=(server,))
                    th.start()
                    client.sendall(wire(START | {"owner": owner}) + b"pipelined\n")
                    self.assertEqual(json.loads(fc.read_line(client, 256)), dict(ok=True, owner=owner))
                    self.assertEqual(guest.recv(100), b"pipelined\n")
                    guest.sendall(b"response\n")
                    self.assertEqual(client.recv(100), b"response\n")
                    if fence:
                        self.assertTrue(self.request(dict(action="fence", owner=owner))["ok"])
                    else:
                        client.shutdown(socket.SHUT_RDWR)
                    th.join(timeout=3)
                    self.assertFalse(th.is_alive())
                    self.assertEqual(guest.recv(1), b"")
                    self.assertFalse(self.fleet.active)
                    self.assertTrue(self.request(dict(action="fence", owner=owner))["ok"])
                    self.assertFalse(self.request(START | {"owner": owner})["ok"])


if __name__ == "__main__":
    unittest.main()
