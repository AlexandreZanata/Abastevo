import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const denied = () => jsonResponse(401, { error: { code: 'admin.denied', message: 'x' } });

function submitLogin(page, key) {
  page.byId('admin-key').value = key;
  page.byId('login-form').dispatch('submit');
}

test('login: wrong key shows the invalid-key error and stays on login without a redirect loop', async () => {
  const page = await app.mount({ fetchHandler: denied });
  submitLogin(page, 'wrong-key');
  await settle();
  assert.equal(page.byId('login-error').textContent, 'Chave ou sessão inválida.');
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.equal(page.byId('view-login').hidden, false);
  assert.equal(page.byId('admin-key').value, '', 'key cleared after submit');
  assert.deepEqual(page.calls.map((c) => `${c.method} ${c.input}`), ['POST /v1/admin/session']);
});

test('login: correct key after a wrong one clears the error and opens the first screen', async () => {
  const page = await app.mount({
    fetchHandler: (input, init, calls) => {
      if (init.method === 'POST' && calls.length === 1) return denied();
      if (init.method === 'POST') return jsonResponse(200, { csrf_token: 'csrf-1', expires_at: '2026-10-27T20:00:00Z' });
      return jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-10-27T20:00:00Z' });
    },
  });
  submitLogin(page, 'wrong-key');
  await settle();
  assert.equal(page.byId('login-error').textContent, 'Chave ou sessão inválida.');
  submitLogin(page, 'right-key');
  await settle();
  assert.equal(page.byId('login-error').textContent, '');
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-overview').hidden, false);
});

test('session expiry: 401 on an authenticated call still returns to login', async () => {
  const page = await app.mount({
    fetchHandler: (input, init) => {
      if (input === '/v1/admin/session' && init.method === 'POST') {
        return jsonResponse(200, { csrf_token: 'csrf-1', expires_at: '2026-10-27T20:00:00Z' });
      }
      if (input === '/v1/admin/session') {
        return jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-10-27T20:00:00Z' });
      }
      return input === '/v1/admin/overview' ? jsonResponse(200, { items: [] }) : denied();
    },
  });
  submitLogin(page, 'right-key');
  await settle();
  page.window.popTo('/admin/accounts/');
  page.byId('search-q').value = 'abc';
  page.byId('search-form').dispatch('submit');
  await settle();
  assert.equal(page.window.location.pathname, '/admin/login/');
  assert.equal(page.byId('view-login').hidden, false);
  assert.equal(page.byId('login-error').textContent, '');
});

const ENDED = 'Sua sessão terminou. Entre de novo para continuar.';
const lost = () => jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });

// Signs in and answers the session calls; `answer` gives the rest, and may
// also take over a session call.
async function signedIn(answer = () => null, options = {}) {
  let logins = 0;
  const sent = [];
  const page = await app.mount({
    ...options,
    async fetchHandler(input, init) {
      const method = init.method ?? 'GET';
      sent.push({ method, input, csrf: init.headers?.['X-Admin-CSRF'], key: init.headers?.['Idempotency-Key'] });
      const given = await answer(input, method, sent);
      if (given) return given;
      if (input === '/v1/admin/session' && method === 'POST') {
        logins += 1;
        return jsonResponse(200, { csrf_token: `csrf-${logins}`, expires_at: '2026-10-27T20:00:00Z' });
      }
      if (input === '/v1/admin/session' && method === 'DELETE') return new Response(null, { status: 204 });
      if (input === '/v1/admin/session') return jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-10-27T20:00:00Z', owner: true });
      return jsonResponse(200, { items: [], next_cursor: '' });
    },
  });
  const entries = [];
  const { pushState } = page.window.history;
  page.window.history.pushState = (state, title, url) => { entries.push(url); pushState(state, title, url); };
  const signIn = async () => {
    submitLogin(page, 'right-key');
    await settle();
  };
  await signIn();
  const text = (id) => page.byId(id).textContent;
  return { page, sent, entries, signIn, text, path: () => page.window.location.pathname + page.window.location.search };
}

const search = async (page) => {
  page.byId('search-q').value = 'abc';
  page.byId('search-form').dispatch('submit');
  await settle();
};

// BO-110.
test('an ended session is explained, and the sign-in returns to the page that was open', async () => {
  let ended = false;
  const { page, signIn, text, path } = await signedIn((input, method) => (ended && method === 'GET' ? denied() : null));
  assert.equal(text('login-status'), '');
  page.window.popTo('/admin/accounts/?from=menu');
  ended = true;
  await search(page);
  assert.equal(path(), '/admin/login/');
  assert.equal(text('login-status'), ENDED);
  assert.equal(text('login-error'), '');
  ended = false;
  await signIn();
  assert.equal(path(), '/admin/accounts/?from=menu');
  assert.equal(page.byId('view-accounts').hidden, false);
  assert.equal(text('login-status'), '');
});

test('the page asked for with a full load opens after the sign-in, an unknown one never does', async () => {
  const known = await signedIn(undefined, { path: '/admin/helpdesk/?view=protocolo' });
  assert.equal(known.text('login-status'), '');
  assert.equal(known.path(), '/admin/helpdesk/?view=protocolo');
  for (const path of ['/admin/other/', '/elsewhere', '/admin/login/?next=//evil.test', '/admin/constructor']) {
    const unknown = await signedIn(undefined, { path });
    assert.equal(unknown.path(), '/admin/overview/', path);
  }
});

test('a page the person may not open is not opened by the sign-in', async () => {
  const { path } = await signedIn((input, method) => (input === '/v1/admin/session' && method === 'GET'
    ? jsonResponse(200, { key_fingerprint: 'fp-2', expires_at: '', owner: false, member_name: 'Ana', permissions: ['forum.read'] }) : null), { path: '/admin/audit/' });
  assert.equal(path(), '/admin/overview/');
});

test('several refused answers add one entry to the history and keep the first page', async () => {
  let ended = false;
  const { page, entries, signIn, text, path } = await signedIn((input) => (ended && input !== '/v1/admin/session' ? denied() : null));
  entries.length = 0;
  ended = true;
  page.window.popTo('/admin/forum/');
  await settle();
  assert.deepEqual(entries, ['/admin/login/']);
  assert.equal(text('login-status'), ENDED);
  ended = false;
  await signIn();
  assert.equal(path(), '/admin/forum/');
});

test('a refused answer of an earlier session does not end the new one', async () => {
  const held = [];
  const { page, signIn, path } = await signedIn((input) => (input.startsWith('/v1/admin/accounts?') ? new Promise((resolve) => { held.push(resolve); }) : null));
  page.window.popTo('/admin/accounts/');
  await search(page);
  page.byId('logout-button').click();
  await settle();
  await signIn();
  held[0](denied());
  await settle();
  assert.equal(path(), '/admin/overview/');
  assert.equal(page.byId('view-login').hidden, true);
});

test('"Sair" remembers nothing and says nothing of an ended session, also when the answer is 401', async () => {
  for (const answer of [null, denied]) {
    const { page, signIn, text, path } = await signedIn((input, method) => (method === 'DELETE' && answer ? answer() : null));
    page.window.popTo('/admin/accounts/');
    page.byId('logout-button').click();
    await settle();
    assert.equal(path(), '/admin/login/');
    assert.equal(text('login-status'), '');
    assert.equal(page.byId('logout-warning').hidden, true);
    // The Back button is not a request for the page that was left.
    page.window.popTo('/admin/accounts/');
    await signIn();
    assert.equal(path(), '/admin/overview/');
  }
});

const MINUTE = 60_000;
test('25 quiet minutes warn without a request, and "Continuar" sends one', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: Date.parse('2026-10-27T12:00:00Z') });
  const { page, sent, text } = await signedIn();
  const warning = page.byId('session-warning');
  t.mock.timers.tick(20 * MINUTE);
  page.window.popTo('/admin/accounts/');
  await search(page);
  sent.length = 0;
  t.mock.timers.tick(25 * MINUTE - 1);
  assert.equal(warning.hidden, true, 'the last answer counts, not the sign-in');
  t.mock.timers.tick(1);
  await settle();
  assert.equal(warning.hidden, false);
  const until = new Date('2026-10-27T12:50:00Z').toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
  assert.ok(text('session-warning-text').includes(until), text('session-warning-text'));
  t.mock.timers.tick(60 * MINUTE);
  await settle();
  assert.deepEqual(sent, [], 'nothing keeps the session alive by itself');
  page.byId('session-continue').click();
  page.byId('session-continue').click();
  await settle();
  assert.deepEqual(sent.map(({ method, input }) => `${method} ${input}`), ['GET /v1/admin/session']);
  assert.equal(warning.hidden, true);
  t.mock.timers.tick(25 * MINUTE);
  assert.equal(warning.hidden, false, 'the wait starts again');
  page.byId('logout-button').click();
  await settle();
  assert.equal(warning.hidden, true);
  t.mock.timers.tick(60 * MINUTE);
  assert.equal(warning.hidden, true, 'nobody is signed in');
});

test('the warning never promises a session that is over', async (t) => {
  const at = (iso) => new Date(iso).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
  // The sessions of these tests end at 20:00 at the latest.
  for (const [now, slept, said] of [
    ['2026-10-27T12:00:00Z', 0, `Painel sem uso. A sessão termina às ${at('2026-10-27T12:30:00Z')}.`],
    ['2026-10-27T19:33:00Z', 0, `Painel sem uso. A sessão termina às ${at('2026-10-27T20:00:00Z')}.`],
    ['2026-10-27T19:40:00Z', 0, `Painel sem uso. A sessão terminou às ${at('2026-10-27T20:00:00Z')}.`],
    ['2026-10-27T12:00:00Z', 180 * MINUTE, `Painel sem uso. A sessão terminou às ${at('2026-10-27T12:30:00Z')}.`],
  ]) {
    t.mock.timers.enable({ apis: ['setTimeout', 'Date'], now: Date.parse(now) });
    const { text } = await signedIn();
    // The timers of a computer that sleeps wait with it, and its clock does not.
    if (slept > 0) t.mock.timers.setTime(Date.parse(now) + slept);
    t.mock.timers.tick(slept > 0 ? 1 : 25 * MINUTE);
    assert.equal(text('session-warning-text'), said, now);
    t.mock.timers.reset();
  }
});

test('"Continuar" says what failed and stays', async (t) => {
  t.mock.timers.enable({ apis: ['setTimeout', 'Date'] });
  let answer = null;
  const { page, text, path } = await signedIn(() => answer?.());
  t.mock.timers.tick(25 * MINUTE);
  answer = lost;
  page.byId('session-continue').click();
  await settle();
  assert.equal(page.byId('session-warning').hidden, false);
  assert.match(text('session-warning-text'), /Serviço indisponível/);
  answer = denied;
  page.byId('session-continue').click();
  await settle();
  assert.equal(path(), '/admin/login/');
  assert.equal(text('login-status'), ENDED);
  assert.equal(page.byId('session-warning').hidden, true);
});

test('an accepted key with a panel that does not open says so, after one more try', async () => {
  for (const answer of [lost, denied]) {
    let fail = true;
    const { page, sent, signIn, text, path } = await signedIn((input, method) => (fail && input === '/v1/admin/session' && method === 'GET' ? answer() : null), { path: '/admin/accounts/' });
    assert.deepEqual(sent.map(({ method }) => method), ['POST', 'GET', 'GET']);
    assert.match(text('login-error'), /chave foi aceita, mas o painel não abriu/);
    assert.equal(text('login-status'), '');
    assert.equal(path(), '/admin/login/');
    assert.equal(page.byId('view-login').hidden, false);
    page.window.popTo('/admin/audit/');
    await settle();
    assert.equal(path(), '/admin/login/', 'the session is not kept');
    fail = false;
    await signIn();
    assert.equal(text('login-error'), '');
    assert.equal(path(), '/admin/accounts/');
  }
  for (const answer of [lost, denied]) {
    let first = true;
    const once = await signedIn((input, method) => {
      if (input !== '/v1/admin/session' || method !== 'GET' || !first) return null;
      first = false;
      return answer();
    });
    assert.equal(once.path(), '/admin/overview/');
    assert.equal(once.text('login-error'), '');
  }
});

test('a session that ends while the panel opens keeps the page that was asked for', async () => {
  let ended = true;
  const { signIn, text, path } = await signedIn((input) => (ended && input === '/v1/admin/second-factor' ? denied() : null), { path: '/admin/audit/', background: [] });
  assert.equal(path(), '/admin/login/');
  assert.equal(text('login-status'), ENDED);
  ended = false;
  await signIn();
  assert.equal(path(), '/admin/audit/');
});

// BO-111.
test('a sign-out that the server did not confirm is said, and tried again as the same operation', async () => {
  for (const last of [() => new Response(null, { status: 204 }), denied]) {
    let answer = lost;
    const { page, sent, text, path } = await signedIn((input, method) => (method === 'DELETE' ? answer() : null));
    const warning = page.byId('logout-warning');
    const outs = () => sent.filter(({ method }) => method === 'DELETE');
    page.byId('logout-button').click();
    await settle();
    assert.equal(path(), '/admin/login/');
    assert.equal(warning.hidden, false);
    page.window.popTo('/admin/accounts/');
    assert.equal(path(), '/admin/login/', 'the pages stay closed meanwhile');
    answer = () => { throw new TypeError('network'); };
    page.byId('logout-retry').click();
    assert.equal(page.byId('logout-retry').disabled, true);
    await settle();
    assert.equal(warning.hidden, false);
    assert.equal(page.byId('logout-retry').disabled, false);
    answer = last;
    page.byId('logout-retry').click();
    await settle();
    assert.equal(warning.hidden, true);
    assert.equal(text('login-status'), '');
    assert.equal(outs().length, 3);
    assert.equal(outs()[0].csrf, 'csrf-1');
    assert.deepEqual([outs()[1], outs()[2]], [outs()[0], outs()[0]]);
  }
});

test('a new sign-in, or leaving the document, drops the sign-out that was not confirmed', async () => {
  const { page, sent, signIn } = await signedIn((input, method) => (method === 'DELETE' ? lost() : null));
  const warning = page.byId('logout-warning');
  page.byId('logout-button').click();
  await settle();
  await signIn();
  assert.equal(warning.hidden, true);
  page.byId('logout-retry').click();
  await settle();
  assert.equal(sent.filter(({ method }) => method === 'DELETE').length, 1, 'the new session is not touched');
  page.byId('logout-button').click();
  await settle();
  assert.equal(warning.hidden, false);
  page.window.fire('pagehide');
  assert.equal(warning.hidden, true);
  page.byId('logout-retry').click();
  await settle();
  assert.equal(sent.filter(({ method }) => method === 'DELETE').length, 2);
});

test('the pages close before the answer of the sign-out, and a sign-in waits for it', async () => {
  let release;
  const { page, sent, signIn, path } = await signedIn((input, method) => (method === 'DELETE' ? new Promise((resolve) => { release = resolve; }) : null));
  page.window.popTo('/admin/accounts/');
  page.byId('logout-button').click();
  page.byId('logout-button').click();
  assert.equal(path(), '/admin/login/');
  // Its answer empties the cookie, which must not be the one of the new session.
  await signIn();
  assert.deepEqual(sent.map(({ method }) => method).slice(-1), ['DELETE']);
  release(new Response(null, { status: 204 }));
  await settle();
  assert.equal(path(), '/admin/overview/');
  assert.equal(sent.filter(({ method }) => method === 'DELETE').length, 1);
});

// B-BR-PORTAL-05: who opens a page is at its title.
test('an opened page takes the focus, the top and the name of the tab; the same address does not', async (t) => {
  let permissions = ['moderation.read', 'helpdesk.read'];
  const page = await app.mount({
    fetchHandler: (input, init) => (input === '/v1/admin/session'
      ? jsonResponse(200, init.method === 'POST' ? { csrf_token: 'fixture-session' } : { key_fingerprint: 'fixture', expires_at: '2026-10-27T20:00:00Z', owner: false, member_name: 'Ana', permissions })
      : jsonResponse(200, { items: [], counts: [], next_cursor: '' })),
  });
  const top = t.mock.method(page.window, 'scrollTo');
  const at = (id, title) => {
    assert.equal(page.document.activeElement, page.byId(id));
    assert.equal(page.document.title, title);
  };
  at('admin-key', 'Administração · abastevo');
  submitLogin(page, 'fixture-login');
  await settle();
  at('view-overview-title', 'Início · Administração · abastevo');
  page.window.popTo('/admin/moderation/');
  await settle();
  at('view-moderation-title', 'Moderação · Administração · abastevo');
  page.window.popTo('/admin/helpdesk/');
  await settle();
  at('view-helpdesk-title', 'Chamados · Administração · abastevo');
  assert.equal(page.byId('view-helpdesk-title').tabIndex, -1);
  assert.equal(top.mock.callCount(), 3);

  // One more click on what is open, and roles that changed meanwhile.
  const search = page.byId('helpdesk-search') ?? page.byId('helpdesk-title');
  for (const [address, roles] of [['/admin/helpdesk/?view=protocolo', permissions], ['/admin/helpdesk/', ['helpdesk.read']]]) {
    permissions = roles;
    search.focus();
    page.window.popTo(address);
    await settle();
    at(search.getAttribute('id'), 'Chamados · Administração · abastevo');
  }
  assert.equal(top.mock.callCount(), 3);
  page.byId('logout-button').click();
  await settle();
  at('admin-key', 'Administração · abastevo');
});

// B-BR-BO-116: the network fence answers a plain 404, and "later" never helps.
const plain = (status, text) => new Response(text, { status, headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
const NETWORK = 'O painel não aceitou esta conexão. O endereço da sua internet pode ter mudado; esperar não resolve. Confira a rede ou VPN autorizada.';

test('a sign-in or an invitation from another network says that it is the network', async () => {
  const page = await app.mount({ fetchHandler: () => plain(404, '404 page not found\n') });
  submitLogin(page, 'fixture-login');
  page.byId('invitation').value = 'abv_invite_fixture';
  page.byId('invitation-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('login-error').textContent, NETWORK);
  assert.equal(page.byId('invitation-error').textContent, NETWORK);
});

test('other refusals of a sign-in keep their own text', async () => {
  for (const [answer, text] of [
    [() => jsonResponse(404, { error: { code: 'admin.not-found', message: 'x' } }), 'Recurso não encontrado.'],
    [() => plain(503, 'upstream unavailable'), 'Serviço indisponível. Tente mais tarde.'],
  ]) {
    const page = await app.mount({ fetchHandler: answer });
    submitLogin(page, 'fixture-login');
    await settle();
    assert.equal(page.byId('login-error').textContent, text);
  }
});

test('an area without an answer may be off, or the network changed', async () => {
  const page = await app.mount({
    fetchHandler: (input, init) => (input === '/v1/admin/session'
      ? jsonResponse(200, init.method === 'POST' ? { csrf_token: 'fixture-session' } : { key_fingerprint: 'fixture', expires_at: '2026-10-27T20:00:00Z' })
      : plain(404, '404 page not found\n')),
  });
  submitLogin(page, 'fixture-login');
  await settle();
  page.window.popTo('/admin/sources/');
  await settle();
  assert.equal(page.byId('sources-error').textContent, 'Esta área não respondeu: ou está desligada, ou sua rede mudou. Entre de novo para conferir.');
  assert.equal(page.window.location.pathname, '/admin/sources/');
});
