import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

let app;
before(() => { app = compileApp(fileURLToPath(new URL('..', import.meta.url))); });
after(() => app.cleanup());

const report = {
  generated_at: '2026-12-18T12:00:00Z', accounts_total: 1896, pauta_active: 2, play_last_day: '2026-12-17',
  days: [
    { day: '2026-12-18', visits: 23, play_clicks: 5, play_installs: null, checkouts: 3, editions: 0, requests: 200, errors_5xx: 1 },
    { day: '2026-12-17', visits: 1234, play_clicks: 4, play_installs: 2, checkouts: 0, editions: 6, requests: 0, errors_5xx: 0 },
  ],
  pages: [{ page: 'guide', visits: 15, play_clicks: 3 }],
  regions: [{ region: 'MT', visits: 17, accounts: 1, requests: 33 }, { region: 'unknown', visits: 6, accounts: 0, requests: 5 }],
  health: { database: true, schema: false, pool_total: 3, pool_busy: 1, survey_end: '', pending_jobs: 3, failed_jobs: 2 },
};
const usage = { active_paid_accounts: 5, days: [{ day: '2026-12-18', accounts_created: 4, price_reads: 9 }] };
const id = '00000000-0000-4000-8000-00000000000a';
const other = '00000000-0000-4000-8000-00000000000b';
const item = { account_id: id, alias: 'alpha', status: 'active', granted: false, paid: true, created_at: '2026-12-16T12:00:00Z' };
const second = { ...item, account_id: other, alias: 'bravo' };
async function login(handler) {
  const page = await app.mount({ fetchHandler(input, init) {
    if (input === '/v1/admin/session') return jsonResponse(200, { csrf_token: 'csrf-test', key_fingerprint: 'test', expires_at: '2026-12-20T12:00:00Z' });
    return handler(input, init);
  } });
  page.byId('admin-key').value = 'fixture';
  page.byId('login-form').dispatch('submit');
  await settle();
  return page;
}

test('the owner indicators separates clicks, reported installs and incomplete coverage, and clears sensitive data on exit', async () => {
  const page = await login((url) => jsonResponse(200, url.includes('/usage?') ? usage : report));
  page.window.popTo('/admin/indicators/');
  await settle();
  const read = (key) => page.byId('indicators-' + key).textContent;
  assert.equal(read('visits'), '1.257');
  assert.equal(read('clicks'), '9');
  assert.equal(read('installs'), '2');
  assert.match(read('coverage'), /1 de 2/);
  assert.equal(read('new'), '4');
  assert.match(read('regions'), /MT/);
  assert.match(read('regions'), /Sem identificação/);
  assert.match(read('pages'), /Guias/);
  assert.match(read('schema'), /Divergente/);
  assert.match(read('daily'), /—/);
  page.window.popTo('/admin/accounts/');
  assert.equal(read('daily'), '');
  assert.equal(read('regions'), '');
  assert.equal(read('visits'), '—');
});

test('the owner indicators preserves true zero and missing data, rejects stale windows and clears on errors', async () => {
  let resolve;
  const late = new Promise((r) => { resolve = r; });
  const page = await login(async (url) => {
    if (url.includes('/usage?')) return jsonResponse(503, {});
    if (url.includes('days=30')) return late;
    if (url.includes('days=7')) return jsonResponse(200, { ...report, days: [{ ...report.days[0], visits: 0 }] });
    return jsonResponse(503, {});
  });
  page.window.popTo('/admin/indicators/');
  await settle();
  const pick = page.byId('indicators-days');
  pick.value = '7';
  pick.dispatch('change');
  await settle();
  resolve(jsonResponse(200, report));
  await settle();
  assert.equal(page.byId('indicators-visits').textContent, '0');
  assert.equal(page.byId('indicators-installs').textContent, '—');
  assert.equal(page.byId('indicators-new').textContent, '—');
  assert.notEqual(page.byId('indicators-error').textContent, '');
  pick.value = '90';
  pick.dispatch('change');
  await settle();
  assert.equal(page.byId('indicators-visits').textContent, '—');
  assert.equal(page.byId('indicators-daily').textContent, '');
  assert.notEqual(page.byId('indicators-error').textContent, '');
});

test('all accounts use cursor pagination bound to filters, switching clears data and ignores old detail', async () => {
  let release;
  const late = new Promise((r) => { release = r; });
  const urls = [];
  const page = await login((url) => {
    urls.push(url);
    if (url.endsWith(id)) return late;
    if (url.endsWith(other)) return jsonResponse(200, { ...second, grants: [] });
    return jsonResponse(200, { items: [item, second], next_cursor: url.includes('cursor=') ? '' : 'abc+/=' });
  });
  page.byId('account-status').value = 'active';
  page.byId('account-access').value = 'paid';
  page.byId('search-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('results').children.length, 2);
  page.byId('account-next').click();
  await settle();
  assert.match(urls[1], /status=active&access=paid.*cursor=abc%2B%2F%3D/);
  assert.ok(page.byId('account-next').hidden);
  page.byId('account-prev').click();
  await settle();
  assert.equal(urls[2], urls[0]);
  const buttons = page.byId('results').querySelectorAll('button');
  buttons[0].click();
  buttons[1].click();
  await settle();
  release(jsonResponse(200, { ...item, grants: [] }));
  await settle();
  assert.equal(page.byId('detail-alias').textContent, 'bravo');
  page.window.popTo('/admin/login/');
  assert.equal(page.byId('results').children.length, 0);
  assert.equal(page.byId('detail-alias').textContent, '—');
});

test('Premium duration validates, confirms replacement, deduplicates clicks, refreshes history and revokes only the chosen grant', async () => {
  const mutations = [];
  const grant = { id: other, state: 'ACTIVE', tier: 'PRO', start_at: '2026-12-19T12:00:00Z', end_at: null, reason: 'Synthetic grant history' };
  const page = await login((url, init) => {
    if (init.method === 'POST') {
      mutations.push([url, JSON.parse(init.body)]);
      return jsonResponse(200, {});
    }
    return jsonResponse(200, url.endsWith(id) ? { ...item, grants: [grant] } : { items: [item] });
  });
  page.byId('search-form').dispatch('submit');
  await settle();
  page.byId('results').querySelector('button').click();
  await settle();
  assert.match(page.byId('grants').textContent, /Synthetic grant history/);
  const days = page.byId('grant-days');
  page.byId('grant-tier').value = 'PRO';
  page.byId('grant-mode').value = 'days';
  page.byId('grant-reason').value = 'Synthetic promotion';
  for (const value of ['0', '1.5', '1826', '']) {
    days.value = value;
    page.byId('grant-form').dispatch('submit');
  }
  days.value = '30';
  page.byId('grant-form').dispatch('submit');
  await settle();
  assert.equal(mutations.length, 0);
  page.byId('grant-replace').checked = true;
  page.byId('grant-form').dispatch('submit');
  page.byId('grant-form').dispatch('submit');
  await settle();
  assert.deepEqual(mutations, [[`/v1/admin/accounts/${id}/grants`, { tier: 'PRO', days: 30, reason: 'Synthetic promotion', replace: true, replace_id: other }]]);
  const form = page.byId('grants').querySelector('form');
  form.querySelector('input').value = 'Synthetic revoke';
  form.dispatch('submit');
  await settle();
  assert.deepEqual(mutations[1], [`/v1/admin/grants/${other}/revoke`, { reason: 'Synthetic revoke' }]);
});


test('ended grants stay in history without blocking a new duration or offering a stale revocation', async () => {
  const changes = [];
  const expired = { id: other, tier: 'PRO', state: 'ACTIVE', start_at: '2020-01-01T00:00:00Z', end_at: '2020-01-02T00:00:00Z', reason: 'Earlier promotion' };
  const page = await login((url, init) => {
    if (init.method === 'POST') {
      changes.push(JSON.parse(init.body));
      return jsonResponse(200, {});
    }
    return jsonResponse(200, url.endsWith(id) ? { ...item, grants: [expired] } : { items: [item] });
  });
  page.byId('account-all').click();
  await settle();
  page.byId('results').querySelector('button').click();
  await settle();
  assert.match(page.byId('grants').textContent, /Expirado/);
  assert.equal(page.byId('grants').querySelector('form'), null);
  page.byId('grant-reason').value = 'New duration test';
  page.byId('grant-days').value = '1825';
  page.byId('grant-form').dispatch('submit');
  await settle();
  assert.deepEqual(changes, [{ tier: 'PRO', days: 1825, reason: 'New duration test', replace: false }]);
});

test('a grant reply cannot replace the detail of a newly selected account', async () => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const page = await login((url, init) => {
    if (init.method === 'POST') return gate;
    if (url.endsWith(id)) return jsonResponse(200, { ...item, grants: [] });
    if (url.endsWith(other)) return jsonResponse(200, { ...second, grants: [] });
    return jsonResponse(200, { items: [item, second] });
  });
  page.byId('account-all').click();
  await settle();
  const buttons = page.byId('results').querySelectorAll('button');
  buttons[0].click();
  await settle();
  page.byId('grant-reason').value = 'One account only';
  page.byId('grant-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('grant-save').disabled, true);
  buttons[1].click();
  await settle();
  release(jsonResponse(200, {}));
  await settle();
  assert.equal(page.byId('detail-alias').textContent, 'bravo');
  assert.equal(page.byId('grant-success').textContent, '');
  assert.equal(page.byId('grant-reason').value, '');
  assert.equal(page.byId('grant-save').disabled, false);
});
