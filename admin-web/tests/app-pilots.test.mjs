import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const path = '/admin/pilots/';
const org = '7b0e2a54-0000-4000-8000-000000000301';
const waiting = { items: [{ organization_id: org, name: 'Transportes Piloto', revision: 1, requested_at: '2026-12-20T12:00:00Z' }], more: false };
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

async function openPilots(handler) {
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session' && init.method === 'POST') {
        return jsonResponse(200, { csrf_token: 'fixture-session', expires_at: '2026-12-21T20:00:00Z' });
      }
      if (input === '/v1/admin/session') {
        return jsonResponse(200, { key_fingerprint: 'fixture', expires_at: '2026-12-21T20:00:00Z' });
      }
      return handler(input, init);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(path);
  await settle();
  assert.equal(page.byId('view-pilots').hidden, false);
  return page;
}
const form = (page) => page.byId('pilots-list').children[0].children[2];
const reasonInput = (page) => form(page).children[0].children[0];

test('the queue shows name, date and reference, and an approval leaves it empty', async () => {
  const sent = [];
  let approved = false;
  const page = await openPilots((input, init) => {
    if (input === '/v1/admin/pilots') return jsonResponse(200, approved ? { items: [], more: false } : waiting);
    sent.push([input, init]);
    approved = true;
    return jsonResponse(200, { organization_id: org, approved: true, capability_revision: 1 });
  });
  const [title, facts] = page.byId('pilots-list').children[0].children;
  assert.equal(title.textContent, 'Transportes Piloto');
  assert.match(facts.textContent, new RegExp(org));
  reasonInput(page).value = 'Conferida por telefone';
  form(page).dispatch('submit');
  await settle();
  assert.equal(sent.length, 1);
  assert.equal(sent[0][0], `/v1/admin/organizations/${org}/approve`);
  assert.deepEqual(JSON.parse(sent[0][1].body), { schema_version: 1, revision: 1, reason: 'Conferida por telefone' });
  assert.equal(sent[0][1].headers['X-Admin-CSRF'], 'fixture-session');
  assert.equal(page.byId('pilots-list').children.length, 0);
  assert.match(page.byId('pilots-status').textContent, /Transportes Piloto liberada.*Nenhuma empresa/);
});

test('a short reason sends nothing and a lost answer repeats the operation', async () => {
  const keys = [];
  const page = await openPilots((input, init) => {
    if (input === '/v1/admin/pilots') return jsonResponse(200, waiting);
    keys.push(init.headers['Idempotency-Key']);
    if (keys.length === 1) throw new TypeError('network');
    return jsonResponse(409, { error: { code: 'organization.conflict', message: 'x' } });
  });
  reasonInput(page).value = 'ok';
  form(page).dispatch('submit');
  await settle();
  assert.equal(keys.length, 0);
  assert.match(page.byId('pilots-error').textContent, /10 a 500/);
  reasonInput(page).value = 'Conferida por telefone';
  form(page).dispatch('submit');
  await settle();
  form(page).dispatch('submit');
  await settle();
  assert.equal(keys.length, 2);
  assert.equal(keys[0], keys[1]);
  assert.notEqual(page.byId('pilots-error').textContent, '');
});

test('an unexpected answer shows nothing and leaving the view clears the list', async () => {
  let body = { items: [{ organization_id: 'x', name: 'Outra', revision: 1, requested_at: 'ontem' }], more: false };
  const page = await openPilots(() => jsonResponse(200, body));
  assert.equal(page.byId('pilots-list').children.length, 0);
  assert.notEqual(page.byId('pilots-error').textContent, '');
  body = waiting;
  page.byId('pilots-refresh').dispatch('click');
  await settle();
  assert.equal(page.byId('pilots-list').children.length, 1);
  page.window.popTo('/admin/accounts/');
  await settle();
  assert.equal(page.byId('pilots-list').children.length, 0);
});
