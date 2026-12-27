"""Offline fallback for a reviewed Python image without pytest."""
from pathlib import Path
import unittest
from xml.etree import ElementTree as ET

if __name__ == "__main__":
    suite = unittest.defaultTestLoader.discover("tests")
    cases = [case for group in suite for batch in group for case in batch]
    result = unittest.TextTestRunner(verbosity=2).run(suite)
    root = ET.Element("testsuite", name="cart", tests=str(result.testsRun),
                      failures=str(len(result.failures)), errors=str(len(result.errors)))
    for case in cases:
        node = ET.SubElement(root, "testcase", name=case.id())
        for tag, problems in (("failure", result.failures), ("error", result.errors)):
            for test, trace in problems:
                if case == test:
                    ET.SubElement(node, tag).text = trace
    Path("reports").mkdir(exist_ok=True)
    ET.ElementTree(root).write("reports/tests.xml", encoding="utf-8", xml_declaration=True)
    raise SystemExit(0 if result.wasSuccessful() else 1)
