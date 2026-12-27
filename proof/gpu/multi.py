"""Exercise two real cards via an already qualified, empty loopback project."""
import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
import json
import os
from pathlib import Path
import re
import secrets
import sys

sys.path.insert(0, str(Path(__file__).resolve().parent))
from service import APIError, Client, Operation, ROOT, Refused, capabilities, check

# Each guest sees its own device identifiers only. An ephemeral salt binds
# opaque observations from the same run without logging any host identifier.
PROBE = '__name__ = "multi_witness"\n' + (ROOT / "internal/gpu/cuda.py").read_text() + """
import hashlib, json, time
count, salt, hold = int(sys.argv[1]), sys.argv[2], int(sys.argv[3])
cards = []
if count:
    driver = ct.CDLL("libcuda.so.1")
    require(driver.cuInit(0) == 0)
    n = ct.c_int()
    require(driver.cuDeviceGetCount(ct.byref(n)) == 0 and n.value == count)
    for index in range(count):
        dev = ct.c_int()
        require(driver.cuDeviceGet(ct.byref(dev), index) == 0)
        identity = (ct.c_ubyte * 16)()
        require(driver.cuDeviceGetUuid(ct.byref(identity), dev) == 0)
        cards.append("GPU-" + str(uuid.UUID(bytes=bytes(identity))))
require(len(set(cards)) == count)
qualify(cards)
start = time.time_ns()
end = time.monotonic() + hold
rounds = 1
while time.monotonic() < end:
    time.sleep(.2)
    qualify(cards)
    rounds += 1
stop = time.time_ns()
tags = [hashlib.sha256((salt + card).encode()).hexdigest() for card in cards]
print(json.dumps([start, stop, rounds, tags]))
"""


def run_probe(client, target, count, salt, hold=0):
    cmd = client.exec(target, ["/usr/bin/python3", "-I", "-S", "-c", PROBE,
                               str(count), salt, str(hold)], wait=False, generation=1)
    result = cmd.wait(90)
    events = cmd.output()["items"]
    check(result.state == "succeeded" and result.exit_code == 0 and result.sandbox_id == target
          and result.generation == 1 and events and events[-1]["type"] == "exit"
          and not any(e["type"] == "gap" or e.get("stream") == "stderr" for e in events),
          "GPU workload failed, lost events or changed ownership")
    start, stop, rounds, tags = json.loads("".join(e["data"] for e in events if e["type"] == "output"))
    check(all(type(x) is int for x in (start, stop, rounds)) and start > 0
          and stop - start >= hold * 1_000_000_000 and rounds >= (2 if hold else 1)
          and isinstance(tags, list) and len(tags) == len(set(tags)) == count
          and all(re.fullmatch("[0-9a-f]{64}", tag) for tag in tags),
          "Incomplete CUDA or device isolation receipt")
    return start, stop, set(tags)


def retire(client, target, name):
    box = client.sandbox(target)
    check(box.id == target and box.name == name and box.generation == 1, "Ownership changed")
    if box.state != "destroyed":
        receipt = client.request("DELETE", "/sandboxes/" + target, generation=1)
        check(Operation(client, receipt.operation_id).wait(90).state == "succeeded"
              and client.sandbox(target).state == "destroyed", "GPU release unconfirmed")


def allocate(client, cleanup, count):
    name = "gpu-pair-" + secrets.token_hex(10)
    print("Requesting", count, "GPUs in", name, flush=True)
    body = dict(name=name, backend="gvisor", memory_mb=2048, policy=dict(network="none", lifetime=600))
    if count:
        body["gpu_count"] = count
    receipt = client.request("POST", "/sandboxes", body)
    target = receipt.id
    check(re.fullmatch("sb_[a-f0-9]{32}", target), "Invalid sandbox ID")
    cleanup.callback(retire, client, target, name)
    op = Operation(client, receipt.operation_id).wait(90)
    check(op.state == "succeeded" and op.sandbox_id == target, "Allocation failed")
    box = client.sandbox(target)
    check(box.id == target and box.name == name and box.generation == 1
          and box.state == "running" and box.network == "none" and box.backend == "gvisor"
          and box.isolation == "runsc" and box.gpu_count == count, "Wrong sandbox configuration")
    return target


def expect_full(client, cleanup, error):
    before = sorted(row.id for row in client.request("GET", "/sandboxes")["items"])
    try:
        allocate(client, cleanup, 1)
    except APIError as exc:
        check(exc.code == error, "Unexpected capacity denial")
    else:
        raise Refused("More cards were allocated than the qualified inventory")
    check(before == sorted(row.id for row in client.request("GET", "/sandboxes")["items"]),
          "Rejected allocation changed live reservations")


def exercise(project):
    url = os.environ["BOXMYAGENT_URL"].rstrip("/")
    check(re.fullmatch(r"https?://(127\.0\.0\.1|\[::1\]):[0-9]{1,5}", url),
          "Use an explicit loopback endpoint")
    client = Client(url)
    restricted = Client(url, os.environ["BOXMYAGENT_NO_GPU_KEY"])
    health = client.request("GET", "/health")
    other = restricted.request("GET", "/health")
    backend, opaque = capabilities(health, project), capabilities(other, project)
    check(backend["gpu"] is True and backend["gpu_count"] == 2
          and ("admin" in (health.get("scopes") or []) or health.get("role") == "owner")
          and health["principal_id"] != other["principal_id"]
          and health.get("organization") == other.get("organization")
          and ({"read", "exec"} <= set(other.get("scopes") or []) or other.get("role") == "runner")
          and opaque["gpu"] is False and opaque["gpu_count"] == 0,
          "Require two qualified GPUs and a separate non-GPU execution key")
    check(not client.request("GET", "/sandboxes")["items"], "Project must be empty")
    salt = secrets.token_hex(24)
    capacity = "no_compatible_worker" if health.get("organization") else "gpu_capacity"
    with ExitStack() as cleanup, ExitStack() as first:
        a = allocate(client, first, 1)
        b = allocate(client, cleanup, 1)
        check(a != b, "Duplicate GPU reservation")
        expect_full(client, cleanup, capacity)
        # Admitting the same request without a card distinguishes GPU exhaustion
        # from exhausted CPU, RAM or storage. Check the actual device namespace.
        with ExitStack() as cpu_cleanup:
            cpu = allocate(client, cpu_cleanup, 0)
            run_probe(client, cpu, 0, salt)
        print("PASS third GPU refused and CPU-only sandbox saw no NVIDIA nodes", flush=True)
        with ThreadPoolExecutor(max_workers=2) as pool:
            left, right = [pool.submit(run_probe, client, box, 1, salt, 14) for box in (a, b)]
            x, y = left.result(), right.result()
        overlap = min(x[1], y[1]) - max(x[0], y[0])
        check(x[2].isdisjoint(y[2]) and overlap >= 1_000_000_000,
              "CUDA work did not overlap on distinct devices")
        print(f"PASS exclusive concurrent CUDA workloads, {overlap / 1e9:.3f}s overlap", flush=True)
        first.close()
        replacement = allocate(client, cleanup, 1)
        check(replacement not in (a, b) and run_probe(client, replacement, 1, salt)[2] == x[2],
              "Only the released device may be reassigned")
        check(run_probe(client, b, 1, salt)[2] == y[2], "Existing device assignment changed")
        print("PASS exact card reuse and stable sibling assignment", flush=True)
    with ExitStack() as cleanup:
        pair = allocate(client, cleanup, 2)
        expect_full(client, cleanup, capacity)
        check(restricted.sandbox(pair).id == pair, "Restricted key cannot read the sandbox")
        try:
            restricted.exec(pair, ["true"], generation=1, wait=False)
        except APIError as exc:
            check(exc.code == "forbidden", "Unexpected execution denial")
        else:
            raise Refused("Non-GPU key could use both cards")
        check(run_probe(client, pair, 2, salt)[2] == x[2] | y[2],
              "Two-card job did not compute on the original pair")
    check(not client.request("GET", "/sandboxes")["items"], "Incomplete sandbox cleanup")
    print("PASS both cards in one job, 128 CUDA values per card, non-GPU denial and cleanup", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--disposable-project", required=True)
    try:
        exercise(parser.parse_args().disposable_project)
    except Refused as exc:
        sys.exit(str(exc))
    except APIError as exc:
        code = exc.code if re.fullmatch("[a-z_]{1,48}", exc.code) else "unexpected"
        sys.exit(f"GPU pair check stopped ({code}). Inspect the printed disposable names.")
    except Exception:
        sys.exit("GPU pair check failed. Inspect the printed disposable names and private controller.")
