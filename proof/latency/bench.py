"""Compare same-host CLI wall times on disposable Linux. Trusted commands only.

Use two unpacked Linux kits, a prepared sandbox-runtime directory and a local
Podman image. See --help. No provider credentials, model calls or image pulls.
"""
import argparse
from contextlib import ExitStack, redirect_stdout
import hashlib
import io
import json
import os
from pathlib import Path
import platform
import random
import re
import runpy
import secrets
import subprocess
import sys
import tempfile
import time


TEST = """import unittest
def total(prices, shipping):
    return sum(prices) + shipping
class Cart(unittest.TestCase):
    def test_free(self):
        self.assertEqual(total([5, 7], 0), 12)
    def test_paid(self):
        self.assertEqual(total([5, 7], 3), 15)
    def test_empty(self):
        self.assertEqual(total([], 0), 0)
result = unittest.TestResult()
unittest.defaultTestLoader.loadTestsFromTestCase(Cart).run(result)
if result.testsRun != 3 or not result.wasSuccessful() or result.skipped:
    raise SystemExit(1)
print("3 passed")
"""
PYTHON = ["python3", "-I", "-B", "-c"]
WORK = {
    "true": (["true"], b""),
    "python-pass": (["python3", "-c", "pass"], b""),
    "python": (PYTHON + ["print(6*7)"], b"42\n"),
    "unittest": (PYTHON + [TEST], b"3 passed\n"),
}
BOXES = ("before", "after")
CLIENTS = {"new": (*BOXES, "podman", "srt"), "warm": (*BOXES, "podman"), "cart": BOXES}


class ProofError(RuntimeError):
    """The message is an explicit, publishable error code."""


def require(condition, message):
    if not condition:
        raise ProofError(message)


def plan(rounds, seed, cart=False):
    rng = random.Random(seed)
    for mode in ("new", "warm", "cart") if cart else ("new", "warm"):
        for n in range(1, rounds + 1):
            tasks = ["collect"] if mode == "cart" else list(WORK)
            rng.shuffle(tasks)
            for task in tasks:
                clients = list(CLIENTS[mode])
                rng.shuffle(clients)
                for client in clients:
                    yield mode, task, client, n


def percentile(values, q):
    if not values:
        return None
    x = sorted(values)
    pos = (len(x) - 1) * q
    i = int(pos)
    return round(x[i] + (x[min(i + 1, len(x)-1)] - x[i]) * (pos-i), 6)


def summarize(samples, expected):
    groups = {}
    require([(s["mode"], s["workload"], s["client"], s["round"]) for s in samples]
            == expected, "missing, duplicate or out-of-order sample")
    for s in samples:
        key = (s["mode"], s["workload"], s["client"])
        groups.setdefault(key, []).append(s)
    rows = []
    for (mode, workload, client), group in sorted(groups.items()):
        ok = [s["ms"] for s in group if s["ok"]]
        rows.append(dict(mode=mode, workload=workload, client=client, attempts=len(group),
                         failures=len(group)-len(ok), durations_ms=[s["ms"] for s in group],
                         p50_ms=percentile(ok, .5), p95_ms=percentile(ok, .95)))
    return rows


def kit(root):
    # try-demo imports its sibling local.py. Keep each kit's module independent.
    old_path, old_local = sys.path[:], sys.modules.pop("local", None)
    try:
        module = runpy.run_path(str(root / "scripts/try-demo.py"))
        require(Path(module["local"].__file__).resolve() == root / "scripts/local.py",
                "incorrect kit helper")
        return module
    finally:
        sys.path[:] = old_path
        sys.modules.pop("local", None)
        if old_local is not None:
            sys.modules["local"] = old_local


def run(argv, cwd, env):
    return subprocess.run(argv, cwd=cwd, env=env, stdin=subprocess.DEVNULL,
                          capture_output=True, timeout=60)


def checked(reply):
    require(reply.returncode == 0, "setup or verification CLI failed")
    return reply.stdout


class Box:
    def __init__(self, root, module, tmp, url, key):
        self.module, self.tmp = module, tmp
        self.exe = root / "bin/boxmyagent"
        self.cwd = tmp / "source"
        self.cwd.mkdir()
        self.env = dict(module["private_env"](tmp), BOXMYAGENT_URL=url, BOXMYAGENT_API_KEY=key)
        self.commands, self.runs = set(), set()
        self.warm = None
        require(self.cli("list")["items"] == [], "expected fresh controller")

    def cli(self, *args):
        return json.loads(checked(run([self.exe, "--json", *args], self.cwd, self.env)))

    def start(self):
        self.warm = self.cli("create", "--disk-mb", "128", "--name", "bench")["id"]
        require(self.warm, "missing workspace")

    def close(self):
        if self.warm:
            self.cli("rm", self.warm)
        require(self.cli("list")["items"] == [], "sandbox left behind")

    def invoke(self, mode, argv):
        args = (["run", "--no-sync", "--disk-mb", "128"] if mode == "new"
                else ["exec", self.warm])
        return [self.exe, *args, "--", *argv], self.cwd, self.env

    def verify(self, mode, stderr):
        match = re.findall(rb"(?m)^(cmd_[a-zA-Z0-9_-]+) +boxmyagent logs \1 --follow$", stderr)
        require(len(match) == 1, "missing or duplicate command receipt")
        command = match[0].decode()
        item = self.cli("status", command)
        require(command not in self.commands and item.get("command_id") == command
                and item.get("state") == "succeeded" and item.get("outcome") == "exited"
                and item.get("exit_code") == 0 and item.get("dispatch_state") == "dispatched",
                "invalid command status")
        if mode == "new":
            rid = item.get("run_id")
            require(rid and rid not in self.runs and item.get("cleanup_status") == "removed",
                    "missing run or removal receipt")
            self.runs.add(rid)
        else:
            require(self.warm and item.get("sandbox_id") == self.warm, "wrong warm workspace")
        self.commands.add(command)

    def cart(self):
        # Source copy and temporary-directory removal are outside this interval.
        with tempfile.TemporaryDirectory(dir=self.tmp) as d, redirect_stdout(io.StringIO()):
            tmp = Path(d)
            cart = self.module["copy_cart"](tmp)
            start = time.perf_counter_ns()
            first = self.module["check_run"](tmp, self.env, 1)
            self.module["fix_shipping"](cart)
            second = self.module["check_run"](tmp, self.env, 0)
            elapsed = time.perf_counter_ns() - start
            require(first != second and not {first, second} & self.runs, "duplicate cart receipt")
            self.runs.update((first, second))
            return elapsed


class Podman:
    def __init__(self, image, tmp):
        self.cwd = tmp
        self.env = {k: os.environ[k] for k in (
            "HOME", "USER", "LOGNAME", "PATH", "XDG_RUNTIME_DIR", "XDG_CONFIG_HOME",
            "XDG_DATA_HOME", "DBUS_SESSION_BUS_ADDRESS", "TMPDIR") if k in os.environ}
        self.label = "boxmyagent.bench=" + secrets.token_hex(16)
        self.image = image
        info = json.loads(self.cli("image", "inspect", image))[0]
        self.image_id = info.get("Id") or info.get("ID")
        require(self.image_id and re.fullmatch("(sha256:)?[a-f0-9]{64}", self.image_id),
                "image is not available locally")
        self.base = ["podman", "run", "--pull=never", "--rm", "--network", "none",
                     "--label", self.label]

    def cli(self, *args):
        return checked(run(["podman", *args], self.cwd, self.env)).decode()

    def start(self):
        self.warm = self.cli(*self.base[1:], "--detach", self.image, "tail", "-f", "/dev/null").strip()
        require(re.fullmatch("[a-f0-9]{64}", self.warm), "invalid Podman ID")

    def owned(self):
        return self.cli("ps", "-aq", "--no-trunc", "--filter", "label="+self.label).split()

    def close(self):
        ids = self.owned()
        require(all(re.fullmatch("[a-f0-9]{64}", i) for i in ids), "invalid Podman listing")
        if ids:
            self.cli("rm", "--force", "--ignore", *ids)
        require(not self.owned(), "Podman containers left behind")

    def invoke(self, mode, argv):
        prefix = [*self.base, self.image] if mode == "new" else ["podman", "exec", self.warm]
        return [*prefix, *argv], self.cwd, self.env


def sample(step, clients, srt):
    mode, task, name, n = step
    row = dict(mode=mode, workload=task, client=name, round=n, ok=False)
    start = time.perf_counter_ns()
    try:
        if mode == "cart":
            elapsed = clients[name].cart()
            row["ms"] = elapsed/1e6
        else:
            argv, expected = WORK[task]
            call = (([srt/"run-srt", *argv], srt/"work", {"PATH": "/usr/bin:/bin"})
                    if name == "srt" else clients[name].invoke(mode, argv))
            start = time.perf_counter_ns()
            reply = run(*call)
            row["ms"] = (time.perf_counter_ns()-start)/1e6
            row["exit"] = reply.returncode
            require(reply.returncode == 0, "guest failed")
            require(reply.stdout == expected, "incorrect stdout")
            if name in BOXES:
                clients[name].verify(mode, reply.stderr)
        row["ok"] = True
    except (RuntimeError, OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as exc:
        row.setdefault("ms", (time.perf_counter_ns()-start)/1e6)
        # Never publish argv, credentials, sandbox IDs or controller output.
        row["error"] = str(exc) if isinstance(exc, ProofError) else type(exc).__name__
    return row


def execute(args, report):
    expected = list(plan(args.rounds, args.seed, args.cart))
    with tempfile.TemporaryDirectory(prefix="bma-bench-") as d:
        root = Path(d).resolve()
        clients = {}
        def active():
            with ExitStack() as cleanup:
                clients["podman"] = pod = Podman(args.image, root)
                report["image_id"] = pod.image_id
                for c in clients.values():
                    cleanup.callback(c.close)
                warm = False
                for step in expected:
                    if step[0] == "warm" and not warm:
                        require(not pod.owned(), "one-shot Podman cleanup incomplete")
                        for c in clients.values():
                            c.start()
                        warm = True
                    report["samples"].append(sample(step, clients, args.srt))
                report["receipts"] = {
                    name: dict(commands=len(clients[name].commands), removed_runs=len(clients[name].runs))
                    for name in BOXES}
        def launch(index):
            if index == len(BOXES):
                return active()
            name = BOXES[index]
            directory = root/name
            directory.mkdir()
            kit_dir = getattr(args, name)
            module = kit(kit_dir)
            def ready(url, key):
                clients[name] = Box(kit_dir, module, directory, url, key)
                launch(index+1)
            module["linux"](directory, ready)
        launch(0)
    report["cleanup_verified"] = True
    report["results"] = summarize(report["samples"], expected)
    for name in BOXES:
        successful = [s for s in report["samples"] if s["client"] == name and s["ok"]]
        require(report["receipts"][name] == dict(
            commands=sum(s["mode"] != "cart" for s in successful),
            removed_runs=sum({"new": 1, "warm": 0, "cart": 2}[s["mode"]] for s in successful)),
            "receipt count mismatch")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    for name in ("before", "after", "srt", "output"):
        parser.add_argument("--"+name, required=True, type=lambda p: Path(p).resolve())
    parser.add_argument("--image", required=True)
    parser.add_argument("--rounds", type=int, default=30)
    parser.add_argument("--seed", type=int, default=45)
    parser.add_argument("--cart", action="store_true", help="also run the shipped two-pass cart and validate both XML reports")
    args = parser.parse_args()
    if (sys.platform != "linux" or not os.geteuid() or not os.getegid() or args.rounds < 1
            or args.before == args.after or not args.image or args.image.startswith("-")):
        parser.error("use non-root Linux, two separate trusted kits, a local image and positive rounds")
    if not all((args.srt/name).exists() for name in ("run-srt", "settings.json", "work")):
        parser.error("--srt must contain run-srt, settings.json and work/")
    os.umask(0o077)
    report = dict(rounds=args.rounds, seed=args.seed, cart=args.cart, image=args.image,
                  kernel=platform.release(), arch=platform.machine(), python=platform.python_version(),
                  samples=[], results=[], cleanup_verified=False,
                  timing="CLI launch through return with output and automatic cleanup. Status checks outside timer.",
                  warm="Existing workspace and running Podman container. Controllers already running in both modes.",
                  stats="All attempts retained. Linear p50/p95 over successful durations only.",
                  cart_timing="Two shipped runs, edit, XML retrieval and verification. Excludes checkout copy.")
    with args.output.open("x") as out:
        try:
            report["sha256"] = {name: {exe: hashlib.sha256((getattr(args, name)/"bin"/exe).read_bytes()).hexdigest()
                                      for exe in ("boxmyagent", "boxmyagentd")} for name in BOXES}
            execute(args, report)
        except Exception as exc:
            report["aborted"] = str(exc) if isinstance(exc, ProofError) else type(exc).__name__
        finally:
            json.dump(report, out, indent=2)
            out.write("\n")
    if report.get("aborted") or not report["cleanup_verified"] or any(not s["ok"] for s in report["samples"]):
        raise SystemExit("Benchmark failed. Inspect the JSON report.")


if __name__ == "__main__":
    sys.dont_write_bytecode = True
    main()
