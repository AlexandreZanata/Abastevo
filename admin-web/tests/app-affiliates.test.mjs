import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const endpoint = '/v1/admin/pauta/affiliates';
const path = '/admin/affiliates/';
const partner = {
  partner_id: '20000000-0000-4000-8000-000000000001', code: 'LOCAL-7', revision: 4, active: true,
  bps: 750, checkouts: 2, via_code: 2, via_cookie: 0, invoices: 1, gross: 4990, refunded: 1901, commission: 231,
};
const result = { enabled: true, live: true, items: [partner], next: '' };
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

async function open(handler) {
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        return jsonResponse(200, { csrf_token: 'fixture-token', key_fingerprint: 'fixture', expires_at: '2026-12-21T20:00:00Z' });
      }
      return handler(input, init);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(path);
  await settle();
  assert.equal(page.byId('view-affiliates').hidden, false);
  return page;
}

test('disabled status keeps history and never offers signup or submits', async () => {
  const page = await open(() => jsonResponse(200, { ...result, enabled: false }));
  assert.match(page.byId('affiliate-status').textContent, /desativado/);
  assert.match(page.byId('affiliate-rows').textContent, /LOCAL-7/);
  assert.match(page.byId('affiliate-rows').textContent, /2,31/);
  assert.deepEqual(page.byId('affiliate-rows').firstChild.children.slice(3, 6).map(cell => cell.textContent), ['2', '0', '1']);
  assert.equal(page.byId('affiliate-form').hidden, true);
  assert.equal(page.byId('affiliate-rows').querySelector('button'), null);
  page.byId('affiliate-form').dispatch('submit');
  await settle();
  assert.equal(page.calls.filter((call) => call.input === endpoint && call.method === 'POST').length, 0);
});

test('editing binds account and revision, parses exact percent and sends guarded change', async () => {
  let sent;
  const page = await open((input, init) => {
    if (init.method === 'POST') {
      sent = init;
      return jsonResponse(200, partner);
    }
    return jsonResponse(200, result);
  });
  page.byId('affiliate-rows').querySelector('button').click();
  assert.equal(page.byId('affiliate-code').readOnly, true);
  assert.equal(page.byId('affiliate-owner').readOnly, true);
  assert.match(page.byId('affiliate-link').value, /pauta\/\?ref=LOCAL-7$/);
  page.byId('affiliate-reason').value = 'valid test change';
  page.byId('affiliate-rate').value = '7.501';
  page.byId('affiliate-form').dispatch('submit');
  assert.equal(sent, undefined);
  page.byId('affiliate-active').checked = false;
  page.byId('affiliate-rate').value = '10,50';
  page.byId('affiliate-form').dispatch('submit');
  await settle();
  assert.deepEqual(JSON.parse(sent.body), {
    code: partner.code, partner_id: partner.partner_id, active: false, revision: 4, bps: 1050, reason: 'valid test change',
  });
  assert.match(sent.headers['Idempotency-Key'], /^[0-9a-f-]{36}$/);
  assert.equal(sent.headers['X-Admin-CSRF'], 'fixture-token');
  page.window.popTo('/admin/accounts/');
  assert.equal(page.byId('affiliate-owner').value, '');
  assert.equal(page.byId('affiliate-rows').textContent, '');
});

test('page navigation, test mode and errors keep ledger contexts separate', async () => {
  const urls = [];
  const page = await open((url) => {
    urls.push(url);
    if (url.includes('false')) return jsonResponse(503, { error: { code: 'admin.unavailable' } });
    return jsonResponse(200, { ...result, next: 'LOCAL-7' });
  });
  page.byId('affiliate-next').click();
  await settle();
  page.byId('affiliate-environment').value = 'test';
  page.byId('affiliate-environment').dispatch('change');
  await settle();
  assert.deepEqual(urls, [endpoint + '?live=true', endpoint + '?live=true&after=LOCAL-7', endpoint + '?live=false']);
  assert.equal(page.byId('affiliate-form').hidden, true);
  assert.equal(page.byId('affiliate-rows').textContent, '');
  assert.notEqual(page.byId('affiliate-error').textContent, '');
});
