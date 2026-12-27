import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { createServer, type IncomingHttpHeaders } from 'node:http';
import { syncBuiltinESMExports } from 'node:module';
import { test } from 'node:test';
import timers from 'node:timers/promises';
import { APIError, Client, Operation } from './boxmyagent.ts';

const scenarios = JSON.parse(readFileSync(new URL('../scenarios.json', import.meta.url), 'utf8'));
const records: Record<string, [number, string]> = {
  '/v1/sandboxes/dev': [200, 'sandbox'],
  '/v1/sandboxes/dev/commands': [202, 'unknown'],
  '/v1/runs': [202, 'accepted'],
  '/v1/runs/run_1': [200, 'stale'],
  '/v1/commands/cmd_1': [200, 'unknown'],
  '/v1/commands/cmd_1/output?after_seq=7': [200, 'output'],
  '/v1/sandboxes/sb_a/files?path=src%2Fx': [412, 'conflict'],
  '/v1/redirect': [307, 'conflict'],
};

test('generations, stale results, unknown commands, cursors and redirects', async t => {
  const events: {headers: IncomingHttpHeaders; body: string}[] = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    events.push({headers: req.headers, body});
    const [code, record] = records[req.url!] ?? [404, 'conflict'];
    if (code === 307) res.setHeader('Location', '/v1/sandboxes/dev');
    res.writeHead(code).end(JSON.stringify(scenarios[record]));
  });
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
  t.after(() => {server.close();});
  const a = server.address();
  assert(a && typeof a === 'object');
  const client = new Client({url: 'http://127.0.0.1:' + a.port + '/v1', apiKey: 'test'});
  const run = await client.runs.submit({sandbox_id: 'dev', argv: ['pytest'], requestKey: 'stable'});
  assert.equal(run.id, 'run_1');
  assert.deepEqual(await client.runs.get(run.id).wait(), scenarios.stale);
  assert.equal(events[1].headers['if-match'], '"4"');
  assert.equal(events[1].headers['idempotency-key'], 'stable');
  assert.equal(JSON.parse(events[1].body).sync, false);
  const command = client.command('cmd_1');
  assert.deepEqual(await command.wait(), scenarios.unknown);
  assert.deepEqual(await command.output(7), scenarios.output);
  assert.equal(events[2].headers['x-boxmyagent-wait-ms'], '200');
  assert.equal(events[3].headers['x-boxmyagent-wait-ms'], '200');
  assert.equal(events[4].headers['x-boxmyagent-wait-ms'], undefined);
  await assert.rejects(client.writeFile('dev', 'src/x', Buffer.from('abc')),
    e => e instanceof APIError && e.code === 'generation_changed' && !!e.requestKey);
  assert.equal(events[6].body, 'abc');
  await assert.rejects(client.request('GET', '/redirect'), APIError);
  await assert.rejects(command.wait(0), /wait expired/);
  assert.throws(() => client.sandbox('../keys'));
  assert.throws(() => new Client({url: 'http://example.com', apiKey: 'test'}));
  await assert.rejects(client.runs.submit({source: '', argv: ['true']}), /explicit path/);
  const direct = await client.exec('dev', ['true'], {wait: false, requestKey: 'retry'});
  assert.equal(direct.id, 'cmd_1');
  assert.equal(events.length, 9);
  assert.equal(events[8].headers['if-match'], undefined);
  assert.equal(events[8].headers['idempotency-key'], 'retry');
  assert(events.every(e => e.headers.authorization === 'Bearer test'));
});

test('managed sessions keep original tool outcomes and explicit GPU selection', async t => {
  const calls: {method: string; key?: string; body: Record<string, unknown>}[] = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    calls.push({method: req.method!, key: req.headers['idempotency-key'] as string, body: JSON.parse(body || '{}')});
    const replies: Record<string, [number, object]> = {
      'POST /v1/agents': [201, {id:'agent_1', version:2}],
      'GET /v1/agents/agent_1?version=2': [200, {id:'agent_1', version:2}],
      'POST /v1/sessions': [202, {id:'ses_1', state:'running'}],
      'GET /v1/sessions/ses_1': [200, {state:'idle', next_seq:4}],
      'GET /v1/sessions/ses_1/events?after_seq=2': [200, {state:'idle', next_seq:4,
        items:[{seq:3, type:'tool_result', data:{outcome:'unknown'}}]}],
      'POST /v1/sessions/ses_1/events': [200, {seq:4}],
      'DELETE /v1/sessions/ses_1': [202, {operation_id:'op_stop'}],
      'POST /v1/sandboxes': [202, {operation_id:'op_gpu'}],
    };
    const [code, result] = replies[req.method + ' ' + req.url] ?? [404, {error:{code:'not_found'}}];
    res.writeHead(code).end(JSON.stringify(result));
  });
  await new Promise<void>(resolve => server.listen(0, '127.0.0.1', resolve));
  t.after(() => {server.close();});
  const address = server.address();
  assert(address && typeof address === 'object');
  const client = new Client({url:'http://127.0.0.1:' + address.port, apiKey:'fixture-key'});
  assert.throws(() => client.sessions.get('../keys'));
  assert.throws(() => client.agents.get('agent_1', 0));
  await assert.rejects(client.create({gpu_count:-1}));
  await assert.rejects(client.runs.submit({sandbox_id:'sb_1', argv:['echo'], gpu_count:1}));
  assert.equal(calls.length, 0);
  const agent = await client.agents.create({name:'test', provider:'openai', system:'Inspect',
    model:'local', tools:['sandbox_read_file']}, 'agent');
  assert.equal((await client.agents.get(agent.id, agent.version)).version, 2);
  const config = {agent_id:agent.id, message:'test', version:agent.version, limits:{max_steps:3}};
  const first = await client.sessions.create(config, 'start');
  assert.equal(first.requestKey, 'start');
  assert.deepEqual(calls[2].body, config);
  const session = client.sessions.get(first.id);
  assert.equal((await session.wait(1000)).state, 'idle');
  const events = [];
  for await (const event of session.follow(2)) events.push(event);
  assert.deepEqual(events.map(v => v.data.outcome), ['unknown']);
  assert.equal(calls.length, 5);
  assert.throws(() => session.events(-1));
  await session.send('inspect', 'inspect');
  await session.interrupt('interrupt');
  await session.resolve('op_1', 'present', 'verified output', 'resolution');
  assert.equal((await session.terminate('stop')).id, 'op_stop');
  assert.deepEqual(calls[5].body, {message:'inspect'});
  assert.deepEqual(calls[6].body, {interrupt:true});
  assert.deepEqual(calls[7].body, {resolution:{operation_id:'op_1',decision:'present',evidence:'verified output'}});
  assert.deepEqual(calls.filter(v => v.method !== 'GET').map(v => v.key),
    ['agent', 'start', 'inspect', 'interrupt', 'resolution', 'stop']);
  assert.equal((await client.create({gpu_count:2})).id, 'op_gpu');
  assert.deepEqual(calls[9].body, {gpu_count:2});
});

test('only command and run waits request bounded server time', async t => {
  const waits: (string|null)[] = [];
  t.mock.method(globalThis, 'fetch', async (url: string, options: RequestInit) => {
    waits.push(new Headers(options.headers).get('X-Boxmyagent-Wait-Ms'));
    return Response.json({state: url.includes('/sessions/') ? 'idle' : 'succeeded'});
  });
  const options = {url:'http://127.0.0.1', apiKey:'fixture-key'};
  const client = new Client(options);
  await client.runs.get('run_1').wait();
  await client.command('cmd_1').wait(150);
  await new Client({...options, timeoutMs:120}).command('cmd_1').wait(2000);
  await client.command('cmd_1').status();
  await client.request('GET', '/runs/run_1', undefined, {timeoutMs:1000});
  await new Operation(client, 'op_1').wait();
  await client.sessions.get('ses_1').wait();
  assert.equal(waits[0], '200');
  assert(Number(waits[1]) > 0 && Number(waits[1]) < 150);
  assert(Number(waits[2]) > 0 && Number(waits[2]) < 120);
  assert.deepEqual(waits.slice(3), [null, null, null, null]);
});

test('adaptive polling counts request time and stops at the deadline', async t => {
  let now = 0;
  const sleeps: number[] = [];
  t.mock.method(performance, 'now', () => now);
  const timer = t.mock.method(timers, 'setTimeout', async (ms: number) => {
    sleeps.push(ms);
    now += ms;
  });
  syncBuiltinESMExports();
  t.after(() => {timer.mock.restore(); syncBuiltinESMExports();});
  const client = new Client({url:'http://127.0.0.1', apiKey:'fixture-key'});
  let calls = 0;
  let latency = 4;
  t.mock.method(client, 'request', async () => {
    now += latency;
    return {state: ++calls === 3 ? 'succeeded' : 'running'};
  });
  for (const handle of [client.command('cmd_1'), new Operation(client, 'op_1')]) {
    calls = sleeps.length = 0;
    assert.equal((await handle.wait(100)).state, 'succeeded');
    assert.deepEqual(sleeps, [6, 16]);
  }
  calls = sleeps.length = 0;
  await assert.rejects(client.runs.get('run_1').wait(7), /wait expired/);
  assert.equal(calls, 1);
  assert.deepEqual(sleeps, [3]);
  calls = sleeps.length = 0;
  latency = 200;
  assert.equal((await client.runs.get('run_1').wait(1000)).state, 'succeeded');
  assert.deepEqual(sleeps, []);
});
