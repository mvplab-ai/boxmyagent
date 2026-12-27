"""Check the shared v1 contract without installing a schema generator."""
import json
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[2]


class ContractTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.doc = json.loads((ROOT / "docs/openapi.json").read_text())
        cls.schemas = cls.doc["components"]["schemas"]

    def get_response(self, path):
        response = self.doc["paths"][path]["get"]["responses"]["200"]
        schema = response["content"]["application/json"]["schema"]
        return self.schemas[schema["$ref"].split("/")[-1]] if "$ref" in schema else schema

    def test_streams_use_exclusive_sequence_numbers(self):
        for path, item, fields in (
            ("/commands/{cid}/output", "Event", {"items", "first_available_seq", "next_seq", "state"}),
            ("/sessions/{id}/events", "SessionEvent", {"items", "next_seq", "state"}),
        ):
            with self.subTest(path=path):
                op = self.doc["paths"][path]["get"]
                query = {p["name"]: p["schema"] for p in op["parameters"] if p.get("in") == "query"}
                self.assertEqual(query["after_seq"]["minimum"], 0)
                self.assertEqual(query["follow"]["type"], "boolean")
                self.assertIn("text/event-stream", op["responses"]["200"]["content"])
                page = self.get_response(path)
                self.assertEqual(set(page["required"]), fields)
                self.assertEqual(set(page["properties"]), fields)
                props = page["properties"]
                self.assertEqual(props["items"]["items"]["$ref"], "#/components/schemas/" + item)
                for key in fields - {"items", "state"}:
                    self.assertEqual(props[key]["type"], "integer")
                    self.assertEqual(props[key]["minimum"], 1)
        session = self.schemas["SessionEvent"]
        self.assertEqual(set(session["required"]), {"seq", "type", "at", "data"})
        self.assertEqual(session["properties"]["data"]["type"], "object")

    def test_command_event_shapes(self):
        # An interrupted job may have an unknown-tail gap and a separate
        # terminal record. Only the latter carries the full command view.
        event = self.schemas["Event"]
        props = event["properties"]
        self.assertEqual(set(event["required"]), {"seq", "type"})
        self.assertEqual(props["seq"]["minimum"], 1)
        self.assertEqual(set(props["stream"]["enum"]), {"stdout", "stderr"})
        self.assertEqual(props["data"]["type"], "string")
        self.assertEqual(set(props["to_seq"]["type"]), {"integer", "null"})
        variants = {name: variant for variant in event["oneOf"]
                    for name in variant["properties"]["type"]["enum"]}
        self.assertEqual(set(variants["output"]["required"]), {"stream", "data"})
        self.assertEqual(set(variants["gap"]["required"]), {"reason", "from_seq", "to_seq"})
        self.assertEqual(set(variants["gap"]["properties"]["reason"]["enum"]),
                         {"retention", "damaged", "index_unavailable", "unknown_tail"})
        for name in ("exit", "interrupted", "cancelled", "timed_out", "failed"):
            self.assertIn({"$ref": "#/components/schemas/Job"}, variants[name]["allOf"])
            self.assertTrue({"command_id", "sandbox_id", "exit_code", "next_seq"}.issubset(
                variants[name]["required"]))
        self.assertEqual(set(props["type"]["enum"]), set(variants))
        job = self.schemas["Job"]["properties"]
        self.assertEqual(set(job["exit_code"]["type"]), {"integer", "null"})
        self.assertEqual(job["parent_command_id"]["type"], "string")

    def test_list_metadata_matches_the_controller(self):
        # Sandbox listing alone accepts a cursor and emits next_cursor.
        for path, methods in self.doc["paths"].items():
            if "200" not in methods.get("get", {}).get("responses", {}):
                continue
            content = methods["get"]["responses"]["200"].get("content", {})
            if "application/json" not in content:
                continue
            props = self.get_response(path).get("properties", {})
            if "items" in props:
                self.assertEqual("next_cursor" in props, path == "/sandboxes", path)
        sandbox = self.get_response("/sandboxes")
        self.assertIn("next_cursor", sandbox["required"])
        self.assertEqual(sandbox["properties"]["next_cursor"]["type"], "string")
        self.assertIn("artifact_status", self.get_response("/runs/{rid}/artifacts")["required"])
        self.assertIn("last_recovery", self.get_response("/sandboxes/{id}/journal")["required"])

    def test_paths_and_references(self):
        doc = self.doc
        self.assertEqual(doc["servers"], [{"url": "/v1"}])
        self.assertEqual(doc["security"], [{"bearerAuth": []}])
        for ref in re.findall(r'"\$ref":\s*"#/([^"]+)"', json.dumps(doc)):
            value = doc
            for part in ref.split("/"):
                value = value[part]
        ops = set()
        for path, methods in doc["paths"].items():
            for method, spec in methods.items():
                self.assertNotIn(spec["operationId"], ops)
                ops.add(spec["operationId"])
                params = spec.get("parameters", [])
                ids = {p["name"] for p in params if p.get("in") == "path" and p.get("required")}
                self.assertEqual(ids, set(re.findall(r"{(\w+)}", path)))
                retry = {"$ref": "#/components/parameters/Retry"} in params
                self.assertEqual(retry, method != "get" and not path.endswith(
                    ("/stdin", "/sync/plan", "/sync/pull")))
        self.assertGreaterEqual(len(ops), 58)
        for path, methods in {
            "/agents": {"post"}, "/agents/{aid}": {"get"}, "/sessions": {"post"},
            "/sessions/{id}": {"get", "delete"}, "/sessions/{id}/events": {"get", "post"},
        }.items():
            self.assertEqual(set(doc["paths"][path]), methods)
        schemas = doc["components"]["schemas"]
        for name in ("Create", "Run"):
            self.assertEqual(schemas[name]["properties"]["gpu_count"]["minimum"], 1)
        self.assertNotIn("gpu_count", schemas["Command"]["properties"])
        self.assertEqual(schemas["SessionCreate"]["properties"]["recovery_policy"]["default"],
                         "verify_first")
        content = doc["paths"]["/sessions/{id}/events"]["get"]["responses"]["200"]["content"]
        self.assertIn("text/event-stream", content)
