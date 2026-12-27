import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

from boxmyagent import APIError, Client

scenarios = json.loads((Path(__file__).parent.parent / "scenarios.json").read_text())


class Handler(BaseHTTPRequestHandler):
    def handle_api(self):
        data = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        self.server.events.append((self.path, self.headers, data))
        code, record = {
            "/v1/sandboxes/dev": (200, "sandbox"),
            "/v1/sandboxes/dev/commands": (202, "unknown"),
            "/v1/runs": (202, "accepted"),
            "/v1/runs/run_1": (200, "stale"),
            "/v1/commands/cmd_1": (200, "unknown"),
            "/v1/commands/cmd_1/output?after_seq=7": (200, "output"),
            "/v1/sandboxes/sb_a/files?path=src%2Fx": (412, "conflict"),
            "/v1/redirect": (307, "conflict"),
        }[self.path]
        self.send_response(code)
        if code == 307:
            self.send_header("Location", "/v1/sandboxes/dev")
        self.end_headers()
        self.wfile.write(json.dumps(scenarios[record]).encode())

    do_GET = do_POST = do_PUT = handle_api

    def log_message(self, *args):
        pass


class SDKTest(unittest.TestCase):
    def setUp(self):
        server = HTTPServer(("127.0.0.1", 0), Handler)
        self.events = server.events = []
        thread = threading.Thread(target=server.serve_forever, args=(0.02,))
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        self.client = Client(f"http://127.0.0.1:{server.server_port}/v1", "test")

    def test_stale_and_unknown(self):
        run = self.client.runs.submit(sandbox_id="dev", argv=["pytest"], request_key="stable")
        self.assertEqual(run.id, "run_1")
        self.assertEqual(self.client.runs.get(run.id).wait(), scenarios["stale"])
        self.assertEqual(self.events[1][1]["If-Match"], '"4"')
        self.assertEqual(self.events[1][1]["Idempotency-Key"], "stable")
        self.assertFalse(json.loads(self.events[1][2])["sync"])
        cmd = self.client.command("cmd_1")
        self.assertEqual(cmd.wait().outcome, "unknown")
        self.assertEqual(cmd.output(7), scenarios["output"])
        self.assertEqual(len(self.events), 5)
        self.assertTrue(all(h["Authorization"] == "Bearer test" for _, h, _ in self.events))

    def test_direct_retries_keep_name_and_optional_guard(self):
        for _ in range(2):
            command = self.client.exec("dev", ["true"], wait=False, request_key="retry")
            self.assertEqual(command.id, "cmd_1")
        self.assertEqual(len(self.events), 2)
        for path, headers, _ in self.events:
            self.assertEqual(path, "/v1/sandboxes/dev/commands")
            self.assertNotIn("If-Match", headers)
            self.assertEqual(headers["Idempotency-Key"], "retry")

    def test_precondition_and_redirect(self):
        with self.assertRaises(APIError) as err:
            self.client.write_file("dev", "src/x", b"abc")
        self.assertEqual(err.exception.code, "generation_changed")
        self.assertTrue(err.exception.request_key)
        self.assertEqual(self.events[1][2], b"abc")
        with self.assertRaises(APIError):
            self.client.request("GET", "/redirect")
        self.assertEqual(len(self.events), 3)

    def test_bad_targets_and_wait_timeout(self):
        with self.assertRaises(ValueError):
            self.client.sandbox("../keys")
        with self.assertRaises(ValueError):
            Client("http://example.com", "test")
        with self.assertRaises(ValueError):
            self.client.runs.submit(source="", argv=["true"])
        with self.assertRaises(TimeoutError):
            self.client.command("cmd_1").wait(0)
        self.assertFalse(self.events)


if __name__ == "__main__":
    unittest.main()
