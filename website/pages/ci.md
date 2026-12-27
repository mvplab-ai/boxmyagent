# Keep the test report when CI fails

An evaluation pipeline should distinguish a failed assertion from a missing report. This recipe preserves the guest's exit code, downloads a fresh XML file even after a failed test, and treats missing proof or incomplete cleanup as an infrastructure failure.

## Prepare the runner

Use a trusted, disposable runner with Python 3.10 or newer and the matching `boxmyagent` binary. The controller needs an approved guest image that contains Python 3. Start with the original [quickstart checkout](quickstart.md). The script runs from the repository root and uses the `examples/first-run` subdirectory as its only source.

Configure `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` through the runner's protected settings. Use a dedicated project key with the required read, create, upload, exec and export permissions. Use the [access guide](access-control.md) to review the exact grant. Keep the runner's configuration directory outside the source. Pull requests from untrusted contributors must never get access to the controller credential or to runner-side pipeline configuration that can read it.

The script submits reviewed code and verifies a known report layout. Treat test output as untrusted. Use independent tests and a separate evaluator when ranking untrusted patches. A guest can write its own XML file.

## Run a checked submission

Save this as `check_cart.py` at the checkout root. It uses the standard library. The destination comes from the system temporary directory so a later run cannot upload the previous result by accident. Make sure your runner's temporary directory is outside the source tree.

```python
import json
import subprocess
import sys
import tempfile
from pathlib import Path
from xml.etree import ElementTree

out = Path(tempfile.mkdtemp(prefix="cart-review-"))
print(f"Private result directory {out}", flush=True)
cmd = ["boxmyagent", "--json", "run", "--source", "examples/first-run",
       "--network", "none", "--collect", "reports/tests.xml",
       "--", "python3", "-B", "run_tests.py"]
submission = subprocess.run(cmd, stdout=subprocess.PIPE, check=False)
(out / "submission.json").write_bytes(submission.stdout)

def stop(reason):
    print(reason, file=sys.stderr)
    raise SystemExit(125)

try:
    result = json.loads(submission.stdout)
except (ValueError, UnicodeError):
    stop("Missing result. Inspect the original submission before retrying.")
run = result.get("run_id")
if not run:
    stop("No run ID. Investigate the saved client state.")
print(f"Run {run}", flush=True)

if result.get("artifact_status") != "saved":
    stop("Report collection unconfirmed. Inspect the original run.")
download = subprocess.run(
    ["boxmyagent", "--json", "artifacts", run, "--out", str(out / "files")],
    stdout=subprocess.PIPE, check=False,
)
(out / "artifacts.json").write_bytes(download.stdout)
if download.returncode != 0:
    stop("Download failed. Recover by run ID.")

try:
    report = ElementTree.parse(out / "files/reports/tests.xml").getroot()
except (OSError, ElementTree.ParseError):
    stop("Missing or malformed cart report.")
if result.get("cleanup_status") != "removed":
    stop("Report retained. Inspect the workspace before admitting another job.")
exit_code = result.get("exit_code")
if result.get("outcome") != "exited" or exit_code not in (0, 1):
    stop("The guest did not return an expected test exit.")
if result.get("state") != ("failed" if exit_code else "succeeded"):
    stop("Controller state disagrees with the guest exit.")
if (report.tag != "testsuite" or report.get("name") != "cart"
        or report.get("tests") != "2" or report.get("errors") != "0"
        or report.get("failures") != str(exit_code)
        or submission.returncode != exit_code):
    stop("Receipt and fixture disagree. Inspect the saved evidence.")
print(f"Verified {report.get('tests')} tests with {report.get('failures')} failing")
raise SystemExit(exit_code)
```

The mapping of one failure to exit 1 is specific to the two versions of this cart. A general test framework can report many failed tests with exit code 1. Replace the fixture assertions when using your own test runner.

```sh
boxmyagent --json sync-plan --source examples/first-run
python3 -B check_cart.py
```

Expect `Verified 2 tests with 1 failing` and an exit code of 1 for the original cart. Apply the documented shipping fix in a disposable checkout and run the same script. Expect zero failures, exit 0, and a new private result directory.

## Decide what the pipeline retains

| File | Why it matters | Handling |
| --- | --- | --- |
| `submission.json` | Connects the checked input, run, command and final status | Keep private. It can contain paths, identifiers and errors |
| `artifacts.json` | Records the list returned during retrieval | Compare the selected path and digest if copying elsewhere |
| `files/reports/tests.xml` | Carries the assertions consumed by the test UI | Upload only to an authorized, bounded report store |

Run the report publishing step even after exit 1. Keep the result directory available until the runner confirms the upload. Limit retention and remove just that directory when the evidence is safely stored. The controller's own artifact retention can expire independently.

## Decide whether a retry is safe

| Failure | Next action |
| --- | --- |
| The CI connection ended before it saved the ID | Preserve the original runner's client state. Investigate the matching pending submission before issuing another run |
| The ID exists but the job is still running | Query `boxmyagent status run_ID` and follow the command cursor. Avoid starting a second copy |
| A test failed and the XML agrees | Report a test failure. Keep the report. A corrected patch should produce a new run |
| A download failed after a confirmed exit | Retry the read using the same ID and a fresh destination |
| Cleanup is pending or uncertain | Check the sandbox generation and operator recovery procedure. Do not turn a timeout into a green result |

Do not set an automatic retry around the whole script. It creates a new submission on each invocation. A reliable CI system persists the run ID as soon as admission completes. For a runner with a short lifetime, split submission and collection into two stages using [the Python handoff](first-python.md) or [detached comparison](compare-runs.md).
