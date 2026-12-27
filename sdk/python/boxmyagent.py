"""Standard library boxmyagent client. Local checkout and disk I/O share the CLI."""
from __future__ import annotations

import http.client
import json
import os
import re
import subprocess
import time
import uuid
from urllib.parse import urlencode, urlsplit


class Record(dict):
    """JSON fields remain available to both mapping and attribute callers."""

    def __getattr__(self, name):
        try:
            return self[name]
        except KeyError as exc:
            raise AttributeError(name) from exc


class APIError(RuntimeError):
    def __init__(self, detail, request_key=None):
        self.detail = detail
        self.request_key = request_key
        self.run_id = detail.get("run_id")
        error = detail.get("error", {})
        self.code = error.get("code", "client_error")
        super().__init__(error.get("message", self.code))


def _id(value):
    if not isinstance(value, str) or not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}", value):
        raise ValueError("invalid resource ID")
    return value


def _integer(value, name, minimum=1):
    if type(value) is not int or value < minimum:
        raise ValueError(f"{name} must be an integer >= {minimum}")
    return value


def _json(data):
    return json.loads(data, object_hook=Record) if data else Record()


class Client:
    def __init__(self, url=None, api_key=None, *, cli="boxmyagent", timeout=90):
        self._url = (url or os.environ["BOXMYAGENT_URL"]).rstrip("/").removesuffix("/v1")
        u = self._endpoint = urlsplit(self._url)
        self._key = api_key or os.environ["BOXMYAGENT_API_KEY"]
        if (not u.hostname or u.username is not None or u.query or u.fragment or not self._key
                or (u.scheme != "https" and not (u.scheme == "http"
                    and u.hostname in ("127.0.0.1", "::1", "localhost")))):
            raise ValueError("expected an HTTPS service or loopback URL and a bearer key")
        self.cli, self.timeout = cli, timeout
        self.runs = Runs(self)
        self.agents = Agents(self)
        self.sessions = Sessions(self)

    def request(self, method, path, body=None, *, request_key=None, generation=None, binary=False,
                timeout=None, _wait=False):
        """Make one /v1 call. No redirect or implicit retry, including after transport failure."""
        if not path.startswith("/") or path.startswith("//"):
            raise ValueError("expected a path relative to /v1")
        headers = {"Authorization": "Bearer " + self._key}
        if _wait:
            # Leave room for transport when the remaining timeout is short.
            budget_ms = (timeout or self.timeout) * 1000
            headers["X-Boxmyagent-Wait-Ms"] = str(int(max(0, min(200, budget_ms - 20))))
        if method != "GET" and not path.endswith("/stdin"):
            request_key = request_key or uuid.uuid4().hex
            headers["Idempotency-Key"] = request_key
        if generation is not None:
            headers["If-Match"] = f'"{int(generation)}"'
        if isinstance(body, bytes):
            headers["Content-Type"] = "application/octet-stream"
        elif body is not None:
            headers["Content-Type"] = "application/json"
            body = json.dumps(body, separators=(",", ":"), sort_keys=True).encode()
        u = self._endpoint
        conn = http.client.HTTPSConnection if u.scheme == "https" else http.client.HTTPConnection
        c = conn(u.hostname, u.port, timeout=timeout or self.timeout)
        try:
            c.request(method, u.path + "/v1" + path, body, headers)
            r = c.getresponse()
            data = r.read((80 << 20) + 1)
            if len(data) > 80 << 20:
                raise ValueError("response exceeds 80 MiB")
            if r.status < 200 or r.status >= 300:
                try:
                    detail = _json(data)
                except ValueError:
                    detail = {}
                if not isinstance(detail, dict) or not isinstance(detail.get("error"), dict):
                    detail = {"error": {"code": "http_error", "message": f"HTTP {r.status}"}}
                raise APIError(detail, request_key)
            return data if binary else _json(data)
        except (OSError, ValueError, http.client.HTTPException) as exc:
            raise APIError({"error": {"code": "transport_error",
                                      "message": "Response unavailable. Check the original request."}},
                           request_key) from exc
        finally:
            c.close()

    def _local(self, args, key=None):
        env = dict(os.environ, BOXMYAGENT_URL=self._url, BOXMYAGENT_API_KEY=self._key)
        try:
            p = subprocess.run([self.cli, "--json", *args], env=env, stdin=subprocess.DEVNULL,
                               capture_output=True, timeout=self.timeout)
            result = _json(p.stdout)
        except (OSError, ValueError, subprocess.TimeoutExpired) as exc:
            raise APIError({"error": {"code": "cli_error",
                                      "message": "Check boxmyagent installation and original request."}}, key) from exc
        if result.get("run_id") and result.get("state") in {
                "succeeded", "failed", "interrupted", "timed_out", "cancelled"}:
            return result
        if p.returncode or result.get("error"):
            raise APIError(result, key)
        return result

    def sandbox(self, target):
        return self.request("GET", "/sandboxes/" + _id(target))

    def create(self, *, gpu_count=None, request_key=None, **options):
        if gpu_count is not None:
            options["gpu_count"] = _integer(gpu_count, "gpu_count")
        return Operation(self, self.request("POST", "/sandboxes", options,
                                             request_key=request_key)["operation_id"])

    def lifecycle(self, target, action, **options):
        if action not in {"stop", "start", "reset", "suspend", "resume", "fork", "snapshots", "destroy"}:
            raise ValueError("invalid lifecycle action")
        box = self.sandbox(target)
        path = "/sandboxes/" + _id(box.id)
        if action == "destroy":
            reply = self.request("DELETE", path, generation=box.generation)
        else:
            reply = self.request("POST", path + "/" + action, options, generation=box.generation)
        return Operation(self, reply.operation_id)

    def exec(self, target, argv, *, wait=True, request_key=None, generation=None, **options):
        # The controller resolves the name under the original retry scope.
        # Re-resolving on the client can change the URL after replacement.
        reply = self.request("POST", "/sandboxes/" + _id(target) + "/commands",
                             dict(options, argv=argv), generation=generation, request_key=request_key)
        cmd = Command(self, reply.id)
        return cmd.wait() if wait else cmd

    def command(self, command_id):
        return Command(self, command_id)

    def read_file(self, target, path):
        box = self.sandbox(target)
        return self.request("GET", "/sandboxes/" + _id(box.id) + "/files?" + urlencode({"path": path}),
                            binary=True, generation=box.generation)

    def write_file(self, target, path, data: bytes, *, expected_hash=None):
        box = self.sandbox(target)
        args = {"path": path}
        if expected_hash is not None:
            args["expected_hash"] = expected_hash
        return self.request("PUT", "/sandboxes/" + _id(box.id) + "/files?" + urlencode(args),
                            bytes(data), generation=box.generation)


class Handle:
    final_states = {"succeeded", "failed", "cancelled", "interrupted", "timed_out", "exited"}

    def __init__(self, client, identifier):
        self.client, self.id = client, _id(identifier)
        self.path = "/" + self.kind + "/" + self.id

    def status(self):
        return self.client.request("GET", self.path)

    def wait(self, timeout=None):
        """Wait up to timeout seconds without cancelling the underlying work."""
        deadline = None if timeout is None else time.monotonic() + timeout
        request = self.client.request
        # A custom transport may implement the original request signature.
        options = {}
        if self.kind in ("commands", "runs") and getattr(request, "__func__", None) is Client.request:
            options["_wait"] = True
        interval = 0.2 if self.kind == "sessions" else 0.01
        while True:
            start = time.monotonic()
            left = self.client.timeout if deadline is None else min(self.client.timeout, deadline - start)
            if left <= 0:
                raise TimeoutError(f"wait expired for {self.id}. Reattach by ID.")
            record = request("GET", self.path, timeout=left, **options)
            if record.state in self.final_states:
                return record
            # Older controllers ignore the header. Count time spent in the GET
            # so a controller that already waited does not incur a second delay.
            wake = start + interval
            pause = (min(wake, deadline) if deadline is not None else wake) - time.monotonic()
            if pause > 0:
                time.sleep(pause)
            interval = min(interval * 2, 0.2)


class Operation(Handle):
    kind = "operations"


class Command(Handle):
    kind = "commands"

    def output(self, after_seq=0):
        return self.client.request("GET", self.path + "/output?after_seq=" + str(int(after_seq)))

    def signal(self, signal="terminate"):
        return self.client.request("POST", self.path + "/signal", {"signal": signal})


class Artifacts:
    def __init__(self, run):
        self.run = run

    def list(self):
        return self.run.client.request("GET", self.run.path + "/artifacts")["items"]

    def download(self, directory):
        return self.run.client._local(["artifacts", self.run.id, "--out=" + os.fspath(directory)])


class Run(Handle):
    kind = "runs"

    def __init__(self, client, identifier, request_key=None):
        super().__init__(client, identifier)
        self.request_key = request_key
        self.artifacts = Artifacts(self)

    def cancel(self):
        return self.client.request("POST", self.path + "/cancel", {})


class Runs:
    def __init__(self, client):
        self.client = client

    def get(self, run_id):
        return Run(self.client, run_id)

    def submit(self, *, argv, source=None, sandbox_id=None, collect=(), exact=False, delete=False,
               keep=False, timeout=None, image=None, gpu_count=None, request_key=None):
        key = request_key or uuid.uuid4().hex
        if isinstance(argv, (str, bytes)) or not argv:
            raise ValueError("expected an argv sequence")
        if gpu_count is not None:
            _integer(gpu_count, "gpu_count")
            if sandbox_id is not None or source is None:
                raise ValueError("gpu_count requires a fresh sandbox and local checkout")
        if source is not None:
            if not os.fspath(source):
                raise ValueError("source must be an explicit path")
            args = ["run", "--detach", "--request-key=" + key, "--source=" + os.fspath(source)]
            for k, v in [("id", sandbox_id), ("timeout", timeout), ("image", image), ("gpu-count", gpu_count)]:
                if v is not None:
                    args.append(f"--{k}={v}")
            for k, enabled in [("exact", exact), ("delete", delete), ("keep", keep)]:
                if enabled:
                    args.append("--" + k)
            args.extend("--collect=" + path for path in collect)
            reply = self.client._local([*args, "--", *argv], key)
        else:
            if sandbox_id is None or exact or delete or image is not None:
                raise ValueError("remote-only runs require a sandbox and no image or sync flags")
            box = self.client.sandbox(sandbox_id)
            body = dict(sandbox_id=box.id, policy_version=box.policy_version, sync=False, argv=argv,
                        collect=list(collect), keep=keep)
            if timeout is not None:
                body["timeout"] = timeout
            reply = self.client.request("POST", "/runs", body, request_key=key, generation=box.generation)
        return Run(self.client, reply.run_id, key)


class Agents:
    def __init__(self, client):
        self.client = client

    def create(self, name, *, provider, model, system, tools, sandbox=None, request_key=None):
        """Register a versioned agent using a provider configured on the controller."""
        if isinstance(tools, (str, bytes)):
            raise ValueError("expected a sequence of tool names")
        body = dict(name=name, provider=provider, model=model, system=system, tools=list(tools))
        if sandbox is not None:
            body["sandbox"] = sandbox
        return self.client.request("POST", "/agents", body, request_key=request_key)

    def get(self, agent_id, version=None):
        path = "/agents/" + _id(agent_id)
        if version is not None:
            path += "?version=" + str(_integer(version, "version"))
        return self.client.request("GET", path)


class Sessions:
    def __init__(self, client):
        self.client = client

    def get(self, session_id):
        return Session(self.client, session_id)

    def create(self, agent_id, message, *, version=None, limits=None, recovery_policy="verify_first",
               request_key=None):
        body = dict(agent_id=_id(agent_id), message=message, recovery_policy=recovery_policy)
        if version is not None:
            body["version"] = _integer(version, "version")
        if limits is not None:
            body["limits"] = limits
        key = request_key or uuid.uuid4().hex
        reply = self.client.request("POST", "/sessions", body, request_key=key)
        return Session(self.client, reply.id, key)


class Session(Handle):
    kind = "sessions"
    final_states = {"idle", "terminated"}

    def __init__(self, client, identifier, request_key=None):
        super().__init__(client, identifier)
        self.request_key = request_key

    def events(self, after_seq=0):
        """Return committed events strictly after the supplied cursor."""
        return self.client.request("GET", self.path + "/events?after_seq=" +
                                   str(_integer(after_seq, "after_seq", 0)))

    def follow(self, after_seq=0):
        """Yield events until the session becomes idle or terminates. Never resend user input."""
        while True:
            page = self.events(after_seq)
            for event in page["items"]:
                if event.seq <= after_seq:
                    raise ValueError("non-advancing event sequence")
                after_seq = event.seq
                yield event
            if page.state in self.final_states:
                return
            time.sleep(0.25)

    def send(self, message, *, request_key=None):
        return self.client.request("POST", self.path + "/events", {"message": message},
                                   request_key=request_key)

    def interrupt(self, *, request_key=None):
        return self.client.request("POST", self.path + "/events", {"interrupt": True},
                                   request_key=request_key)

    def resolve(self, operation_id, decision, evidence, *, original_operation_id=None, request_key=None):
        """Resolve only the named operation, keeping its original result intact."""
        if decision not in {"present", "absent", "approve", "deny"}:
            raise ValueError("unknown resolution decision")
        resolution = dict(operation_id=_id(operation_id), decision=decision, evidence=evidence)
        if original_operation_id is not None:
            resolution["original_operation_id"] = _id(original_operation_id)
        return self.client.request("POST", self.path + "/events", {"resolution": resolution},
                                   request_key=request_key)

    def terminate(self, *, request_key=None):
        reply = self.client.request("DELETE", self.path, request_key=request_key)
        return Operation(self.client, reply.operation_id)
