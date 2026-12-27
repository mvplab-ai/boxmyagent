# BoxMyAgent for Node.js

Test coding agents’ patches on your own Linux controller. Save the run IDs and retrieve each test report after its workspace is removed.

## Install

Use Node.js 22.18 or newer with ES modules. The package includes JavaScript and TypeScript declarations and has no runtime dependencies.

```sh
npm install boxmyagent@0.1.0-alpha.6
```

For TypeScript, use Node type declarations matching your Node version. If your project specifies a `types` list, include `node`.

## Inspect a run

Set `BOXMYAGENT_URL` to your [controller origin](https://boxmyagent.com/docs/self-host/) and supply `BOXMYAGENT_API_KEY` through your secret manager. Use HTTPS for remote controllers. Set `RUN_ID` to an accepted run you have permission to read. Save this as `inspect.mjs` and run `node inspect.mjs`.

```js
import { Client } from 'boxmyagent';

const client = new Client();
const run = client.runs.get(process.env.RUN_ID);
const result = await run.status();
console.log(result.state, result.exit_code, result.artifact_status);
```

The SDK can read remote results directly. A failed test can still have a saved report. A missing exit status needs investigation before you retry.

## Submit a checkout and download reports

[Install the matching CLI](https://boxmyagent.com/docs/install/) for checkout submission and artifact downloads. Keep it on your PATH or pass an absolute path in `new Client({cli: '/path/to/boxmyagent'})`. Use a trusted sample project with a Python guest, a `run_tests.py` script and a fresh output directory.

```js
import { Client } from 'boxmyagent';

const client = new Client();
const run = await client.runs.submit({
  source: './cart',
  argv: ['python3', '-B', 'run_tests.py'],
  collect: ['reports/tests.xml'],
});
console.log('Save this run ID', run.id);
const result = await run.wait(90_000);
if (result.artifact_status === 'saved') {
  await run.artifacts.download('./cart-results');
}
console.log(result.state, result.exit_code, result.cleanup_status);
```

The client wait is in milliseconds. If it expires, inspect the original ID before submitting again. A separately running controller can keep working after you disconnect.

[TypeScript guide](https://boxmyagent.com/docs/typescript/) · [Cart example](https://boxmyagent.com/docs/compare-runs/) · [Recovery](https://boxmyagent.com/docs/troubleshooting/) · [Contribute](https://github.com/mvplab-ai/boxmyagent/blob/main/CONTRIBUTING.md)

Licensed under Apache-2.0.
