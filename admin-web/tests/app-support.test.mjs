import test, { after, afterEach, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const company = '7b0e2a54-0000-4000-8000-000000000314';
const otherCompany = '7b0e2a54-0000-4000-8000-000000000316';
const path = '/admin/support/';
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/;
const body = { schema_version: 1, category: 'FUEL_CARD_IMPORT', duration_minutes: 120, reason: 'CARD_IMPORT_EXCEPTIONS' };
const refuse = (status, code) => jsonResponse(status, { error: { code, message: 'Support request refused' } });
const later = (ms) => new Date(Date.now() + ms).toISOString();
let app;
let current = null;
before(() => { app = compileApp(root); });
after(() => app.cleanup());
// Leaving the view also cancels the pending end-of-window timer.
afterEach(() => { current?.window.popTo('/admin/accounts/'); current = null; });

// A synthetic server. `support` answers the two B-BR-EMP-634 commands.
async function open(support) {
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session' && init.method === 'POST') {
        return jsonResponse(200, { csrf_token: 'fixture-session', expires_at: later(3_600_000) });
      }
      if (input === '/v1/admin/session' && init.method === 'DELETE') return new Response(null, { status: 204 });
      if (input === '/v1/admin/session') {
        return jsonResponse(200, { key_fingerprint: 'fixture', expires_at: later(3_600_000) });
      }
      const key = init.headers['Idempotency-Key'];
      page_calls.push({ input, key, csrf: init.headers['X-Admin-CSRF'], body: JSON.parse(init.body) });
      return support(input, key, JSON.parse(init.body));
    },
  });
  const page_calls = [];
  page.support = page_calls;
  current = page;
  await login(page);
  return page;
}
async function login(page) {
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(path);
  assert.equal(page.byId('view-support').hidden, false);
}
async function ask(page, code = company) {
  page.byId('support-company').value = code;
  page.byId('support-request').dispatch('submit');
  await settle();
}
async function read(page) {
  page.byId('support-read').click();
  await settle();
}
const acknowledge = (key) => jsonResponse(200, { request_id: key });
const diagnostic = (request, patch = {}) => ({
  request_id: request, category: 'FUEL_CARD_IMPORT', total: 3, linked: 2, unmatched: 1, expires_at: later(7_200_000), ...patch,
});

test('BUC-EMP-345: requests one fixed scope, then reads only the approved counts with a new receipt each time', async () => {
  const page = await open((input, key, sent) => input.endsWith('/request') ? acknowledge(key) : jsonResponse(200, diagnostic(sent.request_id)));
  await ask(page, '../' + company);
  assert.match(page.byId('support-error').textContent, /código da empresa/i);
  assert.equal(page.support.length, 0);
  await ask(page, company.toUpperCase());
  const [request] = page.support;
  assert.equal(request.input, `/v1/admin/organizations/${company}/support/request`);
  assert.deepEqual(request.body, { ...body, revision: 1 });
  assert.equal(request.csrf, 'fixture-session');
  assert.match(request.key, UUID);
  assert.equal(page.byId('support-current').hidden, false);
  assert.equal(page.byId('support-reference').textContent, request.key);
  assert.equal(page.byId('support-result').hidden, true);
  await read(page);
  await read(page);
  const reads = page.support.slice(1);
  assert.equal(reads.length, 2);
  for (const call of reads) {
    assert.equal(call.input, `/v1/admin/organizations/${company}/support/read`);
    assert.deepEqual(call.body, { ...body, revision: 2, request_id: request.key });
  }
  assert.equal(new Set(page.support.map((call) => call.key)).size, 3);
  assert.equal(page.byId('support-total').textContent, '3');
  assert.equal(page.byId('support-linked').textContent, '2');
  assert.equal(page.byId('support-unmatched').textContent, '1');
  assert.equal(page.byId('support-result').hidden, false);
});

test('a lost request answer is repeated with the same reference and never opens a second request', async () => {
  let lost = true;
  const page = await open((_input, key) => {
    if (lost) { lost = false; throw new TypeError('network'); }
    return acknowledge(key);
  });
  await ask(page);
  assert.match(page.byId('support-error').textContent, /rede/i);
  assert.equal(page.byId('support-current').hidden, true);
  await ask(page);
  assert.equal(page.support.length, 2);
  assert.equal(page.support[0].key, page.support[1].key);
  // A different company is a different request.
  await ask(page, otherCompany);
  assert.notEqual(page.support[2].key, page.support[1].key);
});

test('refusal, denial, revocation and malformed counts remove any earlier result', async () => {
  let answer = (id) => jsonResponse(200, diagnostic(id));
  const page = await open((input, key, sent) => input.endsWith('/request') ? acknowledge(key) : answer(sent.request_id));
  await ask(page);
  await read(page);
  assert.equal(page.byId('support-total').textContent, '3');
  for (const next of [
    () => refuse(404, 'support.not-found'), () => refuse(409, 'support.conflict'), () => refuse(503, 'support.unavailable'),
    (id) => jsonResponse(200, diagnostic(id, { total: 4 })), (id) => jsonResponse(200, diagnostic(id, { unmatched: 0, linked: 3 })),
    () => jsonResponse(200, diagnostic(otherCompany)), (id) => jsonResponse(200, diagnostic(id, { expires_at: later(-1) })),
    (id) => jsonResponse(200, { ...diagnostic(id), amount_centavos: '97350' }),
    (id) => jsonResponse(200, diagnostic(id, { expires_at: later(3 * 3_600_000) })),
  ]) {
    answer = (id) => jsonResponse(200, diagnostic(id));
    await read(page);
    assert.equal(page.byId('support-result').hidden, false);
    answer = next;
    await read(page);
    assert.equal(page.byId('support-result').hidden, true);
    assert.equal(page.byId('support-total').textContent, '');
    assert.notEqual(page.byId('support-error').textContent, '');
  }
});

test('counts disappear at the end of the window without another request', async (t) => {
  const page = await open((input, key, sent) => input.endsWith('/request') ? acknowledge(key)
    : jsonResponse(200, diagnostic(sent.request_id, { expires_at: later(60_000) })));
  await ask(page);
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: Date.now() });
  await read(page);
  assert.equal(page.byId('support-total').textContent, '3');
  t.mock.timers.tick(60_001);
  assert.equal(page.byId('support-total').textContent, '');
  assert.equal(page.byId('support-result').hidden, true);
  assert.match(page.byId('support-status').textContent, /prazo/i);
  assert.equal(page.support.length, 2);
});

test('leaving the view, changing company, ending and signing out discard the company data and late answers', async () => {
  const answers = [];
  const page = await open((input, key, sent) => input.endsWith('/request') ? acknowledge(key)
    : new Promise((resolve) => answers.push(() => resolve(jsonResponse(200, diagnostic(sent.request_id))))));
  const gone = () => {
    assert.equal(page.byId('support-current').hidden, true);
    for (const id of ['support-reference', 'support-total', 'support-linked', 'support-unmatched', 'support-expiry', 'support-scope']) {
      assert.equal(page.byId(id).textContent, '', id);
    }
  };
  for (const leave of [
    () => { page.window.popTo('/admin/accounts/'); page.window.popTo(path); },
    () => { page.byId('support-end').click(); },
    () => { page.byId('logout-button').click(); },
  ]) {
    await ask(page);
    page.byId('support-read').click();
    await settle();
    leave();
    await settle();
    answers.pop()();
    await settle();
    gone();
    assert.equal(page.byId('support-company').value, '');
    if (page.window.location.pathname === '/admin/login/') await login(page);
  }
  // A late answer of the previous company cannot describe the next one.
  await ask(page);
  page.byId('support-read').click();
  await settle();
  await ask(page, otherCompany);
  answers.pop()();
  await settle();
  assert.equal(page.byId('support-scope').textContent, otherCompany);
  assert.equal(page.byId('support-result').hidden, true);
});

test('a replaced or expired admin session returns to the login without company data', async () => {
  let gone = false;
  const page = await open((input, key, sent) => gone ? refuse(401, 'admin.denied') : input.endsWith('/request') ? acknowledge(key) : jsonResponse(200, diagnostic(sent.request_id)));
  await ask(page);
  await read(page);
  gone = true;
  await read(page);
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.equal(page.byId('support-total').textContent, '');
  assert.equal(page.byId('support-reference').textContent, '');
});

test('a repeated click cannot spend two audited reads', async () => {
  let finish;
  const page = await open((input, key, sent) => input.endsWith('/request') ? acknowledge(key)
    : new Promise((resolve) => { finish = () => resolve(jsonResponse(200, diagnostic(sent.request_id))); }));
  await ask(page);
  page.byId('support-read').click();
  page.byId('support-read').click();
  page.byId('support-request').dispatch('submit');
  await settle();
  assert.equal(page.support.filter((call) => call.input.endsWith('/read')).length, 1);
  finish();
  await settle();
  assert.equal(page.byId('support-read').disabled, false);
});
