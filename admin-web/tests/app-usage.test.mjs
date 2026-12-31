import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const path = '/admin/usage/';
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const report = {
  time_zone: 'America/Sao_Paulo',
  active_paid_accounts: 4,
  days: [
    { day: '2026-12-18', price_reads: 1234, premium_status_checks: 80, premium_catalog_reads: 20, purchase_verifications: 3, accounts_created: 5 },
    { day: '2026-12-17', price_reads: 0, premium_status_checks: 0, premium_catalog_reads: 0, purchase_verifications: 0, accounts_created: 0 },
  ],
};

async function openUsage(handler) {
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session' && init.method === 'POST') {
        return jsonResponse(200, { csrf_token: 'fixture-session', expires_at: '2026-12-18T20:00:00Z' });
      }
      if (input === '/v1/admin/session') {
        return jsonResponse(200, { key_fingerprint: 'fixture', expires_at: '2026-12-18T20:00:00Z' });
      }
      return handler(input, init);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(path);
  await settle();
  assert.equal(page.window.location.pathname, path);
  assert.equal(page.byId('view-usage').hidden, false);
  return page;
}

function cells(page) {
  return page.byId('usage-rows').children.map((row) => row.children.map((cell) => cell.textContent));
}

test('usage view loads 30 days and renders each day as text', async () => {
  const urls = [];
  const page = await openUsage((input, init) => {
    urls.push(input);
    assert.equal(init.method, 'GET');
    return jsonResponse(200, report);
  });
  assert.deepEqual(urls, ['/v1/admin/usage?days=30']);
  assert.equal(page.byId('usage-paid').textContent, '4');
  assert.deepEqual(cells(page), [
    ['18/12/2026', '1.234', '80', '20', '3', '5'],
    ['17/12/2026', '0', '0', '0', '0', '0'],
  ]);
  assert.equal(page.byId('usage-error').textContent, '');
});

test('usage view reloads with the chosen window and ignores values outside the list', async () => {
  const urls = [];
  const page = await openUsage((input) => {
    urls.push(input);
    return jsonResponse(200, report);
  });
  page.byId('usage-days').value = '7';
  page.byId('usage-days').dispatch('change');
  await settle();
  page.byId('usage-days').value = '9999';
  page.byId('usage-days').dispatch('change');
  await settle();
  assert.deepEqual(urls, ['/v1/admin/usage?days=30', '/v1/admin/usage?days=7', '/v1/admin/usage?days=30']);
});

test('usage view shows the error and clears old rows when the report fails', async () => {
  let fail = false;
  const page = await openUsage(() => (fail
    ? jsonResponse(503, { error: { code: 'usage.unavailable', message: 'usage request refused' } })
    : jsonResponse(200, report)));
  fail = true;
  page.byId('usage-days').value = '90';
  page.byId('usage-days').dispatch('change');
  await settle();
  assert.deepEqual(cells(page), []);
  assert.equal(page.byId('usage-paid').textContent, '—');
  assert.notEqual(page.byId('usage-error').textContent, '');
});

// BO-113.
test('usage view empties when it is left, and a late answer adds no row', async () => {
  let release = null;
  const page = await openUsage(() => (release === null ? jsonResponse(200, report) : new Promise((resolve) => { release = () => resolve(jsonResponse(200, report)); })));
  assert.equal(cells(page).length, 2);
  release = () => {};
  page.byId('usage-form').dispatch('submit');
  page.window.popTo('/admin/support/');
  await settle();
  assert.deepEqual(cells(page), []);
  assert.equal(page.byId('usage-paid').textContent, '—');
  assert.equal(page.byId('usage-status').textContent, '');
  release();
  await settle();
  assert.deepEqual(cells(page), []);
});
