import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { addMarketPages, priceDestination, priceRoutes } from '../scripts/content/market-data.mjs';
import { loadSite } from '../scripts/content/site.mjs';
import { fleetSummary, marketFeature } from '../scripts/content/market-feature.mjs';
import { historyChart, percent, renderMarket } from '../scripts/content/market.mjs';

test('a price link needs the matching exported geography, including after rollback', () => {
  const city = { id: '5107925', uf: 'MT', name: 'Sorriso' };
  const state = { ...city, id: 'MT', name: 'Mato Grosso' };
  const all = { places: { MT: state, '5107925': city } };
  const index = { version: 1, routes: { MT: '/precos/mt/', '5107925': '/precos/mt/sorriso/' } };
  const resolve = () => priceDestination(city, priceRoutes(index, all));
  assert.equal(resolve().route, '/precos/mt/sorriso/');
  index.routes['5107925'] = '/precos/sp/sorriso/';
  assert.throws(resolve, /price/);
  index.routes['5107925'] = 'javascript:alert(1)';
  assert.throws(resolve, /price/);
  delete index.routes['5107925'];
  assert.equal(resolve().scope, 'state');
  delete index.routes.MT;
  assert.equal(resolve().route, '/consultar/');
});

test('missing data emits nothing, damaged data fails closed', (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'market-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  assert.equal(addMarketPages({ dir, add: assert.fail }), null);
  fs.writeFileSync(path.join(dir, 'manifest.json'), '{"version":1,"sha256":"../../other"}');
  assert.throws(() => addMarketPages({ dir, add: assert.fail }), /edition/);
});

test('history breaks the curve at missing months and handles a zero denominator', () => {
  const chart = historyChart({ '2025-12': 100, '2026-01': null, '2026-02': 50 });
  assert.doesNotMatch(chart, /NaN|Infinity|<polyline/);
  assert.match(chart, /<circle/);
  assert.match(chart, /data-fleet-chart/);
  assert.match(chart, /dez\/25/);
  assert.match(chart, /fev\/26/);
  assert.doesNotMatch(historyChart({ '2026-01': 0, '2026-02': 0 }), /NaN|Infinity/);
  assert.equal(percent(0), '0%');
  assert.equal(percent(-2.75), '−2,75%');
  assert.equal(percent(null), '—');
});

test('a state with an incomplete series keeps the known value, source and price fallback', () => {
  const site = loadSite(new URL('../', import.meta.url).pathname);
  const empty = { top: [], unknown: 0, other: 0 };
  const place = {
    id: 'MT', uf: 'MT', name: 'Mato Grosso', month: '2026-01', total: 5,
    source: 'https://example.org/stock', modelSource: 'https://example.org/models',
    history: { '2025-12': null, '2026-01': 5 }, monthly: null, annual: null,
    types: [{ name: '<script>test</script>', count: 5, percent: 100 }], parentShare: 10,
    brands: empty, models: empty, modelTotal: 0,
  };
  const entry = { route: '/mercado/mt/', lastmod: '2026-02-01', title: 'Test', headline: 'Test', description: 'Test', place };
  site.market = { month: 'janeiro de 2026', routes: { MT: entry.route }, children: new Map(), prices: new Map() };
  const html = renderMarket(site, entry, 'https://example.org', site.defaultLocale);
  const card = html.match(/<aside class="market-invite">([\s\S]+?)<\/aside>/)[1];
  assert.match(card, /mercado-pro-speedometer-1344w\.[a-f\d]{8}\.webp" alt="" width="1344" height="896" loading="lazy"/);
  assert.match(card, /href="\/mercado\/pro\/">Testar Mercado Pro/);
  assert.equal(card.match(/<a /g).length, 1);
  assert.match(card, /10 análises grátis/);
  assert.match(card, /Sem cartão/);
  assert.match(html, /Sem base de comparação/);
  assert.match(html, /Meses sem dados: dezembro de 2025/);
  assert.match(html, /Há poucos meses/);
  assert.match(html, /Sem registros identificados/);
  assert.match(html, /&lt;script&gt;test/);
  assert.match(html, /href="\/consultar\/"/);
  assert.doesNotMatch(html, /NaN|Infinity|<script>test|<polyline/);
});

test('the home distinguishes no comparison, zero base, stability, decline and growth', () => {
  const sample = annual => fleetSummary({ id: 'DF', total: 1234, annual }, { prefix: '' });
  assert.deepEqual(sample(null), {
    title: 'Frota registrada no Distrito Federal', total: '1.234', change: 'Sem dados para comparação', direction: 'none',
  });
  assert.equal(sample({ delta: 1234, percent: null }).change, 'Base zero · sem percentual');
  for (const [delta, rate, direction, change] of [
    [-14, -1.12, 'down', '−1,12%'], [0, 0, 'flat', '0%'], [34, 2.8333, 'up', '+2,83%'],
  ]) {
    const summary = sample({ delta, percent: rate });
    assert.equal(summary.direction, direction);
    assert.equal(summary.change, change);
  }
});

test('the homepage selector and static Brazil summary belong to the published edition', () => {
  const root = new URL('../', import.meta.url).pathname;
  const { market, defaultLocale } = loadSite(root, { marketDir: path.resolve(root, '../backend/internal/modules/market/snapshot/data') });
  const html = marketFeature(market, '', defaultLocale);
  assert.ok(html.includes('Senatran · ' + market.month));
  assert.ok(html.includes('>' + market.places.BR.total.toLocaleString('pt-BR') + '</strong>'));
  assert.equal(market.children.get('BR').length, 27);
  const options = [...html.matchAll(/<option value="(\w+)"[^>]+data-count="(\d+)"/g)];
  const expected = [market.places.BR, ...market.children.get('BR')];
  assert.deepEqual(options.map(([, id, count]) => [id, Number(count)]), expected.map(place => [place.id, place.total]));
  assert.doesNotMatch(html, /market-pro\.js|market-cities|mf-graphic/);
});

test('fleet windows use calendar distance, not row indices, across release dates', async () => {
  const { fleetMonths, fleetWindows } = await import('../scripts/content/market-history.mjs');
  const rows = fleetMonths({ '2027-01': 0, '2026-12': 10, '2027-02': 5, '2027-04': 6, '2028-04': 9 });
  assert.equal(rows[1].change.delta, -10);
  assert.deepEqual(rows[2].change, { delta: 5, percent: null });
  assert.equal(rows[3].value, null);
  assert.equal(rows[4].change, null);
  assert.deepEqual(rows.at(-1).annual, { delta: 3, percent: 50 });
  assert.deepEqual(fleetWindows(rows).map(w => w.length), [4, 7, 13, 17]);
  const single = fleetMonths({ '2027-03': 0 });
  assert.equal(single[0].annual, null);
  assert.equal(fleetWindows(single).length, 1);
  assert.doesNotMatch(historyChart({ '2027-01': 8, '2027-03': 12 }), /<polyline|NaN|Infinity/);
  assert.match(historyChart({ '2027-03': 0 }), /cx="500"/);
});

test('market badges use the exact brand, not its rank, and handle a missing category', async () => {
  const { ranking } = await import('../scripts/content/market.mjs');
  const data = { top: ['GM', 'Acme', 'Chevrolet', 'Honda'].map(name => ({ name, count: 1 })), other: 75, unknown: 21 };
  const html = ranking('Marcas', data, 100, true);
  assert.match(html, /gm\.svg[\s\S]+Acme[\s\S]+chevrolet\.png[\s\S]+honda\.svg/);
  assert.doesNotMatch(html, /acme\./);
  assert.match(html, /79,00%/);
  assert.match(html, /1,00%/);
  assert.doesNotMatch(ranking('Modelos', data, 100, false), /<img/);
});
