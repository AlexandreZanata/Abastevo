import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash, randomBytes, randomUUID } from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-chamados-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
build({ projectRoot: path.resolve(import.meta.dirname, '..'), outDir: out });
const read = (file) => fs.readFileSync(path.join(out, file), 'utf8');
const assets = fs.readdirSync(path.join(out, 'assets'));
const asset = (stem) => assets.find((name) => name.startsWith(stem + '.') && name.endsWith('.js'));
const load = (stem) => import(pathToFileURL(path.join(out, 'assets', asset(stem))).href);
const model = await load('chamados-model');
const sending = await load('chamados-files');
const forms = await load('account-forms');
const small = await load('chamados-thumbs');

const page = read('chamados/index.html');
const main = page.slice(page.indexOf('<main'), page.indexOf('</main>'));
const MIB = 1024 * 1024;

test('the page is private to search engines and keeps the header of the home', () => {
  assert.match(page, /<meta name="robots" content="noindex, nofollow">/);
  assert.match(page, /<meta name="referrer" content="no-referrer">/);
  assert.doesNotMatch(page, /rel="canonical"|<link rel="alternate"|og:url/);
  assert.doesNotMatch(read('sitemap.xml'), /chamados/);
  assert.doesNotMatch(read('llms.txt'), /chamados/);
  const header = (html) => html.match(/<header\b[\s\S]*?<\/header>/)[0];
  assert.equal(header(page), header(read('revendas/index.html')).replaceAll(' aria-current="page"', ''));
  assert.match(page, /<footer\b/);
});

test('nothing can be typed or sent before the script is running', () => {
  assert.match(main, /<div id="auth" hidden>/);
  assert.match(main, /<div id="member" hidden>/);
  assert.match(main, /<noscript>/);
  // A field without a name never reaches an address, even if a form submits.
  assert.doesNotMatch(main, /<(?:input|select|textarea)\b[^>]*\sname=/);
  for (const [form] of main.matchAll(/<form\b[^>]*>/g)) assert.match(form, / novalidate\b/, form);
  assert.doesNotMatch(main, /\son[a-z]+=|\sstyle=/);
});

test('every checked field has its own error line and the code warning is beside it', () => {
  for (const id of ['code', 'key', 'category', 'subject', 'body', 'reply', 'create-files', 'reply-files']) {
    assert.match(main, new RegExp(`id="${id}"[^>]*aria-describedby="${id}-error\\b`), id);
    assert.equal(main.split(`<p id="${id}-error" class="field-error"></p>`).length, 2, id);
  }
  assert.match(main, /no seu próprio celular/);
  assert.match(main, /não envie nada/);
  for (const option of Object.keys(model.CATEGORIES)) {
    const button = new RegExp(`<button type="button" data-category="${option}" aria-pressed="false">(?:<svg[\\s\\S]*?</svg>)?\\s*(?:<span>)?${model.CATEGORIES[option]}<`);
    assert.match(main, button, option);
  }
  for (const [input] of main.matchAll(/<input type="file"[^>]*>/g)) assert.match(input, /accept="image\/\*,video\/mp4"/);
});

test('the modules are fingerprinted, linked and keep nothing in the browser', () => {
  for (const stem of ['chamados', 'chamados-files', 'chamados-model', 'chamados-thumbs']) {
    const name = asset(stem);
    const code = read('assets/' + name);
    assert.ok(name.includes(createHash('sha256').update(code).digest('hex').slice(0, 8)), name);
    assert.doesNotMatch(code, /localStorage|sessionStorage|indexedDB|document\.cookie|innerHTML|outerHTML|insertAdjacentHTML|console\./, stem);
    for (const [, dep] of code.matchAll(/from ['"]\.\/([^'"]+)['"]/g)) assert.ok(assets.includes(dep), dep);
  }
  assert.ok(page.includes('/assets/' + asset('chamados')));
  const styles = assets.find((name) => /^chamados\.[a-f0-9]{8}\.css$/.test(name));
  assert.ok(page.includes('/assets/' + styles));
});

test('Conversa is the view until the switch or the address says Protocolo', () => {
  assert.match(main, /^<main id="conteudo" class="ch v-conversa" data-screen="entrar">/);
  assert.match(main, /<div id="visual"[^>]*\shidden>/);
  assert.match(main, /data-visual="conversa" aria-pressed="true">Conversa</);
  assert.match(main, /data-visual="protocolo" aria-pressed="false">Protocolo</);
});

test('the style is black and white, with no gray fill', () => {
  const styles = read('assets/' + assets.find((name) => /^chamados\.[a-f0-9]{8}\.css$/.test(name)));
  const fills = [...styles.matchAll(/background(?:-color)?:\s*([^;}]+)/g)].map(([, value]) => value.trim());
  assert.ok(fills.length);
  for (const value of fills) assert.ok(['#000', '#fff', 'transparent', 'none', 'currentColor'].includes(value), value);
});

test('text and codes are checked the way the server counts them', () => {
  const { subjectError, bodyError, codeError, webCode, tidySubject } = model;
  assert.equal(tidySubject('  o   mapa\n sumiu '), 'o mapa sumiu');
  for (const good of ['Mapa', 'a'.repeat(120), '🚗'.repeat(120), '  Mapa  branco ']) assert.equal(subjectError(good), '', good);
  for (const bad of ['', '   ', 'abc', 'a'.repeat(121)]) assert.notEqual(subjectError(bad), '', bad);
  for (const good of ['a', '🚗'.repeat(4000), 'linha 1\nlinha 2']) assert.equal(bodyError(good), '');
  for (const bad of ['', ' \n ', 'a'.repeat(4001)]) assert.notEqual(bodyError(bad), '');
  assert.equal(webCode(' abcd-2345 '), 'ABCD2345');
  assert.equal(codeError('abcd 2345'), '');
  for (const bad of ['', 'ABCD234', 'ABCD23456', 'ABCD234I', 'ABCD234O', 'ABCD2340', 'ABCD2341', 'ABCD234!']) assert.notEqual(codeError(bad), '', bad);
});

test('pictures are reduced to the limits and never enlarged', () => {
  const { fit, PICTURE_PIXELS, PICTURE_SIDE } = model;
  assert.deepEqual(fit(1080, 2400), { width: 1080, height: 2400 });
  for (const [w, h] of [[8000, 6000], [20000, 100], [100, 20000], [12000, 9000]]) {
    const size = fit(w, h);
    assert.ok(size.width * size.height <= PICTURE_PIXELS && Math.max(size.width, size.height) <= PICTURE_SIDE, `${w}x${h}`);
    assert.ok(size.width <= w && size.height <= h && size.width >= 1 && size.height >= 1);
  }
});

const ID = '11111111-2222-4333-8444-555555555555';
const AT = '2026-12-24T12:00:00Z';
const summary = { id: ID, number: 7, category: 'MAP', subject: 'Mapa branco', status: 'WAITING_USER', unread: true, created_at: AT, last_message_at: AT };
const file = { id: ID, kind: 'PICTURE', state: 'READY', bytes: 10, width: 4, height: 3, duration_ms: 0 };
const detail = {
  report: summary, app_version: '', os_version: '', device_model: '', closed_at: null,
  messages: [{ id: ID, author: 'SUPPORT', body: '<b>oi</b>', created_at: AT, files: [file] }],
};

test('answers of another shape are refused instead of shown', () => {
  const { parsePage, parseReport, parseFile, parseUpload, capabilityPath } = model;
  assert.equal(parsePage({ items: [summary], next_cursor: null, open_count: 1, open_limit: 3 }).items[0].number, 7);
  assert.equal(parseReport(detail).messages[0].body, '<b>oi</b>');
  for (const bad of [null, [], { items: 1 }, { items: [{ ...summary, id: '../x' }], next_cursor: null, open_count: 0, open_limit: 3 },
    { items: [], next_cursor: 4, open_count: 0, open_limit: 3 }]) assert.throws(() => parsePage(bad));
  assert.throws(() => parseReport({ ...detail, messages: [{ ...detail.messages[0], author: 'ADMIN' }] }));
  for (const patch of [{ state: 'DONE' }, { kind: 'PDF' }, { bytes: -1 }, { id: 'abc' }]) assert.throws(() => parseFile({ ...file, ...patch }));
  const content = '/v1/helpdesk/content/' + ID;
  // A relative and an absolute address of the API end up on this origin.
  for (const url of [content + '?expires=1&token=t', 'https://api.abastevo.com.br' + content + '?expires=1&token=t']) {
    assert.equal(capabilityPath(url, content), content + '?expires=1&token=t');
  }
  for (const url of ['https://storage.example/bucket/x', 'javascript:alert(1)', 'data:text/html,x', '/v1/helpdesk/content/other', content + '/../../accounts', 5]) {
    assert.throws(() => capabilityPath(url, content), String(url));
  }
  const upload = { file_id: ID, state: 'RESERVED', part_bytes: MIB, expires_at: AT, parts: [{ index: 0, length: 5, received: false, url: `/v1/helpdesk/files/${ID}/parts/0?expires=1&token=t` }] };
  assert.equal(parseUpload(upload).parts.length, 1);
  assert.throws(() => parseUpload({ ...upload, part_bytes: 2 * MIB }));
  assert.throws(() => parseUpload({ ...upload, parts: [{ ...upload.parts[0], url: '/v1/accounts/sessions/revoke' }] }));
});

test('who wrote last and the small copies are used only when the answer is usable', () => {
  const { parsePage, parseReport, parseFile, preview } = model;
  const page = (item) => parsePage({ items: [item], next_cursor: null, open_count: 1, open_limit: 3 }).items[0];
  const said = page({ ...summary, last_message_author: 'OWNER', last_message_preview: 'Segue a foto' });
  assert.equal(preview(said), 'Você: Segue a foto');
  assert.equal(preview({ ...said, last_message_author: 'SUPPORT' }), 'Suporte: Segue a foto');
  // Both fields may be absent or odd: the list then says the category.
  for (const patch of [{}, { last_message_author: 'ADMIN', last_message_preview: 'x' }, { last_message_author: 'OWNER' }, { last_message_preview: 4 }]) {
    assert.equal(preview(page({ ...summary, ...patch })), 'Mapa');
  }
  const content = '/v1/helpdesk/content/' + ID;
  const address = content + '?expires=1&variant=thumbnail&token=t';
  assert.equal(parseFile({ ...file, thumbnail_url: address }).thumbnail, address);
  assert.equal(parseFile({ ...file, thumbnail_url: 'https://api.abastevo.com.br' + address }).thumbnail, address);
  for (const patch of [{}, { thumbnail_url: content + '?expires=1&token=t' }, { thumbnail_url: '/v1/helpdesk/content/outro?variant=thumbnail' },
    { thumbnail_url: 7 }, { thumbnail_url: address, kind: 'RECORDING' }, { thumbnail_url: address, state: 'UPLOADED' }]) {
    assert.equal(parseFile({ ...file, ...patch }).thumbnail, '', JSON.stringify(patch));
  }
  assert.equal(parseReport(detail).closed_at, '');
  assert.equal(parseReport({ ...detail, closed_at: AT }).closed_at, AT);
});

test('steps, times and lines of the two views', () => {
  const { steps, oneLine, listTime, durationText, refreshDelay } = model;
  assert.deepEqual(['WAITING_SUPPORT', 'WAITING_USER', 'RESOLVED', 'CLOSED'].map((status) => steps(status).current), [0, 1, 2, 2]);
  assert.deepEqual(steps('RESOLVED').names, ['Em análise', 'Respondido', 'Resolvido']);
  assert.equal(steps('CLOSED').names[2], 'Encerrado');
  assert.equal(oneLine('  um\n\n dois\t três '), 'um dois três');
  assert.equal(Array.from(oneLine('🚗'.repeat(200))).length, 120);
  const now = new Date(2026, 11, 24, 15, 0);
  assert.equal(listTime(new Date(2026, 11, 24, 8, 5).toISOString(), now), '08:05');
  assert.equal(listTime(new Date(2026, 11, 23, 23, 59).toISOString(), now), 'ontem');
  assert.equal(listTime(new Date(2026, 11, 1, 12, 0).toISOString(), now), '01/12');
  assert.equal(listTime(new Date(2025, 0, 2, 12, 0).toISOString(), now), '02/01/25');
  assert.deepEqual([0, 24_000, 90_000].map(durationText), ['', '0:24', '1:30']);
  assert.deepEqual([0, 1, 2, 9].map(refreshDelay), [30_000, 60_000, 120_000, 120_000]);
});

test('small pictures load two at a time, only on screen, and once', async () => {
  const asked = [];
  const drawn = [];
  const load = (url) => new Promise((done, fail) => asked.push({ url, done: () => done('picture of ' + url), fail }));
  const settle = () => new Promise((done) => setImmediate(done));
  const gallery = small.thumbnails(load, (id) => drawn.push(id));
  for (const id of ['a', 'b', 'c', 'd']) gallery.offer(id, id + '?1');
  assert.equal(asked.length, 0, 'nothing off screen');
  for (const id of ['a', 'b', 'c']) gallery.seen(id, true);
  assert.deepEqual(asked.map((one) => one.url), ['a?1', 'b?1']);
  asked[0].done();
  await settle();
  assert.deepEqual([asked.length, drawn], [3, ['a']]);
  // The address changes on every read; what was loaded is kept by id.
  gallery.offer('a', 'a?2');
  gallery.seen('a', true);
  assert.equal(asked.length, 3);
  assert.equal(gallery.picture('a'), 'picture of a?1');
  // A failure waits for another address, and gets one more chance.
  asked[1].fail(new Error('gone'));
  await settle();
  gallery.offer('b', 'b?1');
  assert.equal(asked.length, 3);
  gallery.offer('b', 'b?2');
  assert.equal(asked[3].url, 'b?2');
  asked[3].fail(new Error('gone'));
  await settle();
  gallery.offer('b', 'b?3');
  assert.equal(asked.length, 4);
  // Nothing is drawn into a page that was emptied meanwhile.
  gallery.clear();
  asked[2].done();
  await settle();
  assert.deepEqual([drawn, gallery.picture('c')], [['a'], undefined]);
});

test('refusals are explained in the words of the person', () => {
  const { helpMessage } = model;
  const { Failure } = forms;
  for (const code of ['invalid', 'not-found', 'conflict', 'open-limit', 'too-large', 'storage-full', 'unavailable']) {
    const message = helpMessage(new Failure(409, 'helpdesk.' + code));
    assert.ok(message.length > 20 && !message.includes('helpdesk.'), code);
  }
  assert.match(helpMessage(new Failure(429, 'helpdesk.rate-limited', 600)), /10 minutos/);
  assert.match(helpMessage(new Failure(429, 'helpdesk.storage-full', 600)), /só o texto/);
  assert.match(helpMessage(new Failure(0, 'offline')), /Confira a conexão/);
  assert.equal(helpMessage(new forms.Notice('Pronto.')), 'Pronto.');
});

/** A server that keeps the rules of the contract for one file. */
function fakeServer({ size, processing = ['READY'], answers = [] } = {}) {
  const server = { puts: [], posts: [], waits: [], tokens: [], received: new Set(), state: 'RESERVED', stored: new Map(), expired: false };
  const count = Math.ceil(size / MIB);
  let reservation = 0;
  const describe = () => ({
    file_id: ID, state: server.state, part_bytes: MIB, expires_at: AT,
    parts: Array.from({ length: count }, (_, index) => ({
      index, length: Math.min(MIB, size - index * MIB), received: server.received.has(index),
      url: server.received.has(index) || server.state !== 'RESERVED' ? null : `/v1/helpdesk/files/${ID}/parts/${index}?expires=${reservation}&token=t`,
    })),
  });
  const current = () => ({ ...file, state: server.state, bytes: size });
  server.ports = {
    async post(route, body) {
      server.posts.push({ route, body });
      if (route === 'helpdesk/files') {
        reservation++;
        server.declared = body;
        return describe();
      }
      if (route.endsWith('/complete')) {
        if (server.received.size < count) throw new forms.Failure(409, 'helpdesk.conflict');
        server.state = 'UPLOADED';
        return current();
      }
      assert.ok(route.endsWith('/status'), route);
      server.state = processing.length > 1 ? processing.shift() : processing[0];
      return current();
    },
    async put(route, bytes) {
      const index = Number(route.match(/parts\/(\d+)/)[1]);
      server.puts.push({ index, route });
      const answer = answers.shift();
      if (answer === 'drop') throw new forms.Failure(0, 'offline');
      if (typeof answer === 'object' && answer) return answer;
      if (answer) return { status: answer, retryAfter: answer === 503 ? 3 : 0 };
      server.received.add(index);
      server.stored.set(index, Buffer.from(await bytes.arrayBuffer()));
      return { status: 204, retryAfter: 0 };
    },
    wait: async (ms) => { server.waits.push(ms); },
    hash: sending.sha256,
    token: () => { const token = randomUUID(); server.tokens.push(token); return token; },
  };
  return server;
}

const attachment = (bytes, kind = 'RECORDING') => ({ name: 'tela.mp4', kind, blob: new Blob([bytes]), token: randomUUID(), fileId: '', state: 'waiting' });
const send = (item, server) => sending.deliver(item, server.ports, () => {});

test('a file is declared by size and hash, sent in exact parts and used only when READY', async () => {
  const bytes = randomBytes(2 * MIB + 17);
  const server = fakeServer({ size: bytes.length, processing: ['UPLOADED', 'READY'] });
  const item = attachment(bytes);
  await send(item, server);
  assert.deepEqual(server.declared, { client_token: item.token, kind: 'RECORDING', bytes: bytes.length, sha256: createHash('sha256').update(bytes).digest('hex') });
  assert.deepEqual(server.puts.map((put) => put.index), [0, 1, 2]);
  assert.ok(Buffer.concat([0, 1, 2].map((index) => server.stored.get(index))).equals(bytes));
  assert.deepEqual([item.state, item.fileId], ['ready', ID]);
  const requests = server.posts.length + server.puts.length;
  await send(item, server);
  assert.equal(server.posts.length + server.puts.length, requests, 'a ready file is not sent twice');
});

test('an interrupted upload resumes with the same token and only the missing parts', async () => {
  const bytes = randomBytes(2 * MIB + 5);
  const server = fakeServer({ size: bytes.length, answers: [undefined, 'drop', 'drop', 'drop', 'drop'] });
  const item = attachment(bytes);
  await assert.rejects(send(item, server), (error) => error instanceof forms.Failure && error.status === 0);
  assert.equal(item.state, 'waiting');
  const token = item.token;
  server.puts.length = 0;
  await send(item, server);
  assert.equal(server.declared.client_token, token);
  assert.deepEqual(server.puts.map((put) => put.index), [1, 2]);
  assert.equal(item.state, 'ready');
});

test('a busy server is waited for, an expired address is renewed and a lost reservation starts again', async () => {
  const bytes = randomBytes(MIB + 9);
  const busy = fakeServer({ size: bytes.length, answers: [503] });
  await send(attachment(bytes), busy);
  assert.ok(busy.waits.includes(3000), 'Retry-After is honoured');
  assert.deepEqual(busy.puts.map((put) => put.index), [0, 0, 1]);

  const expired = fakeServer({ size: bytes.length, answers: [undefined, 403] });
  await send(attachment(bytes), expired);
  assert.deepEqual(expired.puts.map((put) => put.index), [0, 1, 1]);
  assert.notEqual(expired.puts[1].route, expired.puts[2].route, 'a fresh address is used');

  const lost = fakeServer({ size: bytes.length, answers: [404] });
  const item = attachment(bytes);
  const before = item.token;
  await send(item, lost);
  assert.notEqual(item.token, before);
  assert.equal(lost.declared.client_token, item.token);
});

test('B-BR-HELP-05 busy parts stop after 90 seconds and still resume without repeating earlier parts', async () => {
  const bytes = randomBytes(MIB + 11);
  for (const status of [429, 503]) {
    for (const [retryAfter, seconds] of [[1, [2, 4, 8, 16, 30, 30]], [30, [30, 30, 30]], [60, [60]], [600, []]]) {
      const answers = [undefined, ...Array(9).fill({ status, retryAfter })];
      const server = fakeServer({ size: bytes.length, answers });
      const item = attachment(bytes);
      const token = item.token;
      await assert.rejects(send(item, server),
        (error) => error instanceof forms.Failure && error.status === status && error.retryAfter === retryAfter);
      assert.deepEqual(server.waits, seconds.map((s) => s * 1000));
      assert.equal(server.puts.length, 2 + seconds.length);
      answers.length = server.puts.length = 0;
      await send(item, server);
      assert.deepEqual(server.puts.map((put) => put.index), [1]);
      assert.equal(server.declared.client_token, token);
      assert.equal(item.state, 'ready');
    }
  }
});

test('B-BR-HELP-05 each part gets its own budget and can honour a delay over 30 seconds', async () => {
  const bytes = randomBytes(MIB + 11);
  const server = fakeServer({ size: bytes.length, answers: [
    { status: 429, retryAfter: 50 }, undefined, { status: 503, retryAfter: 60 },
  ] });
  await send(attachment(bytes), server);
  assert.deepEqual(server.waits.slice(0, 2), [50_000, 60_000]);
  assert.deepEqual(server.puts.map((put) => put.index), [0, 0, 1, 1]);
});

test('a refused file says so, stays refused and is never sent again', async () => {
  const bytes = randomBytes(64);
  const server = fakeServer({ size: bytes.length, processing: ['REFUSED'] });
  const item = attachment(bytes);
  await assert.rejects(send(item, server), { message: sending.REFUSED });
  assert.equal(item.state, 'refused');
  const requests = server.posts.length + server.puts.length;
  await assert.rejects(send(item, server), { message: sending.REFUSED });
  assert.equal(server.posts.length + server.puts.length, requests);
});

test('a message refused for its files sends them again under new tokens', async () => {
  const { sendAgain } = sending;
  const { Failure } = forms;
  const bytes = randomBytes(64);
  const server = fakeServer({ size: bytes.length });
  const item = attachment(bytes);
  await send(item, server);
  const first = item.token;
  for (const other of [new Failure(0, 'offline'), new Failure(409, 'helpdesk.open-limit'), new Failure(429, 'helpdesk.rate-limited'), new Error('x')]) {
    assert.equal(sendAgain(other, [item], server.ports.token), false);
    assert.deepEqual([item.state, item.token], ['ready', first]);
  }
  for (const [status, code] of [[409, 'helpdesk.conflict'], [404, 'helpdesk.not-found']]) {
    item.state = 'ready';
    const before = item.token;
    assert.equal(sendAgain(new Failure(status, code), [item], server.ports.token), true);
    assert.deepEqual([item.state, item.fileId], ['waiting', '']);
    assert.notEqual(item.token, before);
  }
  await send(item, server);
  assert.equal(server.declared.client_token, item.token);
  const refused = { ...attachment(bytes), state: 'refused' };
  assert.equal(sendAgain(new Failure(409, 'helpdesk.conflict'), [refused], server.ports.token), true);
  assert.equal(refused.state, 'refused');
  assert.equal(sendAgain(new Failure(409, 'helpdesk.conflict'), [], server.ports.token), false);
});

test('slow processing stops waiting, and the next try only asks for the state', async () => {
  const bytes = randomBytes(64);
  const answers = ['UPLOADED'];
  const server = fakeServer({ size: bytes.length, processing: answers });
  const item = attachment(bytes);
  await assert.rejects(send(item, server), /processamento/);
  assert.ok(server.waits.reduce((a, b) => a + b, 0) >= 120_000 && server.waits.length < 40, 'two minutes of spaced polls');
  answers[0] = 'READY';
  server.puts.length = 0;
  await send(item, server);
  assert.deepEqual([server.puts.length, item.state], [0, 'ready']);
});

test('leaving the page stops the retries', async () => {
  const bytes = randomBytes(64);
  const stop = new AbortController();
  const server = fakeServer({ size: bytes.length });
  server.ports.signal = stop.signal;
  server.ports.put = async () => { server.puts.push({}); stop.abort(); throw new forms.Failure(0, 'offline'); };
  await assert.rejects(send(attachment(bytes), server));
  assert.equal(server.puts.length, 1);
});

test('only pictures and MP4 recordings within the size are accepted', async () => {
  const { prepare } = sending;
  const mp4 = Buffer.concat([Buffer.from([0, 0, 0, 24]), Buffer.from('ftypisom'), randomBytes(100)]);
  const item = await prepare(new File([mp4], 'Tela 1.mp4', { type: 'video/mp4' }), 'token');
  assert.deepEqual([item.kind, item.blob.size, item.token, item.state], ['RECORDING', mp4.length, 'token', 'waiting']);
  const refused = [
    new File([mp4], 'tela.webm', { type: 'video/webm' }),
    new File([mp4], 'tela.mov', { type: 'video/quicktime' }),
    new File(['%PDF-1.7'], 'nota.pdf', { type: 'application/pdf' }),
    new File(['not a video at all'], 'falso.mp4', { type: 'video/mp4' }),
    new File([], 'vazio.mp4', { type: 'video/mp4' }),
    new File([Buffer.concat([mp4, Buffer.alloc(20 * MIB)])], 'grande.mp4', { type: 'video/mp4' }),
  ];
  for (const file of refused) await assert.rejects(prepare(file, 't'), forms.Notice, file.name);
});
