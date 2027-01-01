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

// B-BR-EMP-648: the queue changed under the person who was deciding.
test('a refused approval reads the queue again, keeps the reason and says which company', async () => {
  let revision = 1;
  let gone = false;
  const reads = [];
  const sent = [];
  const page = await openPilots((input, init) => {
    if (input === '/v1/admin/pilots') {
      reads.push(revision);
      return jsonResponse(200, { items: gone ? [] : [{ ...waiting.items[0], revision }], more: false });
    }
    sent.push([JSON.parse(init.body).revision, init.headers['Idempotency-Key']]);
    revision += 1;
    if (sent.length > 1) gone = true;
    return sent.length < 3 ? jsonResponse(sent.length === 1 ? 409 : 404, { error: { code: sent.length === 1 ? 'organization.conflict' : 'organization.not-found', message: 'x' } }) : jsonResponse(200, {});
  });
  reasonInput(page).value = 'Conferida por telefone';
  form(page).dispatch('submit');
  await settle();
  assert.deepEqual(reads, [1, 2]);
  assert.match(page.byId('pilots-error').textContent, /^Transportes Piloto: ./);
  assert.equal(reasonInput(page).value, 'Conferida por telefone');
  form(page).dispatch('submit');
  await settle();
  assert.deepEqual(sent.map(([number]) => number), [1, 2]);
  assert.notEqual(sent[0][1], sent[1][1]);
  assert.equal(page.byId('pilots-list').children.length, 0);
  assert.match(page.byId('pilots-error').textContent, /^Transportes Piloto: ./);
});

test('a refresh in the middle does not swallow the answer of an approval', async () => {
  for (const [answer, said] of [
    [() => jsonResponse(200, {}), ['Transportes Piloto liberada. O responsável já pode concluir a configuração.', '']],
    [() => jsonResponse(403, { error: { code: 'organization.denied', message: 'x' } }), ['', /^Transportes Piloto: ./]],
  ]) {
    let release;
    const page = await openPilots((input) => (input === '/v1/admin/pilots' ? jsonResponse(200, waiting) : new Promise((resolve) => { release = () => resolve(answer()); })));
    reasonInput(page).value = 'Conferida por telefone';
    form(page).dispatch('submit');
    form(page).dispatch('submit');
    page.byId('pilots-refresh').click();
    await settle();
    assert.equal(reasonInput(page).value, 'Conferida por telefone');
    const rests = () => page.byId('pilots-list').querySelector('button').disabled;
    assert.equal(rests(), true, 'the row that was read again waits too');
    release();
    await settle();
    assert.equal(rests(), false);
    assert.equal(page.byId('pilots-status').textContent, said[0]);
    if (said[1] === '') assert.equal(page.byId('pilots-error').textContent, '');
    else assert.match(page.byId('pilots-error').textContent, said[1]);
    assert.equal(page.calls.filter(({ method, input }) => method === 'POST' && input.endsWith('/approve')).length, 1);
  }
});

test('the number in the menu follows the queue, not the empty page that is left', async () => {
  let queue = { items: [waiting.items[0], { ...waiting.items[0], organization_id: `${org.slice(0, -1)}2` }], more: false };
  const page = await openPilots((input) => {
    if (input === '/v1/admin/pilots') return jsonResponse(200, queue);
    queue = { ...queue, items: queue.items.slice(1) };
    return jsonResponse(200, {});
  });
  const badge = page.byId('count-pilots');
  assert.deepEqual([badge.hidden, badge.textContent], [false, '2 pendências']);
  page.window.popTo('/admin/accounts/');
  await settle();
  assert.deepEqual([badge.hidden, badge.textContent], [false, '2 pendências']);
  page.window.popTo(path);
  await settle();
  for (const left of [1, 0]) {
    reasonInput(page).value = 'Conferida por telefone';
    form(page).dispatch('submit');
    await settle();
    assert.equal(page.byId('pilots-list').children.length, left);
  }
  assert.equal(badge.hidden, true);
  queue = { items: waiting.items, more: true };
  page.byId('pilots-refresh').click();
  await settle();
  assert.equal(badge.hidden, true, 'one page is not the total');
});

// BO-112: the answer was lost and the person looked at another page first.
test('an approval without an answer keeps its operation when the page is left', async () => {
  const keys = [];
  const page = await openPilots((input, init) => {
    if (input === '/v1/admin/pilots') return jsonResponse(200, waiting);
    keys.push(init.headers['Idempotency-Key']);
    if (keys.length === 1) throw new TypeError('network');
    return jsonResponse(200, {});
  });
  const approve = async () => {
    reasonInput(page).value = 'Conferida por telefone';
    form(page).dispatch('submit');
    await settle();
  };
  await approve();
  page.window.popTo('/admin/accounts/');
  await settle();
  assert.equal(page.byId('pilots-error').textContent, '', 'the name of the company leaves with the page');
  page.window.popTo(path);
  await settle();
  assert.equal(reasonInput(page).value, '', 'the typed reason belongs to the open record');
  await approve();
  assert.equal(keys.length, 2);
  assert.equal(keys[0], keys[1]);
});

// BO-112 and BO-113: one command at a time, and no answer writes on a page that was left.
test('an approval on its way is not sent again after the page, and its answer waits for the page', async () => {
  for (const back of [true, false]) {
    let release;
    const page = await openPilots((input) => (input === '/v1/admin/pilots' ? jsonResponse(200, waiting) : new Promise((resolve) => { release = () => resolve(jsonResponse(200, {})); })));
    reasonInput(page).value = 'Conferida por telefone';
    form(page).dispatch('submit');
    await settle();
    page.window.popTo('/admin/accounts/');
    await settle();
    if (back) {
      page.window.popTo(path);
      await settle();
      assert.equal(page.byId('pilots-list').querySelector('button').disabled, true);
      reasonInput(page).value = 'Conferida por telefone';
      form(page).dispatch('submit');
      await settle();
    }
    assert.equal(page.calls.filter(({ input }) => input.endsWith('/approve')).length, 1);
    release();
    await settle();
    assert.equal(page.byId('pilots-list').children.length, back ? 1 : 0);
    assert.equal(page.byId('pilots-status').textContent, back ? 'Transportes Piloto liberada. O responsável já pode concluir a configuração.' : '');
  }
});

test('a refused approval writes nothing on a page that was left', async () => {
  let release;
  const page = await openPilots((input) => (input === '/v1/admin/pilots' ? jsonResponse(200, waiting) : new Promise((resolve) => { release = () => resolve(jsonResponse(409, { error: { code: 'organization.conflict', message: 'x' } })); })));
  reasonInput(page).value = 'Conferida por telefone';
  form(page).dispatch('submit');
  await settle();
  page.window.popTo('/admin/accounts/');
  await settle();
  const reads = page.calls.filter(({ input }) => input === '/v1/admin/pilots').length;
  release();
  await settle();
  assert.equal(page.byId('pilots-error').textContent, '');
  assert.equal(page.byId('pilots-list').children.length, 0);
  assert.equal(page.calls.filter(({ input }) => input === '/v1/admin/pilots').length, reads);
});
