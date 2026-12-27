"""Protocol tests on mock driver callbacks. They cannot mint host evidence."""
import ctypes as ct
import runpy
import unittest
import uuid
from pathlib import Path
from unittest.mock import patch

QUALIFY = runpy.run_path(Path(__file__).resolve().parents[2] / "internal/gpu/cuda.py")["qualify"]
DEVICE = "GPU-12345678-abcd-1234-5678-123456789012"


class FakeDriver:
    launched = False

    def __getattr__(self, op):
        def invoke(*args):
            if op == "cuDeviceGetCount":
                args[0]._obj.value = 1
            elif op == "cuDeviceGetUuid":
                ct.memmove(args[0], uuid.UUID(DEVICE[4:]).bytes, 16)
            elif op == "cuLaunchKernel":
                self.launched = True
            elif op == "cuMemcpyDtoH_v2" and self.launched:
                cells = (ct.c_uint32 * 128)(*range(19, 147))
                ct.memmove(args[0], cells, args[2].value)
            return 0
        return invoke


class WitnessTests(unittest.TestCase):
    def run_check(self, ids, nodes, driver):
        with patch("os.geteuid", return_value=501), patch("os.path.exists", return_value=False), \
                patch("glob.glob", side_effect=lambda p: nodes if p == "/dev/nvidia*" else []), \
                patch("ctypes.CDLL", return_value=driver):
            QUALIFY(ids)

    def test_cpu_control(self):
        self.run_check([], [], None)
        with self.assertRaises(RuntimeError):
            self.run_check([], ["/dev/nvidia0"], None)

    def test_mock_compute_and_isolation(self):
        nodes = ["/dev/nvidia0", "/dev/nvidiactl", "/dev/nvidia-uvm"]
        driver = FakeDriver()
        self.run_check([DEVICE], nodes, driver)
        self.assertTrue(driver.launched)
        with self.assertRaises(RuntimeError):
            self.run_check([DEVICE], nodes + ["/dev/nvidia1"], FakeDriver())
        with self.assertRaises(RuntimeError):
            self.run_check(["GPU-00000000-0000-0000-0000-000000000000"], nodes, FakeDriver())
        stale = FakeDriver()
        stale.cuMemcpyDtoH_v2 = lambda *_: 0
        with self.assertRaises(RuntimeError):
            self.run_check([DEVICE], nodes, stale)


if __name__ == "__main__":
    unittest.main()
