import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { repeatsOperation } from './support/commands.mjs';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

function claim(id) {
  return {
    claim_id: id, github_login: `login-${id}`, state: 'APPROVED', proof_status: 'VERIFIED',
    override: false, created_at: '2026-10-01T00:00:00Z', expires_at: '2026-11-01T00:00:00Z',
  };
}

function auditEvent(id) {
  return {
    id, at: '2026-10-27T12:00:00Z', action: `action-${id}`, target_type: 'account',
    target_id: `target-${id}`, reason: 'synthetic reason', request_id: 'r', client_ip_hash: 'h',
  };
}

// Pages keyed by "cursor" query value; each response can be held by a gate.
function pagedServer({ pages, gates = {} }) {
  return async (input, init) => {
    if (input === '/v1/admin/session' && init.method === 'POST') {
      return jsonResponse(200, { csrf_token: 'csrf-1', expires_at: '2026-10-27T20:00:00Z' });
    }
    if (input === '/v1/admin/session') {
      return jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-10-27T20:00:00Z' });
    }
    if (input.startsWith('/v1/admin/github/contributors')) {
      return jsonResponse(200, { repo: 'o/r', fetched_at: '2026-10-27T12:00:00Z', stale: false, contributors: [] });
    }
    const url = new URL(input, 'https://admin.test');
    const key = `${url.pathname}#${url.searchParams.get('cursor') ?? ''}`;
    if (gates[key] !== undefined) await gates[key];
    const page = pages[key];
    if (page === undefined) return jsonResponse(400, { error: { code: 'admin.invalid', message: 'x' } });
    return jsonResponse(200, page);
  };
}

function gate() {
  let release;
  const promise = new Promise((resolve) => { release = resolve; });
  return { promise, release };
}

async function loggedIn(fetchHandler, route) {
  const page = await app.mount({ fetchHandler });
  page.byId('admin-key').value = 'right-key';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(route);
  await settle();
  return page;
}

const CLAIMS = '/v1/admin/contributor-claims';
const AUDIT = '/v1/admin/audit';

test('claims paging: "more" is disabled while loading and a double click appends the page once', async () => {
  const second = gate();
  const page = await loggedIn(pagedServer({
    pages: {
      [`${CLAIMS}#`]: { items: [claim('c1')], next_cursor: 'cur-2' },
      [`${CLAIMS}#cur-2`]: { items: [claim('c2')], next_cursor: '' },
    },
    gates: { [`${CLAIMS}#cur-2`]: second.promise },
  }), '/admin/contributors/');
  const more = page.byId('claims-more');
  assert.equal(more.hidden, false);
  more.click();
  assert.equal(more.disabled, true, 'disabled while the page loads');
  more.click(); // ignored by the browser while disabled
  more.dispatch('click'); // and by the handler even if a click slips through
  second.release();
  await settle();
  const list = page.byId('claims-list').textContent;
  assert.equal(list.split('login-c2').length - 1, 1, 'page 2 appended exactly once');
  assert.equal(page.calls.filter((c) => c.input.includes('cursor=cur-2')).length, 1);
  assert.equal(more.disabled, false);
  assert.equal(more.hidden, true, 'no further pages');
});

test('audit paging: "more" is disabled while loading and a double click appends the page once', async () => {
  const second = gate();
  const page = await loggedIn(pagedServer({
    pages: {
      [`${AUDIT}#`]: { items: [auditEvent(1)], next_cursor: 'a-2' },
      [`${AUDIT}#a-2`]: { items: [auditEvent(2)], next_cursor: 'a-3' },
    },
    gates: { [`${AUDIT}#a-2`]: second.promise },
  }), '/admin/audit/');
  const more = page.byId('audit-more');
  more.click();
  assert.equal(more.disabled, true);
  more.dispatch('click');
  second.release();
  await settle();
  assert.equal(page.byId('audit-list').textContent.split('action-2').length - 1, 1);
  assert.equal(page.calls.filter((c) => c.input.includes('cursor=a-2')).length, 1);
  assert.equal(more.disabled, false);
  assert.equal(more.hidden, false, 'next page still available');
});

test('audit paging: "more" keeps the filter its cursor was issued for', async () => {
  const page = await loggedIn(pagedServer({
    pages: {
      [`${AUDIT}#`]: { items: [auditEvent(1)], next_cursor: 'a-2' },
      [`${AUDIT}#a-2`]: { items: [auditEvent(2)], next_cursor: '' },
    },
  }), '/admin/audit/');
  // Edited but not applied: the cursor still belongs to the unfiltered list.
  page.byId('audit-action').value = 'admin.grant.create';
  page.byId('audit-target').value = 'some-target';
  page.byId('audit-more').click();
  await settle();
  const moreCall = page.calls.find((c) => c.input.includes('cursor=a-2'));
  assert.equal(moreCall.input, `${AUDIT}?cursor=a-2`);
  assert.equal(page.byId('audit-error').textContent, '');
  assert.match(page.byId('audit-list').textContent, /action-2/);
});

test('audit paging: applying a filter re-seals the cursor to the new filter', async () => {
  const page = await loggedIn(async (input, init) => {
    const url = new URL(input, 'https://admin.test');
    if (url.pathname === AUDIT && url.searchParams.get('action') === 'admin.grant.create') {
      return jsonResponse(200, {
        items: [auditEvent(9)],
        next_cursor: url.searchParams.get('cursor') === null ? 'f-2' : '',
      });
    }
    return pagedServer({ pages: { [`${AUDIT}#`]: { items: [auditEvent(1)], next_cursor: 'a-2' } } })(input, init);
  }, '/admin/audit/');
  page.byId('audit-action').value = 'admin.grant.create';
  page.byId('audit-filter-form').dispatch('submit');
  await settle();
  page.byId('audit-action').value = 'something.else';
  page.byId('audit-more').click();
  await settle();
  const last = page.calls[page.calls.length - 1];
  assert.equal(last.input, `${AUDIT}?action=admin.grant.create&cursor=f-2`);
});

test('audit paging: a filter applied while "more" is in flight drops the stale page', async () => {
  const second = gate();
  const page = await loggedIn(async (input, init) => {
    const url = new URL(input, 'https://admin.test');
    if (url.pathname === AUDIT && url.searchParams.get('action') === 'admin.grant.create') {
      return jsonResponse(200, { items: [auditEvent(7)], next_cursor: '' });
    }
    return pagedServer({
      pages: {
        [`${AUDIT}#`]: { items: [auditEvent(1)], next_cursor: 'a-2' },
        [`${AUDIT}#a-2`]: { items: [auditEvent(2)], next_cursor: 'a-3' },
      },
      gates: { [`${AUDIT}#a-2`]: second.promise },
    })(input, init);
  }, '/admin/audit/');
  page.byId('audit-more').click();
  page.byId('audit-action').value = 'admin.grant.create';
  page.byId('audit-filter-form').dispatch('submit');
  await settle();
  second.release();
  await settle();
  const list = page.byId('audit-list').textContent;
  assert.match(list, /action-7/);
  assert.doesNotMatch(list, /action-2/, 'stale unfiltered page is not appended');
  assert.equal(page.byId('audit-more').hidden, true, 'cursor comes from the filtered page');
  assert.equal(page.byId('audit-more').disabled, false);
});

// BO-10.
test('audit: two addresses show two marks, and a row without one says so by its absence', async () => {
  const refused = (id, client_ip_hash) => ({ ...auditEvent(id), action: 'admin.login.failed', client_ip_hash });
  const page = await loggedIn(pagedServer({ pages: { [`${AUDIT}#`]: {
    items: [refused(1, 'a1b2c3d4e5f60718'), refused(2, 'ffee00112233'), refused(3, '')], next_cursor: '',
  } } }), '/admin/audit/');
  const rows = page.byId('audit-list').children.map((row) => row.textContent);
  assert.match(rows[0], /Entrada recusadaSem sessão · .* · endereço a1b2c3d4 · /);
  assert.match(rows[1], /endereço ffee0011 · /);
  assert.match(rows[2], /^Entrada recusadaServidor/);
  assert.doesNotMatch(rows[2], /endereço/);
});

test('audit: the action is chosen by name, and an empty answer is said', async () => {
  const page = await loggedIn(pagedServer({ pages: { [`${AUDIT}#`]: { items: [], next_cursor: '' } } }), '/admin/audit/');
  assert.equal(page.byId('audit-status').textContent, 'Nenhum registro com este filtro.');
  const chosen = page.byId('audit-actions').children.find((option) => /visibilidade/i.test(option.getAttribute('value')) && /fórum/i.test(option.getAttribute('value')));
  assert.equal(chosen.getAttribute('label'), 'admin.forum.post.visibility');
  page.byId('audit-action').value = chosen.getAttribute('value');
  page.byId('audit-filter-form').dispatch('submit');
  await settle();
  assert.equal(page.calls.at(-1).input, `${AUDIT}?action=admin.forum.post.visibility`);
  page.byId('audit-action').value = 'admin.future.action';
  page.byId('audit-filter-form').dispatch('submit');
  await settle();
  assert.equal(page.calls.at(-1).input, `${AUDIT}?action=admin.future.action`);
});

// The page of contributors with two requests that wait for a decision.
async function contributors(answer = () => undefined) {
  const sent = [];
  const waiting = new Set(['c1', 'c2']);
  let lost = false;
  const page = await app.mount({
    background: [],
    home: false,
    async fetchHandler(input, init) {
      if (init.method === 'POST' && input !== '/v1/admin/session') {
        sent.push({ path: input, body: JSON.parse(init.body), key: init.headers['Idempotency-Key'] });
        if (lost) throw new TypeError('network');
        const given = await answer(input);
        if (given !== undefined) return given;
        for (const id of waiting) if (input.includes(`/${id}/`)) waiting.delete(id);
        return jsonResponse(200, { ...claim('c0'), claim: claim('c0'), grant: null, login: 'x' });
      }
      if (input === '/v1/admin/overview') return jsonResponse(200, { items: [{ area: 'contributors', count: waiting.size }] });
      return pagedServer({ pages: { [`${CLAIMS}#`]: { items: [...waiting].map((id) => ({ ...claim(id), state: 'PENDING' })), next_cursor: '' } } })(input, init);
    },
  });
  page.byId('admin-key').value = 'right-key';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/contributors/');
  await settle();
  const form = (row, action) => page.byId('claims-list').children[row].querySelector(`input[name="${action}-reason"]`).closest('form');
  const text = (id) => page.byId(id).textContent;
  return { page, sent, form, text, lose: (on) => { lost = on; } };
}
const REASON = 'Motivo escrito para a auditoria';

// BO-112.
test('contributors: a decision goes once, says what was done and the menu number follows', async () => {
  const held = gate();
  const { page, sent, form, text } = await contributors(() => held.promise);
  assert.equal(page.byId('count-contributors').textContent, '2 pendências');
  const approve = form(0, 'approve');
  approve.querySelector('input').value = REASON;
  approve.dispatch('submit');
  approve.dispatch('submit');
  await settle();
  assert.equal(sent.length, 1);
  assert.equal(text('claims-status'), 'Enviando…');
  const rest = () => page.byId('claims-list').querySelectorAll('button').map((press) => press.disabled);
  assert.deepEqual(rest(), [true, true, true, true]);
  page.byId('claims-filter-form').dispatch('submit');
  await settle();
  assert.deepEqual(rest(), [true, true, true, true], 'the rows that were read again wait too');
  held.release();
  await settle();
  assert.equal(text('claims-status'), 'Vínculo de login-c1 aprovado.');
  assert.equal(page.byId('claims-list').children.length, 1);
  assert.ok(page.byId('claims-list').querySelectorAll('button').every((press) => !press.disabled));
  assert.equal(page.byId('count-contributors').textContent, '1 pendência');
});

test('contributors: each command repeats its operation after a lost answer', async () => {
  const { page, sent, form, text, lose } = await contributors();
  const twice = (send, reason, error) => repeatsOperation({
    sent, lose, send: async () => { send(); await settle(); }, change: () => { reason.value = `${reason.value}, de novo`; }, error: () => text(error),
  });
  for (const [row, action] of [[1, 'approve'], [0, 'reject']]) {
    const target = form(row, action);
    target.querySelector('input').value = REASON;
    await twice(() => target.dispatch('submit'), target.querySelector('input'), 'claims-error');
  }
  assert.equal(text('claims-status'), 'Vínculo de login-c1 rejeitado. Nenhuma solicitação com este filtro.');
  const field = (id, value) => Object.assign(page.byId(id), { value });
  const account = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  field('link-account', account);
  field('link-login', 'octocat');
  await twice(() => page.byId('link-form').dispatch('submit'), field('link-reason', REASON), 'link-error');
  assert.equal(text('link-status'), 'Conta vinculada a octocat.');
  assert.equal(page.byId('link-reason').value, '');
  field('visibility-account', account);
  for (const [action, done] of [['hide', 'Perfil ocultado.'], ['unhide', 'Perfil visível de novo.']]) {
    const press = page.document.createElement('button');
    press.setAttribute('name', 'visibility-action');
    press.setAttribute('value', action);
    page.byId('visibility-form').appendChild(press);
    await twice(() => press.click(), field('visibility-reason', REASON), 'visibility-error');
    assert.equal(text('visibility-status'), done);
    assert.match(sent[0].path, new RegExp(`/${action}$`));
  }
});

test('contributors: the queue does not wait for GitHub, and what waits or is empty says so', async () => {
  const github = gate();
  const held = gate();
  const server = pagedServer({
    pages: { [`${CLAIMS}#`]: { items: [claim('c1')], next_cursor: 'cur-2' }, [`${CLAIMS}#cur-2`]: { items: [], next_cursor: '' } },
    gates: { [`${CLAIMS}#`]: held.promise },
  });
  const page = await loggedIn(async (input, init) => {
    if (input.startsWith('/v1/admin/github/contributors')) await github.promise;
    return server(input, init);
  }, '/admin/contributors/');
  const said = (id) => page.byId(`${id}-status`).textContent;
  assert.equal(said('claims'), 'Carregando…');
  held.release();
  await settle();
  assert.match(page.byId('claims-list').textContent, /login-c1/);
  assert.equal(said('claims'), '');
  page.byId('claims-more').click();
  await settle();
  assert.equal(said('claims'), '', 'the list is not empty when its last page is');
  github.release();
  const empty = await loggedIn(pagedServer({ pages: { [`${CLAIMS}#`]: { items: [], next_cursor: '' }, '/v1/admin/forum/posts#': { items: [], next_cursor: '' } } }), '/admin/contributors/');
  assert.equal(empty.byId('claims-status').textContent, 'Nenhuma solicitação com este filtro.');
  empty.window.popTo('/admin/forum/');
  await settle();
  assert.equal(empty.byId('forum-status').textContent, 'Nenhuma publicação com este filtro.');
  empty.window.popTo('/admin/audit/');
  await settle();
  assert.equal(empty.byId('audit-status').textContent, '', 'a failure is no empty list');
  assert.notEqual(empty.byId('audit-error').textContent, '');
});

// CTB-05: what a person needs to decide, and what was decided.
test('contributors: a request shows the account, the proof, the dates and the decision', async () => {
  const account = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  const page = await loggedIn(pagedServer({ pages: { [`${CLAIMS}#`]: { items: [
    { ...claim('c1'), account_id: account, state: 'PENDING', gist_id: '0123456789abcdef', created_at: '2026-10-01T12:00:00Z', expires_at: '2026-11-01T12:00:00Z' },
    { ...claim('c2'), account_id: account, override: true, proof_status: 'UNVERIFIED', decision_reason: '<b>Pedido</b> por carta', decided_at: '2026-10-05T12:00:00Z' },
  ], next_cursor: '' } } }), '/admin/contributors/');
  const [open, decided] = page.byId('claims-list').children;
  const day = (iso) => new Date(iso).toLocaleString('pt-BR');
  const told = (row) => Object.fromEntries(row.querySelectorAll('dt').map((term) => [term.textContent, term.parentNode.querySelector('dd').textContent]));
  assert.deepEqual(told(open), {
    Conta: account, Prova: 'Prova conferida', 'Gist da prova': '0123456789abcdef', 'Pedido em': day('2026-10-01T12:00:00Z'), 'Vence em': day('2026-11-01T12:00:00Z'),
  });
  assert.deepEqual(told(decided), {
    Conta: account, Prova: 'Prova não conferida · aprovado com a opção de aceitar sem prova ou fora da lista', 'Pedido em': day('2026-10-01T00:00:00Z'), 'Vence em': day('2026-11-01T00:00:00Z'),
    'Decidido em': day('2026-10-05T12:00:00Z'), 'Motivo da decisão': '<b>Pedido</b> por carta',
  });
  assert.equal(page.byId('claims-list').querySelector('a'), null);
});

// BO-113: a choice that skips a check never waits for the next account.
test('contributors: the option that skips the GitHub check is off after a link and after the page', async (t) => {
  const { page, sent, text } = await contributors();
  const asked = [];
  t.mock.method(page.window, 'confirm', (question) => { asked.push(question); return true; });
  const fill = (override) => {
    for (const [id, value] of Object.entries({ account: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', login: 'octocat', reason: REASON })) page.byId(`link-${id}`).value = value;
    page.byId('link-override').checked = override;
  };
  for (const override of [true, false]) {
    fill(override);
    page.byId('link-form').dispatch('submit');
    await settle();
    assert.equal(sent.at(-1).body.override, override);
    assert.equal(text('link-status'), 'Conta vinculada a octocat.');
    assert.deepEqual(['account', 'login', 'reason'].map((id) => page.byId(`link-${id}`).value), ['', '', '']);
    assert.equal(page.byId('link-override').checked, false);
  }
  assert.deepEqual(asked, ['Vincular octocat à conta sem conferir a lista do GitHub?', 'Vincular octocat à conta?']);
  fill(true);
  page.window.popTo('/admin/audit/');
  await settle();
  assert.equal(page.byId('link-override').checked, false);
  assert.equal(page.byId('link-login').value, 'octocat', 'what was typed waits for the same person');
});

// GitHub may take ten seconds, and the next link is written meanwhile.
test('contributors: the next link, written while one is on its way, is not lost', async () => {
  const held = gate();
  const { page, text } = await contributors(() => held.promise);
  const values = () => ['account', 'login', 'reason'].map((id) => page.byId(`link-${id}`).value);
  const fill = (...next) => ['account', 'login', 'reason'].forEach((id, at) => { page.byId(`link-${id}`).value = next[at]; });
  fill('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', 'octocat', REASON);
  page.byId('link-form').dispatch('submit');
  const next = ['bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', 'hubot', ''];
  fill(...next);
  page.byId('link-override').checked = true;
  held.release();
  await settle();
  assert.equal(text('link-status'), 'Conta vinculada a octocat.');
  assert.deepEqual(values(), next);
  assert.equal(page.byId('link-override').checked, false, 'the option is off after each link');
});

// ADM-10: what one person did.
test('audit: the name of who acted shows only that person, until everybody is asked for again', async () => {
  const member = '7b0e2a54-0000-4000-8000-000000000402';
  const rows = [
    { ...auditEvent(1), session_id: 's1', member_name: 'Ana', member_id: member }, { ...auditEvent(2), session_id: 's2' },
    { ...auditEvent(3), action: 'admin.login.failed' }, { ...auditEvent(4), session_id: 's3', member_name: 'Rui' },
  ];
  const asked = [];
  const page = await loggedIn((input, init) => {
    if (input.startsWith(AUDIT)) {
      asked.push(input.replace(AUDIT, ''));
      return jsonResponse(200, { items: rows, next_cursor: 'a-2' });
    }
    return pagedServer({ pages: {} })(input, init);
  }, '/admin/audit/');
  const list = page.byId('audit-list');
  const people = () => list.querySelectorAll('button').map((name) => [name.textContent, name.getAttribute('aria-label')]);
  assert.deepEqual(people(), [['Ana', 'Mostrar só o que Ana fez'], ['Dono', 'Mostrar só o que Dono fez']], 'an earlier server gives no ID, and nobody acted without a session');
  assert.match(list.children[3].textContent, /Rui · /);
  assert.equal(page.byId('audit-person').hidden, true);
  page.byId('audit-more').click();
  await settle();
  page.byId('audit-target').value = 'x';
  list.querySelectorAll('button')[0].click();
  await settle();
  assert.equal(page.byId('audit-person').hidden, false);
  assert.equal(page.byId('audit-person-name').textContent, 'Só o que Ana fez depois de entrar no painel. Entradas recusadas e convites aceitos não aparecem.');
  assert.equal(page.document.activeElement, page.byId('audit-everybody'));
  page.byId('audit-more').click();
  await settle();
  list.querySelectorAll('button')[1].click();
  await settle();
  assert.equal(page.byId('audit-person-name').textContent, 'Só o que o dono fez depois de entrar no painel. Entradas recusadas e convites aceitos não aparecem.');
  assert.equal(list.children.length, 1, 'an earlier server answers everybody');
  page.byId('audit-everybody').click();
  await settle();
  assert.equal(page.byId('audit-person').hidden, true);
  assert.deepEqual(asked, ['', '?cursor=a-2', `?target_id=x&member=${member}`, `?target_id=x&member=${member}&cursor=a-2`, '?target_id=x&member=owner', '?target_id=x']);
  list.querySelectorAll('button')[0].click();
  await settle();
  page.byId('logout-button').click();
  await settle();
  assert.equal(page.byId('audit-person').hidden, true);
  assert.equal(page.byId('audit-person-name').textContent, '');
});

// The rows, the line that names the person and the cursor are of one filter.
test('audit: a filter that gets no answer leaves no rows of the earlier one under its name', async () => {
  const member = '7b0e2a54-0000-4000-8000-000000000402';
  let down = false;
  const page = await loggedIn((input, init) => {
    if (input.startsWith(AUDIT)) {
      return down ? jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } })
        : jsonResponse(200, { items: [{ ...auditEvent(1), session_id: 's1', member_name: 'Ana', member_id: member }, auditEvent(2)], next_cursor: 'a-2' });
    }
    return pagedServer({ pages: {} })(input, init);
  }, '/admin/audit/');
  const list = page.byId('audit-list');
  down = true;
  list.querySelectorAll('button')[0].click();
  await settle();
  assert.match(page.byId('audit-person-name').textContent, /^Só o que Ana fez/);
  assert.equal(list.children.length, 0, 'the rows of everybody are not what Ana did');
  assert.equal(page.byId('audit-more').hidden, true, 'the cursor of everybody does not continue the list of Ana');
  assert.notEqual(page.byId('audit-error').textContent, '');
  down = false;
  page.byId('audit-filter-form').dispatch('submit');
  await settle();
  assert.equal(page.calls.at(-1).input, `${AUDIT}?member=${member}`, 'the chosen person is still chosen');
  assert.equal(list.children.length, 2);
});
