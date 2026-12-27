// Called by sdk/smoke.py against a disposable self-hosted project.
import assert from 'node:assert/strict';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { Client } from './boxmyagent.ts';

const client = new Client();
const tree = await mkdtemp(join(tmpdir(), 'boxmyagent-ts-'));
try {
  await writeFile(join(tree, 'fixture'), 'report from local checkout');
  await writeFile(join(tree, '.env'), 'SYNTHETIC=must-not-upload');
  for (const name of ['.agentsbx', '.boxmyagent']) {
    await mkdir(join(tree, name));
    await writeFile(join(tree, name, 'state'), 'synthetic private state');
    await writeFile(join(tree, name+'ignore'), name+'-private\n');
    await writeFile(join(tree, name+'-private'), 'synthetic excluded input');
  }
  const run = await client.runs.submit({
    source: tree, exact: true, argv: ['sh', '-c',
      'for path in .env .agentsbx .boxmyagent .agentsbx-private .boxmyagent-private; do ' +
      'test ! -e "$path" || exit 2; done; cp fixture report.txt'],
    collect: ['report.txt'],
  });
  const result = await client.runs.get(run.id).wait(60_000);
  assert.equal(result.state, 'succeeded');
  assert.equal(result.exit_code, 0);
  assert.equal((await run.artifacts.list()).length, 1);
  const out = join(tree, 'out');
  await run.artifacts.download(out);
  assert.equal(await readFile(join(out, 'report.txt'), 'utf8'), 'report from local checkout');
  assert.equal((await client.sandbox(result.sandbox_id!)).state, 'destroyed');
  console.log('TypeScript checkout, exclusions and artifact recovery after cleanup passed');
} finally {
  await rm(tree, {recursive: true, force: true});
}
