import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { ExpenseCategories, ExpenseCategory, categoryName, parseCategories, parseChoice } = await load('expensecategories');
const org = uuid(1), expense = uuid(2), operation = uuid(3), wash = uuid(11), tyres = uuid(12), at = '2026-12-22T09:00:00Z';
const root = '/v1/orgs/' + org + '/', path = root + 'expenses/' + expense + '/category/';
const item = (category_id, name, more = {}) => ({ category_id, category_version: 1, category: 'OTHER', name, state: 'ACTIVE', changed_at: at, ...more });
const catalogue = { items: [item(wash, 'Lavagem'), item(tyres, 'Pneus', { category: 'MAINTENANCE', state: 'RETIRED', category_version: 2 })], limit: 100 };
const option = (category_id, name, category_version = 1) => ({ category_id, category_version, name });
const chosen = (choice_revision, id, name, in_effect, more = {}) => ({ choice_revision, category: 'OTHER', category_id: id, category_version: 1, name, recorded_at: at, in_effect, ...more });
const removed = { choice_revision: 2, category: 'OTHER', recorded_at: at, in_effect: false };
const plain = { expense_id: expense, sequence: 2, category: 'OTHER', choice_revision: 0, choices: [], options: [option(wash, 'Lavagem'), option(tyres, 'Pneus')] };
const washed = { ...plain, choice_revision: 1, choices: [chosen(1, wash, 'Lavagem', true)] };
const who = (more = {}) => ({ accountId: uuid(5), organization: { id: org, name: 'Empresa A', membershipId: uuid(6), state: 'ACTIVE' }, permissions: ['org.settings.manage', 'exp.expense.review'], ...more });
function fixture(Panel, answers, authority = who()) {
  const calls = [], lost = [];
  const c = new Panel({ privatePost(p, body) { calls.push([p, body]); return answers(p, body); } }, () => {}, message => lost.push(message));
  if (Panel === ExpenseCategory) c.follow({ id: expense, revision: 2 }, authority); else c.select(authority);
  return { c, calls, lost };
}

test('B-BR-EMP-814: the categories use four exact private routes', async () => {
  const calls = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: at, expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(p); return json({});
  });
  await api.signIn('synthetic');
  const good = [path + 'read', path + 'set', root + 'expense-categories/list', root + 'expense-categories/save'];
  for (const p of good) await api.privatePost(p, {});
  for (const p of [path, path + 'save', path + 'list', path + 'read?x=1', root + 'expenses/category/set', path.replace('expenses', 'fuelings') + 'read', root + 'expense-categories/read', root + 'expense-categories/' + wash + '/save', root + 'expense-categories'])
    await assert.rejects(api.privatePost(p, {}), { kind: 'denied' }, p);
  assert.deepEqual(calls, good);
});

test('B-BR-EMP-810: a name is sent as the server keeps it', () => {
  assert.equal(categoryName('  Lavagem \u00a0 completa '), 'Lavagem completa');
  assert.equal(categoryName('A\u0301gua'), 'Água');
  assert.equal(categoryName('é'.repeat(60)), 'é'.repeat(60));
  for (const bad of ['', '   ', 'é'.repeat(61), 'Lava\u200bgem', 'Lava\u0000gem', 'Lava\u202egem']) assert.equal(categoryName(bad), '', JSON.stringify(bad));
});

test('a catalogue or a choice that contradicts itself is never shown', () => {
  assert.deepEqual(parseCategories(catalogue).items.map(c => [c.name, c.active, c.version]), [['Lavagem', true, 1], ['Pneus', false, 2]]);
  for (const patch of [{ category: 'FUEL' }, { state: 'OPEN' }, { category_version: 0 }, { name: '' }, { name: 'x'.repeat(61) }, { category_id: 'wash' }, { changed_at: '' }])
    assert.throws(() => parseCategories({ items: [item(wash, 'Lavagem', patch)], limit: 100 }), { kind: 'unavailable' }, JSON.stringify(patch));
  assert.throws(() => parseCategories({ items: [item(wash, 'A'), item(wash, 'B')], limit: 100 }), { kind: 'unavailable' });
  assert.throws(() => parseCategories({ items: [] }), { kind: 'unavailable' });

  assert.equal(parseChoice(washed, expense).current.name, 'Lavagem');
  assert.equal(parseChoice({ ...washed, choice_revision: 2, choices: [chosen(1, wash, 'Lavagem', false), removed] }, expense).current, null);
  assert.equal(parseChoice({ ...washed, category: 'TOLL', options: [], choices: [chosen(1, wash, 'Lavagem', false)] }, expense).current, null);
  for (const [name, bad] of Object.entries({
    'another expense': { ...washed, expense_id: uuid(99) },
    'missing revision': { ...washed, choice_revision: 2 },
    'under another fixed category': { ...washed, category: 'TOLL' },
    'a removal in use': { ...washed, choices: [{ ...removed, choice_revision: 1, in_effect: true }] },
    'an earlier one in use': { ...washed, choice_revision: 2, choices: [chosen(1, wash, 'Lavagem', true), chosen(2, tyres, 'Pneus', false)] },
    'without a name': { ...washed, choices: [chosen(1, wash, undefined, true)] },
    'half a removal': { ...washed, choices: [{ ...removed, choice_revision: 1, name: 'Lavagem' }] },
    'repeated option': { ...plain, options: [option(wash, 'A'), option(wash, 'B')] },
  })) assert.throws(() => parseChoice(bad, expense), { kind: 'unavailable' }, name);
});

test('B-BR-EMP-810, 811: create, rename and retire name the version on screen and read again', async () => {
  let stored = { items: [], limit: 100 };
  const { c, calls } = fixture(ExpenseCategories, (p, body) => {
    if (p.endsWith('/list')) return stored;
    const version = (body.category_version ?? 0) + 1, id = body.category_id ?? body.operation_id;
    stored = { items: [item(id, body.name ?? 'Lavagem completa', { category_version: version, state: body.action === 'RETIRE' ? 'RETIRED' : 'ACTIVE' })], limit: 100 };
    return { category_id: id, category_version: version, replayed: false };
  });
  await c.save('Lavagem', 'OTHER', operation);
  assert.equal(calls.length, 0, 'nothing is sent before the list');
  await c.load();
  for (const [name, fixed] of [['', 'OTHER'], ['x'.repeat(61), 'OTHER'], ['Lavagem', ''], ['Lavagem', 'FUEL']]) await c.save(name, fixed, operation);
  assert.equal(calls.length, 1, 'a wrong form was sent');
  await c.save(' Lavagem ', 'OTHER', operation);
  assert.deepEqual(calls[1], [root + 'expense-categories/save', { schema_version: 1, operation_id: operation, action: 'CREATE', category: 'OTHER', name: 'Lavagem' }]);
  c.edit(operation);
  assert.equal(c.state.editing.name, 'Lavagem');
  await c.save('Lavagem', '', uuid(4));
  assert.match(c.state.message, /já está em uso/);
  await c.save('Lavagem completa', '', uuid(4));
  assert.deepEqual(calls[3][1], { schema_version: 1, operation_id: uuid(4), action: 'RENAME', category_id: operation, category_version: 1, name: 'Lavagem completa' });
  assert.equal(c.state.editing, null);
  await c.retire(operation, uuid(7));
  assert.deepEqual(calls[5][1], { schema_version: 1, operation_id: uuid(7), action: 'RETIRE', category_id: operation, category_version: 2 });
  await c.retire(operation, uuid(8));
  c.edit(operation);
  assert.equal(calls.length, 7, 'a retired category was changed');
  assert.equal(c.state.editing, null);
});

test('a name in use keeps the form, a stale version does not, and a lost answer repeats the same request', async () => {
  let failure = new ApiError('invalid', 'VALIDATION_FAILED', ['name']);
  const { c, calls } = fixture(ExpenseCategories, p => { if (p.endsWith('/list')) return catalogue; throw failure; });
  await c.load(); c.edit(wash);
  await c.save('Pneus', '', operation);
  assert.match(c.state.message, /Já existe uma categoria ativa com este nome/);
  assert.equal(c.state.editing.id, wash);
  failure = new ApiError('unavailable');
  await c.save('Lava', '', operation);
  assert.ok(c.retryable);
  await c.retry();
  assert.deepEqual(calls.at(-1), calls.at(-2));
  const again = fixture(ExpenseCategories, p => { if (p.endsWith('/list')) return catalogue; throw new ApiError('conflict', 'CONFLICT'); });
  await again.c.load(); await again.c.retire(wash, operation);
  assert.equal(again.c.state.items, null);
  assert.match(again.c.state.message, /mudou/);
});

test('a full catalogue and an inactive company send nothing', async () => {
  const items = Array.from({ length: 100 }, (_, i) => item(uuid(100 + i), 'Categoria ' + i));
  const full = fixture(ExpenseCategories, () => ({ items, limit: 100 }));
  await full.c.load();
  assert.equal(full.c.full, true);
  await full.c.save('Lavagem', 'OTHER', operation);
  assert.equal(full.calls.length, 1);
  const closed = fixture(ExpenseCategories, () => catalogue, who({ organization: { ...who().organization, state: 'SUSPENDED' } }));
  await closed.c.load(); await closed.c.save('Taxa', 'OTHER', operation); await closed.c.retire(wash, operation);
  assert.equal(closed.calls.length, 1);
  const finance = fixture(ExpenseCategories, () => catalogue, who({ permissions: ['exp.expense.review'] }));
  await finance.c.load();
  assert.equal(finance.calls.length, 0, 'finance read the settings');
});

test('B-BR-EMP-812: the choice names the review, the choice and the category on screen', async () => {
  let stored = plain;
  const { c, calls } = fixture(ExpenseCategory, (p, body) => {
    if (p.endsWith('/read')) return stored;
    stored = body.category_id === 'NONE' ? { ...plain, choice_revision: 2, choices: [chosen(1, wash, 'Lavagem', false), removed] } : washed;
    return { choice_revision: body.choice_revision + 1, replayed: false };
  });
  await c.load();
  await c.save('', operation); await c.save(uuid(99), operation);
  assert.equal(calls.length, 1, 'something that is not on screen was sent');
  await c.save(wash, operation);
  assert.deepEqual(calls[1], [path + 'set', { schema_version: 1, operation_id: operation, revision: 2, choice_revision: 0, category_id: wash, category_version: 1 }]);
  assert.equal(c.state.view.current.name, 'Lavagem');
  await c.save(wash, uuid(4));
  assert.equal(calls.length, 3, 'the same category was sent again');
  await c.save('', uuid(4));
  assert.deepEqual(calls[3][1], { schema_version: 1, operation_id: uuid(4), revision: 2, choice_revision: 1, category_id: 'NONE' });
  assert.equal(c.state.view.current, null);
});

test('the reviewer of a part sets it, and another expense or company drops the answer', async () => {
  const part = fixture(ExpenseCategory, () => plain, who({ permissions: [], scoped: ['exp.expense.review'] }));
  await part.c.load();
  assert.equal(part.c.state.view.options.length, 2);
  const gate = deferred(), slow = fixture(ExpenseCategory, () => gate.promise);
  const reading = slow.c.load();
  slow.c.follow({ id: uuid(20), revision: 2 }, who());
  gate.resolve(washed); await reading;
  assert.equal(slow.c.state.view, null);
  slow.c.follow(null, who());
  assert.equal(slow.c.state.authority, null);
  const driver = fixture(ExpenseCategory, () => plain, who({ permissions: ['exp.expense.read', 'org.settings.manage'] }));
  await driver.c.load();
  assert.equal(driver.calls.length, 0);
});
