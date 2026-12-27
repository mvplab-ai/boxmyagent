"""Installer tests use a private staging tree. They never provision a host account."""
import configparser
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
from types import SimpleNamespace
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parent))
import preflight
import server

ROOT = Path(__file__).resolve().parents[2]
IMAGE = "sha256:" + "a" * 64


class Staging(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.work = Path(temp.name).resolve()
        self.repo = self.work / "source"
        self.stage = self.work / "stage"
        self.stage.mkdir()
        (self.repo / "scripts").mkdir(parents=True)
        shutil.copy(ROOT / "scripts/install.py", self.repo / "scripts")
        shutil.copytree(ROOT / "deploy/install", self.repo / "deploy/install")
        shutil.copytree(ROOT / "deploy/systemd", self.repo / "deploy/systemd")
        (self.repo / "bin").mkdir()
        self.binary = self.repo / "bin/boxmyagentd"
        for name in ("boxmyagentd", "boxmyagent", "boxmyagent-mcp"):
            p = self.repo / "bin" / name
            p.write_bytes(b"\x7fELF\x02\x01" + b"\0" * 14)
            p.chmod(0o755)

    def invoke(self, role="server", *options, refuse=False):
        r = subprocess.run([sys.executable, "-I", "-B", self.repo / "scripts/install.py",
                            role, "--destdir", self.stage, *options], capture_output=True, text=True)
        self.assertEqual(r.returncode == 0, not refuse, r.stderr or r.stdout)
        return r

    def test_reinstall_upgrade_and_drift(self):
        self.invoke("server", "--check", refuse=True)
        self.invoke()
        for name in ("etc/systemd/system/boxmyagentd.service", "usr/local/libexec/boxmyagentd/start.py",
                     "usr/local/libexec/boxmyagentd/preflight.py"):
            self.assertTrue((self.stage / name).is_file())
        state = self.stage / "var/lib/boxmyagentd"
        self.assertEqual(state.stat().st_mode & 0o777, 0o700)
        installed = self.stage / "usr/local/bin/boxmyagentd"
        marker = state / "master"
        marker.write_bytes(os.urandom(32))
        initial = marker.read_bytes()
        stamp = installed.stat().st_ino
        self.invoke()
        self.invoke("server", "--check")
        self.assertEqual(stamp, installed.stat().st_ino)
        with self.binary.open("ab") as out:
            out.write(b"next")
        self.invoke("server", "--check", refuse=True)
        self.invoke()
        self.assertEqual(installed.read_bytes(), self.binary.read_bytes())
        self.assertEqual(initial, marker.read_bytes())
        state.chmod(0o755)
        self.invoke(refuse=True)

    def test_unit_and_client_names(self):
        self.invoke()
        self.invoke("client")
        self.invoke("client", "--check")
        unit = configparser.ConfigParser(interpolation=None)
        unit.read(self.stage / "etc/systemd/system/boxmyagentd.service")
        service = unit["Service"]
        self.assertEqual(unit["Unit"]["Description"], "BoxMyAgent private sandbox controller")
        self.assertEqual(service["User"], "boxmyagentd")
        self.assertEqual(service["Group"], service["User"])
        self.assertEqual(service["WorkingDirectory"], "/var/lib/boxmyagentd")
        self.assertEqual(service["ReadWritePaths"], service["WorkingDirectory"])
        self.assertEqual(unit["Unit"]["RequiresMountsFor"], "/var/lib/boxmyagentd/data/boxes")
        self.assertEqual(service["ExecStart"].split()[-1], "/usr/local/libexec/boxmyagentd/start.py")
        self.assertEqual({p.name for p in (self.stage / "usr/local/bin").iterdir()},
                         {"boxmyagentd", "boxmyagent", "boxmyagent-mcp"})

    def test_redirects_and_wrong_platform(self):
        (self.stage / "usr").symlink_to(self.work)
        self.invoke(refuse=True)
        self.assertFalse((self.work / "local").exists())
        (self.stage / "usr").unlink()
        self.binary.write_text("not Linux")
        self.invoke(refuse=True)
        self.assertEqual(list(self.stage.iterdir()), [])
        self.invoke("server", "--prefix", "/usr", refuse=True)
        self.invoke("client", "--prefix", "/../escape", refuse=True)
        self.invoke("client", "--prefix", "/opt/client")
        self.invoke("client", "--prefix", "/opt/client", "--check")
        binary = self.stage / "opt/client/bin/boxmyagent"
        binary.unlink()
        binary.symlink_to(self.binary)
        self.invoke("client", "--prefix", "/opt/client", refuse=True)
        self.assertEqual(self.binary.read_text(), "not Linux")


class Checks(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.etc = Path(temp.name).resolve()
        self.state = self.etc / "state"
        (self.state / "data").mkdir(parents=True)
        for path, data in (("images.json", json.dumps({"python-tests": IMAGE})),
                           ("state/data/controller.sqlite", "fixture"), ("state/master", "0" * 32)):
            (self.etc / path).write_text(data)
            (self.etc / path).chmod(0o600)

    def certificate(self, ip="127.0.0.1", stem="tls"):
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes",
                        "-subj", "/CN=fixture", "-days", "1", "-addext", "subjectAltName=IP:" + ip,
                        "-keyout", self.etc / (stem + ".key"), "-out", self.etc / (stem + ".pem")],
                       check=True, stderr=subprocess.DEVNULL)
        for ext in (".pem", ".key"):
            (self.etc / (stem + ext)).chmod(0o600)

    def test_exclusive_identity(self):
        user = SimpleNamespace(pw_uid=710, pw_gid=711, pw_name="boxmyagentd",
                               pw_dir="/var/lib/boxmyagentd", pw_shell="/usr/sbin/nologin")
        with patch.object(preflight.pwd, "getpwnam", return_value=user), \
                patch.object(preflight.grp, "getgrnam", return_value=SimpleNamespace(gr_gid=711, gr_mem=[])), \
                patch.object(preflight.pwd, "getpwall") as accounts:
            accounts.return_value = [user]
            self.assertIs(preflight.service_account(user.pw_name), user)
            for uid, gid in ((710, 500), (500, 711)):
                accounts.return_value = [user, SimpleNamespace(pw_name="other", pw_gid=gid, pw_uid=uid)]
                with self.assertRaisesRegex(ValueError, "shared UID"):
                    preflight.service_account(user.pw_name)
        with patch.object(os, "getgrouplist", return_value=[711, 712]), \
                patch.object(os, "getgroups", return_value=[711, 712]) as effective, \
                patch.object(preflight.grp, "getgrgid", return_value=SimpleNamespace(gr_name="docker")):
            preflight.check_groups(user, ("docker",))
            with self.assertRaises(ValueError):
                preflight.check_groups(user, ())
            effective.return_value = [0, 711]
            with self.assertRaises(ValueError):
                preflight.check_groups(user, ("docker",))

    def test_configured_trust_is_mandatory(self):
        self.certificate()
        self.certificate(stem="tls-ca")
        with self.assertRaises(subprocess.CalledProcessError):
            preflight.pair(self.etc, "tls")
        shutil.copy(self.etc / "tls.pem", self.etc / "tls-ca.pem")
        preflight.pair(self.etc, "tls")
        (self.etc / "tls.key").chmod(0o640)
        with patch.object(os, "getegid", return_value=os.getegid() + 1), self.assertRaises(ValueError):
            preflight.protected(self.etc / "tls.key")

    def test_tls_and_image(self):
        self.certificate()
        with patch.object(server, "volume"), patch.object(server, "engine") as engine:
            args = server.arguments(self.etc, self.state)
            engine.assert_called_once_with(IMAGE)
            self.assertIn("--tls-key", args)
            self.assertIn("gvisor", args)
            self.assertNotIn("--dev", args)
            self.assertNotIn("--verified-egress", args)
            (self.etc / "images.json").write_text('{"python-tests":"one","python-tests":"two"}')
            with self.assertRaises(ValueError):
                server.arguments(self.etc, self.state)
        with self.assertRaises(ValueError):
            preflight.engine("latest")
        with self.assertRaises(ValueError):
            preflight.volume(self.state, self.etc, 1, 1000000)

    def test_untrusted_inputs(self):
        self.certificate("192.0.2.1")
        with self.assertRaises(subprocess.CalledProcessError):
            preflight.pair(self.etc, "tls")
        self.certificate(stem="unrelated")
        (self.etc / "unrelated.key").replace(self.etc / "tls.key")
        with self.assertRaises(OSError):
            preflight.pair(self.etc, "tls")
        (self.etc / "tls.key").chmod(0o644)
        with self.assertRaises(ValueError):
            preflight.protected(self.etc / "tls.key")
        (self.etc / "images.json").unlink()
        (self.etc / "images.json").symlink_to(self.etc / "tls.pem")
        with self.assertRaises(ValueError):
            preflight.protected(self.etc / "images.json")


if __name__ == "__main__":
    unittest.main()
