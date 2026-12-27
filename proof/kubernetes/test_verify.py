"""Portable tests for fail-closed infrastructure checks."""

import io
import json
from pathlib import Path
import tempfile
import unittest
from contextlib import redirect_stdout
from copy import deepcopy
from types import SimpleNamespace
from unittest.mock import patch

import verify


class TestPrerequisites(unittest.TestCase):
    def setUp(self):
        self.opts = SimpleNamespace(runtime="isolated", storage="dedicated")
        node = {
            "metadata": {"name": "worker1", "labels": {"boxmyagent.com/pool": "test"}},
            "spec": {},
            "status": {"conditions": [{"type": "Ready", "status": "True"}]},
        }
        self.cluster = {
            "runtimeclasses": [
                {
                    "metadata": {"name": "isolated"},
                    "handler": "test-isolate",
                    "scheduling": {"nodeSelector": {"boxmyagent.com/pool": "test"}},
                }
            ],
            "nodes": [node, deepcopy(node)],
            "storageclasses": [
                {
                    "metadata": {"name": "dedicated"},
                    "provisioner": "disk.csi.invalid",
                    "reclaimPolicy": "Delete",
                }
            ],
            "csidrivers": [{"metadata": {"name": "disk.csi.invalid"}}],
        }

        self.cluster["nodes"][1]["metadata"]["name"] = "worker2"

    def check(self):
        with patch.object(
            verify,
            "read",
            side_effect=lambda _, kind, *args: {"items": self.cluster[kind]},
        ):
            verify.prerequisites(self.opts)

    def test_inventory_alone_never_qualifies(self):
        with redirect_stdout(io.StringIO()) as text:
            self.check()
        self.assertIn("Still require", text.getvalue())

    def test_absent_runtime_and_default_runtime_rejected(self):
        self.cluster["runtimeclasses"][0]["handler"] = "runc"
        with self.assertRaisesRegex(RuntimeError, "isolated runtime"):
            self.check()
        self.cluster["runtimeclasses"].clear()
        with self.assertRaisesRegex(RuntimeError, "isolated runtime"):
            self.check()

    def test_ineligible_second_node_rejected(self):
        node = self.cluster["nodes"][0]
        node["spec"]["unschedulable"] = True
        with self.assertRaisesRegex(RuntimeError, "two ready"):
            self.check()
        node["spec"].clear()
        node["metadata"]["labels"].clear()
        with self.assertRaisesRegex(RuntimeError, "two ready"):
            self.check()

    def test_undiscoverable_driver_or_retained_disk_rejected(self):
        self.cluster["storageclasses"][0]["reclaimPolicy"] = "Retain"
        with self.assertRaisesRegex(RuntimeError, "CSI"):
            self.check()
        self.cluster["storageclasses"][0]["reclaimPolicy"] = "Delete"
        self.cluster["csidrivers"].clear()
        with self.assertRaisesRegex(RuntimeError, "CSI"):
            self.check()

    def test_project_remap_requires_original_fixture_identity(self):
        sandbox = "sb_offline"
        name = verify.object_name("demo", sandbox)
        metadata = {
            "name": name,
            "namespace": "boxmyagent-demo",
            "labels": {
                "app.kubernetes.io/name": "boxmyagent",
                "boxmyagent.com/project": "demo",
                "boxmyagent.com/id": sandbox,
            },
        }
        pod = {
            "apiVersion": "v1",
            "kind": "Pod",
            "metadata": metadata,
            "spec": {"volumes": [{"persistentVolumeClaim": {"claimName": name}}]},
        }
        pvc = {
            "apiVersion": "v1",
            "kind": "PersistentVolumeClaim",
            "metadata": deepcopy(metadata),
            "spec": {},
        }
        with tempfile.TemporaryDirectory() as tmp:
            self.opts.fixtures = root = Path(tmp)
            self.opts.project = "peer"
            self.opts.namespace = "boxmyagent-peer"
            (root / "pod.json").write_text(json.dumps(pod))
            (root / "pvc.json").write_text(json.dumps(pvc))
            guest, claim = verify.resources(self.opts)
            new_name = verify.object_name("peer", sandbox)
            for ob in (guest, claim):
                self.assertEqual(ob["metadata"]["name"], new_name)
                self.assertEqual(ob["metadata"]["labels"]["boxmyagent.com/project"], "peer")
            self.assertEqual(guest["spec"]["volumes"][0]["persistentVolumeClaim"]["claimName"], new_name)
            for field, stale in (
                ("name", "stale-name"),
                ("namespace", "wrong-namespace"),
                ("labels", {"boxmyagent.com/project": "other"}),
            ):
                mismatch = deepcopy(pvc)
                mismatch["metadata"][field] = stale
                (root / "pvc.json").write_text(json.dumps(mismatch))
                with self.assertRaisesRegex(RuntimeError, "fixture identity"):
                    verify.resources(self.opts)

    def test_dry_run_cannot_pass_on_transport_error(self):
        response = SimpleNamespace(returncode=1, stderr="API connection refused")
        opts = SimpleNamespace(
            control="control", provider="provider", namespace="boxmyagent-test"
        )
        with (
            patch.object(verify, "command", return_value=response),
            self.assertRaisesRegex(RuntimeError, "attributable"),
        ):
            verify.dry(opts, {}, "bad template")


if __name__ == "__main__":
    unittest.main()
