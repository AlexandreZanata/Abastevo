import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { Meters } = await load('meters');

const org = uuid(1), asset = { id: uuid(2), name: 'Frota sintética' }, mid = uuid(3), old = uuid(4), replacement = uuid(5);
const base = '/v1/orgs/' + org + '/fleet/assets/' + asset.id + '/meters/' + mid + '/';
const auth = { accountId: uuid(6), organization: { id: org, membershipId: uuid(7), name: 'Empresa de teste' }, permissions: ['fleet.asset.read', 'meter.reading.correct'] };
const at = '2026-11-10T12:00:00Z', data = { data_mode: 'SYNTHETIC' };
const latest = { ...data, id: mid, asset_id: asset.id, segment_id: old, segments: 3, opening_reading_id: uuid(8),
  kind: 'ODOMETER', unit: 'm', label: 'Painel de teste', installed_at: '2026-09-01T12:00:00Z', modulus: '100000000' };
const reset = { change: 'RESET', at, before: '53000,123', after: '20' };
const replace = { change: 'REPLACE', at, final: '53100', opening: '0,1', label: 'Painel novo', modulus: '1000000' };
function result(body) {
  const swap = body.change === 'REPLACE';
  return { ...data, asset_id: asset.id, meter_id: mid, change: body.change, at, closed_segment_id: old, segments: swap ? 1 : 4,
    opened_segment_id: uuid(9), opening_reading_id: uuid(10), new_meter_id: swap ? replacement : null, opening_value: swap ? body.opening_value : body.after_value,
    closing_value: body.final_unknown ? null : swap ? body.final_value : body.before_value, closing_reading_id: swap && !body.final_unknown ? uuid(11) : null,
    implied_usage: body.final_unknown ? { status: 'INSUFFICIENT_DATA', reason: 'METER_GAP', value: null } : { status: 'OK', reason: null, value: '100000' },
    reevaluated: [], replayed: false };
}
async function client(handler = result, a = auth) {
  const writes = [], refreshed = [];
  const c = new Meters({ async privatePost(path, body) {
    if (path.endsWith('/latest')) return latest;
    if (path.endsWith('/readings/list')) return { ...data, items: [], next_cursor: '', evaluated_at: at };
    assert.equal(path, base + 'change'); writes.push(body); return handler(body);
  } }, () => {}, () => {}, async (id, message) => refreshed.push({ id, message }));
  c.open(a, asset, [latest]); await c.list(mid);
  return { c, writes, refreshed };
}

test('A reset uses the observed segment count and exact readings, with a complete declaration and no replacement fields', async () => {
  const { c, writes } = await client();
  await c.change(reset);
  assert.equal(writes.length, 1);
  assert.deepEqual(writes[0], { schema_version: 1, operation_id: writes[0].operation_id, revision: 3, change: 'RESET', kind: 'ODOMETER',
    occurred_at: new Date(at).toISOString(), entry_zone: Intl.DateTimeFormat().resolvedOptions().timeZone, device_offset_seconds: -new Date(at).getTimezoneOffset() * 60,
    before_value: '53000123', after_value: '20000' });
  assert.match(c.state.message, /100 km/);
});

test('A replacement with an explicitly unknown closing value preserves the data gap and refreshes the vehicle', async () => {
  const { c, writes, refreshed } = await client();
  await c.change({ ...replace, unknown: true, final: '' });
  assert.equal(writes[0].final_unknown, true); assert.equal('final_value' in writes[0], false);
  assert.equal(writes[0].modulus, '1000000000'); assert.equal(writes[0].opening_value, '100');
  assert.equal(refreshed[0].id, asset.id); assert.match(refreshed[0].message, /insuficientes/);
});

test('Replacement and reset refuse unobserved, mixed or imprecise values, disallow writes without authority and retry only the exact operation', async () => {
  const denied = await client(result, { ...auth, permissions: ['fleet.asset.read'] });
  await denied.c.change(reset); assert.equal(denied.writes.length, 0);
  let attempts = 0;
  const { c, writes, refreshed } = await client(body => { if (++attempts === 1) throw new ApiError('unavailable'); return result(body); });
  for (const command of [{ ...reset, at: '' }, { ...reset, before: '100000' }, { ...reset, after: '0,0001' }, { ...replace, label: '' },
    { ...replace, unknown: true }, { ...replace, final: '' }, { ...replace, opening: '5', modulus: '5' }]) await c.change(command);
  assert.equal(writes.length, 0);
  await c.change(replace); await c.change(reset); await c.retry();
  assert.equal(writes.length, 2); assert.deepEqual(writes[0], writes[1]); assert.equal(refreshed.length, 1);
});

test('Changing scope during replacement never opens a vehicle using the stale acknowledgement', async () => {
  const answer = deferred(), { c, writes, refreshed } = await client(() => answer.promise);
  const pending = c.change(replace); c.clear(); answer.resolve(result(writes[0])); await pending;
  assert.equal(refreshed.length, 0); assert.equal(c.state.authority, null);
  const api = new CompanyApi(() => assert.fail());
  await assert.rejects(api.privatePost(base + 'change', {}), e => e.kind === 'unauthenticated');
  for (const path of ['reset','replace','change?revision=1','change/']) await assert.rejects(api.privatePost(base + path, {}), e => e.kind === 'denied');
});
