import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { parseOverrun } = await load('overruns');
const { Budgets } = await load('budgets');
const { ExpenseReviews } = await load('expensereviews');
const { FuelReviews } = await load('fuelreviews');
const org = uuid(1), base = '/v1/orgs/' + org + '/', at = '2026-12-22T09:00:00Z', id = uuid(20), asset = uuid(23), unit = uuid(24);
const who = (permissions, state = 'ACTIVE') => ({ accountId: uuid(5), organization: { id: org, name: 'Empresa A', membershipId: uuid(6), state }, permissions });
const line = { line_id: uuid(30), period_start: '2026-12-01', period_end: '2027-01-01', dimension: 'ORGANIZATION', target_id: '', category: 'MAINTENANCE', limit_centavos: '20000', over_centavos: '15000' };
const budget = { policy_revision: 3, maximum_centavos: '50000', lines: [line] };
const refusal = (code, value) => [{ field: 'budget_exception', code, ...(value && { budget: value }) }];
const AVAILABLE = parseOverrun(refusal('AVAILABLE', budget));
const exceeded = facts => new ApiError('conflict', 'BUDGET_EXCEEDED', [], facts);

async function signedIn(answer) {
  const calls = [];
  const api = new CompanyApi(async (path, init) => {
    if (path.endsWith('/session/read')) return json({}, 401);
    if (path.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (path.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: at, expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(path); return answer(path, init);
  });
  await api.signIn('synthetic');
  return { api, calls };
}

test('B-BR-EMP-790: the rule and the approvals above a line use three exact private routes', async () => {
  const { api, calls } = await signedIn(() => json({}));
  const root = base + 'budgets/', routes = ['overrun/read', 'overrun/save', 'lines/' + uuid(30) + '/exceptions/list'].map(tail => root + tail);
  for (const path of routes) await api.privatePost(path, {});
  for (const tail of ['overrun', 'overrun/list', 'overrun/read/', 'overrun/save?x=1', 'lines/exceptions/list', 'lines/' + uuid(30) + '/exceptions', 'lines/' + uuid(30) + '/exceptions/create', 'lines/x/exceptions/list']) {
    await assert.rejects(api.privatePost(root + tail, {}), { kind: 'denied' }, tail);
  }
  assert.deepEqual(calls, routes);
});

test('B-BR-EMP-795: the transport keeps the facts of a budget refusal, and only of a budget refusal', async () => {
  let error = { code: 'BUDGET_EXCEEDED', message: 'x', details: refusal('AVAILABLE', budget), trace_id: '' };
  const { api } = await signedIn(() => json({ error }, 409));
  const refused = () => api.privatePost(base + 'expenses/' + id + '/review/decide', {}).then(() => assert.fail('accepted'), e => e);
  let e = await refused();
  assert.deepEqual([e.kind, e.code, e.fields], ['conflict', 'BUDGET_EXCEEDED', []]);
  assert.deepEqual(e.overrun, { who: 'AVAILABLE', revision: 3, maximum: '50000', lines: [
    { id: uuid(30), start: '2026-12-01', end: '2027-01-01', dimension: 'ORGANIZATION', target: '', category: 'MAINTENANCE', limit: '20000', over: '15000' }] });
  for (const patch of [{ code: 'CONFLICT' }, { details: [] }, { details: 'x' }, { details: refusal('AVAILABLE') }]) {
    error = { ...error, details: refusal('AVAILABLE', budget), code: 'BUDGET_EXCEEDED', ...patch };
    e = await refused();
    assert.equal(e.overrun, null, JSON.stringify(patch));
    assert.equal(e.kind, 'conflict');
  }
});

test('B-BR-EMP-795: an incomplete or contradictory refusal offers no exception', () => {
  assert.deepEqual(parseOverrun(refusal('OTHER_PERSON')), { who: 'OTHER_PERSON', revision: 0, maximum: '0', lines: [] });
  assert.equal(parseOverrun(refusal('ABOVE_MAXIMUM', { ...budget, maximum_centavos: '14999' })).who, 'ABOVE_MAXIMUM');
  assert.equal(parseOverrun(refusal('AVAILABLE', { ...budget, maximum_centavos: '0' })).maximum, '0');
  const lines = patch => refusal('AVAILABLE', { ...budget, lines: [{ ...line, ...patch }] });
  for (const details of [null, [], {}, [null], refusal('LATER', budget), refusal('OTHER_PERSON', budget), refusal('AVAILABLE'), [...refusal('AVAILABLE', budget), ...refusal('AVAILABLE', budget)],
    [{ ...refusal('AVAILABLE', budget)[0], field: 'reason' }], refusal('ABOVE_MAXIMUM', budget), refusal('AVAILABLE', { ...budget, maximum_centavos: '14999' }), refusal('AVAILABLE', { ...budget, policy_revision: 0 }),
    refusal('AVAILABLE', { ...budget, maximum_centavos: 50000 }), refusal('AVAILABLE', { ...budget, lines: [] }), refusal('AVAILABLE', { ...budget, lines: [line, line] }),
    ...[{ line_id: 'x' }, { over_centavos: '0' }, { over_centavos: 15000 }, { over_centavos: '-1' }, { over_centavos: '1.5' }, { limit_centavos: '' }, { period_end: '2026-12-01' }, { period_start: '2026-02-30' },
      { dimension: 'TEAM' }, { dimension: 'UNIT' }, { target_id: unit }, { category: 'fuel' }, { category: undefined }].map(lines)]) assert.equal(parseOverrun(details), null, JSON.stringify(details));
});

const stamp = { recorded_at: at, reason: '' }, values = { category: 'MAINTENANCE', payer: 'COMPANY', paid_centavos: '35000', company_centavos: '35000', revision: 1 };
const steps = [{ ...values, ...stamp, sequence: 1, kind: 'SUBMIT', state: 'SUBMITTED' }, { ...values, ...stamp, sequence: 2, kind: 'OPEN', state: 'IN_REVIEW' }];
function expense(decide, permissions = ['exp.expense.review'], other = () => undefined) {
  const calls = [], lost = [];
  let history = steps;
  const c = new ExpenseReviews({ async privatePost(path, body, signal) {
    calls.push({ tail: path.slice(base.length), body, signal });
    if (path.endsWith('/review/decide')) {
      await decide(body, calls);
      history = [...steps, { ...values, ...stamp, sequence: 3, kind: 'APPROVE', state: 'APPROVED', reason: body.reason }];
      return { sequence: 3, revision: 1, state: 'APPROVED', replayed: false };
    }
    if (path.endsWith('/review/read')) { const { reason: _r, recorded_at: _a, kind: _k, ...now } = history.at(-1); return { ...now, expense_id: id, asset_id: asset, reporting_day: '2026-12-10', history, attachments: [] }; }
    const reply = other(path.slice(base.length), body);
    if (reply) return reply;
    throw new ApiError('denied');
  } }, () => {}, message => lost.push(message));
  c.select(who(permissions));
  return { c, calls, lost, decisions: () => calls.filter(v => v.tail.endsWith('/decide')).map(v => v.body) };
}

test('B-BR-EMP-791: the exception is the refused approval again, with the lines on screen and its own operation', async () => {
  const { c, decisions } = expense(body => { if (!body.budget_exception) throw exceeded(AVAILABLE); });
  await c.open(id); await c.decide('APPROVE', 'Conferido');
  assert.equal(c.state.detail.review, 'IN_REVIEW'); assert.equal(c.state.phase, 'failed'); assert.equal(c.retryable, false);
  assert.equal(c.state.overrun.who, 'AVAILABLE'); assert.match(c.state.message, /passa do orçamento/);
  for (const reason of ['', '   ', 'a'.repeat(281), 'linha\nnova']) { await c.except(reason); assert.match(c.state.message, /motivo da exceção/i); assert.ok(c.state.overrun); }
  assert.equal(decisions().length, 1);
  await c.except('Pneu estourou na estrada');
  const [first, second] = decisions();
  assert.notEqual(second.operation_id, first.operation_id);
  assert.deepEqual(second, { ...first, operation_id: second.operation_id, budget_exception: { policy_revision: 3, reason: 'Pneu estourou na estrada', lines: [{ line_id: uuid(30), over_centavos: '15000' }] } });
  assert.equal(c.state.detail.review, 'APPROVED'); assert.equal(c.state.overrun, null); assert.match(c.state.message, /exceção/);
  await c.except('De novo'); assert.equal(decisions().length, 2);
});

test('B-BR-EMP-794: amounts that moved ask for a new confirmation, and an exception that is not needed is not kept', async () => {
  const moved = parseOverrun(refusal('AVAILABLE', { ...budget, policy_revision: 4, lines: [{ ...line, over_centavos: '23000' }] }));
  const again = expense(body => { if (!body.budget_exception) throw exceeded(AVAILABLE); if (body.budget_exception.policy_revision === 3) throw exceeded(moved); });
  await again.c.open(id); await again.c.decide('APPROVE', ''); await again.c.except('Pneu');
  assert.match(again.c.state.message, /mudou/); assert.equal(again.c.state.overrun.lines[0].over, '23000');
  await again.c.except('Pneu');
  assert.deepEqual(again.decisions().map(b => b.budget_exception?.lines[0].over_centavos), [undefined, '15000', '23000']);
  assert.equal(again.c.state.detail.review, 'APPROVED');
  const unneeded = expense(body => { throw body.budget_exception ? new ApiError('conflict', 'CONFLICT') : exceeded(AVAILABLE); });
  await unneeded.c.open(id); await unneeded.c.decide('APPROVE', ''); await unneeded.c.except('Pneu');
  assert.equal(unneeded.c.state.overrun, null); assert.equal(unneeded.c.state.detail.review, 'IN_REVIEW');
  assert.match(unneeded.c.state.message, /A exceção não foi registrada/); assert.equal(unneeded.c.retryable, false);
});

test('B-BR-EMP-795: who may not decide, or a line above the maximum, is told so and sends nothing', async () => {
  const above = parseOverrun(refusal('ABOVE_MAXIMUM', { ...budget, maximum_centavos: '10000' }));
  for (const [facts, text] of [[parseOverrun(refusal('OTHER_PERSON')), /outra pessoa/], [above, /máximo/]]) {
    const { c, decisions } = expense(() => { throw exceeded(facts); });
    await c.open(id); await c.decide('APPROVE', '');
    assert.match(c.state.message, text); assert.equal(c.state.overrun.who, facts.who);
    await c.except('Pneu'); await c.retry();
    assert.equal(decisions().length, 1);
  }
  const off = expense(() => { throw exceeded(null); });
  await off.c.open(id); await off.c.decide('APPROVE', '');
  assert.equal(off.c.state.overrun, null); assert.match(off.c.state.message, /saldo insuficiente/i);
});

test('B-BR-EMP-791: a lost answer repeats the same exception, and another choice or scope drops it', async () => {
  let tries = 0;
  const lost = expense(body => { if (!body.budget_exception) throw exceeded(AVAILABLE); if (!tries++) throw new ApiError('unavailable'); });
  await lost.c.open(id); await lost.c.decide('APPROVE', ''); await lost.c.except('Pneu');
  assert.ok(lost.c.retryable); assert.equal(lost.c.state.overrun, null);
  await lost.c.retry();
  assert.deepEqual(lost.decisions()[1], lost.decisions()[2]); assert.equal(lost.c.state.detail.review, 'APPROVED');
  for (const leave of [c => c.dismiss(), c => c.open(id), c => c.select(who(['exp.expense.review'])), c => c.clear()]) {
    const { c, decisions } = expense(() => { throw exceeded(AVAILABLE); });
    await c.open(id); await c.decide('APPROVE', ''); assert.ok(c.state.overrun);
    await leave(c); assert.equal(c.state.overrun, null);
    await c.except('Pneu'); assert.equal(decisions().length, 1);
  }
});

test('a line is named only by what the person may already read, and a failed name never hides the refusal', async () => {
  const facts = parseOverrun(refusal('AVAILABLE', { ...budget, lines: [line, ...['UNIT', 'COST_CENTRE', 'ASSET', 'EMPLOYEE'].map((dimension, i) => ({ ...line, line_id: uuid(31 + i), dimension, target_id: uuid(41 + i) }))] }));
  const read = (tail, body) => tail === 'settings/places/list' ? body.kind === 'UNIT' ? { items: [{ id: uuid(41), name: 'Filial', code: 'F1' }], next_cursor: '' } : { items: [{ id: uuid(99), name: 'Outro', code: 'X' }], next_cursor: '' } :
    tail === 'fleet/assets/' + uuid(43) + '/read' ? { id: uuid(43), name: 'Caminhão', fleet_number: 'FR-1' } : undefined;
  const all = expense(() => { throw exceeded(facts); }, ['exp.expense.review', 'org.settings.read', 'fleet.asset.read', 'idn.employee.read'], (tail, body) => tail === 'fleet/assets/' + asset + '/read' ? { id: asset, name: 'Carro' } : read(tail, body));
  await all.c.open(id); await all.c.decide('APPROVE', '');
  assert.deepEqual(all.c.state.overrun.names, { [uuid(41)]: 'Filial · F1', [uuid(43)]: 'Caminhão · FR-1' });
  const none = expense(() => { throw exceeded(facts); });
  await none.c.open(id); await none.c.decide('APPROVE', '');
  assert.deepEqual(none.c.state.overrun.names, {}); assert.equal(none.calls.length, 2);
  const expired = expense(() => { throw exceeded(facts); }, ['exp.expense.review', 'org.settings.read'], () => { throw new ApiError('unauthenticated'); });
  await expired.c.open(id); await expired.c.decide('APPROVE', '');
  assert.equal(expired.lost.length, 1); assert.equal(expired.c.state.detail, null);
});

test('B-BR-EMP-791: a correction of a fueling keeps its proposal and notes when it becomes an exception', async () => {
  const amendment = uuid(50), first = { quantity: '20000', paid_centavos: '12000', fill: 'FULL', revision: 1 };
  const step = (sequence, kind, state) => ({ ...first, sequence, kind, state, reason: '', recorded_at: at, warning_notes: {}, fuel_entered_tank: null });
  const view = { ...first, fueling_id: id, asset_id: asset, product: 'DIESEL_S10', unit: 'L', reporting_day: '2026-12-10', sequence: 3, state: 'APPROVED', amendment_pending: true,
    history: [step(1, 'SUBMIT', 'SUBMITTED'), step(2, 'OPEN', 'IN_REVIEW'), step(3, 'APPROVE', 'APPROVED')], warnings: [], suspected_duplicate: false, duplicates: [], attachments: [], voidable: false, amount_locked: false,
    amendments: [{ amendment_id: amendment, state: 'PENDING', quantity: '21000', paid_centavos: '19000', fill: 'FULL', reason: 'Leitura', sequence: 3, recorded_at: at, decision_reason: '', mine: false, warnings: ['ARITHMETIC_MISMATCH'], similar: [] }] };
  const sent = [];
  const c = new FuelReviews({ async privatePost(path, body) {
    if (path.endsWith('/amendments/decide')) { sent.push(body); throw exceeded(AVAILABLE); }
    return structuredClone(view);
  } }, () => {}, () => {});
  c.select(who(['fuel.fueling.review'])); await c.open(id);
  assert.ok(c.state.detail, c.state.message);
  await c.decideAmendment('APPROVE', '', { ARITHMETIC_MISMATCH: 'Desconto' }); await c.except('Leitura corrigida');
  assert.equal(sent.length, 2); assert.equal(sent[1].amendment_id, amendment);
  assert.deepEqual(sent.map(v => v.warning_notes), Array(2).fill({ ARITHMETIC_MISMATCH: 'Desconto' })); assert.equal(sent[1].budget_exception.reason, 'Leitura corrigida');
});

const MANAGE = ['budg.budget.manage'], none = { policy_revision: 0, allowed: false, maximum_centavos: '0' }, some = { policy_revision: 3, allowed: true, maximum_centavos: '50000', changed_at: at };
function rules(handler, authority = who(MANAGE)) {
  const calls = [];
  const c = new Budgets({ async privatePost(path, body) { calls.push([path.slice(base.length), body]); return handler(path, body); } }, () => {}, () => {});
  c.select(authority);
  return { c, calls };
}

test('B-BR-EMP-790: the rule is sent whole, in exact centavos, over the revision on screen', async () => {
  let stored = none;
  const { c, calls } = rules((path, body) => {
    if (path.endsWith('/read')) return stored;
    stored = { policy_revision: body.policy_revision + 1, allowed: body.allowed, maximum_centavos: body.maximum_centavos, changed_at: at };
    return { policy_revision: stored.policy_revision, replayed: false };
  });
  await c.saveRule(true, '', uuid(9)); assert.equal(calls.length, 0, 'nothing on screen to change');
  await c.loadRule(); assert.equal(c.state.rule.allowed, false);
  for (const maximum of ['0', '-1', '1.000,00', '1,005', 'abc', '10000000000,01']) { await c.saveRule(true, maximum, uuid(9)); assert.match(c.state.message, /máximo/); }
  await c.saveRule(false, '', uuid(9)); assert.match(c.state.message, /já está em uso/);
  assert.equal(calls.length, 1);
  await c.saveRule(true, ' 500,00 ', uuid(9));
  assert.deepEqual(calls[1], ['budgets/overrun/save', { schema_version: 1, operation_id: uuid(9), policy_revision: 0, allowed: true, maximum_centavos: '50000' }]);
  assert.deepEqual(c.state.rule, { revision: 1, allowed: true, maximum: '50000', at });
  await c.saveRule(true, '', uuid(10)); assert.equal(calls[3][1].maximum_centavos, '0');
  await c.saveRule(false, '12', uuid(11)); assert.deepEqual([calls[5][1].allowed, calls[5][1].maximum_centavos], [false, '0'], 'a maximum has no meaning without the permission');
});

test('B-BR-EMP-790: a contradictory rule is not shown, a stale one is cleared and a closed company changes nothing', async () => {
  for (const patch of [{ policy_revision: -1 }, { policy_revision: 0 }, { allowed: 'yes' }, { allowed: false }, { maximum_centavos: 50000 }, { maximum_centavos: '05' }, { changed_at: undefined }, { changed_at: 'yesterday' }]) {
    const { c } = rules(() => ({ ...some, ...patch })); await c.loadRule(); assert.equal(c.state.rule, null, JSON.stringify(patch));
  }
  const stale = rules(path => { if (path.endsWith('/save')) throw new ApiError('conflict', 'CONFLICT'); return some; });
  await stale.c.loadRule(); await stale.c.saveRule(false, '', uuid(9));
  assert.equal(stale.c.state.rule, null); assert.equal(stale.c.retryable, false); assert.match(stale.c.state.message, /mudou/);
  const closed = rules(() => some, who(MANAGE, 'SUSPENDED'));
  await closed.c.loadRule(); await closed.c.saveRule(false, '', uuid(9)); assert.equal(closed.calls.length, 1);
  const other = rules(() => some, who(['exp.expense.review'])); await other.c.loadRule(); assert.equal(other.calls.length, 0);
});

test('B-BR-EMP-793: a line counts and lists the approvals that passed it', async () => {
  const row = { line_id: uuid(30), period_start: '2026-12-01', period_end: '2027-01-01', dimension: 'ORGANIZATION', limit_centavos: '20000', consumed_centavos: '35000', pending_centavos: '0', held_centavos: '0',
    available_centavos: '-15000', over_committed: true, exception_count: 2 };
  const item = { operation_id: uuid(60), record_kind: 'EXPENSE', record_id: id, sequence: 3, over_centavos: '15000', reason: 'Pneu estourou', recorded_at: at };
  const { c, calls } = rules((path, body) => path.endsWith('lines/list') ? { data_mode: 'SYNTHETIC', lines: [row], next_cursor: '' } :
    body.cursor ? { data_mode: 'SYNTHETIC', items: [{ ...item, operation_id: uuid(61), record_kind: 'FUELING' }], next_cursor: '' } : { data_mode: 'SYNTHETIC', items: [item], next_cursor: 'next' });
  await c.list(); assert.equal(c.state.lines[0].exceptions, 2);
  await c.exceptions(uuid(77)); assert.equal(calls.length, 1, 'only a line on screen');
  await c.exceptions(uuid(30));
  assert.deepEqual(calls[1], ['budgets/lines/' + uuid(30) + '/exceptions/list', { limit: 20 }]);
  assert.deepEqual(c.state.passed.items[0], { operation: uuid(60), kind: 'EXPENSE', record: id, over: '15000', reason: 'Pneu estourou', at });
  assert.equal(c.state.lines.length, 1);
  await c.exceptions(uuid(30), true);
  assert.equal(calls[2][1].cursor, 'next'); assert.deepEqual(c.state.passed.items.map(v => v.kind), ['EXPENSE', 'FUELING']); assert.equal(c.state.passed.cursor, '');
  await c.list(); assert.equal(c.state.passed, null);
  for (const patch of [{ record_kind: 'TRIP' }, { over_centavos: '0' }, { over_centavos: 1 }, { reason: '' }, { recorded_at: 'x' }, { record_id: 'x' }, { sequence: 0 }]) {
    const bad = rules(path => path.endsWith('lines/list') ? { data_mode: 'SYNTHETIC', lines: [row], next_cursor: '' } : { data_mode: 'SYNTHETIC', items: [{ ...item, ...patch }], next_cursor: '' });
    await bad.c.list(); await bad.c.exceptions(uuid(30)); assert.equal(bad.c.state.passed, null, JSON.stringify(patch));
  }
  for (const exception_count of [-1, 1.5, '2']) {
    const bad = rules(() => ({ data_mode: 'SYNTHETIC', lines: [{ ...row, exception_count }], next_cursor: '' })); await bad.c.list(); assert.equal(bad.c.state.lines.length, 0);
  }
});
