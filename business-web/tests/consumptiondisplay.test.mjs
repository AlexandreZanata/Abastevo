// BR-ORG-039: the company chooses how consumption is written. The panel learns it with the company, and only the
// text changes: the sums, the costs and the figure of an hour meter stay the same.
import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CurrentMemberships } = await load('company');
const { mountConsumption } = await load('consumptionpanel');
const { evidenceLine } = await load('findings');
const { mountIntelligencePanel } = await load('intelligencepanel');
const { consumptionRate } = await load('format');

const account = uuid(4), org = uuid(1), member = uuid(5), truck = uuid(2), van = uuid(3), tractor = uuid(6);
const organization = { id: org, membership_id: member, name: 'Empresa A', data_mode: 'SYNTHETIC', state: 'ACTIVE', suspension_reason: '' };
async function authority(display) {
  const source = new CurrentMemberships({ async privatePost(path) {
    return path.endsWith('/list') ? { account_id: account, organizations: [organization], next_after_org_id: '' }
      : { account_id: account, organization, permissions: ['kpi.dashboard.read'], invitation_grants: [], invitation_validity_days: 7, consumption_display: display };
  } });
  const signal = new AbortController().signal;
  await source.list(account, signal);
  return source.authorize(account, org, signal);
}

// Only what the panel uses of a page.
let reviews = [];
class Node {
  constructor() { this.children = []; this.options = []; this.textContent = ''; this.value = ''; }
  get ownerDocument() { return page; }
  before(...nodes) { reviews.push(...nodes); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  after() {}
  setAttribute() {}
  removeAttribute() {}
  addEventListener() {}
  insertBefore(node) { this.append(node); }
  querySelectorAll() { return []; }
  focus() {}
  reset() {}
  get text() { return [this.textContent, ...this.children.map(v => v.text)].join('\n').replaceAll('\u00a0', ' '); }
}
let workspace;
const page = { createElement: () => new Node(), getElementById: () => workspace };
const total = (basis, usage, quantity) => ({ product: 'DIESEL_S10', basis, usage, quantity_milli: quantity, cost_centavos: 38940, spans: 1, insufficient: 0 });
const vehicle = (id, name, figure) => ({ asset_id: id, name, identifier: '', totals: [figure], waiting: { fuelings: 0 } });
const span = { product: 'DIESEL_S10', basis: 'DISTANCE', opened_at: '2026-12-10T10:00:00Z', closed_at: '2026-12-20T10:00:00Z', closed_by_fueling_id: uuid(7),
  opening_reading: 20100000, closing_reading: 20600000, usage: 500000, quantity_milli: 62500, cost_centavos: 38940, fuelings: 1 };
async function screen(display) {
  workspace = new Node(); reviews = [];
  const panel = mountConsumption(page, { async privatePost(_, body) {
    return { data_mode: 'SYNTHETIC', consumption: { method_version: 'fuel-consumption-v1', months: [], older_months: false, next_cursor: null,
      spans: body.asset_id ? [span] : [],
      vehicles: [vehicle(truck, 'Caminhão', total('DISTANCE', 500000, 62500)), vehicle(van, 'Furgão', total('DISTANCE', 500000, 37500)),
        vehicle(tractor, 'Trator', total('HOURS', 7200, 20000))].filter(v => !body.asset_id || v.asset_id === body.asset_id) } };
  } }, assert.fail);
  panel.select(await authority(display));
  await panel.list();
  const list = workspace.text, average = reviews.find(v => v.id === 'fleet-average').text;
  await panel.open(truck);
  return { list, average, spans: workspace.text };
}

test('BR-ORG-039: the three views write the unit that the company chose', async () => {
  const km = await screen('KM_PER_L'), per100 = await screen('L_PER_100KM');
  for (const view of [km.list, km.spans]) assert.match(view, /8,00 km\/L · R\$ 0,78\/km · 500 km com 62,5 L/);
  for (const view of [per100.list, per100.spans]) assert.match(view, /12,50 L\/100 km · R\$ 0,78\/km · 500 km com 62,5 L/);
  // 100 L over 1,000 km. The note is about the figure that is written.
  assert.match(km.average, /10,00 km\/L/); assert.match(per100.average, /10,00 L\/100 km/);
  assert.match(km.average, /8,00 km\/L · 20% abaixo da média/); assert.match(per100.average, /12,50 L\/100 km · 25% acima da média/);
  for (const view of Object.values(per100)) assert.doesNotMatch(view, /km\/L/);
  for (const view of Object.values(km)) assert.doesNotMatch(view, /L\/100 km/);
  // An hour meter has one unit only.
  for (const view of [km.list, per100.list]) assert.match(view, /10,00 L\/h/);
  const back = text => text.replaceAll('12,50 L/100 km', '8,00 km/L').replaceAll('7,50 L/100 km', '13,33 km/L');
  assert.equal(back(per100.list), km.list);
});
test('BR-ORG-039: a finding compares in the same unit, and an unknown choice keeps km/L', async () => {
  const evidence = { usage: 500000, quantity_milli: 200000, baseline_usage: 3600000, baseline_quantity_milli: 1050000, baseline_spans: 6, usage_unit: 'METRE' };
  assert.equal(evidenceLine('FT-004', evidence, true), '40,00 L/100 km neste intervalo · 29,17 L/100 km nos 6 intervalos anteriores');
  assert.equal(consumptionRate(7200, 20000, true, true), '10,00 L/h');
  assert.equal((await authority('L_PER_100KM')).consumptionPer100, true);
  for (const other of ['KM_PER_L', undefined, '', 7, 'MPG']) assert.equal((await authority(other)).consumptionPer100, undefined, String(other));
});
test('BR-ORG-039: the list and the choice of the findings use the unit too', async () => {
  const nodes = new Map(), element = id => nodes.get(id) ?? (nodes.set(id, new Node()), nodes.get(id));
  const finding = { id: uuid(8), findingType: 'FT-004', severity: 'MEDIUM', state: 'OPEN', title: '', nonProofNote: '', revision: 1, followup: { action: '', subject: '', unsupported: false },
    evidence: { usage: 500000, quantity_milli: 200000, usage_unit: 'METRE' } };
  const source = new Proxy({ async listFindings() { return { findings: [finding] }; } },
    { get: (kept, name) => kept[name] ?? (async () => { throw new Error('not in this test'); }) });
  const panel = mountIntelligencePanel({ createElement: () => new Node(), getElementById: element }, {}, source, assert.fail);
  for (const [display, want] of [['KM_PER_L', /2,50 km\/L neste intervalo/], ['L_PER_100KM', /40,00 L\/100 km neste intervalo/]]) {
    panel.select({ ...await authority(display), permissions: ['find.finding.read', 'find.finding.resolve'] });
    await new Promise(r => setTimeout(r, 10));
    for (const id of ['intel-finding-list', 'intel-finding-choice']) assert.match(element(id).text, want, id);
  }
});
