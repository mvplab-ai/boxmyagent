"""Opt-in concurrent workspace acceptance for one empty, disposable loopback project."""

import argparse
import hashlib
import json
import math
import os
import secrets
import sys
import time
from concurrent.futures import ThreadPoolExecutor, wait
from pathlib import Path
from urllib.parse import urlsplit

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "sdk/python"))
from boxmyagent import APIError, Client, Operation, _id

# Measure real guest lifetimes. Successful admission or queue depth alone
# cannot establish simultaneous execution. Every invocation must leave a
# new durable receipt in exactly one independent workspace.
WORKLOAD = r"""
import hashlib, json, os, sys, time
token, index, delay = sys.argv[1:]
index = int(index)
if os.geteuid() == 0 or os.getenv("BOXMYAGENT_API_KEY"):
    raise RuntimeError("unexpected identity or credentials")
start = time.time_ns()
with open("receipts.jsonl", "x+" if index == 0 else "r+") as f:
    records = [json.loads(line) for line in f]
    if len(records) != index or any(r[0] != token or r[1] != i for i, r in enumerate(records)):
        raise RuntimeError("duplicate or foreign work")
    if index == 0:
        print(token, flush=True)
        time.sleep(int(delay))
    result = hashlib.sha256((token + ":" + str(index)).encode()).hexdigest()
    f.write(json.dumps([token, index, result, start, time.time_ns()]) + "\n")
    f.flush()
    os.fsync(f.fileno())
"""


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def percentiles(samples):
    ordered = sorted(samples)
    return {
        "samples": len(ordered),
        **{f"p{p}_ms": round(ordered[math.ceil(len(ordered) * p / 100) - 1] * 1000, 2) for p in (50, 95, 99)},
    }


def verify_receipts(raw, token, count, delay):
    rows = [json.loads(line) for line in raw.splitlines()]
    require(len(rows) == count, "missing or duplicate receipt")
    previous = 0
    for i, row in enumerate(rows):
        expected = hashlib.sha256(f"{token}:{i}".encode()).hexdigest()
        require(row[:3] == [token, i, expected], "foreign workspace or incorrect result")
        start, end = row[3:]
        require(
            type(start) is int and type(end) is int and previous <= start < end,
            "invalid or overlapping same-workspace interval",
        )
        previous = end
    start, end = rows[0][3:]
    require(end - start >= delay * 10**9, "first wave ended early")
    return start, end


def overlap(intervals):
    shared = min(end for _, end in intervals) - max(start for start, _ in intervals)
    require(shared >= 100_000_000, "guests did not overlap for 100 ms")
    return round(shared / 1e6, 3)


class Slot:
    def __init__(self, api, args, label, number):
        self.api, self.args = api, args
        self.name = f"{label}-{number}"
        self.token = secrets.token_hex(20)
        self.box = self.command = None
        self.latencies = []

    def create(self):
        start = time.monotonic()
        reply = self.api.request(
            "POST",
            "/sandboxes",
            {
                "name": self.name,
                "cpu": 1,
                "memory_mb": self.args.memory_mb,
                "disk_mb": self.args.disk_mb,
                "policy": {"network": "none", "lifetime": 1200},
            },
            request_key=self.name,
        )
        self.box = _id(reply.id)
        require(reply.generation == 1, "unexpected initial generation")
        op = Operation(self.api, reply.operation_id).wait(90)
        require(op.state == "succeeded" and op.sandbox_id == self.box, "workspace creation failed")
        box = self.api.request("GET", "/sandboxes/" + self.box, generation=1)
        require(
            box.id == self.box
            and box.name == self.name
            and box.generation == 1
            and box.network == "none"
            and not box.gpu_count
            and box.state == "running",
            "workspace identity or isolation mismatch",
        )
        self.policy = box.policy_version
        self.backend = box.backend
        self.create_latency = time.monotonic() - start

    def submit(self):
        index = len(self.latencies)
        self.args_for_job = [
            "python3",
            "-I",
            "-B",
            "-S",
            "-c",
            WORKLOAD,
            self.token,
            str(index),
            str(self.args.hold_seconds),
        ]
        self.opts = {
            "generation": 1,
            "wait": False,
            "timeout": 60,
            "policy_version": self.policy,
            "request_key": f"{self.name}-command-{index}",
        }
        self.start = time.monotonic()
        self.command = self.api.exec(self.box, self.args_for_job, **self.opts)

    def ready(self):
        if self.command is None:
            raise RuntimeError("no submitted command")
        while time.monotonic() - self.start < 60:
            page = self.command.output()
            text = "".join(v.data for v in page["items"] if v.type == "output" and v.stream == "stdout")
            if text == self.token + "\n":
                return
            require(all(v.type == "output" for v in page["items"]), "missing or invalid readiness marker")
            time.sleep(0.2)
        raise TimeoutError("guest readiness expired")

    def live(self):
        if self.command is None:
            raise RuntimeError("no submitted command")
        status = self.command.status()
        require(
            status.state == "running" and status.sandbox_id == self.box and status.generation == 1,
            "one or more guests stopped before the concurrency check",
        )

    def finish(self):
        if self.command is None:
            raise RuntimeError("no submitted command")
        result = self.command.wait(105)
        require(
            result.id == self.command.id
            and result.sandbox_id == self.box
            and result.generation == 1
            and result.state == "succeeded"
            and result.outcome == "exited"
            and result.exit_code == 0,
            f"unconfirmed command {self.command.id} in {self.box}",
        )
        self.latencies.append(time.monotonic() - self.start)
        self.command = None
        if len(self.latencies) == 1:
            duplicate = self.api.exec(self.box, self.args_for_job, **self.opts)
            require(duplicate.id == result.id, "duplicate request created a second command")

    def verify(self):
        data = self.api.request(
            "GET", f"/sandboxes/{self.box}/files?path=receipts.jsonl", binary=True, generation=1
        )
        return verify_receipts(data, self.token, len(self.latencies), self.args.hold_seconds)

    def close(self):
        if self.box is None:
            return
        if self.command:
            self.command.signal()
            self.command.wait(90)
        start = time.monotonic()
        reply = self.api.request(
            "DELETE", "/sandboxes/" + self.box, generation=1, request_key=self.name + "-delete"
        )
        op = Operation(self.api, reply.operation_id).wait(90)
        require(op.state == "succeeded" and op.sandbox_id == self.box, "workspace cleanup unconfirmed")
        self.cleanup_latency = time.monotonic() - start


def verify(api, args):
    health = api.request("GET", "/health")
    require(health.ok and health.project == args.project, "wrong project or unavailable controller")
    require(not api.request("GET", "/sandboxes")["items"], "use an empty disposable project")
    label = "load-" + secrets.token_hex(8)
    print("Trial", label, flush=True)
    slots = [Slot(api, args, label, i) for i in range(args.sandboxes)]
    extra = Slot(api, args, label, args.sandboxes)
    with ThreadPoolExecutor(max_workers=args.sandboxes) as pool:

        def batch(action, slots):
            # Await all side effects before propagating the first error so
            # cleanup cannot race a slower allocation or submission.
            jobs = [pool.submit(action, slot) for slot in slots]
            wait(jobs)
            return [job.result() for job in jobs]

        try:
            batch(Slot.create, slots)
            require(len({s.box for s in slots}) == len(slots), "sandbox collision")
            try:
                extra.create()
            except APIError as exc:
                require(
                    extra.box is None and exc.code in ("capacity", "project_limit"),
                    f"unexpected saturation result {exc.code}",
                )
                denial = exc.code
            else:
                raise RuntimeError("extra sandbox admitted, configure an explicit project or host limit")
            print("PASS allocated", len(slots), "offline sandboxes and denied one overflow", flush=True)
            remaining = args.commands
            while remaining:
                wave = slots[:remaining]
                batch(Slot.submit, wave)
                if remaining == args.commands:
                    batch(Slot.ready, wave)
                    batch(Slot.live, wave)
                    print("PASS all guest readiness markers followed by live command checks", flush=True)
                batch(Slot.finish, wave)
                remaining -= len(wave)
                print("Completed", args.commands - remaining, "commands", flush=True)
            shared = overlap(batch(Slot.verify, slots))
        finally:
            # All queued calls must finish, including failures, before the
            # same pool is used to retire their exact generations.
            errors = []
            tasks = [(s, pool.submit(s.close)) for s in slots + [extra]]
            for slot, task in tasks:
                if cleanup_error := task.exception():
                    errors.append((slot.name, slot.box, type(cleanup_error).__name__))
            left = api.request("GET", "/sandboxes")["items"]
            require(not errors and not left, f"inspect trial {label} for unresolved cleanup {errors}")
            print("PASS trial removed, no active workspaces", flush=True)
    return {
        "sandboxes": len(slots),
        "commands": sum(len(s.latencies) for s in slots),
        "duplicate_requests": len(slots),
        "overlap_ms": shared,
        "denial": denial,
        "active_after": 0,
        "backends": sorted({s.backend for s in slots}),
        "create": percentiles([s.create_latency for s in slots]),
        "held_commands": percentiles([s.latencies[0] for s in slots]),
        "commands_after_hold": percentiles([t for s in slots for t in s.latencies[1:]]),
        "delete": percentiles([s.cleanup_latency for s in slots]),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", required=True)
    parser.add_argument("--sandboxes", type=int, required=True)
    parser.add_argument("--commands", type=int, required=True)
    parser.add_argument("--hold-seconds", type=int, default=8)
    parser.add_argument("--memory-mb", type=int, default=64)
    parser.add_argument("--disk-mb", type=int, default=64)
    args = parser.parse_args()
    if not (
        2 <= args.sandboxes <= 256
        and args.sandboxes < args.commands <= 10000
        and 2 <= args.hold_seconds <= 45
        and 64 <= args.memory_mb <= 4096
        and 64 <= args.disk_mb <= 16384
    ):
        parser.error("check workload size, hold interval and resource limits")
    if urlsplit(os.environ["BOXMYAGENT_URL"]).hostname not in ("127.0.0.1", "::1"):
        parser.error("only use an explicit loopback URL to a disposable test controller")
    print("PASS", json.dumps(verify(Client(), args), sort_keys=True))


if __name__ == "__main__":
    main()
