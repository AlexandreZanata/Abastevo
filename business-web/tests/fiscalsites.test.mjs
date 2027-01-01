import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { Fiscal, entryInput, parseOverview } = await load('fiscal');
const { destinations, grantSites, parseSites, pick } = await load('fiscalsites');
const { parseCash } = await load('fiscalcash');
const { parseClients } = await load('fiscalclients');
const { ApiError } = await load('api');

const org = uuid(1), base = '/v1/orgs/' + org + '/fiscal/';
const home = uuid(11), branch = uuid(12), other = uuid(13), gone = uuid(14), moved = uuid(20), operation = uuid(30);
const who = (...permissions) => ({ accountId: uuid(2), organization: { id: org, name: 'Empresa A', membershipId: uuid(3) }, permissions });
const all = ['fiscal.ledger.manage', 'fin.payment.record', 'subs.plan.manage'];
const place = (id, name, suffix, extra = {}) => ({ establishment_id: id, name, cnpj_suffix: suffix, role: 'BRANCH', legal_group: 1, default: false, active: true, ...extra });
const list = (extra = {}, ...items) => ({ required: true, default_required: false, company: true, establishments: items.length ? items : [
  place(home, 'Centro', '000101', { role: 'HEAD_OFFICE', default: true }), place(branch, 'Filial', '000292'),
  place(other, 'Outra raiz', '000104', { legal_group: 2 }), place(gone, 'Antiga', '000373', { active: false })], ...extra });
const none = { revenue_centavos: 0, cost_centavos: 0, expense_centavos: 0, adjustment_centavos: 0 };
const side = (id, quantity, value, extra = {}) => ({ operation_id: id, kind: 'TRANSFER', sku: 'OLEO-01', unit: 'L', recorded_at: '2026-12-20T15:00:00Z', original_id: '',
  quantity_delta_milli: quantity, value_delta_centavos: value, ...none, transfer_id: moved, ...extra });
const overview = (entries = [], items = [{ sku: 'OLEO-01', unit: 'L', quantity_milli: 3000, value_centavos: 900, revision: 4 }]) => ({ items, entries, drafts: [], more: false,
  next_cursor: '', billing: { state: 'DISABLED', can_write: true, sales: false, plan: '', portal_url: '' } });
const refuse = (code, kind = 'conflict') => { throw new ApiError(kind, code); };

function panel(answer, permissions = all) {
  const calls = [], lost = [];
  const c = new Fiscal({ async privatePost(path, body, signal) {
    assert.ok(path.startsWith(base));
    calls.push([path.slice(base.length), structuredClone(body)]);
    return answer(path.slice(base.length), body, signal);
  } }, () => {}, m => lost.push(m), () => assert.fail('no navigation'));
  c.select(who(...permissions));
  return { c, calls, lost };
}
// A server with two or more establishments: every ledger read must name one.
const server = (sites = list(), rows = {}) => (path, body) => {
  if (path === 'establishments/read') return sites;
  if (path === 'overview/read') return body.establishment_id ? overview(rows[body.establishment_id]) : refuse(sites.default_required ? 'ESTABLISHMENT_DEFAULT_REQUIRED' : 'ESTABLISHMENT_REQUIRED');
  if (path === 'entries/post' || path === 'establishments/default') return { operation_id: body.operation_id, replayed: false };
  return assert.fail(path);
};

test('B-BR-FIS-202 a company with one establishment keeps every request of the earlier panel', async () => {
  const { c, calls } = panel(path => path === 'overview/read' ? overview() : { operation_id: operation, replayed: false });
  await c.load();
  assert.equal(c.state.sites, null);
  assert.equal(c.place, 'Empresa A');
  assert.equal(c.rangeName, '');
  assert.deepEqual(c.destinations, []);
  await c.post({ kind: 'EXPENSE', amount: '10' }, operation);
  c.siteRange('ALL');
  await c.siteOpen(branch);
  await c.siteDefault(home, operation, () => assert.fail('nothing to choose'));
  assert.deepEqual(calls, [['overview/read', {}],
    ['entries/post', { schema_version: 1, operation_id: operation, kind: 'EXPENSE', amount_centavos: 1000 }], ['overview/read', {}]]);
});

test('a refusal opens the selector at the default establishment and every later request names it', async () => {
  const { c, calls } = panel(server());
  await c.load();
  assert.deepEqual(calls.map(([path, body]) => [path, body.establishment_id]), [['overview/read', undefined], ['establishments/read', undefined], ['overview/read', home]]);
  assert.equal(c.place, 'Empresa A · Centro · CNPJ final 0001-01');
  calls.length = 0;
  await c.siteOpen(uuid(99));
  await c.siteOpen(home);
  assert.deepEqual(calls, []);
  await c.siteOpen(branch);
  await c.post({ kind: 'EXPENSE', amount: '10' }, operation);
  await c.load();
  assert.deepEqual(calls, [['overview/read', { establishment_id: branch }],
    ['entries/post', { schema_version: 1, operation_id: operation, kind: 'EXPENSE', amount_centavos: 1000, establishment_id: branch }],
    ['overview/read', { establishment_id: branch }], ['establishments/read', {}], ['overview/read', { establishment_id: branch }]]);
});

test('a refusal keeps the chosen establishment, and one that is gone falls back on the next refresh', async () => {
  let sites = list(), fail = '';
  const { c, calls } = panel((path, body) => fail && path === 'entries/post' ? refuse(fail) : server(sites)(path, body));
  await c.load();
  await c.siteOpen(branch);
  for (const [code, text] of [['STOCK_CHANGED', 'outro lançamento'], ['ESTABLISHMENT_CLOSED', 'saiu do cadastro'], ['ESTABLISHMENT_PAIR_REFUSED', 'raiz de CNPJ'], ['ESTABLISHMENT_REQUIRED', 'mais de um']]) {
    fail = code;
    await c.post({ kind: 'EXPENSE', amount: '1' }, operation);
    assert.match(c.state.message, new RegExp(text));
    assert.equal(c.state.view, null);
    assert.equal(c.state.site, branch);
    fail = '';
    await c.load();
    assert.equal(c.state.site, branch);
  }
  sites = list({}, place(home, 'Centro', '000101', { default: true }), place(other, 'Outra', '000104'));
  await c.load();
  assert.equal(c.state.site, home);
  // The company closed the others. The panel goes back to the plain requests.
  sites = list({ required: false }, place(home, 'Centro', '000101', { default: true }));
  calls.length = 0;
  const { c: back, calls: plain } = panel((path, body) => path === 'overview/read' && !body.establishment_id && !sites.required ? overview() : server(sites)(path, body));
  await back.load();
  assert.equal(back.state.sites, null);
  assert.deepEqual(plain, [['overview/read', {}]]);
});

test('B-BR-FIS-201 the default is chosen once, by a person of the whole company, with consent', async () => {
  let sites = list({ default_required: true }, place(home, 'Centro', '000101'), place(branch, 'Filial', '000292'), place(gone, 'Antiga', '000373', { active: false }));
  const { c, calls } = panel((path, body) => {
    if (path !== 'establishments/default') return server(sites)(path, body);
    sites = list();
    return { operation_id: body.operation_id, replayed: false };
  });
  await c.load();
  assert.equal(c.state.view, null);
  assert.equal(c.state.sites.undecided, true);
  assert.match(c.state.message, /estabelecimento padrão/);
  calls.length = 0;
  await c.siteDefault(home, operation, () => false);
  await c.siteDefault(gone, operation, () => assert.fail('withdrawn'));
  await c.siteDefault(home, 'x', () => assert.fail('operation'));
  assert.deepEqual(calls, []);
  await c.siteDefault(home, operation, site => site.label.startsWith('Centro'));
  assert.deepEqual(calls, [['establishments/default', { schema_version: 1, operation_id: operation, establishment_id: home }],
    ['establishments/read', {}], ['overview/read', { establishment_id: home }]]);
  assert.equal(c.state.message, 'Estabelecimento padrão definido.');

  const part = panel(server(list({ default_required: true, company: false }, place(home, 'Centro', '000101'))));
  await part.c.load();
  part.calls.length = 0;
  await part.c.siteDefault(home, operation, () => assert.fail('only the whole company'));
  assert.deepEqual(part.calls, []);
});

test('B-BR-FIS-204 the company total reaches only the report and the cash reads', async () => {
  const report = { month: '2026-12', revenue_centavos: '0', cost_centavos: '0', expense_centavos: '0', adjustment_centavos: '0', result_centavos: '0', entries: 0, sales: 0, open_drafts: 0, expense_breakdown: [] };
  const opening = (id, site, opened, closing) => ({ establishment_id: site, entry_id: id, opening_day: '2026-12-01', opening_centavos: opened, closing_centavos: closing });
  const cash = { month: '2026-12', items: [], more: false, next_cursor: '', receivable_centavos: '0', payable_centavos: '0', inflow_centavos: '0', outflow_centavos: '0', net_centavos: '0', unmatched: 0,
    balances: { items: [opening(uuid(40), home, 500, '700'), opening(uuid(41), branch, 100, '-50')], closing_centavos: '650' } };
  const { c, calls } = panel((path, body) => path === 'report/read' ? report : path === 'cash/read' ? cash : server()(path, body));
  await c.load();
  calls.length = 0;
  c.siteRange('BRANCH');
  assert.equal(c.state.range, '');
  await c.report('2026-12');
  c.siteRange('ALL');
  assert.equal(c.state.report, null);
  assert.equal(c.rangeName, 'toda a empresa');
  await c.report('2026-12');
  await c.cashRead('2026-12');
  assert.equal(c.state.cash.balances.closing, 650n);
  await c.openingCash('10', operation, () => assert.fail('no opening for a sum'));
  await c.post({ kind: 'EXPENSE', amount: '10' }, operation);
  assert.deepEqual(calls.map(([path, body]) => [path, body.establishment_id]), [['report/read', home], ['report/read', 'ALL'], ['cash/read', 'ALL'], ['entries/post', home], ['overview/read', home]]);

  const bad = structuredClone(cash);
  bad.balances.closing_centavos = '651';
  assert.throws(() => parseCash(bad, '2026-12'));
  bad.balances = { items: [opening(uuid(40), home, 500, '1'), opening(uuid(41), home, 100, '1')], closing_centavos: '2' };
  assert.throws(() => parseCash(bad, '2026-12'));

  const part = panel(server(list({ company: false })));
  await part.c.load();
  part.c.siteRange('ALL');
  assert.equal(part.c.state.range, '');
});

test('B-BR-FIS-246 an establishment-only role never requests the company journal', async () => {
  const { c, calls } = panel(server(list({ company: false })));
  await c.load();
  assert.ok(c.state.site && c.state.view);
  calls.length = 0;
  await c.journalRead();
  assert.deepEqual(calls, []);
  assert.equal(c.state.journal, null);
});

test('B-BR-FIS-205 a transfer sends the reviewed balance and only a destination that can receive', async () => {
  const { c, calls } = panel(server());
  await c.load();
  assert.deepEqual(c.destinations.map(i => i.id), [branch]);
  calls.length = 0;
  const input = { kind: 'TRANSFER', sku: 'OLEO-01', unit: 'L', quantity: '1,5', destination: branch };
  for (const destination of [undefined, home, other, gone]) await c.post({ ...input, destination }, operation, () => assert.fail('destination'));
  await c.post({ ...input, quantity: '3,001' }, operation, () => assert.fail('more than the stock'));
  assert.match(c.state.message, /Estoque insuficiente/);
  await c.post({ ...input, quantity: '1.500' }, operation, () => assert.fail('a thousandth of what the panel shows'));
  await c.post({ ...input, sku: 'OUTRO' }, operation, () => assert.fail('unseen balance'));
  await c.post({ ...input, amount: '1' }, operation, () => assert.fail('no price in a move'));
  await c.post({ kind: 'EXPENSE', amount: '1', destination: branch }, operation, () => assert.fail('only a transfer has one'));
  assert.deepEqual(calls, []);
  await c.post(input, operation, () => true);
  assert.deepEqual(calls[0], ['entries/post', { schema_version: 1, operation_id: operation, kind: 'TRANSFER', destination_id: branch, sku: 'OLEO-01',
    quantity_milli: 1500, expected_revision: 4, establishment_id: home }]);
  assert.throws(() => entryInput({ ...input, unit: 'KG' }, c.state.view));
});

test('B-BR-FIS-145 a day before a count names both places, because the panel shows only one', async () => {
  const answer = server();
  const { c } = panel((path, body) => {
    if (path === 'entries/post') throw new ApiError('invalid', 'VALIDATION_FAILED', ['occurred_on'], null, { reasons: { occurred_on: 'TOO_EARLY' } });
    return answer(path, body);
  });
  await c.load();
  await c.post({ kind: 'TRANSFER', sku: 'OLEO-01', unit: 'L', quantity: '1', destination: branch, occurred: '2026-12-01' }, operation, () => true);
  assert.match(c.state.message, /data posterior na origem ou no destino, que já inclui.*contagem, estorne, lance o fato e conte de novo/);
});

test('a transfer row keeps its two values and never carries a result', () => {
  const out = side(moved, -1500, -450), back = { ...side(uuid(21), 1500, 450), kind: 'REVERSAL', original_id: moved, transfer_id: uuid(21) };
  const view = parseOverview(overview([back, out]));
  assert.equal(view.entries[1].corrected, true);
  assert.equal(view.entries[0].transfer, uuid(21));
  assert.equal(view.totals.revenue + view.totals.cost + view.totals.expense + view.totals.adjustment, 0);
  assert.equal(parseOverview(overview([side(uuid(22), 1500, 0)])).open.length, 1);
  for (const broken of [{ transfer_id: undefined }, { transfer_id: 'x' }, { revenue_centavos: 1 }, { cost_centavos: 450 }, { value_delta_centavos: 450 },
    { quantity_delta_milli: 0 }, { kind: 'SALE' }, { kind: 'PURCHASE', quantity_delta_milli: 1, value_delta_centavos: 1 }]) {
    const row = { ...out, ...broken };
    if (broken.transfer_id === undefined && 'transfer_id' in broken) delete row.transfer_id;
    assert.throws(() => parseOverview(overview([row])), JSON.stringify(broken));
  }
  // A reversal of a transfer must say so, and a plain one cannot claim it.
  const { transfer_id, ...unnamed } = back;
  assert.throws(() => parseOverview(overview([unnamed, out])));
  assert.throws(() => parseOverview(overview([unnamed])));
});

test('B-BR-FIS-208 a signed client is granted only listed establishments', async () => {
  const sites = parseSites(list());
  assert.deepEqual(grantSites(null, [branch]), {});
  assert.deepEqual(grantSites(sites, [branch, home]), { establishment_ids: [branch, home] });
  for (const bad of [[], [branch, branch], [uuid(99)], Array.from({ length: 21 }, (_, i) => uuid(200 + i))]) assert.throws(() => grantSites(sites, bad));
  const client = { client_id: uuid(50), fingerprint: 'a'.repeat(64), scopes: ['ledger.read'], created_at: '2026-12-20T12:00:00Z', expires_at: '2026-12-30T12:00:00Z' };
  const page = row => parseClients({ enabled: false, plan: '', term_start: 0, term_end: 0, limit: 0, used: 0, clients: [row] });
  assert.deepEqual(page(client).clients[0].sites, []);
  assert.deepEqual(page({ ...client, establishment_ids: [branch] }).clients[0].sites, [branch]);
  for (const establishment_ids of [[], null, 'x', [branch, branch], ['x']]) assert.throws(() => page({ ...client, establishment_ids }));
});

test('B-BR-FIS-204 a shared trade name and CNPJ ending never merge cash labels across roots', () => {
  const pair = id => parseSites(list({}, place(home, 'Centro', '000101'), place(id, 'Centro', '000101', { legal_group: 2 }))).items;
  for (const [id, full] of [[other, false], ['a' + home.slice(1), true]]) {
    const sites = pair(id);
    assert.notEqual(sites[0].label, sites[1].label);
    for (const site of sites) {
      assert.ok(site.label.includes(full ? site.id : site.id.slice(-8)));
      assert.ok(site.label.endsWith('Centro · CNPJ final 0001-01'));
    }
  }
});

test('refuses a list that is malformed, ambiguous or shows more than a suffix', () => {
  const sites = parseSites(list());
  assert.equal(pick(sites, branch), branch);
  assert.equal(pick(sites, uuid(99)), home);
  assert.equal(pick(parseSites(list({}, place(gone, 'Antiga', '000373', { default: true, active: false }), place(branch, 'Filial', '000292'))), ''), branch);
  assert.deepEqual(destinations(sites, other), []);
  assert.deepEqual(destinations(sites, gone).map(i => i.id), [home, branch]);
  const bad = extra => assert.throws(() => parseSites(list({}, place(home, 'Centro', '000101', extra))), JSON.stringify(extra));
  for (const extra of [{ cnpj_suffix: '12345678000101' }, { cnpj_suffix: '0001' }, { cnpj: '1' }, { role: 'X' }, { legal_group: 0 }, { active: 1 }, { establishment_id: 'ALL' }, { name: 'x'.repeat(121) }]) bad(extra);
  assert.throws(() => parseSites(list({}, place(home, 'A', '000101'), place(home, 'B', '000292'))));
  assert.throws(() => parseSites(list({}, place(home, 'A', '000101', { default: true }), place(branch, 'B', '000292', { default: true }))));
  assert.throws(() => parseSites(list({ default_required: true })));
  assert.throws(() => parseSites({ ...list(), extra: 1 }));
});

test('changing the company while the list is on its way shows nothing of the first one', async () => {
  let release;
  const { c, calls } = panel((path, body) => path === 'establishments/read' ? new Promise(resolve => { release = () => resolve(list()); }) : server()(path, body));
  const loading = c.load();
  await new Promise(resolve => setImmediate(resolve));
  c.clear();
  release();
  await loading;
  assert.equal(c.state.sites, null);
  assert.equal(c.state.view, null);
  assert.equal(calls.length, 2);
});
