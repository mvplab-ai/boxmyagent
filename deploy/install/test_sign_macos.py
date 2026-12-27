"""Offline signing tests. All builds and Apple commands are simulated."""
import hashlib
import io
import json
import os
import sys
import tempfile
import unittest
import zipfile
from contextlib import ExitStack
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))
import release
import sign_macos as mac

TEAM = "TEST000001"
JOB = "00000000-0000-4000-8000-000000000001"


def toolhash(data):
    return hashlib.sha256(data).hexdigest()[:40]


class MacRelease(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        self.args = SimpleNamespace(input=root / "linux", out=root / "signed", work=root / "private",
                                    verify=False, version="v0.1.0-alpha.1", commit="a" * 40)
        source = self.args.input
        source.mkdir()
        (source / "install.sh").write_text("tag=" + self.args.version + "\n")
        (source / "boxmyagent-docs.zip").write_bytes(b"offline docs")
        for arch, filename in mac.LINUX.items():
            server = (b"\x7fELF\x02\x01" + bytes(12) + mac.ARCHES[arch][1].to_bytes(2, "little")
                      + self.args.version.encode() + self.args.commit.encode())
            body = io.BytesIO()
            with zipfile.ZipFile(body, "w") as bundle:
                bundle.writestr("bin/boxmyagentd", server)
            (source / filename).write_bytes(b"ELF" + body.getvalue() + bytes(70000))
        (source / "SHA256SUMS").write_text(release.checksums(source.iterdir()))
        self.before = {p.name: p.read_bytes() for p in source.iterdir()}
        self.signatures = {}
        self.submits = 0
        self.tickets = 0
        self.failure = ""
        stack = ExitStack()
        self.addCleanup(stack.close)
        stack.enter_context(patch.dict(os.environ, {
            "BOXMYAGENT_SIGN_IDENTITY": "Developer ID Application: Test",
            "BOXMYAGENT_NOTARY_PROFILE": "test",
        }, clear=True))
        stack.enter_context(patch.object(release, "checkout", self.checkout))
        stack.enter_context(patch.object(release, "build", self.build))
        stack.enter_context(patch.object(mac, "apple", self.apple))

    def checkout(self, root):
        for name in (*release.COMMON, "cmd/boxmyagent-install/assets/README.txt"):
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b"sample")
        return self.args.commit

    def build(self, source, target, arch, program, out, version, commit):
        self.assertEqual((target, version, commit), ("darwin", self.args.version, self.args.commit))
        data = f"{arch}/{program}".encode()
        if program == "boxmyagent-install":
            data += (source / "cmd/boxmyagent-install/assets/files.zip").read_bytes()
        out.write_bytes(data)

    def apple(self, tool, action, *args):
        if tool == "/usr/bin/xcrun":
            self.assertEqual(action, "notarytool")
            self.assertIn("--keychain-profile", args)
            if args[0] == "submit":
                self.submits += 1
                self.archive = args[1]
                with zipfile.ZipFile(self.archive) as bundle:
                    self.assertEqual(len(bundle.namelist()), 6)
                    for name in bundle.namelist():
                        self.assertIn(toolhash(bundle.read(name)), self.signatures)
                if self.failure == "lost":
                    raise RuntimeError("lost submission reply")
                return json.dumps({"id": JOB})
            self.assertEqual(args[1], JOB)
            if args[0] == "wait":
                if self.failure == "timeout":
                    raise RuntimeError("timeout")
                return json.dumps({"status": "Invalid" if self.failure == "rejected" else "Accepted"})
            self.assertEqual(args[0], "log")
            hashes = list(self.signatures)
            if self.failure == "partial":
                hashes.pop()
            return json.dumps({"status": "Accepted", "sha256": mac.digest(self.archive),
                               "ticketContents": [{"cdhash": h} for h in hashes]})

        path = args[-1]
        if tool == "/usr/bin/lipo":
            return mac.ARCHES[path.read_bytes().split(b"/")[0].decode()][0]
        self.assertEqual(tool, mac.CODESIGN)
        if action == "--force":
            self.assertIn("--timestamp", args)
            self.assertEqual(args[args.index("--options") + 1], "runtime")
            path.write_bytes(path.read_bytes() + b"signed")
            self.signatures[toolhash(path.read_bytes())] = args[args.index("--identifier") + 1]
            return ""
        key = toolhash(path.read_bytes())
        self.assertIn(key, self.signatures)
        if action == "--verify":
            self.assertIn("--strict", args)
            if "--check-notarization" in args:
                self.tickets += 1
                if self.failure == "ticket":
                    raise RuntimeError("missing online ticket")
            return ""
        self.assertEqual(action, "--display")
        return (f"TeamIdentifier={TEAM}\nIdentifier={self.signatures[key]}\nCDHash={key}\n"
                "Authority=Developer ID Application: Test\nTimestamp=example\nflags=0x10000(runtime)\n")

    def test_six_signatures_and_resumable_submission(self):
        self.failure = "timeout"
        with self.assertRaisesRegex(RuntimeError, "timeout"):
            mac.promote(self.args, TEAM)
        self.assertFalse(self.args.out.exists())
        self.failure = ""
        mac.promote(self.args, TEAM)
        self.assertEqual((self.submits, len(self.signatures), self.tickets), (1, 6, 6))
        files = mac.verified_files(self.args.out)
        self.assertEqual(set(files), mac.ALLOWED)
        for name, data in self.before.items():
            self.assertEqual((self.args.input / name).read_bytes(), data)
            if name != "SHA256SUMS":
                self.assertEqual(files[name].read_bytes(), data)
        mac.promote(self.args, TEAM)
        mac.promote(SimpleNamespace(input=self.args.out, verify=True), TEAM)
        self.assertEqual((self.submits, self.tickets), (1, 18))

    def test_rejected_partial_or_unavailable_ticket_never_promotes(self):
        for failure in ("rejected", "partial", "ticket"):
            self.failure = failure
            with self.subTest(failure=failure), self.assertRaises((ValueError, RuntimeError)):
                mac.promote(self.args, TEAM)
            self.assertFalse(self.args.out.exists())
        self.assertEqual(self.submits, 1)

    def test_lost_submission_is_not_resubmitted(self):
        self.failure = "lost"
        with self.assertRaisesRegex(RuntimeError, "lost"):
            mac.promote(self.args, TEAM)
        with self.assertRaisesRegex(ValueError, "history"):
            mac.promote(self.args, TEAM)
        self.assertEqual(self.submits, 1)
        self.assertFalse(self.args.out.exists())

    def test_wrong_team_or_input_corruption_rejected(self):
        with self.assertRaisesRegex(ValueError, "Developer ID"):
            mac.promote(self.args, "OTHER00001")
        (self.args.input / mac.LINUX["arm64"]).write_bytes(b"changed")
        with self.assertRaisesRegex(ValueError, "Check"):
            mac.promote(self.args, TEAM)
        self.assertEqual(self.submits, 0)
        self.assertFalse(self.args.out.exists())

    def test_workspace_never_exposed_in_release_tree(self):
        self.args.work = self.args.out / "staging"
        with self.assertRaisesRegex(ValueError, "separate"):
            mac.promote(self.args, TEAM)
        self.assertFalse(self.args.out.exists())
        self.assertEqual(self.submits, 0)
