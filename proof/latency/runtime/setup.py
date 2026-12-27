"""Measure authenticated startup of the same local Linux controller with cache off and on."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import random
import re
import signal
import statistics
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
import paired


HEADER = """
import os, struct, unittest
try:
    with open(unittest.__spec__.cached, "rb") as source:
        magic, flags, stamp, size = struct.unpack("<4I", source.read(16))
    print("header flags", flags, "source hash" if flags & 1 else "header mtime " + str(stamp),
          "source mtime", os.stat(unittest.__file__).st_mtime)
except (OSError, TypeError, struct.error):
    print("no readable bytecode header")
"""


def diagnostics(report):
    # Probe the guest interpreter's system installation outside both timers.
    def python(*args):
        return subprocess.run(["/usr/bin/python3", "-I", "-B", *args], capture_output=True,
                              check=True, timeout=20, env={"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"})

    report["import_unittest_us"] = []
    for _ in range(30):
        log = python("-X", "importtime", "-c", "import unittest").stderr
        match = re.search(rb"\|\s*(\d+)\s*\|\s*unittest\s*$", log, re.MULTILINE)
        paired.require(match, "missing cumulative unittest import time")
        report["import_unittest_us"].append(int(match[1]))
    log = python("-v", "-c", "import unittest").stderr.decode(errors="replace")
    report["stale"] = sorted(set(re.findall(r"# bytecode is stale for '([\w.]+)'", log)))
    report["unittest_source"] = python("-c", HEADER).stdout.decode().strip()


def execute(binary, report):
    order = [(False, True), (True, False)] * (report["rounds"] // 2)
    random.Random(444).shuffle(order)
    for n, pair in enumerate(order):
        for prepared in pair:
            with tempfile.TemporaryDirectory(prefix="bma-setup-", dir="/var/tmp") as base:
                root = Path(base) / "server"
                data = root / "data"
                with paired.controller(binary, root, prepared=prepared, poll_interval=.002) as client:
                    dirs = list(data.glob("boxmyagent-stdlib-*"))
                    paired.require(len(dirs) == int(prepared), "unexpected cache count")
                    files = [f for directory in dirs for f in directory.rglob("*.pyc")]
                    paired.require(bool(files) == prepared, "unexpected bytecode inventory")
                    report["samples"].append(dict(round=n, prepared=prepared, ms=client.startup_ms,
                                                  files=len(files), bytes=sum(f.stat().st_size for f in files)))
                paired.require(not any(data.glob("boxmyagent-stdlib-*")), "cache left behind")
    plain, cached = ([s["ms"] for s in report["samples"] if s["prepared"] == v] for v in (False, True))
    report["plain_ms"] = statistics.median(plain)
    report["prepared_ms"] = statistics.median(cached)
    report["paired_extra_ms"] = statistics.median(b - a for a, b in zip(plain, cached, strict=True))
    diagnostics(report)
    report["cleanup_verified"] = True


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("kit", type=Path)
    parser.add_argument("rounds", type=int)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    if sys.platform != "linux" or not os.geteuid() or not os.getegid():
        parser.error("use a non-root Linux account")
    if not 2 <= args.rounds <= 1000 or args.rounds % 2:
        parser.error("use an even number of pairs from 2 through 1000")
    os.umask(0o077)
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    binary = args.kit.resolve() / "bin/boxmyagentd"
    report = dict(rounds=args.rounds, seed=444, samples=[], cleanup_verified=False,
                  sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                  method="Server spawn to first authenticated health response. 2 ms retry. Init excluded.")
    with args.output.open("x") as stream:
        try:
            execute(binary, report)
        except (Exception, KeyboardInterrupt) as exc:
            report["aborted"] = str(exc) if isinstance(exc, paired.CheckError) else type(exc).__name__
            raise SystemExit("Incomplete setup trial. Inspect the sanitized report.") from None
        finally:
            json.dump(report, stream, indent=2)
            stream.write("\n")


if __name__ == "__main__":
    main()
