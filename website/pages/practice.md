# Practice with the shopping cart

Try one exercise at a time. Each has its own starting point. Predict the result before you check the answer key at the bottom.

## 1. Find the input that exposes the bug

**You need** a browser, or just the numbers below.

The items cost $5 and $7. The original calculation returns the sum of the item prices. The patch adds the shipping fee. Write down the expected total, the original result and the patched result for fees of $0, $3 and $8.

Which fee makes the original appear correct? Which fee would expose a second patch that always adds $3?

Use the shipping buttons on the [homepage](home.md) to check your predictions. If you download the sample with $8 selected, predict how many failures it will contain.

## 2. Inspect a checkout without sending it

**You need** the installed CLI and a clean source checkout. You can do this without a controller, credentials or a Linux VM. Start in the directory containing `Makefile` and `examples/`.

```sh
boxmyagent --json sync-plan --source examples/first-run
```

Find `files`, `largest` and `manifest_hash`. Can you identify the guest program and test file? Does a successful preview prove the project key works? What would you do if a private document appeared in the selection?

The preview lists up to five large files. On a bigger project, that list is only part of the selection. Learn how to narrow the source directory in [Workspaces](workspaces.md).

## 3. Read a result without a controller

**You need** only this illustrative record. The ID suffixes stand in for real server-generated values.

```json
{
  "run_id": "run_example",
  "command_id": "cmd_example",
  "state": "failed",
  "exit_code": 1,
  "outcome": "exited",
  "artifact_status": "saved",
  "cleanup_status": "removed"
}
```

Which ID would you use to download the test report? Which ID identifies the output stream? Did the controller lose the workspace unexpectedly? Can you tell which assertion failed from these fields alone?

Now assume the exit code is missing and the outcome is `unknown`. Would you submit a new copy of the command?

## 4. Check the downloaded XML independently

**You need** Python 3 and the real `test-results/reports/tests.xml` from the [quickstart](quickstart.md). Run this from the directory where you downloaded `test-results`. The controller can be offline. Use only the trusted sample report.

```sh
python3 -B - <<'PY'
from xml.etree import ElementTree

report = ElementTree.parse("test-results/reports/tests.xml").getroot()
print("Tests", report.get("tests"))
print("Failures", report.get("failures"))
for case in report.findall("testcase"):
    if case.find("failure") is not None:
        print("Failed", case.get("name"))
PY
```

Which test failed? Would editing your local source change this report? How would you keep a second report for comparison?

The browser's `boxmyagent-sample.xml` has a different layout. It compares two calculations at one fee. The Python report checks two fees against one calculation.

## 5. Submit once and follow the original

**You need** a running controller, the CLI and the original, unmodified cart in a disposable sample directory. Follow [Quickstart](quickstart.md) through the upload preview if you need to prepare it. Leave the controller running throughout this exercise.

```sh
boxmyagent run --detach --collect reports/tests.xml -- python3 -B run_tests.py
```

Save the printed `run_` ID. This command starts a new evaluation, so submit it only once. Replace `run_ID` below with the actual value.

```sh
boxmyagent status run_ID
boxmyagent resume-run run_ID
```

Expect the foreground follow command to return the original test's exit code. In an interactive shell, check the same ID again.

```sh
boxmyagent status run_ID
boxmyagent artifacts run_ID
```

Did following the job create another run? What do you learn from `cleanup_status`? The test is short enough that it may have finished before the first status check.

If you used a disposable controller, return to [the quickstart cleanup steps](quickstart.md#finish-or-continue) once you have saved the reports you want.

## Answer key

**1. Free shipping hides the bug.** The original always returns $12. A fixed $3 patch happens to pass the $3 case, then fails both other examples.

| Shipping | Expected | Original | Adds actual shipping | Always adds $3 |
| --- | --- | --- | --- | --- |
| $0 | $12 | Pass, $12 | Pass, $12 | Fail, $15 |
| $3 | $15 | Fail, $12 | Pass, $15 | Pass, $15 |
| $8 | $20 | Fail, $12 | Pass, $20 | Fail, $15 |

The browser compares the original and the actual-shipping patch. Its $8 download has one failure. The fixed $3 column is a thought experiment. Try [comparing two candidate fixes](compare-runs.md) to run that comparison for real.

**2. The preview stays local.** You should see `run_tests.py` and `tests/test_total.py` in a clean sample. The digest identifies the selected manifest. The preview never authenticates to a controller. If you see a private file, stop and correct your selection or exclusions before any upload.

**3. A failed command can have a saved report.** Use the run ID for artifacts and the command ID for logs. `removed` is expected after a disposable run. The record alone cannot identify the failing assertion. If the outcome is unknown, inspect existing evidence and possible effects before deciding whether another submission is safe.

**4. The original report should show two tests and one failure.** The failing name ends in `test_shipping`. The saved report describes the original input. Editing your copy cannot update that file. Get a new run ID after fixing the code and download the new report into a different directory.

**5. You followed one run.** The run and command IDs should stay the same. On the original cart expect exit code 1, a saved report and a removed workspace. An interrupted or still-running job may show another state. Follow [your first error](first-error.md) before repeating work.

For more examples, use the [guided demos](demos.md) or [diagrams](diagrams.md). To automate a handoff between two programs, try the [Python exercise](first-python.md).
