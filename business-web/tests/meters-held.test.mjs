import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { HeldReadings, parseHeld } = await load('heldreadings');
const at = '2026-11-10T12:00:00Z', id = uuid(5), operation = uuid(6), digest = 'sha256:' + 'a'.repeat(64);
const org = uuid(7), base = '/v1/orgs/' + org + '/sync/reviews/meter-readings/';
const auth = { accountId: uuid(8), organization: { id: org, membershipId: uuid(9), name: 'Empresa sintética' }, permissions: ['meter.reading.correct'] };
const view = { review_item_id: id, operation_id: operation, payload_digest: digest, author_account_id: uuid(10), author_membership_id: uuid(11),
  author_employee_id: uuid(12), enrollment_id: uuid(13), received_at: at, expires_at: '2027-02-07T12:00:00Z', state: 'OPEN', code: 'PERMISSION_CHANGED',
  revision: 1, resolution: null, fact: { operation_id: operation, reading_id: uuid(14), asset_id: uuid(15), meter_id: uuid(16),
    segment_id: uuid(17), kind: 'ODOMETER', value: '53100000', occurred_at: at, entry_zone: 'UTC', device_offset_seconds: 0,
    origin: 'STANDALONE', method: 'TYPED' } };
function resolution(body) {
  const accept = body.decision === 'ACCEPT';
  return { schema_version: 1, operation_id: operation, payload_digest: digest, review_item_id: id, resolution_id: body.operation_id,
    review_revision: 2, reason: body.reason, resolved_at: at, outcome: accept ? 'ACCEPTED' : 'REFUSED', entity_revision: accept ? 1 : null };
}
function client(handler = () => undefined, initial = view) {
  let item = initial;
  const calls = [];
  const c = new HeldReadings({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length);
    calls.push({ tail, body, signal });
    const answer = handler(tail, body);
    if (answer !== undefined) return answer;
    if (tail === 'list') return { items: [item], next_cursor: '' };
    if (tail === id + '/read') return item;
    const result = resolution(body);
    item = { ...item, revision: 2, resolution: result, state: 'RESOLVED_' + result.outcome };
    return { resolution: result, replayed: false, data_mode: 'SYNTHETIC' };
  } }, () => {}, () => {});
  c.select(auth);
  return { c, calls };
}

test('Held readings are distinct from suspect readings. No editable fact or device credentials are retained', () => {
  const parsed = parseHeld(view, auth);
  assert.equal(parsed.value, '53100000');
  assert.equal(JSON.stringify(parsed).includes(view.enrollment_id), false);
  assert.equal(JSON.stringify(parsed).includes(view.author_account_id), false);
  for (const patch of [{ code: 'UNKNOWN' }, { revision: 2 }, { fact: { ...view.fact, operation_id: id } },
    { fact: { ...view.fact, value: '0.123' } }, { state: 'RESOLVED_ACCEPTED' }, { payload_digest: 'bad' },
    { state: 'RESOLVED_REFUSED', revision: 2, resolution: resolution({ decision: 'ACCEPT', operation_id: id, reason: '' }) }]) {
    assert.throws(() => parseHeld({ ...view, ...patch }, auth));
  }
});

test('Refusing a held fact needs a reason. Only the unmodified original operation can be accepted', async () => {
  for (const decision of ['ACCEPT','REFUSE']) {
    const { c, calls } = client();
    await c.list(); assert.deepEqual(calls[0].body, { state: 'OPEN', limit: 20 });
    await c.open(id); await c.resolve('REFUSE', '  '); assert.equal(calls.length, 2);
    const reason = decision === 'REFUSE' ? '  Dados incorretos  ' : '';
    await c.resolve(decision, reason);
    assert.equal(calls[2].tail, id + '/resolve');
    assert.deepEqual(calls[2].body, { schema_version: 1, operation_id: calls[2].body.operation_id, revision: 1, decision, reason });
    assert.equal(c.state.detail.state, decision === 'ACCEPT' ? 'RESOLVED_ACCEPTED' : 'RESOLVED_REFUSED');
    assert.equal(c.state.detail.resolution.reason, reason); assert.equal(c.state.items.length, 0);
  }
});

test('Neither self-review, a resolved fact nor the absence of meter correction authority can resolve an operation', async () => {
  for (const patch of [{ author_membership_id: auth.organization.membershipId }, { author_account_id: auth.accountId }, { state: 'RESOLVED_ACCEPTED', revision: 2, resolution: resolution({ decision: 'ACCEPT', reason: '', operation_id: uuid(80) }) }]) {
    const { c, calls } = client(undefined, { ...view, ...patch });
    await c.list(''); await c.open(id); await c.resolve('ACCEPT', ''); await c.resolve('REFUSE', 'Razão');
    assert.equal(calls.length, 2);
    c.select({ ...auth, permissions: ['fleet.asset.read'] }); await c.list(); assert.equal(calls.length, 2);
  }
});

test('Resolve acknowledgement must match the item, digest and operation. An ambiguous response retries the captured decision', async () => {
  let attempt = 0;
  const { c, calls } = client((tail, body) => {
    if (!tail.endsWith('/resolve')) return;
    if (++attempt === 1) return { ...view, data_mode: 'SYNTHETIC', resolution: { ...resolution(body), payload_digest: 'sha256:' + 'b'.repeat(64) }, replayed: true };
    if (attempt === 2) throw new ApiError('unavailable');
  });
  await c.list(); await c.open(id); await c.resolve('ACCEPT', '');
  assert.ok(c.retryable); await c.retry(); await c.retry();
  assert.deepEqual(calls[2].body, calls[3].body); assert.deepEqual(calls[3].body, calls[4].body);
  assert.equal(c.state.detail.state, 'RESOLVED_ACCEPTED');
});

test('A late response cannot restore held data. Only the three review routes reach company session checks', async () => {
  const answer = deferred(), { c, calls } = client(() => answer.promise);
  const pending = c.list(); c.clear(); answer.resolve({ items: [view], next_cursor: '' }); await pending;
  assert.ok(calls[0].signal.aborted); assert.equal(c.state.items.length, 0);
  const api = new CompanyApi(() => assert.fail());
  for (const tail of ['list', id + '/read', id + '/resolve']) await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'unauthenticated');
  for (const tail of ['resolve', id + '/decide', id + '/change', id + '/resolve?accepted=true']) await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'denied');
});
