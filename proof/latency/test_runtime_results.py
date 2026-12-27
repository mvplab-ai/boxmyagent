"""Check the recorded study against the workloads, pairing and cleanup receipts."""
import json
from pathlib import Path
from statistics import median
import sys
import unittest

ROOT = Path(__file__).resolve().parent / "runtime"
sys.path.insert(0, str(ROOT))
import cart
import fresh
import paired


class RuntimeResults(unittest.TestCase):
    def read(self, label):
        report = json.loads((ROOT / (label + ".json")).read_text())
        self.assertTrue(report["cleanup_verified"])
        self.assertNotIn("aborted", report)
        self.assertTrue(all(x.get("ok", True) for x in report["samples"]))
        return report

    def test_fresh(self):
        for label in ("prepared", "fresh"):
            data = self.read(label)
            self.assertTrue(data["preflight_verified"])
            self.assertEqual(data["prepared"], label == "prepared")
            expected = list(fresh.plan(40, 753))
            report = dict(samples=data["samples"], pairs=[])
            fresh.analyze(report, expected)
            for key in ("results", "pairs"):
                self.assertEqual(report[key], data[key])
            for side in fresh.SIDES:
                self.assertEqual(data["receipts"][side]["retired_workspaces"], 120)

    def test_creation(self):
        for label in ("creation", "rejected"):
            data = self.read(label)
            results, pairs = paired.summarize(data["samples"], 40, 753)
            self.assertEqual(results, data["results"])
            self.assertEqual(pairs, data["pairs"])
            for side in paired.SIDES:
                self.assertEqual(data["receipts"][side]["created"], 41)
                self.assertEqual(data["receipts"][side]["retired"], 41)

    def test_cart_and_setup(self):
        data = self.read("cart")
        self.assertEqual(cart.bench.summarize(data["samples"], cart.plan(30)), data["results"])
        for side in cart.SIDES:
            self.assertEqual(data["receipts"][side], dict(verified_reports=60, removed_runs=60))
        setup = self.read("setup")
        self.assertEqual(data["sha256"], setup["sha256"])
        self.assertEqual(data["sha256"], self.read("creation")["sha256"]["after"])
        self.assertEqual(data["sha256"], self.read("episodes")["sha256"]["after"]["bin/boxmyagentd"])
        plain, prepared = ([s["ms"] for s in setup["samples"] if s["prepared"] == v] for v in (False, True))
        self.assertEqual(len(plain), 20)
        self.assertEqual(median(b - a for a, b in zip(plain, prepared, strict=True)), setup["paired_extra_ms"])
