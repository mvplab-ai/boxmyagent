# TypeScript SDK

Use the Node client to run a checkout asynchronously, download artifacts and control an existing Linux sandbox. The client returns a handle as soon as it has a run ID, so another process can pick up the result.

## Install the Node.js package

Use Node.js 22.18 or later in your application. The [npm build](install.md#typescript-from-npm) exports JavaScript ES modules and includes type declarations. If your TypeScript project explicitly lists `types`, include `node` and install the Node type declarations for your runtime. Check it from a directory where you installed the package.

```sh
npm install https://github.com/mvplab-ai/boxmyagent/releases/download/v0.1.0-alpha.6/boxmyagent-0.1.0-alpha.6.tgz --save-exact
```

For a health check, set `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY` in the client environment. Use HTTPS outside loopback. Save this as `health.mjs` and run `node health.mjs`.

```js
import { Client } from 'boxmyagent';

const health = await new Client().request('GET', '/health');
console.log(health.project, health.ok);
```

For the examples below, use the same package import in place of the relative `.ts` import if you installed with npm. Submitting a local checkout or downloading artifacts also requires the matching [CLI](install.md#one-line-install).

## Load the SDK from your checkout

Use Node.js 22.18 or newer with native TypeScript support. The SDK imports Node built-ins and ships in `sdk/typescript/boxmyagent.ts`. Run these examples as `.mts` files in the repository root so their relative imports resolve. No package registry install is required.

Start with a [configured controller](quickstart.md) and a project key supplied through `BOXMYAGENT_URL` and `BOXMYAGENT_API_KEY`. Use HTTPS outside loopback. For a private certificate issuer, set `NODE_EXTRA_CA_CERTS` to the trusted CA bundle before starting Node and [configure trust for the CLI](install.md) separately. Local checkout submissions and artifact downloads also require the [CLI](cli.md). From the repository root, build the matching client if needed.

```sh
make cli
export PATH="$PWD/bin:$PATH"
node --test sdk/typescript/boxmyagent.test.ts
```

The tests use local fixtures. To check your actual project, save the following as `health.mts` and run `node health.mts`.

```ts
import { Client } from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const health = await client.request<{ ok: boolean; project: string }>('GET', '/health');
console.log(health.project, health.ok);
```

You can pass `cli` as an absolute executable path and `timeoutMs` as a request timeout to `new Client({ ... })`. Paths passed to `request` are relative to `/v1`.

## Run a checkout and read its artifacts

The following example needs a guest with Python 3 and a key with `read`, `create`, `exec`, `upload` and `export`. Save it as `cart.mts` and run `node cart.mts`.

```ts
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { Client } from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const run = await client.runs.submit({
  source: 'examples/first-run',
  argv: ['python3', '-B', 'run_tests.py'],
  exact: true,
  collect: ['reports/tests.xml'],
  timeout: 60,
});
console.log('Run ID', run.id);
const result = await client.runs.get(run.id).wait(90_000);
console.log(result.state, result.exit_code, result.artifact_status);

const reports = await run.artifacts.list();
if (!reports.some(file => file.path === 'reports/tests.xml')) {
  throw new Error('Report unavailable for ' + run.id);
}
const out = join('ts-test-results', run.id);
await run.artifacts.download(out);
console.log(await readFile(join(out, 'reports/tests.xml'), 'utf8'));
```

The sample intentionally exits with code `1` and records a shipping calculation failure. The report survives removal of the temporary workspace. Use an unused destination for a new download.

## Execute against remote files

This example uses only HTTP calls. It requires `files` and `destroy` in addition to the scopes above. Save it as `workspace.mts` and run `node workspace.mts`. Match `disk_mb` to your operator's slot size if the worker has fixed slots.

```ts
import { Client } from './sdk/typescript/boxmyagent.ts';

const client = new Client();
const created = await (await client.create({ disk_mb: 1024 })).wait(60_000);
if (created.state !== 'succeeded' || !created.sandbox_id) {
  throw new Error('Creation failed for ' + created.id);
}
const box = created.sandbox_id;
console.log('Sandbox ID', box);
try {
  await client.writeFile(box, 'message.txt', Buffer.from('hello\n'));
  const { generation } = await client.sandbox(box);
  const command = await client.exec(box, ['cat', 'message.txt'], {
    generation, wait: false,
  });
  console.log('Command ID', command.id);
  const result = await command.wait(90_000);
  let cursor = 0;
  for (const event of (await command.output(cursor)).items) {
    if (event.type === 'gap') console.warn('Output gap', event.reason);
    if (event.type === 'output') process.stdout.write(event.data ?? '');
    cursor = event.seq;
  }
  console.log('Exit code', result.exit_code, 'Last event', cursor);
} finally {
  const cleanup = await client.lifecycle(box, 'destroy');
  if ((await cleanup.wait(60_000)).state !== 'succeeded') {
    throw new Error('Check cleanup operation ' + cleanup.id);
  }
}
```

Use `client.readFile(box, path)` for raw bytes. To collect artifacts from an existing [workspace](workspaces.md), submit a run with `sandbox_id` and omit `source`, image and sync flags.

## Handle deadlines and lost connections

| Setting | Unit | Effect |
| --- | --- | --- |
| `timeout` in a command or submission | Seconds | Limits the guest command, up to 60 seconds |
| `timeoutMs` on the client | Milliseconds | Bounds a request or a CLI invocation, default 90,000 |
| `wait(90_000)` | Milliseconds | Bounds how long this caller waits |

A wait timeout does not cancel the job. Recover with `client.runs.get(runId)` or `client.command(commandId)`. Pass the last processed sequence number to `command.output(cursor)`. If you see a gap, inspect its reason before treating the transcript as complete.

An `APIError` exposes `code`, `detail`, and, when available, `requestKey` and `runId`. Keep the same key and original arguments for an identical retry. Use a new key for new work. If the outcome is unknown, inspect the original operation and its effects first. See [troubleshooting](troubleshooting.md) for interrupted uploads and [managed sessions](managed-agents.md) for model-driven tasks.
