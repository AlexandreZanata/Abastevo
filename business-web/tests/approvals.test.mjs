import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { Approvals, QUEUES } = await load('approvals');
const org = uuid(1), member = uuid(2), account = uuid(9), base = '/v1/orgs/' + org + '/', mode = { data_mode: 'SYNTHETIC' };
const ALL = ['trip.trip.review', 'fuel.fueling.review', 'exp.expense.review', 'maint.workorder.review', 'meter.reading.correct'];
const authority = { accountId: account, organization: { id: org, name: 'Transportes Exemplo', membershipId: member, state: 'ACTIVE' }, permissions: ALL };
const page = (items, next_cursor = '') => ({ ...mode, items, next_cursor });
function fixture(answers = {}, who = authority) {
  const calls = [], lost = [];
  const c = new Approvals({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length); calls.push([tail, body, signal]);
    const reply = answers[tail]; if (reply) return reply(body);
    return tail === QUEUES.quotes.route ? { ...mode, work_orders: [] } : page([]);
  } }, () => {}, message => lost.push(message));
  c.select(who); return { c, calls, lost };
}
const queue = (c, key) => c.state.queues.find(v => v.key === key);

test('B-BR-EMP-709: the inbox asks only the queues the member may review', async () => {
  const { c, calls } = fixture(); await c.load();
  assert.deepEqual(new Set(calls.map(v => v[0])), new Set(Object.values(QUEUES).map(v => v.route)));
  assert.equal(calls.length, 12); assert.equal(c.state.message, 'Nada aguarda decisão agora.');
  assert.deepEqual(calls.filter(v => v[0] === 'sync/reviews/trips/list').map(v => v[1]), [{ limit: 20, state: 'OPEN' }, { limit: 20, state: 'EXPIRED_UNRESOLVED' }]);
  assert.deepEqual(calls.find(v => v[0] === QUEUES.quotes.route)[1], {});
  const some = fixture({}, { ...authority, permissions: [], scoped: ['trip.trip.review', 'maint.workorder.review'] }); await some.c.load();
  // The quotes review has no part of the company: a partial grant does not open it.
  assert.deepEqual(some.c.state.queues.map(v => v.key), ['trips', 'heldtrips']); assert.equal(some.c.limited, true); assert.equal(c.limited, false);
  const none = fixture({}, { ...authority, permissions: ['fleet.asset.read'] }); await none.c.load(); assert.equal(none.calls.length, 0);
});

test('an unknown total is never exact, and a failed queue is not an empty one', async () => {
  const { c } = fixture({ 'trips/review/list': () => page(Array.from({ length: 20 }, (_, i) => ({ trip_id: uuid(100 + i) })), 'more'),
    'fuelings/review/list': () => Promise.reject(new ApiError('unavailable')), 'expenses/review/list': () => page([{ expense_id: uuid(5) }]) });
  await c.load();
  assert.deepEqual(queue(c, 'trips'), { key: 'trips', failed: false, count: 20, more: true, own: 0, state: '' });
  assert.deepEqual(queue(c, 'fuels'), { key: 'fuels', failed: true });
  assert.equal(c.state.message, 'Pelo menos 21 registros aguardam decisão. Não foi possível consultar uma das filas. Atualize para tentar novamente.');
  const alone = fixture({ 'fuelings/review/list': () => Promise.reject(new ApiError('denied')) }); await alone.c.load();
  assert.doesNotMatch(alone.c.state.message, /Nada/);
  for (const bad of [{ ...mode, items: [{ trip_id: 'x' }], next_cursor: '' }, page([{ trip_id: uuid(6) }, { trip_id: uuid(6) }]), { items: [], next_cursor: '' }, { ...mode, items: [] }]) {
    const broken = fixture({ 'trips/review/list': () => bad }); await broken.c.load(); assert.equal(queue(broken.c, 'trips').failed, true);
  }
});

test('held records count after their deadline, and the own ones are told apart', async () => {
  const { c } = fixture({ 'sync/reviews/trips/list': body => page(body.state === 'OPEN' ? [] : [{ review_item_id: uuid(7), author_membership_id: uuid(8) }]),
    'sync/reviews/fuelings/list': body => page(body.state === 'OPEN' ? [{ review_item_id: uuid(11), own_item: true }, { review_item_id: uuid(12), own_item: false }] : []),
    'sync/reviews/meter-readings/list': body => page(body.state === 'OPEN' ? [{ review_item_id: uuid(13), author_account_id: account }] : []) });
  await c.load();
  assert.deepEqual(queue(c, 'heldtrips'), { key: 'heldtrips', failed: false, count: 1, more: false, own: 0, state: 'EXPIRED_UNRESOLVED' });
  assert.deepEqual([queue(c, 'heldfuels').count, queue(c, 'heldfuels').own, queue(c, 'heldfuels').state], [2, 1, 'OPEN']); assert.equal(queue(c, 'heldreadings').own, 1);
  assert.equal(c.state.message, '4 registros aguardam decisão.');
});

test('only a chosen quote waits for approval', async () => {
  const order = (n, extra) => ({ id: uuid(n), state: 'QUOTED', selected_quote_cents: 45000, selector_membership_id: uuid(90), requester_membership_id: uuid(91), ...extra });
  const { c } = fixture({ [QUEUES.quotes.route]: () => ({ ...mode, work_orders: [order(20), order(21, { requester_membership_id: member }), order(22, { state: 'REQUESTED' }), order(23, { quote_required: true }), order(24, { selected_quote_cents: undefined })] }) });
  await c.load();
  assert.deepEqual([queue(c, 'quotes').count, queue(c, 'quotes').own, queue(c, 'quotes').more], [2, 1, false]);
});

test('a lost session or another company empties the inbox', async () => {
  const { c, lost } = fixture({ 'trips/review/list': () => Promise.reject(new ApiError('fresh')) }); await c.load();
  assert.equal(c.state.authority, null); assert.equal(c.state.queues, null); assert.equal(lost.length, 1);
  const slow = deferred(), late = fixture({ 'trips/review/list': () => slow.promise }), work = late.c.load();
  late.c.select({ ...authority, organization: { ...authority.organization, id: uuid(80) } });
  slow.resolve(page([])); await work; assert.equal(late.c.state.queues, null); assert.equal(late.calls[0][2].aborted, true);
});
