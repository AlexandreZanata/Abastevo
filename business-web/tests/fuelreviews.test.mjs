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

test('B-BR-EMP-651: keep both similar fuelings with a reason, then approve', async () => {
  const pair = { fueling_id: uuid(30), revision: 2, state: 'APPROVED', occurred_at: at, quantity: '150000', paid_centavos: '97350', decided: false, reason: '' };
  let view = { ...current, suspected_duplicate: true, duplicates: [pair] };
  const sent = [];
  const c = new FuelReviews({
    async privatePost(path, body) {
      if (path === base + id + '/review/read') return view;
      sent.push({ path, body });
      if (path === base + id + '/review/keep-both') {
        view = { ...view, suspected_duplicate: false, duplicates: [{ ...pair, decided: true, reason: body.reason }] };
        return { sequence: 2, state: 'IN_REVIEW', replayed: false };
      }
      view = { ...view, sequence: 3, state: 'APPROVED', history: [...view.history, entry(3, 'APPROVE', 'APPROVED')] };
      return { sequence: 3, state: 'APPROVED', replayed: false };
    }
  }, () => {}, () => {});
  c.select(authority());
  await c.open(id);
  assert.equal(c.state.detail.duplicates[0].paid, '97350');
  await c.decide('APPROVE', '');
  await c.keepBoth(uuid(30), ' ');
  await c.keepBoth(uuid(31), 'Duas viagens no mesmo dia');
  assert.equal(sent.length, 0);
  await c.keepBoth(uuid(30), 'Duas viagens no mesmo dia');
  assert.equal(sent[0].path, base + id + '/review/keep-both');
  assert.deepEqual({ ...sent[0].body, operation_id: '' }, { schema_version: 1, operation_id: '', revision: 2, other_fueling_id: uuid(30), other_revision: 2, reason: 'Duas viagens no mesmo dia' });
  assert.equal(c.state.detail.duplicates[0].decided, true);
  assert.equal(c.state.detail.review, 'IN_REVIEW');
  await c.keepBoth(uuid(30), 'Outra vez');
  assert.equal(sent.length, 1);
  await c.decide('APPROVE', '');
  assert.equal(c.state.detail.review, 'APPROVED');
});

test('A similar fueling with inconsistent data is refused, and an older answer without the list stays readable', () => {
  const pair = { fueling_id: uuid(30), revision: 1, state: 'SUBMITTED', occurred_at: at, quantity: '1', paid_centavos: '0', decided: false, reason: '' };
  assert.deepEqual(parseFuel({ ...first, suspected_duplicate: true }, id).duplicates, []);
  assert.equal(parseFuel({ ...first, suspected_duplicate: true, duplicates: [pair] }, id).duplicates.length, 1);
  for (const duplicates of [null, [{ ...pair, fueling_id: id }], [pair, pair], [{ ...pair, reason: 'x' }], [{ ...pair, decided: true }], [{ ...pair, state: 'DRAFT' }],
    [{ ...pair, quantity: 1 }]]) assert.throws(() => parseFuel({ ...first, suspected_duplicate: true, duplicates }, id));
  assert.throws(() => parseFuel({ ...first, suspected_duplicate: false, duplicates: [pair] }, id));
});

test('B-BR-EMP-653: void an approved fueling once, with a reason and an explicit tank answer', async () => {
  const history = [...current.history, entry(3, 'APPROVE', 'APPROVED')];
  let view = { ...current, sequence: 3, state: 'APPROVED', history, voidable: true };
  const sent = [];
  const c = new FuelReviews({
    privateContent: () => assert.fail('no private read expected'),
    async privatePost(path, body) {
      if (path === base + id + '/review/read') return view;
      sent.push({ path, body });
      view = { ...view, sequence: 4, state: 'VOIDED', voidable: false, history: [...history, entry(4, 'VOID', 'VOIDED', body.reason, {}, body.fuel_entered_tank)] };
      return { sequence: 4, state: 'VOIDED', replayed: false };
    }
  }, () => {}, () => {});
  c.select(authority());
  await c.open(id);
  await c.voidApproved(' ', false);
  await c.voidApproved('Veículo errado');
  assert.equal(sent.length, 0);
  await c.voidApproved('Veículo errado', false);
  assert.equal(sent[0].path, base + id + '/void');
  assert.deepEqual({ ...sent[0].body, operation_id: '' }, { schema_version: 1, operation_id: '', revision: 3, reason: 'Veículo errado', fuel_entered_tank: false });
  assert.equal(c.state.detail.review, 'VOIDED');
  assert.equal(c.state.detail.history.at(-1).reason, 'Veículo errado');
  await c.voidApproved('Outra vez', false);
  await c.decide('OPEN', '');
  assert.equal(sent.length, 1);
});

test('B-BR-EMP-653: only an approved fueling is voidable, and a void closes the history', async () => {
  const approved = { ...current, sequence: 3, state: 'APPROVED', history: [...current.history, entry(3, 'APPROVE', 'APPROVED')] };
  assert.equal(parseFuel(approved, id).voidable, false);
  const { c, calls } = client(approved);
  await c.open(id);
  await c.voidApproved('Veículo errado', false);
  assert.equal(calls.length, 1);
  assert.throws(() => parseFuel({ ...approved, voidable: 'yes' }, id));
  assert.throws(() => parseFuel({ ...current, voidable: true }, id));
  const voided = (reason, tank, before = approved) => ({ ...before, sequence: before.sequence + 1, state: 'VOIDED', history: [...before.history, entry(before.sequence + 1, 'VOID', 'VOIDED', reason, {}, tank)] });
  assert.equal(parseFuel(voided('Veículo errado', true), id).review, 'VOIDED');
  for (const bad of [voided('', true), voided('Veículo errado', null), voided('Veículo errado', true, current), voided('De novo', true, voided('Veículo errado', true))]) assert.throws(() => parseFuel(bad, id));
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

function correctedFuel() {
  const before = {quantity: row.quantity, paid_centavos:row.paid_centavos, revision:1, fill:'FULL'};
  const after = {quantity:'148000',paid_centavos:'96052', revision:2, fill:'PARTIAL',receipt_document_id:receipt};
  const history = [ ...current.history, entry(3,'RETURN','RETURNED','Confira o volume'),
    entry(4,'RESUBMIT','SUBMITTED'), entry(5,'OPEN','IN_REVIEW'), entry(6,'APPROVE','APPROVED') ]
    .map((step,i)=>({...step,...(i<3?before:after)}));
  return {...first,...after,sequence:6,state:'APPROVED',history};
}

test('UC-FUEL-03: compare both revisions and preserve the selected receipt without changing the decision sequence', () => {
  const value = parseFuel(correctedFuel(),id);
  assert.equal(value.revision,6);
  assert.equal(value.version,2);
  assert.equal(value.history[2].paid,'97350');
  assert.equal(value.history[2].reason,'Confira o volume');
  assert.equal(value.history[3].quantity,'148000');
  assert.equal(value.history[3].document,1);
  assert.equal(value.history[3].fill,'PARTIAL');
  assert.equal(value.paid,'96052');
  for (const storage_state of ['REPLACED','DELETED','QUARANTINED']) {
    const archived = { ...correctedFuel(), attachments: [{ document_id: receipt, storage_state }] };
    assert.equal(parseFuel(archived,id).history[3].document,1);
  }
  for (const [idx,patch] of [[1,{paid_centavos:'1'}],[3,{revision:9}],[3,{kind:'SUBMIT'}],
    [4,{quantity:'141000'}],[3,{receipt_document_id:uuid(20)}],[4,{fill:'INVALID'}],
    [3,{kind:'CANCEL'}],[0,{revision:undefined}],[4,{kind:'APPROVE'}]]) {
    const bad = correctedFuel();
    Object.assign(bad.history[idx],patch);
    assert.throws(()=>parseFuel(bad,id));
  }
  assert.throws(()=>parseFuel({...correctedFuel(),paid_centavos:'0'},id));
});

test('UC-FUEL-04: only the author can cancel a submitted or returned fueling before analysis', () => {
  const data = correctedFuel();
  for (const count of [1,3]) {
    const last = {...data.history[0], ...entry(count+1,'CANCEL','CANCELLED','Registro incorreto')};
    const cancelled = {...first, revision:1,fill:'FULL',state:'CANCELLED',sequence:count+1,history:[...data.history.slice(0,count),last]};
    assert.equal(parseFuel(cancelled,id).review,'CANCELLED');
    assert.throws(()=>parseFuel({...cancelled,sequence:3,history:[...data.history.slice(0,2),{...last,sequence:3}]},id));
  }
});

test('JRN-08: the reviewer sees who paid; an older answer without it stays readable and a partial one is refused', () => {
  assert.equal(parseFuel(first, id).payment, null);
  assert.deepEqual(parseFuel({ ...first, payer: 'EMPLOYEE', payment_method: 'PIX' }, id).payment, { payer: 'EMPLOYEE', method: 'PIX' });
  for (const broken of [{ payer: 'EMPLOYEE' }, { payment_method: 'PIX' }, { payer: 'DRIVER', payment_method: 'PIX' }, { payer: 'COMPANY', payment_method: 'CHEQUE' }]) {
    assert.throws(() => parseFuel({ ...first, ...broken }, id));
  }
});

test('B-BR-EMP-744: link the place the driver typed to a supplier in use, and remove the link', async () => {
  const north = uuid(40), shop = uuid(41), old = uuid(42), sent = [], asked = [];
  let place = { typed_name: 'Posto da serra', link_revision: 0 };
  const names = [{ supplier_id: shop, name: 'Oficina Alfa', kinds: ['WORKSHOP'], archived: false }, { supplier_id: old, name: 'Posto Antigo', kinds: ['STATION'], archived: true },
    { supplier_id: north, name: 'Posto Norte', kinds: ['STATION'], archived: false }];
  const make = permissions => {
    const c = new FuelReviews({
      privateContent: () => assert.fail('no private read expected'),
      async privatePost(path, body) {
        if (path === base + id + '/review/read') return { ...first, place, place_linkable: true };
        if (path === '/v1/orgs/' + org + '/fleet/suppliers/names/list') { asked.push(body); return { items: names, next_cursor: '', data_mode: 'SYNTHETIC' }; }
        if (path.includes('/fleet/assets/')) return { id: uuid(7), name: 'Caminhão' };
        assert.equal(path, base + id + '/place/link');
        sent.push(body);
        place = { typed_name: place.typed_name, link_revision: place.link_revision + 1, ...(body.supplier_id && { supplier_id: body.supplier_id, supplier_name: 'Posto Norte' }) };
        return { fueling_id: id, link_revision: place.link_revision, replayed: false };
      }
    }, () => {}, () => {});
    c.select(authority(permissions));
    return c;
  };
  const c = make(['fuel.fueling.review', 'fleet.asset.read']);
  await c.open(id);
  assert.equal(asked.length, 0);
  await c.linkPlace(north);
  assert.equal(sent.length, 0, 'a supplier nobody listed');
  await c.chooseSupplier();
  assert.deepEqual(c.suppliers.map(v => v.id), [north, shop], 'stations first, archived ones out');
  await c.linkPlace(old);
  await c.linkPlace('');
  assert.equal(sent.length, 0);
  await c.linkPlace(north);
  assert.deepEqual({ ...sent[0], operation_id: '' }, { schema_version: 1, operation_id: '', link_revision: 0, supplier_id: north });
  assert.deepEqual(c.state.detail.place, { typed: 'Posto da serra', revision: 1, supplier: north, name: 'Posto Norte', linkable: true });
  assert.equal(c.state.message, 'Local ligado ao fornecedor.');
  await c.linkPlace(north);
  assert.equal(sent.length, 1);
  await c.linkPlace('');
  assert.deepEqual([sent[1].link_revision, sent[1].supplier_id, c.state.detail.place.supplier], [1, '', '']);
  c.clear();
  assert.equal(c.suppliers, null, 'names leave with the company');
  const reviewer = make(['fuel.fueling.review']);
  await reviewer.open(id);
  assert.equal(reviewer.linkable, false);
  await reviewer.chooseSupplier();
  assert.equal(asked.length, 1);
});

test('B-BR-EMP-744: an older server has no place, and an inconsistent place is refused', () => {
  assert.equal(parseFuel(first, id).place, null);
  const at = (place, place_linkable = false) => parseFuel({ ...first, place, place_linkable }, id);
  assert.equal(at({ typed_name: '', link_revision: 0 }).place.linkable, false);
  for (const bad of [{ typed_name: '', link_revision: -1 }, { link_revision: 0 }, { typed_name: '', link_revision: 0, supplier_id: uuid(40), supplier_name: 'A' },
    { typed_name: '', link_revision: 1, supplier_id: uuid(40) }, { typed_name: '', link_revision: 1, supplier_name: 'A' }, { typed_name: '', link_revision: 1, supplier_id: 'x', supplier_name: 'A' }]) assert.throws(() => at(bad));
  assert.throws(() => at({ typed_name: '', link_revision: 0 }, 'yes'));
  assert.throws(() => parseFuel({ ...first, place_linkable: true }, id));
});

const waiting = (given, open, required = 2) => ({ ...current, approvals: { required, given, open_to_you: open } });
const given = (reason = '', warning_notes = {}) => ({ recorded_at: at, reason, warning_notes });

test('B-BR-EMP-747: an approval that is not the last one keeps the review open and says who is missing', async () => {
  const sent = [];
  let view = waiting([], true);
  const c = new FuelReviews({
    privateContent: () => assert.fail('no private read expected'),
    async privatePost(path, body) {
      if (path.endsWith('/review/read')) return view;
      sent.push(body);
      view = waiting([given(body.reason)], false);
      return { sequence: 2, state: 'IN_REVIEW', approval_step: 1, replayed: false };
    }
  }, () => {}, () => {});
  c.select(authority());
  await c.open(id);
  assert.deepEqual(c.state.detail.approvals, { required: 2, given: [], open: true });
  await c.decide('APPROVE', 'Comprovante conferido');
  assert.equal(sent[0].revision, 2);
  assert.match(c.state.message, /aprovação de outra pessoa/);
  assert.equal(c.state.detail.review, 'IN_REVIEW');
  assert.deepEqual(c.state.detail.approvals, { required: 2, given: [{ at, reason: 'Comprovante conferido', approved: '', notes: [] }], open: false });
});

test('B-BR-EMP-747: a step is accepted only as the answer to an approval of the same sequence', async () => {
  for (const [decision, ack] of [['RETURN', { sequence: 2, state: 'IN_REVIEW', approval_step: 1 }], ['APPROVE', { sequence: 3, state: 'IN_REVIEW', approval_step: 1 }],
    ['APPROVE', { sequence: 2, state: 'IN_REVIEW' }], ['APPROVE', { sequence: 2, state: 'IN_REVIEW', approval_step: 3 }], ['APPROVE', { sequence: 2, state: 'APPROVED', approval_step: 1 }]]) {
    const c = new FuelReviews({ privateContent: () => assert.fail('no private read expected'),
      async privatePost(path) { return path.endsWith('/review/read') ? waiting([], true) : { ...ack, replayed: false }; } }, () => {}, () => {});
    c.select(authority());
    await c.open(id);
    await c.decide(decision, 'Motivo');
    assert.equal(c.state.phase, 'failed', JSON.stringify(ack));
    assert.equal(c.retryable, true);
  }
});

test('B-BR-EMP-748: older servers send no approvals, and an inconsistent list is refused', () => {
  assert.equal(parseFuel(current, id).approvals, null);
  const approved = { ...current, sequence: 3, state: 'APPROVED', history: [...current.history, entry(3, 'APPROVE', 'APPROVED')] };
  assert.deepEqual(parseFuel({ ...approved, approvals: { given: [given('', { OVER_CAPACITY: 'Conferido' })], open_to_you: false } }, id).approvals.given[0].notes, [['OVER_CAPACITY', 'Conferido']]);
  for (const approvals of [{ given: [], open_to_you: true }, { required: 1, given: [], open_to_you: true }, { required: 4, given: [], open_to_you: true }, { required: 2, given: [given(), given()], open_to_you: false },
    { required: 2, given: [], open_to_you: 'yes' }, { required: 2, open_to_you: true }, { required: 2, given: [given('', { OTHER: 'Conferido' })], open_to_you: true }, { required: 2, given: [{ ...given(), recorded_at: '' }], open_to_you: true }]) {
    assert.throws(() => parseFuel({ ...current, approvals }, id), JSON.stringify(approvals));
  }
  for (const approvals of [{ required: 2, given: [given()], open_to_you: false }, { given: [], open_to_you: false }, { given: [given()], open_to_you: true }]) {
    assert.throws(() => parseFuel({ ...approved, approvals }, id), JSON.stringify(approvals));
  }
});

const approvedFuel = () => {
  const before = { quantity: row.quantity, paid_centavos: row.paid_centavos, revision: 1, fill: 'FULL' };
  return { ...first, ...before, sequence: 3, state: 'APPROVED', voidable: true, amendments: [], amount_locked: false,
    history: [...current.history, entry(3, 'APPROVE', 'APPROVED')].map(step => ({ ...step, ...before })) };
};
const change = (patch = {}) => ({ amendment_id: uuid(60), state: 'PENDING', sequence: 3, quantity: '108000', paid_centavos: '70092', fill: 'FULL', reason: 'O comprovante mostra 108 litros',
  recorded_at: at, mine: false, decision_reason: '', warnings: [], similar: [], ...patch });
const proposed = (patch = {}) => ({ ...approvedFuel(), voidable: false, amendment_pending: true, amendments: [change(patch)] });
const amended = () => {
  const view = approvedFuel(), after = { quantity: '108000', paid_centavos: '70092', revision: 2, fill: 'FULL' };
  return { ...view, ...after, sequence: 4, history: [...view.history, { ...entry(4, 'AMEND', 'APPROVED', '', { SIMILAR_FUELING: 'Duas bombas' }), ...after }],
    amendments: [change({ state: 'APPROVED', decided_at: at })] };
};
// A server with one approved fueling that answers each command of a proposal.
function amending(view, answer) {
  const sent = [];
  const c = new FuelReviews({
    privateContent: () => assert.fail('no private read expected'),
    async privatePost(path, body) {
      if (path === base + 'review/list') return { items: [{ ...row, state: 'APPROVED', sequence: 3, amendment_pending: true }], next_cursor: '', data_mode: 'SYNTHETIC' };
      if (path === base + id + '/review/read') return view.now;
      sent.push([path.slice((base + id + '/amendments/').length), body]);
      return answer(body, sent.length);
    },
  }, () => {}, () => {});
  c.select(authority());
  return { c, sent };
}

test('B-BR-EMP-760: propose exact values with a reason; the approved ones stay on screen', async () => {
  const view = { now: approvedFuel() };
  const { c, sent } = amending(view, body => {
    view.now = proposed({ amendment_id: body.operation_id, mine: true, quantity: body.quantity, paid_centavos: body.paid_centavos });
    return { amendment_id: body.operation_id, amendment_state: 'PENDING', sequence: 3, state: 'APPROVED', replayed: false };
  });
  await c.open(id);
  assert.equal(c.state.detail.amendable, true);
  for (const [quantity, paid, fill, reason] of [['', '700,92', 'FULL', 'Motivo'], ['0', '700,92', 'FULL', 'Motivo'], ['1.080,5', '700,92', 'FULL', 'Motivo'], ['108,0001', '700,92', 'FULL', 'Motivo'], ['1000001', '1', 'FULL', 'Motivo'],
    ['108', '700,921', 'FULL', 'Motivo'], ['108', '-1', 'FULL', 'Motivo'], ['108', '700,92', '', 'Motivo'], ['108', '700,92', 'FULL', ' '], ['108', '700,92', 'FULL', 'x'.repeat(281)], ['150,000', '973.50', 'FULL', 'Motivo']]) {
    await c.proposeAmendment(quantity, paid, fill, reason);
    assert.notEqual(c.state.message, '');
  }
  assert.deepEqual(sent, []);
  await c.proposeAmendment('108', '700,92', 'FULL', 'O comprovante mostra 108 litros');
  const [[tail, body]] = sent;
  assert.equal(tail, 'propose');
  assert.deepEqual({ ...body, operation_id: '' }, { schema_version: 1, operation_id: '', revision: 3, quantity: '108000', paid_centavos: '70092', fill: 'FULL', reason: 'O comprovante mostra 108 litros' });
  assert.match(c.state.message, /continuam valendo até outra pessoa decidir/);
  const { detail } = c.state;
  assert.deepEqual([detail.paid, detail.version, detail.amendable, detail.voidable, detail.amendments[0].paid, detail.amendments[0].mine], ['97350', 1, false, false, '70092', true]);
  // Neither a second proposal nor a decision over the own one leaves the page.
  await c.proposeAmendment('109', '700,92', 'FULL', 'Motivo');
  await c.decideAmendment('APPROVE', '');
  assert.equal(sent.length, 1);
});

test('B-BR-EMP-764: an amount checked with the card statement does not change', async () => {
  const view = { now: { ...approvedFuel(), amount_locked: true } };
  const { c, sent } = amending(view, body => ({ amendment_id: body.operation_id, amendment_state: 'PENDING', sequence: 3, state: 'APPROVED', replayed: false }));
  await c.open(id);
  await c.proposeAmendment('150', '973,51', 'FULL', 'Motivo');
  assert.match(c.state.message, /fatura do cartão/);
  assert.equal(sent.length, 0);
  await c.proposeAmendment('149,5', '973,50', 'FULL', 'Motivo');
  assert.deepEqual([sent[0][1].quantity, sent[0][1].paid_centavos], ['149500', '97350']);
});

test('B-BR-EMP-762: another person approves with a note per warning, or refuses with a reason', async () => {
  const view = { now: proposed({ warnings: ['OVER_CAPACITY', 'SIMILAR_FUELING'], similar: [{ fueling_id: uuid(61), revision: 1, state: 'APPROVED', occurred_at: at, quantity: '108000', paid_centavos: '70092', decided: false, reason: '' }] }) };
  const { c, sent } = amending(view, body => {
    if (body.decision === 'REFUSE') { view.now = { ...approvedFuel(), amendments: [change({ state: 'REFUSED', decided_at: at, decision_reason: body.reason })] }; return { amendment_id: body.amendment_id, amendment_state: 'REFUSED', sequence: 3, state: 'APPROVED', replayed: false }; }
    view.now = amended();
    return { amendment_id: body.amendment_id, amendment_state: 'APPROVED', sequence: 4, state: 'APPROVED', replayed: false };
  });
  await c.list();
  assert.deepEqual(c.state.items.map(i => i.waiting), [true]);
  await c.open(id);
  assert.equal(c.state.items.length, 1);
  await c.decideAmendment('REFUSE', '');
  await c.decideAmendment('APPROVE', '', { OVER_CAPACITY: 'Tanque extra' });
  await c.withdrawAmendment();
  assert.equal(sent.length, 0);
  const pending = view.now;
  await c.decideAmendment('REFUSE', 'O comprovante mostra 150 litros');
  assert.equal(sent[0][1].warning_notes, undefined);
  assert.match(c.state.message, /recusada/);
  assert.deepEqual([c.state.detail.paid, c.state.detail.amendments[0].decision, c.state.items.length], ['97350', 'O comprovante mostra 150 litros', 0]);
  view.now = pending;
  await c.open(id);
  await c.decideAmendment('APPROVE', '', { OVER_CAPACITY: 'Tanque extra', SIMILAR_FUELING: 'Duas bombas', LATE_ENTRY: 'Nada' });
  assert.deepEqual({ ...sent[1][1], operation_id: '' }, { schema_version: 1, operation_id: '', revision: 3, amendment_id: uuid(60), decision: 'APPROVE', reason: '', warning_notes: { OVER_CAPACITY: 'Tanque extra', SIMILAR_FUELING: 'Duas bombas' } });
  assert.match(c.state.message, /novos valores/);
  assert.deepEqual([c.state.detail.paid, c.state.detail.version, c.state.detail.history.at(-1).kind, c.state.detail.history.at(-1).notes.SIMILAR_FUELING], ['70092', 2, 'AMEND', 'Duas bombas']);
});

test('B-BR-EMP-762: an approval that is not the last one keeps the proposal open; the proposer may withdraw', async () => {
  const view = { now: proposed({ approvals: { required: 2, given: [], open_to_you: true } }) };
  const { c, sent } = amending(view, body => {
    if (!body.decision) { view.now = { ...approvedFuel(), amendments: [change({ state: 'WITHDRAWN', decided_at: at, mine: true })] }; return { amendment_id: uuid(60), amendment_state: 'WITHDRAWN', sequence: 3, state: 'APPROVED', replayed: false }; }
    view.now = proposed({ approvals: { required: 2, given: [{ recorded_at: at, reason: '', warning_notes: {} }], open_to_you: false } });
    return { amendment_id: uuid(60), amendment_state: 'PENDING', approval_step: 1, sequence: 3, state: 'APPROVED', replayed: false };
  });
  await c.open(id);
  await c.decideAmendment('APPROVE', '');
  assert.match(c.state.message, /depois da aprovação de outra pessoa/);
  assert.deepEqual([c.state.detail.version, c.state.detail.amendments[0].approvals.given.length], [1, 1]);
  view.now = proposed({ mine: true });
  await c.open(id);
  await c.withdrawAmendment();
  assert.deepEqual([sent[1][0], sent[1][1].amendment_id, sent[1][1].revision], ['withdraw', uuid(60), 3]);
  assert.match(c.state.message, /Proposta retirada/);
});

test('B-BR-EMP-762: an answer about another proposal or another version is not a confirmation', async () => {
  for (const wrong of [{ amendment_id: uuid(62) }, { sequence: 3 }, { sequence: 5 }, { state: 'IN_REVIEW' }, { amendment_state: 'REFUSED' }, { amendment_state: 'PENDING', sequence: 3 }, { replayed: undefined }]) {
    const { c, sent } = amending({ now: proposed() }, () => ({ amendment_id: uuid(60), amendment_state: 'APPROVED', sequence: 4, state: 'APPROVED', replayed: false, ...wrong }));
    await c.open(id);
    await c.decideAmendment('APPROVE', '');
    assert.equal(c.retryable, true, JSON.stringify(wrong));
    await c.retry();
    assert.equal(sent[1][1], sent[0][1], 'the retry repeats the same operation');
  }
});

test('B-BR-EMP-765: older servers know no corrections, and inconsistent ones are refused', () => {
  const older = approvedFuel();
  delete older.amendments; delete older.amount_locked;
  assert.deepEqual([parseFuel(older, id).amendable, parseFuel(older, id).voidable, parseFuel(older, id).amendments.length], [false, true, 0]);
  assert.equal(parseFuel(amended(), id).amendments[0].state, 'APPROVED');
  for (const broken of [{ ...proposed(), voidable: true }, { ...proposed(), amendment_pending: undefined }, { ...approvedFuel(), amendment_pending: true }, { ...approvedFuel(), amount_locked: undefined },
    { ...current, amendment_pending: true }, { ...proposed(), amendments: [change(), change()] }, { ...proposed(), amendments: [change({ state: 'REFUSED', decided_at: at, decision_reason: 'Motivo' }), change({ amendment_id: uuid(61) })] }]) {
    assert.throws(() => parseFuel(broken, id));
  }
  for (const patch of [{ sequence: 2 }, { sequence: 4 }, { state: 'OPEN' }, { quantity: '0' }, { paid_centavos: '1.5' }, { fill: 'HALF' }, { reason: '' }, { mine: 'no' }, { decided_at: at }, { warnings: ['LATE'] }, { warnings: ['LATE_ENTRY', 'LATE_ENTRY'] },
    { warnings: ['SIMILAR_FUELING'] }, { approvals: { required: 2, given: [], open_to_you: true, }, state: 'WITHDRAWN', decided_at: at }]) {
    assert.throws(() => parseFuel(proposed(patch), id), JSON.stringify(patch));
  }
  for (const patch of [{ revision: 1 }, { revision: 3 }, { receipt_document_id: receipt }, { state: 'SUBMITTED' }, { warning_notes: { OTHER: 'x' } }]) {
    const bad = amended();
    Object.assign(bad.history[3], patch);
    assert.throws(() => parseFuel(bad, id), JSON.stringify(patch));
  }
  const early = amended();
  early.history[2].state = 'IN_REVIEW';
  assert.throws(() => parseFuel(early, id));
});

test('B-BR-EMP-843: the same receipt on another cost is read exactly, and an older server says nothing', () => {
  const match = { kind: 'EXPENSE', cost_id: uuid(30), reporting_day: '2026-11-25', state: 'IN_REVIEW', paid_centavos: '97350', same_document: false };
  assert.deepEqual(parseFuel(first, id).matches, []);
  assert.deepEqual(parseFuel({ ...first, receipt_matches: [match] }, id).matches,
    [{ kind: 'EXPENSE', id: uuid(30), day: '2026-11-25', review: 'IN_REVIEW', paid: '97350', same: false }]);
  for (const wrong of [{ kind: 'TRIP' }, { cost_id: id }, { cost_id: 'x' }, { reporting_day: '25/11/2026' }, { state: 'VOIDED' }, { paid_centavos: 97350 }, { paid_centavos: '-1' }, { same_document: 1 }]) {
    assert.throws(() => parseFuel({ ...first, receipt_matches: [{ ...match, ...wrong }] }, id), JSON.stringify(wrong));
  }
  for (const wrong of [[], null, {}, [match, match]]) assert.throws(() => parseFuel({ ...first, receipt_matches: wrong }, id));
});

test('a receipt total needs confer authority, stays separate from a cost and retries once under the same key', async () => {
  const calls = [];
  const make = permissions => {
    const c = new FuelReviews({
      async privatePost(path, body) {
        if (path === base + id + '/review/read') return first;
        if (path.endsWith('/balance/read')) return { balance: null };
        calls.push({ path, body });
        if (calls.length === 1) throw new ApiError('unavailable');
        return { total_centavos: '97350', allocated_centavos: '0', remaining_centavos: '97350', revision: 1, state: 'UNALLOCATED', replayed: true };
      },
    }, () => {}, () => {});
    c.select(authority(permissions));
    return c;
  };
  const denied = make(['fuel.fueling.review', 'doc.document.view_content']);
  await denied.open(id);
  await denied.readBalance(receipt);
  await denied.recordTotal(receipt, '973,50');
  assert.equal(calls.length, 0);
  const c = make(['fuel.fueling.review', 'doc.document.confer']);
  await c.open(id);
  assert.equal(c.canConfer(uuid(20)), false);
  await c.readBalance(receipt);
  for (const invalid of ['-1', '1e4', '01,01', '1,234', '10000000000,01']) await c.recordTotal(receipt, invalid);
  assert.equal(calls.length, 0);
  await c.recordTotal(receipt, '973,50');
  assert.equal(c.retryable, true);
  await c.retry();
  assert.deepEqual(calls[1], calls[0]);
  assert.equal(calls[0].path, '/v1/orgs/' + org + '/documents/' + receipt + '/amount/record');
  assert.deepEqual({ ...calls[0].body, operation_id: '' }, { schema_version: 1, operation_id: '', total_centavos: '97350' });
  assert.equal(c.balance(receipt).remaining, '97350');
  assert.equal(c.locked, false);
  await c.recordTotal(receipt, '973,50');
  assert.equal(calls.length, 2);
  c.clear();
  assert.equal(c.balance(receipt), undefined);
});

test('the company transport admits only the three exact balance paths, never document content', async () => {
  const api = new CompanyApi(() => assert.fail());
  const prefix = '/v1/orgs/' + org + '/documents/' + receipt + '/';
  for (const path of ['balance/read', 'amount/record', 'allocations/create']) {
    await assert.rejects(api.privatePost(prefix + path, {}), e => e.kind === 'unauthenticated');
  }
  for (const path of ['balance/read/', 'amount/record?admin=1', 'allocations/delete', 'content/read', 'content/access']) {
    await assert.rejects(api.privatePost(prefix + path, {}), e => e.kind === 'denied');
  }
});
