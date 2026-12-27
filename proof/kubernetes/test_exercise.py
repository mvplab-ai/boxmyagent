"""Offline safety checks. No external API or Kubernetes connection is used."""

import base64
import hashlib
import http.client
import json
import os
import shutil
import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import Mock, patch

import exercise
import verify


class TestTargets(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        path = Path(directory.name) / "offline"
        ca = b"fixture CA\n"
        profile = {
            "apiVersion": "v1",
            "kind": "Config",
            "current-context": "unrelated",
            "clusters": [
                {
                    "name": name,
                    "cluster": {
                        "server": "https://" + name + ".invalid:6443/",
                        "certificate-authority-data": base64.b64encode(ca).decode(),
                    },
                }
                for name in ("unrelated", "chosen")
            ],
            "contexts": [
                {"name": name, "context": {"cluster": name, "user": "fixture"}}
                for name in ("unrelated", "chosen")
            ],
            "users": [{"name": "fixture", "user": {}}],
        }
        path.write_text(json.dumps(profile))
        path.chmod(0o600)
        self.opts = verify.parse(
            [
                "--fixtures",
                directory.name,
                "--kubeconfig",
                str(path),
                "--context",
                "chosen",
            ]
        )
        self.opts.cluster = hashlib.sha256(
            b"https://chosen.invalid:6443\0" + ca
        ).hexdigest()
        self.opts.image = "registry.invalid/guest@sha256:" + "d" * 64
        self.opts.namespace_uid = "original"
        self.binding = {
            "cluster": self.opts.cluster,
            "namespace": self.opts.namespace,
            "image": self.opts.image,
            "runtime_class": self.opts.runtime,
            "storage_class": self.opts.storage,
        }
        self.health = {
            "ok": True,
            "project": self.opts.project,
            "scopes": ["admin"],
            "kubernetes": self.binding,
            "backends": [
                {
                    "name": "kubernetes",
                    "available": True,
                    "egress": False,
                    "full_fork": False,
                    "fork_modes": ["files"],
                }
            ],
        }

    @unittest.skipUnless(
        shutil.which("kubectl"), "offline kubectl config reader unavailable"
    )
    def test_selected_context_only(self):
        self.assertEqual(verify.cluster_fingerprint(self.opts), self.opts.cluster)

    def test_skip_tls_or_missing_ca_refused(self):
        for raw in (
            "https://chosen.invalid:6443\n\n",
            "https://chosen.invalid:6443\nY2E=\ntrue",
            "http://chosen.invalid\nY2E=\n",
        ):
            with (
                patch.object(
                    verify,
                    "command",
                    return_value=SimpleNamespace(stdout=raw, returncode=0),
                ),
                self.assertRaises(RuntimeError),
            ):
                verify.cluster_fingerprint(self.opts)

    def test_no_secrets_in_kubectl_environment(self):
        with (
            patch.dict(
                os.environ,
                BOXMYAGENT_API_KEY="secret",
                BOXMYAGENT_PEER_KEY="private",
                KUBECONFIG="foreign",
            ),
            patch.object(verify.subprocess, "run") as run,
        ):
            verify.command(self.opts, "get", "namespace", self.opts.namespace)
            env = run.call_args.kwargs["env"]
            self.assertNotIn("BOXMYAGENT_API_KEY", env)
            self.assertNotIn("BOXMYAGENT_PEER_KEY", env)
            self.assertNotIn("KUBECONFIG", env)
            self.assertIn(str(self.opts.kubeconfig), run.call_args.args[0])
            self.assertIn("chosen", run.call_args.args[0])

    def test_empty_context_and_namespace_rejected(self):
        for key, value in (
            ("context", ""),
            ("peer_namespace", "default"),
            ("namespace", "kube-system"),
            ("control", "--all-namespaces"),
            ("provider", "../malformed"),
        ):
            with patch.object(self.opts, key, value), self.assertRaises(ValueError):
                verify.validate_options(self.opts)

    def test_each_mismatch_stops_before_workload(self):
        for attr in self.binding:
            binding = dict(self.binding)
            binding[attr] = "another"
            with (
                patch.object(
                    exercise,
                    "invoke",
                    return_value=dict(self.health, kubernetes=binding),
                ) as invoke,
                self.assertRaises(RuntimeError),
            ):
                exercise.binding(self.opts, {})
            self.assertEqual(invoke.call_count, 1)
            self.assertEqual(invoke.call_args.args[1], "doctor")

    def test_recreated_namespace_refused(self):
        ns = {"metadata": {"uid": "new", "labels": {"boxmyagent.com/project": "demo"}}}
        with (
            patch.object(exercise, "invoke", return_value=self.health),
            patch.object(verify, "cluster_fingerprint", return_value=self.opts.cluster),
            patch.object(verify, "read", return_value=ns),
            self.assertRaisesRegex(RuntimeError, "namespace changed"),
        ):
            exercise.binding(self.opts, {})

    def test_no_blind_cleanup_on_replacement_or_extra_resources(self):
        for created in ({"sb_id": ("old", "claim", "volume", "node")}, {}):
            with (
                patch.object(exercise, "binding"),
                patch.object(exercise, "invoke") as invoke,
                patch.object(
                    exercise,
                    "confirmed",
                    return_value=("new", "claim", "volume", "node"),
                ),
                patch.object(exercise, "inventory", return_value=["pods/unowned"]),
                self.assertRaisesRegex(RuntimeError, "unowned"),
            ):
                exercise.cleanup(self.opts, {}, created)
            invoke.assert_not_called()

    def test_only_matching_controller_uids_accepted(self):
        uid = exercise.Mount("pod1", "claim1", "volume1", "node1", 1, "inst_first")
        status = {
            "id": "sb_A",
            "state": "running",
            "network": "none",
            "backend": "kubernetes",
            "generation": 1,
            "kubernetes": {"pod_uid": "pod1", "claim_uid": "claim1"},
        }
        with (
            patch.object(exercise, "mounted", return_value=uid),
            patch.object(exercise, "invoke", return_value=status),
        ):
            self.assertEqual(exercise.confirmed(self.opts, {}, "sb_A"), uid)
            for name in ("pod_uid", "claim_uid"):
                with (
                    patch.dict(status["kubernetes"], {name: "changed"}),
                    self.assertRaisesRegex(RuntimeError, "disagree"),
                ):
                    exercise.confirmed(self.opts, {}, "sb_A")

    def test_bad_sandbox_id_rejected_before_lookup(self):
        with (
            patch.object(verify, "read") as read,
            self.assertRaisesRegex(RuntimeError, "invalid sandbox"),
        ):
            exercise.mounted(self.opts, "name,unrelated=test")
        read.assert_not_called()


class TestMountIdentity(unittest.TestCase):
    def setUp(self):
        self.opts = SimpleNamespace(
            project="demo",
            namespace="boxmyagent-demo",
            storage="csi-rwop",
            runtime="isolated",
            nodes={"worker1", "worker2"},
            image="fixture",
        )
        self.box = "sb_" + "a" * 32
        name = verify.object_name("demo", self.box)
        labels = {
            "boxmyagent.com/project": "demo",
            "boxmyagent.com/id": self.box,
            "app.kubernetes.io/name": "boxmyagent",
        }
        self.pod = {
            "metadata": {
                "name": name,
                "uid": "pod1",
                "namespace": self.opts.namespace,
                "labels": {
                    **labels,
                    "boxmyagent.com/generation": "2",
                    "boxmyagent.com/instance": "inst_first",
                },
            },
            "spec": {
                "runtimeClassName": "isolated",
                "nodeName": "worker1",
                "automountServiceAccountToken": False,
                "containers": [{"name": "guest", "image": "fixture"}],
                "volumes": [
                    {"name": "workspace", "persistentVolumeClaim": {"claimName": name}}
                ],
            },
            "status": {"phase": "Running"},
        }
        self.claim = {
            "metadata": {
                "name": name,
                "uid": "claim1",
                "namespace": self.opts.namespace,
                "labels": labels,
            },
            "spec": {
                "storageClassName": "csi-rwop",
                "volumeName": "volume1",
                "accessModes": ["ReadWriteOncePod"],
            },
            "status": {"phase": "Bound", "accessModes": ["ReadWriteOncePod"]},
        }
        self.status = {
            "id": self.box,
            "generation": 2,
            "state": "running",
            "backend": "kubernetes",
            "network": "none",
            "kubernetes": {"pod_uid": "pod1", "claim_uid": "claim1"},
        }
        self.env = {
            "BOXMYAGENT_URL": "http://127.0.0.1:8787",
            "BOXMYAGENT_API_KEY": "fixture",
        }

    def observe(self):
        with (
            patch.object(
                verify,
                "read",
                side_effect=[{"items": [self.pod]}, {"items": [self.claim]}],
            ),
            patch.object(exercise, "invoke", return_value=self.status),
        ):
            return exercise.confirmed(self.opts, self.env, self.box)

    def test_inconsistent_generation_or_unbound_volume_rejected(self):
        original = self.observe()
        self.assertTrue(original)
        for obj, field, value in (
            (self.pod["metadata"]["labels"], "boxmyagent.com/generation", "1"),
            (self.pod["metadata"]["labels"], "boxmyagent.com/generation", "02"),
            (self.pod["metadata"]["labels"], "boxmyagent.com/instance", ""),
            (self.claim["spec"], "volumeName", ""),
            (self.claim["spec"], "volumeName", "  "),
            (self.claim["spec"], "accessModes", ["ReadWriteOnce"]),
            (self.claim["spec"], "accessModes", ["ReadWriteOncePod", "ReadWriteOnce"]),
            (self.claim["status"], "accessModes", ["ReadWriteMany"]),
            (self.status, "generation", "2"),
            (self.status, "generation", 2.0),
        ):
            with (
                self.subTest(field=field, value=value),
                patch.dict(obj, {field: value}),
                self.assertRaises(RuntimeError),
            ):
                self.observe()

    def test_cold_resume_rotates_instance_and_pod_only(self):
        original = self.observe()
        new = original._replace(pod_uid="pod2", instance="inst_next", node="worker2")
        exercise.check_resume(original, new)
        for field in ("pod_uid", "instance", "volume", "claim_uid", "generation"):
            value = (
                getattr(original, field)
                if field in ("pod_uid", "instance")
                else "changed"
            )
            with self.subTest(field=field), self.assertRaises(RuntimeError):
                exercise.check_resume(original, new._replace(**{field: value}))

    def test_cleanup_pins_original_generation_even_after_last_observation(self):
        saved = self.observe()
        response = Mock(status=412)
        response.read.return_value = b'{"error":{"code":"generation_changed"}}'
        with (
            patch.object(exercise, "binding"),
            patch.object(exercise, "confirmed", return_value=saved),
            patch.object(exercise, "inventory", return_value=[]),
            patch.object(exercise, "invoke") as cli,
            patch.object(http.client, "HTTPConnection") as transport,
        ):
            conn = transport.return_value
            conn.getresponse.return_value = response
            with self.assertRaisesRegex(RuntimeError, self.box):
                exercise.cleanup(self.opts, self.env, {self.box: saved})
            cli.assert_not_called()
            conn.request.assert_called_once()
            method, path, _, headers = conn.request.call_args.args
            self.assertEqual((method, path), ("DELETE", "/v1/sandboxes/" + self.box))
            self.assertEqual(headers["If-Match"], '"2"')

    def test_transition_waits_for_the_original_operation_and_generation(self):
        for action, change in (
            ("suspend", {}),
            ("resume", {}),
            ("delete", {}),
            ("resume", {"operation_id": "op_another"}),
            ("delete", {"generation": 3}),
            ("delete", {"sandbox_id": "sb_foreign"}),
            ("delete", {"state": "failed"}),
        ):
            with (
                self.subTest(action=action, change=change),
                patch.object(http.client, "HTTPConnection") as transport,
            ):
                queued = Mock(status=202)
                queued.read.return_value = b'{"operation_id":"op_original"}'
                result = {
                    "operation_id": "op_original",
                    "sandbox_id": self.box,
                    "generation": 2,
                    "state": "succeeded",
                }
                outcome = Mock(status=200)
                outcome.read.return_value = json.dumps({**result, **change}).encode()
                conn = transport.return_value
                conn.getresponse.side_effect = [queued, outcome]
                if change:
                    with self.assertRaisesRegex(RuntimeError, "unconfirmed"):
                        exercise.transition(self.env, self.box, 2, action)
                else:
                    exercise.transition(self.env, self.box, 2, action)
                start, poll = conn.request.call_args_list
                self.assertEqual(start.args[3]["If-Match"], '"2"')
                self.assertEqual(poll.args[:2], ("GET", "/v1/operations/op_original"))


if __name__ == "__main__":
    unittest.main()
