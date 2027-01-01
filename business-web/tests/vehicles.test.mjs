import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { Vehicles, parseBooking, parseHold, parseLink, parseMove, parseTenure, parseStep } = await load('vehicles');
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
    if (p.endsWith('attachments/list')) return page([]);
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
  const good = ['deactivate', 'reactivate', 'dispose', 'disposal/revert', 'archive', 'discard', 'lifecycle/list', 'reservations/list', 'reservations/request', 'reservations/' + booking + '/confirm', 'reservations/' + booking + '/cancel', 'blocks/list', 'blocks/create', 'blocks/' + hold + '/remove', 'acquisition/record', 'unit-allocations/list', 'cost-centre-allocations/list', 'attachments/list', 'attachments/attach', 'attachments/' + hold + '/detach', 'transfers/list', 'transfers/create', 'tenures/list', 'tenures/change', 'transfers/' + hold + '/cancel'].map(t => base + car + '/' + t);
  for (const path of good) await api.privatePost(path, {});
  assert.deepEqual(seen, good);
  for (const tail of ['delete', 'disposal', 'reservations/' + booking, 'reservations/confirm', 'blocks/remove', 'blocks/' + hold + '/create', 'archive/now', 'acquisition', 'attachments/detach', 'attachments/' + hold + '/attach', 'allocations/list', 'transfers/cancel', 'transfers/' + hold, 'tenures/' + hold, 'tenures/change/now', 'tenures/remove']) await assert.rejects(api.privatePost(base + car + '/' + tail, {}), { kind: 'denied' }, tail);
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
  assert.ok(calls.slice(-5).some(([p]) => p.endsWith('/read'))); assert.match(c.state.message, /retirado de uso/);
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
  // Another time never helps while the vehicle is in the workshop (BR-MAINT-032).
  const shop = fixture(p => { if (p.endsWith('/confirm')) throw new ApiError('conflict', 'RESERVATION_CONFLICT'); });
  await shop.c.list(); await shop.c.open(car); await shop.c.decide(booking, 'confirm', op);
  assert.match(shop.c.state.message, /oficina.*nenhum horário serve.*ordem de serviço.*“Liberar veículo”/);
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
const plough = uuid(20), tractor = uuid(21), link = uuid(22), hidden = uuid(23);
const joined = (over = {}) => ({ attachment_id: link, implement_id: plough, powered_asset_id: car, state: 'ACTIVE', valid_from: '2026-12-20T10:00:00Z', recorded_at: '2026-12-20T10:00:00Z', ...over });
test('B-BR-EMP-672: the acquisition names the seen revision and an exact instant', async () => {
  const { c, calls } = fixture(p => p.endsWith('/acquisition/record') ? { ...mode, asset_id: car, state: 'ACTIVE', revision: 4, discarded: false } : undefined);
  await c.list(); await c.open(car); await c.acquired('', op); assert.equal(writes(calls).length, 0);
  await c.acquired('2026-01-10T12:00:00.000Z', op);
  assert.deepEqual(writes(calls), [[base + car + '/acquisition/record', { schema_version: 1, operation_id: op, revision: 3, acquired_at: '2026-01-10T12:00:00.000Z' }]]);
  assert.match(c.state.message, /aquisição registrada/);
  const sold = fixture(() => undefined, 'DISPOSED'); await sold.c.list('DISPOSED'); await sold.c.open(car); assert.equal(sold.c.acquirable, false);
  const reader = fixture(() => undefined, 'ACTIVE', { ...auth, permissions: ['fleet.asset.read'] }); await reader.c.list(); await reader.c.open(car);
  assert.equal(reader.c.acquirable || reader.c.linkable, false); await reader.c.acquired('2026-01-10T12:00:00.000Z', op); assert.equal(writes(reader.calls).length, 0);
});
test('B-BR-EMP-673: an implement is attached from either side, always under the implement', async () => {
  const kinds = { [plough]: 'IMPLEMENT', [car]: 'VEHICLE', [tractor]: 'MACHINE' };
  const answer = (p, b) => {
    if (p === base + 'list' && b.kind) return page(Object.entries(kinds).filter(([, k]) => k === b.kind && k !== 'VEHICLE').map(([id, k]) => ({ ...asset(id, 'ACTIVE'), kind: k, name: 'Equipamento ' + k })));
    if (p === base + 'list') return page([asset(car, 'ACTIVE'), { ...asset(plough, 'ACTIVE'), kind: 'IMPLEMENT', name: 'Arado' }]);
    if (p === base + plough + '/read') return { ...asset(plough, 'ACTIVE'), kind: 'IMPLEMENT', name: 'Arado' };
    if (p.startsWith(base + plough) && p.endsWith('/list')) return page([]);
    if (p.endsWith('/attach')) return { ...mode, asset_id: plough, attachment_id: link };
  };
  const { c, calls } = fixture(answer); await c.list(); await c.open(car);
  await c.attach(plough, '', op); assert.equal(writes(calls).length, 0);
  await c.findPairs(); assert.deepEqual(c.state.pairs.map(v => v.id), [plough]); assert.equal(calls.at(-1)[1].kind, 'IMPLEMENT');
  await c.attach(plough, '', op);
  assert.deepEqual(writes(calls), [[base + plough + '/attachments/attach', { schema_version: 1, operation_id: op, powered_asset_id: car }]]);
  const own = fixture(answer); await own.c.list(); await own.c.open(plough); await own.c.findPairs();
  assert.deepEqual(own.calls.filter(([, b]) => b.kind).map(([, b]) => b.kind), ['VEHICLE', 'MACHINE']);
  await own.c.attach(tractor, '2027-01-02T10:00:00.000Z', op);
  assert.deepEqual(writes(own.calls), [[base + plough + '/attachments/attach', { schema_version: 1, operation_id: op, powered_asset_id: tractor, valid_from: '2027-01-02T10:00:00.000Z' }]]);
});
test('an equipment outside this access has no name, an overlap is refused in words and a detach names the open vehicle', async () => {
  const { c, calls } = fixture((p, b) => {
    if (p === base + car + '/attachments/list') return page([joined(), joined({ attachment_id: uuid(24), implement_id: hidden, state: 'ENDED', valid_to: '2026-12-21T10:00:00Z', detach_reason: 'Troca' })]);
    if (p === base + plough + '/read') return { ...asset(plough, 'ACTIVE'), kind: 'IMPLEMENT', name: 'Arado' };
    if (p === base + hidden + '/read') throw new ApiError('denied');
    if (p.endsWith('/detach')) return { ...mode, asset_id: car, attachment_id: link };
  });
  await c.list(); await c.open(car);
  assert.equal(c.state.names[plough], 'Arado'); assert.equal(c.state.names[hidden], undefined); assert.equal(c.state.links[1].reason, 'Troca');
  await c.detach(uuid(24), '', op); assert.equal(writes(calls).length, 0);
  await c.detach(link, 'Fim do plantio', op);
  assert.deepEqual(writes(calls), [[base + car + '/attachments/' + link + '/detach', { schema_version: 1, operation_id: op, reason: 'Fim do plantio' }]]);
  for (const bad of [{ state: 'OPEN' }, { implement_id: hidden, powered_asset_id: tractor }, { valid_from: 'ontem' }, { implement_id: car }]) assert.throws(() => parseLink(joined(bad), car));
  const down = fixture(p => { if (p === base + car + '/attachments/list') throw new ApiError('unavailable'); });
  await down.c.list(); await down.c.open(car); assert.equal(down.c.state.item, null);
});
test('the unit and cost centre history is read only on request and names what this access sees', async () => {
  const unit = uuid(10), old = uuid(30), centre = uuid(31);
  const answer = (p, b) => p.endsWith('/unit-allocations/list') ? page([{ unit_id: unit, valid_from: '2026-06-01T00:00:00Z', recorded_at: '2026-06-01T00:00:00Z' }, { unit_id: old, valid_from: '2026-01-01T00:00:00Z', valid_to: '2026-06-01T00:00:00Z', recorded_at: '2026-01-01T00:00:00Z' }]) :
    p.endsWith('/cost-centre-allocations/list') ? page([{ cost_centre_id: centre, valid_from: '2026-06-01T00:00:00Z', recorded_at: '2026-06-01T00:00:00Z' }]) :
    p.endsWith('/places/list') && b.kind === 'UNIT' ? page([{ id: unit, name: 'Matriz', code: 'M1' }]) :
    p.endsWith('/transfers/list') ? page([]) :
    p.endsWith('/places/list') ? page([{ id: centre, name: 'Obras', code: 'CC1' }]) : undefined;
  const { c, calls } = fixture(answer); await c.list(); await c.open(car);
  assert.equal(calls.some(([p]) => p.includes('allocations')), false);
  await c.belongings();
  assert.deepEqual(c.state.belonging.units.map(v => [v.name, v.to]), [['', ''], ['', '2026-06-01T00:00:00Z']]);
  assert.equal(c.state.belonging.centres[0].name, ''); assert.equal(calls.some(([p]) => p.endsWith('/places/list')), false);
  const lead = fixture(answer, 'ACTIVE', { ...auth, permissions: [...auth.permissions, 'org.settings.read'] });
  await lead.c.list(); await lead.c.open(car); await lead.c.belongings(); assert.equal(lead.c.state.belonging.centres[0].name, 'Obras');
  assert.deepEqual(lead.c.state.belonging.units.map(v => v.name), ['Matriz', '']);
});
const north = uuid(40), south = uuid(41), works = uuid(42), gone = uuid(43), moved = uuid(44);
const place = (id, name) => ({ id, name, code: name.slice(0, 2).toUpperCase() });
const plan = (over = {}) => ({ transfer_id: moved, unit_id: south, effective_at: '2027-01-02T10:00:00Z', reason: 'Safra', state: 'SCHEDULED', recorded_at: '2026-12-22T10:00:00Z', ...over });
function yard(transfers = [], over = () => undefined, extra = ['org.settings.read']) {
  return fixture((p, b) => over(p, b) ?? (p.endsWith('/unit-allocations/list') ? page([{ unit_id: north, valid_from: '2026-06-01T00:00:00Z', recorded_at: '2026-06-01T00:00:00Z' }]) :
    p.endsWith('/cost-centre-allocations/list') ? page([{ cost_centre_id: gone, valid_from: '2026-06-01T00:00:00Z', recorded_at: '2026-06-01T00:00:00Z' }]) :
    p.endsWith('/transfers/list') ? page(transfers) :
    p.endsWith('/places/list') && b.kind === 'UNIT' ? page([place(north, 'Norte'), place(south, 'Sul')]) :
    p.endsWith('/places/list') ? page([place(works, 'Obras')]) :
    p.endsWith('/transfers/create') ? { ...mode, asset_id: car, transfer_id: b.operation_id, effective_at: '2026-12-22T10:00:00Z' } :
    p.endsWith('/cancel') && p.includes('/transfers/') ? { ...mode, asset_id: car, transfer_id: moved, effective_at: '2027-01-02T10:00:00Z' } : undefined), 'ACTIVE', { ...auth, permissions: [...auth.permissions, ...extra] });
}
test('B-BR-EMP-675: a transfer states the whole destination and the transfer the person saw', async () => {
  const { c, calls } = yard([plan({ transfer_id: uuid(45), state: 'CANCELLED', cancelled_at: '2026-12-22T09:00:00Z', cancel_reason: 'Engano' }), plan({ state: 'APPLIED', effective_at: '2026-06-01T00:00:00Z' })]);
  await c.list(); await c.open(car); assert.equal(c.movable, false);
  await c.move({ unit: south, centre: '', at: '', reason: 'Safra' }, op); assert.equal(writes(calls).length, 0);
  await c.belongings(); assert.deepEqual(c.place, { unit: north, centre: gone }); assert.equal(c.standing.id, moved);
  for (const bad of [{ unit: north, centre: gone }, { unit: south, centre: '', reason: '' }, { unit: south, centre: '', at: 'amanha' }, { unit: hidden, centre: '' }, { unit: south, centre: hidden }]) await c.move({ at: '', reason: 'Safra', ...bad }, op);
  assert.equal(writes(calls).length, 0);
  await c.move({ unit: south, centre: gone, at: '', reason: 'Safra' }, op);
  assert.deepEqual(writes(calls), [[base + car + '/transfers/create', { schema_version: 1, operation_id: op, unit_id: south, cost_centre_id: gone, reason: 'Safra', expected_transfer_id: moved }]]);
  assert.match(c.state.message, /transferido/); assert.ok(c.state.belonging);
});
test('B-BR-EMP-677: only the last scheduled transfer is undone, and a reader changes nothing', async () => {
  const { c, calls } = yard([plan(), plan({ transfer_id: uuid(46), state: 'SCHEDULED', effective_at: '2027-01-01T10:00:00Z' })]);
  await c.list(); await c.open(car); await c.belongings();
  await c.undoMove(uuid(46), op); assert.equal(writes(calls).length, 0);
  await c.undoMove(moved, op); assert.deepEqual(writes(calls), [[base + car + '/transfers/' + moved + '/cancel', { schema_version: 1, operation_id: op }]]);
  const reader = fixture(p => p.endsWith('/transfers/list') ? page([plan()]) : p.endsWith('allocations/list') ? page([]) : undefined, 'ACTIVE', { ...auth, permissions: ['fleet.asset.read'] });
  await reader.c.list(); await reader.c.open(car); await reader.c.belongings(); assert.equal(reader.c.movable, false);
  await reader.c.undoMove(moved, op); assert.equal(writes(reader.calls).length, 0);
  for (const bad of [{ state: 'DONE' }, { unit_id: '' }, { cost_centre_id: 'x' }, { state: 'CANCELLED' }, { cancelled_at: '2026-12-22T09:00:00Z' }, { reason: '' }]) assert.throws(() => parseMove(plan(bad)));
});
test('a vehicle that left the access of who moved it closes with the result said, and the command is not sent again', async () => {
  let sent = false;
  const { c, calls } = yard([], (p) => { if (p.endsWith('/transfers/create')) sent = true; else if (sent && p === base + car + '/read') throw new ApiError('denied'); });
  await c.list(); await c.open(car); await c.belongings(); await c.move({ unit: south, centre: '', at: '', reason: 'Safra' }, op);
  assert.equal(c.state.item, null); assert.match(c.state.message, /transferido.*fora do seu acesso/); assert.equal(c.retryable, false);
  assert.equal(c.state.items.some(v => v.id === car), false); assert.equal(writes(calls).length, 1);
});
const lessor = uuid(50), shop = uuid(51), past = uuid(52);
const names = [{ supplier_id: shop, name: 'Oficina', kinds: ['WORKSHOP'], archived: false }, { supplier_id: lessor, name: 'Locadora Sul', kinds: ['LESSOR'], archived: false }, { supplier_id: past, name: 'Antiga', kinds: ['LESSOR'], archived: true }];
const tenure = (over = {}) => ({ tenure_id: hold, kind: 'RENTED', supplier_id: lessor, supplier_name: 'Locadora Sul', starts_at: '2026-06-01T00:00:00Z', recorded_at: '2026-06-01T00:00:00Z', ...over });
function holding(periods, state = 'ACTIVE', authority = auth) {
  return fixture((p, b) => p.endsWith('/tenures/list') ? page(periods) : p.endsWith('/suppliers/names/list') ? { ...mode, ...page(names) } :
    p.endsWith('/tenures/change') ? { ...mode, asset_id: car, tenure_id: b.operation_id, starts_at: '2026-12-22T10:00:00Z' } : undefined, state, authority);
}
test('B-BR-EMP-683, 684: a change says from whom the vehicle is held and which period the person saw', async () => {
  const { c, calls } = holding([tenure({ contract_reference: '12/2026', expected_end: '2027-06-01' })]);
  await c.list(); await c.open(car); assert.equal(c.state.held, null); assert.equal(calls.some(([p]) => p.includes('tenures')), false);
  const fields = { kind: 'LEASED', supplier: lessor, contract: '', from: '', end: '' };
  await c.hold(fields, op); assert.equal(writes(calls).length, 0);
  await c.holdings(); assert.deepEqual(c.state.held.periods.map(v => [v.kind, v.supplier, v.contract, v.to, v.end]), [['RENTED', 'Locadora Sul', '12/2026', '', '2027-06-01']]);
  assert.deepEqual(c.state.held.suppliers.map(v => v.id), [shop, lessor]);
  for (const bad of [{ supplier: '' }, { supplier: past }, { kind: 'STOLEN' }, { contract: 'a'.repeat(81) }, { contract: 'a\nb' }, { from: 'ontem' }, { from: '2099-01-01T10:00:00.000Z' }, { end: '2027-02-30' }]) await c.hold({ ...fields, ...bad }, op);
  assert.equal(writes(calls).length, 0);
  await c.hold({ ...fields, contract: '7', end: '2028-01-31', from: '2026-07-01T10:00:00.000Z' }, op);
  await c.hold({ ...fields, kind: 'OWNED', contract: 'x', end: '2028-01-31' }, uuid(53));
  const sent = { schema_version: 1, expected_tenure_id: hold };
  assert.deepEqual(writes(calls), [
    [base + car + '/tenures/change', { ...sent, operation_id: op, kind: 'LEASED', supplier_id: lessor, contract_reference: '7', expected_end: '2028-01-31', starts_at: '2026-07-01T10:00:00.000Z' }],
    [base + car + '/tenures/change', { ...sent, operation_id: uuid(53), kind: 'OWNED' }]]);
  assert.match(c.state.message, /Posse registrada/); assert.ok(c.state.held);
});
test('B-BR-EMP-685: a reader and a sold vehicle show how it was held and offer no change', async () => {
  for (const [state, authority] of [['ACTIVE', { ...auth, permissions: ['fleet.asset.read'] }], ['DISPOSED', auth]]) {
    const { c, calls } = holding([], state, authority);
    await c.list(state); await c.open(car); await c.holdings(); assert.deepEqual(c.state.held, { periods: [], cursor: '', suppliers: [] });
    await c.hold({ kind: 'OWNED', supplier: '', contract: '', from: '', end: '' }, op);
    assert.equal(writes(calls).length, 0); assert.equal(calls.some(([p]) => p.includes('suppliers')), false);
  }
  assert.equal(parseTenure({ tenure_id: hold, kind: 'OWNED', starts_at: '2026-06-01T00:00:00Z' }).supplier, '');
  for (const bad of [{ kind: 'OWNED' }, { kind: 'X' }, { supplier_name: undefined }, { supplier_id: 'x' }, { starts_at: 'hoje' }, { expected_end: '2027-02-30' }, { expected_end: '2027-01-01T00:00:00Z' }]) assert.throws(() => parseTenure(tenure(bad)));
});

test('the fleet handoff rechecks the exact vehicle, rejects stale authority and never requires a first-page match', async () => {
  const { c, calls } = fixture();
  await c.fromFleet({ ...auth }, car);
  await c.fromFleet(auth, 'invalid');
  await c.open(car);
  assert.equal(calls.length, 0);
  await c.fromFleet(auth, car);
  assert.equal(c.state.item.id, car);
  assert.equal(c.state.bookings[0].id, booking);
  assert.ok(calls.every(([path]) => path.startsWith(base + car + '/')));
  assert.equal(writes(calls).length, 0);
  const changed = fixture(p => p.endsWith('/read') ? asset(draft, 'ACTIVE') : undefined);
  await changed.c.fromFleet(auth, car);
  assert.equal(changed.c.state.item, null);
  assert.ok(changed.c.state.message);
  let release;
  const slow = fixture(p => p.endsWith('/read') ? new Promise(resolve => { release = resolve; }) : undefined);
  const pending = slow.c.fromFleet(auth, car);
  await slow.c.fromFleet(auth, draft);
  assert.ok(slow.calls.every(([path]) => path.startsWith(base + car + '/')));
  slow.c.clear();
  release(asset(car, 'ACTIVE'));
  await pending;
  assert.equal(slow.c.state.item, null);
});
