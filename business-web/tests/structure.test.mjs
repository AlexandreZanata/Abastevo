import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { Structure, parseEntry } = await load('structure');
const org = uuid(1), one = uuid(2), two = uuid(3), op = uuid(4), person = uuid(6), base = '/v1/orgs/' + org + '/';
const auth = { accountId: uuid(8), organization: { id: org, name: 'Empresa A', membershipId: uuid(9) }, permissions: ['org.structure.manage', 'idn.employee.read'] };
const mode = { data_mode: 'SYNTHETIC' };
const unit = { ...mode, id: one, name: 'Matriz', display_name: 'Matriz', code: 'MTZ', time_zone: 'America/Cuiaba', establishment_id: uuid(7), municipality_code: '5103403', state: 'ACTIVE', revision: 3 };
const team = { ...mode, id: two, name: 'Noturno', display_name: 'Noturno', unit_id: one, state: 'ACTIVE', revision: 5 };
const link = { id: uuid(10), team_id: two, employee_id: person, state: 'ACTIVE', started_at: '2026-12-01T10:00:00Z', ended_at: '', end_reason: '' };
const employee = { id: person, display_name: 'Ana', registration_number: '12', work_email: '', work_phone: '', job_title: '', home_unit_id: '', state: 'ACTIVE', access_state: 'NONE', identity_revision: 1, profile_revision: 1 };
const page = items => ({ items, next_cursor: '' });
const ack = (key, id, revision = 4, state = 'ACTIVE') => ({ ...mode, [key]: id, state, revision, replayed: false });
function fixture(handler, who = auth) {
  const calls = [], lost = [];
  const c = new Structure({ privatePost(p, b, s) { calls.push([p, b, s]); return handler(p, b, s); } }, () => {}, m => lost.push(m));
  c.select(who); return { c, calls, lost };
}
const server = (p, b) => {
  if (p === base + 'units/list') return page([unit]);
  if (p === base + 'teams/list') return page([team]);
  if (p === base + 'units/' + one + '/read') return unit;
  if (p === base + 'teams/' + two + '/read') return team;
  if (p === base + 'teams/' + two + '/members/list') return page([link]);
  if (p === base + 'employees/' + person + '/read') return employee;
  if (p === base + 'employees/list') return page([employee, { ...employee, id: uuid(11), display_name: 'Bruno' }]);
  if (p.startsWith(base + 'teams/')) return ack('team_id', two, 6);
  return ack('unit_id', one);
};
test('EMP-ORG-015: structure commands reach only their own routes', async () => {
  const calls = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    calls.push(p); return json({});
  });
  await api.signIn('synthetic');
  const good = ['units', 'cost-centres', 'teams'].flatMap(k => ['list', 'create', ...['read', 'change', 'archive', 'restore'].map(a => one + '/' + a)].map(t => k + '/' + t));
  good.push('teams/' + two + '/members/list', 'teams/' + two + '/members/' + person + '/add', 'teams/' + two + '/members/' + person + '/remove');
  for (const tail of good) await api.privatePost(base + tail, {});
  assert.deepEqual(calls, good.map(t => base + t));
  for (const tail of ['units/' + one + '/delete', 'units/' + one, 'cost-centres/' + one + '/members/list', 'teams/' + two + '/members/add', 'teams/list?all', 'legal-entities/verify']) {
    await assert.rejects(api.privatePost(base + tail, {}), { kind: 'denied' }, tail);
  }
});
test('UC-ORG-03: an edit names the seen revision and returns the fields that this form does not show', async () => {
  const { c, calls } = fixture(server);
  await c.list('units'); await c.open(one);
  await c.change({ name: 'Matriz Sul', code: 'MTZ', zone: '' }, op);
  assert.deepEqual(calls[2].slice(0, 2), [base + 'units/' + one + '/change', { schema_version: 1, operation_id: op, revision: 3, name: 'Matriz Sul', code: 'MTZ', time_zone: 'America/Cuiaba', establishment_id: uuid(7), municipality_code: '5103403' }]);
  assert.equal(calls[3][0], base + 'units/' + one + '/read');
  assert.equal(c.state.message, 'Alterações salvas.');
  for (const bad of [{ name: '', code: 'A' }, { name: ' x', code: 'A' }, { name: 'x', code: '' }, { name: 'a\nb', code: 'A' }, { name: 'x'.repeat(121), code: 'A' }, { name: 'x', code: 'A', zone: 'a b' }]) await c.change(bad, uuid(20));
  await c.move('restore', uuid(21));
  assert.equal(calls.length, 4);
});
test('BR-ORG-008: archive keeps the screen when the server says that the record is in use', async () => {
  for (const [code, words] of [['STRUCTURE_IN_USE', /ainda está em uso/], ['LAST_UNIT', /pelo menos uma unidade ativa/]]) {
    const { c, calls } = fixture((p, b) => { if (p.endsWith('/archive')) throw new ApiError('conflict', code); return server(p, b); });
    await c.list('units'); await c.open(one); await c.move('archive', op);
    assert.deepEqual(calls[2][1], { schema_version: 1, operation_id: op, revision: 3 });
    assert.match(c.state.message, words);
    assert.equal(c.state.item.id, one); assert.equal(c.state.items.length, 1); assert.equal(c.retryable, false);
  }
  const { c } = fixture((p, b) => { if (p.endsWith('/change')) throw new ApiError('conflict', 'CONFLICT'); return server(p, b); });
  await c.list('teams'); await c.open(two); await c.change({ name: 'Diurno', unit: one }, op);
  assert.equal(c.state.item, null); assert.equal(c.state.kind, 'teams'); assert.match(c.state.message, /mudou/);
});
test('a duplicate name or code keeps what the person typed and says which field', async () => {
  for (const [field, words] of [['name', /nome/], ['code', /código/]]) {
    const { c } = fixture((p, b) => { if (p.endsWith('/create')) throw new ApiError('invalid', 'VALIDATION_FAILED', [field]); return server(p, b); });
    await c.list('units'); await c.create({ name: 'Filial', code: 'FIL' }, op);
    assert.match(c.state.message, words); assert.equal(c.state.items.length, 1); assert.equal(c.state.saved, '');
  }
});
test('BR-ORG-011: team members come with names, and only listed people join or leave', async () => {
  const { c, calls } = fixture(server);
  await c.list('teams'); await c.open(two);
  assert.deepEqual(c.state.members, [{ employee: person, name: 'Ana', since: link.started_at }]);
  assert.equal(c.state.units[0].name, 'Matriz · MTZ');
  await c.link('add', uuid(11), op);
  await c.findPeople();
  const before = calls.length;
  await c.link('add', person, op); assert.match(c.state.message, /já faz parte/);
  await c.link('remove', uuid(11), op);
  assert.equal(calls.length, before);
  await c.link('add', uuid(11), op);
  assert.deepEqual(calls[before].slice(0, 2), [base + 'teams/' + two + '/members/' + uuid(11) + '/add', { schema_version: 1, operation_id: op, revision: 5 }]);
  await c.link('remove', person, uuid(22));
  assert.ok(calls.some(([p]) => p === base + 'teams/' + two + '/members/' + person + '/remove'));
});
test('a lost answer repeats the same command, and a company switch drops late results', async () => {
  let fail = true;
  const { c, calls } = fixture((p, b) => { if (p.endsWith('/archive') && fail) { fail = false; throw new ApiError('unavailable'); } return p.endsWith('/archive') ? ack('unit_id', one, 4, 'ARCHIVED') : p.endsWith('/read') && !fail ? { ...unit, state: 'ARCHIVED', revision: 4 } : server(p, b); });
  await c.list('units'); await c.open(one); await c.move('archive', op);
  assert.equal(c.retryable, true);
  await c.retry();
  assert.deepEqual(calls[2][1], calls[3][1]);
  assert.equal(c.state.item.state, 'ARCHIVED'); assert.equal(c.state.items.length, 0);
  const wait = deferred(), late = fixture(() => wait.promise), pending = late.c.list('units');
  late.c.select({ ...auth, organization: { ...auth.organization, id: uuid(40) } });
  wait.resolve(page([unit])); await pending;
  assert.equal(late.c.state.items.length, 0);
  const denied = fixture(server, { ...auth, permissions: ['idn.employee.read'] });
  await denied.c.list('units'); assert.equal(denied.calls.length, 0);
});
test('inconsistent structure data is refused', () => {
  for (const patch of [{ id: 'x' }, { name: '' }, { code: '' }, { state: 'DELETED' }, { revision: 0 }, { time_zone: '' }, { municipality_code: '12' }, { establishment_id: 'x' }, { data_mode: 'LIVE' }]) assert.throws(() => parseEntry('units', { ...unit, ...patch }), JSON.stringify(patch));
  assert.throws(() => parseEntry('teams', { ...team, unit_id: 'x' }));
  assert.equal(parseEntry('teams', { ...team, unit_id: '' }).unit, '');
});
