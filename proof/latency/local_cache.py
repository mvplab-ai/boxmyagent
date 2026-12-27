"""Check prepared Python bytecode in a verified, unpacked Linux release kit."""
import argparse
import hashlib
import os
from pathlib import Path
import signal
import socket
import subprocess
import sys
import tempfile

sys.path.insert(0, str(Path(__file__).resolve().parent))
from bench import ProofError, kit, require


# __spec__.cached predicts a filename even when Python compiles the source.
# Observe the actual import before opening the file ourselves to check its flags.
IMPORT_CHECK = """
import sys
opened, compiled = set(), set()
def observe(event, args):
    if event == "open":
        opened.add(args[0])
    elif event == "compile":
        compiled.add(args[1])
sys.addaudithook(observe)
import unittest
cached = unittest.__spec__.cached
if not (cached.startswith(sys.pycache_prefix + "/") and cached in opened
        and unittest.__file__ not in compiled):
    raise SystemExit("expected prepared bytecode")
with open(cached, "rb") as f:
    if int.from_bytes(f.read(8)[4:], "little") != 3:
        raise SystemExit("expected a checked source hash")
"""

CART = IMPORT_CHECK + """
import errno, os, runpy
root = sys.pycache_prefix
if not os.statvfs(root).f_flag & os.ST_RDONLY:
    raise SystemExit("expected a read-only mount")
try:
    open(root + "/write-test", "xb").close()
except OSError as e:
    if e.errno != errno.EROFS:
        raise
else:
    raise SystemExit("cache was writable")
runpy.run_path("run_tests.py", run_name="__main__")
"""


def receipt(result, expected):
    require(result["run_id"] and result["sandbox_id"] and result["outcome"] == "exited"
            and result["state"] == ("failed" if expected else "succeeded")
            and result["exit_code"] == expected and result["artifact_status"] == "saved"
            and result["cleanup_status"] == "removed", "invalid cart or cleanup receipt")
    return result["run_id"], result["sandbox_id"]


def repair(module, tmp, env):
    cart = module["copy_cart"](tmp)
    cli, report = module["cli"], module["REPORT"]
    runs, boxes = set(), set()
    for expected in (1, 0):
        if not expected:
            module["fix_shipping"](cart)
        result = cli(cart, env, "run", "--disk-mb", "128", "--network", "none", "--collect", report,
                     "--", "python3", "-B", "-X", "pycache_prefix=/tools/pycache", "-c", CART,
                     expected=expected)
        run, box = receipt(result, expected)
        require(run not in runs and box not in boxes, "reused run or workspace")
        runs.add(run)
        boxes.add(box)
        output = tmp / f"reports-{expected}"
        files = cli(cart, env, "artifacts", run, "--out", str(output))["items"]
        data = (output / report).read_bytes()
        require(len(files) == 1 and files[0]["path"] == report
                and files[0]["hash"] == hashlib.sha256(data).hexdigest(), "invalid report hash")
        module["verify_report"](data, expected)
        require(cli(cart, env, "list")["items"] == [] and not any((tmp / "data/boxes").iterdir()),
                "workspace left behind")


def rejected(reply):
    require(reply.returncode == 1 and b"--local-python-cache" in reply.stderr,
            "missing explicit cache flag rejection")


def check(root, tmp):
    module = kit(root)
    daemon = root / "bin/boxmyagentd"
    flags = ["--data", "data", "--master-key", "master"]
    env = module["private_env"](tmp)
    options = dict(env=env, cwd=tmp, stdin=subprocess.DEVNULL)
    cache = "--local-python-cache"
    rejected(subprocess.run([daemon, "init", *flags, cache], **options, capture_output=True, timeout=15))
    token = subprocess.check_output([daemon, "init", *flags], **options, stderr=subprocess.DEVNULL,
                                    text=True, timeout=20).strip()
    serve = [daemon, "serve", *flags, cache, "--dev", "--backend"]
    rejected(subprocess.run([*serve, "docker", "--listen", "127.0.0.1:0"], **options,
                            capture_output=True, timeout=15))
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    data = tmp / "data"
    with subprocess.Popen([*serve, "local", "--listen", f"127.0.0.1:{port}"], **options,
                          stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL) as proc:
        try:
            url = module["local"].wait_ready(proc, port, token)
            require(len(list(data.glob("boxmyagent-stdlib-*"))) == 1, "missing prepared directory")
            repair(module, tmp, dict(env, BOXMYAGENT_URL=url, BOXMYAGENT_API_KEY=token))
        finally:
            proc.terminate()
            try:
                proc.wait(timeout=20)
            except subprocess.TimeoutExpired:
                proc.kill()
                raise
    require(proc.returncode == 0 and not any(data.glob("boxmyagent-stdlib-*")), "cache cleanup failed")


def main():
    args = argparse.ArgumentParser(description=__doc__)
    args.add_argument("kit", type=Path)
    root = args.parse_args().kit.resolve()
    if sys.platform != "linux" or not os.geteuid() or not os.getegid():
        args.error("run as a non-root user on Linux")
    os.umask(0o077)
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    try:
        with tempfile.TemporaryDirectory(prefix="boxmyagent-cache-") as d:
            check(root, Path(d).resolve())
    except ProofError as exc:
        raise SystemExit(f"FAIL {exc}") from None
    except (Exception, KeyboardInterrupt) as exc:
        # Never print arbitrary CLI output, command arguments or project credentials.
        raise SystemExit(f"FAIL local cache proof ({type(exc).__name__})") from None
    print("PASS cache flag rejection, read-only bytecode, two verified cart reports and cleanup")


if __name__ == "__main__":
    main()
