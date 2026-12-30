import assert from 'node:assert/strict';
import test from 'node:test';
import { ReportError, readComparison } from '../lib/contract.mjs';
import { MONTHS, city, pair, ranking, reply } from './fixture.mjs';

/** Rejects with a stable code and one Portuguese sentence. */
function rejects(code, change) {
  const document = pair();
  const result = change(document) ?? document;
  assert.throws(() => readComparison(result), (error) => {
    assert.ok(error instanceof ReportError, String(error));
    assert.equal(error.code, code);
    assert.match(error.message, /^[A-ZÀ-Ú].*\.$/);
    return true;
  });
}

test('keeps the chosen order and drops every field a report does not show', () => {
  const document = pair();
  document.rows.reverse();
  document.token = 'SENTINEL';
  document.rows[0].session = { email: 'SENTINEL' };
  document.rows[0].types[0].owner = 'SENTINEL';
  document.rows[0].brands.top[0].plan = 'SENTINEL';
  const before = JSON.stringify(document);
  const comparison = readComparison(document);
  assert.deepEqual(comparison.cities.map((c) => c.name), ['Beta', 'Alfa']);
  assert.ok(!JSON.stringify(comparison).includes('SENTINEL'));
  assert.equal(JSON.stringify(document), before);
  assert.deepEqual(comparison.months, MONTHS);
});

test('accepts two to five distinct cities', () => {
  const rows = ['11', '12', '13', '14', '15', '16'].map((prefix, i) =>
    city({ id: `${prefix}00001`, name: `Cidade ${i}`, uf: ['RO', 'AC', 'AM', 'RR', 'PA', 'AP'][i] }));
  assert.equal(readComparison(reply(...rows.slice(0, 5))).cities.length, 5);
  rejects('cities.count', () => reply(rows[0]));
  rejects('cities.count', () => reply(...rows));
  rejects('cities.count', () => reply());
  rejects('cities.duplicate', () => reply(rows[0], rows[0]));
});

test('rejects codes that do not belong to a city of the stated UF', () => {
  rejects('city.state', (d) => { d.rows[0].uf = 'SP'; });
  rejects('city.state', (d) => { d.rows[0].uf = 'BR'; });
  rejects('city.state', (d) => { d.rows[0].uf = 'constructor'; });
  for (const id of ['MT', 'BR', '510000', '51000011', 5100001, '51000O1', null]) {
    rejects('city.code', (d) => { d.rows[0].id = id; });
  }
});

test('rejects mixed or malformed competences', () => {
  rejects('month.mixed', (d) => { d.rows[1].month = '2026-09'; });
  rejects('reply.invalid', (d) => { d.month = '2026-13'; });
  rejects('reply.invalid', (d) => { d.month = 'outubro'; });
  rejects('history.invalid', (d) => { d.rows[0].history['2026-11'] = 1000; });
  rejects('history.invalid', (d) => { d.rows[0].history['2026-1'] = 1000; });
  rejects('history.total', (d) => { delete d.rows[0].history['2026-10']; });
});

test('keeps a missing month missing and ignores months before the window', () => {
  const document = pair();
  document.rows[0].history['2026-03'] = null;
  delete document.rows[0].history['2026-05'];
  document.rows[0].history['2024-01'] = 7;
  const { series } = readComparison(document).cities[0];
  assert.equal(series.length, 13);
  assert.deepEqual([series[5], series[7]], [null, null]);
  assert.ok(!series.includes(7));
});

test('rejects counts and totals that disagree', () => {
  for (const total of [-1, 1.5, '1000', NaN, 2 ** 53, null, undefined, -0]) {
    rejects('city.total', (d) => { d.rows[0].total = total; });
  }
  rejects('history.total', (d) => { d.rows[0].total = 1001; });
  rejects('types.total', (d) => { d.rows[0].types[0].count += 1; });
  rejects('types.total', (d) => { d.rows[0].types[0].percent += 0.01; });
  rejects('types.duplicate', (d) => { d.rows[0].types.push({ ...d.rows[0].types[2] }); });
  rejects('types.invalid', (d) => { d.rows[0].types = []; });
  rejects('types.base', (d) => { delete d.rows[0].types[0].previous; });
  rejects('types.base', (d) => { d.rows[0].types[0].previous += 1; });
  rejects('ranking.total', (d) => { d.rows[0].brands.unknown += 1; });
  rejects('ranking.total', (d) => { d.rows[0].modelTotal += 1; });
  rejects('ranking.total', (d) => { d.rows[0].brands = ranking(990, [['Honda', 900]]); });
  rejects('ranking.order', (d) => { d.rows[0].brands = ranking(990, [['Fiat', 90], ['Honda', 900]]); });
  rejects('ranking.order', (d) => { d.rows[0].brands = ranking(990, [['Honda', 495], ['Honda', 495]]); });
  rejects('ranking.invalid', (d) => { d.rows[0].models = null; });
  rejects('ranking.invalid', (d) => { d.rows[0].models = ranking(990, Array.from({ length: 11 }, (_, i) => [`M${i}`, 90])); });
});

test('rejects a published change that the history does not support', () => {
  rejects('history.change', (d) => { d.rows[0].annual.delta += 1; });
  rejects('history.change', (d) => { d.rows[0].annual.percent += 0.001; });
  rejects('history.change', (d) => { d.rows[0].annual = null; });
  rejects('history.change', () => reply(pair().rows[1], city({ base: null, annual: { delta: 0, percent: 0 } })));
  assert.equal(readComparison(reply(pair().rows[1], city({ base: null }))).cities[1].series[0], null);
  assert.equal(readComparison(reply(pair().rows[1], city({ base: 0, total: 5 }))).cities[1].series[0], 0);
});

test('accepts special characters and rejects invisible ones', () => {
  for (const name of ["Alta Floresta d'Oeste", '<b>&"São João"</b>', '=SOMA(A1)', 'A;B', 'Vila Bela da Santíssima Trindade']) {
    const document = pair();
    document.rows[0].name = name;
    assert.equal(readComparison(document).cities[0].name, name);
  }
  for (const name of ['', ' Alfa', 'Al\nfa', 'Al\tfa', 'Al\u202Efa', 'Al\u200Bfa', 'Al\u0000fa', '\uD800', 'x'.repeat(121), 7]) {
    rejects('city.name', (d) => { d.rows[0].name = name; });
  }
});

test('links only to the two official publishers', () => {
  for (const source of ['http://www.gov.br/transportes/x', 'https://www.gov.br.evil.test/transportes/', 'javascript:alert(1)',
    'https://www.gov.br/transportes/"onclick="x', 'https://www.gov.br/transportes/../../x', null]) {
    rejects('source.invalid', (d) => { d.rows[0].source = source; });
  }
  rejects('source.invalid', (d) => { d.rows[0].modelSource = d.rows[0].source; });
});

test('rejects anything that is not a reply', () => {
  for (const value of [null, undefined, [], 'x', 1, {}, { month: '2026-10' }, { month: '2026-10', rows: {} }]) {
    assert.throws(() => readComparison(value), ReportError);
  }
  rejects('city.code', (d) => { d.rows[0] = null; });
});
