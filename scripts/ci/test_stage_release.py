"""Check staging policy with local fixtures. Do not execute any installer."""
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch
import zipfile

import stage_release as stage


class Staging(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / "build"
        self.source.mkdir()
        self.output = self.root / "release"
        for name in stage.LINUX + stage.MAC:
            (self.source / name).write_text(name)
        (self.source / "install.sh").write_text("tag=v1.0.0-rc.1\n")
        self.sums = self.source / "SHA256SUMS"
        self.sums.write_bytes(stage.manifest(self.source, [*stage.LINUX, *stage.MAC, "install.sh"]))
        self.docs = self.root / "bin/docs"
        (self.docs / "docs").mkdir(parents=True)
        for page in ("index.html", "docs/index.html", "openapi.json", "docs.json"):
            (self.docs / page).write_text(page)

    def build(self, version="v1.0.0-rc.1"):
        args = ["stage", "--version", version, "--commit", "a" * 40,
                "--input", str(self.source), "--output", str(self.output)]
        with (patch.object(stage, "ROOT", self.root), patch("sys.argv", args),
              patch("platform.system", return_value="Linux"), patch("os.geteuid", return_value=1000)):
            stage.main()

    def test_linux_only_with_checked_offline_docs(self):
        with patch.object(stage, "smoke") as smoke:
            self.build()
        self.assertEqual([call.args[1] for call in smoke.call_args_list], ["amd64", "arm64"])
        assets = ["install.sh", "boxmyagent-docs.zip", "boxmyagent-install-linux-amd64",
                  "boxmyagent-install-linux-arm64"]
        self.assertEqual({p.name for p in self.output.iterdir()}, {*assets, "SHA256SUMS"})
        self.assertEqual((self.output / "SHA256SUMS").read_bytes(), stage.manifest(self.output, assets))
        with zipfile.ZipFile(self.output / stage.DOCS) as z:
            self.assertEqual(z.read("docs/index.html"), b"docs/index.html")

    def test_reject_changed_or_ambiguous_candidates_before_execution(self):
        with patch.object(stage, "smoke") as smoke:
            with self.assertRaisesRegex(ValueError, "helper tag"):
                self.build("v1.1.0")
            original = self.sums.read_bytes()
            self.sums.write_bytes(original + original)
            with self.assertRaisesRegex(ValueError, "checksum"):
                self.build()
            self.sums.write_bytes(original)
            (self.source / stage.LINUX[0]).write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, "checksum"):
                self.build()
            smoke.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_reject_link_in_archive(self):
        (self.docs / "link").symlink_to(self.source)
        with self.assertRaisesRegex(ValueError, "unexpected link"):
            stage.archive_docs(self.docs, self.root / stage.DOCS)

    def test_failed_smoke_does_not_stage(self):
        with patch.object(stage, "smoke", side_effect=ValueError("smoke failure")):
            with self.assertRaisesRegex(ValueError, "smoke failure"):
                self.build()
        self.assertFalse(self.output.exists())
