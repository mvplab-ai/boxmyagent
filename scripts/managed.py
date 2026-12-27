"""Run a real Linux sandbox tool loop with a local fixture or installed Ollama model."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import argparse
import json
import os
import subprocess
import sys
import threading
from urllib.request import build_opener, ProxyHandler

ROOT=Path(__file__).resolve().parents[1]
class Fixture(BaseHTTPRequestHandler):
    def log_message(self,*args):
        pass

    def do_POST(self):
        n=int(self.headers.get('Content-Length','0'))
        if self.path!='/v1/chat/completions' or not 0<n<1048576:
            self.send_error(400)
            return
        body=json.loads(self.rfile.read(n))
        m=body["messages"][-1]
        if body["model"]!="fixture" or self.headers.get("Authorization"):
            self.send_error(400)
            return
        if m["role"]=="tool":
            if "proof-from-sandbox" not in m["content"]:
                self.send_error(422)
                return
            reply={"role":"assistant","content":"verified proof-from-sandbox"}
            reason="stop"
        else:
            call={"name":"sandbox_run","arguments":json.dumps({"argv":["sh","-c","echo proof-from-sandbox"]})}
            reply={"role":"assistant","content":"","tool_calls":[{"id":"step_1","type":"function","function":call}]}
            reason="tool_calls"
        data=json.dumps({"choices":[{"message":reply,"finish_reason":reason}],
                         "usage":{"prompt_tokens":120,"completion_tokens":32}}).encode()
        self.send_response(200)
        self.send_header("Content-Type","application/json")
        self.send_header("Content-Length",str(len(data)))
        self.end_headers()
        self.wfile.write(data)

@contextmanager
def endpoint(real):
    if real:
        opener=build_opener(ProxyHandler({}))
        with opener.open("http://127.0.0.1:11434/api/tags",timeout=5) as response:
            local=json.load(response)["models"]
        if not any(x["name"]=="qwen3.5:9b" and x["size"]>1_000_000_000 and not x.get("remote_host") for x in local):
            raise RuntimeError("local qwen3.5:9b required, no automatic downloads")
        yield 11434,"qwen3.5:9b"
        return
    with ThreadingHTTPServer(("127.0.0.1",0),Fixture) as service:
        threading.Thread(target=service.serve_forever,daemon=True).start()
        try:
            yield service.server_port,"fixture"
        finally:
            service.shutdown()

def main():
    parser=argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ollama",action="store_true")
    parser.add_argument('--shell',action='store_true')
    args=parser.parse_args()
    if args.shell and not args.ollama:
        parser.error('interactive sessions require --ollama')
    with endpoint(args.ollama) as (port,model):
        env=dict(os.environ,BOXMYAGENT_FIXTURE_PORT=str(port),BOXMYAGENT_FIXTURE_MODEL=model)
        command=[sys.executable,"-B","scripts/local.py","--managed"]
        if args.shell:
            command[-1]="--managed-shell"
        subprocess.run(command,cwd=ROOT,env=env,check=True,timeout=None if args.shell else 240)

if __name__=="__main__":
    main()
