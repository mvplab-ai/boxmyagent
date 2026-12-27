"""Offline checks only. The clients, clock and receipt lookups are test doubles."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import bench


class Checks(unittest.TestCase):
    def test_permuted_complete_blocks(self):
        steps = list(bench.plan(3, 45, cart=True))
        self.assertEqual(steps, list(bench.plan(3, 45, cart=True)))
        self.assertNotEqual(steps, list(bench.plan(3, 46, cart=True)))
        self.assertEqual(len(steps), 3 * (4 * 4 + 4 * 3 + 2))
        self.assertEqual(len(set(steps)), len(steps))
        self.assertNotIn(("warm", "srt"), [(m, c) for m, _, c, _ in steps])
        while steps:
            mode, task, _, n = steps[0]
            block = steps[:len(bench.CLIENTS[mode])]
            self.assertEqual({(mode, task, c, n) for c in bench.CLIENTS[mode]}, set(block))
            del steps[:len(block)]

    def test_linear_interpolation_keeps_failures_and_outliers(self):
        steps = [("new", "true", "before", i) for i in range(1, 5)]
        rows = [dict(mode=m, workload=w, client=c, round=n, ms=value, ok=n != 2)
                for (m, w, c, n), value in zip(steps, [1, 890, 4, 1004])]
        group, = bench.summarize(rows, steps)
        self.assertEqual(group["durations_ms"], [1, 890, 4, 1004])
        self.assertEqual((group["failures"], group["p50_ms"], group["p95_ms"]), (1, 4, 904))
        self.assertIsNone(bench.percentile([], .5))
        self.assertEqual(bench.percentile([3], .95), 3)
        for changed in (rows[:-1], rows + rows, rows[::-1]):
            with self.assertRaises(bench.ProofError):
                bench.summarize(changed, steps)

    def test_real_test_payload_without_timing(self):
        with patch("builtins.print") as emit:
            exec(bench.TEST, {})
        emit.assert_called_once_with("3 passed")
        with self.assertRaises(SystemExit):
            exec(bench.TEST.replace(" + shipping", ""), {})

    def test_verify_run_status_and_removal(self):
        box = bench.Box.__new__(bench.Box)
        box.commands, box.runs, box.warm = set(), set(), "sb_bench"
        stderr = b"cmd_abc    boxmyagent logs cmd_abc --follow\n"
        info = dict(command_id="cmd_abc", run_id="run_abc", state="succeeded", exit_code=0,
                    dispatch_state="dispatched", outcome="exited", cleanup_status="removed")
        for field, value in (("state", "failed"), ("outcome", "unknown"), ("exit_code", 9),
                             ("dispatch_state", "uncertain"), ("cleanup_status", "pending"),
                             ("command_id", "cmd_fake"), ("run_id", "")):
            box.cli = Mock(return_value={**info, field: value})
            with self.assertRaises(bench.ProofError):
                box.verify("new", stderr)
        box.cli = Mock(return_value=info)
        for output in (b"", stderr * 2):
            with self.assertRaises(bench.ProofError):
                box.verify("new", output)
        with self.assertRaises(bench.ProofError):
            box.verify("warm", stderr)
        box.verify("new", stderr)
        with self.assertRaises(bench.ProofError):
            box.verify("new", stderr)
        self.assertEqual((box.commands, box.runs), ({"cmd_abc"}, {"run_abc"}))

    def test_guest_command_and_credential_isolation(self):
        box = bench.Box.__new__(bench.Box)
        box.exe, box.cwd, box.env, box.warm = "boxmyagent", Path("."), {}, "sb_abc"
        with patch.dict("os.environ", {"BOXMYAGENT_API_KEY": "must-never-leak"}), \
                patch.object(bench.Podman, "cli", return_value=json.dumps([{"Id": "a"*64}])):
            pod = bench.Podman("test-image", Path("."))
        pod.warm = "b"*64
        for mode in ("new", "warm"):
            for argv, _ in bench.WORK.values():
                for client in (pod, box):
                    cmd, _, env = client.invoke(mode, argv)
                    self.assertEqual(cmd[-len(argv):], argv)
                    self.assertNotIn("BOXMYAGENT_API_KEY", env)
                    if mode == "new" and client is pod:
                        self.assertEqual(cmd[2:6], ["--pull=never", "--rm", "--network", "none"])

    @patch.object(bench.time, "perf_counter_ns", return_value=100)
    @patch.object(bench, "run")
    def test_validate_guest_result_without_leaking_errors(self, run, _clock):
        fake = b"must-never-leak"
        for status, stdout, ok in ((0, b"42\n", True), (1, b"42\n", False), (0, fake, False)):
            run.return_value = subprocess.CompletedProcess([], status, stdout, fake)
            row = bench.sample(("new", "python", "srt", 1), {}, Path("/srt"))
            self.assertIs(row["ok"], ok)
            self.assertNotIn(fake.decode(), json.dumps(row))
        run.side_effect = subprocess.TimeoutExpired(fake, 60)
        row = bench.sample(("new", "true", "srt", 2), {}, Path("/srt"))
        self.assertFalse(row["ok"])
        self.assertNotIn(fake.decode(), json.dumps(row))

    def test_cleanup_scoped_to_run(self):
        pod = bench.Podman.__new__(bench.Podman)
        pod.label = "boxmyagent.bench=random"
        pod.cli = Mock(side_effect=["a"*64, "", ""])
        pod.close()
        self.assertEqual(pod.cli.call_args_list[0].args[-1], "label="+pod.label)
        self.assertEqual(pod.cli.call_args_list[1].args, ("rm", "--force", "--ignore", "a"*64))
        pod.cli = Mock(side_effect=["a"*64, "", "a"*64])
        with self.assertRaises(bench.ProofError):
            pod.close()
        box = bench.Box.__new__(bench.Box)
        box.warm = "sb_warm"
        box.cli = Mock(side_effect=[{}, {"items": [{}]}])
        with self.assertRaises(bench.ProofError):
            box.close()

    def test_kit_imports_are_separate(self):
        with tempfile.TemporaryDirectory() as temp:
            roots = [Path(temp)/s for s in ("before", "after")]
            for root in roots:
                folder = root/"scripts"
                folder.mkdir(parents=True)
                (folder/"local.py").write_text("kit = " + repr(root.name))
                (folder/"try-demo.py").write_text(
                    "import sys, pathlib\nsys.path.insert(0, str(pathlib.Path(__file__).parent))\nimport local\n")
            original = sys.path[:]
            versions = [bench.kit(root.resolve())["local"].kit for root in roots]
            self.assertEqual(versions, ["before", "after"])
            self.assertEqual(sys.path, original)


if __name__ == "__main__":
    unittest.main()
