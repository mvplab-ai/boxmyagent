"""Verify managed-session HTTP, CLI and SDK contracts with disposable credentials."""
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from uuid import uuid4
from urllib.request import Request, build_opener, ProxyHandler

def verify(env):
    model=env["BOXMYAGENT_FIXTURE_MODEL"]
    child={k:env[k] for k in ("PATH","HOME","BOXMYAGENT_URL","BOXMYAGENT_API_KEY")}
    if not child["BOXMYAGENT_URL"].startswith("http://127.0.0.1:"):
        raise RuntimeError("local tests only")
    def cli(*args, body=None):
        p=subprocess.run(["boxmyagent","--json",*args],input=json.dumps(body) if body else None,
                         capture_output=True,text=True,timeout=150,env=child)
        if p.returncode:
            raise RuntimeError(f"CLI {args[0:2]} failed with {p.returncode}: {p.stdout[:400]}")
        return json.loads(p.stdout)
    conf={"name":"proof","provider":"openai","model":model,"tools":["sandbox_run"],
          "system":"Use sandbox_run exactly once to run the requested command, then answer with only the actual command output. Never simulate the tool."}
    a=cli("agents","create",body=conf)
    spec={"agent_id":a["id"],"version":a["version"],"message":'Call sandbox_run with argv ["sh","-c","echo proof-from-sandbox"]. Report its actual output.',
          "limits":{"max_steps":4,"timeout_s":145,"max_tokens":16384}}
    key=uuid4().hex
    sid=cli("sessions","create","--request-key",key,body=spec)["id"]
    assert cli("sessions","create","--request-key",key,body=spec)["id"]==sid
    events=cli("sessions","events",sid,"--follow")["items"]
    types=[e["type"] for e in events]
    assert types.count("tool_result")==1, types
    assert types.index("assistant")<types.index("tool_reserved")<types.index("sandbox_allocated")<types.index("command_bound")<types.index("tool_result")
    tool=next(e["data"] for e in events if e["type"]=="tool_result")
    assert tool.get("exit_code")==0 and "proof-from-sandbox" in tool.get("output",""),tool
    assert events[-1]["type"]=="assistant" and "proof-from-sandbox" in events[-1]["data"]["message"],types
    status=cli("sessions","get",sid)
    assert status["state"]=="idle" and status["usage"]["steps"]==2,status
    origin=child["BOXMYAGENT_URL"]
    req=Request(f"{origin}/v1/sessions/{sid}/events?follow=true&after_seq={events[-2]['seq']}",
                headers={"Authorization":"Bearer "+child["BOXMYAGENT_API_KEY"]})
    with build_opener(ProxyHandler({})).open(req,timeout=10) as stream:
        assert stream.headers.get_content_type()=="text/event-stream"
        assert stream.read().count(b"event: assistant")==1
    op=cli("sessions","terminate",sid)
    for _ in range(100):
        if cli("sessions","get",sid)["state"]=="terminated":
            break
        time.sleep(.15)
    assert cli("status",op["operation_id"])["state"]=="succeeded"
    assert cli("status",status["sandbox_id"])["state"]=="destroyed"
    print(f"PASS {model} via CLI, two turns, one Linux command, replay, SSE cursor, cleanup",flush=True)
    if model=="fixture":
        for cmd in ([sys.executable,"-B","sdk/python/session_smoke.py"],["node","sdk/typescript/session_smoke.ts"]):
            subprocess.run(cmd,env=child,check=True,timeout=85)

if __name__=="__main__":
    verify(os.environ)
