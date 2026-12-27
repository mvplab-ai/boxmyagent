import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock

from boxmyagent import APIError, Client, Record
from boxmyagent_rl import SandboxEnv, _GUEST, _result, rollouts


class GuestTest(unittest.TestCase):
    """Only this test's hard-coded, trusted fixture runs locally."""

    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.source = self.root / "environment.py"
        self.source.write_bytes(b"""import os, sys
argv0 = os.path.basename(sys.argv[0])
def reset(seed):
    return seed, seed, {"name": __name__, "file": os.path.basename(__file__),
                        "argv": argv0}
def step(state, action):
    return state+1, state+1, action, True, False, {}
""")
        self.digest = hashlib.sha256(self.source.read_bytes()).hexdigest()

    def invoke(self, index, error=None):
        request = dict(digest=self.digest, nonce=str(index), episode="one", index=index, seed=7, action=4)
        (self.root / "request.json").write_text(json.dumps(request))
        p = subprocess.run([sys.executable, "-I", "-B", "-c", _GUEST], cwd=self.root,
                           env={}, capture_output=True, timeout=10)
        if error:
            self.assertNotEqual(p.returncode, 0)
            self.assertIn(error, p.stderr)
            return
        self.assertEqual(p.returncode, 0, p.stderr)
        return _result((self.root / "response.json").read_bytes(), str(index), index)

    def test_fresh_process_continuation(self):
        self.assertEqual(self.invoke(0), [7, {"name": "<run_path>", "file": "environment.py",
                                            "argv": "environment.py"}])
        self.invoke(2, b"out of sequence")
        self.assertEqual(self.invoke(1), [8, 4, True, False, {}])

    def test_digest_precedes_execution(self):
        self.source.write_bytes(b"raise AssertionError('changed source ran')")
        self.invoke(0, b"environment changed")
        self.assertFalse((self.root / "response.json").exists())


class Fixture(Client):
    """No client-side execution of the supplied environment."""

    timeout = 10

    def __init__(self):
        self.created = self.deleted = self.commands = 0
        self.fault = ""

    def request(self, method, path, body=None, **kwargs):
        if (method, path) == ("POST", "/sandboxes"):
            self.created += 1
            self.box = "sb_" + str(self.created)
            self.options = body
            return Record(id=self.box, operation_id="create")
        if path.startswith("/operations/"):
            state = "failed" if self.fault == "cleanup" and path.endswith("delete") else "succeeded"
            return Record(state=state, sandbox_id=self.box)
        if kwargs["generation"] != 1 or not path.startswith("/sandboxes/" + self.box):
            raise AssertionError("incorrect sandbox guard")
        if method == "DELETE":
            self.deleted += 1
            return Record(operation_id="delete")
        if method == "PUT":
            if path.endswith("request.json"):
                self.packet = json.loads(body)
            return Record()
        if path.endswith("response.json"):
            nonce = self.packet["nonce"]
            idx = self.packet["index"]
            data = [0, {}] if idx == 0 else [idx, 2, False, False, {}]
            return json.dumps({"nonce": "old" if self.fault == "stale" else nonce, "result": data}).encode()
        return Record(
            id=self.box,
            generation=1,
            state="running",
            policy_version=3,
            network="public" if self.fault == "egress" else "none",
            backend="local",
            image="python-tests",
            gpu_count=0,
        )

    def exec(self, target, argv, **options):
        self.commands += 1
        if (
            target != self.box
            or options["generation"] != 1
            or options["policy_version"] != 3
            or options["request_key"] != self.packet["nonce"]
        ):
            raise AssertionError("incorrect command guard")
        if self.fault == "lost":
            raise APIError({"error": {"code": "transport_error"}}, options["request_key"])
        self.cmd = Mock(id="cmd_" + str(self.commands))
        final = Record(
            id=self.cmd.id,
            sandbox_id=self.box,
            generation=1,
            state="succeeded",
            exit_code=0,
            outcome="unknown" if self.fault == "unknown" else "exited",
        )
        self.cmd.wait.side_effect = [TimeoutError(), final] if self.fault == "timeout" else [final]
        return self.cmd


class RLTest(unittest.TestCase):
    def setUp(self):
        self.client = Fixture()
        self.env = SandboxEnv(self.client, "raise AssertionError('guest only')", max_steps=1)

    def test_step_boundary_and_replay(self):
        with self.env as env:
            self.assertEqual(env.reset(42), (0, {}))
            self.assertEqual(self.client.options["policy"], {"network": "none", "lifetime": 600})
            action = {"move": [1]}
            self.assertEqual(env.step(action), (1, 2, False, True, {}))
            action["move"].append(2)
            record = env.trajectory
            self.assertEqual(record["steps"][0]["action"], {"move": [1]})
            with self.assertRaises(RuntimeError):
                env.step(1)
            self.assertEqual(record, env.replay(record))
            record["steps"][0]["reward"] = 0
            with self.assertRaisesRegex(ValueError, "diverged"):
                env.replay(record)
        self.assertEqual((self.client.created, self.client.deleted), (3, 3))

    def test_never_repeat_ambiguous_action(self):
        for fault in ("lost", "unknown", "stale", "timeout"):
            with self.subTest(fault=fault):
                self.setUp()
                self.env.reset()
                self.client.fault = fault
                with self.assertRaises((RuntimeError, TimeoutError, ValueError)):
                    self.env.step(1)
                with self.assertRaises(RuntimeError):
                    self.env.step(1)
                self.assertEqual(self.env.trajectory["steps"], [])
                self.assertEqual((self.client.commands, self.client.deleted), (2, 1))
                if fault == "timeout":
                    self.client.cmd.signal.assert_called_once_with()

    def test_wrong_network_rejected_before_upload(self):
        self.client.fault = "egress"
        with self.assertRaises(RuntimeError):
            self.env.reset()
        self.assertEqual((self.client.commands, self.client.deleted), (0, 1))

    def test_cleanup_failure_blocks_replacement(self):
        self.env.reset()
        self.client.fault = "cleanup"
        with self.assertRaisesRegex(RuntimeError, "cleanup unconfirmed"):
            self.env.reset()
        self.assertEqual(self.env.sandbox_id, "sb_1")
        self.assertEqual(self.client.created, 1)

    def test_data_and_admission_limits(self):
        for bad in (True, -1, 1.0, 0, 61):
            with self.assertRaises(ValueError):
                SandboxEnv(self.client, "x", timeout=bad)
        for seeds in ([], [False], range(257)):
            with self.assertRaises(ValueError):
                rollouts(self.client, "x", None, seeds)
        self.assertEqual(self.client.created, 0)
        for values in (
            [0, True, False, False, {}],
            [0, 1, 0, False, {}],
            [0, float("nan"), True, False, {}],
            [0, 1, False, False, []],
        ):
            with self.assertRaises(ValueError):
                _result(json.dumps({"nonce": "n", "result": values}).encode(), "n", 1)

    def test_policy_failure_always_cleans_up(self):
        def policy(obs, info, step):
            raise LookupError("trainer failed")

        with self.assertRaises(LookupError):
            rollouts(self.client, "x", policy, [0])
        self.assertEqual(self.client.deleted, 1)
