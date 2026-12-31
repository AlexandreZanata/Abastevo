// Problem reports of app accounts (B-BR-HELP, B-BR-BO-53..57).
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { renderShell } from '../scripts/portal.mjs';
import { compileApp, FakeElement, jsonResponse, settle } from './support/fake-dom.mjs';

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
async function open(answers = {}, who = OWNER, address = '/admin/login/') {
  const sent = [];
  const reads = [];
  const page = await app.mount({
    path: address,
    background: [],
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
      if (path === '/v1/admin/overview') return jsonResponse(200, { items: [] });
      if (method === 'GET' && path === 'reports') return jsonResponse(200, { items: [summary], next_cursor: '' });
      if (method === 'GET' && path === `reports/${summary.id}`) return jsonResponse(200, report);
      if (method === 'POST' && path.startsWith('reports/')) return jsonResponse(200, { id: summary.id, status: 'WAITING_USER' });
      return refusal(404, 'helpdesk.not-found');
    },
  });
  await signIn(page);
  // The double does not select the first option by itself, as a browser does.
  page.byId('helpdesk-filter').value = 'WAITING_SUPPORT';
  // A sign-in that was asked for this page by its address comes back to it.
  page.window.popTo(address === '/admin/login/' ? '/admin/helpdesk/' : address);
  await settle();
  const list = page.byId('helpdesk-list');
  const detail = page.byId('helpdesk-case');
  return { ...page, sent, reads, list, detail, error: () => page.byId('helpdesk-detail-error').textContent, status: () => page.byId('helpdesk-detail-status').textContent };
}

const names = (node) => node.querySelectorAll('button').map((b) => b.textContent);
// Leaving the report and showing the reason field change nothing on the server.
const actions = (node) => names(node).filter((name) => !name.startsWith('Abrir') && name !== 'Voltar à fila' && !name.startsWith('Motivo'));
const byClass = (node, name) => node.querySelectorAll('[class]').filter((child) => child.getAttribute('class').split(' ').includes(name));
const texts = (node, name) => byClass(node, name).map((child) => child.textContent);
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
  assert.deepEqual(texts(page.list, 'hd-from'), ['Ana Example · #12 · Mapa']);
  assert.match(page.list.textContent, /#12.*O mapa fica em branco.*Mapa · 2 mensagens.*Ana Example.*Aguardando suporte/s);
  assert.doesNotMatch(page.list.textContent, /#0|000/);
  assert.equal(page.byId('helpdesk-count').textContent, '1+ esperando resposta, o mais antigo primeiro');
  page.byId('helpdesk-more').click();
  await settle();
  assert.deepEqual(texts(page.list, 'hd-from'), ['Ana Example · #12 · Mapa', 'Sem nome público · #13 · Mapa']);
  assert.match(page.list.children[1].textContent, /1 mensagem.*Sem nome público/s);
  assert.equal(page.byId('helpdesk-count').textContent, '2 esperando resposta, o mais antigo primeiro');
  assert.equal(new URLSearchParams(queueReads(page).at(-1).split('?')[1]).get('cursor'), 'next-1');
  assert.equal(page.byId('helpdesk-more').hidden, true);

  page.byId('helpdesk-filter').value = 'RESOLVED';
  page.byId('helpdesk-filter').dispatch('change');
  await settle();
  const query = new URLSearchParams(queueReads(page).at(-1).split('?')[1]);
  assert.equal(query.get('status'), 'RESOLVED');
  assert.equal(query.get('cursor'), null);
  assert.equal(page.byId('helpdesk-count').textContent, '1+ chamados');
});

test('the queue shows the last message when the server sends it', async () => {
  const items = [
    { ...summary, last_message_author: 'OWNER', last_message_preview: 'Fechei e abri de novo.' },
    { ...summary, id: id(8), number: 13, status: 'WAITING_USER', last_message_author: 'SUPPORT', last_message_preview: 'Qual cidade você escolheu?' },
    { ...summary, id: id(9), number: 14, last_message_author: 'SUPPORT', last_message_preview: '' },
    { ...summary, id: id(1), number: 15 },
  ];
  const page = await open({ 'GET reports': { items, next_cursor: '' } });
  assert.deepEqual(texts(page.list, 'hd-preview'), ['Fechei e abri de novo.', 'Suporte: Qual cidade você escolheu?']);
  // Only a report that waits for support carries the mark.
  assert.deepEqual(page.list.children.map((row) => byClass(row, 'hd-dot').length), [1, 0, 1, 1]);
  assert.doesNotMatch(page.list.textContent, /undefined|null/);
});

test('a state without reports says so', async () => {
  const page = await open({ 'GET reports': { items: [], next_cursor: '' } });
  assert.equal(page.byId('helpdesk-status').textContent, 'Nenhum chamado nesta situação.');
  assert.equal(page.byId('helpdesk-count').textContent, '');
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
  assert.match(shown, /Gravação 1:15 · 3 MB/);
  assert.match(shown, /#12/);
  assert.equal(page.list.querySelector('button').getAttribute('aria-current'), 'true');
});

test('Protocolo has three steps, and says where the report is', async () => {
  const stepsFor = async (status) => {
    const page = await openReport(await open({ [DETAIL]: { ...report, status, closed_at: status === 'CLOSED' ? at : null, allowed: [] } }));
    const steps = byClass(page.detail, 'hd-steps')[0].children;
    return {
      names: steps.map((step) => step.children[1].textContent),
      now: steps.findIndex((step) => step.getAttribute('aria-current') === 'step'),
      said: byClass(page.detail, 'hd-progress')[0].querySelector('p').textContent,
    };
  };
  const open3 = ['Em análise', 'Respondido', 'Resolvido'];
  assert.deepEqual(await stepsFor('WAITING_SUPPORT'), { names: open3, now: 0, said: 'Situação: Aguardando suporte' });
  assert.deepEqual(await stepsFor('WAITING_USER'), { names: open3, now: 1, said: 'Situação: Aguardando a pessoa' });
  assert.deepEqual(await stepsFor('RESOLVED'), { names: open3, now: 2, said: 'Situação: Resolvido' });
  assert.deepEqual(await stepsFor('CLOSED'), { names: ['Em análise', 'Respondido', 'Encerrado'], now: 2, said: 'Situação: Encerrado' });
});

test('changing the view asks for nothing and keeps what was written and opened', async () => {
  const page = await openReport(await open({ [openPath(picture)]: link(picture) }));
  const view = () => page.byId('view-helpdesk').getAttribute('data-look');
  const pressed = () => ['conversa', 'protocolo'].map((look) => page.byId(`helpdesk-look-${look}`).getAttribute('aria-pressed'));
  assert.equal(view(), 'conversa');
  assert.equal(page.window.location.search, '');
  await press(page.detail, 'Abrir imagem');
  const image = page.detail.querySelector('img');
  const answer = input(page, 'helpdesk-reply');
  answer.value = 'Ainda escrevendo';
  page.detail.querySelector('input[type="checkbox"]').checked = true;
  input(page, 'helpdesk-reason').value = 'Motivo escrito antes da troca';
  const asked = [page.reads.length, page.sent.length];

  for (const look of ['protocolo', 'conversa', 'protocolo']) {
    page.byId(`helpdesk-look-${look}`).click();
    await settle();
    assert.equal(view(), look);
    assert.equal(page.window.location.pathname, '/admin/helpdesk/');
    assert.equal(page.window.location.search, look === 'conversa' ? '' : '?view=protocolo');
  }
  assert.deepEqual(pressed(), ['false', 'true']);
  assert.deepEqual([page.reads.length, page.sent.length], asked);
  assert.equal(page.detail.querySelector('img'), image, 'the opened file is the same element');
  assert.equal(input(page, 'helpdesk-reply'), answer);
  assert.equal(answer.value, 'Ainda escrevendo');
  assert.equal(page.detail.querySelector('input[type="checkbox"]').checked, true);
  assert.equal(input(page, 'helpdesk-reason').value, 'Motivo escrito antes da troca');
  assert.equal(byClass(page.detail, 'hd-state')[0].getAttribute('data-open'), 'true', 'a written reason stays in sight');

  // The choice is kept when the person leaves and comes back.
  page.window.popTo('/admin/overview/');
  await settle();
  page.window.popTo('/admin/helpdesk/');
  await settle();
  assert.equal(view(), 'protocolo');
  assert.equal(page.window.location.search, '?view=protocolo');
});

test('the address can ask for Protocolo, also from before the sign-in', async () => {
  const early = await open({}, OWNER, '/admin/helpdesk/?view=protocolo');
  assert.equal(early.byId('view-helpdesk').getAttribute('data-look'), 'protocolo');
  // Sign-in lands on the first screen, whose address says nothing about the view.
  early.window.popTo('/admin/overview/');
  await settle();
  early.window.popTo('/admin/helpdesk/');
  await settle();
  assert.equal(early.window.location.search, '?view=protocolo');
  const page = await open();
  page.window.popTo('/admin/helpdesk/?view=protocolo');
  await settle();
  assert.equal(page.byId('view-helpdesk').getAttribute('data-look'), 'protocolo');
  assert.equal(page.window.location.search, '?view=protocolo');
  page.window.popTo('/admin/helpdesk/?view=conversa');
  await settle();
  assert.equal(page.byId('view-helpdesk').getAttribute('data-look'), 'conversa');
  assert.equal(page.window.location.search, '');
  page.window.popTo('/admin/helpdesk/?view=other');
  await settle();
  assert.equal(page.byId('view-helpdesk').getAttribute('data-look'), 'conversa');
});

test('each side of the conversation is marked and named', async () => {
  const messages = [...report.messages, { id: id(9), author: 'SUPPORT', actor: `member:${id(9)}`, body: 'Vou verificar.', created_at: '2026-12-25T12:00:00Z', files: [] }];
  const page = await openReport(await open({ [DETAIL]: { ...report, messages } }));
  const items = byClass(page.detail, 'hd-thread')[0].querySelector('ol').children;
  assert.deepEqual(items.map((item) => item.getAttribute('data-from')), ['person', 'support', 'support']);
  assert.deepEqual(texts(page.detail, 'hd-author').map((line) => line.split(' · ').slice(0, -1).join(' · ')), ['Ana Example', 'Suporte · Dono', 'Suporte · Equipe']);
  assert.doesNotMatch(page.detail.textContent, /member:/);
  // A new day is announced once.
  assert.equal(byClass(page.detail, 'hd-day').length, 2);
});

test('the optional reason waits behind its own button in Conversa', async () => {
  const page = await openReport(await open());
  const state = byClass(page.detail, 'hd-state')[0];
  const toggle = state.querySelectorAll('button').find((b) => b.textContent.startsWith('Motivo'));
  assert.equal(state.getAttribute('data-open'), 'false');
  toggle.click();
  assert.equal(state.getAttribute('data-open'), 'true');
  assert.equal(toggle.getAttribute('aria-expanded'), 'true');
  toggle.click();
  assert.equal(state.getAttribute('data-open'), 'false');
  input(page, 'helpdesk-reason').value = 'Resolvido por telefone';
  toggle.click();
  toggle.click();
  assert.equal(state.getAttribute('data-open'), 'true', 'what was written is not hidden');
  assert.deepEqual(page.sent, []);
});

test('going back drops the report and returns to its row', async () => {
  const page = await openReport(await open({ [openPath(picture)]: link(picture) }));
  await press(page.detail, 'Abrir imagem');
  const reads = page.reads.length;
  await press(page.detail, 'Voltar à fila');
  assert.equal(page.byId('helpdesk-detail').hidden, true);
  assert.equal(page.detail.textContent, '');
  assert.equal(page.list.querySelector('button').getAttribute('aria-current'), 'false');
  assert.equal(page.reads.length, reads);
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

test('a picture is brought on screen again once it has a size', async () => {
  const page = await openReport(await open({ [openPath(picture)]: link(picture) }));
  await press(page.detail, 'Abrir imagem');
  const image = page.detail.querySelector('img');
  const asked = [];
  image.scrollIntoView = (how) => asked.push(how);
  image.dispatch('load');
  assert.deepEqual(asked, [{ block: 'nearest' }]);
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

test('a recording this browser cannot play says so, and offers no retry', async () => {
  // What Chrome reports for HEVC without sound, a broken stream, and HEVC beside
  // sound, which raises no error and has no picture.
  const failures = [
    ['error', { error: { code: 4, message: 'PipelineStatus::DEMUXER_ERROR_NO_SUPPORTED_STREAMS: FFmpegDemuxer: no supported streams' } }],
    ['error', { error: { code: 3, message: '' } }],
    ['loadedmetadata', { videoWidth: 0 }],
  ];
  for (const [event, state] of failures) {
    const page = await openReport(await open({ [openPath(recording)]: link(recording) }));
    await press(page.detail, 'Abrir gravação');
    const video = page.detail.querySelector('video');
    Object.assign(video, state);
    video.dispatch(event);
    assert.equal(page.detail.querySelector('video'), null);
    const said = byClass(page.detail, 'hd-shot').map((shot) => shot.textContent).join(' ');
    assert.match(said, /Este navegador não reproduz este vídeo\. Use outro navegador\./);
    assert.doesNotMatch(`${said} ${page.error()}`, /de novo|novamente/);
    assert.ok(!names(page.detail).includes('Abrir gravação'), 'another opening would be audited for nothing');
    assert.equal(page.detail.querySelector('a'), null, 'no download link');
  }
});

test('a recording that has a picture stays on screen', async () => {
  const page = await openReport(await open({ [openPath(recording)]: link(recording) }));
  await press(page.detail, 'Abrir gravação');
  const video = page.detail.querySelector('video');
  video.videoWidth = 1080;
  video.dispatch('loadedmetadata');
  assert.equal(page.detail.querySelector('video'), video);
});

test('a refused or expired address is not blamed on the browser', async (t) => {
  // Chrome answers code 4 to a refused address too.
  const refused = await openReport(await open({ [openPath(recording)]: link(recording) }));
  await press(refused.detail, 'Abrir gravação');
  const video = refused.detail.querySelector('video');
  video.error = { code: 4, message: 'MEDIA_ELEMENT_ERROR: Format error' };
  video.dispatch('error');
  assert.match(refused.error(), /abra de novo/);
  assert.ok(names(refused.detail).includes('Abrir gravação'));

  const late = await openReport(await open({ [openPath(recording)]: link(recording) }));
  await press(late.detail, 'Abrir gravação');
  const later = Date.now() + 5 * 60_000 + 1000;
  t.mock.method(Date, 'now', () => later);
  const expired = late.detail.querySelector('video');
  expired.error = { code: 4, message: '' };
  expired.dispatch('error');
  assert.match(late.error(), /abra de novo/);
  assert.ok(names(late.detail).includes('Abrir gravação'));
});

const badge = (page) => (page.byId('count-helpdesk').hidden ? 0 : Number.parseInt(page.byId('count-helpdesk').textContent, 10));
const counts = (page) => page.reads.filter((url) => url === '/v1/admin/overview').length;
const OVERVIEW = 'GET /v1/admin/overview';
const waitingCount = (count) => ({ items: [{ area: 'helpdesk', count }] });
const answerIt = (page) => {
  input(page, 'helpdesk-reply').value = 'Atualize o aplicativo.';
  return press(page.detail, 'Enviar resposta');
};

test('the menu follows the waiting queue without another request', async () => {
  let waiting = [summary, { ...summary, id: id(8), number: 13 }];
  const page = await openReport(await open({
    'GET reports': () => ({ items: waiting, next_cursor: '' }),
    [REPLY]: () => { waiting = waiting.slice(1); return { id: summary.id, status: 'WAITING_USER' }; },
    [CLOSE]: () => { waiting = []; return { id: summary.id, status: 'CLOSED' }; },
  }));
  assert.equal(badge(page), 2);
  await answerIt(page);
  assert.equal(badge(page), 1);
  await press(page.detail, 'Encerrar chamado');
  assert.equal(badge(page), 0);
  assert.equal(counts(page), 0);
});

test('the menu asks for the count when the queue on screen does not hold it', async () => {
  for (const [filter, next_cursor] of [['WAITING_USER', ''], ['WAITING_SUPPORT', 'next-1']]) {
    const page = await open({ 'GET reports': { items: [summary], next_cursor }, [OVERVIEW]: waitingCount(21) });
    page.byId('helpdesk-filter').value = filter;
    page.byId('helpdesk-filter').dispatch('change');
    await settle();
    await openReport(page);
    assert.equal(counts(page), 0);
    await press(page.detail, 'Marcar como resolvido');
    assert.equal(counts(page), 1);
    assert.equal(badge(page), 21);
  }
});

test('an answer that lands after the report was left still reaches the menu', async () => {
  let answer;
  const page = await openReport(await open({ [REPLY]: () => new Promise((resolve) => { answer = resolve; }) }));
  assert.equal(badge(page), 1);
  await answerIt(page);
  await press(page.detail, 'Voltar à fila');
  answer(jsonResponse(200, { id: summary.id, status: 'WAITING_USER' }));
  await settle();
  assert.equal(counts(page), 1);
  assert.equal(badge(page), 0);
  assert.equal(page.byId('helpdesk-detail').hidden, true);
});

test('a count that cannot be read does not undo what was sent', async () => {
  const page = await openReport(await open({
    'GET reports': { items: [summary], next_cursor: 'next-1' },
    [OVERVIEW]: () => refusal(503, 'helpdesk.unavailable'),
  }));
  await answerIt(page);
  assert.equal(counts(page), 1);
  assert.equal(page.status(), 'Resposta enviada.');
  assert.equal(page.error(), '');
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
  assert.deepEqual(actions(reader.detail), []);
  assert.match(reader.detail.textContent, /ler, mas não responder/);
  const resolved = await openReport(await open({ [DETAIL]: { ...report, status: 'RESOLVED', allowed: ['reply', 'close'] } }));
  assert.deepEqual(actions(resolved.detail), ['Encerrar chamado', 'Enviar resposta']);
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

test('opening a report says it is loading, and can be left before the answer', async () => {
  let answer;
  const page = await openReport(await open({ [DETAIL]: () => new Promise((resolve) => { answer = resolve; }) }));
  assert.equal(page.byId('helpdesk-detail').hidden, false);
  assert.equal(page.status(), 'Carregando…');
  await press(page.detail, 'Voltar à fila');
  assert.equal(page.byId('helpdesk-detail').hidden, true);
  answer(jsonResponse(200, report));
  await settle();
  assert.equal(page.detail.textContent, '');

  await openReport(page);
  answer(jsonResponse(200, report));
  await settle();
  assert.equal(page.status(), '');
  assert.match(page.detail.textContent, /Qual cidade/);
  assert.equal(names(page.detail).filter((name) => name === 'Voltar à fila').length, 1);
});

test('a report that cannot be read gives the queue back with the reason', async () => {
  const page = await openReport(await open({ [DETAIL]: () => refusal(404, 'helpdesk.not-found') }));
  assert.equal(page.byId('helpdesk-detail').hidden, true);
  assert.equal(page.detail.textContent, '');
  assert.equal(page.status(), '');
  assert.match(page.byId('helpdesk-error').textContent, /indisponível/);
  assert.equal(FakeElement.focused, page.list.querySelector('button'));
});

test('what happens to an action of the open report is brought on screen', async () => {
  let conflicted = false;
  const page = await openReport(await open({
    [openPath(picture)]: () => refusal(404, 'helpdesk.not-found'),
    [openPath(recording)]: link(recording),
    [REPLY]: () => (conflicted ? refusal(409, 'helpdesk.conflict') : { id: summary.id, status: 'WAITING_USER' }),
  }));
  const shown = [];
  for (const name of ['helpdesk-detail-status', 'helpdesk-detail-error']) {
    const line = page.byId(name);
    line.scrollIntoView = (how) => {
      assert.deepEqual(how, { block: 'nearest' });
      shown.push(line.textContent);
    };
  }
  await press(page.detail, 'Abrir imagem');
  assert.match(shown.at(-1), /indisponível/);
  await press(page.detail, 'Abrir gravação');
  page.detail.querySelector('video').dispatch('error');
  assert.match(shown.at(-1), /abra de novo/);
  await press(page.detail, 'Enviar resposta');
  assert.equal(shown.at(-1), 'Escreva a resposta.');
  input(page, 'helpdesk-reason').value = 'curto';
  await press(page.detail, 'Marcar como resolvido');
  assert.match(shown.at(-1), /Motivo/);
  input(page, 'helpdesk-reason').value = '';
  await answerIt(page);
  assert.equal(shown.at(-1), 'Resposta enviada.');
  conflicted = true;
  await answerIt(page);
  assert.match(shown.at(-1), /não aceita mais esta ação/);
});

test('what was written stays when the server answers conflict', async () => {
  let conflicted = false;
  const page = await openReport(await open({
    [DETAIL]: () => (conflicted ? { ...report, status: 'WAITING_USER' } : report),
    [REPLY]: () => { conflicted = true; return refusal(409, 'helpdesk.conflict'); },
  }));
  input(page, 'helpdesk-reply').value = 'Uma resposta longa.';
  input(page, 'helpdesk-reason').value = 'Atendimento por telefone';
  await press(page.detail, 'Enviar resposta');
  assert.equal(reportReads(page), 2);
  assert.equal(input(page, 'helpdesk-reply').value, 'Uma resposta longa.');
  assert.equal(input(page, 'helpdesk-reason').value, 'Atendimento por telefone');
  assert.equal(byClass(page.detail, 'hd-state')[0].getAttribute('data-open'), 'true');
  assert.match(page.error(), /não aceita mais esta ação/);
});

test('a conflict that arrives after another report was opened writes nothing there', async () => {
  const other = { ...summary, id: id(8), number: 13 };
  let answer;
  const page = await openReport(await open({
    'GET reports': { items: [summary, other], next_cursor: '' },
    [`GET reports/${other.id}`]: { ...report, ...other },
    [REPLY]: () => new Promise((resolve) => { answer = resolve; }),
  }));
  input(page, 'helpdesk-reply').value = 'Para o primeiro.';
  await press(page.detail, 'Enviar resposta');
  page.list.querySelectorAll('button')[1].click();
  await settle();
  answer(refusal(409, 'helpdesk.conflict'));
  await settle();
  assert.equal(input(page, 'helpdesk-reply').value, '');
});

// A reply held back until the test settles it, so the person can move meanwhile.
const second = { ...summary, id: id(8), number: 13 };
async function sending() {
  const held = [];
  let sent;
  const page = await openReport(await open({
    'GET reports': { items: [summary, second], next_cursor: '' },
    [`GET reports/${second.id}`]: { ...report, ...second },
    [openPath(picture)]: link(picture),
    [DETAIL]: () => (sent === undefined ? report : { ...report, status: 'WAITING_USER', messages: [...report.messages, sent] }),
    [REPLY]: () => new Promise((resolve, reject) => held.push({ resolve, reject })),
  }));
  input(page, 'helpdesk-reply').value = 'Atualize o aplicativo.';
  page.detail.querySelector('input[type="checkbox"]').checked = true;
  await press(page.detail, 'Enviar resposta');
  const row = async (index) => {
    page.list.querySelectorAll('button')[index].click();
    await settle();
  };
  const answer = async (response) => {
    if (response instanceof Response) held.shift().resolve(response);
    else held.shift().reject(response);
    await settle();
  };
  const accept = () => {
    sent = { id: id(9), author: 'SUPPORT', actor: 'owner', body: 'Atualize o aplicativo.', created_at: at, files: [] };
    return answer(jsonResponse(200, { id: summary.id, status: 'WAITING_USER' }));
  };
  const form = () => [input(page, 'helpdesk-reply').value, page.detail.querySelector('input[type="checkbox"]').checked];
  return { page, row, answer, accept, form };
}

test('the report being answered is read again also when its row was clicked meanwhile', async () => {
  const { page, row, accept, form } = await sending();
  await row(0);
  assert.deepEqual(form(), ['', false]);
  await accept();
  assert.equal(reportReads(page), 3);
  assert.match(byClass(page.detail, 'hd-thread')[0].textContent, /Atualize o aplicativo\./);
  assert.match(page.status(), /Resposta enviada/);
  assert.equal(page.sent.length, 1);
});

test('a form written in after its row was clicked again stays, with the confirmation above it', async () => {
  const { page, row, accept, form } = await sending();
  await row(0);
  input(page, 'helpdesk-reply').value = 'Outra linha.';
  const box = input(page, 'helpdesk-reply');
  await accept();
  assert.equal(input(page, 'helpdesk-reply'), box, 'the field being typed in is not rebuilt');
  assert.deepEqual(form(), ['Outra linha.', false]);
  assert.match(page.status(), /Resposta enviada/);
  assert.equal(page.sent.length, 1);
});

test('a box ticked or a file opened after the row was clicked again is not read away', async () => {
  for (const use of [
    (page) => { page.detail.querySelector('input[type="checkbox"]').checked = true; },
    (page) => press(page.detail, 'Abrir imagem'),
  ]) {
    const { page, row, accept } = await sending();
    await row(0);
    await use(page);
    const reads = reportReads(page);
    await accept();
    assert.equal(reportReads(page), reads);
    assert.match(page.status(), /Resposta enviada/);
  }
});

test('a failure that arrives under another report names its own', async () => {
  for (const failure of [refusal(503, 'helpdesk.unavailable'), refusal(409, 'helpdesk.conflict'), new Error('offline')]) {
    const { page, row, answer, form } = await sending();
    await row(1);
    await answer(failure);
    assert.match(page.error(), /^Chamado #12, envio não confirmado: \S/);
    assert.deepEqual(form(), ['', false], 'nothing of #12 is written under #13');
    await row(0);
    assert.deepEqual(form(), ['Atualize o aplicativo.', true], 'what was not sent waits under #12');
    assert.equal(page.status(), KEPT);
    assert.equal(page.error(), '');
  }
});

// B-BR-BO-54.
test('a report is not resolved or closed over an answer that was not sent', async () => {
  const page = await openReport(await open());
  page.window.confirm = () => assert.fail('nothing to confirm yet');
  for (const action of ['Marcar como resolvido', 'Encerrar chamado']) {
    input(page, 'helpdesk-reply').value = 'Quase pronta.';
    await press(page.detail, action);
    assert.equal(page.error(), 'Há uma resposta escrita e não enviada. Envie ou apague a resposta antes.');
    assert.equal(input(page, 'helpdesk-reply').value, 'Quase pronta.');
    assert.deepEqual(page.sent, []);
  }
  input(page, 'helpdesk-reply').value = '   ';
  await press(page.detail, 'Marcar como resolvido');
  assert.deepEqual(page.sent.map(([path]) => path), [`reports/${summary.id}/resolve`]);
});

test('a report whose answer is on its way says so, and one of another report is waited for', async () => {
  const { page, row, accept } = await sending();
  await press(page.detail, 'Encerrar chamado');
  assert.equal(page.error(), 'A resposta está sendo enviada. Espere a confirmação.');
  await row(1);
  input(page, 'helpdesk-reply').value = 'Para o segundo.';
  await press(page.detail, 'Enviar resposta');
  assert.match(page.error(), /envio anterior ainda não terminou/);
  assert.equal(input(page, 'helpdesk-reply').value, 'Para o segundo.');
  assert.equal(page.sent.length, 1);
  await accept();
  await press(page.detail, 'Enviar resposta');
  assert.deepEqual(page.sent.map(([path]) => path), [summary, second].map(({ id }) => `reports/${id}/reply`));
});

// B-BR-BO-115.
const KEPT = 'Seu texto não enviado foi mantido.';
const PERSON = { owner: false, key_fingerprint: 'fixture-ana', member_name: 'Ana', permissions: ['helpdesk.reply', 'helpdesk.read', 'accounts.read'] };
async function writing(who = OWNER, answers = {}) {
  const person = { ...who };
  let ended = false;
  const page = await open({
    'GET reports': () => (ended ? refusal(401, 'admin.denied') : jsonResponse(200, { items: [summary, second], next_cursor: '' })),
    [`GET reports/${second.id}`]: { ...report, ...second },
    ...answers,
  }, person);
  const row = async (index) => {
    page.list.querySelectorAll('button')[index].click();
    await settle();
  };
  const form = () => [input(page, 'helpdesk-reply').value, input(page, 'helpdesk-reason').value, input(page, 'helpdesk-resolve').checked];
  const write = (reply, reason = '', resolve = false) => {
    input(page, 'helpdesk-reply').value = reply;
    input(page, 'helpdesk-reason').value = reason;
    input(page, 'helpdesk-resolve').checked = resolve;
  };
  const go = async (path) => {
    page.window.popTo(path);
    await settle();
  };
  const end = async () => {
    ended = true;
    page.byId('helpdesk-filter').dispatch('change');
    await settle();
    ended = false;
    assert.equal(page.window.location.pathname, '/admin/login/');
  };
  await row(0);
  return { page, row, form, write, go, end, person };
}

test('an answer being written waits while the person looks elsewhere', async () => {
  const { page, row, form, write, go, end } = await writing();
  const ways = {
    'another report': async () => { await row(1); assert.deepEqual(form(), ['', '', false]); assert.equal(page.status(), ''); },
    'back to the queue': () => press(page.detail, 'Voltar à fila'),
    'the filter': async () => { page.byId('helpdesk-filter').dispatch('change'); await settle(); },
    'another page': async () => { await go('/admin/accounts/'); await go('/admin/helpdesk/'); },
    'an ended session': async () => { await end(); await signIn(page); assert.equal(page.window.location.pathname, '/admin/helpdesk/'); },
    'a click before the report is there': async () => { page.list.querySelectorAll('button')[0].click(); page.list.querySelectorAll('button')[1].click(); await settle(); },
  };
  for (const [name, away] of Object.entries(ways)) {
    write(`Texto: ${name}.`, 'Atendimento por telefone', true);
    await away();
    await row(0);
    assert.deepEqual(form(), [`Texto: ${name}.`, 'Atendimento por telefone', true], name);
    assert.equal(page.status(), KEPT, name);
    assert.equal(byClass(page.detail, 'hd-state')[0].getAttribute('data-open'), 'true', 'the reason is in sight');
  }
  write('');
  await row(1);
  await row(0);
  assert.deepEqual([form(), page.status()], [['', '', false], ''], 'an erased text is not a draft');
});

test('a sent answer is no draft, and what was typed after it is', async () => {
  const { page, row, form, write } = await writing();
  write('Atualize o aplicativo.');
  await press(page.detail, 'Enviar resposta');
  assert.deepEqual([form(), page.status()], [['', '', false], 'Resposta enviada.']);
  write('Mais uma.');
  await press(page.detail, 'Encerrar chamado');
  assert.deepEqual([page.status(), page.error()], ['', 'Há uma resposta escrita e não enviada. Envie ou apague a resposta antes.'], 'the old confirmation is not beside it');
  write('');
  await row(1);
  await row(0);
  assert.deepEqual([form(), page.status()], [['', '', false], '']);
  const { page: other, accept, form: left } = await sending();
  input(other, 'helpdesk-reply').value = 'Mais uma coisa.';
  await accept();
  assert.equal(left()[0], 'Mais uma coisa.');
  assert.equal(other.status(), `Resposta enviada e chamado marcado como resolvido. ${KEPT}`);
});

test('the draft leaves with the person', async () => {
  for (const leave of ['Sair', 'another person', 'the same person']) {
    const { page, row, form, write, end, person } = await writing(PERSON);
    write('Texto da Ana.');
    if (leave === 'Sair') {
      page.byId('logout-button').click();
      await settle();
    } else {
      await end();
    }
    if (leave === 'another person') Object.assign(person, { key_fingerprint: 'fixture-bia', member_name: 'Bia' });
    await signIn(page);
    page.window.popTo('/admin/helpdesk/');
    await settle();
    await row(0);
    assert.equal(form()[0], leave === 'the same person' ? 'Texto da Ana.' : '', leave);
  }
});

test('an answer whose sending ends the session comes back, and never for another person', async () => {
  for (const next of ['Ana', 'Bia']) {
    let settleReply;
    const { page, row, form, write, person } = await writing(PERSON, { [REPLY]: () => new Promise((resolve) => { settleReply = resolve; }) });
    write('Texto da Ana.', '', true);
    await press(page.detail, 'Enviar resposta');
    if (next === 'Bia') {
      page.byId('logout-button').click();
      await settle();
      Object.assign(person, { key_fingerprint: 'fixture-bia', member_name: 'Bia' });
      await signIn(page);
    }
    settleReply(next === 'Bia' ? refusal(503, 'helpdesk.unavailable') : refusal(401, 'admin.denied'));
    await settle();
    if (next === 'Ana') await signIn(page);
    page.window.popTo('/admin/helpdesk/');
    await settle();
    await row(0);
    assert.deepEqual(form(), next === 'Ana' ? ['Texto da Ana.', '', true] : ['', '', false], next);
    assert.equal(page.byId('helpdesk-error').textContent, '');
  }
});

test('a failure after the row was clicked again gives the text back, unless there is a newer one', async () => {
  for (const [failure, reads] of [[refusal(503, 'helpdesk.unavailable'), 2], [refusal(409, 'helpdesk.conflict'), 3]]) {
    const { page, row, answer, form } = await sending();
    await row(0);
    await answer(failure);
    assert.deepEqual(form(), ['Atualize o aplicativo.', true]);
    assert.notEqual(page.error(), '');
    assert.equal(reportReads(page), reads);
  }
  // An opened picture keeps the report from being read again, not the text away.
  const looked = await sending();
  await looked.row(0);
  await press(looked.page.detail, 'Abrir imagem');
  await looked.answer(refusal(409, 'helpdesk.conflict'));
  assert.deepEqual(looked.form(), ['Atualize o aplicativo.', true]);
  for (const clicked of [true, false]) {
    const { page, row, answer, form } = await sending();
    if (clicked) await row(0);
    input(page, 'helpdesk-reply').value = 'Outra linha.';
    await answer(refusal(409, 'helpdesk.conflict'));
    assert.equal(form()[0], 'Outra linha.');
  }
  // A newer text that waits for its report stays as well.
  const waiting = await sending();
  await waiting.row(0);
  input(waiting.page, 'helpdesk-reply').value = 'Outra linha.';
  await waiting.row(1);
  await waiting.answer(refusal(503, 'helpdesk.unavailable'));
  await waiting.row(0);
  assert.equal(waiting.form()[0], 'Outra linha.');
  // Written under another report meanwhile: each keeps its own.
  const { page, row, answer, form } = await sending();
  await row(1);
  input(page, 'helpdesk-reply').value = 'Para o segundo.';
  await answer(refusal(503, 'helpdesk.unavailable'));
  assert.equal(form()[0], 'Para o segundo.');
  await row(0);
  assert.equal(form()[0], 'Atualize o aplicativo.');
  await row(1);
  assert.equal(form()[0], 'Para o segundo.');
});

test('a failure that arrives after going back is said on the queue', async () => {
  const { page, answer } = await sending();
  await press(page.detail, 'Voltar à fila');
  await answer(refusal(503, 'helpdesk.unavailable'));
  assert.match(page.byId('helpdesk-error').textContent, /^Chamado #12, envio não confirmado: Serviço indisponível/);
  assert.equal(page.error(), '');
});

test('the menu has the page and the audit names what was done there', async () => {
  const html = renderShell(fs.readFileSync(path.join(root, 'static', 'app', 'index.html'), 'utf8'));
  assert.match(html, /href="\/admin\/helpdesk\/"[^>]*>.*?Chamados.*?id="count-helpdesk"/s);
  // The empty side of Conversa carries the drawn chat mark.
  assert.match(html, /class="hd-empty"[^>]*>\s*<span class="hd-big" aria-hidden="true">\s*<svg/);
  const { auditName } = await import(pathToFileURL(path.join(app.outDir, 'audit.js')).href);
  for (const action of ['reply', 'resolve', 'close', 'file']) {
    assert.notEqual(auditName(`admin.helpdesk.${action}`), `admin.helpdesk.${action}`);
  }
});

// BO-53: another message of the person moves the last message, not the wait.
test('the queue says how long each person has been waiting', async () => {
  const ago = (minutes) => new Date(Date.now() - minutes * 60_000).toISOString();
  const waits = { ...summary, last_message_at: ago(2), waiting_since: ago(3 * 1440) };
  const page = await open({ 'GET reports': { items: [waits, { ...summary, id: id(8), last_message_at: ago(5) }, { ...summary, id: id(9), status: 'WAITING_USER', last_message_at: ago(7), waiting_since: ago(2000) }, { ...summary, id: id(7), last_message_at: ago(0), waiting_since: ago(0) }], next_cursor: '' } });
  const parts = page.byId('helpdesk-list').querySelectorAll('button').map((row) => row.querySelectorAll('span'));
  const text = (row, name) => parts[row].find((part) => (part.getAttribute('class') ?? '').split(' ').includes(name))?.textContent;
  assert.equal(text(0, 'hd-wait'), 'Esperando há 3 dias');
  assert.match(text(0, 'hd-since'), /^espera há 3 dias\d\d\/\d\d/);
  assert.equal(text(1, 'hd-wait'), undefined, 'an earlier server does not say it');
  assert.match(text(1, 'hd-since'), /^há 5 min/);
  assert.equal(text(2, 'hd-wait'), undefined, 'the person has the answer');
  assert.match(text(2, 'hd-since'), /^há 7 min/);
  assert.equal(text(3, 'hd-wait'), 'Esperando há menos de 1 min');
  assert.match(text(3, 'hd-since'), /^espera há menos de 1 min/);
});
