"""Managed-session wire contract and explicit resource selection."""
import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer
from unittest.mock import patch
from types import SimpleNamespace

from boxmyagent import Client


class Handler(BaseHTTPRequestHandler):
    def handle_api(self):
        body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
        self.server.calls.append((self.command, self.path, self.headers, json.loads(body or b"{}")))
        response = {
            ("POST", "/v1/agents"): (201, {"id": "agent_1", "version": 2}),
            ("GET", "/v1/agents/agent_1?version=2"): (200, {"id": "agent_1", "version": 2}),
            ("POST", "/v1/sessions"): (202, {"id": "ses_1", "state": "running"}),
            ("GET", "/v1/sessions/ses_1"): (200, {"state": "idle", "next_seq": 4}),
            ("GET", "/v1/sessions/ses_1/events?after_seq=2"): (200, {
                "state": "idle", "items": [{"seq": 3, "type": "tool_result", "data": {"outcome": "unknown"}}],
                "next_seq": 4}),
            ("POST", "/v1/sessions/ses_1/events"): (200, {"seq": 4}),
            ("DELETE", "/v1/sessions/ses_1"): (202, {"operation_id": "op_stop"}),
            ("POST", "/v1/sandboxes"): (202, {"operation_id": "op_gpu"}),
        }.get((self.command, self.path), (404, {"error": {"code": "not_found"}}))
        self.send_response(response[0])
        self.end_headers()
        self.wfile.write(json.dumps(response[1]).encode())

    do_GET = do_POST = do_DELETE = handle_api

    def log_message(self, *args):
        pass


class SessionsTest(unittest.TestCase):
    def setUp(self):
        server = HTTPServer(("127.0.0.1", 0), Handler)
        self.calls = server.calls = []
        thread = threading.Thread(target=server.serve_forever, args=(0.01,))
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        self.client = Client(f"http://127.0.0.1:{server.server_port}", "fixture-key")

    def test_managed_conversation(self):
        agent = self.client.agents.create("test", provider="openai", model="local", system="Inspect",
                                          tools=["sandbox_read_file"], request_key="create-agent")
        self.assertEqual(self.client.agents.get(agent.id, agent.version).version, 2)
        session = self.client.sessions.create(agent.id, "test", version=agent.version,
                                               limits={"max_steps": 3}, request_key="start")
        self.assertEqual(session.request_key, "start")
        self.assertEqual(self.calls[2][3], {"agent_id": agent.id, "message": "test", "version": 2,
                                             "limits": {"max_steps": 3}, "recovery_policy": "verify_first"})
        session = self.client.sessions.get(session.id)
        self.assertEqual(session.wait(2).state, "idle")
        events = list(session.follow(2))
        self.assertEqual([event.data.outcome for event in events], ["unknown"])
        self.assertEqual(len(self.calls), 5)
        session.send("inspect", request_key="inspect")
        session.interrupt(request_key="interrupt")
        session.resolve("op_1", "present", "verified output", request_key="resolution")
        self.assertEqual(self.client.sessions.get("ses_1").terminate(request_key="stop").id, "op_stop")
        self.assertEqual(self.calls[5][3], {"message": "inspect"})
        self.assertEqual(self.calls[6][3], {"interrupt": True})
        self.assertEqual(self.calls[7][3], {"resolution": {"operation_id": "op_1", "decision": "present",
                                                            "evidence": "verified output"}})
        self.assertEqual([h.get("Idempotency-Key") for method, _, h, _ in self.calls if method != "GET"],
                         ["create-agent", "start", "inspect", "interrupt", "resolution", "stop"])
        self.assertTrue(all(h["Authorization"] == "Bearer fixture-key" for _, _, h, _ in self.calls))

    def test_validation_and_gpu(self):
        for invalid in (0, -1, False, 1.2):
            with self.assertRaises(ValueError):
                self.client.create(gpu_count=invalid)
            with self.assertRaises(ValueError):
                self.client.agents.get("agent_1", invalid)
        with self.assertRaises(ValueError):
            self.client.runs.submit(sandbox_id="sb_1", argv=["echo"], gpu_count=1)
        with self.assertRaises(ValueError):
            self.client.sessions.get("../keys")
        with self.assertRaises(ValueError):
            self.client.sessions.get("ses_1").events(-1)
        with self.assertRaises(ValueError):
            self.client.sessions.get("ses_1").resolve("op_1", "repeat", "no")
        self.assertFalse(self.calls)
        self.assertEqual(self.client.create(gpu_count=2).id, "op_gpu")
        self.assertEqual(self.calls[-1][3], {"gpu_count": 2})
        with patch.object(self.client, "_local", return_value=SimpleNamespace(run_id="run_1")) as local:
            self.client.runs.submit(argv=["echo"], source=".", gpu_count=1)
            self.assertIn("--gpu-count=1", local.call_args.args[0])
