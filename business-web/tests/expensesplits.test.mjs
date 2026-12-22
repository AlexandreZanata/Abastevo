import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { compile, uuid, json, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { ExpenseSplits, equalParts, parseSplit } = await load('expensesplits');
const org = uuid(1), expense = uuid(2), operation = uuid(3), north = uuid(11), south = uuid(12), farm = uuid(13), at = '2026-12-22T09:00:00Z';
const root = '/v1/orgs/' + org + '/', path = root + 'expenses/' + expense + '/split/';
const part = (id, name, amount_centavos) => ({ target_id: id, name, code: '', amount_centavos });
const version = (split_version, in_effect, parts, more = {}) => ({ split_version, dimension: 'ASSET', amount_centavos: '5001', reason: 'Uma apólice', recorded_at: at, in_effect, parts, ...more });
const whole = { expense_id: expense, state: 'APPROVED', sequence: 3, split_version: 0, amount_centavos: '5001', asset: { id: uuid(9), name: 'Caminhão', code: 'ABC1D23' }, versions: [] };
const divided = { ...whole, split_version: 1, versions: [version(1, true, [part(north, 'Norte', '2501'), part(south, 'Sul', '2500')])] };
const who = (state = 'ACTIVE', permissions = ['exp.expense.review', 'fleet.asset.read', 'org.settings.read']) => ({ accountId: uuid(5), organization: { id: org, name: 'Empresa A', membershipId: uuid(6), state }, permissions });
function fixture(answers, authority = who()) {
  const calls = [];
  const c = new ExpenseSplits({ privatePost(p, body) { calls.push([p, body]); return answers(p, body); } }, () => {}, () => {});
  c.follow({ id: expense, revision: 3 }, authority);
  return { c, calls };
}
// Two places on screen, without the lists of the fleet.
async function drafted(c, amounts) {
  await c.load();
  c.state.dimension = 'ASSET'; c.state.choices = [{ id: north, name: 'Norte' }, { id: south, name: 'Sul' }, { id: farm, name: 'Fazenda' }];
  for (const [i, id] of [north, south].entries()) { c.add(id); c.type(id, amounts[i]); }
}

test('B-BR-EMP-800: the split uses two exact private routes', async () => {
  const calls = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: at, expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(p); return json({});
  });
  await api.signIn('synthetic');
  for (const tail of ['read', 'save']) await api.privatePost(path + tail, {});
  for (const p of [path, path + 'list', path + 'save/', path + 'read?x=1', root + 'expenses/split/save', root + 'expenses/mine/split/save', path.replace('expenses', 'fuelings') + 'read']) await assert.rejects(api.privatePost(p, {}), { kind: 'denied' }, p);
  assert.deepEqual(calls, [path + 'read', path + 'save']);
});

test('B-BR-EMP-801: equal parts are the ones of the allocator of the server', () => {
  const vectors = JSON.parse(fs.readFileSync(new URL('../../contracts/testdata/enterprise/expense/split-equal-v1.json', import.meta.url)));
  assert.ok(vectors.length > 4);
  for (const { amount_centavos, parts } of vectors) assert.deepEqual(equalParts(amount_centavos, parts.length), parts, amount_centavos);
});

test('a split that does not add up, or that is stale and current at once, is never shown', () => {
  assert.equal(parseSplit(divided, expense).current.parts[0].name, 'Norte');
  assert.equal(parseSplit({ ...whole, cost_centre: { id: uuid(8), name: 'Obra', code: 'OB-1' } }, expense).centre, 'Obra · OB-1');
  const { amount_centavos: _, ...open } = whole;
  assert.equal(parseSplit({ ...open, state: 'IN_REVIEW' }, expense).total, '');
  const good = divided.versions[0];
  for (const [name, bad] of Object.entries({
    'another expense': { ...divided, expense_id: uuid(99) },
    'missing version': { ...divided, split_version: 2 },
    'amount under review': { ...whole, state: 'IN_REVIEW' },
    'sum': { ...divided, versions: [{ ...good, parts: [part(north, 'Norte', '2501'), part(south, 'Sul', '2499')] }] },
    'one part': { ...divided, versions: [{ ...good, parts: [part(north, 'Norte', '5001')] }] },
    'repeated place': { ...divided, versions: [{ ...good, parts: [part(north, 'Norte', '2501'), part(north, 'Norte', '2500')] }] },
    'stale amount': { ...divided, amount_centavos: '4000' },
    'ended in use': { ...divided, versions: [{ ...good, dimension: 'NONE', parts: [] }] },
    'earlier in use': { ...divided, split_version: 2, versions: [good, { ...good, split_version: 2, in_effect: false }] },
    'number': { ...whole, amount_centavos: 5001 },
    'dimension': { ...divided, versions: [{ ...good, dimension: 'UNIT' }] },
    'no reason': { ...divided, versions: [{ ...good, reason: '' }] },
  })) assert.throws(() => parseSplit(bad, expense), { kind: 'unavailable' }, name);
});

test('B-BR-EMP-801: exact parts are sent over both versions on screen, and the total is read again', async () => {
  let stored = whole;
  const { c, calls } = fixture((p, body) => {
    if (p.endsWith('/read')) return stored;
    stored = divided;
    return { split_version: body.split_version + 1, replayed: false };
  });
  await drafted(c, ['25,01', '']);
  assert.equal(c.rest, 2500n);
  await c.save('Uma apólice', operation);
  assert.match(c.state.message, /parte de cada destino/);
  c.type(south, '25,01');
  assert.equal(c.rest, -1n);
  await c.save('Uma apólice', operation);
  assert.match(c.state.message, /somar o valor aprovado/);
  c.type(south, '25,001');
  assert.equal(c.rest, null);
  c.type(south, '25');
  assert.equal(c.rest, 0n);
  await c.save(' ', operation);
  assert.match(c.state.message, /motivo/);
  assert.equal(calls.length, 1, 'a wrong split was sent');
  await c.save('Uma apólice', operation);
  assert.deepEqual(calls[1], [path + 'save', { schema_version: 1, operation_id: operation, revision: 3, split_version: 0, dimension: 'ASSET', parts: [{ target_id: north, amount_centavos: '2501' }, { target_id: south, amount_centavos: '2500' }], reason: 'Uma apólice' }]);
  assert.match(c.state.message, /total da empresa não mudou/);
  assert.deepEqual(c.state.parts.map(p => p.amount), ['25,01', '25,00']);
  await c.save('Uma apólice', uuid(4));
  assert.match(c.state.message, /já está em uso/);
  assert.equal(calls.length, 3);
});

test('equal parts fill the fields, and a place is included once', async () => {
  const { c } = fixture(() => whole);
  await drafted(c, ['1', '2']);
  c.add(north); c.add(uuid(77)); c.add(farm);
  assert.equal(c.state.parts.length, 3);
  c.level();
  assert.deepEqual(c.state.parts.map(p => p.amount), ['16,67', '16,67', '16,67']);
  c.remove(farm); c.level();
  assert.deepEqual(c.state.parts.map(p => p.amount), ['25,01', '25,00']);
  c.remove(south); c.level();
  assert.match(c.state.message, /pelo menos dois/);
});

test('a list of places that fails keeps what was typed', async () => {
  let broken = true;
  const { c, calls } = fixture((p, body) => {
    if (p.endsWith('/split/read')) return whole;
    assert.deepEqual([p, body.kind], [root + 'settings/places/list', 'COST_CENTRE']);
    if (broken) throw new ApiError('unavailable');
    return { data_mode: 'SYNTHETIC', items: [{ id: farm, name: 'Fazenda', code: 'FZ' }], next_cursor: '' };
  });
  await drafted(c, ['1', '2']);
  await c.choose('COST_CENTRE');
  assert.match(c.state.message, /consultar os destinos/);
  assert.deepEqual([c.state.dimension, c.state.parts.length], ['ASSET', 2]);
  broken = false;
  await c.choose('COST_CENTRE');
  assert.deepEqual([c.state.dimension, c.state.parts.length, c.state.choices[0].name], ['COST_CENTRE', 0, 'Fazenda · FZ']);
  assert.equal(calls.length, 3);
});

test('ending a split sends no part and keeps the earlier version on screen', async () => {
  let stored = divided;
  const { c, calls } = fixture((p, body) => {
    if (p.endsWith('/read')) return stored;
    stored = { ...divided, split_version: 2, versions: [{ ...divided.versions[0], in_effect: false }, version(2, false, [], { dimension: 'NONE', reason: 'Era só de um' })] };
    return { split_version: 2, replayed: false };
  });
  await c.load();
  await c.end('', operation);
  assert.equal(calls.length, 1);
  await c.end('Era só de um', operation);
  assert.deepEqual([calls[1][1].dimension, calls[1][1].parts, calls[1][1].split_version], ['NONE', [], 1]);
  assert.equal(c.state.view.current, null);
  assert.equal(c.state.view.versions.length, 2);
  await c.end('De novo', uuid(4));
  assert.equal(calls.length, 3);
});

test('B-BR-EMP-806: a full budget keeps the parts for a correction, and a change by somebody else drops them', async () => {
  let error = new ApiError('conflict', 'BUDGET_EXCEEDED');
  const { c } = fixture(p => { if (p.endsWith('/read')) return whole; throw error; });
  await drafted(c, ['25,01', '25']);
  await c.save('Uma apólice', operation);
  assert.match(c.state.message, /limite do orçamento/);
  assert.deepEqual(c.state.parts.map(p => p.amount), ['25,01', '25']);
  error = new ApiError('conflict', 'SELF_APPROVAL');
  await c.save('Uma apólice', uuid(4));
  assert.match(c.state.message, /Outra pessoa/);
  assert.equal(c.state.parts.length, 0);
  assert.equal(c.retryable, false);
});

test('a lost answer is sent again as the same operation', async () => {
  let stored = whole, lost = true;
  const { c, calls } = fixture((p, body) => {
    if (p.endsWith('/read')) return stored;
    stored = divided;
    if (lost) { lost = false; throw new ApiError('unavailable'); }
    return { split_version: 1, replayed: true };
  });
  await drafted(c, ['25,01', '25']);
  await c.save('Uma apólice', operation);
  assert.ok(c.retryable);
  await c.retry();
  assert.deepEqual(calls[1], calls[2]);
  assert.equal(c.state.view.version, 1);
});

test('B-BR-EMP-800 and 808: only who reviews the whole company divides, and another expense drops what was typed', async () => {
  for (const authority of [who('ACTIVE', ['fleet.asset.read']), { ...who('ACTIVE', []), scoped: ['exp.expense.review'] }, null]) {
    const { c, calls } = fixture(() => whole, authority);
    await c.load();
    assert.equal(c.state.authority, null);
    assert.equal(calls.length, 0);
  }
  const suspended = fixture(() => divided, who('SUSPENDED'));
  await suspended.c.load();
  await suspended.c.end('Não pode', operation);
  assert.equal(suspended.calls.length, 1, 'a suspended company changed a split');
  const answer = deferred(), { c, calls } = fixture(() => answer.promise);
  const pending = c.load();
  c.follow({ id: uuid(50), revision: 3 }, who());
  answer.resolve(divided); await pending;
  assert.equal(c.state.view, null, 'the split of another expense appeared');
  c.follow(null, null);
  assert.equal(c.state.authority, null);
  assert.equal(calls.length, 1);
});
