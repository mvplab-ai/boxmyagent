/** Run with the disposable managed-session fixture and its local model stub. */
import assert from 'node:assert/strict';
import { Client } from './boxmyagent.ts';

assert(['127.0.0.1', '[::1]', 'localhost'].includes(new URL(process.env.BOXMYAGENT_URL!).hostname),
  'use the disposable loopback controller');
const client = new Client();
const agent = await client.agents.create({name:'ts-proof', provider:'openai', model:'fixture',
  system:'Run the proof.', tools:['sandbox_run']});
assert.deepEqual((await client.agents.get(agent.id, agent.version)).tools, ['sandbox_run']);
const active = await client.sessions.create({agent_id:agent.id, message:'proof', version:agent.version});
const session = client.sessions.get(active.id);
try {
  const status = await session.wait(45_000);
  assert.equal(status.state, 'idle');
  assert(status.sandbox_id);
  const events = (await session.events()).items;
  assert.deepEqual(events.map(e => e.seq), Array.from({length:status.next_seq - 1}, (_, i) => i + 1));
  const tools = events.filter(e => e.type === 'tool_result');
  assert.equal(tools.length, 1);
  assert.match(String(tools[0].data.output), /proof-from-sandbox/);
  let verified = false;
  for await (const event of session.follow(tools[0].seq)) {
    if (event.type === 'assistant' && String(event.data.message).includes('verified proof-from-sandbox')) {
      verified = true;
    }
  }
  assert(verified);
} finally {
  const cleanup = await session.terminate();
  assert.equal((await cleanup.wait(30_000)).state, 'succeeded');
  assert.equal((await session.wait(5_000)).state, 'terminated');
}
console.log('PASS TypeScript managed session, tool output, cursor and termination');
