import { readFileSync } from 'node:fs';
import path from 'node:path';
import test, { after, before } from 'node:test';
import assert from 'node:assert/strict';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { compileApp, jsonResponse, settle } from './support/fake-dom.mjs';

const root = fileURLToPath(new URL('..', import.meta.url));
const route = '/admin/sources/';
let app;
before(() => { app = compileApp(root); });
after(() => app.cleanup());

const source = (id, more = {}) => ({
  source: id, state: 'HEALTHY', reason: '', since: '2026-12-01', data_on: null, failed_days: 0, hand_made: false, checked_at: '2026-12-25T11:00:00Z', ...more,
});

async function openSources(handler, who = { owner: false, member_name: 'Ana', permissions: ['sources.read'] }) {
  const page = await app.mount({
    fetchHandler(input, init) {
      if (input === '/v1/admin/session') {
        return jsonResponse(200, init.method === 'POST'
          ? { csrf_token: 'fixture-session', expires_at: '2026-12-25T20:00:00Z' }
          : { key_fingerprint: 'fixture', expires_at: '2026-12-25T20:00:00Z', ...who });
      }
      return handler(input, init);
    },
  });
  page.byId('admin-key').value = 'fixture-login';
  page.byId('login-form').dispatch('submit');
  await settle();
  page.window.popTo(route);
  await settle();
  return page;
}
const rows = (page) => page.byId('sources-rows').children.map((row) => row.children.map((cell) => cell.textContent));

test('the sources with a problem come first, each with its state and reason in words', async () => {
  const asked = [];
  const page = await openSources((input, init) => {
    asked.push(`${init.method} ${input}`);
    return jsonResponse(200, { items: [
      source('anp-registry', { data_on: '2026-12-24' }),
      source('anp-fines', { state: 'OFF', reason: 'switched-off' }),
      source('ibge-cities', { failed_days: 2 }),
      source('road-tolls', { state: 'LATE', reason: 'older-than-limit', since: '2026-12-20', data_on: '2026-06-22', hand_made: true }),
      source('anp-survey', { state: 'HELD', reason: 'price-jump', since: '2026-12-25', data_on: '2026-12-12' }),
      source('lubricants', { state: null, since: null, checked_at: null, hand_made: true }),
      source('a-newer-source', { state: 'LATE', reason: 'a-newer-reason' }),
    ] });
  });
  assert.deepEqual(asked, ['GET /v1/admin/sources']);
  assert.equal(page.byId('view-sources').hidden, false);
  assert.deepEqual(rows(page), [
    ['Preços semanais da ANP', 'Retida', 'O preço de um combustível mudou mais de 25% nos mesmos postos.', '12/12/2026', '25/12/2026'],
    ['Pedágios', 'Atrasada', 'O dado mais novo passou do limite de idade desta fonte. Esta tabela é renovada à mão.', '22/06/2026', '20/12/2026'],
    ['a-newer-source', 'Atrasada', 'a-newer-reason', '—', '01/12/2026'],
    ['Cadastro de postos da ANP', 'Em dia', '', '24/12/2026', '01/12/2026'],
    ['Lista de cidades do IBGE', 'Em dia', 'Sem resposta há 2 dias.', '—', '01/12/2026'],
    ['Lubrificantes da ANP', 'Sem verificação', '', '—', '—'],
    ['Multas da ANP', 'Desligada', 'Está desligada, e ninguém vê nada dela.', '—', '01/12/2026'],
  ]);
  assert.match(page.byId('sources-status').textContent, /^3 fontes precisam de atenção\. Última verificação: 25\/12\/2026/);
});

// The check of one source, or the whole check, can stop on our side. The old state
// stays on the page, so the page says how old it is.
test('an old state is never shown as the one of today', async () => {
  const ago = (hours) => new Date(Date.now() - hours * 3600e3).toISOString();
  const shown = async (items) => {
    const page = await openSources(() => jsonResponse(200, { items }));
    return [page.byId('sources-status').textContent, rows(page).map((row) => row[2])];
  };
  const [today, yesterday] = [ago(1), ago(25)];
  const [lead, reasons] = await shown([
    source('anp-survey', { checked_at: today }), source('anp-registry', { checked_at: yesterday }),
    source('road-tolls', { state: null, since: null, checked_at: null }),
  ]);
  assert.deepEqual(reasons, ['', `Verificada pela última vez em ${yesterday.slice(0, 10).split('-').reverse().join('/')}.`, '']);
  assert.match(lead, /^Nenhuma fonte precisa de atenção\. Última verificação: .+\. 1 fonte está sem verificação\.$/);
  const two = ['anp-fines', 'road-tolls'].map((id) => source(id, { state: null, since: null, checked_at: null }));
  assert.match((await shown([source('anp-survey', { checked_at: ago(29) }), ...two]))[0], / 2 fontes estão sem verificação\.$/);
  assert.match((await shown([source('anp-survey', { checked_at: ago(31) })]))[0], /A verificação diária parou, e os estados podem ter mudado desde então\.$/);
  assert.doesNotMatch((await shown([source('anp-survey', { checked_at: ago(29) })]))[0], /parou|sem verificação/);
});

test('without a check the page says so, and a failure clears the old list', async () => {
  let fail = false;
  const page = await openSources(() => (fail
    ? jsonResponse(503, { error: { code: 'admin.unavailable', message: 'x' } })
    : jsonResponse(200, { items: [source('anp-survey', { state: null, since: null, checked_at: null })] })));
  assert.match(page.byId('sources-status').textContent, /Nenhuma verificação ainda/);
  fail = true;
  page.window.popTo('/admin/support/');
  await settle();
  page.window.popTo(route);
  await settle();
  assert.deepEqual(rows(page), []);
  assert.notEqual(page.byId('sources-error').textContent, '');
});

// B-BR-HEALTH-10: the audit permission does not open the list.
test('who only audits neither sees nor loads the sources', async () => {
  const page = await openSources((input) => (input === '/v1/admin/sources'
    ? assert.fail('the list was asked for') : jsonResponse(200, { items: [], next_cursor: '' })), { owner: false, member_name: 'Caio', permissions: ['audit.read', 'usage.read'] });
  assert.equal(page.window.location.pathname, '/admin/overview/');
  assert.equal(page.byId('view-sources').hidden, true);
});

test('every source, state and reason of the contract has words in Portuguese', async () => {
  const contract = (name) => JSON.parse(readFileSync(path.join(root, '..', 'contracts', 'testdata', 'anp-source', name), 'utf8'));
  const { sources, reasons } = contract('sources-v1.json');
  const { holds } = contract('reasons-v1.json');
  const { SOURCE_NAMES, SOURCE_REASONS, SOURCE_STATES } = await import(pathToFileURL(path.join(app.outDir, 'sources.js')).href);
  const sorted = (list) => [...new Set(list)].sort();
  assert.deepEqual(sorted(Object.keys(SOURCE_NAMES)), sorted(sources.map(({ id }) => id)));
  assert.deepEqual(sorted(Object.keys(SOURCE_REASONS)), sorted([...reasons, ...holds].map(({ code }) => code)));
  assert.deepEqual(sorted(Object.keys(SOURCE_STATES)), sorted(['HELD', ...reasons.map(({ state }) => state)]));
  for (const words of [...Object.values(SOURCE_NAMES), ...Object.values(SOURCE_REASONS)]) assert.ok(words.length > 3, words);
});

// BO-113.
test('the list empties when the page is left, and a late answer adds no row', async () => {
  let release;
  const answer = () => jsonResponse(200, { items: [source('anp-survey')] });
  const page = await openSources((input) => (input !== '/v1/admin/sources' ? jsonResponse(200, { items: [] }) : release === undefined ? answer() : new Promise((resolve) => { release = () => resolve(answer()); })));
  assert.equal(rows(page).length, 1);
  page.window.popTo('/admin/security/');
  await settle();
  assert.deepEqual(rows(page), []);
  assert.equal(page.byId('sources-status').textContent, '');
  release = () => {};
  page.window.popTo(route);
  page.window.popTo('/admin/security/');
  release();
  await settle();
  assert.deepEqual(rows(page), []);
});
