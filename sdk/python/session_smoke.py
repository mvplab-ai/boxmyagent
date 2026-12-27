"""Run with the disposable managed-session fixture and its local model stub."""
from urllib.parse import urlsplit
import os

from boxmyagent import Client


def check(condition, reason):
    if not condition:
        raise RuntimeError(reason)


if __name__ == "__main__":
    check(urlsplit(os.environ["BOXMYAGENT_URL"]).hostname in ("127.0.0.1", "::1", "localhost"),
          "use the disposable loopback controller")
    client = Client()
    agent = client.agents.create("python-proof", provider="openai", model="fixture", system="Run the proof.",
                                 tools=["sandbox_run"])
    check(client.agents.get(agent.id, agent.version).tools == ["sandbox_run"], "agent version mismatch")
    active = client.sessions.create(agent.id, "proof", version=agent.version)
    session = client.sessions.get(active.id)
    try:
        result = session.wait(45)
        check(result.state == "idle" and result.sandbox_id, "expected idle session with a sandbox")
        events = session.events()["items"]
        check([e.seq for e in events] == list(range(1, result.next_seq)), "event sequence mismatch")
        tools = [e for e in events if e.type == "tool_result"]
        check(len(tools) == 1 and "proof-from-sandbox" in tools[0].data.output, "missing sandbox output")
        tail = list(session.follow(tools[0].seq))
        check(any(e.type == "assistant" and "verified proof-from-sandbox" in e.data.message for e in tail),
              "assistant did not receive the tool result")
    finally:
        operation = session.terminate()
        check(operation.wait(30).state == "succeeded", "sandbox cleanup failed")
        check(session.wait(5).state == "terminated", "session did not terminate")
    print("PASS Python managed session, tool output, cursor and termination", flush=True)
