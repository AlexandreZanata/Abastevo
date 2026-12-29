import assert from 'node:assert/strict';
import fs from 'node:fs';
import test from 'node:test';
import vm from 'node:vm';

const script = fs.readFileSync(new URL('../static/assets/playground.js', import.meta.url), 'utf8');
const stationID = '00000000-0000-4000-8000-000000000101';
const stationPath = '/v1/data/sandbox/stations';
const fixture = { sandbox: true, items: [{ station_id: stationID }] };

function page(reply = () => Response.json(fixture)) {
  const nodes = new Map();
  const get = (id) => {
    if (!nodes.has(id)) nodes.set(id, {
      value: '', textContent: '', hidden: false, disabled: false,
      addEventListener(type, fn) { this[type] = fn; },
      setAttribute(key, value) { this[key] = value; },
      removeAttribute(key) { delete this[key]; },
      focus() { this.focused = true; },
    });
    return nodes.get(id);
  };
  const route = get('pg-endpoint');
  const param = get('pg-param');
  route.value = 'stations';
  const calls = [];
  const fetch = async (url, options) => { calls.push({ url, ...options }); return reply(); };
  vm.runInNewContext(script, { document: { getElementById: get }, fetch, performance, AbortSignal });
  return {
    route, param, calls, button: get('pg-run'), out: get('pg-output'), status: get('pg-meta'), preview: get('pg-request'),
    scope: get('pg-scope'),
    select(value) { route.value = value; route.change(); },
    run() { return get('pg-run').click(); },
  };
}

test('the matching authenticated operation recommends only the scopes the data handler accepts', () => {
  const p = page();
  const handler = fs.readFileSync(new URL('../../backend/internal/modules/commercialapi/adapters/http/data.go', import.meta.url), 'utf8');
  for (const [option, path, scopes] of [
    ['stations', '/v1/data/stations', ['stations']],
    ['prices', '/v1/data/stations/{station_id}/prices', ['prices']],
    ['benchmark', '/v1/data/benchmarks/states/{uf}', ['prices', 'regional']],
  ]) {
    const route = handler.split('\n').find(line => line.includes(`r.Get("${path}",`));
    assert.deepEqual([...route.matchAll(/domain\.Scope(\w+)/g)].map(([, name]) => name.toLowerCase()), scopes);
    p.select(option);
    assert.deepEqual(p.scope.textContent.match(/\w+\.read/g), scopes.map(scope => scope + '.read'));
    if (option === 'benchmark') assert.match(p.scope.textContent, /prices\.read ou regional\.read/);
  }
  assert.equal(p.calls.length, 0);
});

test('sandbox previews the three GET paths locally, sends no credentials and clears stale results', async () => {
  const p = page();
  for (const [option, path] of [
    ['stations', stationPath], ['prices', stationPath + '/' + stationID + '/prices'],
    ['benchmark', '/v1/data/sandbox/benchmarks/states/SP'],
  ]) {
    const before = p.calls.length;
    p.select(option);
    assert.ok(p.preview.textContent.includes(path));
    assert.equal(p.calls.length, before);
    assert.doesNotMatch(p.out.textContent, /station_id/);
    await p.run();
    assert.deepEqual(JSON.parse(p.out.textContent), fixture);
    assert.equal(p.calls.length, before + 1);
    const call = p.calls.at(-1);
    assert.equal(call.url, path);
    assert.equal(call.credentials, 'omit');
    assert.equal(call.cache, 'no-store');
    assert.equal(call.redirect, 'error');
    assert.equal(call.referrerPolicy, 'no-referrer');
    assert.equal(call.headers, undefined);
    assert.ok(call.signal instanceof AbortSignal);
  }
  assert.doesNotMatch(script, /localStorage|sessionStorage|document\.cookie|innerHTML|console\.|ABASTEVO_API_KEY/);
});

test('invalid input stays in the form, a corrected UF replaces the previous result', async () => {
  const p = page();
  for (const option of ['prices', 'benchmark']) {
    p.select(option);
    p.param.value = 'private-text';
    await p.run();
    assert.equal(p.calls.length, 0);
    assert.equal(p.param['aria-invalid'], 'true');
    assert.doesNotMatch(p.status.textContent + p.preview.textContent, /private-text/);
  }
  p.param.value = 'pr';
  p.param.input();
  await p.run();
  assert.equal(p.calls[0].url, '/v1/data/sandbox/benchmarks/states/PR');
  assert.ok(p.status.textContent.includes('200'));
  p.param.value = 'sp';
  p.param.input();
  assert.doesNotMatch(p.status.textContent + p.out.textContent, /200|station_id/);
});

test('the sandbox keeps one request in flight and shows the retry delay without replaying error bodies', async () => {
  let finish;
  const p = page(() => new Promise(resolve => { finish = resolve; }));
  const pending = p.run();
  assert.ok(p.button.disabled && p.route.disabled && p.param.disabled);
  await p.run();
  assert.equal(p.calls.length, 1);
  finish(new Response('private-text', { status: 429, headers: { 'Retry-After': '17' } }));
  await pending;
  assert.match(p.status.textContent, /429.*17 s/);
  assert.doesNotMatch(p.status.textContent + p.out.textContent, /private-text/);
  assert.ok(!p.button.disabled && !p.route.disabled && !p.param.disabled);
});

test('the sandbox displays only marked synthetic results and never fabricates a response', async () => {
  for (const [reply, message] of [
    [() => Response.json({ items: ['private-text'] }), /esperad/],
    [() => new Response('private-text'), /esperad/],
    [() => new Response('private-text', { status: 503 }), /503/],
    [() => { throw new Error('private-text'); }, /conexão/],
  ]) {
    const p = page(reply);
    await p.run();
    assert.match(p.status.textContent, message);
    assert.doesNotMatch(p.status.textContent + p.out.textContent, /private-text|ANPFUEL_|"sandbox"/);
    assert.ok(!p.button.disabled);
  }
});
