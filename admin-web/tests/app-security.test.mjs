import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const PATH = '/v1/admin/second-factor';
const refused = (status, code) => jsonResponse(status, { error: { code, message: 'x' } });
const session = () => jsonResponse(200, { csrf_token: 'csrf-1', expires_at: '2026-12-24T20:00:00Z' });
const whoami = () => jsonResponse(200, { key_fingerprint: 'fp-1', expires_at: '2026-12-24T20:00:00Z' });

// The panel with the second factor on, answering each command with `answers`.
function server(state, answers = {}) {
  return (input, init) => {
    if (input === '/v1/admin/session') return init.method === 'POST' ? session() : whoami();
    if (input === PATH && init.method === 'GET') return jsonResponse(200, { state, recovery_codes_left: 8 });
    return answers[input] ? answers[input]() : refused(404, 'admin.not-found');
  };
}
const mount = (fetchHandler) => app.mount({ fetchHandler, background: ['/v1/admin/overview'] });

async function signIn(page) {
  page.byId('admin-key').value = 'right-key';
  page.byId('login-form').dispatch('submit');
  await settle();
}

async function openSecurity(page) {
  await signIn(page);
  page.window.popTo('/admin/security/');
  await settle();
}

async function start(page, key = 'right-key') {
  page.byId('security-key').value = key;
  page.byId('security-start-form').dispatch('submit');
  await settle();
}

const enrolment = () => jsonResponse(201, {
  secret: 'ABCDEFGH', otpauth_uri: 'otpauth://totp/x?secret=ABCDEFGH',
  recovery_codes: ['aaaa-bbbb-cccc-dddd', 'eeee-ffff-gggg-hhhh'],
});

const sent = (page) => page.calls.filter((call) => call.method === 'POST').map((call) => [call.input, call.body]);

test('login: an enrolled person is asked for the code and keeps the typed key', async () => {
  let attempt = 0;
  const page = await mount((input, init) => {
    if (input === '/v1/admin/session' && init.method === 'POST') {
      attempt += 1;
      if (attempt === 1) return refused(403, 'admin.code-required');
      if (attempt === 2) return refused(403, 'admin.code-refused');
      return session();
    }
    return input === '/v1/admin/session' ? whoami() : refused(404, 'admin.not-found');
  });
  assert.equal(page.byId('login-code-control').hidden, true);
  await signIn(page);
  assert.equal(page.byId('login-code-control').hidden, false);
  assert.equal(page.byId('admin-key').value, 'right-key');
  assert.equal(page.byId('login-error').textContent, 'Informe o código do seu autenticador.');
  page.byId('login-code').value = '000 000';
  page.byId('login-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('login-code').value, '');
  assert.match(page.byId('login-error').textContent, /Código recusado/);
  page.byId('login-code').value = '123456';
  page.byId('login-form').dispatch('submit');
  await settle();
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('admin-key').value, '');
  assert.equal(page.byId('login-code-control').hidden, true);
  assert.deepEqual(sent(page).map(([, body]) => body), [
    { key: 'right-key' }, { key: 'right-key', code: '000000' }, { key: 'right-key', code: '123456' },
  ]);
});

test('security: without the feature there is no page and no menu entry', async () => {
  const page = await mount((input, init) => {
    if (input === '/v1/admin/session') return init.method === 'POST' ? session() : whoami();
    return refused(404, 'admin.not-found');
  });
  await openSecurity(page);
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-security').hidden, true);
  assert.equal(page.byId('login-code-control').hidden, true);
});

test('security: enrolment shows the secret, then the recovery codes once', async () => {
  const page = await mount(server('NONE', {
    [PATH]: enrolment,
    [`${PATH}/confirm`]: () => new Response(null, { status: 204 }),
  }));
  await openSecurity(page);
  assert.equal(page.byId('view-security').hidden, false);
  assert.equal(page.byId('security-start-form').hidden, false);
  assert.equal(page.byId('security-code-form').hidden, true);
  await start(page);
  assert.equal(page.byId('security-key').value, '', 'the typed key is not kept');
  assert.equal(page.byId('security-secret').value, 'ABCD EFGH');
  assert.equal(page.byId('security-link').getAttribute('href'), 'otpauth://totp/x?secret=ABCDEFGH');
  assert.match(page.byId('security-recovery').textContent, /aaaa-bbbb-cccc-dddd\neeee-ffff-gggg-hhhh/, 'codes come before activation');
  page.byId('security-code').value = '123456';
  page.byId('security-code-form').dispatch('submit');
  await settle();
  assert.match(page.byId('security-status').textContent, /^Ativada/);
  assert.match(page.byId('security-recovery').textContent, /aaaa-bbbb-cccc-dddd/);
  assert.equal(page.byId('security-secret').value, '');
  assert.deepEqual(sent(page).slice(1), [[PATH, { key: 'right-key' }], [`${PATH}/confirm`, { code: '123456' }]]);
  page.window.popTo('/admin/overview/');
  await settle();
  assert.equal(page.byId('security-recovery').textContent, '', 'codes leave with the view');
});

test('security: disabling asks for a code and a refused one changes nothing', async () => {
  let refuse = true;
  const page = await mount(server('ACTIVE', {
    [`${PATH}/disable`]: () => (refuse ? refused(403, 'admin.code-refused') : new Response(null, { status: 204 })),
  }));
  await openSecurity(page);
  assert.match(page.byId('security-status').textContent, /Ativada. Restam 8 códigos/);
  assert.equal(page.byId('security-start-form').hidden, true);
  page.byId('security-code').value = '000000';
  page.byId('security-code-form').dispatch('submit');
  await settle();
  assert.equal(page.window.location.pathname, '/admin/security/', 'not signed out');
  assert.match(page.byId('security-error').textContent, /Código recusado/);
  refuse = false;
  page.byId('security-code').value = 'aaaa-bbbb-cccc-dddd';
  page.byId('security-code-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('security-code').value, '');
});

test('security: starting asks for the key again and a wrong one shows why', async () => {
  const page = await mount(server('NONE', { [PATH]: () => refused(403, 'admin.key-refused') }));
  await openSecurity(page);
  page.byId('security-start-form').dispatch('submit');
  await settle();
  assert.equal(sent(page).length, 1, 'nothing is sent without a key');
  await start(page, 'other-key');
  assert.equal(page.window.location.pathname, '/admin/security/', 'not signed out');
  assert.match(page.byId('security-error').textContent, /Chave recusada/);
  assert.equal(page.byId('security-enrolment').hidden, true);
});

test('security: a lost confirmation is read back instead of reported as a failure', async () => {
  let state = 'NONE';
  const page = await mount((input, init) => {
    if (input === '/v1/admin/session') return init.method === 'POST' ? session() : whoami();
    if (input === PATH && init.method === 'GET') return jsonResponse(200, { state, recovery_codes_left: 10 });
    if (input === PATH) return enrolment();
    if (input === `${PATH}/confirm`) {
      state = 'ACTIVE';
      throw new TypeError('connection lost');
    }
    return refused(404, 'admin.not-found');
  });
  await openSecurity(page);
  await start(page);
  page.byId('security-code').value = '123456';
  page.byId('security-code-form').dispatch('submit');
  await settle();
  assert.equal(page.byId('security-error').textContent, '');
  assert.match(page.byId('security-status').textContent, /^Ativada/);
  assert.equal(page.byId('security-code-form').hidden, true);
  assert.equal(page.byId('security-secret').value, '');
  assert.match(page.byId('security-recovery').textContent, /aaaa-bbbb-cccc-dddd/);
});

test('login: a second submit while one is in flight sends nothing', async () => {
  let finish;
  const page = await mount((input, init) => {
    if (input === '/v1/admin/session' && init.method === 'POST') {
      return new Promise((resolve) => { finish = () => resolve(session()); });
    }
    return input === '/v1/admin/session' ? whoami() : refused(404, 'admin.not-found');
  });
  await signIn(page);
  page.byId('login-form').dispatch('submit');
  await settle();
  assert.equal(sent(page).length, 1);
  finish();
  await settle();
  assert.equal(page.window.location.pathname, '/admin/overview/');
});

test('the audit names each event of the second factor', async () => {
  const { auditName } = await import(pathToFileURL(path.join(app.outDir, 'audit.js')).href);
  const source = fs.readFileSync(path.join(root, '..', 'backend', 'internal', 'modules', 'admin', 'adapters', 'second_factor.go'), 'utf8');
  const actions = [...source.matchAll(/"(admin\.second_factor\.[a-z_]+)"/g)].map(([, action]) => action);
  assert.equal(actions.length, 8);
  for (const action of actions) assert.notEqual(auditName(action), action);
});

// BO-10.
test('the audit tells a person, a visitor and the server apart', async () => {
  const { auditActor } = await import(pathToFileURL(path.join(app.outDir, 'audit.js')).href);
  const event = { member_name: '', session_id: '', client_ip_hash: '' };
  assert.equal(auditActor(event), 'Servidor');
  assert.equal(auditActor({ ...event, session_id: undefined, client_ip_hash: undefined }), 'Servidor');
  assert.equal(auditActor({ ...event, client_ip_hash: 'aabbccdd' }), 'Sem sessão');
  assert.equal(auditActor({ ...event, session_id: 's', client_ip_hash: 'aabbccdd' }), 'Dono');
  assert.equal(auditActor({ ...event, session_id: 's', member_name: 'Ana' }), 'Ana');
});

test('every audit action has one name, and a name finds its code', async () => {
  const { AUDIT_ACTIONS, auditCode, auditName } = await import(pathToFileURL(path.join(app.outDir, 'audit.js')).href);
  const names = AUDIT_ACTIONS.map(([, name]) => name.toLowerCase());
  assert.equal(new Set(names).size, names.length);
  for (const [code, name] of AUDIT_ACTIONS) assert.equal(auditCode(` ${name.toUpperCase()} `), code);
  assert.equal(auditCode(' admin.future.action '), 'admin.future.action');
  // What the forum writes: hiding and showing are one action.
  const source = fs.readFileSync(path.join(root, '..', 'backend', 'internal', 'modules', 'forum', 'application', 'admin_service.go'), 'utf8');
  const written = [...source.matchAll(/Action:\s+"(admin\.forum\.[a-z.]+)"/g)].map(([, action]) => action);
  assert.ok(written.includes('admin.forum.post.visibility') && written.includes('admin.forum.post.supersede'));
  for (const action of written) assert.notEqual(auditName(action), action, action);
  for (const action of ['hide', 'unhide']) assert.equal(auditName(`admin.forum.post.${action}`), `admin.forum.post.${action}`);
});

// BO-113: what was asked before the page was left neither holds it back nor
// writes on it. An answer can take 30 seconds.
test('security: a command without an answer does not leave the page empty when it is opened again', async () => {
  let answer;
  const page = await mount(server('NONE', { [PATH]: () => new Promise((resolve) => { answer = () => resolve(enrolment()); }) }));
  await openSecurity(page);
  await start(page);
  page.window.popTo('/admin/overview/');
  await settle();
  page.window.popTo('/admin/security/');
  await settle();
  assert.match(page.byId('security-status').textContent, /^Desativada/);
  assert.equal(page.byId('security-start-form').hidden, false);
  // The command of this visit goes out, and the late answer does not free it.
  const late = answer;
  await start(page, 'right-key-again');
  late();
  await settle();
  assert.equal(page.byId('security-secret').value, '', 'the answer of the earlier visit paints nothing');
  await start(page, 'third');
  assert.deepEqual(sent(page).slice(1).map(([, body]) => body.key), ['right-key', 'right-key-again'], 'one command at a time in one visit');
  answer();
  await settle();
  assert.equal(page.byId('security-secret').value, 'ABCD EFGH');
});
