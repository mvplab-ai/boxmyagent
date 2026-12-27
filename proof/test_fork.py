"""Portable invariant tests. None represent VM/KVM evidence."""
import contextlib
import hashlib
import io
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import fork


class Stub:
    def __init__(self, base, name):
        self.name = name
        self.root = base / name
        self.root.mkdir()
        self.ident = fork.identity(name, "fork-1", fork.now()+60_000)
        self.frozen = True
        self.stopped = False
        self.releases = 0
        self.calls = []
        self.witness = None

    def reconnect(self, expected):
        if expected != self.ident or self.stopped:
            raise AssertionError("invalid reattachment")
        # Each simulated VM persists its one release independently of the
        # process driving capture, just as a real guest survives ctl exit.
        marker = self.root / "released"
        if marker.exists():
            self.releases, self.frozen, self.witness = 1, False, marker.read_text()
        return {"frozen": self.frozen, "seq": int(self.name=="parent"), "identity": self.ident,
                "reseeds": int(self.name!="parent"), "populated": True,
                "witness_sha256": hashlib.sha256(self.witness.encode()).hexdigest() if self.witness else "",
                "tasks": ["2", "3", "4"], "expected_tasks": ["2", "3", "4"],
                "writer": "1", "worker_marker": "worker", "releases": self.releases}

    def restore(self, snapshot, manifest, parent, frozen):
        self.copied = {
            part: fork.copy(snapshot / part, self.root / part, os.getuid(), manifest[part])
            for part in fork.PARTS
        }

    def stop(self):
        self.stopped = True

    def call(self, path, *args, **kw):
        self.calls.append((path, kw))

    def guest(self, action, **kwargs):
        if action == "release":
            with (self.root / "released").open("x") as out:
                out.write(kwargs["Witness"])
            self.witness = kwargs["Witness"]
            self.releases += 1
            self.frozen = False
        if action in ("freeze", "release"):
            return self.reconnect(self.ident)

    def resume(self):
        self.call("/vm", state="Resumed")
        (self.root / "resumed").touch(exist_ok=False)


class ProofTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if os.environ.get("BOXMYAGENT_TEST_FORKCTL"):
            cls.controller = str(Path(os.environ["BOXMYAGENT_TEST_FORKCTL"]).resolve(strict=True))
            return
        directory = tempfile.TemporaryDirectory()
        cls.addClassCleanup(directory.cleanup)
        cls.controller = str(Path(directory.name).resolve() / "forkctl")
        subprocess.run(["go", "build", "-o", cls.controller, "./proof/forkctl"],
                       cwd=Path(__file__).resolve().parents[1], check=True)

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.base = Path(tmp.name)
        self.vms = [Stub(self.base, name) for name in fork.NAMES]
        self.parent, self.a, self.b = self.vms
        self.witness = {"parent": "p", "a": "a1", "b": "b1"}
        self.parent.controller = self.controller
        fork.reserve(self.base,self.vms)
        fork.record(self.base, frozen=self.parent.reconnect(self.parent.ident))
        self.parent_witness = fork.record(self.base)["witness"]["parent"]

    def commit(self):
        def evidence(vm):
            for part in fork.PARTS:
                (vm.root / part).write_bytes(part.encode())
            hashes = {p:fork.digest(vm.root / p) for p in fork.PARTS}
            return fork.snapshot_evidence(vm,vm.reconnect(vm.ident),hashes)
        fork.controller(self.base,self.parent,"capture",Capture=evidence(self.parent))
        self.parent.guest("release",Witness=self.parent_witness)
        # No decision is published to the supervisor. This emulates an exit
        # after the controller commits but before the caller sees its reply.
        fork.controller(self.base,self.parent,"commit",
                        Observed=self.parent.reconnect(self.parent.ident),
                        Stages=[evidence(self.a), evidence(self.b)])

    def recover_twice(self):
        first = fork.reconcile(self.base, self.vms, "success")
        state = fork.record(self.base)
        self.assertEqual(first, fork.reconcile(self.base, self.vms, "success"))
        self.assertEqual(state, fork.record(self.base))
        return first

    def test_precommit_abort(self):
        self.assertEqual(self.recover_twice(), [self.parent])
        self.assertEqual(self.parent.releases, 1)
        self.assertEqual(self.parent.witness, self.parent_witness)
        self.assertEqual(fork.record(self.base)["active"], ["parent"])
        for child in self.vms[1:]:
            self.assertTrue(child.stopped)
            self.assertEqual(child.releases, 0)
            self.assertFalse(child.root.exists())

    def test_abort_cannot_hide_an_escaped_worker(self):
        fork.record(self.base, staged=["a"])
        self.a.frozen = False
        with self.assertRaisesRegex(RuntimeError, "freeze"):
            fork.reconcile(self.base, self.vms, "before-commit")
        self.assertFalse(self.a.stopped)
        self.assertNotIn("decision", fork.record(self.base))

    def test_commit_only_releases_pending(self):
        self.commit()
        permit = fork.controller(self.base,self.parent,"release",
                                 Observed=self.a.reconnect(self.a.ident))["Witness"]
        self.a.guest("release", Witness=permit)
        self.assertEqual(self.recover_twice(), self.vms)
        self.assertEqual([v.releases for v in self.vms], [1, 1, 1])
        self.assertTrue(self.b.witness and self.b.witness != permit)

    def test_controller_commit_survives_lost_reply(self):
        self.commit()
        self.assertNotIn("decision", fork.record(self.base))
        self.assertEqual(self.recover_twice(), self.vms)
        self.assertEqual([vm.releases for vm in self.vms], [1,1,1])
        result=fork.controller(self.base,self.parent,"inspect")
        self.assertEqual(result["State"], "succeeded")
        self.assertEqual(result["Released"], ["a","b"])
        self.assertFalse(result["Witness"] or result["ParentWitness"])

    @patch("fork.time.sleep")
    def test_every_supervisor_boundary(self, _sleep):
        for case in fork.CASES:
            with self.subTest(case=case), tempfile.TemporaryDirectory() as tmp, contextlib.ExitStack() as stack:
                base = Path(tmp)
                vms = [Stub(base, name) for name in fork.NAMES]
                vms[0].controller = self.controller
                for vm in vms:
                    vm.recorder = stack.enter_context(socket.socket(socket.AF_UNIX))
                    vm.recorder.bind(str(vm.root / "recorder"))
                    vm.recorder.listen()
                for part in fork.PARTS:
                    (vms[0].root / part).write_bytes(part.encode())
                fork.reserve(base, vms)
                with contextlib.redirect_stdout(io.StringIO()):
                    live, _ = fork.supervise(base, vms, case)
                result = fork.controller(base, vms[0], "inspect")
                self.assertEqual(result["Decision"], "abort" if case in fork.ABORT else "commit")
                self.assertEqual(result["Released"] or [], [] if case in fork.ABORT else ["a", "b"])
                self.assertEqual(len(live), 1 if case in fork.ABORT else 3)
                self.assertTrue(all(vm.releases == 1 for vm in live))

    def test_wrong_thaw_blocks_further_release(self):
        self.commit()
        self.a.guest("release",Witness="foreign")
        with self.assertRaises(subprocess.CalledProcessError):
            self.recover_twice()
        self.assertEqual(self.b.releases,0)

    def test_supervisor_cannot_invent_commit(self):
        fork.record(self.base,decision="commit")
        with self.assertRaisesRegex(RuntimeError,"decision mismatch"):
            self.recover_twice()
        self.assertEqual([vm.releases for vm in self.vms], [0,0,0])

    def test_no_replacement_after_commit(self):
        self.commit()
        self.b.ident["Instance"] = "replacement"
        with self.assertRaisesRegex(RuntimeError, "lost reservations"):
            self.recover_twice()
        self.assertEqual([v.releases for v in self.vms], [1, 0, 0])

    @patch("fork.time.sleep")
    def test_second_disk_failure(self, sleep):
        for part in fork.PARTS[:2]:
            (self.parent.root / part).write_bytes(b"sample")
        with contextlib.redirect_stdout(io.StringIO()):
            fork.capture(self.base, self.vms, "second-disk")
        sleep.assert_called_once()
        self.assertGreater(sleep.call_args.args[0], 6)
        self.assertEqual(self.parent.calls[-1], ("/vm", {"state": "Resumed"}))
        self.assertNotIn("manifest", fork.record(self.base))
        self.assertEqual(self.recover_twice(), [self.parent])
        self.assertFalse((self.base / "snapshot").exists())

    @patch("fork.time.sleep")
    def test_controller_exits_after_disk_failure_and_resume(self, _sleep):
        # Real process exit and durable SQLite state. The VM operations are
        # stubs, and the long hold is exercised separately in the live trial.
        for vm in self.vms:
            vm.recorder = socket.socket(socket.AF_UNIX)
            self.addCleanup(vm.recorder.close)
            vm.recorder.bind(str(vm.root / "recorder"))
            vm.recorder.listen()
        for part in fork.PARTS[:2]:
            (self.parent.root / part).write_bytes(b"original disk")
        with contextlib.redirect_stdout(io.StringIO()):
            live, _ = fork.supervise(self.base, self.vms, "second-disk-restart")
        state = fork.record(self.base)
        self.assertEqual(state["disk_failure"], "work.ext4")
        self.assertNotIn("manifest", state)
        self.assertEqual(state["decision"], "abort")
        self.assertEqual(live, [self.parent])
        self.assertTrue((self.parent.root / "resumed").is_file())
        self.assertEqual([v.releases for v in self.vms], [1, 0, 0])
        self.assertFalse((self.base / "snapshot").exists())
        self.assertEqual(state["released"], ["a", "b"])

    def test_parent_thaw_requires_unchanged_frozen_workload(self):
        baseline = self.parent.reconnect(self.parent.ident)
        for field, value in {
            "seq": 2, "writer": "changed", "worker_marker": "other",
            "tasks": ["2", "3", "5"], "populated": False, "releases": 1,
            "identity": dict(self.parent.ident, Command="replaced"), "reseeds": 1,
        }.items():
            with self.subTest(field=field), patch.object(
                self.parent, "reconnect", return_value=dict(baseline, **{field: value})
            ):
                with self.assertRaises(RuntimeError):
                    fork.reconcile(self.base, self.vms, "before-thaw")
                self.assertEqual(self.parent.releases, 0)

    def test_late_thaw_is_refused_before_release(self):
        fork.record(self.base, start_ms=fork.now()-10001)
        with self.assertRaisesRegex(RuntimeError, "deadline"):
            fork.reconcile(self.base, self.vms, "before-thaw")
        self.assertEqual(self.parent.releases, 0)

    def test_mismatch_and_collision(self):
        source, target = self.base / "source", self.base / "target"
        source.write_bytes(b"good")
        expected = fork.digest(source)
        source.write_bytes(b"evil")
        with self.assertRaisesRegex(RuntimeError, "invalid snapshot"):
            fork.copy(source, target, os.getuid(), expected)
        with self.assertRaises(FileExistsError):
            fork.copy(source, target, os.getuid())

    def test_recorder_real_unix_socket(self):
        with socket.socket(socket.AF_UNIX) as server, socket.socket(socket.AF_UNIX) as client:
            path = str(self.base / "recorder")
            server.bind(path)
            server.listen()
            client.connect(path)
            client.sendall(b"op1 worker a1\n")
            with contextlib.redirect_stdout(io.StringIO()):
                fork.collect(self.base, {server: "a"}, .01)
            self.assertEqual(client.recv(1), b"1")
        receipt = (self.base / "receipts.jsonl").read_text()
        self.assertIn('"source": "a"', receipt)
        self.assertIn('"witness": "a1"', receipt)
        self.assertIn('"marker": "worker"', receipt)

    def test_delayed_early_write_is_never_authorized(self):
        # A send before commit could reach the recorder after commit.
        for witness, marker in (("unreleased", "worker"), ("p", "worker"), ("a1", "restarted")):
            late = [dict(job="op1", source="a", decision="commit", marker=marker, witness=witness)]
            with self.assertRaisesRegex(RuntimeError, "unauthorized worker"):
                fork.check_receipts(late, ["a"], "op1", "worker", self.witness)

    def test_incomplete_freeze_refused_before_pause(self):
        with patch.object(self.parent, "guest", return_value={
                "frozen": True, "populated": True, "tasks": ["2", "3"],
                "expected_tasks": ["2", "3", "4"], "releases": 0}):
            with self.assertRaisesRegex(RuntimeError, "freeze"):
                fork.capture(self.base, self.vms, "success")
        self.assertFalse(self.parent.calls)

    def test_reconnect_waits_for_new_reseed(self):
        stale = {"identity": self.parent.ident, "reseeds": 1}
        fresh = dict(stale, reseeds=2)
        with patch.object(self.a, "guest", side_effect=[stale, fresh]) as guest:
            self.assertIs(fork.VM.reconnect(self.a, self.parent.ident, baseline=1), fresh)
            self.assertEqual(guest.call_count, 2)

    def test_receipt_guard(self):
        receipts = [dict(job="op1", source=name, decision="commit", marker="worker", witness=self.witness[name]) for name in fork.NAMES]
        fork.check_receipts(receipts, fork.NAMES, "op1", "worker", self.witness)
        for invalid in (receipts[:-1], receipts + receipts[:1], receipts[:2] + [dict(receipts[2], decision=None)]):
            with self.assertRaises(RuntimeError):
                fork.check_receipts(invalid, fork.NAMES, "op1", "worker", self.witness)


if __name__ == "__main__":
    unittest.main()
