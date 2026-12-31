// Replays a Lean contract (docs/architecture/rule-contracts.md) against what the panel shows for the consumption of a
// vehicle. The model is `figure` of contracts/lean/Abastevo/Rules/FuelingsSpans.lean: a line divides the sums.
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { compile, root, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { mountConsumption } = await load('consumptionpanel');

// Only what the panel uses of a page. The reviews of the fleet stand before the list, so they are kept apart.
const reviews = [];
class Node {
  constructor() { this.children = []; this.textContent = ''; this.value = ''; }
  get ownerDocument() { return page; }
  before(...nodes) { reviews.push(...nodes); }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  setAttribute() {}
  querySelectorAll() { return []; }
  focus() {}
  reset() {}
  get text() { return [this.textContent, ...this.children.map(v => v.text)].join('\n'); }
}
const workspace = new Node();
const page = { createElement: () => new Node(), getElementById: () => workspace };
const number = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const authority = { accountId: uuid(4), organization: { id: uuid(1), name: 'Empresa A', membershipId: uuid(5) },
  permissions: ['kpi.dashboard.read'] };

test('B-BR-EMP-741: the panel divides the sums of each line, as the contract does', async () => {
  const file = path.join(root, '..', 'contracts', 'testdata', 'lean', 'fuelings/consumption-ratio.json');
  const { model, cases } = JSON.parse(fs.readFileSync(file, 'utf8'));
  assert.equal(model, 'fuelings/consumption-ratio');
  // The panel refuses an amount that a number of the browser cannot hold, before it divides.
  const shown = cases.filter(c => ['usage', 'quantity', 'cents'].every(key => Number.isSafeInteger(c.out[key])));
  assert.deepEqual(new Set(shown.map(c => c.in.hours)), new Set([false, true]));
  let total;
  const panel = mountConsumption(page, { async privatePost() {
    return { data_mode: 'SYNTHETIC', consumption: {
      method_version: 'fuel-consumption-v1', spans: [], months: [], older_months: false, next_cursor: null,
      vehicles: [{ asset_id: uuid(2), name: 'Caminhão', identifier: '', totals: [total], waiting: { fuelings: 0 } }] } };
  } }, assert.fail);
  panel.select(authority);
  for (const { in: { hours, intervals }, out } of shown) {
    total = { product: intervals[0].product, basis: hours ? 'HOURS' : 'DISTANCE', usage: out.usage,
      quantity_milli: out.quantity, cost_centavos: out.cents, spans: out.count, insufficient: 0 };
    await panel.list();
    const want = `: ${number.format(Number(out.shown) / 100)} ${hours ? 'L/h' : 'km/L'}`
      + ` · R$ ${number.format(out.rate / 100)}/${hours ? 'h' : 'km'} · `;
    const text = workspace.text.replaceAll('\u00a0', ' ');
    const line = text.split('\n').find(v => v.includes(' · ')) ?? panel.state.message;
    assert.ok(line.includes(want), `${JSON.stringify(intervals)}: ${line}, want ${want}`);
    // The average of a fleet of one vehicle is the figure of that vehicle.
    const average = reviews.find(v => v.id === 'fleet-average').text.replaceAll('\u00a0', ' ');
    const [rate, cost] = want.slice(2).split(' · ');
    assert.ok(average.includes(` · ${rate}\n`) && average.includes(`Custo médio · ${cost}\n`), `${average}, want ${want}`);
  }
});
