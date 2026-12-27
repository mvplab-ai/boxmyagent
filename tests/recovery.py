"""Real Linux controller crash on an isolated throwaway data directory."""
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import threading
import time
from urllib.request import Request, urlopen
from urllib.error import HTTPError, URLError
from uuid import uuid4

def wait_for(test, seconds=10):
    start = time.monotonic()
    while time.monotonic() - start < seconds:
        try:
            if test():
                return time.monotonic() - start
        except URLError:
            pass
        time.sleep(.04)
    raise RuntimeError("readiness timeout")

class PendingModel(BaseHTTPRequestHandler):
    """Accept the inference request but hold the reply until the controller exits."""

    def log_message(self, *_):
        pass

    def do_POST(self):
        size = int(self.headers.get("Content-Length", "0"))
        if self.path != "/v1/chat/completions" or not 0 < size < 1048576:
            self.send_error(400)
            return
        request = json.loads(self.rfile.read(size))
        self.server.allowances.append(request["max_completion_tokens"])
        self.server.received.set()
        self.server.release.wait(15)
        self.close_connection = True


def main(root, model):
    binary = str(Path(sys.argv[1]).resolve())
    options = ["--data", str(root / "data"), "--master-key", str(root / "key")]
    token = subprocess.check_output([binary, "init", *options], text=True).strip()
    config = root / "models.json"
    config.write_text(json.dumps({"openai": {
        "models": ["fixture"],
        "endpoint": f"http://127.0.0.1:{model.server_port}/v1/chat/completions",
    }}))
    config.chmod(0o600)
    options += ["--models", str(config)]
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        addr = "127.0.0.1:%d" % sock.getsockname()[1]
    base = "http://" + addr + "/v1/"
    def serve():
        return subprocess.Popen([binary, "serve", *options, "--dev", "--backend", "local", "--listen", addr])
    def request(path, body=None, key=None, status=200, raw=False):
        headers = {"Authorization":"Bearer " + token,"Idempotency-Key":key or uuid4().hex}
        data = json.dumps(body).encode() if body is not None else None
        try:
            response = urlopen(Request(base + path, data=data, headers=headers), timeout=5)
        except HTTPError as exc:
            response = exc
        with response:
            assert response.status == status, (path, response.status, response.read()[:200])
            return response.read() if raw else json.load(response)
    def check_cursor(command, page):
        record = request(command)
        tail, terminal = page["items"][-2:]
        cursor = terminal["seq"]
        assert tail["reason"] == "unknown_tail" and tail["to_seq"] is None
        assert tail["from_seq"] == tail["seq"] == cursor - 1
        assert terminal["type"] == "interrupted" and record["outcome"] == "unknown"
        assert terminal["next_seq"] == record["next_seq"] == page["next_seq"] == cursor + 1
        assert record["first_available_seq"] == page["first_available_seq"]
        stream = command + "/output?after_seq="
        assert request(stream + str(cursor))["items"] == []
        assert request(stream + str(cursor) + "&follow=true", raw=True) == b""
        events = request(stream + str(cursor-1) + "&follow=true", raw=True)
        assert events.startswith(f"id: {cursor}\nevent: interrupted\n".encode())
        assert events.count(b"event: ") == 1
    server = serve()
    try:
        wait_for(lambda: request("health")["ok"])
        box = request("sandboxes", {"disk_mb":128},status=202)["id"]
        target = "sandboxes/" + box
        key = uuid4().hex
        cmd = {"argv":["sh","-c","echo receipt >> receipts; sync; echo written; sleep 40; echo late >> receipts"]}
        launch = lambda: request(target+"/commands",cmd,key,202)["id"]
        cid = launch()
        stream = "commands/"+cid+"/output"
        wait_for(lambda: any("written" in e.get("data","") for e in request(stream)["items"]))
        request(target+"/reset",{},status=409)
        server.kill()
        server.wait(timeout=4)
        server = serve()
        elapsed = wait_for(lambda: request("health")["ok"])
        record = request("commands/"+cid)
        assert (record["state"],record["outcome"],record["retry_safe"]) == ("interrupted","unknown",False),record
        state = request(target)
        assert state["generation"] == 2 and state["state"]=="running",state
        assert state["last_recovery"]["restored_from"]=="disk"
        assert launch()==cid
        assert request(target+"/files?path=receipts",raw=True)==b"receipt\n"
        page = request(stream)
        events = page["items"]
        assert [e["type"] for e in events]==["output","gap","interrupted"],events
        check_cursor("commands/"+cid, page)
        request(target+"/reset",{},status=202)
        assert launch()==cid
        request(target+"/commands",{"argv":["false"]},key,409)
        request(target+"/files?path=receipts",status=404)
        print(f"PASS controller SIGKILL after one durable receipt, restart {elapsed:.3f}s, unknown tail, disk recovery, no replay after replacement")
        for action in ("suspend","resume"):
            request(target+"/"+action,{},status=202)
        status=request(target)
        assert status["generation"]==3 and status["state"]=="running",status
        request(target+"/fork",{"mode":"full","count":2},status=409)
        fork=request(target+"/fork",{"mode":"files","count":2},status=202)
        assert len(fork["children"])==2
        for index, child in enumerate(fork["children"]):
            assert child["network"]=="none"
            path="sandboxes/"+child["id"]
            code=request(path+"/commands",{"argv":["sh","-c",f"echo {index} > child"]},status=202)["id"]
            wait_for(lambda: request("commands/"+code)["state"]=="succeeded")
        for index, child in enumerate(fork["children"]):
            assert request("sandboxes/"+child["id"]+"/files?path=child",raw=True)==f"{index}\n".encode()
        request(target+"/files?path=child",status=404)
        print("PASS suspend, verified resume, explicit files fork with independent children, full fork refused")

        # Exceed the 10 MiB log limit and wait for a durable final marker
        # while the original command is still alive. Poll only the last chunks.
        marker = "overflow-ready"
        program = (
            "import os,sys,time; f=open('overflow-receipts','a'); "
            "f.write('one\\n'); f.flush(); os.fsync(f.fileno()); "
            "sys.stdout.writelines(f'{n:08d}' * 512 for n in range(3072)); "
            f"sys.stdout.write('{marker}'); sys.stdout.flush(); "
            "time.sleep(45); f.write('late\\n')"
        )
        burst = {"argv":["python3", "-c", program]}
        retry = uuid4().hex
        ident = request(target+"/commands", burst, retry, 202)["id"]
        command = "commands/" + ident
        def overflow_ready():
            status = request(command)
            assert status["state"] in ("queued", "running"), status
            if status["first_available_seq"] <= 1:
                return False
            after = status["next_seq"] - 3
            chunks = request(command + f"/output?after_seq={after}")["items"]
            return "".join(e.get("data","") for e in chunks).endswith(marker)
        wait_for(overflow_ready, seconds=45)
        before = request(command)
        server.kill()
        server.wait(timeout=4)
        server = serve()
        elapsed = wait_for(lambda: request("health")["ok"])
        page = request(command + "/output")
        check_cursor(command, page)
        first = page["first_available_seq"]
        assert first == before["first_available_seq"] > 1
        assert page["next_seq"] == before["next_seq"] + 2
        gap = page["items"][0]
        assert (gap["type"], gap["reason"], gap["from_seq"], gap["to_seq"], gap["seq"]) == (
            "gap", "retention", 1, first-1, first-1)
        chunks = page["items"][1:-2]
        assert [e["seq"] for e in chunks] == list(range(first, before["next_seq"]))
        retained = "".join(e["data"] for e in chunks)
        assert 9 << 20 <= len(retained) <= 10 << 20
        expected = "".join(f"{n:08d}" * 512 for n in range(3072)) + marker
        assert expected.endswith(retained)
        assert request(target+"/commands", burst, retry, 202)["id"] == ident
        assert request(target+"/files?path=overflow-receipts", raw=True) == b"one\n"
        print(f"PASS 12 MiB controller SIGKILL, restart {elapsed:.3f}s, retained {len(retained)} bytes, "
              f"gap 1..{first-1}, no replay, JSON and SSE next_seq {page['next_seq']}")

        # An in-flight completion may consume the entire allowance, even if
        # its response never reaches the original controller.
        agent = request("agents", {"name": "restart", "model": "fixture",
                                   "provider": "openai", "tools": []}, status=201)
        spec = {"agent_id": agent["id"], "message": "wait for controller restart",
                "limits": {"max_tokens": 300, "max_steps": 4, "timeout_s": 60}}
        retry = uuid4().hex
        sid = request("sessions", spec, retry, 202)["id"]
        path = "sessions/" + sid
        assert model.received.wait(10), "no inference request"
        server.kill()
        server.wait(timeout=4)
        model.release.set()
        server = serve()
        wait_for(lambda: request("health")["ok"])
        wait_for(lambda: request(path)["state"] == "idle")
        assert request("sessions", spec, retry, 202)["id"] == sid
        assert request(path)["usage"] == {"steps": 1, "tokens": 300}
        request(path + "/events", {"message": "follow-up"})
        wait_for(lambda: request(path)["state"] == "terminated")
        events = request(path + "/events")["items"]
        assert sum(e["type"] == "model_interrupted" for e in events) == 1
        assert [e["data"]["reason"] for e in events if e["type"] == "limit_reached"] == ["tokens"]
        assert model.allowances == [300]
        assert not request(path)["sandbox_id"]
        print("PASS killed controller during inference, one request, 300-token allowance preserved, "
              "same session on retry, over-limit follow-up blocked")
    finally:
        if server.poll() is None:
            server.terminate()
            server.wait(timeout=10)

if __name__ == "__main__":
    if sys.platform!="linux" or os.geteuid()==0 or len(sys.argv)!=2:
        sys.exit("Run as nonroot on Linux: python3 tests/recovery.py ./bin/boxmyagentd")
    with tempfile.TemporaryDirectory() as tmp, ThreadingHTTPServer(("127.0.0.1", 0), PendingModel) as model:
        model.received = threading.Event()
        model.release = threading.Event()
        model.allowances = []
        threading.Thread(target=model.serve_forever, daemon=True).start()
        try:
            main(Path(tmp), model)
        finally:
            model.release.set()
            model.shutdown()
