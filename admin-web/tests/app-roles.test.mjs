import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { repeatsOperation } from './support/commands.mjs';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const ACCOUNT_A = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const ACCOUNT_B = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';

function detail(id, alias) {
  return {
    account_id: id, alias, status: 'ACTIVE', created_at: '2026-01-01T00:00:00Z',
    grants: [], paid: { state: 'NONE', valid_until: null },
  };
}

function handler(input, init) {
  if (input === '/v1/admin/session' && init.method === 'POST') {
    return jsonResponse(200, { csrf_token: 'csrf-1', expires_at: '2026-10-27T20:00:00Z' });
  }
  if (input === '/v1/admin/session') {
    return jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-10-27T20:00:00Z' });
  }
  if (input.startsWith('/v1/admin/accounts?q=')) {
    return jsonResponse(200, {
      items: [
        { account_id: ACCOUNT_A, alias: 'alpha', status: 'ACTIVE', created_at: '2026-01-01T00:00:00Z' },
        { account_id: ACCOUNT_B, alias: 'bravo', status: 'ACTIVE', created_at: '2026-01-01T00:00:00Z' },
      ],
    });
  }
  if (input === `/v1/admin/accounts/${ACCOUNT_A}`) return jsonResponse(200, detail(ACCOUNT_A, 'alpha'));
  if (input === `/v1/admin/accounts/${ACCOUNT_B}`) return jsonResponse(200, detail(ACCOUNT_B, 'bravo'));
  // An earlier server has no list of the badges: its GET is a plain 404.
  if (input.endsWith('/roles') && init.method !== 'POST') return new Response('404 page not found\n', { status: 404 });
  if (input === `/v1/admin/accounts/${ACCOUNT_A}/roles`) {
    return jsonResponse(201, {
      id: 'assignment-a', account_id: ACCOUNT_A, role: 'support_agent', label: 'Suporte A',
      state: 'ACTIVE', start_at: '2026-10-27T12:00:00Z', end_at: null, reason: '0123456789',
      created_at: '2026-10-27T12:00:00Z', revoked_at: null,
    });
  }
  return jsonResponse(404, { error: { code: 'admin.not-found', message: 'x' } });
}

async function enter(page) {
  page.byId('admin-key').value = 'right-key';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/accounts/');
  page.byId('search-q').value = 'alp';
  page.byId('search-form').dispatch('submit');
  await settle();
}

async function openAccounts(fetchHandler = handler) {
  const page = await app.mount({ fetchHandler });
  await enter(page);
  const pick = async (alias) => {
    const button = page.byId('results').querySelectorAll('button').find((b) => b.textContent.startsWith(alias));
    button.click();
    await settle();
  };
  return { page, pick };
}

async function assignRoleTo(page) {
  page.byId('role-select').value = 'support_agent';
  page.byId('role-no-end').checked = true;
  page.byId('role-reason').value = 'synthetic role reason';
  page.byId('role-form').dispatch('submit');
  await settle();
}

test('account details: a store subscription can be a trial and does not prove payment', () => {
  const shell = readFileSync(path.join(root, 'static/app/index.html'), 'utf8');
  assert.match(shell, /<dt>Assinatura na loja<\/dt>/);
  assert.doesNotMatch(shell, /<dt>Pagante<\/dt>/);
  assert.match(shell, /testes e períodos gratuitos/i);
  assert.match(shell, /não comprova pagamento/i);
});

test('account details: localize the store summary and clear the previous validity on account change', async () => {
  const until = '2027-01-17T18:00:00-03:00';
  const { page, pick } = await openAccounts((input, init) => {
    if (input === `/v1/admin/accounts/${ACCOUNT_A}`) {
      return jsonResponse(200, { ...detail(ACCOUNT_A, 'alpha'), paid: { state: 'ACTIVE', valid_until: until } });
    }
    return handler(input, init);
  });
  await pick('alpha');
  assert.equal(page.byId('detail-paid').textContent, `Ativa até ${new Date(until).toLocaleString('pt-BR')}`);
  await pick('bravo');
  assert.equal(page.byId('detail-paid').textContent, 'Sem confirmação de assinatura ativa');
});

test('account details: missing or invalid validity never implies unlimited access or exposes raw data', async () => {
  let paid;
  const { page, pick } = await openAccounts((input, init) => {
    if (input === `/v1/admin/accounts/${ACCOUNT_A}`) {
      return jsonResponse(200, { ...detail(ACCOUNT_A, 'alpha'), paid });
    }
    return handler(input, init);
  });
  for (const valid_until of [null, undefined, '', 'invalid', '2027-02-30T12:00:00Z']) {
    paid = { state: 'ACTIVE', valid_until };
    await pick('alpha');
    assert.equal(page.byId('detail-paid').textContent, 'Ativa · validade não confirmada');
  }
  for (paid of [null, undefined, { state: 'UNKNOWN', valid_until: '2027-01-17T18:00:00Z' }]) {
    await pick('alpha');
    assert.equal(page.byId('detail-paid').textContent, 'Status indisponível');
    assert.equal(page.byId('detail-error').textContent, '');
    assert.equal(page.byId('grants').textContent, 'Nenhum benefício concedido.');
  }
});

test('roles: opening another account clears the previous account role events and revoke form', async () => {
  const { page, pick } = await openAccounts();
  await pick('alpha');
  assert.equal(page.byId('detail-alias').textContent, 'alpha');
  await assignRoleTo(page);
  const events = page.byId('role-events');
  assert.match(events.textContent, /Suporte A/);
  assert.equal(events.querySelectorAll('form').length, 1, 'A has a revoke form');

  await pick('bravo');
  assert.equal(page.byId('detail-alias').textContent, 'bravo');
  assert.doesNotMatch(events.textContent, /Suporte A/, "A's assignment must not show on B");
  assert.equal(events.querySelectorAll('form').length, 0, "no revoke button for A's assignment on B");
  assert.ok(!page.calls.some((c) => c.input.includes('/role-assignments/')), 'nothing revoked');
});

test('roles: reloading the same account keeps its role events', async () => {
  const { page, pick } = await openAccounts();
  await pick('alpha');
  await assignRoleTo(page);
  await pick('alpha');
  assert.match(page.byId('role-events').textContent, /Suporte A/);
});

test('roles: an assignment answered after switching accounts is not shown on the new account', async () => {
  let release;
  const gate = new Promise((resolve) => { release = resolve; });
  const { page, pick } = await openAccounts(async (input, init) => {
    if (input === `/v1/admin/accounts/${ACCOUNT_A}/roles` && init.method === 'POST') await gate;
    return handler(input, init);
  });
  await pick('alpha');
  page.byId('role-select').value = 'support_agent';
  page.byId('role-no-end').checked = true;
  page.byId('role-reason').value = 'synthetic role reason';
  page.byId('role-form').dispatch('submit');
  await pick('bravo');
  assert.equal(page.byId('detail-alias').textContent, 'bravo');
  release();
  await settle();
  assert.ok(page.calls.some((c) => c.input === `/v1/admin/accounts/${ACCOUNT_A}/roles`), 'assign was sent for A');
  assert.doesNotMatch(page.byId('role-events').textContent, /Suporte A/);
  assert.equal(page.byId('role-events').querySelectorAll('form').length, 0);
});

test('roles: logging out clears the role events', async () => {
  const { page, pick } = await openAccounts();
  await pick('alpha');
  await assignRoleTo(page);
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.doesNotMatch(page.byId('role-events').textContent, /Suporte A/);
});

const REASON = 'Motivo escrito para a auditoria';
const grant = { id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', account_id: ACCOUNT_A, tier: 'CONTRIBUTOR', state: 'ACTIVE', start_at: '2026-10-27T12:00:00Z', end_at: null, reason: REASON, revoked_at: null };

// The account page with a server that keeps the grants and may lose or hold answers.
async function commands(answer = () => undefined, badges = null) {
  const sent = [];
  let lost = false;
  const account = { ...detail(ACCOUNT_A, 'alpha'), display_name: 'Alpha Example', grants: [grant] };
  const { page, pick } = await openAccounts(async (input, init) => {
    if (badges !== null && init.method !== 'POST' && input.endsWith('/roles')) return jsonResponse(200, { items: badges });
    if (init.method !== 'POST' || input === '/v1/admin/session') return input === `/v1/admin/accounts/${ACCOUNT_A}` ? jsonResponse(200, account) : handler(input, init);
    sent.push({ path: input, body: JSON.parse(init.body), key: init.headers['Idempotency-Key'] });
    if (lost) throw new TypeError('network');
    const given = await answer(input);
    if (given !== undefined) return given;
    if (input.endsWith('/revoke') && input.includes('/role-assignments/')) return jsonResponse(200, { label: 'Suporte A', state: 'REVOKED' });
    return input.endsWith('/roles') ? handler(input, init) : jsonResponse(200, {});
  });
  await pick('alpha');
  const text = (id) => page.byId(id).textContent;
  const twice = (send, reason, error) => repeatsOperation({
    sent, lose: (on) => { lost = on; }, send: async () => { send(); await settle(); }, change: () => { reason().value = `${reason().value}, de novo`; }, error: () => text(error),
  });
  return { page, pick, sent, text, twice };
}
const giveDays = (page) => {
  page.byId('grant-tier').value = 'PRO';
  page.byId('grant-mode').value = 'days';
  page.byId('grant-days').value = '30';
  page.byId('grant-reason').value = REASON;
  page.byId('grant-form').dispatch('submit');
};

// BO-112.
test('accounts: each command repeats its operation after a lost answer, and says what was done', async () => {
  const { page, sent, text, twice } = await commands();
  giveDays(page);
  await settle();
  assert.equal(text('grant-success'), 'Benefício concedido por 30 dias.');
  assert.equal(sent.length, 1);
  giveDays(page);
  await settle();
  assert.notEqual(sent[1].key, sent[0].key, 'what was done and is asked for again is a new operation');
  page.byId('grant-reason').value = REASON;
  await twice(() => page.byId('grant-form').dispatch('submit'), () => page.byId('grant-reason'), 'grant-error');
  const revoke = () => page.byId('grants').querySelector('form');
  revoke().querySelector('input').value = REASON;
  await twice(() => revoke().dispatch('submit'), () => revoke().querySelector('input'), 'revoke-grant-error');
  assert.equal(text('grant-success'), 'Benefício revogado.');
  page.byId('name-reason').value = REASON;
  await twice(() => page.byId('name-form').dispatch('submit'), () => page.byId('name-reason'), 'name-error');
  assert.match(text('name-success'), /^Nome removido/);
  page.byId('role-select').value = 'support_agent';
  page.byId('role-no-end').checked = true;
  page.byId('role-reason').value = REASON;
  await twice(() => page.byId('role-form').dispatch('submit'), () => page.byId('role-reason'), 'role-error');
  assert.equal(text('role-status'), 'Papel atribuído: Suporte A.');
  const role = page.byId('role-events').querySelector('form');
  role.querySelector('input').value = REASON;
  await twice(() => role.dispatch('submit'), () => role.querySelector('input'), 'role-error');
  assert.equal(text('role-status'), 'Papel revogado: Suporte A.');
});

test('accounts: a benefit revoked after a lost answer can be given again with the same words', async () => {
  let lost = true;
  const { page, sent } = await commands((input) => {
    if (!input.endsWith('/grants') || !lost) return undefined;
    lost = false;
    throw new TypeError('network');
  });
  giveDays(page);
  await settle();
  const revoke = page.byId('grants').querySelector('form');
  revoke.querySelector('input').value = REASON;
  revoke.dispatch('submit');
  await settle();
  giveDays(page);
  await settle();
  assert.equal(sent.length, 3);
  assert.deepEqual(sent[2].body, sent[0].body);
  assert.notEqual(sent[2].key, sent[0].key, 'the old operation would answer without giving anything');
});

test('accounts: while a benefit is on its way no other is sent, also under another account', async () => {
  let release;
  const { page, pick, sent, text } = await commands((input) => (input.endsWith('/grants') ? new Promise((resolve) => { release = () => resolve(jsonResponse(503, { error: { code: 'entitlement.unavailable', message: 'x' } })); }) : undefined));
  giveDays(page);
  giveDays(page);
  await settle();
  assert.equal(sent.length, 1);
  assert.equal(text('grant-success'), 'Enviando…');
  assert.equal(page.byId('grant-save').disabled, true);
  await pick('alpha');
  assert.equal(page.byId('grants').querySelector('button').disabled, true, 'the row that was drawn meanwhile rests too');
  await pick('bravo');
  assert.equal(page.byId('grant-save').disabled, true);
  assert.equal(text('grant-success'), '');
  release();
  await settle();
  assert.equal(page.byId('grant-save').disabled, false);
  assert.equal(text('grant-error'), '', 'the failure of alpha is not said on the form of bravo');
  assert.equal(text('detail-error'), 'Conta alpha, envio não confirmado: Serviço indisponível. Tente mais tarde.');
});

// BO-112: a click on it would do nothing, and say nothing.
test('roles: a badge drawn while another one is on its way rests too', async () => {
  let release;
  const badge = { id: 'badge-1', role: 'support_agent', label: 'Suporte A', state: 'ACTIVE', start_at: '2026-10-27T12:00:00Z', end_at: null, revoked_at: null };
  const { page, pick } = await commands(() => new Promise((resolve) => { release = () => resolve(undefined); }), [badge]);
  const presses = () => page.byId('role-events').querySelectorAll('button').map((press) => press.disabled);
  assert.deepEqual(presses(), [false]);
  await assignRoleTo(page);
  await pick('bravo');
  assert.deepEqual(presses(), [true]);
  release();
  await settle();
  assert.deepEqual(presses(), [false]);
});

test('roles: a late list of badges never shows under another account or over a newer one', async () => {
  const held = [];
  const badge = (label) => ({ id: label, role: 'support_agent', label, state: 'REVOKED', start_at: '2026-10-27T12:00:00Z', end_at: null, revoked_at: null });
  const { page, pick } = await openAccounts((input, init) => (init.method !== 'POST' && (input.endsWith('/roles') || input.endsWith(ACCOUNT_B))
    ? new Promise((resolve) => { held.push((label) => resolve(jsonResponse(200, { items: [badge(label)] }))); }) : handler(input, init)));
  const list = () => page.byId('role-events').textContent;
  await pick('alpha');
  await pick('alpha');
  held[1]('Papel novo');
  await settle();
  held[0]('Papel antigo');
  await settle();
  assert.match(list(), /^Papel novo/);
  await pick('alpha');
  await pick('bravo');
  held[2]('Papel de alpha');
  await settle();
  assert.equal(list(), 'Carregando…');
});

// B-BR-BO-113.
test('accounts: an answer to the earlier person says and empties nothing for the next one', async () => {
  const revoke = (page, list) => {
    page.byId(list).querySelector('input').value = REASON;
    page.byId(list).querySelector('form').dispatch('submit');
  };
  const badge = { id: 'badge-1', role: 'support_agent', label: 'Suporte A', state: 'ACTIVE', start_at: '2026-10-27T12:00:00Z', end_at: null, revoked_at: null };
  const send = {
    grant: giveDays,
    'grant revocation': (page) => revoke(page, 'grants'),
    name: (page) => {
      page.byId('name-reason').value = REASON;
      page.byId('name-form').dispatch('submit');
    },
    badge: (page) => void assignRoleTo(page),
    'badge revocation': (page) => revoke(page, 'role-events'),
  };
  for (const [name, run] of Object.entries(send)) {
    let release;
    const { page, pick, sent, text } = await commands(() => new Promise((resolve) => { release = () => resolve(undefined); }), [badge]);
    run(page);
    await settle();
    assert.equal(sent.length, 1, name);
    page.byId('logout-button').click();
    await settle();
    await enter(page);
    await pick('alpha');
    const reasons = ['grant-reason', 'name-reason', 'role-reason'];
    for (const id of reasons) page.byId(id).value = 'Texto da outra pessoa';
    const reads = page.calls.length;
    release();
    await settle();
    assert.deepEqual(reasons.map((id) => page.byId(id).value), reasons.map(() => 'Texto da outra pessoa'), name);
    assert.deepEqual(['grant-success', 'name-success', 'role-status', 'detail-error'].map(text), ['', '', '', ''], name);
    assert.equal(page.calls.length, reads, `${name}: nothing is read again`);
  }
});

// STF-07: what the account has or had, from the server.
test('roles: the badges of an account come with it, also when it is suspended, and only a held one is revoked', async () => {
  const badge = (n, state, more) => ({ id: `badge-${n}`, role: 'support_agent', label: `Papel ${n}`, state, start_at: '2026-10-27T12:00:00Z', end_at: null, revoked_at: null, ...more });
  let badges = [badge(1, 'ACTIVE'), badge(2, 'EXPIRED', { end_at: '2026-11-01T02:59:59Z' }), badge(3, 'REVOKED', { revoked_at: '2026-11-02T12:00:00Z' })];
  let status = 'SUSPENDED';
  let fails = false;
  const { page, pick } = await openAccounts((input, init) => {
    if (input === `/v1/admin/accounts/${ACCOUNT_A}`) return jsonResponse(200, { ...detail(ACCOUNT_A, 'alpha'), status });
    if (input.endsWith('/roles') && init.method === 'GET') return fails ? jsonResponse(503, { error: { code: 'staff.unavailable', message: 'x' } }) : jsonResponse(200, { items: input.includes(ACCOUNT_A) ? badges : [] });
    if (input.endsWith('/badge-1/revoke')) {
      badges = [badge(3, 'REVOKED'), badge(1, 'REVOKED', { revoked_at: '2026-12-01T12:00:00Z' })];
      return jsonResponse(200, { label: 'Papel 1', state: 'REVOKED' });
    }
    if (input.endsWith('/roles')) badges = [badge(4, 'ACTIVE'), ...badges];
    return handler(input, init);
  });
  const list = page.byId('role-events');
  await pick('alpha');
  assert.equal(page.byId('role-panel').hidden, false);
  assert.equal(page.byId('role-form').hidden, true, 'nothing new for a suspended account');
  // What a revocation says must not hide with that form.
  const form = /<form[^>]*id="role-form"[\s\S]*?<\/form>/.exec(readFileSync(path.join(root, 'static/app/index.html'), 'utf8'))[0];
  assert.doesNotMatch(form, /id="role-(?:status|error)"/);
  const day = (iso) => new Date(iso).toLocaleString('pt-BR');
  assert.deepEqual(list.children.map((row) => row.querySelectorAll('p').map((line) => line.textContent)), [
    [`Desde ${day('2026-10-27T12:00:00Z')} · sem data final`], [`Desde ${day('2026-10-27T12:00:00Z')} · até ${day('2026-11-01T02:59:59Z')}`],
    [`Desde ${day('2026-10-27T12:00:00Z')} · sem data final`, `Revogado em ${day('2026-11-02T12:00:00Z')}`],
  ]);
  assert.deepEqual(list.children.map((row) => row.querySelector('span').textContent), ['Ativo', 'Expirado', 'Revogado']);
  assert.deepEqual(list.children.map((row) => row.querySelector('form') !== null), [true, false, false]);
  const revoke = list.querySelector('form');
  revoke.querySelector('input').value = REASON;
  revoke.dispatch('submit');
  await settle();
  assert.equal(page.byId('role-status').textContent, 'Papel revogado: Papel 1.');
  assert.match(list.textContent, /^Papel 3.*Papel 1/);
  assert.equal(list.querySelector('form'), null);
  await pick('bravo');
  assert.equal(list.textContent, 'Nenhum papel atribuído.');
  status = 'ACTIVE';
  await pick('alpha');
  assert.equal(page.byId('role-form').hidden, false);
  await assignRoleTo(page);
  assert.equal(page.byId('role-status').textContent, 'Papel atribuído: Suporte A.');
  assert.match(list.textContent, /^Papel 4.*Papel 3/);
  fails = true;
  await pick('bravo');
  assert.equal(page.byId('role-error').textContent, 'Serviço indisponível. Tente mais tarde.');
  assert.equal(list.children.length, 0, 'a failure is no empty list');
});

// BO-47: the audit cannot be cleared, so the name does not go into it.
test('accounts: a reason that repeats the name is not sent', async () => {
  const { page, sent, text } = await commands();
  page.byId('name-reason').value = 'Ofensivo: "alpha  EXAMPLE"';
  page.byId('name-form').dispatch('submit');
  await settle();
  assert.equal(sent.length, 0);
  assert.equal(text('name-error'), 'O motivo repete o nome que vai ser removido, e a auditoria não pode ser apagada depois. Escreva de outro jeito, sem citar o nome.');
  page.byId('name-reason').value = 'O nome de alpha é ofensivo';
  page.byId('name-form').dispatch('submit');
  await settle();
  assert.equal(sent.length, 1);
});
