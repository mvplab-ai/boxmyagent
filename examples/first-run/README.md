# Find the missing shipping charge

Two items cost $5 and $7. The cart gives the right answer for free shipping, but forgets to add $3 to a paid order. Use this intentionally failing example to check that a Linux sandbox can run Python and save a test report before cleanup.

## Choose how to try it

- **Browser only.** If you have the built offline site, open its top-level `index.html` and change the shipping fee. Its download is an illustrative XML file. See [Start here](../../website/pages/start-here.md).
- **Need a controller?** The [quickstart](../../website/pages/quickstart.md) covers a disposable Mac session, a Linux development controller and an existing private service.
- **Already connected?** Use a trusted, temporary copy of this directory. The [CLI](../../website/pages/install.md) needs a disposable project and a guest with Python 3. Use `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` from a secret manager, or use `boxmyagent login --url https://your-server` with your actual trusted origin. Keep credentials outside this directory.

## Run the original code

Start in the copy containing `run_tests.py`. This example needs no Python packages. Run the commands interactively because the last command deliberately returns 1.

```sh
boxmyagent doctor
boxmyagent sync-plan
boxmyagent run --collect reports/tests.xml -- python3 -B run_tests.py
```

The free-shipping assertion passes. The paid-shipping assertion reports `12 != 15`. Keep the printed run and command IDs. The run identifies the saved files. The command identifies the process and its output.

If your approved guest already has pytest, you can instead run `boxmyagent run --collect reports -- pytest -q --junitxml=reports/tests.xml`. This is a separate submission. Its XML layout can differ from the standard-library example.

## Recover the evidence

Use the same controller and credentials. Keep a disposable demo shell open. Replace `run_ID` and `cmd_ID` with the complete IDs from the original run.

```sh
boxmyagent status run_ID
boxmyagent logs cmd_ID --follow
boxmyagent artifacts run_ID --out ./test-results
cat ./test-results/reports/tests.xml
```

The standard-library XML should contain `tests="2"` and `failures="1"`. The run can show `state` of `failed` alongside `artifact_status` of `saved` and `cleanup_status` of `removed`. If the outcome is unknown, [investigate the original run](../../website/pages/first-error.md) before starting another.

## Fix the copy and compare

Edit [tests/test_total.py](tests/test_total.py) in the temporary copy. Replace `return sum(prices)` with `return sum(prices) + shipping`. Keep both assertions unchanged. Run the original command again. Expect exit code 0 and a new run ID.

Download that second report to a fresh directory. The client refuses to overwrite an existing report. Keep the results you need before closing the temporary controller. Leave the repository's original sample unchanged so other walkthroughs still reproduce the failure.

Try the [practice problems](../../website/pages/practice.md) or [compare two proposed fixes](../../website/pages/compare-runs.md) next.
