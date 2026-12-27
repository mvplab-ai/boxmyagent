# Hand a sandbox run to a second Python process

Submit the sample cart tests, exit Python, then start another process to recover the XML. A saved run ID lets the two processes work independently.

## Prepare the client

Start a service using the [quickstart](quickstart.md). Keep it running and return to the repository root. If you followed that guide in the same shell, run `cd "$CART_ROOT"`. The original `examples/first-run` should still contain the shipping bug.

Use Python 3.10 or newer and put the matching `boxmyagent` CLI on your path. The SDK uses the CLI for checkout selection and artifact downloads. Both processes must have access to the same service and project through `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY`. Use HTTPS outside loopback. You need read, create, upload, exec and export permissions.

```sh
boxmyagent doctor
boxmyagent sync-plan --source examples/first-run
umask 077
handoff=$(mktemp -d "${TMPDIR:-/tmp}/handoff.XXXXXXXX")
```

The commands below use the bundled client from `sdk/python`. If you [installed the package](install.md#python-from-pypi) in a virtual environment, activate it and omit the `PYTHONPATH="$PWD/sdk/python"` prefix from **both** script invocations. Keep the sample files and matching CLI available.

The handoff directory stays outside the uploaded project. Only the run ID and downloaded report belong there. Keep the API key in the client environment.

## Submit once

Save the following as `submit_cart.py` at the repository root. The guest runs Python in its own copy of the cart. Collect just one file to keep the result small.

```python
from pathlib import Path
import sys

from boxmyagent import Client

receipt = Path(sys.argv[1]) / "run.id"
client = Client()
with receipt.open("x", encoding="utf-8") as out:
    run = client.runs.submit(
        source="examples/first-run",
        argv=["python3", "-B", "run_tests.py"],
        collect=["reports/tests.xml"],
        exact=True,
        timeout=30,
    )
    print(run.id, file=out, flush=True)
    print("Saved", run.id)
```

```sh
PYTHONPATH="$PWD/sdk/python" python3 -B submit_cart.py "$handoff"
cat "$handoff/run.id"
```

Expect the same `run_` ID twice. The file opens in exclusive mode before submission. Running the script again with the same directory will stop at the file check. If the file is empty after a connection failure, inspect the original request before trying another submission.

## Read the result in a fresh process

Save this as `read_cart.py` alongside the first script. It fetches an existing run and checks the command and report independently. No checkout upload occurs here.

```python
from pathlib import Path
import sys
from xml.etree import ElementTree

from boxmyagent import Client

folder = Path(sys.argv[1])
run_id = (folder / "run.id").read_text(encoding="utf-8").strip()
run = Client().runs.get(run_id)
result = run.wait(timeout=90)
print(result.state, result.exit_code, result.cleanup_status)

if result.outcome != "exited" or result.exit_code != 1:
    raise RuntimeError(f"Check the original sample and command {result.command_id}")
if result.artifact_status != "saved" or result.cleanup_status != "removed":
    raise RuntimeError(f"Check status for {run_id} before continuing")

target = folder / "download"
run.artifacts.download(target)
root = ElementTree.parse(target / "reports/tests.xml").getroot()
failed = [case.attrib["name"].rsplit(".", 1)[-1] for case in root.findall("testcase")
          if case.find("failure") is not None]
if root.get("tests") != "2" or failed != ["test_shipping"]:
    raise RuntimeError("Unexpected cart report")
print("Failing test", failed[0])
```

```sh
PYTHONPATH="$PWD/sdk/python" python3 -B read_cart.py "$handoff"
```

The reader should exit successfully and print these two lines.

```text
failed 1 removed
Failing test test_shipping
```

The first line describes the remote test command. The report stores the full test ID, so the reader takes the last component to print `test_shipping`. In CI, pass the run ID between stages and give each stage credentials for the same project.

## Recover from a mistake

- **Import error.** For the kit, run from its root with the displayed `PYTHONPATH`. For PyPI, [check your active environment](first-error.md#the-sdk-import-fails).
- **Wait expired.** The 90-second client wait and the 30-second guest deadline are separate. Reuse the saved ID. Check `boxmyagent status` with that ID before running the reader again.
- **Existing download.** Read the XML you already have or choose a new target in the reader. Downloads protect existing files.

Copy the report somewhere durable if needed. Remove your two tutorial scripts and the handoff directory when finished. Stop a disposable controller using the [quickstart cleanup steps](quickstart.md). See the [Python SDK](sdk.md) for command output and [Compare two fixes](compare-runs.md) for a two-run handoff.
