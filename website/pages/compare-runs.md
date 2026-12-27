# Compare two fixes with detached runs

Adding 3 makes the paid-shipping test pass. Does it also work when shipping is free? Submit both proposed patches, save their run IDs and compare the XML reports after the sandboxes are gone.

The [latency study](sandbox-latency.md) measures a related two-run workflow. It times one failing cart, a correction, and both downloads in series. This guide compares two candidates independently.

## Prepare two copies of the same input

Use the [quickstart](quickstart.md) to configure the CLI, a Python 3 guest and an empty test project. Allow two active runs. From the same shell, return to the repository root with `cd "$CART_ROOT"`. Use Python 3.10 or newer on your own machine.

The script below makes two copies of the original sample and changes exactly one line in each. It stops if you have already changed the original calculation.

```sh
umask 077
pair=$(mktemp -d "${TMPDIR:-/tmp}/pair.XXXXXXXX")
printf 'Comparison directory %s\n' "$pair"
python3 - "$pair" <<'PY'
from pathlib import Path
from shutil import copytree
import sys

root = Path(sys.argv[1])
old = "    return sum(prices)\n"
for name, fee in [("flat", "3"), ("actual", "shipping")]:
    folder = copytree("examples/first-run", root / name)
    file = folder / "tests/test_total.py"
    text = file.read_text(encoding="utf-8")
    if text.count(old) != 1:
        raise RuntimeError("Use the original cart example")
    file.write_text(text.replace(old, f"    return sum(prices) + {fee}\n"),
                    encoding="utf-8")
PY
```

`flat` always charges 3. `actual` uses the caller's shipping argument. Both copies keep the original test assertions. The ID files and downloads will live beside the two checkouts, outside their upload roots.

## Submit both patches

```sh
for name in flat actual
do
  boxmyagent run --detach --source "$pair/$name" \
    --collect reports/tests.xml -- python3 -B run_tests.py \
    > "$pair/$name.id" || break
  printf '%s %s\n' "$name" "$(cat "$pair/$name.id")"
done
```

Expect two different `run_` IDs. In detached mode stdout carries the ID. The client handles the initial upload and returns without waiting for the final test result. The jobs can overlap if the controller has capacity. They can also finish very quickly.

**Keep both IDs.** If either submission fails, check the existing IDs before trying again. Repeating the submission loop starts new work and replaces the local ID files.

## Download and compare the reports

The next block uses the [Python SDK](sdk.md) to follow each existing run. It makes no new submissions. The CLI must remain on your path for the downloads.

```sh
PYTHONPATH="$PWD/sdk/python" python3 -B - "$pair" <<'PY'
from pathlib import Path
import sys
from xml.etree import ElementTree
from boxmyagent import Client

root = Path(sys.argv[1])
client = Client()
boxes = set()
for name, expected in [("flat", ["test_free_shipping"]), ("actual", [])]:
    run_id = (root / f"{name}.id").read_text().strip()
    run = client.runs.get(run_id)
    result = run.wait(timeout=90)
    if result.outcome != "exited" or result.cleanup_status != "removed":
        raise RuntimeError(f"Inspect {run_id} before continuing")
    if result.sandbox_id in boxes:
        raise RuntimeError("The runs shared a workspace")
    boxes.add(result.sandbox_id)
    if result.artifact_status != "saved":
        raise RuntimeError(f"No fresh report for {name}")
    out = root / f"{name}-report"
    run.artifacts.download(out)
    suite = ElementTree.parse(out / "reports/tests.xml").getroot()
    failed = [case.attrib["name"].rsplit(".", 1)[-1] for case in suite.findall("testcase")
              if case.find("failure") is not None]
    if (suite.get("tests") != "2" or failed != expected
            or result.exit_code != int(bool(expected))):
        raise RuntimeError(f"Unexpected result for {name}")
    print(name, result.exit_code, failed, result.cleanup_status)
PY
```

| Patch | Guest exit | Failing test | Why |
| --- | --- | --- | --- |
| `flat` | 1 | `test_free_shipping` | The extra 3 turns a free-shipping total of 12 into 15. |
| `actual` | 0 | None | Shipping of 0 gives 12 and shipping of 3 gives 15. |

Choose `actual` for these cases. The original checkout is untouched. For a stronger test, add the same third assertion to both copies with shipping of 8 and an expected total of 20. Update the expected test count and failing names before evaluating the new run IDs.

## Recover or clean up

For a slow run, use `boxmyagent status` with the saved ID. If one report has already downloaded, read it from `flat-report` or `actual-report`. Use a new output directory for another download. An unknown outcome needs [reconciliation](troubleshooting.md) before a retry.

Keep the reports you want and remove the printed comparison directory when finished. Both remote workspaces should already show `removed`. Continue with [TypeScript report verification](first-typescript.md) or [close the disposable controller](quickstart.md).
