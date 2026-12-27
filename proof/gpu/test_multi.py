"""Exercise the actual pair workload with synthetic CUDA callbacks."""
from contextlib import redirect_stdout
import ctypes as ct
from io import StringIO
import json
import unittest
from unittest.mock import patch
import uuid

from multi import PROBE
from test_cuda import FakeDriver


class PairDriver(FakeDriver):
    def __init__(self, devices):
        self.devices = devices
        self.contexts = []

    def cuDeviceGetCount(self, out):
        out._obj.value = len(self.devices)
        return 0

    def cuDeviceGet(self, out, index):
        out._obj.value = index
        return 0

    def cuDeviceGetUuid(self, out, device):
        ct.memmove(out, self.devices[device.value].bytes, 16)
        return 0

    def cuCtxCreate_v2(self, out, flags, device):
        self.contexts.append(device.value)
        return 0


class PairWitnessTests(unittest.TestCase):
    def invoke(self, driver, count, salt="trial"):
        nodes = [f"/dev/nvidia{i}" for i in range(len(driver.devices))]
        if nodes:
            nodes.extend(["/dev/nvidiactl", "/dev/nvidia-uvm"])
        result = StringIO()
        with patch("os.geteuid", return_value=501), patch("os.path.exists", return_value=False), \
                patch("glob.glob", side_effect=lambda p: nodes if p == "/dev/nvidia*" else []), \
                patch("ctypes.CDLL", return_value=driver), patch("sys.argv", ["-c", str(count), salt, "0"]), \
                redirect_stdout(result):
            exec(compile(PROBE, "<pair probe>", "exec"), {})
        for identity in driver.devices:
            self.assertNotIn(str(identity), result.getvalue())
        return json.loads(result.getvalue())[3]

    def test_opaque_assignment_reconciliation(self):
        a, b = uuid.uuid4(), uuid.uuid4()
        both = PairDriver([a, b])
        tags = self.invoke(both, 2)
        self.assertEqual(both.contexts, [0, 1])
        self.assertEqual(len(set(tags)), 2)
        self.assertEqual(tags, self.invoke(PairDriver([a]), 1) + self.invoke(PairDriver([b]), 1))
        self.assertTrue(set(tags).isdisjoint(self.invoke(PairDriver([a, b]), 2, "new-trial")))
        self.assertEqual(self.invoke(PairDriver([]), 0), [])

    def test_unexpected_visible_devices(self):
        a, b = uuid.uuid4(), uuid.uuid4()
        for visible, expected in [([a, a], 2), ([a, b], 1), ([a], 0), ([a], 2)]:
            with self.subTest(expected=expected), self.assertRaises(RuntimeError):
                self.invoke(PairDriver(visible), expected)
