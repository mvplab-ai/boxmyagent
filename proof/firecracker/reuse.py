"""Check sequential commands, including a process tree that outlives its leader."""
import argparse
import os
from pathlib import Path
import re
import sys
sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk/python"))
from boxmyagent import Client


def main(project):
    client = Client()
    h = client.request("GET", "/health")
    if not (re.fullmatch(r"https?://127\.0\.0\.1:[0-9]+", os.environ["BOXMYAGENT_URL"])
            and h.project == project and "admin" in h.scopes and
            any(b.name == "firecracker" and b.full_fork for b in h.backends)
            and not client.request("GET", "/sandboxes")["items"]):
        raise RuntimeError("use an empty, disposable live-fork controller")
    box = client.create(memory_mb=384, disk_mb=256, policy={"lifetime": 150}).wait(50).sandbox_id
    try:
        for i in range(12):
            start = 'sleep 20 & echo $! > descendant' if i % 3 == 1 else ':'
            cmd = 'set -e; if test -s descendant; then test ! -d /proc/$(cat descendant); fi; '+start
            result = client.exec(box, ["sh", "-ec", cmd], generation=1)
            if result.exit_code != 0:
                raise RuntimeError(f"command {i+1} exited {result.exit_code}")
    finally:
        if client.lifecycle(box, "destroy").wait(60).state != "succeeded":
            raise RuntimeError("unconfirmed deletion")
    print("PASS 12 commands reused one microVM, with descendant cleanup after four of them")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-project", required=True)
    main(parser.parse_args().disposable_project)
