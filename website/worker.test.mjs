import { test } from 'node:test';
import assert from 'node:assert/strict';
import worker from './worker.mjs';

const origin = 'https://boxmyagent.com';
const env = {ASSETS: {fetch: async req => {
  const path = new URL(req.url).pathname;
  if (path === '/missing/index.html') return new Response('missing', {status: 404});
  return new Response(req.method === 'HEAD' ? null : path, {headers: {'Content-Type':'text/html'}});
}}};
const get = (path, headers, method = 'GET') => worker.fetch(new Request(origin + path, {headers,method}),env);

test('canonicalizes scheme, host, HTML and slashes while keeping the query', async () => {
  for (const input of ['http://www.boxmyagent.com/docs/install','https://www.boxmyagent.com/docs/install/','http://boxmyagent.com/docs/install/index.html']) {
    const res = await worker.fetch(new Request(input + '?via=cli'), env);
    assert.equal(res.status,308);
    assert.equal(res.headers.get('location'),origin+'/docs/install/?via=cli');
  }
  assert.equal((await get('/index.html')).headers.get('location'),origin+'/');
  assert.equal((await get('//another.example/path')).status,404);
});

test('offers the correct format with explicit preference and real errors', async () => {
  const md = await get('/docs/install/', {Accept:'text/markdown, text/html;q=0.5'});
  assert.equal(await md.text(),'/docs/install/index.md');
  assert.match(md.headers.get('content-type'),/^text\/markdown/);
  assert.match(md.headers.get('link'),/install\/>; rel="canonical"/);
  assert.match(md.headers.get('vary'),/Accept/);
  for (const accept of ['*/*', 'text/html,*/*;q=0.8', 'text/markdown;q=0,text/html', 'text/html,text/markdown;q=0.2']) {
    const response = await get('/', {Accept:accept});
    assert.equal(await response.text(),'/index.html');
    assert.match(response.headers.get('link'),/index.md>; rel="alternate"/);
    assert.match(response.headers.get('cache-control'),/no-transform/);
    assert.match(response.headers.get('content-security-policy'),/frame-ancestors 'none'/);
  }
  assert.equal((await get('/missing/')).status,404);
  assert.equal((await get('/v1/health',{},'POST')).status,405);
  assert.equal((await get('/v1/health')).status,404);
  assert.equal(await (await get('/',{},'HEAD')).text(),'');
  assert.match((await get('/.well-known/api-catalog')).headers.get('content-type'),/linkset\+json/);
});

test('honors byte ranges when the asset store returns the whole video', async () => {
  const store = {ASSETS:{fetch: async () => new Response('0123456789', {headers:{ETag:'"v1"'}})}};
  const request = headers => worker.fetch(new Request(origin + '/demos/cart.mp4', {headers}), store);
  for (const [range,expected,start,end] of [['2-5','2345',2,5],['-3','789',7,9],['8-','89',8,9]]) {
    const res = await request({Range:'bytes='+range});
    assert.equal(res.status,206);
    assert.equal(res.headers.get('content-range'),'bytes '+start+'-'+end+'/10');
    assert.equal(await res.text(),expected);
  }
  assert.equal((await request({Range:'bytes=12-16'})).status,416);
  assert.equal((await request({Range:'bytes=0-3','If-Range':'"old"'})).status,200);
});
