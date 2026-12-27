"""Verify anonymous installer selection and checksum failures with offline responses."""
import os
from pathlib import Path
import re
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]
HELPER = ROOT / "scripts/install.sh"
LINUX = "v0.1.0-alpha.4"
MAC = "v0.1.0-alpha.2"
PLATFORMS = [
    ("Darwin", "arm64", "darwin-arm64", MAC),
    ("Darwin", "x86_64", "darwin-amd64", MAC),
    ("Linux", "aarch64", "linux-arm64", LINUX),
    ("Linux", "x86_64", "linux-amd64", LINUX),
]


class Downloads(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.temp = Path(directory.name)
        self.output = self.temp / "result"
        self.requests = self.temp / "requests"

        def command(name, script):
            path = self.temp / name
            path.write_text("#!/bin/sh\nset -eu\n" + script)
            path.chmod(0o755)

        command("id", 'echo "$TEST_UID"\n')
        command("uname", 'case "$1" in -s) echo "$SYSTEM";; -m) echo "$MACHINE";; esac\n')
        command("curl", r'''while [ "$1" != --output ]; do shift; done
printf '%s\n' "$3" >>"$REQUESTS"
name=${2##*/}
if [ "$name" != SHA256SUMS ]; then
    [ "$name" = "$ASSET" ]
    [ "$CASE" != asset_failed ] || exit 22
    printf '%s\n' '#!/bin/sh' 'test "$#" = 2 && test "$1" = --prefix && printf "%s" "$2" > "$RESULT"' > "$2"
    exit 0
fi
cd "$(dirname "$2")"
if command -v sha256sum >/dev/null; then sha256sum "$ASSET"; else shasum -a 256 "$ASSET"; fi > "$2"
case "$CASE" in
    corrupt) echo changed >> "$ASSET" ;;
    missing) echo "" > "$2" ;;
    duplicate) head -1 "$2" > duplicate; cat duplicate >> "$2"; rm duplicate ;;
    malformed) printf 'bad  %s\n' "$ASSET" > "$2" ;;
    failed) exit 22 ;;
esac
''')

    def check_download(self, system, cpu, target, version, case="ok", helper=HELPER, uid="1234"):
        asset = "boxmyagent-install-" + target
        env = dict(os.environ, PATH=str(self.temp) + os.pathsep + os.environ["PATH"],
                   SYSTEM=system, MACHINE=cpu, TEST_UID=uid, ASSET=asset, CASE=case,
                   REQUESTS=str(self.requests), RESULT=str(self.output))
        self.output.unlink(missing_ok=True)
        self.requests.write_text("")
        run = subprocess.run(["sh", "-s", "--", "--prefix", "/example home"],
                             input=helper.read_bytes(), env=env, cwd=self.temp,
                             capture_output=True, timeout=10)
        base = f"https://github.com/mvplab-ai/boxmyagent/releases/download/{version}/"
        urls = [] if case == "unsupported" else [base + asset, base + "SHA256SUMS"]
        if case == "asset_failed":
            urls.pop()
        self.assertEqual(self.requests.read_text().splitlines(), urls, run.stderr)
        self.assertEqual(run.returncode == 0, case == "ok", run.stderr)
        self.assertEqual(self.output.exists(), case == "ok")
        if self.output.exists():
            self.assertEqual(self.output.read_text(), "/example home")

    def test_only_verified_native_installer_runs(self):
        for platform in PLATFORMS:
            for case in ("ok", "corrupt", "duplicate", "missing", "malformed", "failed", "asset_failed"):
                with self.subTest(platform=platform, case=case):
                    self.check_download(*platform, case=case)

    def test_release_builder_rewrites_linux_only(self):
        # Same single top-level assignment used by release.py and the staging check.
        candidate = "v1.2.3-rc.1"
        patched, count = re.subn(r"(?m)^tag=v[0-9a-z.-]+$", f"tag={candidate}", HELPER.read_text())
        self.assertEqual(count, 1)
        self.assertEqual(re.findall(r"^tag=(.*)$", patched, re.M), [candidate])
        helper = self.temp / "install.sh"
        helper.write_text(patched)
        for system, cpu, target, version in PLATFORMS:
            with self.subTest(target=target):
                self.check_download(system, cpu, target, candidate if system == "Linux" else version,
                                    helper=helper)

    def test_refuse_unsupported_targets_and_root_before_downloading(self):
        for system, cpu, uid in (("Windows", "x86_64", "1234"), ("Linux", "riscv64", "1234"),
                                 ("Darwin", "arm64", "0")):
            with self.subTest(system=system, cpu=cpu, uid=uid):
                self.check_download(system, cpu, "", "", case="unsupported", uid=uid)
