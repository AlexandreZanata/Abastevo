import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import vm from 'node:vm';
import { execFileSync } from 'node:child_process';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { CALL_COST, CARGO_TYPES, freightPanel, parsePlans, priceTable, productSection, referenceSections, ROAD_ENDPOINTS, unitPrice } from '../scripts/road-costs.mjs';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const planGo = fs.readFileSync(path.join(ROOT, '..', 'backend', 'internal', 'modules', 'commercialapi', 'domain', 'plan.go'), 'utf8');
const plans = parsePlans(planGo);
const panelSource = fs.readFileSync(path.join(ROOT, 'static', 'assets', 'freight-panel.js'), 'utf8');

const sandbox = { URLSearchParams };
vm.runInNewContext(panelSource, sandbox);
const panel = sandbox.freightPanel;

const input = (changes = {}) => ({
  mode: 'cities', from: 'Curitiba/PR', to: 'São Paulo/SP', distance: '', toll: '', cargo: 'GENERAL', axles: '5', dieselPrice: '', dieselEconomy: '',
  combination: true, highPerformance: false, emptyReturn: false, avoidTolls: false, ...changes,
});
const cityCode = (label) => ({ 'curitiba/pr': '4106902', 'sao paulo/sp': '3550308' })[panel.plain(label)];
const query = (changes) => panel.buildQuery(input(changes), cityCode);

test('the price per query comes from the four plans of the backend', () => {
  assert.deepEqual(plans.map(({ calls, centavos }) => [calls, centavos]), [[1000, 0], [25000, 9990], [150000, 29990], [1000000, 99990]]);
  const spaces = (text) => text.replace(/\s/g, ' ');
  assert.deepEqual(plans.map((plan) => spaces(unitPrice(plan, CALL_COST.query))), ['Grátis', 'R$ 0,0040', 'R$ 0,0020', 'R$ 0,0010']);
  assert.deepEqual(plans.map((plan) => spaces(unitPrice(plan, CALL_COST.calculation))), ['Grátis', 'R$ 0,0200', 'R$ 0,0100', 'R$ 0,0050']);
  const html = priceTable(plans);
  for (const calculations of ['200', '5.000', '30.000', '200.000']) assert.ok(html.includes(`>${calculations}</td>`), calculations);
  assert.throws(() => parsePlans('package domain'), /Expected 4 plans/);
});

test('a calculation costs five calls and a catalog query one, as the backend charges', () => {
  assert.deepEqual(CALL_COST, { query: 1, calculation: 5 });
  assert.deepEqual(ROAD_ENDPOINTS.filter(({ cost }) => cost === 5).map(({ path: route }) => route), ['/v1/data/trips/cost', '/v1/data/freight/quote']);
  // The weights live in plan.go once the road endpoints are in the backend.
  const charged = /CostCalculation int64 = (\d+)/.exec(planGo);
  if (charged) assert.equal(Number(charged[1]), CALL_COST.calculation);
});

test('product, reference and panel name every endpoint, cargo and scope', () => {
  assert.equal(ROAD_ENDPOINTS.length, 7);
  for (const { path: route } of ROAD_ENDPOINTS) {
    assert.ok(productSection().includes(`GET ${route}<`), route);
    assert.ok(referenceSections().includes(`GET ${route}<`), route);
  }
  assert.equal(new Set(CARGO_TYPES.map(([code]) => code)).size, 12);
  for (const [code] of CARGO_TYPES) assert.ok(freightPanel().includes(`<option value="${code}"`), code);
  assert.match(productSection(), /roads\.read/);
});

test('the built portal documents the road data and links stay inside it', () => {
  execFileSync('node', ['scripts/build.mjs'], { cwd: ROOT, stdio: 'pipe' });
  const read = (rel) => fs.readFileSync(path.join(ROOT, 'dist', 'developers', rel), 'utf8');
  const pages = { '/developers/': read('index.html'), '/developers/docs/': read('docs/index.html'), '/developers/console/': read('console/index.html') };
  for (const [route, html] of Object.entries(pages)) {
    for (const [, target, anchor] of html.matchAll(/href="(\/developers\/(?:docs\/|console\/)?)?#([\w-]+)"/g)) {
      assert.ok(pages[target || route].includes(`id="${anchor}"`), `${route} links ${target || ''}#${anchor}`);
    }
    const ids = [...html.matchAll(/ id="([^"]+)"/g)].map(([, id]) => id);
    assert.equal(new Set(ids).size, ids.length, `${route} has unique ids`);
  }
  assert.match(pages['/developers/docs/'], /OpenStreetMap \(ODbL 1\.0\)/);
  assert.match(pages['/developers/docs/'], /<code>roads\.read<\/code><\/td>/);
  assert.match(pages['/developers/console/'], /name="scope" value="roads\.read" checked/);
  assert.match(read('llms.txt'), /GET \/v1\/data\/freight\/quote — 5 monthly calls/);
  assert.match(read('changelog/index.html'), /\[1\.1\.0\] — 2026-12-21/);
});

test('every control of the freight panel has a label', () => {
  const html = freightPanel();
  for (const [tag, id] of html.matchAll(/<(?:input|select) id="([^"]+)"[^>]*>/g)) {
    assert.ok(html.includes(`<label for="${id}">`) || html.includes(`<label class="check">${tag}`), id);
  }
  assert.match(html, /<input id="fr-key" type="password" autocomplete="off"/);
});

test('the panel builds the quote from cities or from a typed distance', () => {
  assert.equal(query().query, 'from=4106902&to=3550308&axles=5&cargo=GENERAL&combination=true&high_performance=false&empty_return=false');
  assert.match(query({ avoidTolls: true, emptyReturn: true }).query, /avoid_tolls=true.*empty_return=true/);
  assert.equal(
    query({ mode: 'distance', distance: '1.200', toll: '1.128,40', dieselPrice: '6,19', dieselEconomy: '2,2' }).query,
    'distance_km=1200&toll=112840&axles=5&cargo=GENERAL&combination=true&high_performance=false&empty_return=false&diesel_price_milli=6190&diesel_km_l_tenths=22',
  );
  assert.doesNotMatch(query({ mode: 'distance', distance: '408' }).query, /toll=/, 'an empty toll is not sent as zero');
  for (const [changes, message] of [
    [{ from: 'Curitiba' }, /Escolha a origem/], [{ to: 'Curitiba/PR' }, /cidades diferentes/],
    [{ mode: 'distance', distance: '' }, /distância/], [{ mode: 'distance', distance: '0' }, /distância/], [{ mode: 'distance', distance: '12001' }, /distância/], [{ mode: 'distance', distance: '4,5' }, /distância/],
    [{ mode: 'distance', distance: '408', toll: 'x' }, /pedágio/], [{ mode: 'distance', distance: '408', toll: '-1' }, /pedágio/],
    [{ dieselPrice: '6,19' }, /diesel/], [{ dieselPrice: '6,19', dieselEconomy: '0' }, /diesel/], [{ dieselPrice: '6,1999', dieselEconomy: '2' }, /diesel/],
  ]) assert.match(query(changes).error || '', message, JSON.stringify(changes));
});

test('the key is never stored, sent in the address or printed', () => {
  const command = panel.curl(query().query);
  assert.match(command, /^curl -sS "https:\/\/api\.abastevo\.com\.br\/v1\/data\/freight\/quote\?from=4106902&to=3550308/);
  assert.match(command, /Bearer \$ABASTEVO_API_KEY"$/);
  assert.doesNotMatch(command, /abv_data_/);
  assert.doesNotMatch(panelSource, /localStorage|sessionStorage|document\.cookie|innerHTML|console\.(?:log|info|warn|error|debug)/);
  assert.match(panelSource, /abastevo:signed-out[\s\S]*form\.reset\(\)/);
  const consoleSource = fs.readFileSync(path.join(ROOT, 'static', 'assets', 'console.js'), 'utf8');
  assert.match(consoleSource, /function renderSignedOut\(\) \{\s*document\.dispatchEvent\(new CustomEvent\('abastevo:signed-out'\)\)/);
  assert.ok(panel.KEY_PATTERN.test(`abv_data_00000000-0000-4000-8000-000000000000.${'0'.repeat(64)}`));
  assert.ok(!panel.KEY_PATTERN.test('0'.repeat(32)), 'the account key is not accepted as an API key');
});

test('the breakdown keeps floor, tolls and diesel apart and says what is missing', () => {
  const quote = {
    act: 'Portaria SUROC 22/2026', effective_from: '2026-09-30', table: 'A', axles: 8, axles_used: 7, distance_m: 408000,
    displacement: 278599, loading: 65756, empty_return: 0, floor: 344355, toll: 14550, toll_unknown: 2, toll_return: null, total: 358905,
    diesel: { cost: 114796 }, trip: { tolls: [{}, {}, {}], totals: { unconfirmed: 1 } }, attribution: 'OpenStreetMap',
  };
  const { rows, notes } = panel.describe(quote);
  const value = (label) => rows.find(([name]) => name === label)?.[1].replace(/\s/g, ' ');
  assert.equal(value('Piso mínimo'), 'R$ 3.443,55');
  assert.equal(value('Pedágios da rota (3)'), 'R$ 145,50');
  assert.equal(value('Piso mínimo + pedágio'), 'R$ 3.589,05');
  assert.equal(value('Diesel (só informação)'), 'R$ 1.147,96');
  assert.equal(value('Retorno vazio (92%)'), undefined);
  const text = notes.join('\n');
  for (const part of [/coluna de 8 eixos: foi usada a de 7/, /2 ponto\(s\) de pedágio sem valor/, /1 pedágio\(s\) somados com preço não confirmado/, /Lucro, impostos/, /OpenStreetMap/]) assert.match(text, part);
  const typed = panel.describe({ ...quote, axles_used: 8, toll_unknown: 0, trip: null, diesel: null });
  assert.ok(typed.rows.some(([name]) => name === 'Pedágio informado'));
  assert.equal(typed.notes.length, 2);
});

test('errors say what to do, without echoing the server', () => {
  assert.match(panel.failure(403, 'api.scope_denied'), /roads\.read/);
  assert.match(panel.failure(429, 'api.quota_exceeded'), /cota/);
  assert.match(panel.failure(500, '<b>x</b>'), /HTTP 500/);
  assert.doesNotMatch(panel.failure(500, '<b>x</b>'), /<b>/);
});

test('city suggestions ignore accents and start with the closest name', () => {
  const cities = ['São Paulo das Missões/RS', 'São Paulo/SP', 'Nova São Paulo/SP'].map((label) => ({ label, text: panel.plain(label) }));
  assert.deepEqual(Array.from(panel.suggest(cities, 'sao pau'), ({ label }) => label), ['São Paulo/SP', 'São Paulo das Missões/RS', 'Nova São Paulo/SP']);
  assert.equal(panel.suggest(cities, 's').length, 0);
});
