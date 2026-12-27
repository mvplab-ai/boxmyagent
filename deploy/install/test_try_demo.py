"""Check the packaged demo without starting a controller or requiring Podman."""
from contextlib import redirect_stdout
from io import StringIO
from pathlib import Path
import runpy
import tempfile
import unittest
from unittest.mock import Mock, patch

SCRIPT = Path(__file__).resolve().parents[2] / "scripts/try-demo.py"


class TryDemo(unittest.TestCase):
    def setUp(self):
        self.demo = runpy.run_path(str(SCRIPT))
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.work = Path(tmp.name)

    def test_only_the_copy_changes_and_no_user_files_are_uploaded(self):
        cart = self.demo["copy_cart"](self.work)
        original = self.demo["ROOT"] / "examples/first-run/tests/test_total.py"
        before = original.read_bytes()
        self.demo["fix_shipping"](cart)
        self.assertEqual(original.read_bytes(), before)
        self.assertEqual((cart / "tests/test_total.py").read_bytes(),
                         before.replace(b"return sum(prices)", b"return sum(prices) + shipping"))
        self.assertEqual({p.relative_to(cart).as_posix() for p in cart.rglob("*") if p.is_file()},
                         {"run_tests.py", "tests/test_total.py", "README.md", ".boxmyagentignore"})

    def test_cart_uses_a_small_offline_workspace(self):
        check = self.demo["check_run"]
        cli = Mock(side_effect=RuntimeError("stop at submission"))
        with patch.dict(check.__globals__, cli=cli):
            with self.assertRaisesRegex(RuntimeError, "stop at submission"):
                check(self.work, {}, 1)
        args = cli.call_args.args
        self.assertIn("--disk-mb", args)
        self.assertEqual(args[args.index("--disk-mb") + 1], "128")
        self.assertEqual(args[args.index("--network") + 1], "none")

    def test_rejects_incomplete_cleanup_and_wrong_failure(self):
        receipt = dict(run_id="run_a", outcome="exited", exit_code=1, state="failed",
                       artifact_status="saved", cleanup_status="pending")
        check = self.demo["check_run"]
        with patch.dict(check.__globals__, cli=lambda *args, **kw: receipt):
            with self.assertRaisesRegex(RuntimeError, "cleanup"):
                check(self.work, {}, 1)
        xml = b"""<testsuite name="cart" tests="2" failures="1" errors="0">
<testcase name="test_total.CartTests.test_free_shipping"><failure>12 != 15</failure></testcase>
<testcase name="test_total.CartTests.test_shipping"/></testsuite>"""
        with self.assertRaisesRegex(RuntimeError, "shipping"):
            self.demo["verify_report"](xml, 1)

    def test_interrupt_stops_the_disposable_process(self):
        start = self.demo["linux"]
        with patch("subprocess.check_output", return_value="abx_fixture"), \
                patch("socket.socket"), \
                patch("subprocess.Popen") as popen, \
                patch.object(self.demo["local"], "wait_ready", side_effect=KeyboardInterrupt), \
                redirect_stdout(StringIO()):
            with self.assertRaises(KeyboardInterrupt):
                start(self.work, lambda *_: self.fail("unready controller"))
        proc = popen.return_value
        proc.terminate.assert_called_once()
        proc.wait.assert_called_once()

    def test_no_redirect_or_user_login(self):
        with patch.dict("os.environ", {"BOXMYAGENT_API_KEY": "existing", "HTTPS_PROXY": "existing"}):
            env = self.demo["private_env"](self.work)
            self.assertNotIn("existing", env.values())
            self.assertEqual(env["HOME"], str(self.work))
        with patch("http.client.HTTPConnection") as connection:
            conn = connection.return_value
            conn.getresponse.return_value.status = 302
            with self.assertRaisesRegex(RuntimeError, "did not accept"):
                self.demo["local"].wait_ready(Mock(**{"poll.return_value": None}), 9812, "abx_fixture")
            connection.assert_called_once_with("127.0.0.1", 9812, timeout=5)
            conn.request.assert_called_once()
            conn.close.assert_called_once()
