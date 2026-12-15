import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { FuelReviews, parseFuel } = await load('fuelreviews');
const { CompanyApi, ApiError } = await load('api');
const org = uuid(10), id = uuid(11), receipt = uuid(12), at = '2026-11-24T10:00:00Z';
const authority = (permissions = ['fuel.fueling.review']) => ({ accountId: uuid(1), organization: { id: org, membershipId: uuid(2), name: 'Empresa de teste' }, permissions });
const row = { fueling_id: id, asset_id: uuid(7), product: 'DIESEL_S10', unit: 'L', quantity: '150000', paid_centavos: '97350', reporting_day: '2026-11-24', state: 'SUBMITTED', sequence: 1 };
const entry = (sequence, kind, state, reason = '', warning_notes = {}, fuel_entered_tank = null) => ({ sequence, kind, state, reason, recorded_at: at, warning_notes, fuel_entered_tank });
const first = { ...row, history: [entry(1, 'SUBMIT', 'SUBMITTED')], warnings: [], suspected_duplicate: false,
  attachments: [{ document_id: receipt, storage_state: 'STORED' }, { document_id: uuid(20), storage_state: 'UPLOADING' }] };
const current = { ...first, sequence: 2, state: 'IN_REVIEW', history: [...first.history, entry(2, 'OPEN', 'IN_REVIEW')] };
const base = '/v1/orgs/' + org + '/fuelings/';
function client(view, permissions, content = () => assert.fail('no private read expected')) {
  const calls = [];
  const c = new FuelReviews({
    privateContent: content,
    async privatePost(path, body) {
      calls.push({ path, body });
      if (path === base + 'review/list') return { items: [row], next_cursor: '', data_mode: 'SYNTHETIC' };
      if (path === base + id + '/review/read') return view;
      assert.equal(path, base + id + '/review/decide');
      assert.equal(body.revision, view.sequence);
      const state = { OPEN: 'IN_REVIEW', APPROVE: 'APPROVED', REJECT: 'REJECTED', RETURN: 'RETURNED' }[body.decision];
      const sequence = view.sequence + 1;
      const step = entry(sequence, body.decision, state, body.reason, body.warning_notes, body.fuel_entered_tank);
      view = { ...view, sequence, state, history: [...view.history, step] };
      return { state, sequence, replayed: false };
    }
  }, () => {}, () => {});
  c.select(authority(permissions));
  return { c, calls };
}

test('EMP-FUEL-012: keep exact amounts and only audited attachment references; reject inconsistent response data', () => {
  const value = parseFuel({ ...first, content_base64: 'not-public' }, id);
  assert.equal(value.paid, '97350');
  assert.equal(value.quantity, '150000');
  assert.doesNotMatch(JSON.stringify(value), /not-public/);
  for (const patch of [{ fueling_id: uuid(50) }, { state: 'APPROVED' }, { sequence: 2 }, { history: [] }, { unit: 'M3' },
    { quantity: '0' }, { quantity: '0.5' }, { paid_centavos: 12 }, { paid_centavos: '1000000000001' }, { warnings: ['UNKNOWN'] },
    { attachments: [{ document_id: 'bad', storage_state: 'STORED' }] }]) assert.throws(() => parseFuel({ ...first, ...patch }, id));
});

test('A submitted fueling needs an explicit review opening, then a decision using the new sequence and notes per warning', async () => {
  const { c, calls } = client({ ...first, warnings: ['ARITHMETIC_MISMATCH', 'PRODUCT_NOT_ACCEPTED'] });
  await c.list(false, true);
  assert.deepEqual(calls[0].body, { limit: 20, history: true });
  await c.open(id);
  await c.decide('APPROVE', '');
  assert.equal(calls.length, 2);
  await c.decide('OPEN', '');
  assert.equal(c.state.detail.review, 'IN_REVIEW');
  await c.decide('APPROVE', '', { ARITHMETIC_MISMATCH: 'Conferido' });
  assert.equal(calls.length, 4);
  const notes = { ARITHMETIC_MISMATCH: 'Comprovante conferido', PRODUCT_NOT_ACCEPTED: 'Frota confirmou o produto' };
  await c.decide('APPROVE', '', notes);
  assert.equal(calls[4].body.revision, 2);
  assert.deepEqual(calls[4].body.warning_notes, notes);
  assert.equal(c.state.detail.review, 'APPROVED');
  assert.deepEqual(c.state.detail.history.at(-1).notes, notes);
});

test('Block suspected duplicate approval and require an explicit tank answer and reason for rejection', async () => {
  const { c, calls } = client({ ...current, suspected_duplicate: true });
  await c.open(id);
  await c.decide('APPROVE', '');
  await c.decide('REJECT', '');
  await c.decide('REJECT', 'Em duplicidade');
  await c.decide('RETURN', '   ');
  assert.equal(calls.length, 1);
  await c.decide('REJECT', 'Em duplicidade', {}, false);
  assert.equal(calls[1].body.fuel_entered_tank, false);
  assert.equal(c.state.detail.review, 'REJECTED');
  assert.equal(c.state.detail.history.at(-1).tank, false);
});

test('An independent return keeps the supplied reason, with no tank inference', async () => {
  const { c, calls } = client(current);
  await c.open(id);
  await c.decide('RETURN', 'Corrigir o valor');
  assert.equal(calls[1].body.fuel_entered_tank, undefined);
  assert.equal(c.state.detail.history.at(-1).reason, 'Corrigir o valor');
});

test('A receipt is downloaded only on request, with its own permission and one audited capability; clear late results', async () => {
  const denied = client(first).c;
  await denied.open(id);
  assert.equal(await denied.content(receipt), null);
  const paths = [], late = deferred();
  const body = { document_id: receipt, media_type: 'image/jpeg', data_mode: 'SYNTHETIC', content_base64: '/9j/2Q==', bytes: 4 };
  const { c } = client(first, ['fuel.fueling.review', 'doc.document.view_content'], async (path, data) => {
    paths.push(path);
    if (path.endsWith('/access')) return { document_id: receipt, capability: 'test-grant', expires_at: at };
    assert.deepEqual(data, { capability: 'test-grant' });
    return paths.length > 2 ? late.promise : body;
  });
  await c.open(id);
  assert.equal(await c.content(uuid(20)), null);
  assert.equal(await c.content(uuid(60)), null);
  assert.deepEqual(paths, []);
  assert.equal((await c.content(receipt)).bytes.length, 4);
  assert.deepEqual(paths, ['access', 'read'].map(suffix => '/v1/orgs/' + org + '/documents/' + receipt + '/content/' + suffix));
  assert.doesNotMatch(JSON.stringify(c.state), /test-grant|9j\/2Q/);
  const result = c.content(receipt);
  await new Promise(resolve => setImmediate(resolve));
  c.clear();
  late.resolve(body);
  assert.equal(await result, null);
});

test('A refused receipt clears private state; raw content remains forbidden through ordinary transport', async () => {
  const { c } = client(first, ['fuel.fueling.review', 'doc.document.view_content'], () => { throw new ApiError('denied'); });
  await c.open(id);
  assert.equal(await c.content(receipt), null);
  assert.equal(c.state.detail, null);
  const api = new CompanyApi(() => assert.fail());
  for (const path of ['review/list', id + '/review/read', id + '/review/decide']) {
    await assert.rejects(api.privatePost(base + path, {}), e => e.kind === 'unauthenticated');
  }
  for (const path of ['list', id + '/review/approve', id + '/review/read/', id + '/review/read?raw=1', id + '/content/read']) {
    await assert.rejects(api.privatePost(base + path, {}), e => e.kind === 'denied');
  }
});

test('A legacy fueling before the expense reporting-day projection is readable but never decidable', async () => {
  const { c, calls } = client({ ...first, reporting_day: '' });
  await c.open(id);
  assert.equal(c.state.detail.day, '');
  await c.decide('OPEN', '');
  assert.equal(calls.length, 1);
  assert.throws(() => parseFuel({ ...first, reporting_day: '2026-02-30' }, id));
});

test('An opened fueling remains pending and is updated in the visible queue, then leaves on a terminal decision', async () => {
  const { c } = client(first);
  await c.list();
  await c.open(id);
  await c.decide('OPEN', '');
  assert.equal(c.state.items[0].review, 'IN_REVIEW');
  assert.equal(c.state.items[0].revision, 2);
  await c.decide('APPROVE', '');
  assert.deepEqual(c.state.items, []);
});

test('A late acknowledgement cannot issue a follow-up read or display a result after switching organization', async () => {
  const reply = deferred();
  let reads = 0;
  const c = new FuelReviews({
    privatePost: async path => {
      if (path.endsWith('/decide')) return reply.promise;
      reads++;
      return first;
    },
  }, () => {}, () => {});
  c.select(authority());
  await c.open(id);
  const pending = c.decide('OPEN', '');
  c.select({ ...authority(), organization: { id: uuid(86), membershipId: uuid(87), name: 'Segunda empresa' } });
  reply.resolve({ state: 'IN_REVIEW', sequence: 2, replayed: false });
  await pending;
  assert.equal(reads, 1);
  assert.equal(c.state.detail, null);
  assert.equal(c.state.message, '');
  assert.equal(c.retryable, false);
});

test('BUC-EMP-344: only a confirmed link is advertised, without exposing the trip', () => {
  const data = first;
  assert.equal(parseFuel(data, id).linked, false);
  const scoped = parseFuel({...data, linked_to_trip:true, trip_id:uuid(37)},id);
  assert.equal(scoped.linked,true);
  assert.doesNotMatch(JSON.stringify(scoped),new RegExp(uuid(37)));
  assert.throws(()=>parseFuel({...data,linked_to_trip:'true'},id));
});
