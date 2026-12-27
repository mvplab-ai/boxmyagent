"""Paired wall time for fresh offline CLI runs."""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import platform
import random
import re
import signal
import statistics
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import bench
sys.path.insert(0, str(Path(__file__).resolve().parent))
import paired

TASKS = ("true", "python", "unittest")
SIDES = ("before", "after")
CACHE = ["-X", "pycache_prefix=/tools/pycache"]
# The nested interpreter keeps verbose import logs inside the guest. This
# unmeasured check runs in a separate fresh workspace on each controller.
PROBE = r"""
import os, subprocess, sys
prepared = sys.argv[1] == 'prepared'
args = [sys.executable, '-I', '-B']
if prepared:
    assert sys.pycache_prefix == '/tools/pycache'
    assert os.statvfs(sys.pycache_prefix).f_flag & os.ST_RDONLY
    args.extend(['-X', 'pycache_prefix=/tools/pycache'])
else:
    assert sys.pycache_prefix is None
p = subprocess.run(args + ['-v', '-c', 'import unittest'], capture_output=True, timeout=15)
assert p.returncode == 0
used = any(b"code object from '/tools/pycache/" in line and b"/unittest/__init__." in line
           for line in p.stderr.splitlines())
assert used == prepared
print("verified")
"""


def plan(rounds, seed):
    rng = random.Random(seed)
    orders = {}
    for task in TASKS:
        order = [SIDES, SIDES[::-1]] * (rounds // 2)
        if rounds % 2:
            order.append(rng.choice([SIDES, SIDES[::-1]]))
        rng.shuffle(order)
        orders[task] = order
    for index in range(rounds):
        tasks = list(TASKS)
        rng.shuffle(tasks)
        for task in tasks:
            for side in orders[task][index]:
                yield "new", task, side, index + 1


class Fresh(bench.Box):
    def __init__(self, prepared, *args):
        self.prepared, self.boxes = prepared, set()
        super().__init__(*args)

    def invoke(self, mode, argv):
        bench.require(mode == "new", "expected fresh run")
        if self.prepared and argv[:4] == bench.PYTHON:
            argv = [*argv[:3], *CACHE, *argv[3:]]
        return super().invoke(mode, argv)

    def cli(self, *args):
        reply = super().cli(*args)
        if args[0] == "status":
            sid = reply.get("sandbox_id", "")
            bench.require(re.fullmatch(r"sb_[a-f0-9]{32}", sid) and sid not in self.boxes
                          and not (self.tmp / "data/boxes" / sid).exists(), "invalid workspace retirement")
            self.boxes.add(sid)
        return reply

    def preflight(self):
        argv = [*bench.PYTHON, PROBE, "prepared" if self.prepared else "plain"]
        reply = bench.run(*self.invoke("new", argv))
        bench.require(reply.returncode == 0 and reply.stdout == b"verified\n", "Python cache preflight failed")
        self.verify("new", reply.stderr)

    def close(self):
        super().close()
        bench.require(not any((self.tmp / "data/boxes").iterdir()), "workspace still present")


def analyze(report, expected):
    samples = report["samples"]
    report["results"] = bench.summarize(samples, expected)
    for task in TASKS:
        values = [s for s in samples if s["workload"] == task]
        deltas = []
        for a, b in zip(values[::2], values[1::2], strict=True):
            bench.require(a["round"] == b["round"] and a["client"] != b["client"], "unpaired samples")
            before, after = (a, b) if a["client"] == "before" else (b, a)
            deltas.append(before["ms"] - after["ms"])
        report["pairs"].append(dict(workload=task, count=len(deltas), after_faster=sum(v > 0 for v in deltas),
                                    median_before_minus_after_ms=round(statistics.median(deltas), 6),
                                    p95_before_minus_after_ms=bench.percentile(deltas, .95)))


def execute(args, report):
    expected = list(plan(args.rounds, args.seed))
    # This process owns its imported workload mapping. Keep the published
    # three-test program unchanged, and match paired.py's literal print(42).
    bench.WORK["python"] = (bench.PYTHON + ["print(42)"], b"42\n")
    clients = {}
    with tempfile.TemporaryDirectory(prefix="bma-fresh-", dir="/var/tmp") as d:
        root = Path(d)

        with ExitStack() as stack:
            for side in SIDES:
                tmp = root / side
                kit = getattr(args, side)
                prepared = args.prepared and side == "after"
                api = stack.enter_context(paired.controller(kit / "bin/boxmyagentd", tmp, prepared=prepared))
                url = f"http://{paired.HOST}:{api.port}"
                client = clients[side] = Fresh(prepared, kit, bench.kit(kit), tmp, url, api.key)
                stack.callback(client.close)
            for client in clients.values():
                client.preflight()
            report["preflight_verified"] = True
            for step in expected:
                row = bench.sample(step, clients, None)
                report["samples"].append(row)
                bench.require(row["ok"], "sample failed, no replay")
        for side, client in clients.items():
            count = args.rounds * len(TASKS)
            bench.require(len(client.commands) == len(client.runs) == len(client.boxes) == count + 1,
                          "unexpected receipt count")
            report["receipts"][side] = dict(commands=count, removed_runs=count, retired_workspaces=count,
                                            extra_verified_preflight_runs=1)
    bench.require(not root.exists(), "temporary state retained")
    report["cleanup_verified"] = True
    analyze(report, expected)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in SIDES:
        parser.add_argument("--" + name, required=True, type=lambda x: Path(x).resolve())
    parser.add_argument("--rounds", type=int, default=40)
    parser.add_argument("--seed", type=int, default=753)
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--prepared", action="store_true", help="enable candidate-only read-only Python cache")
    args = parser.parse_args()
    if sys.platform != "linux" or not os.geteuid() or not os.getegid() or args.rounds < 1 or args.before == args.after:
        parser.error("require non-root Linux, distinct trusted kits and positive rounds")
    os.umask(0o077)
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    report = dict(rounds=args.rounds, seed=args.seed, prepared=args.prepared,
                  samples=[], results=[], pairs=[], receipts={}, cleanup_verified=False, preflight_verified=False,
                  kernel=platform.release(), arch=platform.machine(), python=platform.python_version(),
                  timing="Fresh no-sync CLI launch through exit, output and automatic workspace removal. "
                         "Controller boot, one Python preflight per side and receipt checks excluded.",
                  stats="Balanced randomized pairs. Linear p50/p95. Aborted reports are incomplete.",
                  candidate="Local Python cache and guest pycache_prefix" if args.prepared else "Plain")
    with args.output.open("x") as stream:
        try:
            report["sha256"] = {
                side: {exe: hashlib.sha256((getattr(args, side) / "bin" / exe).read_bytes()).hexdigest()
                       for exe in ("boxmyagent", "boxmyagentd")} for side in SIDES}
            execute(args, report)
        except (Exception, KeyboardInterrupt) as exc:
            report["aborted"] = str(exc) if isinstance(exc, bench.ProofError) else type(exc).__name__
        finally:
            json.dump(report, stream, indent=2)
            stream.write("\n")
    if report.get("aborted") or not report["cleanup_verified"]:
        raise SystemExit("Trial incomplete. Inspect the sanitized report.")


if __name__ == "__main__":
    sys.dont_write_bytecode = True
    main()
