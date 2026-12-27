import hashlib
import json
import unittest
from types import SimpleNamespace
from unittest.mock import Mock, patch

from stress import Slot, overlap, percentiles, verify, verify_receipts


class AcceptanceTests(unittest.TestCase):
    def test_forged_or_duplicate_receipts(self):
        token = "example"

        def row(i):
            start = 1 + i * 10**10
            return [token, i, hashlib.sha256(f"{token}:{i}".encode()).hexdigest(), start, start + 10**9]

        def check(rows):
            return verify_receipts("\n".join(json.dumps(r) for r in rows).encode(), token, 2, 1)

        self.assertEqual(check([row(0), row(1)]), (1, 10**9 + 1))
        for forged in (
            ["different", *row(1)[1:]],
            [token, 1, "incorrect", *row(1)[3:]],
            row(0),
            [*row(1)[:3], 1, 2],
        ):
            with self.assertRaises(RuntimeError):
                check([row(0), forged])
        with self.assertRaises(RuntimeError):
            check([row(0)])

    def test_simultaneous_execution_required(self):
        self.assertEqual(overlap([(0, 500_000_000), (150_000_000, 900_000_000)]), 350)
        with self.assertRaises(RuntimeError):
            overlap([(0, 500_000_000), (500_000_000, 900_000_000)])
        self.assertEqual(
            percentiles([i / 1000 for i in range(100, 0, -1)]),
            {"samples": 100, "p50_ms": 50, "p95_ms": 95, "p99_ms": 99},
        )

    def test_unexpected_overflow_triggers_cleanup_of_all_slots(self):
        api = Mock()
        api.request.side_effect = [SimpleNamespace(ok=True, project="demo"), {"items": []}, {"items": []}]
        args = SimpleNamespace(project="demo", sandboxes=3)
        closed = set()

        def create(slot):
            slot.box = "sb_" + slot.name

        with (
            patch.object(Slot, "create", create),
            patch.object(Slot, "close", lambda s: closed.add(s.box)),
            self.assertRaisesRegex(RuntimeError, "extra sandbox admitted"),
        ):
            verify(api, args)
        self.assertEqual(len(closed), 4)

    def test_existing_workspaces_prevent_any_mutation(self):
        api = Mock()
        api.request.side_effect = [SimpleNamespace(ok=True, project="demo"), {"items": [{"id": "old"}]}]
        with self.assertRaisesRegex(RuntimeError, "empty disposable project"):
            verify(api, SimpleNamespace(project="demo"))
        self.assertTrue(all(call.args[0] == "GET" for call in api.request.call_args_list))
