import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { HeldCosts, parseHeldCost } = await load('heldcosts');
const org = uuid(1), held = uuid(6), digest = 'sha256:' + 'a'.repeat(64), mode = { data_mode: 'SYNTHETIC' }, base = '/v1/orgs/' + org + '/sync/reviews/';
const authority = { accountId: uuid(9), organization: { id: org, name: 'Transportes Exemplo', membershipId: uuid(2), state: 'ACTIVE' }, permissions: ['fuel.fueling.review', 'exp.expense.review'] };
const fuel = { review_item_id: held, operation_id: uuid(61), operation_type: 'fueling.submit', payload_digest: digest, code: 'ACCESS_ENDED_BEFORE_RECEIPT', state: 'OPEN', revision: 1,
  occurred_at: '2026-11-14T08:00:00Z', entry_zone: 'America/Sao_Paulo', received_at: '2026-11-14T12:00:00Z', expires_at: '2026-12-14T12:00:00Z', asset_id: uuid(7), asset_label: 'Caminhão 12 · FROTA-12',
  author: { employee_id: uuid(8), display_name: 'Bruno Sintético' }, responsible: { employee_id: uuid(8), display_name: 'Bruno Sintético' }, own_item: false, blocked_reason: null,
  cost: { entity_id: uuid(64), product: 'DIESEL_S10', unit: 'L', quantity_milli: '48000', paid_centavos: '29520', company_centavos: null, fill: 'FULL', payment_method: 'CASH', payer: 'EMPLOYEE', category: null,
    place_name: 'Posto Sintético', missing_reading_reason: null, expected_revision: null, reason: null, reading: { kind: 'ODOMETER', value: '184330000' } },
  trip: { trip_id: uuid(65), linkable: true }, resolution: null };
const toll = { ...fuel, operation_type: 'expense.submit', responsible: null, trip: null,
  cost: { ...fuel.cost, product: null, unit: null, quantity_milli: null, paid_centavos: '1250', company_centavos: '1250', fill: null, payment_method: null, category: 'TOLL', place_name: null, reading: null } };
const page = (items, next_cursor = '') => ({ ...mode, items, next_cursor });
const answer = (body, outcome) => ({ ...mode, replayed: false, resolution: { schema_version: 1, operation_id: fuel.operation_id, payload_digest: digest, review_item_id: held, resolution_id: body.operation_id,
  review_revision: 2, outcome, reason: body.reason, resolved_at: '2026-11-14T13:00:00Z', entity_revision: outcome === 'ACCEPTED' ? 1 : null } });
function fixture(handler, who = authority) {
  const calls = [], lost = [];
  const c = new HeldCosts({ privatePost(path, body, signal) { calls.push([path, body, signal]); return handler(path, body, signal); } }, () => {}, message => lost.push(message));
  c.select(who); return { c, calls, lost };
}
const serve = (row, outcome) => (path, body) => path.endsWith('/list') ? page([row]) : path.endsWith('/read') ? { ...mode, ...row } : answer(body, outcome);

test('the panel reaches only the two held cost queues', async () => {
  const calls = [];
  const api = new CompanyApi(async path => {
    if (path.endsWith('/session/read')) return json({}, 401);
    if (path.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (path.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(path); return json({});
  });
  await api.signIn('synthetic');
  for (const kind of ['fuelings', 'expenses']) for (const tail of ['/list', '/' + held + '/read', '/' + held + '/resolve']) await api.privatePost(base + kind + tail, {});
  for (const tail of ['fuelings', 'fuelings/' + held, 'expenses/' + held + '/accept', 'stock/list']) await assert.rejects(api.privatePost(base + tail, {}), { kind: 'denied' });
  assert.equal(calls.length, 6);
});

test('a held fueling shows what the driver signed and is accepted once into the normal review', async () => {
  const { c, calls } = fixture(serve(fuel, 'ACCEPTED'));
  await c.list('FUELING'); assert.deepEqual(calls[0].slice(0, 2), [base + 'fuelings/list', { limit: 20, state: 'OPEN' }]);
  await c.open(held);
  const item = c.state.item;
  assert.deepEqual([item.what, item.quantity, item.paid.replace(/\s/g, ' '), item.reading, item.payer, item.payment, item.place], ['Diesel S10', '48 L', 'R$ 295,20', '184.330 km', 'Funcionário', 'Dinheiro', 'Posto Sintético']);
  assert.match(item.trip, /vinculado/); assert.ok(c.decidable(item) && c.acceptable(item));
  await c.resolve('ACCEPT', '');
  assert.equal(calls[2][0], base + 'fuelings/' + held + '/resolve');
  const { operation_id, ...sent } = calls[2][1];
  assert.deepEqual(sent, { schema_version: 1, revision: 1, decision: 'ACCEPT', reason: '' });
  assert.equal(calls.length, 4); assert.match(c.state.message, /ainda precisa da aprovação/);
});

test('a lost answer repeats the same decision and a forged answer is never shown as done', async () => {
  let writes = 0;
  const { c, calls } = fixture((path, body) => {
    if (path.endsWith('/resolve') && !writes++) throw new ApiError('unavailable');
    return serve(fuel, 'REFUSED')(path, body);
  });
  await c.list('FUELING'); await c.open(held); await c.resolve('REFUSE', ''); assert.equal(calls.length, 2);
  await c.resolve('REFUSE', 'Abastecimento repetido'); assert.ok(c.retryable);
  await c.retry(); assert.equal(calls[3][1].operation_id, calls[2][1].operation_id); assert.match(c.state.message, /Nenhum custo foi criado/);
  const forged = fixture((path, body) => path.endsWith('/resolve') ? answer({ ...body, operation_id: uuid(88) }, 'ACCEPTED') : serve(fuel)(path, body));
  await forged.c.list('FUELING'); await forged.c.open(held); await forged.c.resolve('ACCEPT', ''); assert.ok(forged.c.retryable); assert.doesNotMatch(forged.c.state.message, /aceito/);
});

test('an own item, a blocked item, a resolved item and a suspended company send no acceptance', async () => {
  for (const row of [{ own_item: true }, { state: 'RESOLVED_ACCEPTED', revision: 2, resolution: answer({ operation_id: uuid(80), reason: '' }, 'ACCEPTED').resolution }]) {
    const { c, calls } = fixture(serve({ ...fuel, ...row })); await c.list('FUELING', ''); await c.open(held);
    await c.resolve('ACCEPT', ''); await c.resolve('REFUSE', 'Motivo'); assert.equal(calls.length, 2);
  }
  const expired = fixture(serve({ ...fuel, state: 'EXPIRED_UNRESOLVED' }, 'ACCEPTED')); await expired.c.list('FUELING', 'EXPIRED_UNRESOLVED'); await expired.c.open(held);
  await expired.c.resolve('ACCEPT', ''); assert.equal(expired.calls[2][1].decision, 'ACCEPT');
  const change = { ...fuel, operation_type: 'fueling.cancel', code: 'PERIOD_LOCKED', blocked_reason: 'HELD_CHANGE', trip: null, responsible: null,
    cost: { ...fuel.cost, product: null, unit: null, quantity_milli: null, paid_centavos: null, fill: null, payment_method: null, payer: null, place_name: null, reading: null, expected_revision: 1, reason: 'Posto errado' } };
  for (const row of [change, { ...fuel, blocked_reason: 'READING_DOES_NOT_FIT' }]) {
    const { c, calls } = fixture(serve(row, 'REFUSED')); await c.list('FUELING'); await c.open(held); assert.ok(!c.acceptable(c.state.item));
    await c.resolve('ACCEPT', ''); assert.equal(calls.length, 2); await c.resolve('REFUSE', 'Não vale mais'); assert.equal(calls[2][1].decision, 'REFUSE');
  }
  const paused = fixture(serve(fuel), { ...authority, organization: { ...authority.organization, state: 'SUSPENDED' } });
  await paused.c.list('FUELING'); await paused.c.open(held); await paused.c.resolve('REFUSE', 'Motivo'); assert.equal(paused.calls.length, 2);
});

test('each queue needs its own permission and a changed company drops the late answer', async () => {
  const only = fixture(serve(toll), { ...authority, permissions: ['exp.expense.review'] });
  assert.deepEqual(only.c.queues, ['EXPENSE']); await only.c.list('FUELING'); assert.equal(only.calls.length, 0);
  await only.c.list('EXPENSE'); assert.equal(only.calls[0][0], base + 'expenses/list');
  assert.deepEqual([only.c.state.items[0].what, only.c.state.items[0].quantity, only.c.state.items[0].company], ['Pedágio', '', '']);
  assert.equal(fixture(serve(fuel), { ...authority, permissions: ['trip.trip.review'] }).c.state.authority, null);
  const late = deferred(), moved = fixture(() => late.promise), wait = moved.c.list('FUELING');
  moved.c.select({ ...authority, organization: { ...authority.organization, id: uuid(99) } }); late.resolve(page([fuel])); await wait;
  assert.equal(moved.c.state.items.length, 0); assert.ok(moved.calls[0][2].aborted);
});

test('a record of the other queue, an unknown reason or an inconsistent state is never shown', () => {
  assert.equal(parseHeldCost(toll, 'EXPENSE').kind, 'expense.submit');
  for (const [row, queue] of [[toll, 'FUELING'], [fuel, 'EXPENSE'], [{ ...fuel, code: 'SOMETHING_NEW' }, 'FUELING'], [{ ...fuel, blocked_reason: 'HELD_CHANGE' }, 'FUELING'], [{ ...fuel, state: 'RESOLVED_ACCEPTED' }, 'FUELING'],
    [{ ...fuel, cost: { ...fuel.cost, paid_centavos: '-1' } }, 'FUELING'], [{ ...fuel, cost: { ...fuel.cost, quantity_milli: null } }, 'FUELING'], [{ ...fuel, asset_label: '' }, 'FUELING']]) assert.throws(() => parseHeldCost(row, queue));
});
