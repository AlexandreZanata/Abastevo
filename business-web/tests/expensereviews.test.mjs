import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { shares } = await load('expensereviewpanel');
const { ExpenseReviews, ceiling, expenseRow, parseExpense, cents } = await load('expensereviews');

const org = uuid(1), id = uuid(2), base = '/v1/orgs/' + org + '/expenses/';
const authority = (permissions, organization = org) => ({ accountId: uuid(4), organization: { id: organization,
  membershipId: uuid(5), name: 'Empresa de teste' }, permissions });
const permission = ['exp.expense.review'], own = ['exp.expense.read', 'exp.expense.record'];
const initial = { category: 'PARKING', payer: 'EMPLOYEE', paid_centavos: '6010', company_centavos: '6010' };
const corrected = { category: 'TOLL', payer: 'COMPANY', paid_centavos: '4200', company_centavos: '2150' };
const item = { ...initial, expense_id: id, asset_id: uuid(10), reporting_day: '2026-11-23' };
const state = { SUBMIT: 'SUBMITTED', OPEN: 'IN_REVIEW', APPROVE: 'APPROVED', RETURN: 'RETURNED', REJECT: 'REJECTED', RESUBMIT: 'SUBMITTED' };
function step(sequence, kind, reason = '', values = initial, revision = 1) {
  return { ...values, revision, sequence, kind, reason, recorded_at: '2026-11-23T12:00:00Z', state: state[kind] };
}
const submitted = [step(1, 'SUBMIT')], review = [...submitted, step(2, 'OPEN')];
const returned = [...review, step(3, 'RETURN', 'Confira o valor')];
const resubmitted = [...returned, step(4, 'RESUBMIT', '', corrected, 2)];
const receipt = { document_id: uuid(11), storage_state: 'STORED' };
const view = history => ({ ...item, ...history.at(-1), history, attachments: [receipt] });
function client(permissions, history, handler = () => undefined) {
  const calls = [];
  const c = new ExpenseReviews({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length);
    calls.push({ tail, body, signal });
    const reply = handler(tail, body);
    if (reply !== undefined) return reply;
    if (tail.endsWith('/list')) return { data_mode: 'SYNTHETIC', items: [view(history)], next_cursor: '' };
    if (tail.endsWith('/read')) return view(history);
    const previous = history.at(-1);
    const change = tail.endsWith('/resubmit');
    const next = step(previous.sequence + 1, change ? 'RESUBMIT' : body.decision, body.reason ?? '',
      change || previous.revision === 2 ? corrected : initial, previous.revision + Number(change));
    history = [...history, next];
    return { revision: next.revision, sequence: next.sequence, state: next.state, replayed: false };
  } }, () => {}, () => {});
  c.select(authority(permissions));
  return { c, calls };
}

test('Direct expenses preserve integer centavos without rounding, exponent syntax or floating-point conversion', () => {
  assert.equal(cents('60,1'), '6010'); assert.equal(cents(' 0,01 '), '1'); assert.equal(cents('0'), '0');
  assert.equal(cents('42.00'), '4200'); assert.equal(cents('10000000000,00'), '1000000000000');
  for (const bad of ['','-1','1,005','1e2','1.000,00','10000000000.01','Infinity']) assert.equal(cents(bad), null);
});

test('Expense history rejects cross-record data, value changes outside resubmission and contradictory decisions', () => {
  const data = view(resubmitted);
  const expense = parseExpense({ ...data, capability: 'do not retain' }, id);
  assert.equal(expense.revision, 4); assert.equal(expense.version, 2);
  assert.equal(expense.history[2].paid, '6010'); assert.equal(expense.paid, '4200');
  assert.doesNotMatch(JSON.stringify(expense), /do not retain/);
  for (const patch of [{ expense_id: org }, { state: 'RETURNED' }, { revision: 1 }, { paid_centavos: '4210' },
    { company_centavos: '9999' }, { payer: 'MANAGER' }, { category: 'FUEL' }, { sequence: 5 }, { attachments: [receipt, receipt] },
    { history: [submitted[0], step(2, 'OPEN', '', corrected), ...resubmitted.slice(2)] },
    { history: [submitted[0], step(2, 'APPROVE'), ...resubmitted.slice(2)] },
    { history: [...review, step(3, 'RETURN'), resubmitted[3]] }]) assert.throws(() => parseExpense({ ...data, ...patch }, id));
});

test('A reviewer opens the current revision, returns it with a reason and cannot resubmit on behalf of the author', async () => {
  const { c, calls } = client(permission, submitted);
  await c.list(); await c.open(id); await c.decide('APPROVE', ''); await c.decide('OPEN', '');
  await c.decide('REJECT', ' '); await c.decide('RETURN', ''); await c.decide('RETURN', 'Confira o valor');
  assert.equal(c.state.detail.review, 'RETURNED'); assert.equal(c.state.items.length, 0);
  await c.resubmit(corrected); await c.switchTo(true, false);
  assert.deepEqual(calls.map(call => call.tail), ['review/list', id + '/review/read', id + '/review/decide', id + '/review/read',
    id + '/review/decide', id + '/review/read']);
  assert.deepEqual(calls.filter(x => x.body.decision).map(x => [x.body.decision, x.body.revision]), [['OPEN', 1], ['RETURN', 2]]);
  assert.equal(c.canDownload(receipt.document_id), false);
});

test('An author corrects only a returned own expense and reads back the newer submission with both versions intact', async () => {
  const { c, calls } = client([...own, 'doc.document.view_content'], returned);
  await c.list(); await c.open(id); await c.decide('OPEN', '');
  assert.equal(c.canDownload(receipt.document_id), true);
  for (const patch of [{ payer: 'unknown' }, { category: 'FUEL' }, { company_centavos: '4300' }, { paid_centavos: 4200 },
    { paid_centavos: '0042' }, { company_centavos: '-1' }]) await c.resubmit({ ...corrected, ...patch });
  assert.equal(calls.length, 2);
  await c.resubmit({ ...corrected, asset_id: uuid(40), reporting_day: '2026-10-01', extra: 'discard' });
  assert.deepEqual(calls.map(x => x.tail), ['mine/list', id + '/mine/read', id + '/mine/resubmit', id + '/mine/read']);
  assert.deepEqual(calls[2].body, { ...corrected, revision: 3, schema_version: 1, operation_id: calls[2].body.operation_id });
  assert.equal(c.state.detail.version, 2); assert.equal(c.state.detail.history[2].reason, 'Confira o valor');
  assert.equal(c.state.items.length, 0);
  await c.resubmit(corrected); assert.equal(calls.length, 4);
});

test('Reading own history never grants a write and the reviewer cannot decide a corrected revision using its version number', async () => {
  const reader = client(['exp.expense.read'], returned);
  await reader.c.open(id); await reader.c.resubmit(corrected); assert.equal(reader.calls.length, 1);
  const { c, calls } = client(permission, resubmitted);
  await c.open(id); await c.decide('OPEN', ''); await c.decide('APPROVE', '');
  assert.deepEqual(calls.filter(x => x.body.decision).map(x => x.body.revision), [4, 5]);
  assert.equal(c.state.detail.review, 'APPROVED');
});

test('Switching between company and own queues clears selection and binds retries to a single session and operation', async () => {
  let first = true;
  const { c, calls } = client([...permission, ...own], returned, tail => {
    if (tail.endsWith('/resubmit') && first) { first = false; throw new ApiError('unavailable'); }
  });
  await c.list(false, true); await c.open(id); await c.switchTo(true, false);
  assert.equal(c.state.detail, null); assert.equal(calls.at(-1).tail, 'mine/list');
  await c.open(id); await c.resubmit(corrected); await c.switchTo(false, true);
  assert.equal(c.state.phase, 'failed'); assert.equal(c.mine, true);
  await c.retry();
  assert.deepEqual(calls.filter(x => x.body.operation_id).map(x => x.body.operation_id), [calls[4].body.operation_id, calls[4].body.operation_id]);
  const answer = deferred();
  const late = client(own, returned, () => answer.promise);
  const pending = late.c.open(id); late.c.select(authority(permission, uuid(80))); answer.resolve(view(returned)); await pending;
  assert.equal(late.c.state.detail, null); assert.equal(late.c.mine, false); assert.ok(late.calls[0].signal.aborted);
});

test('Closed periods and stale acknowledgements do not announce a successful correction', async () => {
  const locked = client(own, returned, tail => { if (tail.endsWith('/resubmit')) throw new ApiError('conflict', 'PERIOD_LOCKED'); });
  await locked.c.open(id); await locked.c.resubmit(corrected); assert.match(locked.c.state.message, /fechado/);
  assert.equal(locked.c.retryable, false);
  const stale = client(own, returned, tail => tail.endsWith('/resubmit') ? { state: 'SUBMITTED', revision: 1, sequence: 4, replayed: false } : undefined);
  await stale.c.open(id); await stale.c.resubmit(corrected); assert.equal(stale.c.state.phase, 'failed');
  assert.equal(stale.c.state.detail.review, 'RETURNED');
});

test('The transport permits only the six direct-expense routes and separates author from reviewer commands', async () => {
  const api = new CompanyApi(() => assert.fail('A rejected path or missing session must not send a request'));
  for (const tail of ['review/list', 'mine/list', id + '/review/read', id + '/review/decide', id + '/mine/read', id + '/mine/resubmit']) {
    await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'unauthenticated');
  }
  for (const tail of ['list', 'review/read', 'mine/decide', 'review/list/', 'mine/list?history=true', 'mine/list#detail', 'mine/../review/list',
    id + '/mine/decide', id + '/review/resubmit', id + '/review/delete', id + '/content/read', id + '/mine/read?organization=' + org,
    id + '/review/decide/', 'invalid/mine/read']) {
    await assert.rejects(api.privatePost(base + tail, {}), e => e.kind === 'denied');
  }
});

test('BUC-EMP-344: only a confirmed link is advertised, without exposing the trip', () => {
  const data = view(resubmitted);
  assert.equal(parseExpense(data, id).linked, false);
  const scoped = parseExpense({...data, linked_to_trip:true, trip_id:uuid(37)},id);
  assert.equal(scoped.linked,true);
  assert.doesNotMatch(JSON.stringify(scoped),new RegExp(uuid(37)));
  assert.throws(()=>parseExpense({...data,linked_to_trip:'true'},id));
});

test('B-BR-EMP-708: the history is read by one state, pages keep it and the own list never sends it', async () => {
  const approved = [...review, step(3, 'APPROVE')];
  let row = view(approved);
  const { c, calls } = client([...permission, ...own], approved, tail => tail.endsWith('/list') ? { data_mode: 'SYNTHETIC', items: [row], next_cursor: 'more' } : undefined);
  await c.switchTo(false, true, 'APPROVED');
  assert.deepEqual(calls.at(-1).body, { limit: 20, history: true, state: 'APPROVED' });
  assert.equal(c.wanted, 'APPROVED'); assert.equal(c.state.items[0].company, '6010');
  await c.list(true);
  assert.deepEqual(calls.at(-1).body, { limit: 20, cursor: 'more', history: true, state: 'APPROVED' });
  const sent = calls.length;
  await c.switchTo(false, true, 'CANCELLED'); await c.switchTo(true, true, 'APPROVED'); await c.switchTo(false, false, 'APPROVED');
  assert.equal(calls.length, sent);
  // An answer of another state is not shown as the filtered one.
  row = view(submitted); await c.switchTo(false, true, 'APPROVED');
  assert.equal(c.state.phase, 'failed');
  row = view(approved); await c.switchTo(false, true);
  assert.deepEqual(calls.at(-1).body, { limit: 20, history: true }); assert.equal(c.wanted, '');
  await c.switchTo(true, true);
  assert.deepEqual([calls.at(-1).tail, calls.at(-1).body], ['mine/list', { limit: 20, history: true }]);
  // Another section opens a company expense even while the own list is shown.
  await c.review(id);
  assert.equal(calls.at(-1).tail, id + '/review/read'); assert.equal(c.mine, false); assert.equal(c.state.detail.review, 'APPROVED');
  const { c: author, calls: mine } = client(own, submitted); await author.review(id); assert.equal(mine.length, 0);
});

test('B-BR-EMP-747: an expense above the limit waits for another person', async () => {
  let given = [];
  const { c, calls } = client(permission, review, tail => {
    if (tail.endsWith('/review/read')) return { ...view(review), approvals: { required: 2, given, open_to_you: !given.length } };
    given = [{ recorded_at: '2026-11-23T13:00:00Z', reason: '', warning_notes: {} }];
    return { revision: 1, sequence: 2, state: 'IN_REVIEW', approval_step: 1, replayed: false };
  });
  await c.open(id);
  await c.decide('APPROVE', '');
  assert.equal(calls[1].body.revision, 2);
  assert.match(c.state.message, /outra pessoa/);
  assert.deepEqual([c.state.detail.review, c.state.detail.approvals.given.length, c.state.detail.approvals.open], ['IN_REVIEW', 1, false]);
  assert.equal('approvals' in c.state.items, false);
});

const why = 'Duas horas foram particulares';
const partly = [...review, { ...step(3, 'APPROVE', why), approved_company_centavos: '4000' }];
const partView = (patch = {}) => ({ ...view(partly), ...patch });

test('B-BR-EMP-754: the approved amount is read beside the submitted share and never in its place', () => {
  const expense = parseExpense(partView(), id);
  assert.deepEqual([expense.paid, expense.company, expense.approved], ['6010', '6010', '4000']);
  assert.deepEqual(expense.history.map(e => e.approved), ['', '', '4000']);
  assert.deepEqual([expenseRow(partView()).company, expenseRow(partView()).approved], ['6010', '4000']);
  assert.equal(parseExpense(view([...review, step(3, 'APPROVE')]), id).approved, '');
  const last = patch => [...review, { ...partly[2], ...patch }];
  for (const amount of ['0', '6010', '6011', '04000', '40.00', '-1', 4000, '', null]) {
    assert.throws(() => expenseRow(partView({ approved_company_centavos: amount })), String(amount));
    assert.throws(() => parseExpense(partView({ approved_company_centavos: amount, history: last({ approved_company_centavos: amount }) }), id), String(amount));
  }
  for (const history of [last({ approved_company_centavos: undefined }), last({ approved_company_centavos: '3999' }), last({ reason: '' }), last({ company_centavos: '4000' }),
    [submitted[0], { ...review[1], approved_company_centavos: '4000' }, partly[2]]]) assert.throws(() => parseExpense(partView({ history }), id));
  assert.throws(() => parseExpense({ ...view(review), approved_company_centavos: '4000' }, id));
  assert.throws(() => parseExpense(partView({ approved_company_centavos: undefined }), id));
});

test('B-BR-EMP-750: a lower amount goes with its reason, and the full one goes as before', async () => {
  const { c, calls } = client(permission, review);
  await c.open(id);
  for (const amount of ['0', '6011', '04000', '40,00', '-1', '1e3', 'x']) await c.decide('APPROVE', why, amount);
  assert.match(c.state.message, /valor aprovado/i);
  for (const reason of ['', '  ']) await c.decide('APPROVE', reason, '4000');
  assert.match(c.state.message, /motivo/);
  await c.decide('RETURN', why, '4000'); await c.decide('REJECT', why, '4000');
  assert.equal(calls.length, 1);
  await c.decide('APPROVE', why, '4000');
  assert.deepEqual([calls[1].body.decision, calls[1].body.reason, calls[1].body.approved_company_centavos], ['APPROVE', why, '4000']);
  const full = client(permission, review);
  await full.c.open(id); await full.c.decide('APPROVE', '', '6010');
  assert.deepEqual(Object.keys(full.calls[1].body).sort(), ['decision', 'operation_id', 'reason', 'revision', 'schema_version']);
});

test('B-BR-EMP-752: the next person sees the lowest amount and cannot go above it', async () => {
  const given = (...amounts) => amounts.map(amount => ({ recorded_at: '2026-11-23T13:00:00Z', reason: why, warning_notes: {}, ...(amount && { approved_company_centavos: amount }) }));
  const waiting = (...amounts) => ({ ...view(review), approvals: { required: 3, given: given(...amounts), open_to_you: true } });
  assert.equal(ceiling(parseExpense(view(review), id)), '6010');
  assert.equal(ceiling(parseExpense(waiting(''), id)), '6010');
  assert.equal(ceiling(parseExpense(waiting('', '4000'), id)), '4000');
  assert.equal(ceiling(parseExpense(waiting('5000', '900'), id)), '900');
  for (const amount of ['0', '6010', '7000', 4000, null, '']) {
    const bad = waiting('4000'); bad.approvals.given[0].approved_company_centavos = amount;
    assert.throws(() => parseExpense(bad, id), String(amount));
  }
  const silent = waiting('4000'); silent.approvals.given[0].reason = '';
  assert.throws(() => parseExpense(silent, id));
  const { c, calls } = client(permission, review, tail => tail.endsWith('/review/read') ? waiting('4000') : undefined);
  await c.open(id);
  for (const amount of ['', '4001', '6010']) await c.decide('APPROVE', why, amount);
  await c.decide('APPROVE', '', '4000');
  assert.equal(calls.length, 1);
  await c.decide('APPROVE', why, '4000');
  assert.equal(calls[1].body.approved_company_centavos, '4000');
});

test('B-BR-EMP-754: only the author asks for the approved amount by name', async () => {
  const author = client(own, partly), reviewer = client(permission, partly);
  await author.c.switchTo(true, true); await author.c.open(id); await reviewer.c.open(id);
  assert.deepEqual(author.calls.at(-1).body, { include_approved_amount: true });
  assert.deepEqual(reviewer.calls.at(-1).body, {});
  assert.equal(author.c.state.detail.approved, '4000'); assert.equal(author.c.state.items[0].approved, '4000');
});

test('B-BR-EMP-754: the lists of expenses and of a trip name the sent and the approved amount', () => {
  const text = item => shares(item).map(pair => pair.join(' ')).join(' · ').replaceAll('\u00a0', ' ');
  assert.equal(text(expenseRow(partView())), 'Parte da empresa enviada R$ 60,10 · Valor aprovado para a empresa R$ 40,00');
  assert.equal(text(expenseRow(view([...review, step(3, 'APPROVE')]))), 'Parte da empresa R$ 60,10');
  assert.equal(text(expenseRow(view(review))), 'Parte da empresa em análise R$ 60,10');
});
