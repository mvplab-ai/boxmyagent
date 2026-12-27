"""Offline checks for the paired SDK proof. No guest, controller or real clock."""
from itertools import count
from pathlib import Path
import sys
import unittest
from unittest.mock import Mock, patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import sdk


class SDKProof(unittest.TestCase):
    def test_modules_are_isolated(self):
        root = Path(__file__).resolve().parents[2]
        first, second = sdk.load_sdk(root), sdk.load_sdk(root)
        self.assertIsNot(first.Client, second.Client)
        self.assertIs(first.Client.request.__globals__["Client"], first.Client)

    def test_seeded_pairs(self):
        rows = list(sdk.plan(2, 45))
        self.assertEqual(rows, list(sdk.plan(2, 45)))
        self.assertEqual(len(rows), 12)
        for i in range(0, len(rows), 2):
            (a, left, n), (b, right, m) = rows[i:i+2]
            self.assertEqual((a, n), (b, m))
            self.assertEqual({left, right}, {"before", "after"})

    def test_audit_window_and_order(self):
        def get(command):
            return dict(action="GET commands", command_id=command, result=200)
        rows = [get("step"), get("step"), dict(action="GET operations", result=200),
                get("reset"), dict(action="GET audit"), get("earlier")]
        counts, ids = sdk.read_counts(rows)
        self.assertEqual(counts, dict(commands=3, runs=0, operations=1))
        self.assertEqual(list(ids.items()), [("reset", 1), ("step", 2)])
        with self.assertRaisesRegex(RuntimeError, "audit"):
            sdk.read_counts(rows[:3])

    def test_pooled_step_percentiles_preserve_raw_durations(self):
        samples = [dict(workload="episode", client="before", round=i, ms=100, reset_ms=5,
                        close_ms=5, steps_ms=steps) for i, steps in enumerate(([1, 2, 3], [4, 5, 10]), 1)]
        steps = next(r for r in sdk.summary(samples) if r["workload"] == "step")
        self.assertEqual(steps["durations_ms"], [1, 2, 3, 4, 5, 10])
        self.assertEqual((steps["p50_ms"], steps["p95_ms"]), (3.5, 8.75))

    def test_toy_transitions_and_confirmed_close(self):
        # Exercise only this proof's trusted constant with an artificial clock.
        toy = {}
        exec(sdk.SOURCE, toy)
        env = Mock(sandbox_id="episode")
        env.__enter__ = Mock(return_value=env)
        env.__exit__ = Mock(side_effect=lambda *_: setattr(env, "sandbox_id", None))
        state, obs, info = toy["reset"](45)
        env.reset.return_value = obs, info
        steps = []
        for action in sdk.ACTIONS:
            state, *reply = toy["step"](state, action)
            steps.append(tuple(reply))
        env.step.side_effect = steps * 2
        client, row = Mock(), {}
        with patch.object(sdk, "perf_counter_ns", side_effect=count(0, 1000000)):
            client.sandbox.return_value.state = "destroyed"
            sdk.episode(client, Mock(return_value=env), 45, row)
            self.assertEqual(row["rewards"], [-1, -2, 10])
            self.assertEqual(row["steps_ms"], [1, 1, 1])
            client.sandbox.assert_called_once_with("episode")
            client.sandbox.return_value.state = "running"
            env.sandbox_id = "next"
            with self.assertRaisesRegex(RuntimeError, "cleanup"):
                sdk.episode(client, Mock(return_value=env), 45, {})
