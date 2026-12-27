"""A loopback API fixture tests the real clients. It never runs a GPU workload."""
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import shutil
import subprocess
import sys
from threading import Thread
import unittest

ROOT = Path(__file__).resolve().parents[2]
ID = "sb_" + "a" * 32


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def reply(self, obj, status=200):
        body = json.dumps(obj).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def dispatch(self):
        test = self.server
        admin = self.headers["Authorization"] == "Bearer sample-admin"
        path = self.path.split("?")[0]
        if self.command != "GET":
            test.changes.append((self.command, path, admin))
        if path == "/v1/health":
            gpu = test.gpu and (admin or test.granted)
            return self.reply(dict(ok=True, protocol="v1", project="fixture" if admin else test.project, limits={},
                                   principal_id="admin" if admin else "limited",
                                   scopes=["admin"] if admin else ["read", "exec"],
                                   default_image="python-tests",
                                   backends=[dict(name="gvisor", isolation="runsc",
                                                  gpu=gpu, gpu_count=int(gpu), available=True)]))
        if path == "/v1/sandboxes":
            if self.command == "GET":
                return self.reply(dict(items=[]))
            test.create = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            return self.reply(dict(id=ID, generation=1, operation_id="op_new"), 202)
        if path.startswith("/v1/operations/"):
            return self.reply(dict(state="succeeded", sandbox_id=ID))
        if path == "/v1/sandboxes/" + ID:
            if self.command == "DELETE":
                test.destroyed = not test.lost_cleanup
                return self.reply(dict(operation_id="op_end"), 202)
            return self.reply(dict(id=ID, name=test.create["name"], generation=1, gpu_count=1,
                                   backend="gvisor", isolation="runsc", network="none",
                                   state="destroyed" if test.destroyed else "running"))
        if path == "/v1/sandboxes/" + ID + "/commands":
            if not admin and not test.allow_exec:
                return self.reply(dict(error=dict(code="forbidden")), 403)
            test.command_body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            return self.reply(dict(id="cmd_witness"), 202)
        if path == "/v1/commands/cmd_witness":
            return self.reply(dict(id="cmd_witness", state="succeeded", exit_code=0,
                                   sandbox_id=ID, generation=1))
        if path.endswith("/output"):
            return self.reply(dict(items=[
                dict(type="output", stream="stdout", seq=1, data=test.output),
                dict(type="exit", seq=2, exit_code=0)]))
        return self.reply(dict(error=dict(code="not_found")), 404)

    do_POST = do_GET = do_DELETE = dispatch


@unittest.skipUnless((ROOT / "bin/boxmyagent").is_file() and shutil.which("node"),
                     "make cli and install Node 22.18+ to exercise all three clients")
class ServiceTests(unittest.TestCase):
    def setUp(self):
        server = self.server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        server.changes, server.gpu, server.granted = [], True, False
        server.destroyed, server.allow_exec = False, False
        server.project, server.lost_cleanup = "fixture", False
        server.output = "boxmyagent-cuda-128-ok\n"
        thread = Thread(target=server.serve_forever, args=(0.05,), daemon=True)
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)

    def exercise(self, success=False, project="fixture"):
        env = dict(PATH=str(ROOT / "bin") + os.pathsep + os.environ["PATH"],
                   BOXMYAGENT_URL=f"http://127.0.0.1:{self.server.server_port}",
                   BOXMYAGENT_API_KEY="sample-admin", BOXMYAGENT_NO_GPU_KEY="sample-limited")
        proc = subprocess.run([sys.executable, "-I", "-B", str(ROOT / "proof/gpu/service.py"),
                               "--disposable-project", project], env=env,
                              capture_output=True, text=True, timeout=15)
        self.assertEqual(proc.returncode == 0, success, proc.stderr)
        for secret in ("sample-admin", "sample-limited", "GPU-"):
            self.assertNotIn(secret, proc.stdout + proc.stderr)

    def test_client_contract(self):
        self.exercise(success=True)
        self.assertEqual(self.server.changes, [
            ("POST", "/v1/sandboxes", True),
            ("POST", f"/v1/sandboxes/{ID}/commands", False),
            ("POST", f"/v1/sandboxes/{ID}/commands", True),
            ("DELETE", f"/v1/sandboxes/{ID}", True),
        ])
        self.assertEqual(self.server.create["gpu_count"], 1)
        self.assertEqual(self.server.create["policy"]["network"], "none")
        self.assertGreater(self.server.create["policy"]["lifetime"], 0)
        argv = self.server.command_body["argv"]
        self.assertEqual(argv[:4], ["/usr/bin/python3", "-I", "-S", "-c"])
        self.assertIn((ROOT / "internal/gpu/cuda.py").read_text(), argv[4])
        compile(argv[4], "<guest>", "exec")
        self.assertNotIn("sample-", json.dumps(self.server.command_body))
        self.assertTrue(self.server.destroyed)

    def test_wrong_project_or_capability_never_allocates(self):
        self.exercise(project="other")
        self.server.project = "other"
        self.exercise()
        self.server.project = "fixture"
        self.server.gpu = False
        self.exercise()
        self.server.gpu = self.server.granted = True
        self.exercise()
        self.assertFalse(self.server.changes)

    def test_unexpected_authorization_fails_and_cleans_up(self):
        self.server.allow_exec = True
        self.exercise()
        self.assertTrue(self.server.destroyed)
        self.assertEqual(len(self.server.changes), 3)

    def test_incorrect_output_fails_and_cleans_up(self):
        self.server.output = "GPU-hidden\n"
        self.exercise()
        self.assertTrue(self.server.destroyed)

    def test_successful_operation_without_destroyed_state_fails(self):
        self.server.lost_cleanup = True
        self.exercise()
        self.assertEqual(self.server.changes[-1], ("DELETE", f"/v1/sandboxes/{ID}", True))
