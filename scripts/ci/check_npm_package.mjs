// Run after npm ci in sdk/typescript. Only the verified tarball goes to a registry.
import assert from 'node:assert/strict';
import {execFileSync} from 'node:child_process';
import {mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync} from 'node:fs';
import {tmpdir} from 'node:os';
import {join, resolve} from 'node:path';
import {fileURLToPath} from 'node:url';

const sdk = fileURLToPath(new URL('../../sdk/typescript/', import.meta.url));
const output = resolve(process.argv[2] ?? join(sdk, '../../dist/npm'));
const pkg = JSON.parse(readFileSync(join(sdk, 'package.json'), 'utf8'));
assert.equal(pkg.name, 'boxmyagent');
assert.ok(!pkg.private && pkg.publishConfig?.access === 'public');
if (process.argv[3]) assert.equal(pkg.version, process.argv[3].replace(/^v/, ''));
assert.deepEqual(Object.keys(pkg.dependencies ?? {}), []);
mkdirSync(output, {recursive: true});
execFileSync('npm', ['run', 'build'], {cwd: sdk, stdio: 'inherit'});
const [packed] = JSON.parse(execFileSync('npm', [
  'pack', '--json', '--ignore-scripts', '--pack-destination', output,
], {cwd: sdk, encoding: 'utf8'}));
assert.equal(packed.filename, `boxmyagent-${pkg.version}.tgz`);
assert.deepEqual(packed.files.map(f => f.path).sort(), [
  'LICENSE', 'README.md', 'dist/boxmyagent.d.ts', 'dist/boxmyagent.js', 'package.json',
]);

const consumer = mkdtempSync(join(tmpdir(), 'boxmyagent-consumer-'));
try {
  writeFileSync(join(consumer, 'package.json'), '{"private":true,"type":"module"}\n');
  execFileSync('npm', [
    'install', '--offline', '--ignore-scripts', '--no-save', '--no-audit', '--no-fund',
    join(output, packed.filename),
  ], {cwd: consumer, stdio: 'inherit'});
  assert.deepEqual(readFileSync(join(consumer, 'node_modules/boxmyagent/LICENSE')),
    readFileSync(join(sdk, '../../LICENSE')));
  const check = `
    import {Client, APIError, Run} from 'boxmyagent';
    const client = new Client({url: 'http://127.0.0.1:8787', apiKey: 'fixture'});
    const run = client.runs.get('run_example');
    if (!(run instanceof Run) || run.id !== 'run_example' || typeof APIError !== 'function')
      throw new Error('invalid boxmyagent exports');
  `;
  writeFileSync(join(consumer, 'consumer.mjs'), check);
  execFileSync(process.execPath, ['consumer.mjs'], {cwd: consumer, stdio: 'inherit'});
  writeFileSync(join(consumer, 'consumer.mts'), check + `
    import type {Result} from 'boxmyagent';
    const result: Promise<Result> = run.wait(1000);
    // @ts-expect-error a numeric ID is not a valid run ID
    client.runs.get(123);
  `);
  execFileSync(join(sdk, 'node_modules/.bin/tsc'), [
    '--noEmit', '--strict', '--target', 'ES2022', '--module', 'NodeNext',
    '--typeRoots', join(sdk, 'node_modules/@types'), '--types', 'node', 'consumer.mts',
  ], {cwd: consumer, stdio: 'inherit'});
  console.log('PASS offline install, ESM exports, declarations and file list:', packed.filename);
} finally {
  rmSync(consumer, {recursive: true, force: true});
}
