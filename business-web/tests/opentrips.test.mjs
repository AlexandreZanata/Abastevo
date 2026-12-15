import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { OpenTrips } = await load('opentrips');
const { HeldTrips, parseHeldTrip } = await load('heldtrips');
const org = uuid(1), member = uuid(2), trip = uuid(3), driver = uuid(4), receiver = uuid(5), held = uuid(6), started = '2026-11-14T08:00:00Z';
const authority = { accountId: uuid(9), organization: { id: org, name: 'Transportes Exemplo', membershipId: member, state: 'ACTIVE' },
  permissions: ['trip.trip.close_for_other', 'trip.trip.review'] };
const base = '/v1/orgs/' + org + '/', mode = { data_mode: 'SYNTHETIC' };
const open = { trip_id: trip, asset_id: uuid(7), driver_employee_id: uuid(8), author_membership_id: driver, started_at: started, reporting_day: '2026-11-14',
  operational_state: 'IN_PROGRESS', revision: 1, author_membership_state: 'ENDED', asset_label: 'Caminhão 12 · FROTA-12', responsible_membership_id: driver, responsible_name: 'Bruno Sintético' };
const page = (items, next_cursor = '') => ({ ...mode, items, next_cursor });
const people = [{ membership_id: receiver, display_name: 'Carla Sintética', registration_number: 'SYN-2' }];
const digest = 'sha256:' + 'a'.repeat(64);
const item = { review_item_id: held, operation_id: uuid(61), operation_type: 'trip.start', payload_digest: digest, code: 'ASSET_BUSY', state: 'OPEN', revision: 1,
  author_account_id: uuid(62), author_membership_id: driver, author_employee_id: uuid(8), enrollment_id: uuid(63), received_at: '2026-11-14T12:00:00Z', expires_at: '2026-12-14T12:00:00Z',
  fact: { trip_id: uuid(64), occurred_at: started, entry_zone: 'America/Sao_Paulo', device_offset_seconds: 0, asset_id: uuid(7), driver_employee_id: uuid(8), run_clock: null,
    reading: { meter_id: uuid(65), segment_id: uuid(66), reading_id: uuid(67), kind: 'ODOMETER', value: '184320000' }, missing_reading_reason: null, event: null, submitted_revision: null, transition: null },
  conflicting_trips: [{ trip_id: trip, operational_state: 'IN_PROGRESS', started_at: started, finished_at: null }], resolution: null };
const answer = (body, outcome) => ({ ...mode, replayed: false, resolution: { schema_version: 1, operation_id: item.operation_id, payload_digest: digest, review_item_id: held,
  resolution_id: body.operation_id, review_revision: 2, outcome, reason: body.reason, resolved_at: '2026-11-14T13:00:00Z', entity_revision: outcome === 'ACCEPTED' ? 1 : null } });
function fixture(Type, handler, who = authority) {
  const calls = [], lost = [];
  const c = new Type({ privatePost(path, body, signal) { calls.push([path, body, signal]); return handler(path, body, signal); } }, () => {}, message => lost.push(message));
  c.select(who); return { c, calls, lost };
}

test('the two queues reach only their own routes', async () => {
  const calls = [];
  const api = new CompanyApi(async path => {
    if (path.endsWith('/session/read')) return json({}, 401);
    if (path.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (path.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(path); return json({});
  });
  await api.signIn('synthetic');
  const allowed = ['trips/open/list', 'trips/' + trip + '/close', 'trips/' + trip + '/handover', 'trips/' + trip + '/handover/receivers/list',
    'sync/reviews/trips/list', 'sync/reviews/trips/' + held + '/read', 'sync/reviews/trips/' + held + '/resolve'];
  for (const tail of allowed) await api.privatePost(base + tail, {});
  for (const tail of ['trips/handovers/list', 'trips/mine/list', 'trips/' + trip + '/close/', 'trips/' + trip + '/handover/receivers', 'sync/reviews/incidents/list', 'sync/reviews/trips/' + held + '/accept']) {
    await assert.rejects(api.privatePost(base + tail, {}), { kind: 'denied' });
  }
  assert.equal(calls.length, allowed.length);
});

test('an open trip shows who drives now, a lost access only for the starter and a warning after 30 hours', async () => {
  const handed = { ...open, trip_id: uuid(31), responsible_membership_id: receiver, responsible_name: '', started_at: new Date().toISOString() };
  const { c, calls } = fixture(OpenTrips, () => page([open, handed]));
  await c.list();
  assert.deepEqual(calls[0].slice(0, 2), [base + 'trips/open/list', { limit: 20 }]);
  const [first, second] = c.state.trips;
  assert.equal(first.access, 'acesso encerrado'); assert.equal(second.access, ''); assert.equal(second.driver, 'Motorista sem nome no cadastro');
  assert.ok(c.late(first)); assert.ok(!c.late(second));
  for (const broken of [{ operational_state: 'COMPLETED' }, { asset_label: '' }, { revision: 0 }, { responsible_membership_id: 'x' }]) {
    const { c: other } = fixture(OpenTrips, () => page([{ ...open, ...broken }])); await other.list(); assert.equal(other.state.trips.length, 0);
  }
});

test('closing needs both reasons, sends no reading and never sends twice after a lost answer', async () => {
  let writes = 0;
  const { c, calls } = fixture(OpenTrips, (path, body) => {
    if (path.endsWith('open/list')) return page(writes > 1 ? [] : [open]);
    if (!writes++) throw new ApiError('unavailable');
    return { ...mode, trip_id: trip, operational_state: 'COMPLETED', revision: body.revision + 1, final_reading: null, replayed: true };
  });
  await c.list(); c.open(trip);
  await c.close('', 'Aparelho perdido'); await c.close('Sem contato', ' ');
  assert.equal(calls.length, 1);
  await c.close('Sem contato', 'Aparelho perdido');
  assert.ok(c.retryable); await c.list(); assert.equal(calls.length, 2);
  await c.retry();
  const { operation_id, ...sent } = calls[1][1];
  assert.deepEqual(sent, { schema_version: 1, revision: 1, reason: 'Sem contato', missing_reading_reason: 'Aparelho perdido' });
  assert.equal(calls[2][1].operation_id, operation_id); assert.equal(c.state.trips.length, 0); assert.equal(c.state.trip, null); assert.match(c.state.message, /encerrada/);
});

test('a handover offers only the people the server lists and skips pages without anyone eligible', async () => {
  const { c, calls } = fixture(OpenTrips, (path, body) => {
    if (path.endsWith('open/list')) return page([open]);
    if (path.endsWith('receivers/list')) return body.cursor ? page(people) : page([], 'next');
    return { ...mode, trip_id: trip, operational_state: 'IN_PROGRESS', revision: 2, replayed: false, handover: { to_membership_id: body.receiver_membership_id } };
  });
  await c.list(); c.open(trip);
  await c.handOver(receiver, 'Troca de turno'); assert.equal(calls.length, 1);
  await c.receivers(); assert.deepEqual(c.state.people, [{ id: receiver, name: 'Carla Sintética · SYN-2' }]);
  await c.handOver(uuid(77), 'Troca de turno'); assert.equal(calls.length, 3);
  await c.handOver(receiver, 'Troca de turno');
  assert.deepEqual([calls[3][0], calls[3][1].receiver_membership_id, calls[3][1].revision], [base + 'trips/' + trip + '/handover', receiver, 1]);
  assert.match(c.state.message, /Responsável alterado/);
});

test('the person responsible for the trip, a suspended company and a changed company send no command', async () => {
  const own = { ...open, responsible_membership_id: member };
  const { c, calls } = fixture(OpenTrips, () => page([own]));
  await c.list(); c.open(trip); await c.close('Sem contato', 'Sem foto'); await c.receivers();
  assert.equal(calls.length, 1); assert.match(c.state.message, /Você é responsável/);
  const paused = fixture(OpenTrips, () => page([open]), { ...authority, organization: { ...authority.organization, state: 'SUSPENDED' } });
  await paused.c.list(); paused.c.open(trip); await paused.c.close('Sem contato', 'Sem foto'); assert.equal(paused.calls.length, 1);
  const late = deferred(), moved = fixture(OpenTrips, () => late.promise), wait = moved.c.list();
  moved.c.select({ ...authority, organization: { ...authority.organization, id: uuid(99) } }); late.resolve(page([open])); await wait;
  assert.equal(moved.c.state.trips.length, 0); assert.ok(moved.calls[0][2].aborted);
  assert.equal(fixture(OpenTrips, () => page([]), { ...authority, permissions: ['trip.trip.review'] }).c.state.authority, null);
});

test('a held start can be accepted once; its answer must name the same operation', async () => {
  const { c, calls } = fixture(HeldTrips, (path, body) => path.endsWith('/list') ? page([item]) : path.endsWith('/read') ? { ...mode, ...item } : answer(body, 'ACCEPTED'));
  await c.list(); await c.open(held);
  assert.equal(c.state.item.reading, '184.320 km'); assert.equal(c.state.item.trips[0].state, 'IN_PROGRESS');
  assert.ok(!JSON.stringify(c.state.item).includes(item.enrollment_id) && !JSON.stringify(c.state.item).includes(item.author_account_id));
  await c.resolve('ACCEPT', '');
  assert.deepEqual([calls[2][1].decision, calls[2][1].reason, calls[2][1].revision], ['ACCEPT', '', 1]); assert.match(c.state.message, /Início aceito/);
  const forged = fixture(HeldTrips, (path, body) => path.endsWith('/list') ? page([item]) : path.endsWith('/read') ? { ...mode, ...item } : answer({ ...body, operation_id: uuid(88) }, 'ACCEPTED'));
  await forged.c.list(); await forged.c.open(held); await forged.c.resolve('ACCEPT', ''); assert.ok(forged.c.retryable);
});

test('other held facts are only refused, with a reason, and never by their author', async () => {
  const pause = { ...item, operation_type: 'trip.pause', code: 'STALE_REVISION', fact: { ...item.fact, asset_id: null, driver_employee_id: null, reading: null, transition: { command: 'PAUSE', expected_revision: 1, reason: null } } };
  const run = row => fixture(HeldTrips, (path, body) => path.endsWith('/list') ? page([row]) : path.endsWith('/read') ? { ...mode, ...row } : answer(body, 'REFUSED'));
  const { c, calls } = run(pause);
  await c.list(); await c.open(held); assert.ok(!c.acceptable(c.state.item));
  await c.resolve('ACCEPT', ''); await c.resolve('REFUSE', ''); assert.equal(calls.length, 2);
  await c.resolve('REFUSE', 'Registro repetido'); assert.equal(calls[2][1].reason, 'Registro repetido'); assert.match(c.state.message, /Recusa registrada/);
  for (const own of [{ author_membership_id: member }, { author_account_id: authority.accountId }]) {
    const mine = run({ ...item, ...own }); await mine.c.list(); await mine.c.open(held); await mine.c.resolve('REFUSE', 'Registro repetido'); assert.equal(mine.calls.length, 2);
  }
  const busy = fixture(HeldTrips, path => { if (path.endsWith('/list')) return page([item]); if (path.endsWith('/read')) return { ...mode, ...item }; throw new ApiError('conflict', 'CONFLICT'); });
  await busy.c.list(); await busy.c.open(held); await busy.c.resolve('ACCEPT', ''); assert.ok(!busy.c.retryable); assert.match(busy.c.state.message, /outra viagem/);
});

test('a late finish and a missing reference stay readable in the held trips queue', () => {
  const late = { ...item, operation_type: 'trip.finish', code: 'ACCESS_ENDED_BEFORE_RECEIPT', fact: { ...item.fact, asset_id: null, driver_employee_id: null } };
  assert.equal(parseHeldTrip(late, authority).code, 'ACCESS_ENDED_BEFORE_RECEIPT');
  assert.equal(parseHeldTrip({ ...item, code: 'ORPHAN_REFERENCE' }, authority).code, 'ORPHAN_REFERENCE');
  assert.throws(() => parseHeldTrip({ ...item, code: 'SOMETHING_NEW' }, authority));
});
