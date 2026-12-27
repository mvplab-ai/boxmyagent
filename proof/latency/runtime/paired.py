"""Paired loopback API timings for two trusted Linux kits. No CLI polls or model calls.

Pass unpacked kits or individual boxmyagentd executables. Runs two isolated,
unprivileged development controllers. Only successful complete runs may be compared.
"""
import argparse
from contextlib import ExitStack, contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import random
import re
import secrets
import signal
import socket
import statistics
import subprocess
import sys
import tempfile
import time

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from bench import PYTHON, TEST, ProofError as CheckError, percentile, require

WORK = {"true": (["true"], ""), "python": (PYTHON + ["print(42)"], "42\n"),
        "unittest": (PYTHON + [TEST], "3 passed\n")}
TASKS = ("create", *WORK)
SIDES = ("before", "after")
HOST = "127.0.0.1"


def plan(rounds, seed):
    rng = random.Random(seed)
    orders = {}
    for task in TASKS:
        choices = [SIDES, SIDES[::-1]] * (rounds // 2)
        if rounds % 2:
            choices.append(rng.choice([SIDES, SIDES[::-1]]))
        rng.shuffle(choices)
        orders[task] = choices
    for i in range(rounds):
        tasks = list(TASKS)
        rng.shuffle(tasks)
        for task in tasks:
            for side in orders[task][i]:
                yield i + 1, task, side


def summarize(samples, rounds, seed):
    require([(v["round"], v["workload"], v["client"]) for v in samples] == list(plan(rounds, seed))
            and all(v["ok"] for v in samples), "incomplete trial")
    rows, pairs = [], []
    for task in TASKS:
        data = {}
        for side in SIDES:
            values = [s["ms"] for s in samples if s["client"] == side and s["workload"] == task]
            data[side] = values
            rows.append(dict(mode="create" if task == "create" else "warm", workload=task, client=side,
                             attempts=len(values), failures=0, p50_ms=percentile(values, .5),
                             p95_ms=percentile(values, .95), durations_ms=values))
        delta = [a - b for a, b in zip(data["before"], data["after"], strict=True)]
        pairs.append(dict(workload=task, count=len(delta), after_faster=sum(d > 0 for d in delta),
                          median_before_minus_after_ms=round(statistics.median(delta), 6)))
    return rows, pairs


class Driver:
    def __init__(self, port, key, root):
        self.port, self.key, self.root = port, key, root
        self.seen = {kind: set() for kind in ("sb", "cmd", "op", "mutation")}
        self.retired = set()
        self.warm = None

    def fresh(self, kind, value):
        require(isinstance(value, str) and re.fullmatch(kind + r"_[0-9a-f]{32}", value)
                and value not in self.seen[kind], "invalid or reused receipt")
        self.seen[kind].add(value)
        return value

    def call(self, method, path, data=None, *, generation=None, wait=False):
        headers = {"Authorization": "Bearer " + self.key}
        if method != "GET":
            headers["Idempotency-Key"] = self.fresh("mutation", "mutation_" + secrets.token_hex(16))
        if generation is not None:
            headers["If-Match"] = f'"{generation}"'
        if wait:
            headers["X-Boxmyagent-Wait-Ms"] = "200"
        if data is not None:
            data = json.dumps(data, separators=(",", ":")).encode()
            headers["Content-Type"] = "application/json"
        conn = http.client.HTTPConnection(HOST, self.port, timeout=15)
        try:
            conn.request(method, "/v1/" + path, data, headers)
            response = conn.getresponse()
            require(response.status == (200 if method == "GET" else 202),
                    f"unexpected API status {response.status}")
            return json.loads(response.read(1 << 20))
        finally:
            conn.close()

    def terminal(self, kind, identifier):
        deadline = time.monotonic() + 25
        reads = 0
        while time.monotonic() < deadline:
            result = self.call("GET", kind + "/" + identifier, wait=kind == "commands")
            reads += 1
            if result["state"] not in ("queued", "running", "collecting"):
                return result, reads
        raise CheckError("completion timeout")

    def operation(self, method, path, data=None, box=None, row=None):
        started = time.perf_counter_ns()
        reply = self.call(method, path, data, generation=box[1] if box else None)
        operation = self.fresh("op", reply["operation_id"])
        done, reads = self.terminal("operations", operation)
        elapsed = time.perf_counter_ns() - started
        if row is not None:
            row.update(ns=elapsed, ms=elapsed / 1e6, status_reads=reads)
        result = (reply["id"], reply["generation"])
        require(done["state"] == "succeeded" and done["id"] == done["operation_id"] == operation
                and (done["sandbox_id"], done["generation"]) == result, "operation receipt mismatch")
        if box:
            require(result == box, "wrong retirement target")
        return result

    def create(self, row=None):
        box = self.operation("POST", "sandboxes", {"disk_mb": 128, "policy": {"network": "none"}}, row=row)
        sid = self.fresh("sb", box[0])
        view = self.call("GET", "sandboxes/" + sid)
        require((view["id"], view["generation"]) == box and view["backend"] == "local"
                and view["network"] == "none" and view["state"] == "running"
                and (self.root / "data/boxes" / sid / "workspace").is_dir(), "workspace not ready")
        return box

    def retire(self, box):
        sid, _ = box
        self.operation("DELETE", "sandboxes/" + sid, box=box)
        require(not (self.root / "data/boxes" / sid).exists()
                and sid not in {v["id"] for v in self.call("GET", "sandboxes")["items"]},
                "retired workspace remains")
        self.retired.add(sid)

    def command(self, task, row=None):
        argv, expected = WORK[task]
        sid, generation = self.warm
        path = "sandboxes/" + sid + "/commands"
        started = time.perf_counter_ns()
        sent = self.call("POST", path, {"argv": argv}, generation=generation)
        command = self.fresh("cmd", sent["command_id"])
        result, reads = self.terminal("commands", command)
        elapsed = time.perf_counter_ns() - started
        if row is not None:
            row.update(ns=elapsed, ms=elapsed / 1e6, status_reads=reads)
        # Fetch and check output after stopping the completion clock.
        output = self.call("GET", f"commands/{command}/output?after_seq=0")
        events = output["items"]
        require(events and events[-1]["type"] == "exit"
                and [e["seq"] for e in events] == list(range(1, len(events) + 1))
                and output["next_seq"] == result["next_seq"] == len(events) + 1,
                "incomplete event sequence")
        for record in (sent, result, events[-1]):
            require(record["command_id"] == record["id"] == command
                    and (record["sandbox_id"], record["generation"]) == self.warm
                    and not record["run_id"], "command receipt mismatch")
        for record in (result, events[-1]):
            require(record["state"] == "succeeded" and record["exit_code"] == 0
                    and record["outcome"] == "exited" and record["dispatch_state"] == "dispatched"
                    and record["cleanup_status"] == "retained", "command did not succeed")
        require(all(e["type"] == "output" and e["stream"] == "stdout" for e in events[:-1])
                and "".join(e["data"] for e in events[:-1]) == expected, "incorrect output")

    def close(self):
        if self.warm:
            self.retire(self.warm)
        require(self.call("GET", "sandboxes")["items"] == [] and self.retired == self.seen["sb"]
                and not any((self.root / "data/boxes").iterdir()), "incomplete workspace cleanup")


@contextmanager
def controller(binary, root, *, prepared=False, poll_interval=.05):
    root.mkdir(mode=0o700)
    env = dict(HOME=str(root), TMPDIR=str(root), PATH="/usr/bin:/bin")
    options = ["--data", "data", "--master-key", "master"]
    key = subprocess.check_output([binary, "init", *options], cwd=root, env=env, text=True,
                                  stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=30).strip()
    require(key.startswith("abx_"), "bootstrap failed")
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        port = sock.getsockname()[1]
    client = Driver(port, key, root)
    if prepared:
        options.append("--local-python-cache")
    started = time.perf_counter_ns()
    process = subprocess.Popen([binary, "serve", *options, "--dev", "--backend", "local",
                                "--listen", f"{HOST}:{port}"], cwd=root, env=env, start_new_session=True,
                               stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    try:
        deadline = time.monotonic() + 15
        while process.poll() is None and time.monotonic() < deadline:
            try:
                health = client.call("GET", "health")
                client.startup_ms = (time.perf_counter_ns() - started) / 1e6
                require(health["project"] == "default" and health["ok"] is True
                        and any(b["name"] == "local" and b["available"] and not b["egress"]
                                for b in health["backends"]), "local backend unavailable")
                break
            except ConnectionRefusedError:
                time.sleep(poll_interval)
        else:
            raise CheckError("startup failed")
        require(client.call("GET", "sandboxes")["items"] == [], "nonempty controller")
        try:
            yield client
        finally:
            client.close()
    finally:
        process.terminate()
        try:
            process.wait(timeout=20)
        except subprocess.TimeoutExpired:
            process.kill()
            process.wait()
            raise CheckError("shutdown timeout") from None
        require(process.returncode == 0, "controller shutdown failed")
        with socket.socket() as probe:
            probe.settimeout(1)
            require(probe.connect_ex((HOST, port)) != 0, "listener remains")


def execute(args, report):
    with tempfile.TemporaryDirectory(prefix="bma-pair-", dir="/var/tmp") as path:
        root = Path(path)
        with ExitStack() as stack:
            clients = {side: stack.enter_context(controller(getattr(args, side), root / side)) for side in SIDES}
            for api in clients.values():
                api.warm = api.create()
                for task in WORK:
                    api.command(task)
            for n, task, side in plan(args.rounds, args.seed):
                api = clients[side]
                row = dict(round=n, mode="create" if task == "create" else "warm", workload=task,
                           client=side, ok=False)
                report["samples"].append(row)
                if task == "create":
                    api.retire(api.create(row))
                else:
                    api.command(task, row)
                row["ok"] = True
        for side, api in clients.items():
            receipts = dict(created=len(api.seen["sb"]), retired=len(api.retired),
                            operations=len(api.seen["op"]), commands=len(api.seen["cmd"]),
                            mutations=len(api.seen["mutation"]))
            size = args.rounds + 1
            require(receipts == dict(created=size, retired=size, operations=2 * size,
                                     commands=3 * size, mutations=5 * size), "unexpected receipt count")
            report["receipts"][side] = receipts
    require(not root.exists(), "controller state remains")
    report["cleanup_verified"] = True
    report["results"], report["pairs"] = summarize(report["samples"], args.rounds, args.seed)


def binary(value):
    path = Path(value).resolve()
    return path / "bin/boxmyagentd" if path.is_dir() else path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for side in SIDES:
        parser.add_argument("--" + side, required=True, type=binary)
    parser.add_argument("--rounds", type=int, default=40)
    parser.add_argument("--seed", type=int, default=753)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if (sys.platform != "linux" or not os.geteuid() or not os.getegid() or args.rounds < 1
            or not all(getattr(args, side).is_file() for side in SIDES) or args.before.samefile(args.after)):
        parser.error("require non-root Linux, two different trusted kits or executables, and positive rounds")
    os.umask(0o077)
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    report = dict(seed=args.seed, rounds=args.rounds, samples=[], results=[], pairs=[], receipts={},
                  cleanup_verified=False, kernel=platform.release(), arch=platform.machine(),
                  python=platform.python_version(),
                  sha256={side: hashlib.sha256(getattr(args, side).read_bytes()).hexdigest() for side in SIDES},
                  method="Python stdlib loopback HTTP, new connection per request. One controller per build.",
                  creation="POST through successful operation GET. Workspace checks and deletion outside timer.",
                  warm="POST through terminal command GET with 200 ms wait header. Output checks outside timer.",
                  warmup="Per side: one retained workspace and one untimed execution per workload.",
                  stats="Balanced order per task, shuffled tasks each round. Linear p50/p95 and paired deltas.")
    with args.output.open("x") as stream:
        try:
            execute(args, report)
        except (Exception, KeyboardInterrupt) as exc:
            report["aborted"] = str(exc) if isinstance(exc, CheckError) else type(exc).__name__
        finally:
            json.dump(report, stream, indent=2)
            stream.write("\n")
    if report.get("aborted") or not report["cleanup_verified"]:
        raise SystemExit("Trial incomplete. Inspect the sanitized report.")


if __name__ == "__main__":
    main()
