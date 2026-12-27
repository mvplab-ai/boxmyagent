# Run a job over HTTP and recover its report

Create an offline sandbox, upload one file, run Python and fetch the result after deleting the sandbox. The example repeats one request to check idempotency and deliberately sends an incorrect generation on a read to see how the controller protects a workspace.

## Prepare a disposable project

Use a running controller from the [quickstart](quickstart.md). You need Python 3.10+ locally, Python 3 in the default guest image and room for one sandbox with the default resource settings. Use a project credential with `read`, `create`, `files`, `upload`, `exec`, `export` and `destroy`. The example uses the Python standard library directly and never copies the project key into the guest.

Set `BOXMYAGENT_URL` to the controller origin without `/v1`. Supply `BOXMYAGENT_API_KEY` through a secret manager. Set `EXPECTED_PROJECT` to the project ID you intend to test. Only use plain HTTP for explicit loopback development. The client verifies HTTPS certificates and refuses redirects.

Copy the Python blocks below into one file in order and run it once. Keep the printed IDs. If the program stops early, follow the recovery instructions at the end before starting another run.

## Make a request without automatic retries

The helper accepts bytes for file uploads and serializes JSON deterministically. A mutation uses a new random request key unless the caller provides one. The helper raises an error on an unexpected HTTP response and includes the request ID for diagnosis.

```python
import hashlib
import http.client
import json
import os
import time
import uuid
from urllib.parse import urlsplit

origin = urlsplit(os.environ["BOXMYAGENT_URL"])
if (not origin.hostname or origin.username is not None or origin.password is not None
        or origin.path not in ("", "/") or origin.query or origin.fragment):
    raise ValueError("Set BOXMYAGENT_URL to a controller origin")
if origin.scheme == "https":
    connection = http.client.HTTPSConnection
elif origin.scheme == "http" and origin.hostname in ("127.0.0.1", "::1"):
    connection = http.client.HTTPConnection
else:
    raise ValueError("Use HTTPS or explicit loopback development")

def request(method, path, body=None, *, status=200, key=None, generation=None):
    headers = {"Authorization": "Bearer " + os.environ["BOXMYAGENT_API_KEY"]}
    if method != "GET":
        headers["Idempotency-Key"] = key or uuid.uuid4().hex
    if generation is not None:
        headers["If-Match"] = f'"{generation}"'
    if isinstance(body, bytes):
        headers["Content-Type"] = "application/octet-stream"
    elif body is not None:
        headers["Content-Type"] = "application/json"
        body = json.dumps(body, sort_keys=True, separators=(",", ":")).encode()
    c = connection(origin.hostname, origin.port, timeout=90)
    try:
        c.request(method, "/v1" + path, body, headers)
        response = c.getresponse()
        data = response.read()
        if response.status != status:
            print("Request ID", response.getheader("X-Request-ID"))
            raise RuntimeError(method, path, response.status, data[:300])
        if response.getheader("Content-Type", "").startswith("application/octet-stream"):
            return data
        return json.loads(data) if data else None
    finally:
        c.close()

def wait(path):
    until = time.monotonic() + 120
    while time.monotonic() < until:
        record = request("GET", path)
        if record["state"] in ("succeeded", "failed", "interrupted", "timed_out", "cancelled"):
            return record
        time.sleep(0.25)
    raise TimeoutError("Inspect the original resource " + path)
```

This helper covers the routes used below. Treat standard input separately. A lost input response is ambiguous and cannot be safely retried with a request key.

## Create and identify the workspace

A 202 response acknowledges a request. The [sandbox lifecycle](lifecycle.md) explains when a workspace can accept a command. Follow the operation ID before using the sandbox. Keep the generation from the receipt and check it again when retrieving the sandbox. The lifetime bounds how long the test workspace should remain allocated if the client disconnects.

```python
health = request("GET", "/health")
if (not health["ok"] or health["protocol"] != "v1"
        or health["project"] != os.environ["EXPECTED_PROJECT"]):
    raise RuntimeError("Unexpected project or unhealthy service")

created = request("POST", "/sandboxes", {
    "policy": {"network": "none", "lifetime": 600}
}, status=202)
box = created["id"]
generation = created["generation"]
base = "/sandboxes/" + box
print("Sandbox", box, "generation", generation, "operation", created["operation_id"], flush=True)
op = wait("/operations/" + created["operation_id"])
if op["state"] != "succeeded" or op["sandbox_id"] != box:
    raise RuntimeError("Creation did not complete")
current = request("GET", base, generation=generation)
if current["state"] != "running" or current["network"] != "none":
    raise RuntimeError("Unexpected workspace state")
```

Test the guard with a read. The header for generation 1 is `If-Match: "1"`, including both quotation marks. This deliberately mismatched request should return HTTP 412 without modifying the sandbox.

```python
wrong = request("GET", base, generation=generation + 1, status=412)
if wrong["error"]["code"] != "generation_changed":
    raise RuntimeError("Unexpected guard response")
```

A real mismatch means you need to investigate the current generation and recovery record. Do not automatically copy a new generation into an earlier write.

## Upload bytes and submit one run twice

The file API accepts raw bytes. The run uses `sync: false` because its input is already in the workspace. This avoids sending the local checkout. The policy version pins the network policy observed above. The guest opens the result in exclusive creation mode, so a duplicate execution would encounter an existing file.

```python
data = b"21"
saved = request("PUT", base + "/files?path=input.txt", data, generation=generation)
if saved["hash"] != hashlib.sha256(data).hexdigest():
    raise RuntimeError("Upload digest mismatch")

program = """from pathlib import Path
value = int(Path('input.txt').read_text())
with open('answer.txt', 'x') as output:
    output.write(str(value * 2))
print('answer saved')
"""
payload = {
    "sandbox_id": box, "policy_version": current["policy_version"],
    "argv": ["python3", "-c", program], "sync": False, "collect": ["answer.txt"],
}
run_key = uuid.uuid4().hex
def submit():
    return request("POST", "/runs", payload, status=202, key=run_key, generation=generation)

first = submit()
print("Run", first["run_id"], "command", first["command_id"], flush=True)
again = submit()
if (again["run_id"], again["command_id"]) != (first["run_id"], first["command_id"]):
    raise RuntimeError("Retry returned a different job")
run_path = "/runs/" + first["run_id"]
job = wait(run_path)
if (job["state"] != "succeeded" or job["exit_code"] != 0
        or job["artifact_status"] != "saved" or job["sandbox_id"] != box):
    raise RuntimeError("Inspect the original run before cleanup")
```

The second POST returns the original receipt. Read current status through the run ID. Use the command ID to [follow output](event-streams.md). An explicit sandbox survives the run, so it still needs a separate deletion.

## Delete the sandbox and verify the saved bytes

Address only the sandbox ID and generation you created. Once removal succeeds, download the artifact using the run ID and artifact ID. Its path is metadata and does not form part of the download URL.

```python
removed = request("DELETE", base, status=202, generation=generation)
print("Removal operation", removed["operation_id"], flush=True)
op = wait("/operations/" + removed["operation_id"])
if op["state"] != "succeeded" or op["sandbox_id"] != box:
    raise RuntimeError("Removal unconfirmed")
listing = request("GET", run_path + "/artifacts")
report, = [item for item in listing["items"] if item["path"] == "answer.txt"]
answer = request("GET", run_path + "/artifacts/" + report["id"])
if (answer != b"42" or len(answer) != report["bytes"]
        or hashlib.sha256(answer).hexdigest() != report["hash"]):
    raise RuntimeError("Unexpected report")
print("Verified answer", answer.decode())
```

Expect `Verified answer 42`. The controller retains saved artifacts for 24 hours. Download important results before their `expires_at` timestamp or before destroying a disposable controller.

## Recover an interrupted request

The example keeps the retry key in memory. A production client should persist a private record of the method, URL including query, exact body bytes, generation, tool context, principal and request key before submitting a mutation. Save the receipt immediately. Never record the bearer token in that record.

- If a response was lost, retry only a replayable operation with the original key and identical request. The controller retains request keys for 24 hours. A changed body, query or guard can return `retry_mismatch`.
- If a receipt exists, inspect `GET /v1/operations/{id}`, `GET /v1/runs/{rid}` or `GET /v1/commands/{cid}` before deciding what to do. An `outcome_unknown` response requires reconciliation.
- If the example stopped before deletion, inspect the saved sandbox ID, its generation and any pending commands. Save the necessary files first. Remove only a confirmed, idle test workspace.

See the [error reference](errors.md) for recovery decisions and [files and artifacts](files-and-artifacts.md) for whole-checkout transfers.
