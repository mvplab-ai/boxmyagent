# Verify a patch with TypeScript

Test a one-line fix in a temporary checkout, verify the downloaded report against its recorded SHA-256 digest, and confirm that the original source stayed unchanged.

## Check your setup

Use the [quickstart](quickstart.md) to start a controller with a Python 3 guest. Return to the repository root with `cd "$CART_ROOT"` if you followed it in this shell. Use the original, unfixed `examples/first-run` sample.

You need Node.js 22.18 or newer with native TypeScript support, a matching `boxmyagent` executable, and project permissions for read, create, upload, exec and export. Set `BOXMYAGENT_URL` and provide `BOXMYAGENT_API_KEY` through the client environment. Use HTTPS outside loopback. The [installation guide](install.md) covers client trust settings.

```sh
node --version
boxmyagent doctor
umask 077
```

## Patch a copy and submit it

Save this as `verify-cart.mts` at the kit or repository root. The `.mts` extension selects ES module loading so Node can use top-level `await`. This example uses the bundled client. If you [installed the npm package](install.md#typescript-from-npm) in your project, replace the final import with `import { Client } from 'boxmyagent';` and keep the same `examples/first-run` directory in your working directory.

```ts
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { cp, mkdtemp, readFile, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Client } from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const original = 'examples/first-run';
const file = 'tests/test_total.py';
const before = await readFile(join(original, file), 'utf8');
assert.match(before, /^    return sum\(prices\)$/m);

const work = await mkdtemp(join(tmpdir(), 'cart-review-'));
console.log('Review directory', work);
const source = join(work, 'source');
await cp(original, source, { recursive: true });
await writeFile(join(source, file),
  before.replace('return sum(prices)', 'return sum(prices) + shipping'));

const run = await client.runs.submit({
  source,
  argv: ['python3', '-B', 'run_tests.py'],
  collect: ['reports/tests.xml'],
  exact: true,
  timeout: 30,
});
console.log('Run', run.id);
const result = await run.wait(90_000);
assert.equal(result.state, 'succeeded');
assert.equal(result.exit_code, 0);
assert.equal(result.cleanup_status, 'removed');

const reports = await run.artifacts.list();
const report = reports.find(item => item.path === 'reports/tests.xml');
assert.ok(report, 'Missing XML report');
const out = join(work, 'download');
await run.artifacts.download(out);
const xml = await readFile(join(out, report.path));
assert.equal(createHash('sha256').update(xml).digest('hex'), report.hash);
assert.match(xml.toString('utf8'), /tests="2"/);
assert.match(xml.toString('utf8'), /failures="0"/);
assert.equal(await readFile(join(original, file), 'utf8'), before);
console.log('Two tests passed. Report verified. Original unchanged.');
```

```sh
node verify-cart.mts
```

## Read the evidence

The script prints a temporary directory and a `run_` ID. Save both if a check fails. On success, the final line reads `Two tests passed. Report verified. Original unchanged.`

| Check | What it establishes |
| --- | --- |
| `result.exit_code` | The guest accepted the modified file and the test command exited successfully. |
| `result.cleanup_status` | The disposable sandbox was removed. The downloaded report remains local. |
| `report.hash` | The bytes on your machine match the report recorded by the controller. |
| Original file comparison | The proposed edit still exists only in the temporary copy. |

The two XML checks use the fixed format emitted by the sample runner. Use a proper XML parser for reports from other tools.

## If the script stops

An assertion before `Run` usually means the source already contains a fix or the checkout path is wrong. If an ID was printed, use `boxmyagent status` with that ID. A timeout from `wait(90_000)` ends the client's wait after 90 seconds. The guest's `timeout` is measured in seconds.

Use the [TypeScript SDK](typescript.md) to reattach with `client.runs.get(id)`. Inspect the downloaded XML before removing the printed review directory and `verify-cart.mts`. The [comparison tutorial](compare-runs.md) tests this patch against a plausible alternative. When finished, follow the [quickstart cleanup steps](quickstart.md).
