import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { ApprovalLimits, parseApprovalLimits } = await load('approvallimits');
const org = uuid(1), operation = uuid(3), root = '/v1/orgs/' + org + '/approvals/policy/', at = '2026-12-22T09:00:00Z';
const none = { policy_revision: 0, default_levels: 1, second_from_centavos: 0, third_from_centavos: 0 };
const some = { policy_revision: 2, default_levels: 1, second_from_centavos: 50000, third_from_centavos: 500000, changed_at: at };
const who = (state = 'ACTIVE', permissions = ['org.settings.manage']) => ({ accountId: uuid(5), organization: { id: org, name: 'Empresa A', membershipId: uuid(6), state }, permissions });
function fixture(handler, authority = who()) {
  const calls = [];
  const c = new ApprovalLimits({ privatePost(path, body) { calls.push([path, body]); return handler(path, body); } }, () => {}, () => {});
  c.select(authority);
  return { c, calls };
}

test('B-BR-EMP-746: the approval limits use two exact private routes', async () => {
  const calls = [];
  const api = new CompanyApi(async path => {
    if (path.endsWith('/session/read')) return json({}, 401);
    if (path.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (path.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: at, expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(path); return json({});
  });
  await api.signIn('synthetic');
  for (const tail of ['read', 'save']) await api.privatePost(root + tail, {});
  for (const tail of ['', 'read/', 'save?x=1', 'delete', 'list']) await assert.rejects(api.privatePost(root + tail, {}), { kind: 'denied' });
  assert.deepEqual(calls, [root + 'read', root + 'save']);
});

test('B-BR-EMP-746: a limit is sent in exact centavos over the revision that was read, and blank removes it', async () => {
  let stored = none;
  const { c, calls } = fixture((path, body) => {
    if (path.endsWith('/read')) return stored;
    stored = { ...none, policy_revision: body.policy_revision + 1, second_from_centavos: body.second_from_centavos, third_from_centavos: body.third_from_centavos, changed_at: at };
    return { policy_revision: stored.policy_revision, replayed: false };
  });
  await c.load();
  assert.match(c.state.message, /não tem um valor/);
  await c.save({ second: '500,00', third: ' 5000 ' }, operation);
  assert.deepEqual(calls[1], [root + 'save', { schema_version: 1, operation_id: operation, policy_revision: 0, second_from_centavos: 50000, third_from_centavos: 500000 }]);
  assert.match(c.state.message, /em análise/);
  await c.save({ second: '500', third: '5000,0' }, uuid(4));
  assert.equal(calls.length, 3, 'nothing changed');
  await c.save({ second: '', third: '' }, uuid(4));
  assert.deepEqual([calls[3][1].policy_revision, calls[3][1].second_from_centavos, calls[3][1].third_from_centavos], [1, 0, 0]);
  assert.match(c.state.message, /retiradas/);
});

test('B-BR-EMP-746: a wrong amount never leaves the page', async () => {
  const { c, calls } = fixture(() => some);
  await c.load();
  for (const [second, third] of [['0', ''], ['-1', ''], ['1.000,00', ''], ['1,005', ''], ['abc', ''], ['', '100'], ['100', '100'], ['100', '99,99'], ['100', '0'], ['10000000000,01', '']]) {
    await c.save({ second, third }, operation);
    assert.match(c.state.message, /Informe os valores|precisa ser maior/, second + ' ' + third);
  }
  assert.equal(calls.length, 1);
});

test('B-BR-EMP-746: a stale form is cleared, and a lost answer repeats the same request', async () => {
  const stale = fixture(path => { if (path.endsWith('/save')) throw new ApiError('conflict', 'CONFLICT'); return some; });
  await stale.c.load(); await stale.c.save({ second: '1', third: '' }, operation);
  assert.equal(stale.c.state.limits, null); assert.equal(stale.c.retryable, false); assert.match(stale.c.state.message, /mudou/);
  let tries = 0;
  const lost = fixture(path => {
    if (path.endsWith('/read')) return tries ? { ...some, policy_revision: 3 } : some;
    if (!tries++) throw new ApiError('unavailable');
    return { policy_revision: 3, replayed: true };
  });
  await lost.c.load(); await lost.c.save({ second: '1', third: '' }, operation);
  assert.equal(lost.c.retryable, true);
  await lost.c.retry();
  assert.deepEqual(lost.calls[1], lost.calls[2]); assert.equal(lost.c.state.limits.revision, 3);
});

test('B-BR-EMP-746: only who manages the settings of an active company changes the limits', async () => {
  for (const permissions of [['org.settings.read'], ['exp.expense.review']]) {
    const { c, calls } = fixture(() => some, who('ACTIVE', permissions));
    await c.load(); assert.equal(calls.length, 0);
  }
  const closed = fixture(() => some, who('SUSPENDED'));
  await closed.c.load(); await closed.c.save({ second: '1', third: '' }, operation);
  assert.equal(closed.calls.length, 1);
});

test('B-BR-EMP-746: an incomplete or contradictory answer is refused', () => {
  assert.deepEqual(parseApprovalLimits(some), { revision: 2, levels: 1, second: 50000, third: 500000, at });
  for (const patch of [{ policy_revision: -1 }, { policy_revision: 0 }, { default_levels: 0 }, { default_levels: 4 }, { second_from_centavos: 0 }, { second_from_centavos: '50000' },
    { third_from_centavos: 50000 }, { third_from_centavos: 1.5 }, { changed_at: undefined }, { changed_at: 'yesterday' }]) assert.throws(() => parseApprovalLimits({ ...some, ...patch }), JSON.stringify(patch));
});
