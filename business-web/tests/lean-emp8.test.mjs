import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { compile, root, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { equalParts } = await load('expensesplits');
const { companyDay, dayProblem } = await load('companyday');

// The cases come from the Lean models (contracts/lean/Abastevo/Rules/Emp8Split.lean and Emp8Payable.lean).
// Never edit them by hand.
const replay = (model, answer) => test(model, () => {
  const file = path.join(root, '..', 'contracts', 'testdata', 'lean', model + '.json');
  const { cases } = JSON.parse(fs.readFileSync(file, 'utf8'));
  assert.ok(cases.length > 20, String(cases.length));
  for (const { in: given, out } of cases) assert.deepEqual(answer(given), out, JSON.stringify(given));
});

// Day 1 is 2000-01-01.
const civil = n => new Date(Date.UTC(2000, 0, n)).toISOString().slice(0, 10);
const number = day => Date.parse(day + 'T00:00:00Z') / 86400000 - Date.UTC(1999, 11, 31) / 86400000;

replay('emp8/split-equal', ({ total, places }) => equalParts(String(total), places).map(Number));

// A date field gives an empty text for what is no day.
replay('emp8/day-limits', ({ first, today, day }) => {
  const early = 'before the record';
  const problem = dayProblem(day === null ? '' : civil(day), civil(first), civil(today), early);
  if (problem === '') return '';
  if (problem === early) return 'TOO_EARLY';
  if (problem.startsWith('Informe a data')) return 'INVALID';
  assert.ok(problem.includes(civil(today).split('-').reverse().join('/')), problem);
  return 'AFTER_TODAY';
});

// The clock of the device is one instant everywhere; only the zone of the company tells the day.
replay("emp8/company-day", ({ zone, minute }) =>
  number(companyDay(zone, new Date(Date.UTC(1999, 11, 31) + minute * 60000))));

// Not in a model: without the right nothing leaves the panel (B-BR-EMP-842).
test('without the right to the content of documents a receipt is never asked for', async () => {
  const { FuelReviews } = await load('fuelreviews');
  const id = uuid(11), receipt = uuid(12), at = '2026-11-24T10:00:00Z', sent = [];
  const submitted = { sequence: 1, kind: 'SUBMIT', state: 'SUBMITTED', reason: '', recorded_at: at,
    warning_notes: {}, fuel_entered_tank: null };
  const view = { fueling_id: id, asset_id: uuid(7), product: 'DIESEL_S10', unit: 'L', quantity: '150000',
    paid_centavos: '97350', reporting_day: '2026-11-24', state: 'SUBMITTED', sequence: 1, warnings: [],
    suspected_duplicate: false, history: [submitted],
    attachments: [{ document_id: receipt, storage_state: 'STORED' }] };
  const transport = { privatePost: async () => view,
    privateContent: async path => { sent.push(path); throw new Error('the content is not needed here'); } };
  const organization = { id: uuid(10), membershipId: uuid(2), name: 'Empresa de teste' };
  for (const [extra, requests] of [[[], 0], [['doc.document.view_content'], 1]]) {
    sent.length = 0;
    const panel = new FuelReviews(transport, () => {}, () => {});
    panel.select({ accountId: uuid(1), organization, permissions: ['fuel.fueling.review', ...extra] });
    await panel.open(id);
    assert.equal(panel.state.detail?.id, id);
    assert.equal(await panel.content(receipt), null);
    assert.equal(sent.length, requests, extra.join());
  }
});
