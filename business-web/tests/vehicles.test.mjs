import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { Vehicles, parseBooking, parseHold, parseStep } = await load('vehicles');
const org = uuid(1), car = uuid(2), draft = uuid(3), op = uuid(4), booking = uuid(5), hold = uuid(6), person = uuid(7), base = '/v1/orgs/' + org + '/fleet/assets/';
const auth = { accountId: uuid(8), organization: { id: org, name: 'Empresa A', membershipId: uuid(9) }, permissions: ['fleet.asset.read', 'fleet.asset.manage', 'fleet.reservation.manage', 'idn.employee.read'] };
const mode = { data_mode: 'SYNTHETIC', replayed: false };
const asset = (id, state, revision = 3) => ({ ...mode, id, name: 'Hilux', kind: 'VEHICLE', state, revision, unit_id: uuid(10), fleet_number: 'F1', plate: 'ABC1D23', serial_number: '', usage_basis: 'DISTANCE',
  category: { id: uuid(11), label: 'Picape' }, tanks: [{ role: 'MAIN', products: ['DIESEL_S10'], capacity_milli: '80000', unit: 'L' }], expected_consumption: [] });
const booked = { reservation_id: booking, asset_id: car, employee_id: person, purpose: 'Visita', starts_at: '2027-01-02T10:00:00Z', ends_at: '2027-01-02T12:00:00Z', no_show_tolerance_minutes: 60, state: 'REQUESTED', requested_at: '2026-12-20T10:00:00Z' };
const held = { block_id: hold, asset_id: car, reason_kind: 'SAFETY', note: 'Freio', valid_from: '2026-12-20T10:00:00Z', recorded_at: '2026-12-20T10:00:00Z' };
const step = { revision: 2, command: 'DEACTIVATE', from_state: 'ACTIVE', to_state: 'INACTIVE', reason: 'Oficina', recorded_at: '2026-12-19T10:00:00.123456789Z' };
const page = items => ({ items, next_cursor: '', evaluated_at: '2026-12-22T10:00:00Z' });
function fixture(over = () => undefined, state = 'ACTIVE', who = auth) {
  const calls = [];
  const c = new Vehicles({ async privatePost(p, b) {
    calls.push([p, b]); const special = over(p, b); if (special) return special;
    if (p === base + 'list') return page([asset(car, state), asset(draft, state)]);
    if (p.endsWith('/read')) return asset(p.includes(draft) ? draft : car, state);
    if (p.startsWith(base + draft)) return page([]);
    if (p.endsWith('lifecycle/list')) return page([step]);
    if (p.endsWith('reservations/list')) return page([booked]);
    if (p.endsWith('blocks/list')) return page([held]);
    if (p === '/v1/orgs/' + org + '/employees/list') return page([{ id: person, display_name: 'Ana', registration_number: '', work_email: '', work_phone: '', job_title: '', home_unit_id: '', state: 'ACTIVE', access_state: 'NONE', identity_revision: 1, profile_revision: 1 }]);
    if (p.includes('/reservations/')) return { ...mode, asset_id: car, reservation_id: booking, state: 'CONFIRMED' };
    if (p.includes('/blocks/')) return { ...mode, asset_id: car, block_id: hold };
    throw new Error(p);
  } }, () => {}, () => {});
  c.select(who); return { c, calls };
}
const writes = calls => calls.filter(([, b]) => b.operation_id);
test('EMP-FLEET-003, 007: the panel reaches only the vehicle routes it uses', async () => {
  const seen = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    seen.push(p); return json({});
  });
  await api.signIn('synthetic');
  const good = ['deactivate', 'reactivate', 'dispose', 'disposal/revert', 'archive', 'discard', 'lifecycle/list', 'reservations/list', 'reservations/request', 'reservations/' + booking + '/confirm', 'reservations/' + booking + '/cancel', 'blocks/list', 'blocks/create', 'blocks/' + hold + '/remove'].map(t => base + car + '/' + t);
  for (const path of good) await api.privatePost(path, {});
  assert.deepEqual(seen, good);
  for (const tail of ['delete', 'disposal', 'reservations/' + booking, 'reservations/confirm', 'blocks/remove', 'blocks/' + hold + '/create', 'archive/now']) await assert.rejects(api.privatePost(base + car + '/' + tail, {}), { kind: 'denied' }, tail);
});
test('a change names the seen revision, needs its reason and reads the vehicle again', async () => {
  const { c, calls } = fixture((p) => p.endsWith('/deactivate') ? { ...mode, asset_id: car, state: 'INACTIVE', revision: 4, discarded: false } : undefined);
  await c.list(); await c.open(car);
  assert.equal(c.state.steps[0].what, 'Retirado de uso');
  assert.ok(c.can('DEACTIVATE') && c.can('DISPOSE') && !c.can('REACTIVATE') && !c.can('ARCHIVE') && !c.can('DISCARD'));
  await c.change('DEACTIVATE', op); await c.change('DEACTIVATE', op, { reason: ' ' }); await c.change('ARCHIVE', op);
  await c.change('DISPOSE', op, { reason: 'Vendido', kind: 'GIFT', at: '2026-12-20T10:00:00.000Z' }); await c.change('DISPOSE', op, { reason: 'Vendido', kind: 'SALE', at: '' });
  assert.equal(writes(calls).length, 0);
  await c.change('DEACTIVATE', op, { reason: 'Oficina' });
  assert.deepEqual(writes(calls), [[base + car + '/deactivate', { schema_version: 1, operation_id: op, revision: 3, reason: 'Oficina' }]]);
  assert.match(calls.at(-4)[0], /\/read$/); assert.match(c.state.message, /retirado de uso/);
});
test('a sale carries its kind and exact time, and an undone sale leaves the vehicle inactive', async () => {
  const { c, calls } = fixture(p => p.endsWith('/dispose') ? { ...mode, asset_id: car, state: 'DISPOSED', revision: 4 } : undefined);
  await c.list(); await c.open(car); await c.change('DISPOSE', op, { reason: 'Vendido', kind: 'SALE', at: '2026-12-20T10:00:00.000Z' });
  assert.deepEqual(writes(calls)[0][1], { schema_version: 1, operation_id: op, revision: 3, reason: 'Vendido', kind: 'SALE', disposed_at: '2026-12-20T10:00:00.000Z' });
  const undone = fixture(p => p.endsWith('/disposal/revert') ? { ...mode, asset_id: car, state: 'INACTIVE', revision: 5 } : undefined, 'DISPOSED');
  await undone.c.list('DISPOSED'); await undone.c.open(car); await undone.c.change('REVERT_DISPOSAL', op, { reason: 'Venda desfeita' });
  assert.match(undone.c.state.message, /reative-o/);
  const wrong = fixture(p => p.endsWith('/archive') ? { ...mode, asset_id: car, state: 'DISPOSED', revision: 5 } : undefined, 'DISPOSED');
  await wrong.c.list('DISPOSED'); await wrong.c.open(car); await wrong.c.change('ARCHIVE', op);
  assert.doesNotMatch(wrong.c.state.message, /arquivado/i);
});
test('a discarded draft leaves the list without another read', async () => {
  const { c, calls } = fixture(p => p.endsWith('/discard') ? { ...mode, asset_id: draft, revision: 4, discarded: true } : undefined, 'DRAFT');
  await c.list('DRAFT'); await c.open(draft); await c.change('DISCARD', op);
  assert.match(calls.at(-1)[0], /\/discard$/); assert.equal(c.state.item, null); assert.deepEqual(c.state.items.map(v => v.id), [car]);
});
test('an open operation or a taken period keeps the vehicle and what the person typed', async () => {
  for (const [code, words, tail, run] of [
    ['ASSET_HAS_OPEN_OPERATIONS', /viagem, missão ou ordem/, '/deactivate', c => c.change('DEACTIVATE', op, { reason: 'Oficina' })],
    ['RESERVATION_CONFLICT', /já está reservado ou bloqueado/, '/reservations/request', c => c.book({ from: '2027-01-02T10:00:00.000Z', to: '2027-01-02T11:00:00.000Z', person: '', purpose: 'Visita', confirm: true }, op)],
  ]) {
    const { c } = fixture(p => { if (p.endsWith(tail)) throw new ApiError('conflict', code); });
    await c.list(); await c.open(car); await run(c);
    assert.match(c.state.message, words); assert.equal(c.state.item.id, car); assert.equal(c.state.saved, ''); assert.equal(c.retryable, false);
  }
  const { c } = fixture(p => { if (p.endsWith('/deactivate')) throw new ApiError('conflict', 'CONFLICT'); });
  await c.list(); await c.open(car); await c.change('DEACTIVATE', op, { reason: 'Oficina' });
  assert.equal(c.state.item, null); assert.match(c.state.message, /mudou/);
});
test('reservations and blocks send only what was filled, for a listed person', async () => {
  const { c, calls } = fixture();
  await c.list(); await c.open(car);
  const range = { from: '2027-01-02T10:00:00.000Z', to: '2027-01-02T11:00:00.000Z' };
  await c.book({ ...range, person, purpose: 'Visita', confirm: false }, op);
  assert.equal(writes(calls).length, 0);
  await c.findPeople(); await c.book({ ...range, person, purpose: 'Visita', confirm: false }, op);
  await c.book({ from: range.to, to: range.from, person: '', purpose: 'Visita', confirm: false }, uuid(20)); await c.book({ ...range, person: '', purpose: '', confirm: false }, uuid(20));
  await c.decide(booking, 'confirm', uuid(21)); await c.block({ kind: 'SAFETY', note: '', from: '', to: '' }, uuid(22)); await c.block({ kind: 'OTHER', note: '', from: '', to: '' }, uuid(22));
  await c.unblock(hold, '', uuid(23)); await c.unblock(hold, 'Consertado', uuid(23));
  assert.deepEqual(writes(calls), [
    [base + car + '/reservations/request', { schema_version: 1, operation_id: op, starts_at: range.from, ends_at: range.to, purpose: 'Visita', employee_id: person }],
    [base + car + '/reservations/' + booking + '/confirm', { schema_version: 1, operation_id: uuid(21) }],
    [base + car + '/blocks/create', { schema_version: 1, operation_id: uuid(22), reason_kind: 'SAFETY' }],
    [base + car + '/blocks/' + hold + '/remove', { schema_version: 1, operation_id: uuid(23), reason: 'Consertado' }],
  ]);
});
test('a lost answer repeats the same request once, and a viewer sends nothing', async () => {
  let fails = 1;
  const { c, calls } = fixture(p => { if (p.endsWith('/blocks/create') && fails-- > 0) throw new ApiError('unavailable'); });
  await c.list(); await c.open(car); await c.block({ kind: 'LENT_OUT', note: '', from: '', to: '' }, op);
  assert.equal(c.retryable, true); await c.retry();
  const sent = writes(calls); assert.equal(sent.length, 2); assert.deepEqual(sent[0], sent[1]); assert.match(c.state.message, /Bloqueio registrado/);
  const viewer = fixture(undefined, 'ACTIVE', { ...auth, permissions: ['fleet.asset.read'] });
  await viewer.c.list(); await viewer.c.open(car);
  await viewer.c.change('DEACTIVATE', op, { reason: 'x' }); await viewer.c.block({ kind: 'SAFETY', note: '', from: '', to: '' }, op); await viewer.c.unblock(hold, 'x', op); await viewer.c.decide(booking, 'cancel', op);
  assert.equal(writes(viewer.calls).length, 0);
  const none = fixture(undefined, 'ACTIVE', { ...auth, permissions: ['trip.trip.start'] });
  await none.c.list(); assert.equal(none.calls.length, 0);
});
test('foreign or malformed records are refused', () => {
  for (const bad of [{ ...booked, asset_id: draft }, { ...booked, ends_at: booked.starts_at }, { ...booked, state: 'OTHER' }, { ...booked, purpose: '' }]) assert.throws(() => parseBooking(bad, car));
  for (const bad of [{ ...held, asset_id: draft }, { ...held, reason_kind: 'X' }, { ...held, valid_from: 'today' }]) assert.throws(() => parseHold(bad, car));
  for (const bad of [{ ...step, command: 'X' }, { ...step, revision: 0 }, { ...step, disposal_kind: 'GIFT' }]) assert.throws(() => parseStep(bad));
});
