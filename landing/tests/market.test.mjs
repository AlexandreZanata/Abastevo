import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { addMarketPages, priceDestination, priceRoutes } from '../scripts/content/market-data.mjs';
import { loadSite } from '../scripts/content/site.mjs';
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
  assert.match(html, /Sem dados para comparação/);
  assert.match(html, /Meses sem dados: dezembro de 2025/);
  assert.match(html, /Há poucos meses/);
  assert.match(html, /Sem registros identificados/);
  assert.match(html, /&lt;script&gt;test/);
  assert.match(html, /href="\/consultar\/"/);
  assert.doesNotMatch(html, /NaN|Infinity|<script>test|<polyline/);
});
