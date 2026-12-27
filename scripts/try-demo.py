"""Try the bundled cart in a disposable, offline Linux development sandbox."""
import hashlib
import http.client
import json
import os
from pathlib import Path
import shutil
import signal
import socket
import subprocess
import sys
import tempfile
from xml.etree import ElementTree

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import local

REPORT = "reports/tests.xml"


def copy_cart(tmp):
    source = ROOT / "examples/first-run"
    cart = tmp / "cart"
    (cart / "tests").mkdir(parents=True)
    for name in ("README.md", ".boxmyagentignore", "run_tests.py", "tests/test_total.py"):
        path = source / name
        if path.resolve() != path or not path.is_file():
            raise RuntimeError("Expected the original bundled cart files.")
        shutil.copyfile(path, cart / name)
    return cart


def fix_shipping(cart):
    path = cart / "tests/test_total.py"
    original = path.read_bytes()
    line = b"    return sum(prices)\n"
    if original.count(line) != 1:
        raise RuntimeError("The bundled cart does not contain the expected formula.")
    path.write_bytes(original.replace(line, b"    return sum(prices) + shipping\n"))


def verify_report(data, expected):
    report = ElementTree.fromstring(data)
    if (report.tag != "testsuite" or report.get("name") != "cart" or
            report.get("tests") != "2" or report.get("errors") != "0" or
            report.get("failures") != str(expected)):
        raise RuntimeError("The cart report does not match the test exit code.")
    cases = report.findall("testcase")
    names = ["test_total.CartTests.test_free_shipping", "test_total.CartTests.test_shipping"]
    if [case.get("name") for case in cases] != names or list(cases[0]):
        raise RuntimeError("Expected both cart tests and a passing free shipping test.")
    if expected:
        if (len(cases[1]) != 1 or
                "12 != 15" not in cases[1].findtext("failure", "")):
            raise RuntimeError("Expected the paid shipping test to report 12 != 15.")
    elif list(cases[1]):
        raise RuntimeError("The paid shipping test still failed.")


def cli(cart, env, *args, expected=0):
    command = [ROOT / "bin/boxmyagent", "--json", *args]
    reply = subprocess.run(command, cwd=cart, env=env, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=90)
    if reply.returncode != expected:
        if reply.returncode == 125 and b'"code":"capacity"' in reply.stdout:
            raise RuntimeError("The cart needs 128 MiB plus the 1 GiB recovery reserve. "
                               "Choose a larger temporary filesystem with TMPDIR.")
        raise RuntimeError(f"boxmyagent {args[0]} returned {reply.returncode}, expected {expected}.")
    return json.loads(reply.stdout)


def check_run(tmp, env, expected):
    cart = tmp / "cart"
    # The tiny cart should fit on a small tmpfs. Preserve the controller's recovery reserve.
    result = cli(cart, env, "run", "--disk-mb", "128", "--network", "none", "--collect", REPORT,
                 "--", "python3", "-B", "run_tests.py", expected=expected)
    run_id = result.get("run_id")
    if (not run_id or result.get("state") != ("failed" if expected else "succeeded") or
            result.get("outcome") != "exited" or result.get("exit_code") != expected or
            result.get("artifact_status") != "saved" or result.get("cleanup_status") != "removed"):
        raise RuntimeError("Could not verify the run, report collection and sandbox cleanup.")
    out = tmp / ("before" if expected else "after")
    files = cli(cart, env, "artifacts", run_id, "--out", str(out))["items"]
    data = (out / REPORT).read_bytes()
    if (len(files) != 1 or files[0]["path"] != REPORT or
            files[0]["hash"] != hashlib.sha256(data).hexdigest()):
        raise RuntimeError("The downloaded report did not match the saved file.")
    verify_report(data, expected)
    print(f"  Sandbox removed. Retrieved and verified {REPORT}.", flush=True)
    return run_id


def private_env(tmp):
    return {"HOME": str(tmp), "XDG_CONFIG_HOME": str(tmp / "config"),
            "TMPDIR": str(tmp), "PATH": "/usr/bin:/bin"}


def linux(tmp, on_ready):
    binary = ROOT / "bin/boxmyagentd"
    options = ["--data", "data", "--master-key", "master"]
    env = private_env(tmp)
    token = subprocess.check_output([binary, "init", *options], cwd=tmp, env=env,
                                    stdin=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                                    text=True, timeout=20).strip()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    proc = subprocess.Popen([binary, "serve", *options, "--dev", "--backend", "local",
                             "--listen", f"127.0.0.1:{port}"], cwd=tmp, env=env,
                            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL, start_new_session=True)
    try:
        on_ready(local.wait_ready(proc, port, token), token)
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=15)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait()
            raise
    if proc.returncode != 0:
        raise RuntimeError("The temporary controller stopped unexpectedly.")


def main():
    if sys.argv[1:] or sys.platform not in ("linux", "darwin"):
        raise RuntimeError("Run this demo without arguments on Linux or macOS.")
    if os.geteuid() == 0 or os.getegid() == 0:
        raise RuntimeError("Run the demo as a regular user without sudo.")
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix="boxmyagent-demo-") as directory:
        tmp = Path(directory).resolve()
        cart = copy_cart(tmp)

        def play(url, token):
            env = dict(private_env(tmp), BOXMYAGENT_URL=url, BOXMYAGENT_API_KEY=token)
            print("1. Running two tests in a temporary copy of the cart.", flush=True)
            before = check_run(tmp, env, 1)
            print("  Expected failure. Free shipping passed, but paid shipping returned 12 instead of 15.")
            fix_shipping(cart)
            print("2. Changing the copy to return sum(prices) + shipping and running again.", flush=True)
            after = check_run(tmp, env, 0)
            if after == before or cli(cart, env, "list")["items"] != []:
                raise RuntimeError("Could not verify two separate runs with no sandboxes left.")
            print("  Both tests passed. The bundled example is unchanged.", flush=True)

        print("Starting a private, offline Linux development controller for the trusted sample.", flush=True)
        if sys.platform == "darwin":
            local.main(tmp, on_ready=play)
        else:
            linux(tmp, play)
    print("Demo complete. The temporary controller, reports and keys have been removed.")


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, signal.default_int_handler)
    try:
        main()
    except KeyboardInterrupt:
        print("Demo interrupted.", file=sys.stderr)
        sys.exit(130)
    except (RuntimeError, OSError, subprocess.SubprocessError, http.client.HTTPException,
            ValueError, KeyError, IndexError, TypeError, ElementTree.ParseError) as exc:
        reason = str(exc) if isinstance(exc, RuntimeError) else "Check the bundled files and runtime."
        print(f"Demo stopped. {reason}", file=sys.stderr)
        if sys.platform == "darwin":
            print("Check the running Podman machine, its shared home directory and SSH access.", file=sys.stderr)
        print("Linux needs /usr/bin/python3, unshare, bubblewrap and unprivileged user and network namespaces.",
              file=sys.stderr)
        sys.exit(1)
