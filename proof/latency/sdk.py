"""Compare two trusted unpacked Linux kits on one non-root host, offline.

Keep bench.py beside this file. Use Python 3.10+, bubblewrap, unshare and
unprivileged user and network namespaces. Each kit starts its own loopback
development controller. No CLI, model service or external provider is timed.
"""
import argparse
from collections import Counter
from contextlib import ExitStack
import hashlib
import importlib
import json
import os
from pathlib import Path
import platform
import random
import signal
import sys
import tempfile
from time import perf_counter_ns

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench import BOXES, ProofError, kit, percentile, require


ACTIONS = [1, -1, 2]
SOURCE = """def reset(seed):
    start = seed % 11
    return [start, start+2], start, {}

def step(state, action):
    position, target = state
    position += action
    done = position == target
    reward = 10 if done else -abs(target-position)
    return [position, target], position, reward, done, False, {}
"""


def load_sdk(root):
    # Keep the original Client class and transport from each kit, including
    # the module globals used by Command.wait inside SandboxEnv.
    source = root / "sdk/python"
    names = ("boxmyagent", "boxmyagent_rl")
    saved = {name: sys.modules.pop(name, None) for name in names}
    sys.path.insert(0, str(source))
    try:
        for name in names:
            module = importlib.import_module(name)
            require(Path(module.__file__).resolve() == source / (name + ".py"), "incorrect SDK")
        return sys.modules["boxmyagent_rl"]
    finally:
        sys.path.pop(0)
        for name, previous in saved.items():
            sys.modules.pop(name, None)
            if previous is not None:
                sys.modules[name] = previous


def plan(rounds, seed):
    rng = random.Random(seed)
    for n in range(1, rounds + 1):
        for workload in rng.sample(["exec", "run", "episode"], 3):
            for name in rng.sample(BOXES, 2):
                yield workload, name, n


def read_counts(entries):
    # The controller audits GET /audit itself after returning the newest
    # 1,000 rows. The previous read marks the start of this sample.
    counts = dict(commands=0, runs=0, operations=0)
    commands = Counter()
    for i, entry in enumerate(entries):
        if entry["action"] == "GET audit":
            break
    else:
        raise ProofError("incomplete audit window")
    for entry in reversed(entries[:i]):
        method, _, route = entry["action"].partition(" ")
        if method == "GET" and route in counts:
            require(entry["result"] == 200, "unsuccessful status GET")
            counts[route] += 1
            if route != "operations":
                commands[entry["command_id"]] += 1
    return counts, commands


def episode(client, env_type, seed, row):
    env = env_type(client, SOURCE, max_steps=len(ACTIONS), disk_mb=128)
    results, times = [], []
    start = perf_counter_ns()
    with env:
        initial = env.reset(seed)
        reset = perf_counter_ns()
        box = env.sandbox_id
        for action in ACTIONS:
            tick = perf_counter_ns()
            results.append(env.step(action))
            times.append((perf_counter_ns() - tick) / 1e6)
        closing = perf_counter_ns()
    end = perf_counter_ns()
    row.update(ms=(end-start)/1e6, reset_ms=(reset-start)/1e6, steps_ms=times,
               close_ms=(end-closing)/1e6, seed=seed, rewards=[v[1] for v in results])
    x = seed % 11
    require(initial == (x, {}) and results == [
        (x+1, -1, False, False, {}), (x, -2, False, False, {}), (x+2, 10, True, False, {})
    ], "incorrect RL transition")
    require(env.sandbox_id is None and client.sandbox(box).state == "destroyed",
            "RL sandbox cleanup unconfirmed")


def sample(client, env_type, warm, workload, seed, row, seen):
    if workload == "episode":
        episode(client, env_type, seed, row)
    else:
        start = perf_counter_ns()
        if workload == "exec":
            handle = client.exec(warm, ["true"], wait=False)
        else:
            handle = client.runs.submit(sandbox_id=warm, argv=["true"])
        waiting = perf_counter_ns()
        result = handle.wait(30)
        end = perf_counter_ns()
        row.update(ms=(end-start)/1e6, wait_ms=(end-waiting)/1e6)
        require(result.id == handle.id and result.sandbox_id == warm and result.state == "succeeded"
                and result.outcome == "exited" and result.exit_code == 0
                and result.dispatch_state == "dispatched", "invalid SDK receipt")
    counts, commands = read_counts(client.request("GET", "/audit")["items"])
    require(not seen.intersection(commands), "duplicate command receipt")
    if workload == "episode":
        require(len(commands) == 1 + len(ACTIONS) and counts["operations"] >= 2,
                "missing RL status reads")
        row.update(reset_gets=next(iter(commands.values())), step_gets=list(commands.values())[1:])
    else:
        require(list(commands) == [result.command_id], "missing wait status reads")
    seen.update(commands)
    row.update(status_gets=counts, ok=True)


def summary(samples):
    groups = {}
    for row in samples:
        name, task = row["client"], row["workload"]
        groups.setdefault((name, task), []).append(row["ms"])
        if task == "episode":
            groups.setdefault((name, "reset"), []).append(row["reset_ms"])
            groups.setdefault((name, "step"), []).extend(row["steps_ms"])
            groups.setdefault((name, "close"), []).append(row["close_ms"])
        else:
            groups.setdefault((name, task + "_wait"), []).append(row["wait_ms"])
    return [dict(client=name, workload=task, attempts=len(values), durations_ms=values,
                 p50_ms=percentile(values, .5), p95_ms=percentile(values, .95))
            for (name, task), values in sorted(groups.items())]


def execute(args, report):
    clients, warm = {}, {}
    seen = {name: set() for name in BOXES}
    with tempfile.TemporaryDirectory(prefix="bma-sdk-") as tmp:
        def close(name):
            client = clients[name][0]
            final = client.lifecycle(warm[name], "destroy").wait(30)
            require(final.state == "succeeded" and final.sandbox_id == warm[name]
                    and client.request("GET", "/sandboxes")["items"] == [], "incomplete cleanup")

        def active():
            with ExitStack() as cleanup:
                for name, (client, _) in clients.items():
                    op = client.create(disk_mb=128, policy={"network": "none"}).wait(30)
                    require(op.state == "succeeded", "warm setup failed")
                    warm[name] = op.sandbox_id
                    cleanup.callback(close, name)
                    client.request("GET", "/audit")
                for task, name, n in plan(args.rounds, args.seed):
                    row = dict(workload=task, client=name, round=n, ok=False)
                    report["samples"].append(row)
                    sample(*clients[name], warm[name], task, args.seed+n-1, row, seen[name])

        def launch(index):
            if index == len(BOXES):
                return active()
            name = BOXES[index]
            root = getattr(args, name)
            directory = Path(tmp).resolve() / name
            directory.mkdir()
            sdk = load_sdk(root)

            def ready(url, token):
                require(url.startswith("http://127.0.0.1:"), "expected loopback controller")
                client = sdk.Client(url=url, api_key=token)
                require(client.request("GET", "/sandboxes")["items"] == [], "expected fresh project")
                clients[name] = (client, sdk.SandboxEnv)
                launch(index + 1)

            kit(root)["linux"](directory, ready)

        launch(0)
    require(all(len(ids) == args.rounds * (3 + len(ACTIONS)) for ids in seen.values()),
            "missing command receipts")
    report["cleanup_verified"] = True
    report["results"] = summary(report["samples"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("before", "after"):
        parser.add_argument("--" + name, type=lambda p: Path(p).resolve(), required=True)
    parser.add_argument("--rounds", type=int, default=30)
    parser.add_argument("--seed", type=int, default=45)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if (sys.platform != "linux" or not os.geteuid() or not os.getegid() or args.before == args.after
            or args.rounds < 1 or not 0 <= args.seed <= 2**63 - args.rounds):
        parser.error("use non-root Linux, separate trusted kits, positive rounds and valid RL seeds")
    os.umask(0o077)
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    report = dict(rounds=args.rounds, seed=args.seed, actions=ACTIONS, samples=[], results=[],
                  cleanup_verified=False, kernel=platform.release(), arch=platform.machine(),
                  python=platform.python_version(), environment_sha256=hashlib.sha256(SOURCE.encode()).hexdigest(),
                  setup="Paired shuffled order, two loopback local controllers, one warm sandbox per kit.",
                  sdk="Warm true submission through completion. Separate wait_ms excludes submission.",
                  episode="New sandbox per reset, seed + round - 1, three steps and confirmed close.",
                  stats="Wall ms, linear p50/p95. Step distribution pools the three calls per episode.",
                  counts="Status GET counts from controller audit outside timers. Abort on missing proof.")
    with args.output.open("x") as out:
        try:
            files = ("bin/boxmyagentd", "sdk/python/boxmyagent.py", "sdk/python/boxmyagent_rl.py")
            report["sha256"] = {name: {f: hashlib.sha256((getattr(args, name)/f).read_bytes()).hexdigest()
                                       for f in files} for name in BOXES}
            execute(args, report)
        except Exception as exc:
            report["aborted"] = str(exc) if isinstance(exc, ProofError) else type(exc).__name__
        finally:
            json.dump(report, out, indent=2)
            out.write("\n")
    if not report["cleanup_verified"]:
        raise SystemExit("SDK proof failed. Inspect the JSON report.")


if __name__ == "__main__":
    sys.dont_write_bytecode = True
    main()
