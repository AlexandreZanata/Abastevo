import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { TripReviews, parseTrip, reading } = await load('tripreviews');

const org = uuid(1), other = uuid(2), trip = uuid(3), when = '2026-11-24T10:00:00Z';
const authority = (id = org, permissions = ['trip.trip.review', 'meter.reading.correct']) =>
  ({ accountId: uuid(4), organization: { id, name: 'Empresa de teste', membershipId: uuid(5) }, permissions });
const row = { trip_id: trip, asset_id: uuid(6), driver_employee_id: uuid(7), reporting_day: '2026-11-24', review_state: 'SUBMITTED', revision: 1 };
const data = { data_mode: 'SYNTHETIC' };
const page = { ...data, items: [{ ...row, submitted_at: when }], next_cursor: '' };
const entry = (sequence, kind, state, reason = '', revision = 1) => ({ sequence, kind, state, reason, revision, actor_membership_id: uuid(10 + sequence), recorded_at: when });
const submitted = { ...row, ...data, started_at: '2026-11-24T09:00:00Z', finished_at: when, operational_state: 'COMPLETED', closure: null,
  history: [entry(1, 'SUBMIT', 'SUBMITTED')], effective_revision: 0, effective_usage: null, amendments: [] };
const decided = (decision, state, reason = '') => ({ ...submitted, review_state: state,
  history: [...submitted.history, entry(2, 'OPEN', 'IN_REVIEW'), entry(3, decision, state, reason)] });
const approved = { ...decided('APPROVE', 'APPROVED'), effective_revision: 1,
  effective_usage: { status: 'MEASURED', kind: 'ODOMETER', distance: '290000', revision: 1, reason: null } };
const ack = { ...data, trip_id: trip, revision: 1, decision: 'APPROVE', reason: '', review_state: 'APPROVED', recorded_at: when, replayed: false };
const base = '/v1/orgs/' + org + '/trips/';
function client(handler, a = authority()) {
  const calls = [], resets = [];
  const controller = new TripReviews({ async privatePost(path, body, signal) {
    calls.push({ path, body, signal });
    return handler(path.slice(base.length), body, signal);
  } }, () => {}, message => resets.push(message));
  controller.select(a);
  return { controller, calls, resets };
}

test('B-BR-EMP-346 and 367: match the scoped target, decision history, closure and effective revision', () => {
  assert.equal(parseTrip(approved, trip).effective.distance, '290000');
  assert.equal(parseTrip(submitted, trip).review, 'SUBMITTED');
  const closed = { ...submitted, finished_at: null, closure: { closed_at: when, reason: 'Fim confirmado', missing_reading_reason: 'Sem leitura', closer_membership_id: uuid(81) } };
  assert.equal(parseTrip(closed, trip).closure.reason, 'Fim confirmado');
  for (const value of [{ ...approved, trip_id: uuid(45) }, { ...approved, effective_revision: 2 }, { ...approved, history: [] },
    { ...approved, operational_state: 'CANCELLED' }, { ...submitted, history: [entry(2, 'SUBMIT', 'SUBMITTED')] },
    { ...closed, finished_at: when }, { ...submitted, data_mode: 'REAL' }, { ...submitted, revision: 2 }]) {
    assert.throws(() => parseTrip(value, trip));
  }
});

test('B-BR-EMP-346: the queue is explicit, scoped and paged. Never fetch with missing authority or follow a stale response', async () => {
  const delayed = deferred();
  const { controller: c, calls } = client(() => delayed.promise, authority(org, []));
  await c.list();
  await c.open(trip);
  assert.equal(calls.length, 0);
  c.select(authority());
  assert.equal(calls.length, 0);
  const read = c.list();
  assert.equal(calls[0].path, base + 'review/list');
  c.select(authority(other));
  assert.ok(calls[0].signal.aborted);
  delayed.resolve(page);
  await read;
  assert.deepEqual(c.state.items, []);
  assert.equal(c.state.detail, null);
  assert.equal(c.state.authority.organization.id, other);
  const { controller: paged, calls: requests } = client((_, body) => body.cursor ? { ...page, items: [] } : { ...page, next_cursor: 'sealed' });
  await paged.list();
  await paged.list(true);
  assert.equal(requests[1].body.cursor, 'sealed');
  assert.deepEqual(paged.state.items, []);
});

test('BUC-EMP-173: return and rejection require a reason, then a server read shows the recorded decision and keeps history', async () => {
  for (const [decision, state] of [['RETURN', 'RETURNED'], ['REJECT', 'REJECTED']]) {
    const reason = 'Corrigir a parada';
    let done = false;
    const { controller: c, calls } = client(path => {
      if (path === trip + '/review/decide') { done = true; return { ...ack, decision, review_state: state, reason }; }
      return done ? decided(decision, state, reason) : submitted;
    });
    await c.open(trip);
    for (const text of ['', '   ', 'x\n', 'x'.repeat(281)]) await c.decide(decision, text);
    assert.equal(calls.length, 1);
    await c.decide(decision, reason);
    assert.equal(calls[1].body.reason, reason);
    assert.equal(calls[1].body.revision, 1);
    assert.equal(calls[1].body.decision, decision);
    assert.equal(c.state.detail.review, state);
    assert.equal(c.state.detail.history.length, 3);
    assert.equal(c.state.detail.history[2].reason, reason);
    await c.decide('APPROVE', '');
    assert.equal(calls.length, 3);
  }
});

test('B-BR-EMP-345: ignore double click and retry an ambiguous write only as the original operation', async () => {
  const reply = deferred();
  let writes = 0;
  const { controller: c, calls } = client(path => {
    if (path.endsWith('/decide')) return ++writes === 1 ? reply.promise : { ...ack, replayed: true };
    return writes === 2 ? approved : submitted;
  });
  await c.open(trip);
  const writing = c.decide('APPROVE', '');
  await c.decide('REJECT', 'Outro motivo');
  reply.resolve({ ...ack, trip_id: uuid(9) });
  await writing;
  await c.decide('REJECT', 'Outro motivo');
  assert.equal(writes, 1);
  assert.equal(c.state.detail.review, 'SUBMITTED');
  await c.retry();
  assert.deepEqual(calls[2].body, calls[1].body);
  assert.match(calls[1].body.operation_id, /^[a-f0-9-]{36}$/);
  assert.equal(c.state.detail.review, 'APPROVED');
  assert.equal(writes, 2);
});

test('After an acknowledged decision retry only the failed read; conflict also re-reads and never retries a command', async () => {
  for (const conflict of [true, false]) {
    let reads = 0, writes = 0;
    const { controller: c } = client(path => {
      if (path.endsWith('/decide')) {
        writes++;
        if (conflict) throw new ApiError('conflict', 'CONFLICT');
        return ack;
      }
      if (++reads === 2) throw new ApiError('unavailable');
      return reads > 1 ? approved : submitted;
    });
    await c.open(trip);
    await c.decide('APPROVE', '');
    assert.equal(c.state.detail, null);
    await c.retry();
    assert.equal(c.state.detail.review, 'APPROVED');
    assert.equal(writes, 1);
    if (conflict) assert.match(c.state.message, /outra pessoa|mudou/);
  }
});

test('B-BR-EMP-345: self-approval and locked period are final, authority loss removes all private state', async () => {
  for (const [code, warning] of [['SELF_APPROVAL', /outra pessoa/], ['PERIOD_LOCKED', /fechado/]]) {
    const { controller: c } = client(path => { if (path.endsWith('/decide')) throw new ApiError('conflict', code); return submitted; });
    await c.open(trip);
    await c.decide('APPROVE', '');
    assert.equal(c.retryable, false);
    assert.match(c.state.message, warning);
  }
  for (const refusal of ['denied', 'fresh', 'unauthenticated']) {
    const { controller: c, resets } = client(path => {
      if (path.endsWith('/decide')) throw new ApiError(refusal);
      return path === 'review/list' ? page : submitted;
    });
    await c.list();
    await c.open(trip);
    await c.decide('APPROVE', '');
    assert.deepEqual(c.state.items, []);
    assert.equal(c.state.detail, null);
    assert.equal(c.retryable, false);
    assert.equal(resets.length, refusal === 'denied' ? 0 : 1);
  }
});

test('BUC-EMP-184: an amendment proposes exact metres, requires fresh correction rights and retains the prior effective revision', async () => {
  assert.deepEqual(reading('ODOMETER', '184600,001'), { kind: 'ODOMETER', value: '184600001' });
  assert.deepEqual(reading('HOUR_METER', '2,50'), { kind: 'HOUR_METER', value: '9000' });
  for (const invalid of ['-1', '1e3', '0,0001', '1.000,00', '1000000001']) assert.throws(() => reading('ODOMETER', invalid));
  const reason = 'Corrigir leitura final';
  const change = { revision: 2, base_revision: 1, intent: 'AMEND', review_state: 'SUBMITTED', recorded_at: when };
  const proposed = { ...approved, revision: 2, review_state: 'SUBMITTED', history: [...approved.history, entry(4, 'AMEND', 'SUBMITTED', reason, 2)],
    amendments: [{ ...change, reason, author_membership_id: uuid(14), start_reading: null,
      end_reading: { meter_id: uuid(33), reading_id: uuid(34), new_reading_id: uuid(35), from: '184610000', to: '184600000' },
      usage: { ...approved.effective_usage, revision: 2, distance: '280000' } }] };
  let sent = false;
  const { controller: c, calls } = client(path => {
    if (path.endsWith('/propose')) { sent = true; return { ...data, ...change, trip_id: trip, replayed: false }; }
    return sent ? proposed : approved;
  }, authority(org, ['trip.trip.review']));
  await c.open(trip);
  await c.amend('ODOMETER', '', '184600', reason);
  assert.equal(sent, false);
  c.select(authority());
  await c.open(trip);
  await c.amend('ODOMETER', '', '184600', reason);
  assert.equal(calls[2].path, base + trip + '/amendments/propose');
  assert.deepEqual(calls[2].body.end_reading, { kind: 'ODOMETER', value: '184600000' });
  assert.equal(c.state.detail.effective.distance, '290000');
  assert.equal(c.state.detail.amendments[0].usage.distance, '280000');
});

test('Transport admits only the four review routes before requiring a session', async () => {
  for (const path of ['review/list', trip + '/review/read', trip + '/review/decide', trip + '/amendments/propose']) {
    await assert.rejects(new CompanyApi(() => assert.fail()).privatePost(base + path, {}), e => e.kind === 'unauthenticated');
  }
  for (const path of [trip + '/review/delete', trip + '/review/decide?yes', trip + '/amendments/edit', 'review/list/', 'mine/list']) {
    await assert.rejects(new CompanyApi(() => assert.fail()).privatePost(base + path, {}), e => e.kind === 'denied');
  }
});
