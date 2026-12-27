"""Offline tests of the release proof. No daemon or namespaces needed."""
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import Mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import local_cache as proof


class LocalCacheProof(unittest.TestCase):
    def test_actual_read_not_just_a_cache_path(self):
        with tempfile.TemporaryDirectory() as d:
            args = [sys.executable, "-I", "-B", "-X", "pycache_prefix=" + d, "-c"]
            # A valid cache path alone, even with timestamp bytecode, must fail.
            probe = proof.IMPORT_CHECK
            for mode in ("missing", "TIMESTAMP", "CHECKED_HASH"):
                if mode != "missing":
                    path = subprocess.check_output([*args, "import unittest, py_compile; "
                                                    "print(py_compile.compile(unittest.__file__, doraise=True, "
                                                    f"invalidation_mode=py_compile.PycInvalidationMode.{mode}))"],
                                                   text=True, timeout=15)
                reply = subprocess.run([*args, probe], capture_output=True, timeout=15)
                self.assertEqual(reply.returncode == 0, mode == "CHECKED_HASH", reply.stderr)
            # A stale copy is opened but the interpreter recompiles the source.
            cached = Path(path.strip()).resolve()
            self.assertTrue(cached.is_relative_to(Path(d).resolve()))
            data = bytearray(cached.read_bytes())
            data[8] ^= 1
            cached.write_bytes(data)
            stale = subprocess.run([*args, probe], capture_output=True, timeout=15)
            self.assertNotEqual(stale.returncode, 0)
            self.assertIn(b"expected prepared bytecode", stale.stderr)

    def test_receipts_reject_another_failure_and_incomplete_cleanup(self):
        result = dict(state="failed", outcome="exited", exit_code=1, artifact_status="saved",
                      cleanup_status="removed", run_id="run_a", sandbox_id="sb_a")
        self.assertEqual(proof.receipt(result, 1), ("run_a", "sb_a"))
        for change in (dict(exit_code=2), dict(outcome="unknown"), dict(state="succeeded"),
                       dict(artifact_status="stale"), dict(cleanup_status="retained"),
                       dict(sandbox_id=""), dict(run_id="")):
            with self.assertRaises(proof.ProofError):
                proof.receipt(dict(result, **change), 1)

    def test_rejection_requires_the_cache_flag_diagnostic(self):
        for code, message in [(0, b"--local-python-cache"), (1, b"unrelated failure")]:
            with self.assertRaises(proof.ProofError):
                proof.rejected(Mock(returncode=code, stderr=message))
