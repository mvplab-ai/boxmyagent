"""Verify the anonymous release helper offline with synthetic download responses."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[2]


class Downloads(unittest.TestCase):
    def test_only_verified_native_installer_runs(self):
        with tempfile.TemporaryDirectory() as raw:
            temp = Path(raw)
            output = temp / "result"
            env = dict(os.environ, PATH=raw + os.pathsep + os.environ["PATH"], RESULT=str(output))

            def command(name, script):
                path = temp / name
                path.write_text("#!/bin/sh\nset -eu\n" + script)
                path.chmod(0o755)

            command("id", "echo 1234\n")
            command("uname", 'case "$1" in -s) echo "$SYSTEM";; -m) echo "$MACHINE";; esac\n')
            command("curl", r'''while [ "$1" != --output ]; do shift; done
name=${2##*/}
[ "$3" = "https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.1/$name" ]
if [ "$name" != SHA256SUMS ]; then
    [ "$name" = "$ASSET" ]
    printf '%s\n' '#!/bin/sh' 'printf "%s" "$*" > "$RESULT"' > "$2"
    exit 0
fi
cd "$(dirname "$2")"
if command -v sha256sum >/dev/null; then sha256sum "$ASSET"; else shasum -a 256 "$ASSET"; fi > "$2"
case "$CASE" in
    corrupt) echo changed >> "$ASSET" ;;
    missing) echo "" > "$2" ;;
    duplicate) head -1 "$2" > duplicate; cat duplicate >> "$2"; rm duplicate ;;
    failed) exit 22 ;;
esac
''')
            for os_name, cpu, target in [
                ("Darwin", "arm64", "darwin-arm64"), ("Darwin", "x86_64", "darwin-amd64"),
                ("Linux", "aarch64", "linux-arm64"), ("Linux", "x86_64", "linux-amd64"),
            ]:
                for case in ["ok", "corrupt", "duplicate", "missing", "failed"]:
                    with self.subTest(os=os_name, cpu=cpu, case=case):
                        env.update(SYSTEM=os_name, MACHINE=cpu, ASSET="boxmyagent-install-" + target, CASE=case)
                        output.unlink(missing_ok=True)
                        run = subprocess.run(["sh", ROOT / "scripts/install.sh", "--prefix", "/example home"],
                                             env=env, cwd=temp, capture_output=True, timeout=10)
                        self.assertEqual(run.returncode == 0, case == "ok", run.stderr)
                        self.assertEqual(output.exists(), case == "ok")
                        if output.exists():
                            self.assertEqual(output.read_text(), "--prefix /example home")
