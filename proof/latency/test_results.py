"""Recompute the published tables from the recorded observation order."""
import json
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import bench
import sdk


class Results(unittest.TestCase):
    def read(self, name):
        root = Path(__file__).resolve().parent / "results"
        report = json.loads((root / (name + ".json")).read_text())
        self.assertTrue(report["cleanup_verified"])
        self.assertNotIn("aborted", report)
        self.assertTrue(all(row["ok"] and row["ms"] > 0 for row in report["samples"]))
        self.assertEqual((report["rounds"], report["seed"]), (30, 45))
        return report

    def test_cli(self):
        data = self.read("cli")
        samples = data["samples"]
        self.assertEqual(len(samples), 900)
        self.assertEqual(bench.summarize(samples, list(bench.plan(30, 45, cart=True))), data["results"])
        for client in bench.BOXES:
            self.assertEqual(data["receipts"][client], {"commands": 240, "removed_runs": 180})
        self.assertEqual(data["sha256"]["after"]["boxmyagentd"], self.read("sdk")["sha256"]["after"]["bin/boxmyagentd"])

    def test_sdk(self):
        data = self.read("sdk")
        samples = data["samples"]
        self.assertEqual(len(samples), 180)
        self.assertEqual([(s["workload"], s["client"], s["round"]) for s in samples],
                         list(sdk.plan(30, 45)))
        self.assertEqual(sdk.summary(samples), data["results"])
        for row in samples:
            if row["workload"] == "episode":
                self.assertEqual(row["rewards"], [-1, -2, 10])
                self.assertEqual(len(row["steps_ms"]), 3)
        for client, expected in (("before", 60), ("after", 30)):
            actual = sum(row["status_gets"]["commands"] for row in samples
                         if row["client"] == client and row["workload"] == "exec")
            self.assertEqual(actual, expected)


if __name__ == "__main__":
    unittest.main()
