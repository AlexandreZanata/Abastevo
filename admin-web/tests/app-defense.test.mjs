// The area Defesa (B-BR-BO-80..89).
import test, { after, afterEach, before, beforeEach, mock } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath } from 'node:url';
import { compileApp, FakeElement, jsonResponse, openings, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const NOW = Date.parse('2026-12-25T12:00:00Z');
const id = (n) => `d0000000-0000-4000-8000-00000000000${n}`;
const at = (minutes) => new Date(NOW + minutes * 60_000).toISOString();
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());
beforeEach(() => mock.timers.enable({ apis: ['Date', 'setTimeout'], now: NOW }));
afterEach(() => mock.timers.reset());

const quiet = { requests: 10, reads: 8, slowed: 0, refused: 1, busy: 0, failed: 0 };
const hold = { ref: '0a1b2c3d', region: 'SP', rule: 'flood', since: at(-2), until: at(8), refused: 1200 };
const server = (over = {}) => ({
  id: id(1), server: 'primary', fresh: true, ended: false, started_at: at(-600), reported_at: at(0), mode: 'suggest', why: 'chosen', revision: 4,
  status: { minutes: [...Array.from({ length: 59 }, () => quiet), { ...quiet, requests: 2400, slowed: 1200 }], holds: [], clients: 320, full: false, open: 1,
    peaks: [{ rule: 'flood', percent: 240, alone: true }, { rule: 'harvest', percent: 38, alone: false }] },
  ...over,
});
const incident = (over = {}) => ({
  id: id(5), instance_id: id(1), server: 'primary', rule: 'guessing', can_slow: true, severity: 'medium', opened_at: at(-5), last_at: at(-1), closed_at: null, close_reason: '', reopened: 0,
  count: 44, limit: 20, minutes: 60, clients: 2, limit_hit: false, regions: { SP: 1, unknown: 1 },
  suspects: [{ ref: 'aaaaaaaa', region: 'SP', count: 30, state: 'offered', first: at(-5), last: at(-1) }, { ref: 'bbbbbbbb', region: 'unknown', count: 14, state: 'offered', first: at(-5), last: at(-1) }],
  ai: { state: 'none', at: null, provider: '', cause: '', advice: '', failure: '' }, verdict: '', ...over,
});
const order = (over = {}) => ({ id: 9, kind: 'approve', created_at: at(0), expires_at: at(2), result: '', answers: [], ...over });
const off = (over = {}) => server({ mode: 'off', revision: 5, ...over });
const provider = { name: 'go', daily_usd: 0.05, monthly_usd: 1, daily_calls: 20, today_usd: 0.0002, month_usd: 0.004, calls_today: 2, halted: false };
const overview = (over = {}) => ({
  ceiling: 'act', ready: true, now: new Date(Date.now()).toISOString(), settings: { mode: 'suggest', ai: false, revision: 4, changed_at: at(-60), changed_by: 'backoffice' },
  servers: [server(), server({ id: id(2), server: 'follower' })], open: [incident()], orders: [], tally: { real: 1, false_alarms: 2, unjudged: 3 },
  worker: { fresh: true, reported_at: at(0), notices: true, providers: [provider] }, ...over,
});

const buttons = (node) => node.querySelectorAll('button');
const press = (node, text) => {
  const found = buttons(node).find((b) => b.textContent.startsWith(text));
  assert.ok(found, `no button "${text}" in ${buttons(node).map((b) => b.textContent).join(' | ')}`);
  found.click();
  return settle();
};

async function open(state = overview(), answers = {}, who = { owner: true, member_name: '', permissions: [] }) {
  const world = { state, sent: [], reads: 0, questions: [], agree: true, found: [], closed: undefined, slow: undefined };
  const page = await app.mount({
    background: ['/v1/admin/overview'],
    fetchHandler(input, init) {
      const method = init.method ?? 'GET';
      if (input === '/v1/admin/session') return jsonResponse(200, method === 'POST' ? { csrf_token: 'fixture', expires_at: at(600) } : { key_fingerprint: 'fixture', expires_at: at(600), ...who });
      const path = input.replace('/v1/admin/defense', '');
      if (method === 'POST') {
        world.sent.push([path, JSON.parse(init.body), init.headers['Idempotency-Key']]);
        const answer = answers[path];
        return typeof answer === 'function' ? answer(world) : jsonResponse(200, answer ?? { order_id: 7 });
      }
      if (path === '') {
        world.reads += 1;
        if (world.slow !== undefined) return world.slow.then(() => jsonResponse(200, world.state));
        if (world.state instanceof Promise) return world.state;
        return world.state instanceof Response ? world.state.clone() : jsonResponse(200, typeof world.state === 'function' ? world.state() : world.state);
      }
      if (path.startsWith('/incidents/')) {
        world.found.push(path);
        return world.closed === undefined ? jsonResponse(404, { error: { code: 'admin.not-found', message: 'x' } }) : jsonResponse(200, world.closed);
      }
      if (path.startsWith('/incidents')) return jsonResponse(200, { items: [incident({ id: id(6), closed_at: at(-100), close_reason: 'quiet', verdict: 'false_alarm', rule: 'flood' })], next_cursor: '' });
      return jsonResponse(200, { items: [] });
    },
  });
  page.window.confirm = (question) => { world.questions.push(question); return world.agree; };
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo('/admin/defense/');
  await settle();
  const text = (name) => page.byId(`defense-${name}`).textContent;
  const later = async (ms) => { mock.timers.tick(ms); await settle(); };
  return Object.assign(world, page, { text, later });
}

test('the first line says if the servers watch, what is open and when it was read', async () => {
  const page = await open();
  assert.equal(page.text('state'), 'Vigiando');
  assert.match(page.text('summary'), /^Modo “Sugerir” em 2 servidores\. 1 incidente aberto\. Ninguém está desacelerado\./);
  assert.match(page.text('read'), /^Lido às \d\d:\d\d\.$/);
  assert.match(page.text('servers'), /Servidor principal.*320 conexões contadas.*Segundo servidor/s);
  assert.equal(page.text('requests'), (2 * (59 * 10 + 2400)).toLocaleString('pt-BR'));
  assert.equal(page.byId('defense-chart').children.length, 60);
  assert.match(page.text('peak'), /Maior minuto: há 0 min, 4\.800 pedidos/);
  assert.match(page.text('peaks'), /passou do limite \(240%\).*chegou a 38% do limite/s);
  assert.match(page.text('tally'), /1 ataque de verdade, 2 alarmes falsos e 3 incidentes sem resposta/);
  assert.match(page.byId('count-defense').textContent, /^1/);
});

test('each way of not watching has its own words', async () => {
  const old = (over) => server({ fresh: false, reported_at: at(-12), ...over });
  const stopped = { mode: 'off', ai: false, revision: 5, changed_at: at(-1), changed_by: 'server' };
  for (const [state, expected, summary] of [
    [overview({ settings: stopped, servers: [off(), off({ id: id(2), server: 'follower' })], open: [] }), 'Desligada', /Nada é contado e ninguém é desacelerado/],
    [overview({ settings: stopped, servers: [off({ status: { ...server().status, holds: [hold] } })], open: [] }), 'Desligada', /^Os servidores que deram notícias pararam de contar\. As medidas já tomadas vão até a hora marcada\./],
    // A stop is a fact only when the servers say so.
    [overview({ settings: stopped }), 'Desligando', /falta a confirmação de: Servidor principal e Segundo servidor\./],
    [overview({ settings: stopped, servers: [off(), server({ id: id(2), server: 'follower' })] }), 'Desligando', /falta a confirmação de: Segundo servidor\./],
    [overview({ settings: stopped, servers: [off(), old({ id: id(2), server: 'follower' })] }), 'Desligada', /Segundo servidor: sem notícias há 12 min e sem confirmar que parou/],
    // Nobody confirmed: the measures of both can still be in force.
    [overview({ settings: stopped, servers: [old(), old({ id: id(2), server: 'follower' })] }), 'Desligada, sem confirmação', /Não dá para saber se ela parou\..*Servidor principal: sem notícias há 12 min e sem confirmar que parou\. Segundo servidor: sem notícias há 12 min e sem confirmar que parou\.$/],
    // The last word of these was that they are off, or that they ended.
    [overview({ settings: stopped, servers: [old({ mode: 'off' }), old({ id: id(2), server: 'follower', ended: true })] }), 'Desligada', /Servidor principal: sem notícias há 12 min\. Segundo servidor: sem notícias há 12 min\.$/],
    [overview({ ceiling: 'off', ready: false, servers: [] }), 'Desligada', /não permite a defesa/],
    [overview({ ceiling: 'off', ready: false, settings: stopped, servers: [old({ ended: true }), old({ id: id(2), server: 'follower' })] }), 'Desligada', /configuração do servidor\. Segundo servidor: sem notícias há 12 min e sem confirmar que parou\.$/],
    [overview({ ready: false, servers: [] }), 'Desligada', /tem um erro/],
    // The words are about what is in force and not about what was chosen.
    [overview({ servers: [server(), server({ id: id(2), server: 'follower', mode: 'observe', why: 'ceiling' })] }), 'Vigiando', /^Modo “Sugerir” em 1 servidor e “Só observar” em 1 servidor\./],
    [overview({ servers: [old(), old({ id: id(2), server: 'follower' })] }), 'Sem notícias há 12 min', /Nenhum servidor/],
    [overview({ servers: [] }), 'Sem notícias', /Nenhum servidor/],
    [overview({ servers: [server(), old({ server: 'follower' })] }), 'Vigiando', /Segundo servidor: sem notícias há 12 min/],
    [overview({ servers: [server({ revision: 3 })] }), 'Esperando a confirmação', /“Sugerir”/],
    [overview({ servers: [server(), server({ id: id(2), server: 'follower', mode: 'off', why: 'broken' })] }), 'Parada em um servidor', /motivo/],
    [overview({ servers: [server({ mode: 'off', why: 'stopped' })] }), 'Parada', /motivo/],
  ]) {
    const page = await open(state);
    assert.equal(page.text('state'), expected);
    assert.match(page.text('summary'), summary);
    // Nobody is called free while a server may still hold somebody (BO-81).
    if (page.text('holds-status').includes('Sem notícias de')) assert.doesNotMatch(page.text('summary'), /ningu[eé]m (é|está) desacelerado/i);
    // Silence never has the tone of a quiet day.
    if (page.text('summary').includes('sem notícias')) assert.equal(page.byId('defense-state').getAttribute('data-tone'), 'wait');
  }
});

test('nobody is called free of a measure while a server is silent', async () => {
  const old = (over) => server({ fresh: false, reported_at: at(-12), ...over });
  const none = await open(overview({ servers: [old(), old({ id: id(2), server: 'follower' })] }));
  assert.equal(none.text('holds-status'), 'Sem notícias de Servidor principal e Segundo servidor: as medidas de lá, se houver, vão até a hora marcada.');
  const one = await open(overview({ servers: [server({ status: { ...server().status, holds: [hold] } }), old({ id: id(2), server: 'follower' })] }));
  assert.match(one.text('holds-status'), /^1 conexão está mais lenta por causa da defesa\. Sem notícias de Segundo servidor:/);
  assert.doesNotMatch((await open(overview({ servers: [server(), old({ id: id(2), server: 'follower' })] }))).text('summary'), /Ninguém está desacelerado/);
  const ended = await open(overview({ servers: [server(), old({ id: id(2), server: 'follower', ended: true })] }));
  assert.equal(ended.text('holds-status'), 'Ninguém está desacelerado agora.');
});

test('the words of Agir come from the rules that the servers let act alone', async () => {
  const acting = (...rules) => server({ status: { ...server().status, peaks: ['flood', 'harvest', 'guessing'].map((rule) => ({ rule, percent: 0, alone: rules.includes(rule) })) } });
  for (const [servers, expected] of [
    [[acting('flood')], /só nestes casos: “Enxurrada de consultas de uma conexão”\. O resto ainda espera você\.$/],
    [[acting('flood', 'guessing')], /só nestes casos: “Enxurrada de consultas de uma conexão” e “Uma conexão tentando adivinhar chaves ou códigos”\./],
    [[acting()], /nenhum caso age sozinho: este modo funciona como “Sugerir”\.$/],
    [[], /só o que a configuração do servidor permite/],
    [[{ ...acting('flood'), fresh: false }], /só o que a configuração do servidor permite/],
  ]) {
    const page = await open(overview({ servers }), { '/settings': { mode: 'act', ai: false, revision: 5 } });
    await press(page.byId('defense-modes'), 'Mudar para “Agir”');
    assert.match(page.questions[0], expected);
    assert.ok(page.text('modes').includes(page.questions[0].split('servidores? ')[1]), 'the list and the question differ');
  }
});

test('Parar tudo goes out without a reading of the page', async () => {
  const answers = { '/settings': { mode: 'off', ai: false, revision: 5 } };
  const broken = jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });
  const stop = async (page) => {
    assert.notEqual(page.byId('defense-stop').disabled, true);
    page.byId('defense-stop').click();
    await settle();
    assert.equal(page.questions.length, 1);
    assert.deepEqual(page.sent.map(([path, body]) => [path, { ...body, reason: '' }]), [['/settings', { mode: 'off', revision: 1, reason: '' }]]);
    assert.match(page.text('status'), /^Ordem de parar enviada\./);
  };
  // The first reading fails, or is still on its way.
  await stop(await open(broken, answers));
  await stop(await open(new Promise(() => {}), answers));
  // The last visit saw the defence off. This one knows nothing yet.
  const page = await open(overview({ settings: { mode: 'off', ai: false, revision: 5, changed_at: at(-1), changed_by: 'backoffice' }, servers: [off()] }), answers);
  assert.equal(page.byId('defense-stop').disabled, true);
  page.state = broken;
  page.byId('defense-refresh').click();
  await settle();
  assert.equal(page.byId('defense-stop').disabled, false, 'an old reading keeps the button off');
  page.window.popTo('/admin/overview/');
  await settle();
  page.window.popTo('/admin/defense/');
  await settle();
  await stop(page);
});

test('a mode above what the server allows cannot be chosen', async () => {
  const page = await open(overview({ ceiling: 'observe', settings: { mode: 'off', ai: false, revision: 4, changed_at: at(-60), changed_by: 'install' } }));
  const states = Object.fromEntries(buttons(page.byId('defense-modes')).map((b) => [b.textContent, b.disabled === true]));
  assert.deepEqual(states, { 'Mudar para “Só observar”': false, 'Mudar para “Sugerir”': true, 'Mudar para “Agir”': true });
  assert.match(page.text('modes'), /O servidor não permite este modo/);
  assert.equal(page.byId('defense-stop').disabled, true);
});

test('a new mode is asked once, confirmed by both servers and then the page is quiet', async () => {
  const page = await open(overview(), { '/settings': { mode: 'act', ai: false, revision: 5 } });
  await press(page.byId('defense-modes'), 'Mudar para “Agir”');
  assert.match(page.questions[0], /dois servidores\? Desacelera sozinha, por tempo limitado, só nestes casos: “Enxurrada/);
  const [path, body] = page.sent[0];
  assert.equal(path, '/settings');
  assert.deepEqual({ ...body, reason: '' }, { mode: 'act', revision: 4, reason: '' });
  assert.ok(body.reason.length >= 10);
  assert.match(page.text('status'), /Esperando a confirmação/);
  const chosen = { mode: 'act', ai: false, revision: 5, changed_at: at(0), changed_by: 'backoffice' };
  page.state = overview({ settings: chosen, servers: [server({ revision: 5, mode: 'act' }), server({ id: id(2), server: 'follower' })] });
  await page.later(4000);
  assert.match(page.text('servers'), /Ainda não confirmou/);
  page.state = overview({ settings: chosen, servers: [server({ revision: 5, mode: 'act' }), server({ id: id(2), server: 'follower', revision: 5, mode: 'act' })] });
  await page.later(4000);
  assert.match(page.text('status'), /^Modo “Agir” escolhido\. Servidor principal e Segundo servidor: confirmado às \d\d:\d\d\.$/);
  const reads = page.reads;
  await page.later(600_000);
  assert.equal(page.reads, reads, 'the page goes on asking alone');
});

test('a server that is silent or allows less is not called confirmed', async () => {
  const chosen = { mode: 'act', ai: false, revision: 5, changed_at: at(0), changed_by: 'backoffice' };
  for (const [servers, expected] of [
    [[server({ revision: 5, mode: 'act' }), server({ id: id(2), server: 'follower', revision: 5, mode: 'observe', why: 'ceiling' })], /Servidor principal: confirmado às \d\d:\d\d\. Segundo servidor: ficou em “Só observar”\.$/],
    [[server({ revision: 5, mode: 'act' }), server({ id: id(2), server: 'follower', fresh: false, reported_at: at(-12) })], /Servidor principal: confirmado às \d\d:\d\d\. Segundo servidor: sem notícias, não confirmou\.$/],
    [[server({ revision: 5, mode: 'off', why: 'broken' })], /Nenhum servidor: confirmado às \d\d:\d\d\. Servidor principal: ficou em “Desligada”\.$/],
    [[server({ fresh: false }), server({ id: id(2), server: 'follower', fresh: false })], /Esperando a confirmação…$/],
    [[], /Esperando a confirmação…$/],
  ]) {
    const page = await open(overview(), { '/settings': { mode: 'act', ai: false, revision: 5 } });
    await press(page.byId('defense-modes'), 'Mudar para “Agir”');
    page.state = overview({ settings: chosen, servers });
    await page.later(4000);
    assert.match(page.text('status'), expected);
  }
});

test('stopping needs one confirmation and says so when nobody confirms', async () => {
  const page = await open(overview(), { '/settings': { mode: 'off', ai: false, revision: 5 } });
  page.agree = false;
  page.byId('defense-stop').click();
  await settle();
  assert.equal(page.sent.length, 0);
  page.agree = true;
  page.byId('defense-stop').click();
  await settle();
  assert.deepEqual({ ...page.sent[0][1], reason: '' }, { mode: 'off', revision: 4, reason: '' });
  const reads = page.reads;
  for (let n = 0; n < 20; n += 1) await page.later(4000);
  assert.equal(page.reads, reads + 15);
  assert.match(page.text('status'), /^Ordem de parar enviada\. Ainda sem confirmação/);
});

test('an incident shows the facts first, names the connections and slows only the marked ones', async () => {
  const page = await open(overview(), { [`/incidents/${id(5)}/approve`]: { order_id: 9 } });
  await press(page.byId('defense-open'), 'Uma conexão tentando adivinhar');
  const box = page.byId('defense-case');
  assert.equal(page.byId('defense-detail').hidden, false);
  assert.match(box.textContent, /44 em 60 min\. O limite é 20\..*estado desconhecido 1.*Uma conexão de celular pode ser usada por muitas pessoas/s);
  assert.ok(box.textContent.indexOf('Contagem mais alta') < box.textContent.indexOf('Palpite da IA'));
  const [, second] = box.querySelectorAll('input');
  second.checked = false;
  await press(box, 'Desacelerar as marcadas');
  assert.match(page.questions[0], /1 conexão \(aaaaaaaa\) no servidor principal/);
  assert.deepEqual(page.sent[0].slice(0, 2), [`/incidents/${id(5)}/approve`, { clients: ['aaaaaaaa'], reason: page.sent[0][1].reason }]);
  const status = { ...server().status, holds: [{ ...hold, ref: 'aaaaaaaa', rule: 'guessing' }] };
  page.state = overview({ orders: [order({ answers: [{ server: 'primary', result: 'done' }] })], servers: [server({ status }), server({ id: id(2), server: 'follower' })], open: [incident({ suspects: [{ ...incident().suspects[0], state: 'slowed', until: at(10) }] })] });
  await page.later(4000);
  assert.equal(page.text('status'), 'Pedido enviado. Feito.');
  assert.match(box.textContent, /Desacelerada agora até/);
  assert.match(page.text('holds'), /Conexão aaaaaaaa.*1\.200 pedidos segurados/s);
});

test('each choice of an incident opens its tab, also with one already open', async () => {
  const page = await open(overview({ open: [incident(), incident({ id: id(7), rule: 'flood' })] }));
  const opened = openings(page.byId('defense-detail'));
  for (const name of ['Uma conexão tentando adivinhar', 'Enxurrada', 'Enxurrada']) {
    const before = opened();
    await press(page.byId('defense-open'), name);
    assert.ok(page.text('case').startsWith(name));
    assert.ok(opened() > before, name);
  }
  // Only a person moves the page: a new reading of it opens nothing.
  const before = opened();
  page.state = overview({ open: [incident({ id: id(7), rule: 'flood', count: 99 })] });
  page.byId('defense-refresh').click();
  await settle();
  assert.match(page.text('case'), /99 em 60 min/);
  assert.equal(opened(), before);
});

test('an order that a process refused is not called done', async () => {
  for (const [result, expected] of [['not_now', /^Pedido enviado\. A defesa recusou:/], ['not_found', /^Pedido enviado\. A conexão ou o incidente já tinha saído/], ['partly', /^Pedido enviado\. Feito só em parte/]]) {
    const page = await open(overview(), { [`/incidents/${id(5)}/approve`]: { order_id: 9 } });
    await press(page.byId('defense-open'), 'Uma conexão');
    await press(page.byId('defense-case'), 'Desacelerar as marcadas');
    page.state = overview({ orders: [order({ answers: [{ server: 'primary', result }] })] });
    await page.later(4000);
    assert.match(page.text('status'), expected);
  }
});

// An answer that comes when the test says so.
function delayed(body) {
  let arrive;
  const answer = new Promise((resolve) => { arrive = () => { resolve(jsonResponse(200, body)); return settle(); }; });
  return { answer, arrive };
}

test('Parar tudo goes out while another order is on its way', async () => {
  const slow = delayed({ order_id: 9 });
  const page = await open(overview(), { [`/incidents/${id(5)}/approve`]: () => slow.answer, '/settings': { mode: 'off', ai: false, revision: 5 } });
  await press(page.byId('defense-open'), 'Uma conexão');
  await press(page.byId('defense-case'), 'Desacelerar as marcadas');
  // Any other order says that it did not go.
  await press(page.byId('defense-case'), 'Alarme falso');
  assert.match(page.text('error'), /este não foi/);
  page.byId('defense-stop').click();
  await settle();
  assert.deepEqual(page.sent.map(([path]) => path), [`/incidents/${id(5)}/approve`, '/settings']);
  // The late answer of the older order does not take the place of the stop.
  await slow.arrive();
  assert.match(page.text('status'), /^Ordem de parar enviada\./);
  page.state = overview({ settings: { mode: 'off', ai: false, revision: 5, changed_at: at(0), changed_by: 'backoffice' }, servers: [off(), off({ id: id(2), server: 'follower' })], orders: [order({ answers: [{ server: 'primary', result: 'done' }] })] });
  await page.later(4000);
  assert.match(page.text('status'), /^Ordem de parar enviada\. Servidor principal e Segundo servidor: confirmado às/);
});

test('an older order that is still being read does not end the newer one', async () => {
  const page = await open(overview(), { [`/incidents/${id(5)}/diagnose`]: { ai_state: 'wanted' }, '/settings': { mode: 'off', ai: false, revision: 5 } });
  await press(page.byId('defense-open'), 'Uma conexão');
  await press(page.byId('defense-case'), 'Pedir palpite');
  const reading = delayed(null);
  page.slow = reading.answer;
  await page.later(4000); // the reading of the question is on its way
  page.byId('defense-stop').click();
  await settle();
  page.slow = undefined;
  await reading.arrive();
  page.state = overview({ settings: { mode: 'off', ai: false, revision: 5, changed_at: at(0), changed_by: 'backoffice' }, servers: [off(), off({ id: id(2), server: 'follower' })] });
  await page.later(4000);
  assert.match(page.text('status'), /^Ordem de parar enviada\. Servidor principal e Segundo servidor: confirmado às/);
});

test('a connection that was released is not marked by itself', async () => {
  const page = await open(overview(), { [`/incidents/${id(5)}/approve`]: { order_id: 9 } });
  await press(page.byId('defense-open'), 'Uma conexão');
  const box = page.byId('defense-case');
  await press(box, 'Desacelerar as marcadas');
  const [first, second] = incident().suspects;
  for (const state of ['slowed', 'released']) {
    page.state = overview({ open: [incident({ suspects: [{ ...first, state, ...(state === 'slowed' ? { until: at(9) } : {}) }, second] })] });
    page.byId('defense-refresh').click();
    await settle();
  }
  assert.deepEqual(box.querySelectorAll('input').map((i) => i.checked), [false, true]);
});

test('a late verdict does not close the incident that is open now', async () => {
  const slow = delayed({ id: id(5), verdict: 'real' });
  const other = incident({ id: id(4), rule: 'flood' });
  const page = await open(overview({ open: [incident(), other] }), { [`/incidents/${id(5)}/verdict`]: () => slow.answer });
  await press(page.byId('defense-open'), 'Uma conexão');
  await press(page.byId('defense-case'), 'Ataque de verdade');
  await press(page.byId('defense-open'), 'Enxurrada');
  const [first] = page.byId('defense-case').querySelectorAll('input');
  first.checked = false;
  first.dispatch('change');
  await slow.arrive();
  assert.match(page.text('case'), /^Enxurrada/);
  assert.equal(page.byId('defense-case').querySelectorAll('input')[0].checked, false);
});

test('a server that was stopped alone comes back without weakening the other', async () => {
  const alone = overview({ servers: [server(), server({ id: id(2), server: 'follower', mode: 'off', why: 'stopped' })] });
  const page = await open(alone, { '/settings': { mode: 'suggest', ai: false, revision: 5 } });
  await press(page.byId('defense-modes'), 'Voltar para “Sugerir”');
  assert.deepEqual({ ...page.sent[0][1], reason: '' }, { mode: 'suggest', revision: 4, reason: '' });
  const normal = await open();
  assert.doesNotMatch(normal.text('modes'), /Voltar para|Mudar para “Sugerir”/);
});

test('a new reading keeps what the owner marked and where the owner was', async () => {
  const page = await open();
  await press(page.byId('defense-open'), 'Uma conexão');
  const box = page.byId('defense-case');
  const inputs = () => box.querySelectorAll('input');
  const [, second] = inputs();
  second.checked = false;
  second.dispatch('change');
  second.focus();
  page.byId('defense-refresh').click();
  await settle();
  assert.equal(inputs()[1], second, 'the same facts were drawn again');
  // The incident grew: a third connection and one that found no place.
  const more = [...incident().suspects, { ref: 'cccccccc', region: 'RJ', count: 21, state: 'offered', first: at(0), last: at(0) }, { ref: 'dddddddd', region: 'RJ', count: 21, state: 'no_room', first: at(0), last: at(0) }];
  page.state = overview({ open: [incident({ count: 90, clients: 4, suspects: more })] });
  page.byId('defense-refresh').click();
  await settle();
  assert.deepEqual(inputs().map((i) => i.checked), [true, false, false, false], 'a connection that the owner did not see is marked');
  assert.notEqual(inputs()[1], second);
  assert.equal(FakeElement.focused, inputs()[1]);
  inputs()[3].checked = true;
  await press(box, 'Desacelerar as marcadas');
  assert.deepEqual(page.sent[0][1].clients, ['aaaaaaaa', 'dddddddd']);
});

test('an incident that ends while it is open follows its end', async () => {
  const page = await open();
  await press(page.byId('defense-open'), 'Uma conexão');
  assert.equal(page.found.length, 0);
  page.state = overview({ open: [] });
  page.closed = incident({ closed_at: at(-1), close_reason: 'quiet', suspects: [{ ...incident().suspects[0], state: 'slowed', until: at(9) }, incident().suspects[1]] });
  page.byId('defense-refresh').click();
  await settle();
  assert.deepEqual(page.found, [`/incidents/${id(5)}`]);
  assert.match(page.text('case'), /Encerrado em .*O movimento parou.*A medida terminou junto.*Ficou sem medida/s);
  assert.doesNotMatch(page.text('case'), /Espera a sua aprovação|Desacelerada agora|Desacelerar as marcadas/);
  assert.equal(page.byId('defense-case').querySelectorAll('input').length, 0);
  page.byId('defense-refresh').click();
  await settle();
  assert.equal(page.found.length, 1, 'a closed incident is asked again');
});

test('the guess about a closed incident arrives', async () => {
  const asked = { state: 'none', at: null, provider: '', cause: '', advice: '', failure: '' };
  const page = await open(overview({ open: [] }), { [`/incidents/${id(6)}/diagnose`]: { ai_state: 'wanted' } });
  await press(page.byId('defense-incidents-list'), 'Enxurrada');
  await press(page.byId('defense-case'), 'Pedir palpite');
  const closed = incident({ id: id(6), closed_at: at(-100), close_reason: 'quiet', rule: 'flood' });
  page.closed = { ...closed, ai: { ...asked, state: 'wanted', at: at(0) } };
  await page.later(4000);
  assert.match(page.text('status'), /Esperando/);
  page.closed = { ...closed, ai: { ...asked, state: 'failed', at: at(1), failure: 'not_asked' } };
  await page.later(4000);
  assert.match(page.text('status'), /^Pergunta enviada\. Sem palpite: o programa que pergunta estava parado/);
  assert.match(page.text('case'), /Sem palpite: o programa que pergunta estava parado/);
});

test('a measure can end one by one or all together', async () => {
  const page = await open(overview({ servers: [server({ status: { ...server().status, holds: [hold] } })] }));
  await press(page.byId('defense-holds'), 'Liberar');
  assert.deepEqual(page.sent[0].slice(0, 2), ['/clients/0a1b2c3d/release', { instance_id: id(1), reason: 'Conexão liberada no painel' }]);
  page.byId('defense-release-all').click();
  await settle();
  assert.equal(page.sent[1][0], '/release-all');
  // One server alone does not answer for both.
  const one = [{ server: 'primary', result: 'done' }];
  page.state = overview({ orders: [order({ id: 7, kind: 'release_all', answers: one })] });
  await page.later(4000);
  assert.match(page.text('status'), /Esperando a confirmação/);
  assert.match(page.text('orders'), /Servidor principal: Feito\. Segundo servidor: esperando\./);
  page.state = overview({ orders: [order({ id: 7, kind: 'release_all', answers: [...one, { server: 'follower', result: 'not_found' }] })] });
  await page.later(4000);
  assert.equal(page.text('status'), 'Pedido enviado. Servidor principal: Feito. Segundo servidor: Ninguém estava desacelerado.');
  // A silent server is named.
  page.state = overview({ servers: [server({ status: { ...server().status, holds: [hold] } }), server({ id: id(2), server: 'follower' })] });
  page.byId('defense-refresh').click();
  await settle();
  page.byId('defense-release-all').click();
  await settle();
  page.state = overview({ servers: [server(), server({ id: id(2), server: 'follower', fresh: false, reported_at: at(-12) })], orders: [order({ id: 7, kind: 'release_all', answers: one })] });
  await page.later(4000);
  assert.equal(page.text('status'), 'Pedido enviado. Servidor principal: Feito. Segundo servidor: sem notícias, não confirmou.');
  const none = await open();
  assert.equal(none.byId('defense-release-all').disabled, true);
});

test('the guess of the AI is a guess, in our words', async () => {
  const guess = { state: 'answered', at: at(-1), provider: 'go', cause: 'credential_guessing', advice: '<img src=x>', failure: '' };
  const page = await open(overview({ open: [incident({ ai: guess })] }));
  await press(page.byId('defense-open'), 'Uma conexão');
  assert.match(page.text('case'), /Palpite da IA \(acerto ainda não medido\).*Tentativa de adivinhar chaves/s);
  assert.equal(page.byId('defense-case').querySelectorAll('img').length, 0);
  assert.doesNotMatch(page.text('case'), /confiança|certeza/);
  await press(page.byId('defense-case'), 'Pedir outro palpite');
  assert.equal(page.sent[0][0], `/incidents/${id(5)}/diagnose`);

  const failed = await open(overview({ open: [incident({ ai: { ...guess, state: 'failed', failure: 'ceiling' } })], worker: { fresh: false, reported_at: at(-9), notices: false, providers: [] } }));
  await press(failed.byId('defense-open'), 'Uma conexão');
  assert.match(failed.text('case'), /Sem palpite: o limite de gasto foi atingido.*não precisa dele/s);
  assert.equal(failed.byId('defense-test-notice').disabled, true);
  assert.equal(failed.byId('defense-test-ai').disabled, true);
  assert.equal(failed.byId('defense-ai-switch').disabled, true);
  assert.match(failed.text('ai-note'), /sem notícias desde/);
  assert.match(failed.text('notices'), /não está dando notícias/);
});

test('notices and questions rest while the server does not allow the defence', async () => {
  for (const reported of [null, at(-9)]) {
    const page = await open(overview({ ceiling: 'off', ready: false, servers: [], open: [], worker: { fresh: false, reported_at: reported, notices: true, providers: [provider] } }));
    assert.equal(page.text('ai-note'), 'As perguntas descansam enquanto o servidor não permite a defesa.');
    assert.equal(page.text('notices'), 'Os avisos descansam enquanto o servidor não permite a defesa.');
  }
});

test('turning the guesses on says what leaves the server', async () => {
  const page = await open(overview(), { '/settings': { mode: 'suggest', ai: true, revision: 5 } });
  assert.match(page.text('providers'), /US\$ 0,0002 de US\$ 0,05 · 2 de 20 perguntas/);
  page.byId('defense-ai-switch').click();
  await settle();
  assert.match(page.questions[0], /só totais, horários e estados aproximados\. Nunca endereço, conta ou texto/);
  // Nothing about the mode goes with it: the screen can be old.
  assert.deepEqual({ ...page.sent[0][1], reason: '' }, { ai: true, reason: '' });
  page.state = overview({ settings: { ...overview().settings, ai: true } });
  await page.later(4000);
  assert.equal(page.text('status'), 'Escolha guardada. Os palpites automáticos estão ligados.');
});

test('a test shows what the worker answered', async () => {
  const page = await open(overview(), { '/tests': { order_id: 3 } });
  page.byId('defense-test-notice').click();
  await settle();
  assert.equal(page.sent[0][1].kind, 'notice');
  page.state = overview({ orders: [order({ id: 3, kind: 'test_notice', result: 'running' })] });
  await page.later(4000);
  assert.match(page.text('status'), /Esperando/);
  page.state = overview({ orders: [order({ id: 3, kind: 'test_notice', result: 'done' }), order({ id: 2, kind: 'test_ai', created_at: at(-30), expires_at: at(-28), result: 'key_refused' }), order({ id: 1, created_at: at(-40), expires_at: at(-38) })] });
  await page.later(4000);
  assert.equal(page.text('status'), 'Teste pedido. Funcionou.');
  assert.match(page.text('orders'), /Aviso de teste.*Funcionou\..*Teste da IA.*o provedor recusou a chave.*O pedido venceu/s);
});

test('a verdict is kept and the history follows', async () => {
  const page = await open();
  await press(page.byId('defense-open'), 'Uma conexão');
  await press(page.byId('defense-case'), 'Alarme falso');
  assert.deepEqual(page.sent[0].slice(0, 2), [`/incidents/${id(5)}/verdict`, { verdict: 'false_alarm', reason: 'O dono marcou como alarme falso' }]);
  assert.equal(page.questions.length, 0);
  assert.match(page.text('incidents-list'), /Enxurrada de consultas.*Encerrado.*Alarme falso/s);
});

test('a refusal, a lost answer and an old screen say what to do', async () => {
  const page = await open(overview(), { '/settings': () => jsonResponse(409, { error: { code: 'defense.stale', message: 'x' } }) });
  const reads = page.reads;
  await press(page.byId('defense-modes'), 'Mudar para “Só observar”');
  assert.match(page.text('error'), /O modo mudou enquanto a tela estava aberta/);
  assert.equal(page.reads, reads + 1);
  page.state = jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } });
  page.byId('defense-refresh').click();
  await settle();
  assert.match(page.text('error'), /Serviço indisponível.*Os dados na tela são das/);
  assert.equal(page.text('state'), 'Vigiando');
});

test('leaving the page ends the questions and empties it', async () => {
  const page = await open();
  await press(page.byId('defense-open'), 'Uma conexão');
  page.byId('defense-refresh').click();
  await settle();
  page.byId('defense-test-notice').click();
  await settle();
  page.window.popTo('/admin/overview/');
  await settle();
  const reads = page.reads;
  await page.later(120_000);
  assert.equal(page.reads, reads);
  assert.equal(page.text('case') + page.text('open') + page.text('state') + page.text('holds'), '');
});

test('nobody but the owner opens it', async () => {
  const page = await open(overview(), {}, { owner: false, member_name: 'Rita', permissions: ['helpdesk.read', 'audit.read'] });
  assert.equal(page.reads, 0);
  assert.equal(page.window.location.pathname, '/admin/overview/');
});
