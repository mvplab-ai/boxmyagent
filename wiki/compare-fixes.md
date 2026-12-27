# Compare two fixes after closing the client

[Developer wiki](Home.md) · [Run recovery](recover-a-run.md)

One cart test expects free shipping. The other expects a charge of 3. Two plausible patches can both fix the paid order, but only one preserves free shipping. This exercise makes the difference visible in the downloaded reports.

## Prepare the two candidates

Use a private project with a Python 3 guest and a separately running controller. Configure `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` as described in [installation](../website/pages/install.md). Keep the key outside the source tree. You need two free slots to overlap the runs. On a single-slot host, let the first run finish before submitting the second.

The Mac demo starts in a temporary sample directory. To use it, run `export BOXMYAGENT_ROOT="$PWD"` in the checkout before `make local`, then `cd "$BOXMYAGENT_ROOT"` inside the demo shell. Stay in that shell through report recovery. Closing it removes the temporary controller and its reports. Use a persistent controller to test reconnecting from a new terminal.

From the repository root, make two independent copies of the [cart example](../examples/first-run/README.md).

```sh
umask 077
trial=$(mktemp -d)
cp -R examples/first-run "$trial/a"
cp -R examples/first-run "$trial/b"
printf '%s\n' "$trial"
```

In each copy, edit only the return expression of `total` in `tests/test_total.py`.

| Candidate | New line | Expected result |
| --- | --- | --- |
| A | `return sum(prices) + 3` | Free shipping fails because the customer pays 15 instead of 12. |
| B | `return sum(prices) + shipping` | Both tests pass. |

## Submit the runs

```sh
boxmyagent doctor
boxmyagent sync-plan --source "$trial/a"
boxmyagent sync-plan --source "$trial/b"
boxmyagent run --source "$trial/a" --detach --collect reports -- python3 -B run_tests.py
boxmyagent run --source "$trial/b" --detach --collect reports -- python3 -B run_tests.py
```

Write down the two printed `run_` IDs beside A and B. Wait for each submission to return. A detached ID tells you which job to follow. It says nothing about whether the tests passed.

## Come back to the results

With a persistent controller, open a fresh terminal with the same credentials. Replace `run_A` and `run_B` with your saved IDs.

```sh
boxmyagent status run_A
boxmyagent status run_B
```

Wait for both states to finish. Check `artifact_status` and `cleanup_status` separately. With `saved` reports, use a fresh output directory for each run.

```sh
results=$(mktemp -d)
boxmyagent artifacts run_A --out "$results/a"
boxmyagent artifacts run_B --out "$results/b"
cat "$results/a/reports/tests.xml"
cat "$results/b/reports/tests.xml"
```

Both XML files should show two tests. A should have one failure and B zero. Check that both temporary workspaces were removed. If either result is uncertain, [inspect the original command](recover-a-run.md) before choosing a winner.

For a fair comparison, keep the same image, command, inputs and resource limits. Save the two IDs with the change you reviewed. Keep any raw output private.
