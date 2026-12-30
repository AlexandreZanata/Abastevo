import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid } from './support.mjs';

const { load, cleanup } = compile();
process.on('exit', cleanup);
const { Fiscal, entryInput, otherModel, parseOverview } = await load('fiscal');
const { correctionInput, correctable } = await load('fiscalcorrection');
const { cashCommand, parseCash, parseHistory, position } = await load('fiscalcash');
const { parseTerms } = await load('fiscalschedule');
const { StockTrace } = await load('fiscalstock');
const { ApiError } = await load('api');
const access = 'fiscal.ledger.manage', org = uuid(1), base = '/v1/orgs/' + org + '/fiscal/';
const who = { accountId: uuid(2), organization: { id: org, name: 'Empresa A', membershipId: uuid(3) }, permissions: [access] };
const effects = { revenue_centavos: 0, cost_centavos: 0, expense_centavos: 0, adjustment_centavos: 0 };
const buy = { ...effects, operation_id: uuid(10), kind: 'PURCHASE', sku: 'FIX-1', unit: 'UN', recorded_at: '2026-12-20T15:00:00Z', original_id: '',
  quantity_delta_milli: 100000, value_delta_centavos: 10000 };
const sale = { ...buy, operation_id: uuid(11), kind: 'SALE', recorded_at: '2026-12-21T15:00:00Z', quantity_delta_milli: -40000,
  value_delta_centavos: -4000, cost_centavos: 4000, revenue_centavos: 9000 };
const fix = { ...buy, operation_id: uuid(12), kind: 'CORRECTION', recorded_at: '2026-12-22T15:00:00Z', corrects_id: buy.operation_id,
  quantity_delta_milli: 0, value_delta_centavos: -5400, adjustment_centavos: 3600 };
const corrected = { ...buy, acquired_quantity_milli: 100000, acquired_value_centavos: 1000 };
const undo = { ...fix, operation_id: uuid(13), kind: 'REVERSAL', original_id: fix.operation_id, recorded_at: '2026-12-23T15:00:00Z',
  value_delta_centavos: 5400, adjustment_centavos: -3600 };
const billing = { state: 'DISABLED', can_write: true, sales: false, plan: '', portal_url: '' };
const item = { sku: 'FIX-1', unit: 'UN', quantity_milli: 60000, value_centavos: 600, revision: 3 };
const view = { items: [item], entries: [fix, sale, corrected], drafts: [], billing, more: false, next_cursor: '' };

test('overview keeps the purchase, its correction and the state in force', () => {
  const v = parseOverview(view);
  assert.equal(v.entries[0].corrects, buy.operation_id);
  assert.deepEqual(v.entries[2].acquired, {quantity: 100000, value: 1000});
  assert.equal(v.totals.adjustment, 3600);
  // The purchase cannot be reversed around an active correction, but can be corrected again.
  assert.deepEqual(v.open.map(e => e.id), [fix.operation_id, sale.operation_id]);
  assert.equal(correctable(v.entries[2]), true);
  const undone = parseOverview({...view, items: [{...item, value_centavos: 6000, revision: 4}],
    entries: [undo, {...fix, corrected: true}, sale, {...corrected, acquired_value_centavos: 10000}]});
  assert.deepEqual(undone.open.map(e => e.kind), ['SALE', 'PURCHASE']);
  assert.equal(correctable(parseOverview({...view, entries: [{...buy, acquired_quantity_milli: 0, acquired_value_centavos: 0}]}).entries[0]), false);
});

test('inconsistent corrections never reach the screen', () => {
  for (const change of [
    {entries: [{...fix, corrects_id: undefined}]}, {entries: [{...fix, corrects_id: 'x'}]}, {entries: [{...fix, original_id: uuid(20)}]},
    {entries: [{...fix, corrects_id: fix.operation_id}]}, {entries: [{...fix, cost_centavos: 1}]}, {entries: [{...fix, revenue_centavos: 1}]},
    {entries: [{...fix, value_delta_centavos: 3600}]}, {entries: [{...sale, corrects_id: buy.operation_id}]},
    {entries: [{...sale, acquired_quantity_milli: 1, acquired_value_centavos: 1}]}, {entries: [{...buy, acquired_quantity_milli: 1}]},
    {entries: [{...buy, acquired_quantity_milli: 0, acquired_value_centavos: 1}]}, {entries: [{...buy, acquired_quantity_milli: -1, acquired_value_centavos: 1}]},
    {entries: [fix, buy]}, {entries: [fix, {...sale, operation_id: buy.operation_id}]}, {entries: [{...undo, corrects_id: undefined}]},
  ]) assert.throws(() => parseOverview({...view, ...change}), JSON.stringify(change));
});

const reviewed = {expected_acquired_quantity_milli: 100000, expected_acquired_value_centavos: 1000};
test('correction input sends exact signed differences', () => {
  const v = parseOverview(view), source = v.entries[2], stock = v.items[0];
  const fields = (quantity, amount) => correctionInput(source, stock, {id: source.id, quantity, amount});
  assert.deepEqual(fields('100,000', '12,34'), {kind: 'CORRECTION', corrects_id: buy.operation_id, quantity_delta_milli: 0, value_delta_centavos: 234, expected_revision: 3, ...reviewed});
  assert.deepEqual(fields('80', '10'), {kind: 'CORRECTION', corrects_id: buy.operation_id, quantity_delta_milli: -20000, value_delta_centavos: 0, expected_revision: 3, ...reviewed});
  for (const [q, a] of [['100', '10,00'], ['0', '1'], ['1', '0'], ['-1', '1'], ['', ''], ['1.000,5', '1'], ['100', '1,234'], ['1.500', '10'], ['80.000', '10']]) {
    assert.throws(() => fields(q, a), error => error.kind === 'invalid', q + ' ' + a);
  }
  assert.throws(() => fields('39,999', '10'), error => error.code === 'STOCK_INSUFFICIENT');
  assert.throws(() => fields('0', '0'), error => error.code === 'STOCK_INSUFFICIENT');
});

function fixture(answer, overview = view) {
  const calls = [];
  const c = new Fiscal({ async privatePost(path, body) {
    calls.push({path, body});
    return path.endsWith('/overview/read') ? overview : answer(path, body);
  } }, () => {}, () => {}, () => {});
  c.select(who);
  return {c, calls};
}

const customer = {...buy, operation_id: uuid(500), corrects_id: sale.operation_id, kind: 'CUSTOMER_RETURN',
  quantity_delta_milli: 20000, value_delta_centavos: 2000, revenue_centavos: -4500, cost_centavos: -2000};
const supplier = {...buy, operation_id: uuid(501), corrects_id: buy.operation_id, kind: 'SUPPLIER_RETURN',
  quantity_delta_milli: -10000, value_delta_centavos: -600, adjustment_centavos: -500};
const remaining = (source, qty, cents) => ({...source, returned: true, acquired_quantity_milli: qty, acquired_value_centavos: cents});

test('B-BR-FIS-275 to 277 returned quantities freeze the source, preserve signs and never become draft or reversal choices', () => {
  const first = remaining(sale, 20000, 4500), second = remaining(buy, 90000, 900);
  const v = parseOverview({...view, entries:[supplier, customer, {...fix,returned:true}, first, second]});
  assert.deepEqual(v.sales, []);
  assert.deepEqual(v.open, []);
  assert.equal(correctable(v.entries[4]), false);
  assert.deepEqual(v.entries[3].acquired, {quantity:20000, value:4500});
  assert.deepEqual(v.totals, {stock:600, revenue:4500, service:0, cost:2000, expense:0, adjustment:3100});
  assert.equal(parseOverview({...view, entries:[remaining(sale,0,0)]}).entries[0].returned, true);
  assert.equal(parseOverview({...view, entries:[remaining(buy,1,0)]}).entries[0].acquired.value, 0);
  assert.deepEqual(parseOverview({...view, entries:[{...fix,returned:true}]}).open, []);
  const tiny = {...customer, value_delta_centavos:0, cost_centavos:0, revenue_centavos:0};
  assert.equal(parseOverview({...view, entries:[tiny]}).totals.cost, 0);
  for (const entries of [[customer,sale],[supplier,buy],[{...first,corrected:true}],[{...sale,returned:true}],
    [{...first,acquired_value_centavos:undefined}],[remaining(sale,0,1)],[remaining(sale,40000,1)],[remaining(sale,1,9001)],
    [{...customer,corrects_id:undefined}],[{...customer,corrected:true}],[{...supplier,corrects_id:undefined}],
    [{...customer,revenue_centavos:1}],[{...customer,cost_centavos:-3}],[{...supplier,adjustment_centavos:-601}],
    [{...supplier,quantity_delta_milli:1}],[{...supplier,expense_centavos:1}],[{...customer,corrects_id:buy.operation_id},second]])
    assert.throws(() => parseOverview({...view, entries}), JSON.stringify(entries));
  assert.throws(() => parseOverview({...view,entries:[first],drafts:[{operation_id:uuid(502),sale_id:sale.operation_id,model:'55',recorded_at:sale.recorded_at}]}));
});

test('returns name the source and reviewed stock, never send inferred money and respect explicit consent and replay', async () => {
  const first = remaining(sale, 20000, 4500), second = remaining(buy, 90000, 900);
  const state = {...view, entries:[first,second]};
  for (const [source,kind] of [[sale,'CUSTOMER_RETURN'],[buy,'SUPPLIER_RETURN']]) {
    let uncertain = true;
    const {c,calls} = fixture((_, body) => {
      if (uncertain) { uncertain = false; throw new ApiError('unavailable'); }
      return {operation_id:body.operation_id,replayed:true};
    },state);
    await c.load();
    const op = uuid(503), input = {id:source.operation_id, quantity:'1,001', occurred:'2026-12-24'};
    for (const quantity of ['','0','1.500','-1','1,0001',kind === 'CUSTOMER_RETURN' ? '20,001' : '60,001']) {
      await c.returnGoods({...input,quantity}, op, () => assert.fail('invalid quantity'));
    }
    await c.returnGoods({...input,occurred:'2026-02-30'}, op, () => assert.fail('invalid day'));
    await c.returnGoods(input, op, () => false);
    await c.correct('REVERSAL',source.operation_id,op);
    await c.correct('RETURN',source.operation_id,op);
    await c.amend({...input,amount:'5'},op,() => assert.fail('frozen purchase'));
    await c.draft(source.operation_id,'55',op);
    assert.equal(calls.length,1);
    await c.returnGoods(input, op, fields => fields.quantity_milli === 1001);
    assert.deepEqual(calls[1], {path:base+'entries/post',body:{schema_version:1,operation_id:op,kind,
      corrects_id:source.operation_id,quantity_milli:1001,expected_revision:3,occurred_on:'2026-12-24'}});
    assert.equal(c.retryable,true);
    await c.retry();
    assert.deepEqual(calls[2],calls[1]);
    assert.equal(calls[3].path,base+'overview/read');
  }
});

test('B-BR-FIS-277 cash allows partial sale credit and a refund only in the opposite direction', () => {
  const row = {entry_id:sale.operation_id,kind:'SALE',sku:sale.sku,recorded_at:sale.recorded_at,face_centavos:9000, returned:true,
    due_centavos:4500,paid_centavos:6000,balance_centavos:1500,direction:'OUT',state:'OVERPAID',revision:3,unmatched:1};
  assert.equal(position(row).balance,1500);
  for (const patch of [{direction:'IN'},{returned:undefined},{returned:false},{kind:'PURCHASE'},{kind:'SERVICE',sku:''},{due_centavos:9001,paid_centavos:0,balance_centavos:9001,direction:'IN',state:'OPEN'}])
    assert.throws(() => position({...row,...patch}));
});

test('a correction is sent once after an explicit confirmation', async () => {
  const {c, calls} = fixture((_, body) => ({operation_id: body.operation_id, replayed: false}));
  await c.load();
  const input = {id: buy.operation_id, quantity: '100', amount: '20,00'};
  await c.amend(input, uuid(30), () => false);
  await c.amend({...input, id: sale.operation_id}, uuid(30), () => true);
  await c.amend({...input, amount: '10,00'}, uuid(30), () => true);
  assert.match(c.state.message, /Confira a quantidade/);
  await c.amend({...input, quantity: '1.500'}, uuid(30), () => true);
  assert.match(c.state.message, /omita os pontos de milhar/);
  await c.amend({...input, quantity: '1'}, uuid(30), () => true);
  assert.match(c.state.message, /Estoque insuficiente/);
  assert.equal(calls.length, 1);
  let proof;
  await c.amend(input, uuid(30), fields => { proof = fields; return true; });
  assert.equal(proof.value_delta_centavos, 1000);
  assert.deepEqual(calls[1], {path: base + 'entries/post', body: {schema_version: 1, operation_id: uuid(30), kind: 'CORRECTION',
    corrects_id: buy.operation_id, quantity_delta_milli: 0, value_delta_centavos: 1000, expected_revision: 3, ...reviewed}});
  assert.equal(calls[2].path, base + 'overview/read');
});

// B-BR-FIS-130. The item comes from a fresh lookup, the purchase from an older page.
test('a correction carries the purchase state it was reviewed against', async () => {
  let post;
  const c = new Fiscal({ async privatePost(path, body) {
    if (path.endsWith('/overview/read')) return {...view, items: [], entries: [buy]};
    if (path.endsWith('/stock/read')) return {...item, quantity_milli: 100000, value_centavos: 9000, revision: 2};
    post = body;
    throw new ApiError('conflict', 'STOCK_CHANGED');
  } }, () => {}, () => {}, () => {});
  c.select(who);
  await c.load();
  await c.stockFind('FIX-1');
  await c.amend({id: buy.operation_id, quantity: '100', amount: '80,00'}, uuid(31), () => true);
  assert.deepEqual(post, {schema_version: 1, operation_id: uuid(31), kind: 'CORRECTION', corrects_id: buy.operation_id, quantity_delta_milli: 0,
    value_delta_centavos: -2000, expected_revision: 2, expected_acquired_quantity_milli: 100000, expected_acquired_value_centavos: 10000});
  assert.match(c.state.message, /outro lançamento.*contagem.*corrija só o valor/);
});

// B-BR-FIS-135. Undone rows in an earlier unit are only history.
test('a balance lookup ignores undone movements in an earlier unit', async () => {
  const wrong = {...buy, unit: 'KG', corrected: true}, undone = {...wrong, corrected: undefined, operation_id: uuid(62), kind: 'REVERSAL',
    original_id: buy.operation_id, recorded_at: '2026-12-21T15:00:00Z', quantity_delta_milli: -100000, value_delta_centavos: -10000};
  const again = {...buy, operation_id: uuid(63), recorded_at: '2026-12-22T15:00:00Z'};
  const un = {...item, quantity_milli: 100000, value_centavos: 10000, revision: 3};
  const find = async (items, entries, found) => {
    const {c, calls} = fixture((path, body) => {
      if (!path.endsWith('/stock/read')) return {operation_id: body.operation_id, replayed: false};
      if (!found) throw new ApiError('denied', 'NOT_FOUND');
      return found;
    }, {...view, items, entries});
    await c.load();
    await c.stockFind('FIX-1');
    return {c, calls};
  };
  for (const items of [[], [un]]) for (const entries of [[again, undone, wrong], [undone], [wrong]]) {
    const {c, calls} = await find(items, entries, un);
    assert.equal(c.state.lookup?.item.unit, 'UN');
    if (entries.length < 3) continue;
    await c.amend({id: again.operation_id, quantity: '100', amount: '80,00'}, uuid(32), () => true);
    assert.equal(calls.find(call => call.path.endsWith('entries/post')).body.value_delta_centavos, -2000);
  }
  // A live row in another unit, or any row of an unknown item, is still a conflict.
  for (const [entries, found] of [[[buy], {...un, unit: 'KG'}], [[undone], null], [[wrong], null], [[again], null]]) {
    const {c} = await find([], entries, found);
    assert.equal(c.state.lookup, null);
    assert.match(c.state.message, /Atualize os dados e confira o saldo/);
  }
});

test('a draft changes model by naming the one it replaces', async () => {
  const draft = {operation_id: uuid(50), sale_id: sale.operation_id, model: '55', recorded_at: '2026-12-22T16:00:00Z'};
  const calls = [];
  const c = new Fiscal({ async privatePost(path, body) {
    calls.push({path, body});
    return path.endsWith('/overview/read') ? {...view, drafts: [draft]} : {operation_id: body.operation_id, replayed: false};
  } }, () => {}, () => {}, () => {});
  c.select(who);
  await c.load();
  await c.replaceDraft(uuid(51), uuid(52));
  await c.replaceDraft(draft.operation_id, 'x');
  assert.equal(calls.length, 1);
  await c.replaceDraft(draft.operation_id, uuid(52));
  assert.deepEqual(calls[1], {path: base + 'drafts/create', body: {schema_version: 1, operation_id: uuid(52), sale_id: sale.operation_id,
    model: '65', replaces_id: draft.operation_id}});
  assert.deepEqual(['55', '65', 'NFSE'].map(otherModel), ['65', '55', null]);
});

const account = {entry_id: buy.operation_id, kind: 'PURCHASE', sku: 'FIX-1', recorded_at: buy.recorded_at, face_centavos: 10000, due_centavos: 1000,
  paid_centavos: 10000, balance_centavos: 9000, direction: 'IN', state: 'OVERPAID', revision: 3, unmatched: 1};
test('a corrected purchase can owe more or less than its original value', () => {
  const history = change => parseHistory({item: {...account, ...change}, events: [], more: false, next_cursor: ''}, buy.operation_id);
  assert.equal(history({}).item.balance, 9000);
  history({due_centavos: 15000, balance_centavos: 5000, direction: 'OUT', state: 'PARTIAL'});
  history({due_centavos: 12000, paid_centavos: 12000, balance_centavos: 0, direction: 'OUT', state: 'SETTLED'});
  for (const bad of [{state: 'PARTIAL'}, {balance_centavos: 1}, {direction: 'OUT'}, {due_centavos: -1},
    {kind: 'SALE', direction: 'OUT'}, {kind: 'EXPENSE', sku: ''}]) assert.throws(() => history(bad));
  const terms = {item: {...account, due_centavos: 1500, paid_centavos: 0, balance_centavos: 1500, direction: 'OUT', state: 'OPEN', unmatched: 0, revision: 2},
    today: '2026-12-22', schedule_revision: 1, installments: [{number: 1, due_date: '2027-01-05', amount_centavos: 1500, paid_centavos: 0, balance_centavos: 1500, state: 'UPCOMING'}]};
  assert.equal(parseTerms(terms, position(terms.item)).lines.length, 1);
  assert.throws(() => parseTerms({...terms, installments: [{...terms.installments[0], amount_centavos: 10000, balance_centavos: 10000}]}, position(terms.item)));
});

test('stock card walks back through a correction', async () => {
  const v = parseOverview(view), row = (e, revision, q, value) => {
    const {sku, unit, corrected: _c, acquired_quantity_milli: _q, acquired_value_centavos: _v, ...rest} = e;
    return {...rest, revision, reporting_day: e.recorded_at.slice(0, 10), quantity_after_milli: q, value_after_centavos: value};
  };
  const page = {sku: 'FIX-1', unit: 'UN', revision: 3, opening_quantity_milli: 0, opening_value_centavos: 0, closing_quantity_milli: 60000,
    closing_value_centavos: 600, movements: [row(fix, 3, 60000, 600), row(sale, 2, 60000, 6000), row(buy, 1, 100000, 10000)], more: false, next_cursor: ''};
  const decode = raw => parseOverview({...view, items: [], entries: [raw]}).entries[0];
  const read = body => new StockTrace(v, v.items[0]).read({privatePost: async () => body}, base, new AbortController().signal, 0, decode);
  assert.equal((await read(page)).movements[0].corrects, buy.operation_id);
  const other = structuredClone(page);
  other.movements[0].corrects_id = uuid(40);
  await assert.rejects(read(other));
  const missing = structuredClone(page);
  delete missing.movements[0].corrects_id;
  await assert.rejects(read(missing), error => error instanceof ApiError || error instanceof Error);
});

test('an item starts again in another unit only from zero', async () => {
  const wrong = {...buy, corrected: true}, undone = {...buy, operation_id: uuid(60), kind: 'REVERSAL', original_id: buy.operation_id,
    recorded_at: '2026-12-21T15:00:00Z', quantity_delta_milli: -100000, value_delta_centavos: -10000};
  const again = {...buy, operation_id: uuid(61), unit: 'KG', recorded_at: '2026-12-22T15:00:00Z'};
  const kg = {sku: 'FIX-1', unit: 'KG', quantity_milli: 100000, value_centavos: 10000, revision: 3};
  const v = parseOverview({...view, items: [kg], entries: [again, undone, wrong]});
  assert.equal(v.items[0].unit, 'KG');
  assert.throws(() => parseOverview({...view, items: [kg], entries: [again, buy]}));
  const empty = parseOverview({...view, items: [{...kg, unit: 'UN', quantity_milli: 0, value_centavos: 0, revision: 2}], entries: [undone, wrong]});
  const input = {kind: 'PURCHASE', sku: 'FIX-1', unit: 'KG', quantity: '100', amount: '100,00'};
  assert.equal(entryInput(input, empty).unit, 'KG');
  assert.throws(() => entryInput({...input, unit: 'UN'}, v));
  const row = (e, revision, q, value, unit) => {
    const {sku, unit: _u, corrected: _c, ...rest} = e;
    return {...rest, revision, reporting_day: e.recorded_at.slice(0, 10), quantity_after_milli: q, value_after_centavos: value, ...(unit && {unit})};
  };
  const page = {sku: 'FIX-1', unit: 'KG', revision: 3, opening_quantity_milli: 0, opening_value_centavos: 0, closing_quantity_milli: 100000,
    closing_value_centavos: 10000, movements: [row(again, 3, 100000, 10000), row(undone, 2, 0, 0, 'UN'), row(buy, 1, 100000, 10000, 'UN')], more: false, next_cursor: ''};
  const decode = raw => parseOverview({...view, items: [], entries: [raw]}).entries[0];
  const read = body => new StockTrace(v, v.items[0]).read({privatePost: async () => body}, base, new AbortController().signal, 0, decode);
  assert.deepEqual((await read(page)).movements.map(m => m.unit), ['KG', 'UN', 'UN']);
  for (const units of [['UN', 'UN', 'UN'], ['', '', 'UN'], ['', 'KG', 'UN'], ['', 'UN', '']]) {
    const bad = structuredClone(page);
    units.forEach((unit, i) => { delete bad.movements[i].unit; if (unit) bad.movements[i].unit = unit; });
    await assert.rejects(read(bad), JSON.stringify(units));
  }
});

test('one bank transaction is divided with its declared total', () => {
  const item = {...account, due_centavos: 10000, paid_centavos: 4000, balance_centavos: 6000, direction: 'OUT', state: 'PARTIAL', revision: 2};
  const part = {operation_id: uuid(70), kind: 'SETTLE', original_id: '', amount_centavos: 4000, transaction_centavos: 9000, direction: 'OUT', method: 'PIX',
    recorded_at: '2026-12-22T15:00:00Z', matched: false, reversed: false};
  const history = event => parseHistory({item, events: [{...part, ...event}], more: false, next_cursor: ''}, buy.operation_id);
  const h = history({}), reference = 'TESTE-0001';
  assert.equal(h.events[0].whole, 9000);
  for (const bad of [{transaction_centavos: 4000}, {transaction_centavos: 3999}, {transaction_centavos: null}, {transaction_centavos: 1_000_000_000_001},
    {kind: 'MATCH', original_id: uuid(71)}]) assert.throws(() => history(bad));
  const settle = (amount, whole) => cashCommand({kind: 'SETTLE', amount, whole, method: 'PIX', reference}, h);
  assert.deepEqual(settle('50', '90,00'), {entry_id: buy.operation_id, revision: 2, kind: 'SETTLE', amount_centavos: 5000, method: 'PIX', reference, transaction_centavos: 9000});
  for (const whole of ['', undefined, '50,00']) assert.equal('transaction_centavos' in settle('50', whole), false);
  assert.throws(() => settle('50', '49,99'));
  const match = amount => cashCommand({kind: 'MATCH', original: part.operation_id, amount, direction: 'OUT', reference}, h);
  assert.equal(match('90,00').amount_centavos, 9000);
  assert.throws(() => match('40,00'));
});

test('openings never count as a result and come before every live movement', () => {
  const stock = {...buy, kind: 'OPENING'};
  const owed = {...effects, operation_id: uuid(80), kind: 'OPENING_PAYABLE', sku: '', unit: '', original_id: '', recorded_at: '2026-12-21T15:00:00Z',
    quantity_delta_milli: 0, value_delta_centavos: 0, opening_centavos: 700};
  const undone = {...owed, operation_id: uuid(81), kind: 'REVERSAL', original_id: owed.operation_id, opening_centavos: -700};
  const full = {...item, quantity_milli: 100000, value_centavos: 10000, revision: 1};
  const open = entries => parseOverview({...view, items: [full], entries});
  const v = open([undone, owed, stock]);
  assert.deepEqual([v.totals.revenue, v.totals.expense, v.totals.adjustment, v.sales.length], [0, 0, 0, 0]);
  assert.deepEqual(v.open.map(e => e.kind), ['OPENING']);
  for (const bad of [{...owed, opening_centavos: 0}, {...owed, opening_centavos: -1}, {...owed, expense_centavos: 700}, {...stock, opening_centavos: 1},
    {...stock, adjustment_centavos: 1}, {...owed, sku: 'FIX-1', unit: 'UN'}, {...owed, kind: 'OPENING_CASH'}]) assert.throws(() => open([bad]), JSON.stringify(bad));
  assert.throws(() => open([{...undone, opening_centavos: -701}, owed]));
  assert.deepEqual(entryInput({kind: 'OPENING_RECEIVABLE', amount: '12,50'}, v), {kind: 'OPENING_RECEIVABLE', amount_centavos: 1250});
  const goods = {kind: 'OPENING', sku: 'FIX-1', unit: 'UN', quantity: '2', amount: '10'};
  assert.throws(() => entryInput(goods, v));
  assert.throws(() => entryInput({...goods, sku: 'NEW-1', amount: ''}, v));
  assert.deepEqual(entryInput({...goods, sku: 'NEW-1'}, v), {kind: 'OPENING', sku: 'NEW-1', unit: 'UN', quantity_milli: 2000, amount_centavos: 1000});
  const empty = parseOverview({...view, items: [{...item, quantity_milli: 0, value_centavos: 0}], entries: []});
  assert.equal(entryInput({...goods, unit: 'KG'}, empty).unit, 'KG');
});

test('the cash balance needs an opening and finance access', async () => {
  const zero = {receivable_centavos: '0', payable_centavos: '0', inflow_centavos: '0', outflow_centavos: '500', net_centavos: '-500', unmatched: 1};
  const month = {...zero, month: '2026-12', items: [], more: false, next_cursor: ''};
  const balance = {entry_id: uuid(82), opening_day: '2026-12-10', opening_centavos: 20000, closing_centavos: '-19500'};
  assert.equal(parseCash(month, '2026-12').balance, null);
  assert.deepEqual(parseCash({...month, balance}, '2026-12').balance, {id: uuid(82), day: '2026-12-10', opening: 20000, closing: -19500n});
  for (const bad of [null, {}, {...balance, opening_day: '2027-01-01'}, {...balance, opening_centavos: 0}, {...balance, closing_centavos: 1}, {...balance, extra: 1}])
    assert.throws(() => parseCash({...month, balance: bad}, '2026-12'));
});

test('a declared day is optional, strict and shown beside the record', () => {
  const old = {...buy, occurred_on: '2026-11-30'}, full = {...item, quantity_milli: 100000, value_centavos: 10000, revision: 1};
  const open = entry => parseOverview({...view, items: [full], entries: [entry]});
  const v = open(old);
  assert.equal(v.entries[0].occurred, '2026-11-30');
  assert.equal(open(buy).entries[0].occurred, undefined);
  for (const bad of [null, '', '2026-02-30', '1999-12-31', 20261130]) assert.throws(() => open({...buy, occurred_on: bad}));
  const rent = {kind: 'EXPENSE', amount: '10'};
  assert.deepEqual(entryInput({...rent, occurred: '2026-11-30'}, v), {kind: 'EXPENSE', amount_centavos: 1000, occurred_on: '2026-11-30'});
  assert.equal(entryInput({kind: 'SALE', sku: 'FIX-1', unit: 'UN', quantity: '1', amount: '1', occurred: '2026-11-30'}, v).occurred_on, '2026-11-30');
  assert.equal('occurred_on' in entryInput({...rent, occurred: ''}, v), false);
  assert.throws(() => entryInput({...rent, occurred: '30/11/2026'}, v));
  const h = parseHistory({item: {...account, due_centavos: 15000, balance_centavos: 5000, direction: 'OUT', state: 'PARTIAL', occurred_on: '2026-11-30'}, events: [], more: false, next_cursor: ''}, buy.operation_id);
  assert.equal(h.item.occurred, '2026-11-30');
  assert.equal(cashCommand({kind: 'SETTLE', amount: '1', method: 'PIX', reference: 'TESTE-0001', occurred: '2026-12-01'}, h).occurred_on, '2026-12-01');
});

test('a refused day keeps the reason of the server', async () => {
  let reason = 'AFTER_TODAY';
  const f = new Fiscal({ privatePost: async path => {
    if (path.endsWith('overview/read')) return { ...view, entries: [sale, buy], items: [{ ...item, value_centavos: 6000, revision: 2 }] };
    throw new ApiError('invalid', 'VALIDATION_FAILED', ['occurred_on'], null, {reasons: {occurred_on: reason}});
  } }, () => {}, () => {}, () => {});
  f.select(who);
  await f.load();
  await f.post({kind: 'EXPENSE', amount: '10', occurred: '2026-12-22'}, uuid(90));
  assert.match(f.state.message, /ainda não chegou esse dia/);
  reason = 'TOO_EARLY';
  await f.load();
  await f.post({kind: 'COUNT', sku: 'FIX-1', unit: 'UN', quantity: '1', occurred: '2026-12-01'}, uuid(92));
  assert.match(f.state.message, /contagem.*último lançamento do produto/);
  // B-BR-FIS-145. A later count already holds an earlier purchase, sale or use.
  for (const kind of ['PURCHASE', 'SALE', 'WITHDRAWAL']) {
    await f.load();
    await f.post({kind, sku: 'FIX-1', unit: 'UN', quantity: '1', occurred: '2026-12-01', ...(kind !== 'WITHDRAWAL' && {amount: '1'})}, uuid(93));
    assert.match(f.state.message, /já inclui.*contagem, estorne, lance o fato e conte de novo/);
    // Nothing comes before an opening, so a count in its place would be a gain.
    assert.match(f.state.message, /saldo inicial, estorne e registre outro com a data e a quantidade de antes do fato/);
    assert.doesNotMatch(f.state.message, /destino/);
  }
  await f.load();
  await f.post({kind: 'EXPENSE', amount: '10', occurred: '2026-12-01'}, uuid(94));
  assert.equal(f.state.message, 'A data não pode ser anterior ao registro de origem.');
});

test('each specific refusal has its own explanation', async () => {
  const seen = new Set();
  for (const [code, kind, text] of [['STOCK_INSUFFICIENT', 'conflict', /insuficiente/], ['STOCK_CHANGED', 'conflict', /outro lançamento/],
    ['STOCK_PRODUCT_MISMATCH', 'invalid', /outra unidade/], ['OPENING_UNAVAILABLE', 'conflict', /saldo inicial/],
    ['DRAFT_RESERVED', 'conflict', /em uso por um documento/], ['BANK_REFERENCE_IN_USE', 'conflict', /referência/], ['CONFLICT', 'conflict', /revisão/]]) {
    const c = new Fiscal({ privatePost: async path => {
      if (path.endsWith('overview/read')) return view;
      throw new ApiError(kind, code);
    } }, () => {}, () => {}, () => {});
    c.select(who);
    await c.load();
    await c.post({kind: 'EXPENSE', amount: '10'}, uuid(91));
    assert.match(c.state.message, text);
    seen.add(c.state.message);
  }
  assert.equal(seen.size, 7);
});
