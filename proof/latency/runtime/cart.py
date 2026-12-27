"""Time both cart reports with and without prepared Python on one trusted Linux kit."""
import argparse
from contextlib import ExitStack
import hashlib
import json
import os
from pathlib import Path
import random
import signal
import statistics
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
from fresh import CACHE, bench
import paired


SIDES = ("plain", "prepared")


def plan(rounds):
    order = [SIDES, SIDES[::-1]] * (rounds // 2)
    random.Random(127).shuffle(order)
    return [("cart", "collect", side, n) for n, pair in enumerate(order, 1) for side in pair]


def prepared_cart(module):
    # Only this kit's private demo functions see the extra interpreter argument.
    original = module["cli"]

    def cli(cart, env, *args, **kwargs):
        if args[0] == "run":
            bench.require(args[-3:] == ("python3", "-B", "run_tests.py"), "unexpected cart command")
            args = (*args[:-1], *CACHE, args[-1])
        return original(cart, env, *args, **kwargs)

    module["check_run"].__globals__["cli"] = cli


def execute(kit, report):
    rounds = report["rounds"]
    steps = plan(rounds)
    clients = {}
    with tempfile.TemporaryDirectory(prefix="bma-cart-", dir="/var/tmp") as base, ExitStack() as stack:
        for side in SIDES:
            tmp = Path(base) / side
            prepared = side == "prepared"
            api = stack.enter_context(paired.controller(kit / "bin/boxmyagentd", tmp, prepared=prepared))
            module = bench.kit(kit)
            if prepared:
                prepared_cart(module)
            url = f"http://{paired.HOST}:{api.port}"
            clients[side] = bench.Box(kit, module, tmp, url, api.key)
            stack.callback(clients[side].close)
        for step in steps:
            row = bench.sample(step, clients, None)
            report["samples"].append(row)
            bench.require(row["ok"], "cart sample failed")
        for side, client in clients.items():
            count = len(client.runs)
            bench.require(count == rounds * 2, "unexpected receipt count")
            report["receipts"][side] = dict(verified_reports=count, removed_runs=count)
    report["results"] = bench.summarize(report["samples"], steps)
    plain, prepared = ([s["ms"] for s in report["samples"] if s["client"] == who] for who in SIDES)
    deltas = [a - b for a, b in zip(plain, prepared, strict=True)]
    report["median_delta"] = statistics.median(deltas)
    report["after_faster"] = sum(d > 0 for d in deltas)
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
    kit = args.kit.resolve()
    report = dict(rounds=args.rounds, seed=127, samples=[], receipts={}, cleanup_verified=False,
                  sha256=hashlib.sha256((kit / "bin/boxmyagentd").read_bytes()).hexdigest(),
                  method="Same controller build with cache off/on. Both runs, edit, reports and removal "
                         "timed. Initial source copy and controller startup excluded.")
    with args.output.open("x") as stream:
        try:
            execute(kit, report)
        except (Exception, KeyboardInterrupt) as exc:
            report["aborted"] = str(exc) if isinstance(exc, bench.ProofError) else type(exc).__name__
            raise SystemExit("Incomplete cart trial. Inspect the sanitized report.") from None
        finally:
            json.dump(report, stream, indent=2)
            stream.write("\n")


if __name__ == "__main__":
    main()
