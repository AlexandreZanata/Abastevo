import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { effect, Meters, parseReading, choices, formatMeter, baseValue } = await load('meters');

const org = uuid(1), asset = { id: uuid(2), name: 'Caminhão sintético' };
const meter = { id: uuid(3), label: 'Painel', kind: 'ODOMETER' }, at = '2026-11-26T09:15:00Z';
const authority = (permissions = ['fleet.asset.read', 'meter.reading.correct'], id = org) =>
  ({ accountId: uuid(6), organization: { id, membershipId: uuid(7), name: 'Empresa sintética' }, permissions });
const base = '/v1/orgs/' + org + '/fleet/assets/' + asset.id + '/meters/' + meter.id + '/';
const data = { data_mode: 'SYNTHETIC' };
const anchor = { id: uuid(8), value: '53000000', state: 'VALID', occurred_at: at, received_at: at, entry_zone: 'UTC',
  device_offset_seconds: 0, origin: 'METER_INSTALLATION', author_membership_id: uuid(9), operation_id: uuid(10),
  method: 'TYPED', capture: { kind: 'WEB_SESSION', id: uuid(11) } };
const latest = { ...data, ...meter, unit: 'm', asset_id: asset.id, installed_at: at, segments: 1, opening_reading_id: anchor.id, segment_id: uuid(12), latest: anchor };
const history = { ...anchor, revision: 0, recorded_state: 'VALID', flags: [], retroactive: false, supersedes: null, superseded_by: null, reason: null, previous_valid: null, next_valid: null };
const suspect = { ...history, id: uuid(13), value: '50000000', state: 'SUSPECT', recorded_state: 'SUSPECT', revision: 1,
  origin: 'FUELING', flags: ['READING_BELOW_PREVIOUS'], previous_valid: { id: anchor.id, value: anchor.value, occurred_at: at }, previous_reading_id: anchor.id, next_reading_id: null };
const valid = { ...suspect, state: 'VALID', revision: 2, flags: [], reason: 'Conferido' };
const page = (items = [history, suspect], next_cursor = '') => ({ ...data, items, next_cursor, evaluated_at: at });
const reason = 'Valor conferido';
const ack = (decision, id = suspect.id, revision = 2) => ({ ...data, asset_id: asset.id, meter_id: meter.id, decision, replayed: false,
  reading: { reading_id: id, revision, flags: [], state: decision.startsWith('CONFIRM') ? 'VALID' : 'VOIDED' },
  replacement: decision === 'SUPERSEDE' ? { reading_id: uuid(14), state: 'VALID', revision: 1, flags: [] } : null, reevaluated: [] });
function client(handler = () => undefined, a = authority()) {
  const calls = [], lost = [];
  const c = new Meters({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length); calls.push({ tail, body, signal });
    return handler(tail, body) ?? (tail === 'latest' ? latest : tail.endsWith('decide') ? ack(body.decision) : page());
  } }, () => {}, message => lost.push(message));
  c.open(a, asset, [meter]);
  return { c, calls, lost };
}

test('Meter inputs preserve metres and seconds without rounding, exponential syntax, or assuming a decimal hour is a minute', () => {
  assert.equal(baseValue('ODOMETER', '53100,005'), '53100005');
  assert.equal(baseValue('HOUR_METER', '1,25'), '4500');
  assert.equal(baseValue('HOUR_METER', '1:15:04'), '4504');
  assert.match(formatMeter('HOUR_METER', '4504'), /1 h 15 min 4 s/);
  for (const [kind, input] of [['ODOMETER', '1,0001'], ['ODOMETER', '1e3'], ['HOUR_METER', '0.001'], ['HOUR_METER', '1:60:00'],
    ['HOUR_METER', '1000001'], ['ODOMETER', '-1']]) assert.throws(() => baseValue(kind, input));
});

test('Meter history rejects malformed values, flags, cross-asset latest readings and repeated cursors', async () => {
  for (const patch of [{ value: 123 }, { revision: -1 }, { flags: ['UNKNOWN'] }, { flags: [] }, { recorded_state: 'REJECTED' }, { capture: {} }, { previous_valid: undefined }, { next_valid: { id: suspect.id, value: '1', occurred_at: at } }, { next_valid: { id: uuid(44), value: '-1', occurred_at: at } }]) {
    assert.throws(() => parseReading({ ...suspect, ...patch }, meter.kind));
  }
  for (const patch of [{ asset_id: uuid(30) }, { id: uuid(31) }, { unit: 's' }, { segments: 0 }, { opening_reading_id: '' }, { kind: 'HOUR_METER' }]) {
    const { c } = client(tail => tail === 'latest' ? { ...latest, ...patch } : undefined);
    await c.list(meter.id); assert.equal(c.state.phase, 'failed'); assert.equal(c.state.items.length, 0);
  }
  const cursor = client(tail => tail === 'readings/list' ? page([history], 'fixed') : undefined);
  await cursor.c.list(meter.id, 'VALID'); await cursor.c.list(meter.id, 'VALID', true);
  assert.equal(cursor.c.state.phase, 'failed'); assert.equal(cursor.calls.at(-1).body.cursor, 'fixed');
});

test('History requires fleet read, suspect neighbours and decisions require independent correction access', async () => {
  const { c, calls } = client(undefined, authority(['meter.reading.correct']));
  await c.list(meter.id); assert.equal(calls.length, 0);
  c.open(authority(['fleet.asset.read']), asset, [meter]);
  await c.list(uuid(55)); await c.list(meter.id, 'QUEUE'); assert.equal(calls.length, 0);
  await c.list(meter.id); await c.decide(suspect.id, 'VOID', reason);
  assert.equal(calls.length, 2); assert.equal(c.state.items.length, 2);
  assert.doesNotMatch(JSON.stringify(c.state.items), new RegExp(anchor.capture.id));
});

test('Only eligible flags allow confirmation and neither anchors nor voided readings can be changed', async () => {
  assert.deepEqual(choices(parseReading(history, meter.kind), latest), []);
  assert.deepEqual(choices(parseReading({ ...valid, state: 'VOIDED' }, meter.kind), latest), []);
  const marked = flags => parseReading({ ...suspect, flags }, meter.kind);
  assert.ok(!choices(marked(['READING_ABOVE_NEXT']), latest).includes('CONFIRM'));
  assert.ok(!choices(marked(['READING_BELOW_PREVIOUS','FUTURE_INSTANT']), latest).includes('CONFIRM'));
  assert.ok(choices(marked(['IMPLAUSIBLE_RATE', 'FUTURE_INSTANT']), latest).includes('CONFIRM'));
  assert.ok(!choices(marked(['POSSIBLE_ROLLOVER']), latest).includes('CONFIRM_ROLLOVER'));
  assert.ok(choices(marked(['POSSIBLE_ROLLOVER']), { ...latest, modulus: '100000000' }).includes('CONFIRM_ROLLOVER'));
  const { c, calls } = client();
  await c.list(meter.id);
  await c.decide(suspect.id, 'CONFIRM', reason); await c.decide(suspect.id, 'VOID', ' ');
  await c.decide(anchor.id, 'VOID', reason); await c.decide(suspect.id, 'SUPERSEDE', reason, '1,0001');
  assert.equal(calls.length, 2);
});

test('Supersession pins the reason, exact base units and revision, retries the same command and reloads the series', async () => {
  let once = true;
  const { c, calls } = client(tail => {
    if (tail === 'readings/suspect/list') return page(once ? [suspect] : []);
    if (tail.endsWith('/decide') && once) { once = false; throw new ApiError('unavailable'); }
  });
  await c.list(meter.id, 'QUEUE');
  assert.equal(c.state.items[0].previous.id, anchor.id);
  await c.decide(suspect.id, 'SUPERSEDE', reason, '53100,005');
  assert.equal(c.retryable, true);
  await c.decide(suspect.id, 'VOID', 'alterado'); await c.retry();
  const changes = calls.filter(x => x.body.operation_id);
  assert.equal(changes.length, 2); assert.deepEqual(changes[0].body, changes[1].body);
  assert.equal(changes[0].tail, 'readings/' + suspect.id + '/decide');
  assert.deepEqual(changes[0].body, { schema_version: 1, revision: 1, operation_id: changes[0].body.operation_id, decision: 'SUPERSEDE',
    reason, kind: 'ODOMETER', value: '53100005' });
  assert.equal(c.state.phase, 'ready'); assert.equal(c.state.items.length, 0);
});

test('A revision of zero is valid. Approval locks and conflicts never replay a stale operation', async () => {
  const zero = { ...valid, revision: 0, recorded_state: 'VALID', reason: null };
  const { c, calls } = client(tail => {
    if (tail === 'readings/list') return page([zero]);
    if (tail.endsWith('/decide')) throw new ApiError('conflict', 'AMENDMENT_REQUIRED');
  });
  await c.list(meter.id); await c.decide(zero.id, 'VOID', reason); await c.retry();
  assert.equal(calls[2].body.revision, 0); assert.match(c.state.message, /aprovado/);
  assert.equal(calls.filter(x => x.body.operation_id).length, 1);
});

test('A suspect reading of a closed period is still decided, inside the limits of that period', async () => {
  const closed = { id: uuid(60), opened_at: at, closed_at: '2026-11-28T09:15:00Z', change: 'RESET', closing_value: '60000000' };
  const waiting = { ...suspect, value: '61000000', flags: ['IMPLAUSIBLE_RATE'], segment: closed };
  const row = parseReading(waiting, meter.kind), view = { ...latest, kind: meter.kind };
  assert.deepEqual(row.period, { id: closed.id, from: at, closed: { at: closed.closed_at, change: 'RESET', value: '60000000' } });
  assert.deepEqual(choices(row, view), ['SUPERSEDE', 'VOID']);
  assert.match(effect(row, view, 'SUPERSEDE', '60000,001'), /encerramento do período e continuará suspeito/);
  assert.match(effect(row, view, 'SUPERSEDE', '59000'), /6\.000 km desde a anterior · 1\.000 km até o encerramento\.$/);
  assert.ok(choices(parseReading({ ...waiting, value: '59000000' }, meter.kind), view).includes('CONFIRM'));
  assert.deepEqual(choices(parseReading({ ...valid, segment: closed }, meter.kind), view), []);
  assert.ok(!choices(parseReading({ ...waiting, flags: ['POSSIBLE_ROLLOVER'] }, meter.kind), { ...view, modulus: '100000000' }).includes('CONFIRM_ROLLOVER'));
  assert.equal(parseReading({ ...suspect, segment: { ...closed, closed_at: null, change: null, closing_value: null } }, meter.kind).period.closed, null);
  for (const patch of [{ change: 'UNKNOWN' }, { closed_at: null }, { closing_value: '-1' }, { id: '' }])
    assert.throws(() => parseReading({ ...suspect, segment: { ...closed, ...patch } }, meter.kind));
});

test('The history of a removed meter describes the meter itself and keeps its suspect readings', async () => {
  const removed = { ...latest, removed_at: '2026-11-28T09:15:00Z' };
  const period = { id: latest.segment_id, opened_at: at, closed_at: removed.removed_at, change: 'REPLACE', closing_value: null };
  const { c, calls } = client(tail => tail === 'latest' ? assert.fail('a removed meter has no current value')
    : tail.endsWith('/decide') ? undefined : { ...page([{ ...suspect, segment: period }]), meter: removed });
  c.open(authority(), asset, [{ ...meter, removed_at: removed.removed_at }]);
  await c.list(meter.id, 'QUEUE');
  assert.equal(c.state.phase, 'ready'); assert.equal(c.state.latest.removed, removed.removed_at);
  await c.decide(suspect.id, 'VOID', reason);
  assert.deepEqual(calls.map(x => x.tail), ['readings/suspect/list', 'readings/' + suspect.id + '/decide', 'readings/suspect/list']);
  await c.change({ change: 'RESET', at: '2026-11-29T09:15', before: '1', after: '0' });
  assert.equal(calls.length, 3);
});

test('Changing vehicles cancels pending reads and proof loss clears private readings', async () => {
  const answer = deferred();
  const { c, calls } = client(() => answer.promise);
  const pending = c.list(meter.id); c.open(authority(), { ...asset, id: uuid(50) }, []); answer.resolve(latest); await pending;
  assert.ok(calls[0].signal.aborted); assert.equal(c.state.items.length, 0); assert.equal(c.state.latest, null);
  const fresh = client(() => { throw new ApiError('fresh'); });
  await fresh.c.list(meter.id); assert.equal(fresh.lost.length, 1); assert.equal(fresh.c.state.authority, null);
});

test('Only the required latest, history, suspect and decision paths are admitted by company transport', async () => {
  const api = new CompanyApi(() => assert.fail());
  for (const tail of ['latest', 'readings/list', 'readings/suspect/list', 'readings/' + suspect.id + '/decide']) {
    await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'unauthenticated');
  }
  for (const tail of ['latest/', 'readings/delete', 'readings/suspect/decide', 'readings/' + suspect.id + '/decide?rev=1', 'readings/' + suspect.id + '/write']) {
    await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'denied');
  }
});

test('Rollover needs the observed flag and modulus and reports the server-calculated usage of a new segment', async () => {
  const rollover = { ...suspect, value: '120000', flags: ['POSSIBLE_ROLLOVER'] };
  let changed = false;
  const { c, calls } = client((tail, body) => {
    if (tail === 'latest') return { ...latest, modulus: '100000000', ...(changed && { segments: 2, segment_id: uuid(43), opening_reading_id: suspect.id }) };
    if (tail === 'readings/suspect/list') return page(changed ? [] : [rollover]);
    if (tail.endsWith('/decide')) {
      changed = true;
      return { ...ack(body.decision), boundary: { meter_id: meter.id, closed_segment_id: latest.segment_id, opened_segment_id: uuid(43),
        opening_reading_id: suspect.id, change: 'ROLLOVER', implied_usage: { status: 'OK', value: '170000' } } };
    }
  });
  await c.list(meter.id, 'QUEUE'); await c.decide(suspect.id, 'CONFIRM_ROLLOVER', reason);
  assert.equal(calls[2].body.decision, 'CONFIRM_ROLLOVER'); assert.equal(c.state.latest.segments, 2);
  assert.match(c.state.message, /170 km/);
});

test('B-BR-EMP-699: the effect of a decision is stated between the valid neighbours before it is sent', () => {
  const own = { kind: 'ODOMETER' }, near = (id, value) => ({ id: uuid(id), value, at });
  const both = { value: '50000000', previous: near(8, '53000000'), next: near(9, '54000000') };
  assert.equal(effect(both, own, 'SUPERSEDE', '53400'), 'Uso calculado · 400 km desde a anterior · 600 km até a seguinte.');
  assert.match(effect(both, own, 'SUPERSEDE', '52999'), /abaixo da leitura anterior/); assert.match(effect(both, own, 'SUPERSEDE', '54001'), /acima da leitura seguinte/);
  assert.match(effect(both, own, 'SUPERSEDE', '1e3'), /Confira o valor/); assert.equal(effect(both, own, 'SUPERSEDE', ''), ''); assert.equal(effect(both, own, '', '1'), '');
  assert.match(effect(both, own, 'VOID', ''), /entre a anterior e a seguinte é 1\.000 km/); assert.match(effect({ ...both, next: null }, own, 'VOID', ''), /sem uso calculado/);
  assert.match(effect(both, own, 'CONFIRM', ''), /abaixo da leitura anterior/); assert.match(effect({ ...both, next: null }, own, 'CONFIRM_ROLLOVER', ''), /voltou a zero/);
});
test('a decision refused because the row changed reloads it and says so once', async () => {
  let refused = false;
  const { c } = client(tail => { if (tail.endsWith('decide') && !refused) { refused = true; throw new ApiError('conflict', 'READING_ALREADY_SUPERSEDED'); } });
  await c.list(meter.id); await c.decide(suspect.id, 'VOID', reason);
  assert.equal(c.state.phase, 'ready'); assert.equal(c.state.changed, true); assert.match(c.state.message, /mudou/); assert.equal(c.state.items.length, 2);
  await c.decide(suspect.id, 'VOID', reason); assert.equal(c.state.changed, false); assert.match(c.state.message, /Decisão registrada/);
});
