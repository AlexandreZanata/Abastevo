import { readFileSync } from 'node:fs';
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, FakeElement, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const id = (n) => `7b0e2a54-0000-4000-8000-00000000050${n}`;
const company = (n, changes = {}) => ({
  organization_id: id(n), name: `Transportes ${n}`, state: 'ACTIVE', suspension_reason: '', data_mode: 'PILOT', awaiting_approval: false,
  revision: 2, created_at: '2026-12-01T12:00:00Z', active_members: 12, assets_in_use: 1, ...changes,
});
const reason = 'Conferido com a empresa por telefone';
const owner = { owner: true, member_name: '', permissions: [] };
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

// Logs in and opens the companies. `list` answers each reading of the list;
// `command` answers each write.
async function open({ list, command = () => assert.fail('no command expected'), pilots = [], who = owner }) {
  const reads = [];
  const sent = [];
  const page = await app.mount({
    background: ['/v1/admin/overview'],
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        return jsonResponse(200, init.method === 'POST'
          ? { csrf_token: 'fixture-session', expires_at: '2026-12-22T20:00:00Z' }
          : { key_fingerprint: 'fixture', expires_at: '2026-12-22T20:00:00Z', ...who });
      }
      if (input === '/v1/admin/pilots') return jsonResponse(200, { items: pilots, more: false });
      if (init.method === 'POST') {
        sent.push({ path: input, body: JSON.parse(init.body), key: init.headers['Idempotency-Key'], csrf: init.headers['X-Admin-CSRF'] });
        return command(sent.length, input);
      }
      const url = new URL(input, 'https://admin.example.invalid');
      assert.equal(url.pathname, '/v1/admin/organizations');
      reads.push(Object.fromEntries(url.searchParams));
      const answer = list(reads.length);
      return answer instanceof Response ? answer : jsonResponse(200, { next_cursor: '', ...answer });
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/pilots/');
  await settle();
  assert.equal(page.byId('view-pilots').hidden, false);
  const rows = () => page.byId('companies-list').children;
  const button = (row, text) => rows()[row].querySelectorAll('button').find((b) => b.textContent === text);
  const form = (row) => rows()[row].querySelector('form');
  return { page, reads, sent, rows, button, form, status: () => page.byId('companies-status').textContent, error: () => page.byId('companies-error').textContent };
}

test('the list states the situation in words and offers only what the state accepts', async () => {
  const v = await open({ list: () => ({ items: [
    company(1, { name: '<b>Açaí</b>' }), company(2, { state: 'SUSPENDED', suspension_reason: 'TERMS', active_members: 1, assets_in_use: 30 }),
    company(3, { name: '', state: 'PENDING_SETUP', awaiting_approval: true }), company(4, { state: 'CLOSED', data_mode: 'SYNTHETIC' }),
  ] }) });
  assert.deepEqual(v.reads, [{ state: '', name: '', cursor: '' }]);
  assert.match(v.rows()[0].textContent, /^<b>Açaí<\/b> Ativa · Piloto · cadastrada em 01\/12\/2026 · 12 pessoas com acesso · 1 veículo ou equipamento em uso · código 7b0e/);
  assert.match(v.rows()[1].textContent, /Suspensa \(Termos de uso\).*1 pessoa com acesso · 30 veículos ou equipamentos em uso/);
  assert.match(v.rows()[2].textContent, /^Cadastro sem nome Em configuração.*Aguardando liberação\./);
  assert.match(v.rows()[3].textContent, /Encerrada · Demonstração/);
  const labels = (row) => v.rows()[row].querySelectorAll('button').map((b) => b.getAttribute('aria-label') ?? b.textContent);
  assert.deepEqual([0, 1, 2, 3].map(labels), [['Suspender <b>Açaí</b>'], ['Reativar Transportes 2'], ['Ir para os pedidos'], []]);
  // The frame makes the tabs; this one is of the approvals.
  const tab = v.page.byId('view-pilots').appendChild(new FakeElement('button'));
  tab.setAttribute('aria-controls', 'pilots-section');
  assert.match(readFileSync(new URL('../static/app/index.html', import.meta.url), 'utf8'), /<section[^>]* id="pilots-section"[^>]* data-tab=/, 'the frame finds it');
  const order = [];
  tab.addEventListener('click', () => order.push(FakeElement.focused));
  v.button(2, 'Ir para os pedidos').click();
  assert.equal(order.length, 1);
  assert.notEqual(order[0], v.page.byId('pilots-title'), 'a part that is still closed takes no focus');
  assert.equal(FakeElement.focused, v.page.byId('pilots-title'));
});

test('a person who may only read sees no command, here or in the approvals', async () => {
  const v = await open({
    who: { owner: false, member_name: 'Rui', permissions: ['companies.read'] },
    pilots: [{ organization_id: id(9), name: 'Piloto', revision: 1, requested_at: '2026-12-20T12:00:00Z' }],
    list: () => ({ items: [company(1), company(2, { state: 'SUSPENDED', suspension_reason: 'LEGAL' })] }),
  });
  assert.equal(v.rows().length, 2);
  assert.equal(v.page.byId('companies-list').querySelectorAll('button').length, 0);
  assert.equal(v.page.byId('pilots-list').children.length, 1);
  assert.equal(v.page.byId('pilots-list').querySelectorAll('form').length, 0);
});

test('a suspension needs a kind, a written reason and a confirmation that names the company', async () => {
  const v = await open({
    list: () => ({ items: [company(1), company(2)] }),
    command: () => jsonResponse(200, { organization_id: id(2), state: 'SUSPENDED', revision: 3, suspension_reason: 'SECURITY' }),
  });
  const asked = [];
  let answer = false;
  v.page.window.confirm = (text) => { asked.push(text); return answer; };
  v.button(0, 'Suspender').click();
  assert.ok(v.form(0));
  v.button(1, 'Suspender').click();
  assert.equal(v.form(0), null, 'only one form is open');
  assert.equal(v.button(0, 'Suspender').getAttribute('aria-expanded'), 'false');
  const form = v.form(1);
  const kind = form.querySelector('select');
  const text = form.querySelector('textarea');
  assert.equal(FakeElement.focused, kind);
  for (const control of [kind, text]) assert.ok(form.querySelectorAll('label').some((l) => l.getAttribute('for') === control.getAttribute('id')));
  form.dispatch('submit');
  assert.equal(v.error(), 'Escolha o tipo de motivo.');
  kind.value = 'SECURITY';
  text.value = 'curto';
  form.dispatch('submit');
  assert.match(v.error(), /10 a 500/);
  assert.equal(FakeElement.focused, text);
  text.value = `  ${reason}  `;
  form.dispatch('submit');
  await settle();
  assert.equal(asked.length, 1);
  assert.match(asked[0], /^Suspender Transportes 2\? .*não registram trabalho novo até a reativação/);
  assert.equal(v.sent.length, 0, 'a refused confirmation sends nothing');
  answer = true;
  form.dispatch('submit');
  form.dispatch('submit');
  await settle();
  assert.equal(v.sent.length, 1);
  assert.equal(v.sent[0].path, `/v1/admin/organizations/${id(2)}/suspend`);
  assert.deepEqual(v.sent[0].body, { schema_version: 1, revision: 2, reason_category: 'SECURITY', reason });
  assert.equal(v.sent[0].csrf, 'fixture-session');
  assert.equal(v.status(), 'Transportes 2 suspensa.');
  assert.equal(v.error(), '');
  assert.match(v.rows()[1].textContent, /Suspensa \(Segurança\)/);
  assert.equal(v.reads.length, 1, 'the row changes in its place');
  assert.equal(FakeElement.focused, v.button(1, 'Reativar'));
});

test('a reactivation names the open reason, and a lost answer repeats the operation', async () => {
  const v = await open({
    list: () => ({ items: [company(1, { state: 'SUSPENDED', suspension_reason: 'BILLING', revision: 7 })] }),
    command: (n) => {
      if (n === 1) throw new TypeError('network');
      return jsonResponse(200, { organization_id: id(1), state: 'ACTIVE', revision: 8, suspension_reason: '' });
    },
  });
  v.button(0, 'Reativar').click();
  assert.equal(v.form(0).querySelector('select'), null);
  v.form(0).querySelector('textarea').value = reason;
  v.form(0).dispatch('submit');
  await settle();
  assert.match(v.error(), /Falha de rede/);
  assert.ok(v.form(0), 'the text stays for the second attempt');
  v.form(0).dispatch('submit');
  await settle();
  assert.deepEqual(v.sent[0].body, { schema_version: 1, revision: 7, reason_category: 'BILLING', reason });
  assert.deepEqual(v.sent[0], v.sent[1]);
  assert.equal(v.status(), 'Transportes 1 reativada.');
  assert.match(v.rows()[0].textContent, / Ativa · /);
});

test('a company that changed is read again before anything else, and a lost permission says so', async () => {
  let refusal = [409, 'organization.conflict'];
  const v = await open({
    list: (n) => ({ items: [n === 1 ? company(1) : company(1, { state: 'SUSPENDED', suspension_reason: 'TERMS', revision: 3 })] }),
    command: () => jsonResponse(refusal[0], { error: { code: refusal[1], message: 'x' } }),
  });
  v.button(0, 'Suspender').click();
  v.form(0).querySelector('select').value = 'TERMS';
  v.form(0).querySelector('textarea').value = reason;
  v.form(0).dispatch('submit');
  await settle();
  assert.equal(v.reads.length, 2);
  assert.match(v.error(), /A empresa mudou/);
  assert.match(v.rows()[0].textContent, /Suspensa \(Termos de uso\)/);
  assert.equal(v.form(0), null);
  refusal = [403, 'admin.forbidden'];
  v.button(0, 'Reativar').click();
  v.form(0).querySelector('textarea').value = reason;
  v.form(0).dispatch('submit');
  await settle();
  assert.equal(v.error(), 'Seu cargo não permite esta ação.');
  assert.match(v.rows()[0].textContent, /Suspensa/);
  assert.notEqual(v.sent[0].key, v.sent[1].key);
  refusal = [401, 'admin.denied'];
  v.form(0).dispatch('submit');
  await settle();
  assert.equal(v.page.window.location.pathname, '/admin/login/');
  assert.equal(v.rows().length, 0);
});

test('a search continues with the filters it started with and says when nothing was found yet', async () => {
  const pages = [{ items: [company(1)] }, { items: [], next_cursor: 'c1' }, { items: [], next_cursor: 'c2' }, { items: [company(2)], next_cursor: 'c3' }, { items: [] }, { items: [] }];
  const v = await open({ list: (n) => pages[n - 1] });
  v.page.byId('companies-name').value = ' são joão ';
  v.page.byId('companies-filter').dispatch('submit');
  await settle();
  assert.match(v.status(), /Nada entre as empresas mais novas/);
  assert.equal(v.page.byId('companies-more').hidden, false);
  v.page.byId('companies-name').value = 'outra coisa';
  for (let i = 0; i < 3; i += 1) {
    v.page.byId('companies-more').click();
    await settle();
    if (i === 1) assert.equal(v.status(), '');
  }
  assert.deepEqual(v.reads.slice(1), ['', 'c1', 'c2', 'c3'].map((cursor) => ({ state: '', name: 'são joão', cursor })));
  assert.equal(v.rows().length, 1);
  assert.equal(v.status(), 'Não há outras empresas nesta procura.');
  assert.equal(v.page.byId('companies-more').hidden, true);
  v.page.byId('companies-state').value = 'SUSPENDED';
  v.page.byId('companies-state').dispatch('change');
  await settle();
  assert.deepEqual(v.reads.at(-1), { state: 'SUSPENDED', name: 'outra coisa', cursor: '' });
  assert.equal(v.status(), 'Nenhuma empresa encontrada.');
});

test('an approval refreshes the list, a failure shows no company and leaving clears the page', async () => {
  const waiting = company(1, { state: 'PENDING_SETUP', awaiting_approval: true, revision: 1 });
  const v = await open({
    pilots: [{ organization_id: id(1), name: 'Transportes 1', revision: 1, requested_at: '2026-12-20T12:00:00Z' }],
    list: (n) => (n === 3 ? jsonResponse(503, { error: { code: 'admin.unavailable' } }) : { items: [n === 1 ? waiting : { ...waiting, awaiting_approval: false }] }),
    command: () => jsonResponse(200, { organization_id: id(1), approved: true, capability_revision: 1 }),
  });
  const approval = v.page.byId('pilots-list').querySelector('form');
  approval.querySelector('input').value = reason;
  approval.dispatch('submit');
  await settle();
  assert.equal(v.sent[0].path, `/v1/admin/organizations/${id(1)}/approve`);
  assert.equal(v.reads.length, 2);
  assert.doesNotMatch(v.rows()[0].textContent, /Aguardando/);
  v.page.window.popTo('/admin/accounts/');
  await settle();
  assert.equal(v.rows().length, 0);
  v.page.window.popTo('/admin/pilots/');
  await settle();
  assert.equal(v.rows().length, 0);
  assert.match(v.error(), /indisponível/);
});

// The session is alive, so the person keeps the page and the text to copy.
test('a command that needs a recent sign-in says so and loses nothing', async () => {
  const v = await open({ list: () => ({ items: [company(1)] }), command: () => jsonResponse(403, { error: { code: 'admin.sign-in-required', message: 'x' } }) });
  v.button(0, 'Suspender').click();
  v.form(0).querySelector('select').value = 'TERMS';
  v.form(0).querySelector('textarea').value = reason;
  v.form(0).dispatch('submit');
  await settle();
  assert.equal(v.error(), 'Esta ação exige uma entrada feita há menos de 15 minutos. Copie o que você escreveu, saia e entre de novo com a sua chave.');
  assert.equal(v.page.window.location.pathname, '/admin/pilots/');
  assert.equal(v.form(0).querySelector('textarea').value, reason);
  assert.equal(v.reads.length, 1);
});

test('a search that fails does not continue the earlier one', async () => {
  const v = await open({ list: (n) => (n === 2 ? jsonResponse(503, { error: { code: 'admin.unavailable' } }) : { items: [company(n)], next_cursor: 'c1' }) });
  assert.equal(v.page.byId('companies-more').hidden, false);
  v.page.byId('companies-name').value = 'outra';
  v.page.byId('companies-filter').dispatch('submit');
  await settle();
  assert.match(v.error(), /indisponível/);
  assert.equal(v.page.byId('companies-more').hidden, true, 'the cursor belongs to the earlier search');
  v.page.byId('companies-filter').dispatch('submit');
  await settle();
  assert.deepEqual(v.reads.at(-1), { state: '', name: 'outra', cursor: '' });
  assert.equal(v.page.byId('companies-more').hidden, false);
});
