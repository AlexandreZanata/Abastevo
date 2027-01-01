import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { Consumption } = await load('consumption');
const { mountConsumption } = await load('consumptionpanel');

const org = uuid(1), truck = uuid(2), fueling = uuid(3), trip = uuid(4), mid = uuid(5);
const auth = { accountId: uuid(6), organization: { id: org, name: 'Empresa A', membershipId: uuid(7) }, permissions: ['kpi.dashboard.read'] };
const spanBase = { basis: 'DISTANCE', product: 'DIESEL_S10', opened_at: '2027-01-01T10:00:00Z', closed_at: '2027-01-01T12:00:00Z',
  closed_by_fueling_id: fueling, opening_reading: 184200000, closing_reading: 184300000, usage: 100000, quantity_milli: 20000, cost_centavos: 20000, fuelings: 2 };
const vehicle = () => ({ asset_id: truck, name: 'Caminhão', identifier: 'ABC1D23', totals: [{ product: 'DIESEL_S10', basis: 'DISTANCE', usage: 100000, quantity_milli: 20000, cost_centavos: 20000, spans: 1, insufficient: 0 }], waiting: { fuelings: 0 } });
const answer = (spans = []) => ({ consumption: { method_version: 'fuel-consumption-v1', vehicles: [vehicle()], spans, months: [], older_months: false, next_cursor: null }, data_mode: 'SYNTHETIC' });

class Node {
  constructor() { this.children = []; this.textContent = ''; this.value = ''; }
  get ownerDocument() { return page; }
  before() {}
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  setAttribute() {}
  querySelectorAll() { return []; }
  focus() {}
  reset() {}
  get text() { return [this.textContent, ...this.children.map(v => v.text)].join('\n').replaceAll('\u00a0', ' '); }
}
let workspace;
const page = { createElement: () => new Node(), getElementById: () => workspace };

test('BR-FUEL-037: trips are labelled alocado with the unassigned remainder, never medido', async () => {
  const span = { ...spanBase,
    trip_allocations: [{ trip_id: trip, label: 'alocado', status: 'ALLOCATED', usage: 60000, quantity_milli: 12000, cost_centavos: 12000 }],
    unassigned_allocation: { label: 'alocado', status: 'ALLOCATED', usage: 40000, quantity_milli: 8000, cost_centavos: 8000 } };
  workspace = new Node();
  const panel = mountConsumption(page, { async privatePost(_, body) { return answer(body.asset_id ? [span] : []); } }, assert.fail);
  panel.select(auth); await panel.list(); await panel.open(truck);
  const text = workspace.text;
  assert.match(text, new RegExp(`Viagem ${trip} — alocado: 60 km`));
  assert.match(text, /Sem viagem atribuída — alocado: 40 km/);
  assert.match(text, /12 kg|12 L|12,00 L/);
  const allocationLines = text.split('\n').filter(line => line.includes('alocado') || line.includes('sem dados'));
  assert.equal(allocationLines.length, 2);
  for (const line of allocationLines) assert.doesNotMatch(line, /medido\b/i);
  const { Consumption: C } = await load('consumption');
  const state = new C({ async privatePost(_, body) { return answer(body.asset_id ? [span] : []); } }, () => {}, () => {});
  state.select(auth); await state.list(); await state.open(truck);
  assert.equal(state.state.spans[0].allocations[0].label, 'alocado');
  assert.equal(state.state.spans[0].unassigned.usage, 40000);
});

test('BR-FUEL-037: a trip touching an insufficient interval shows INSUFFICIENT_DATA and refuses malformed allocations', async () => {
  const insufficient = { ...spanBase, usage: 0, quantity_milli: 0, cost_centavos: 0, reason: 'READING_SUSPECT',
    trip_allocations: [{ trip_id: trip, label: '', status: 'INSUFFICIENT_DATA', reason: 'READING_SUSPECT', usage: 0, quantity_milli: 0, cost_centavos: 0 }] };
  workspace = new Node();
  const panel = mountConsumption(page, { async privatePost(_, body) { return answer(body.asset_id ? [insufficient] : []); } }, assert.fail);
  panel.select(auth); await panel.list(); await panel.open(truck);
  assert.match(workspace.text, new RegExp(`Viagem ${trip} — sem dados suficientes: há leitura do medidor em dúvida`));
  const line = workspace.text.split('\n').find(v => v.includes('sem dados suficientes'));
  assert.ok(line); assert.doesNotMatch(line, /medido\b/i); assert.doesNotMatch(line, /alocado/);
  for (const bad of [
    { ...spanBase, trip_allocations: [{ trip_id: trip, label: 'medido', status: 'ALLOCATED', usage: 1, quantity_milli: 1, cost_centavos: 1 }] },
    { ...spanBase, unassigned_allocation: { trip_id: trip, label: 'alocado', status: 'ALLOCATED', usage: 1, quantity_milli: 1, cost_centavos: 1 } },
    { ...spanBase, unassigned_allocation: { label: 'alocado', status: 'INSUFFICIENT_DATA', reason: 'READING_MISSING', usage: 0, quantity_milli: 0, cost_centavos: 0 } },
    { ...insufficient, trip_allocations: [{ trip_id: trip, label: 'alocado', status: 'ALLOCATED', usage: 1, quantity_milli: 1, cost_centavos: 1 }] },
  ]) {
    const c = new Consumption({ async privatePost() { return answer([bad]); } }, () => {}, () => {});
    c.select(auth); await c.list(); await c.open(truck);
    assert.equal(c.state.spans.length, 0, JSON.stringify(bad));
  }
});
