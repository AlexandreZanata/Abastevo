// Problem reports of app accounts (B-BR-HELP, B-BR-BO-53..56).
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { renderShell } from '../scripts/portal.mjs';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
let app;
before(() => {
  app = compileApp(root);
  // An attachment is always pointed at on the server, never copied into the page.
  URL.createObjectURL = () => assert.fail('an attachment must not become a blob address');
});
after(() => app.cleanup());

const id = (n) => `f0000000-0000-4000-8000-00000000000${n}`;
const at = '2026-12-24T12:00:00Z';
const summary = {
  id: id(1), number: 12, category: 'MAP', subject: 'O mapa fica em branco', status: 'WAITING_SUPPORT',
  public_name: 'Ana Example', message_count: 2, created_at: at, last_message_at: at,
};
const file = (n, more) => ({ id: id(n), kind: 'PICTURE', state: 'READY', bytes: 524288, width: 1080, height: 2400, duration_ms: 0, ...more });
const picture = file(4);
const recording = file(5, { kind: 'RECORDING', bytes: 3 * 1048576, duration_ms: 75_000 });
const report = {
  ...summary, app_version: '3.1.99', os_version: 'Android 16', device_model: 'Example Phone', closed_at: null,
  allowed: ['reply', 'resolve', 'close'],
  messages: [
    { id: id(2), author: 'OWNER', actor: '', body: 'O mapa fica <b>branco</b>\ndepois que abro.', created_at: at, files: [picture, recording, file(6, { state: 'REFUSED' }), file(7, { state: 'REMOVED' })] },
    { id: id(3), author: 'SUPPORT', actor: 'owner', body: 'Qual cidade você escolheu?', created_at: at, files: [] },
  ],
};
const link = (of) => ({ url: `/v1/admin/helpdesk/files/${of.id}/content?expires=1798113900&token=example`, expires_at: at });
const refusal = (status, code) => jsonResponse(status, { error: { code, message: 'x' } });
const OWNER = { owner: true };
const READER = { owner: false, member_name: 'Rita', permissions: ['helpdesk.read'] };
const DETAIL = `GET reports/${summary.id}`;
const REPLY = `POST reports/${summary.id}/reply`;
const CLOSE = `POST reports/${summary.id}/close`;
const RESOLVE = `POST reports/${summary.id}/resolve`;
const openPath = (of) => `POST files/${of.id}/open`;

async function signIn(page) {
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
}
const session = (who) => (input, init) => jsonResponse(200, (init.method ?? 'GET') === 'POST'
  ? { csrf_token: 'fixture-session', expires_at: at }
  : { key_fingerprint: 'fixture', expires_at: at, ...who });

// Opens the page. `answers` maps "METHOD path" to a body, a Response, a promise
// or a function that returns one.
async function open(answers = {}, who = OWNER) {
  const sent = [];
  const reads = [];
  const page = await app.mount({
    background: ['/v1/admin/overview'],
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') return session(who)(input, init);
      const method = init.method ?? 'GET';
      const path = input.split('?')[0].replace('/v1/admin/helpdesk/', '');
      if (method === 'POST') sent.push([path, JSON.parse(init.body), init.headers['Idempotency-Key']]);
      else reads.push(input);
      let answer = answers[`${method} ${path}`];
      if (typeof answer === 'function') answer = answer(input);
      if (answer instanceof Response || answer instanceof Promise) return answer;
      if (answer !== undefined) return jsonResponse(200, answer);
      if (method === 'GET' && path === 'reports') return jsonResponse(200, { items: [summary], next_cursor: '' });
      if (method === 'GET' && path === `reports/${summary.id}`) return jsonResponse(200, report);
      if (method === 'POST' && path.startsWith('reports/')) return jsonResponse(200, { id: summary.id, status: 'WAITING_USER' });
      return refusal(404, 'helpdesk.not-found');
    },
  });
  await signIn(page);
  page.window.popTo('/admin/helpdesk/');
  await settle();
  const list = page.byId('helpdesk-list');
  const detail = page.byId('helpdesk-case');
  return { ...page, sent, reads, list, detail, error: () => page.byId('helpdesk-detail-error').textContent, status: () => page.byId('helpdesk-detail-status').textContent };
}

const names = (node) => node.querySelectorAll('button').map((b) => b.textContent);
const press = (node, text) => {
  const found = node.querySelectorAll('button').find((b) => b.textContent === text);
  assert.ok(found, `no button "${text}" in ${names(node).join(' | ')}`);
  found.click();
  return settle();
};
const openReport = async (page) => {
  page.list.querySelector('button').click();
  await settle();
  return page;
};
const input = (page, name) => page.detail.querySelector(`[id="${name}"]`);
const reportReads = (page) => page.reads.filter((url) => url === `/v1/admin/helpdesk/reports/${summary.id}`).length;
const queueReads = (page) => page.reads.filter((url) => /^\/v1\/admin\/helpdesk\/reports(\?|$)/.test(url));

test('the queue shows who waits, follows the cursor and asks for the chosen state', async () => {
  const unnamed = { ...summary, id: id(8), number: 13, public_name: null, message_count: 1 };
  const page = await open({ 'GET reports': (url) => (url.includes('cursor=') ? { items: [unnamed], next_cursor: '' } : { items: [summary], next_cursor: 'next-1' }) });
  assert.deepEqual(names(page.list), ['#12 · O mapa fica em branco']);
  assert.match(page.list.textContent, /Aguardando suporte.*Mapa.*Ana Example.*2 mensagens/s);
  page.byId('helpdesk-more').click();
  await settle();
  assert.deepEqual(names(page.list), ['#12 · O mapa fica em branco', '#13 · O mapa fica em branco']);
  assert.match(page.list.children[1].textContent, /Sem nome público.*1 mensagem/s);
  assert.equal(new URLSearchParams(queueReads(page).at(-1).split('?')[1]).get('cursor'), 'next-1');
  assert.equal(page.byId('helpdesk-more').hidden, true);

  page.byId('helpdesk-filter').value = 'RESOLVED';
  page.byId('helpdesk-filter').dispatch('change');
  await settle();
  const query = new URLSearchParams(queueReads(page).at(-1).split('?')[1]);
  assert.equal(query.get('status'), 'RESOLVED');
  assert.equal(query.get('cursor'), null);
});

test('a state without reports says so', async () => {
  const page = await open({ 'GET reports': { items: [], next_cursor: '' } });
  assert.equal(page.byId('helpdesk-status').textContent, 'Nenhum chamado nesta situação.');
});

test('a report shows the diagnostics and the messages as plain text, and opens no file by itself', async () => {
  const page = await openReport(await open());
  const shown = page.detail.textContent;
  assert.match(shown, /3\.1\.99.*Android 16.*Example Phone/s);
  assert.ok(shown.includes('O mapa fica <b>branco</b>\ndepois que abro.'), 'the text stays as written');
  assert.match(shown, /Suporte · Dono.*Qual cidade você escolheu\?/s);
  assert.equal(page.byId('helpdesk-detail').hidden, false);
  assert.equal(page.detail.querySelectorAll('img').length + page.detail.querySelectorAll('video').length, 0);
  assert.deepEqual(page.sent, []);
  // Only a processed file can be opened; the others say what happened.
  assert.deepEqual(names(page.detail).filter((name) => name.startsWith('Abrir')), ['Abrir imagem', 'Abrir gravação']);
  assert.match(shown, /Arquivo recusado/);
  assert.match(shown, /Apagado pelo prazo de guarda/);
  assert.match(shown, /1 min 15 s.*3 MB/s);
});

test('an attachment is pointed at only after the audited opening, and a recording waits for play', async () => {
  const page = await openReport(await open({ [openPath(picture)]: link(picture), [openPath(recording)]: link(recording) }));
  await press(page.detail, 'Abrir imagem');
  await press(page.detail, 'Abrir gravação');
  assert.deepEqual(page.sent.map(([path]) => path), [`files/${picture.id}/open`, `files/${recording.id}/open`]);
  for (const [, body, key] of page.sent) {
    assert.deepEqual(Object.keys(body), ['reason']);
    assert.ok(body.reason.length >= 10 && body.reason.length <= 500);
    assert.match(key, /^[0-9a-f-]{36}$/);
  }
  assert.notEqual(page.sent[0][2], page.sent[1][2]);
  assert.equal(page.detail.querySelector('img').getAttribute('src'), link(picture).url);
  const video = page.detail.querySelector('video');
  assert.equal(video.getAttribute('src'), link(recording).url);
  assert.equal(video.getAttribute('preload'), 'none');
  assert.equal(video.getAttribute('autoplay'), null);
});

test('a refused opening says why, and trying again is a new operation', async () => {
  let refused = true;
  const page = await openReport(await open({ [openPath(picture)]: () => (refused ? refusal(404, 'helpdesk.not-found') : link(picture)) }));
  await press(page.detail, 'Abrir imagem');
  assert.match(page.error(), /indisponível/);
  assert.equal(page.detail.querySelector('img'), null);
  refused = false;
  await press(page.detail, 'Abrir imagem');
  assert.notEqual(page.sent[0][2], page.sent[1][2]);
  assert.equal(page.error(), '');
  assert.ok(page.detail.querySelector('img'));
});

test('an attachment that no longer loads can be opened again', async () => {
  const page = await openReport(await open({ [openPath(recording)]: link(recording) }));
  await press(page.detail, 'Abrir gravação');
  page.detail.querySelector('video').dispatch('error');
  assert.equal(page.detail.querySelector('video'), null);
  assert.match(page.error(), /abra de novo/);
  await press(page.detail, 'Abrir gravação');
  assert.ok(page.detail.querySelector('video'));
  assert.equal(page.sent.length, 2);
});

test('an answer goes with the choice to resolve, and the report is read again', async () => {
  const page = await openReport(await open());
  input(page, 'helpdesk-reply').value = '  Atualize o aplicativo e abra o mapa.  ';
  page.detail.querySelector('input[type="checkbox"]').checked = true;
  await press(page.detail, 'Enviar resposta');
  const [path, body] = page.sent[0];
  assert.equal(path, `reports/${summary.id}/reply`);
  assert.deepEqual(Object.keys(body).sort(), ['body', 'reason', 'resolve']);
  assert.equal(body.body, 'Atualize o aplicativo e abra o mapa.');
  assert.equal(body.resolve, true);
  assert.ok(body.reason.length >= 10 && !body.reason.includes(body.body), 'the audit reason never repeats the message');
  assert.equal(reportReads(page), 2);
  assert.equal(queueReads(page).length, 2);
  assert.match(page.status(), /resolvido/);
  assert.equal(input(page, 'helpdesk-reply').value, '');
});

test('an empty answer is not sent', async () => {
  const page = await openReport(await open());
  input(page, 'helpdesk-reply').value = '   ';
  await press(page.detail, 'Enviar resposta');
  assert.deepEqual(page.sent, []);
  assert.match(page.error(), /Escreva/);
});

test('after a lost answer the same text repeats the same operation', async () => {
  let lost = true;
  const page = await openReport(await open({ [REPLY]: () => (lost ? Promise.reject(new Error('offline')) : { id: summary.id, status: 'WAITING_USER' }) }));
  input(page, 'helpdesk-reply').value = 'Atualize o aplicativo.';
  await press(page.detail, 'Enviar resposta');
  assert.match(page.error(), /rede/);
  assert.equal(input(page, 'helpdesk-reply').value, 'Atualize o aplicativo.', 'the text is not lost');
  lost = false;
  await press(page.detail, 'Enviar resposta');
  assert.equal(page.sent.length, 2);
  assert.equal(page.sent[0][2], page.sent[1][2]);
  assert.equal(page.status(), 'Resposta enviada.');
});

test('a report closed meanwhile is read again and the refusal is said', async () => {
  let closed = false;
  const page = await openReport(await open({
    [DETAIL]: () => (closed ? { ...report, status: 'CLOSED', closed_at: at, allowed: [] } : report),
    [REPLY]: () => { closed = true; return refusal(409, 'helpdesk.conflict'); },
  }));
  input(page, 'helpdesk-reply').value = 'Atualize o aplicativo.';
  await press(page.detail, 'Enviar resposta');
  assert.match(page.detail.textContent, /Chamado encerrado\. Não recebe mais respostas\./);
  assert.match(page.error(), /não aceita mais esta ação/);
  assert.equal(input(page, 'helpdesk-reply'), null);
});

test('closing asks first, and works without a written reason', async () => {
  const page = await openReport(await open());
  const questions = [];
  let agree = false;
  page.window.confirm = (question) => { questions.push(question); return agree; };
  await press(page.detail, 'Encerrar chamado');
  assert.deepEqual(page.sent, []);
  agree = true;
  await press(page.detail, 'Encerrar chamado');
  assert.match(questions.at(-1), /#12.*não reabre/s);
  const [path, body] = page.sent[0];
  assert.equal(`POST ${path}`, CLOSE);
  assert.deepEqual(Object.keys(body), ['reason']);
  assert.ok(body.reason.length >= 10);
  assert.equal(page.status(), 'Chamado encerrado.');
});

test('a written reason is kept, and one too short is not sent', async () => {
  const page = await openReport(await open());
  input(page, 'helpdesk-reason').value = 'curto';
  await press(page.detail, 'Marcar como resolvido');
  assert.deepEqual(page.sent, []);
  assert.match(page.error(), /Motivo/);
  input(page, 'helpdesk-reason').value = 'Resolvido por telefone com a pessoa';
  await press(page.detail, 'Marcar como resolvido');
  assert.equal(`POST ${page.sent[0][0]}`, RESOLVE);
  assert.deepEqual(page.sent[0][1], { reason: 'Resolvido por telefone com a pessoa' });
});

test('the panel offers only the actions the server lists', async () => {
  const reader = await openReport(await open({ [DETAIL]: { ...report, allowed: [] } }, READER));
  assert.deepEqual(names(reader.detail).filter((name) => !name.startsWith('Abrir')), []);
  assert.match(reader.detail.textContent, /ler, mas não responder/);
  const resolved = await openReport(await open({ [DETAIL]: { ...report, status: 'RESOLVED', allowed: ['reply', 'close'] } }));
  assert.deepEqual(names(resolved.detail).filter((name) => !name.startsWith('Abrir')), ['Enviar resposta', 'Encerrar chamado']);
});

test('leaving the page drops the conversation, and a late address is not used', async () => {
  let answer;
  const page = await openReport(await open({
    [openPath(picture)]: link(picture),
    [openPath(recording)]: () => new Promise((resolve) => { answer = resolve; }),
  }));
  await press(page.detail, 'Abrir imagem');
  await press(page.detail, 'Abrir gravação');
  page.window.popTo('/admin/overview/');
  await settle();
  answer(jsonResponse(200, link(recording)));
  await settle();
  assert.equal(page.detail.textContent, '');
  assert.equal(page.detail.querySelectorAll('img').length + page.detail.querySelectorAll('video').length, 0);
  assert.equal(page.list.textContent, '');
  assert.equal(page.byId('helpdesk-detail').hidden, true);
});

test('the first screen counts the waiting reports and leads to them', async () => {
  const page = await app.mount({
    home: false,
    background: [],
    fetchHandler(url, init) {
      if (url === '/v1/admin/session') return session(READER)(url, init);
      if (url === '/v1/admin/overview') return jsonResponse(200, { items: [{ area: 'helpdesk', count: 3 }] });
      return jsonResponse(200, { items: [], next_cursor: '' });
    },
  });
  await signIn(page);
  const list = page.byId('overview-list');
  assert.match(list.textContent, /3Chamados aguardando resposta/);
  assert.match(page.byId('count-helpdesk').textContent, /^3/);
  list.querySelector('button').click();
  await settle();
  assert.equal(page.window.location.pathname, '/admin/helpdesk/');
  assert.equal(page.byId('view-helpdesk').hidden, false);
});

test('without the permission the page does not open and nothing is asked for', async () => {
  const page = await open({}, { owner: false, member_name: 'Gil', permissions: ['moderation.read'] });
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-helpdesk').hidden, true);
  assert.deepEqual(page.reads.filter((url) => url.startsWith('/v1/admin/helpdesk/')), []);
});

test('the menu has the page and the audit names what was done there', async () => {
  const html = renderShell(fs.readFileSync(path.join(root, 'static', 'app', 'index.html'), 'utf8'));
  assert.match(html, /href="\/admin\/helpdesk\/"[^>]*>.*?Chamados.*?id="count-helpdesk"/s);
  const { auditName } = await import(pathToFileURL(path.join(app.outDir, 'audit.js')).href);
  for (const action of ['reply', 'resolve', 'close', 'file']) {
    assert.notEqual(auditName(`admin.helpdesk.${action}`), `admin.helpdesk.${action}`);
  }
});
