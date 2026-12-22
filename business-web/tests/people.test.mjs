import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { People, parsePerson } = await load('people');
const org = uuid(1), ana = uuid(2), twin = uuid(3), op = uuid(4), unit = uuid(5), team = uuid(6), base = '/v1/orgs/' + org + '/', digest = 'a'.repeat(64);
const auth = { accountId: uuid(8), organization: { id: org, name: 'Empresa A', membershipId: uuid(9) }, permissions: ['idn.employee.read', 'idn.employee.manage', 'idn.membership.manage', 'org.structure.manage'] };
const mode = { data_mode: 'SYNTHETIC' };
const person = (id, over = {}) => ({ ...mode, id, display_name: 'Ana', registration_number: '12', work_email: 'ana@example.test', work_phone: '', job_title: 'Motorista', home_unit_id: unit, state: 'ACTIVE', access_state: 'NONE', identity_revision: 4, profile_revision: 7, profile_pending: false, merged_into: '', ...over });
const profile = { display_name: 'Ana Souza', registration_number: '12', work_email: 'ana@example.test', work_phone: '', job_title: 'Motorista', home_unit_id: unit };
const page = items => ({ items, next_cursor: '' });
function fixture(over = () => undefined, who = auth, first = person(ana)) {
  const calls = [];
  const c = new People({ async privatePost(p, b) {
    calls.push([p, b]); const special = over(p, b); if (special) return special;
    if (p === base + 'employees/list') return page([first]);
    if (p === base + 'employees/' + ana + '/read') return first;
    if (p === base + 'employees/' + twin + '/read') return person(twin, { display_name: 'Ana S.' });
    if (p === base + 'employees/matches') return page([person(twin, { display_name: 'Ana S.' })]);
    if (p === base + 'units/list') return page([{ id: unit, name: 'Matriz' }]);
    if (p.endsWith('/change') || p.endsWith('/complete')) return { ...mode, employee_id: ana, state: 'ACTIVE', identity_revision: 4, profile_revision: 8, replayed: false };
    if (p.endsWith('/rehire')) return { ...mode, employee_id: ana, state: 'ACTIVE', identity_revision: 5, operation_id: op, reason: b.reason, occurred_at: '2026-12-22T10:00:00Z', replayed: false, access_provisioning: 'SEPARATE_INVITATION_REQUIRED' };
    if (p.endsWith('/merge/preview')) return { ...mode, source: first, survivor: person(twin, { identity_revision: 2 }), source_live_periods: 0, survivor_live_periods: 1, teams: [{ team_id: team, source_link_id: uuid(7), existing_survivor_link_id: '', team_revision: 1, name: 'Noturno', admissible: true }], review_digest: digest };
    if (p.endsWith('/merge/confirm')) return { ...mode, source_id: ana, survivor_id: twin, source_revision: 5, survivor_revision: 3, source_state: 'TERMINATED', survivor_state: 'ACTIVE', operation_id: op, reason: b.reason, occurred_at: '2026-12-22T10:00:00Z', replayed: false, team_effects: [] };
    throw new Error(p);
  } }, () => {}, () => {});
  c.select(who); return { c, calls, writes: () => calls.filter(([, b]) => b.operation_id) };
}
test('the employee record screen reaches only its own routes', async () => {
  const seen = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    seen.push(p); return json({});
  });
  await api.signIn('synthetic');
  const good = ['read', 'change', 'complete', 'rehire', 'merge/preview', 'merge/confirm'].map(t => base + 'employees/' + ana + '/' + t);
  for (const path of good) await api.privatePost(path, {});
  assert.deepEqual(seen, good);
  for (const tail of ['merge', 'delete', 'terminate', 'resolution/read', 'merge/confirm/now']) await assert.rejects(api.privatePost(base + 'employees/' + ana + '/' + tail, {}), { kind: 'denied' }, tail);
});
test('an edit sends every field at the seen profile revision; a record without profile is completed', async () => {
  const { c, writes } = fixture();
  await c.list(); await c.open(ana); await c.save(profile, false, op);
  assert.deepEqual(writes(), [[base + 'employees/' + ana + '/change', { schema_version: 1, operation_id: op, revision: 7, ...profile }]]);
  assert.equal(c.state.message, 'Cadastro salvo.');
  await c.save({ ...profile, work_phone: '+5566999990000' }, true, uuid(20));
  assert.equal(writes()[1][1].allow_possible_duplicate, true); assert.match(c.state.message, /Convites pendentes foram cancelados/);
  for (const bad of [{ display_name: '' }, { display_name: ' Ana' }, { job_title: 'a\nb' }, { work_phone: '1'.repeat(17) }, { home_unit_id: uuid(99) }]) await c.save({ ...profile, ...bad }, false, uuid(21));
  assert.equal(writes().length, 2);
  const fresh = fixture(undefined, auth, person(ana, { display_name: '', work_email: '', profile_revision: 0 }));
  await fresh.c.list(); await fresh.c.open(ana);
  assert.ok(!fresh.calls.some(([p]) => p.endsWith('/matches')));
  await fresh.c.save(profile, false, op);
  assert.equal(fresh.writes()[0][0], base + 'employees/' + ana + '/complete'); assert.equal(fresh.writes()[0][1].revision, 4);
});
test('a possible duplicate keeps the form and asks before saving again', async () => {
  const { c } = fixture(p => { if (p.endsWith('/change')) throw new ApiError('review', 'DUPLICATE_REVIEW_REQUIRED'); });
  await c.list(); await c.open(ana); await c.save(profile, false, op);
  assert.equal(c.state.duplicates, true); assert.equal(c.state.item.id, ana); assert.equal(c.state.matches.length, 1); assert.match(c.state.message, /parecido/); assert.equal(c.retryable, false);
});
test('rehiring names the identity revision and never promises the old access', async () => {
  const { c, writes } = fixture(undefined, auth, person(ana, { state: 'TERMINATED' }));
  await c.list('TERMINATED'); await c.open(ana);
  assert.equal(c.rehires, true); await c.rehire('', op); assert.equal(writes().length, 0);
  await c.rehire('Nova contratação', op);
  assert.deepEqual(writes()[0], [base + 'employees/' + ana + '/rehire', { schema_version: 1, operation_id: op, revision: 4, reason: 'Nova contratação' }]);
  assert.match(c.state.message, /novo convite/);
  const active = fixture(); await active.c.list(); await active.c.open(ana); await active.c.rehire('x', op); assert.equal(active.writes().length, 0);
});
test('a merge confirms exactly what was compared and opens the kept record', async () => {
  const { c, calls, writes } = fixture();
  await c.list(); await c.open(ana); await c.join('Mesma pessoa', op); assert.equal(writes().length, 0);
  await c.compare(uuid(50)); assert.equal(c.state.merge, null);
  await c.compare(twin); assert.deepEqual(c.state.merge.teams, ['Noturno']); assert.equal(c.state.merge.blocked, false);
  await c.join('Mesma pessoa', op);
  assert.deepEqual(writes()[0], [base + 'employees/' + ana + '/merge/confirm', { schema_version: 1, operation_id: op, revision: 4, survivor_id: twin, survivor_revision: 2, review_digest: digest, reviewed: true, reason: 'Mesma pessoa' }]);
  assert.equal(c.state.item.id, twin); assert.ok(!c.state.items.some(v => v.id === ana)); assert.ok(calls.some(([p]) => p.endsWith(twin + '/read')));
  const stale = fixture(p => { if (p.endsWith('/merge/confirm')) throw new ApiError('conflict', 'MERGE_CONFLICT'); });
  await stale.c.list(); await stale.c.open(ana); await stale.c.compare(twin); await stale.c.join('Mesma pessoa', op);
  assert.equal(stale.c.state.merge, null); assert.equal(stale.c.state.item.id, ana); assert.match(stale.c.state.message, /Compare de novo/);
});
test('any loaded record can stay, likely ones first, and never a merged one', async () => {
  const other = uuid(30), merged = uuid(31);
  const { c } = fixture(p => p === base + 'employees/list' ? page([person(ana), person(other, { display_name: 'Bia' }), person(twin), person(merged, { merged_into: twin })]) : undefined);
  await c.list(); assert.deepEqual(c.others, []); await c.open(ana);
  assert.deepEqual(c.others.map(v => v.id), [twin, other]);
});
test('a viewer edits nothing and a merged record is closed', async () => {
  const viewer = fixture(undefined, { ...auth, permissions: ['idn.employee.read'] });
  await viewer.c.list(); await viewer.c.open(ana);
  await viewer.c.save(profile, false, op); await viewer.c.compare(twin); await viewer.c.rehire('x', op);
  assert.deepEqual(viewer.calls.map(([p]) => p), [base + 'employees/list', base + 'employees/' + ana + '/read']);
  const closed = fixture(undefined, auth, person(ana, { state: 'TERMINATED', merged_into: twin }));
  await closed.c.list('TERMINATED'); await closed.c.open(ana);
  assert.equal(closed.c.edits, false); assert.equal(closed.c.rehires, false);
  for (const bad of [{ id: 'x' }, { state: 'MERGED' }, { identity_revision: 0 }, { home_unit_id: 'x' }, { display_name: 'a\u0000' }]) assert.throws(() => parsePerson(person(ana, bad)));
});
