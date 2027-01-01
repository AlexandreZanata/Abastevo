import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { ApiError } = await load('api');
const { TripList, parseTripRecord, received, EVERY } = await load('triplist');
const org = uuid(1), member = uuid(2), trip = uuid(3), driver = uuid(4), base = '/v1/orgs/' + org + '/', mode = { data_mode: 'SYNTHETIC' };
const authority = { accountId: uuid(9), organization: { id: org, name: 'Transportes Exemplo', membershipId: member, state: 'ACTIVE' },
  permissions: ['trip.trip.read', 'fuel.fueling.review', 'exp.expense.review'] };
const row = { trip_id: trip, asset_id: uuid(7), asset_label: 'Caminhão 12 · FROTA-12', responsible_membership_id: driver, responsible_name: 'João Sintético', started_at: '2026-11-14T08:00:00Z',
  ended_at: '2026-11-14T12:10:00Z', ended_by: 'FINISH', reporting_day: '2026-11-14', operational_state: 'COMPLETED', review_state: 'APPROVED', held_records: 1 };
const step = (sequence, kind, state) => ({ sequence, kind, revision: 1, state, reason: '', actor_membership_id: kind === 'SUBMIT' ? driver : member, recorded_at: '2026-11-15T10:00:00Z' });
const fact = (fact_type, at, reason = null) => ({ fact_type, at, received_at: '2026-11-14T12:15:00Z', reason });
const reading = value => ({ kind: 'ODOMETER', value, missing_reason: null, corrected: false });
const view = { ...mode, ...row, revision: 1, effective_revision: 1, operational_revision: 1, received_at: '2026-11-14T08:01:00Z', start_reading: reading('184320000'), final_reading: reading('184504000'),
  usage: { revision: 1, status: 'MEASURED', kind: 'ODOMETER', distance: '184000', reason: null }, history: [step(1, 'SUBMIT', 'SUBMITTED'), step(2, 'APPROVE', 'APPROVED')], closure: null,
  handovers: [{ handed_over_at: '2026-11-14T10:00:00Z', from_name: 'Bruno Sintético', to_name: 'João Sintético', reason: 'Troca de turno' }],
  timeline: [fact('START', '2026-11-14T08:00:00Z'), fact('HANDOVER', '2026-11-14T10:00:00Z', 'Troca de turno'), fact('STOP', '2026-11-14T10:20:00Z'), fact('DEPARTURE', '2026-11-14T10:45:00Z'), fact('FINISH', '2026-11-14T12:10:00Z')],
  timeline_truncated: false };
const page = (items, next_cursor = '') => ({ ...mode, items, next_cursor });
const fuel = { fueling_id: uuid(31), asset_id: uuid(7), reporting_day: '2026-11-14', product: 'DIESEL_S10', unit: 'L', quantity: '48000', paid_centavos: '29520', sequence: 1, state: 'SUBMITTED' };
const spend = { expense_id: uuid(32), asset_id: uuid(7), reporting_day: '2026-11-14', category: 'TOLL', payer: 'EMPLOYEE', paid_centavos: '1250', company_centavos: '1250', sequence: 3, revision: 1, state: 'APPROVED' };
function fixture(handler = () => undefined, who = authority) {
  const calls = [], lost = [];
  const c = new TripList({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length); calls.push([tail, body, signal]);
    const reply = await handler(tail, body, signal);
    if (reply !== undefined) return reply;
    return tail === 'trips/list' ? page([row]) : tail === 'fuelings/review/list' ? page([fuel]) : tail === 'expenses/review/list' ? page([spend]) : view;
  } }, () => {}, message => lost.push(message));
  c.select(who); return { c, calls, lost };
}

test('B-BR-EMP-703: only the filled filters are sent, and the next page keeps them', async () => {
  const { c, calls } = fixture((tail, body) => tail === 'trips/list' ? page([{ ...row, trip_id: body.cursor ? uuid(33) : trip }], body.cursor ? '' : 'next') : undefined);
  await c.list();
  assert.deepEqual(calls[0].slice(0, 2), ['trips/list', { limit: 20 }]);
  const filter = { operation: 'COMPLETED', review: 'APPROVED', from: '2026-11-01', to: '2026-11-30', search: '  abc-1d23 ' };
  await c.list(filter);
  const sent = { limit: 20, operational_state: 'COMPLETED', review_state: 'APPROVED', from_day: '2026-11-01', to_day: '2026-11-30', search: 'abc-1d23' };
  assert.deepEqual(calls[1][1], sent);
  // The words typed after the query never travel with its cursor.
  await c.list({ ...filter, search: 'other' }, true);
  assert.deepEqual(calls[2][1], { ...sent, cursor: 'next' }); assert.equal(c.state.items.length, 2); assert.equal(c.state.cursor, '');
  for (const bad of [{ from: '2026-11-30', to: '2026-11-01' }, { operation: 'PLANNED' }, { review: 'COMPLETED' }, { from: '30/11/2026' }, { search: 'a'.repeat(81) }]) await c.list({ ...EVERY, ...bad });
  assert.equal(calls.length, 3);
});

test('a row that contradicts itself or the filter is not shown', async () => {
  for (const bad of [{ operational_state: 'IN_PROGRESS' }, { ended_by: 'CLOSURE', operational_state: 'CANCELLED' }, { ended_at: null }, { review_state: 'COMPLETED' }, { held_records: -1 }, { asset_label: '' }, { trip_id: 'x' }]) {
    const { c } = fixture(() => page([{ ...row, ...bad }])); await c.list(); assert.equal(c.state.items.length, 0, JSON.stringify(bad));
  }
  const { c } = fixture(); await c.list({ ...EVERY, review: 'RETURNED' }); assert.equal(c.state.items.length, 0);
});

test('BR-FLEET-033: the trip names the equipment attached at the start with the access of the reader', async () => {
  const near = uuid(41), far = uuid(42), attached = { ...view, implement_ids: [near, far] };
  const asset = id => ({ ...mode, id, kind: 'IMPLEMENT', name: 'Grade 01', state: 'ACTIVE', revision: 1, unit_id: uuid(50), plate: '', serial_number: '', fleet_number: '',
    usage_basis: 'NONE', category: { id: uuid(51), label: 'Grade' }, expected_consumption: [], tanks: [] });
  const answer = tail => tail === 'trips/' + trip + '/read' ? attached : tail === 'fleet/assets/' + near + '/read' ? asset(near) : undefined;
  const open = async (handler, who) => { const f = fixture(handler, who); await f.c.list(); await f.c.open(trip); return f; };
  const reader = { ...authority, permissions: [...authority.permissions, 'fleet.asset.read'] };
  const { c } = await open(tail => { if (tail === 'fleet/assets/' + far + '/read') throw new ApiError('denied'); return answer(tail); }, reader);
  assert.deepEqual(c.state.implements, ['Grade 01', 'Referência ' + far.slice(-8)]);
  // Without the right to read the fleet nothing is asked, and the references stay.
  const plain = await open(answer);
  assert.deepEqual(plain.c.state.implements, [near, far].map(id => 'Referência ' + id.slice(-8)));
  assert.equal(plain.calls.some(([tail]) => tail.startsWith('fleet/')), false);
  // An earlier server does not answer the field.
  assert.deepEqual((await open()).c.state.implements, []);
  for (const wrong of ['x', [near, near], ['x'], [uuid(7)]]) assert.throws(() => parseTripRecord({ ...view, implement_ids: wrong }, trip));
});

test('B-BR-EMP-705: received, finished and approved are three facts', () => {
  assert.equal(received(0), 'Recebida pelo servidor');
  assert.equal(received(1, '14/11/2026, 05:01'), 'Recebida pelo servidor em 14/11/2026, 05:01 · 1 registro desta viagem aguarda conferência');
  assert.match(received(2), /2 registros desta viagem aguardam/);
  const draft = parseTripRecord({ ...view, review_state: 'DRAFT', effective_revision: 0, history: [] }, trip);
  assert.equal(draft.operation, 'COMPLETED'); assert.equal(draft.review, 'DRAFT'); assert.equal(draft.approved, false); assert.equal(draft.usage.distance, '184000');
});

test('B-BR-EMP-704, 706: the timeline names both people and refuses a typed text', () => {
  const parsed = parseTripRecord({ ...view, internal: 'do not retain' }, trip);
  assert.equal(parsed.start, '184.320 km'); assert.equal(parsed.final, '184.504 km');
  assert.equal(parsed.timeline[1].who, 'De Bruno Sintético para João Sintético'); assert.equal(parsed.timeline[2].reason, '');
  assert.doesNotMatch(JSON.stringify(parsed), /do not retain/);
  const closed = parseTripRecord({ ...view, ended_by: 'CLOSURE', review_state: 'DRAFT', effective_revision: 0, history: [], final_reading: null,
    usage: { revision: 1, status: 'NOT_MEASURED', kind: null, distance: null, reason: 'READING_ABSENT' },
    closure: { closer_membership_id: member, reason: 'Celular quebrado', missing_reading_reason: 'Painel apagado', closed_at: '2026-11-14T12:10:00Z' } }, trip);
  assert.equal(closed.final, 'Ausente — Painel apagado'); assert.equal(closed.closed.reason, 'Celular quebrado');
  for (const bad of [{ trip_id: uuid(99) }, { data_mode: 'LIVE' }, { timeline: [] }, { timeline: [fact('STOP', '2026-11-14T10:20:00Z', 'Doca 7')] }, { timeline: [fact('TELEPORT', '2026-11-14T10:20:00Z')] },
    { effective_revision: 0 }, { review_state: 'REJECTED' }, { closure: { closer_membership_id: member } }, { start_reading: { ...reading('1'), kind: 'KM' } }, { usage: { ...view.usage, revision: 2 } }]) {
    assert.throws(() => parseTripRecord({ ...view, ...bad }, trip), { kind: 'unavailable' }, JSON.stringify(bad));
  }
});

test('B-BR-EMP-707: the costs are asked only with their permission and never hide the trip', async () => {
  const { c, calls } = fixture(tail => tail === 'expenses/review/list' ? Promise.reject(new ApiError('unavailable')) : undefined);
  await c.list(); await c.open(uuid(77)); assert.equal(calls.length, 1);
  await c.open(trip);
  assert.deepEqual(calls.slice(1).map(v => v.slice(0, 2)), [['trips/' + trip + '/read', {}], ['fuelings/review/list', { limit: 20, history: true, trip_id: trip }], ['expenses/review/list', { limit: 20, history: true, trip_id: trip }]]);
  assert.equal(c.state.trip.id, trip); assert.equal(c.state.fuels.items[0].paid, '29520'); assert.deepEqual(c.state.expenses, { state: 'failed' });
  const auditor = fixture(undefined, { ...authority, permissions: ['trip.trip.read'] });
  await auditor.c.list(); await auditor.c.open(trip);
  assert.equal(auditor.calls.length, 2); assert.deepEqual([auditor.c.state.fuels, auditor.c.state.expenses], [{ state: 'denied' }, { state: 'denied' }]);
  // A permission over one part of the company asks the same lists.
  const scoped = fixture(undefined, { ...authority, permissions: [], scoped: ['trip.trip.read', 'exp.expense.review'] });
  await scoped.c.list(); await scoped.c.open(trip);
  assert.deepEqual(scoped.calls.map(v => v[0]), ['trips/list', 'trips/' + trip + '/read', 'expenses/review/list']);
});

test('a lost answer keeps the list, a refusal empties it and another company drops a late answer', async () => {
  let kind = 'unavailable';
  const { c, lost } = fixture(tail => tail.endsWith('/read') ? Promise.reject(new ApiError(kind)) : undefined);
  await c.list(); await c.open(trip); assert.equal(c.state.items.length, 1); assert.equal(c.state.trip, null);
  kind = 'denied'; await c.open(trip); assert.equal(c.state.items.length, 0);
  await c.list(); kind = 'fresh'; await c.open(trip); assert.equal(c.state.authority, null); assert.equal(lost.length, 1);
  const slow = deferred(), late = fixture(() => slow.promise), work = late.c.list();
  late.c.select({ ...authority, organization: { ...authority.organization, id: uuid(80) } });
  slow.resolve(page([row])); await work; assert.equal(late.calls[0][2].aborted, true); assert.equal(late.c.state.items.length, 0);
  const none = fixture(undefined, { ...authority, permissions: ['trip.trip.review'] }); await none.c.list(); assert.equal(none.calls.length, 0);
});

test('BR-FUEL-038: approved purchases cover the whole trip, separate products and survive a partial list', async () => {
  const groups = [
    { product: 'DIESEL_S10', unit: 'L', quantity: '1000500', paid_centavos: '9007199254740993', count: 21 },
    { product: 'CNG', unit: 'M3', quantity: '2000', paid_centavos: '1000', count: 1 },
  ];
  const handler = trip_purchases => fixture(path => path === 'fuelings/review/list' ? { ...page([fuel], 'next'), trip_purchases } : undefined).c;
  const c = handler(groups);
  await c.list(); await c.open(trip);
  assert.deepEqual(c.state.fuels.purchases, groups);
  const { purchaseLines } = await load('triplistpanel');
  const lines = purchaseLines(c.state.fuels.purchases).map(line => line.replace(/\u00a0/g, ' '));
  assert.equal(lines.length, 2);
  assert.match(lines[0], /1\.000,5 L .*90\.071\.992\.547\.409,93/);
  assert.match(lines[1], /2 m³ .*10,00/);
  for (const bad of [[groups[0], groups[0]], [{ ...groups[0], unit: 'M3' }], [{ ...groups[0], quantity: '-1' }], [{ ...groups[0], paid_centavos: 0 }]]) {
    const lost = handler(bad);
    await lost.list(); await lost.open(trip);
    assert.equal(lost.state.trip.id, trip);
    assert.equal(lost.state.fuels.state, 'failed');
  }
});
