import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json } from './support.mjs';
const { load, cleanup } = compile(); process.on('exit', cleanup);
const { CompanyApi, ApiError } = await load('api');
const { Ownership, parseStatus, parseTransfer } = await load('ownership');
const { Legal, parseEntity } = await load('legal');
const { document14 } = await load('legalpanel');
const { TrackingPolicy, parsePolicy } = await load('trackingpolicy');
const org = uuid(1), me = uuid(2), other = uuid(3), op = uuid(4), deal = uuid(5), entity = uuid(6), place = uuid(7), base = '/v1/orgs/' + org + '/';
const owner = ['idn.employee.read', 'org.lifecycle.manage', 'org.ownership.transfer', 'org.settings.manage', 'org.legal_entity.manage'];
const auth = (permissions = owner, state = 'ACTIVE') => ({ accountId: uuid(8), organization: { id: org, name: 'Transportes Aurora', membershipId: me, state }, permissions });
const mode = { data_mode: 'SYNTHETIC' };
const open = { trips: 0, agreements: 0, reviews: 2, held_operations: 0, open_payables: 0, station_authorities: 0, active_grants: 0 };
const status = (over = {}) => ({ state: 'ACTIVE', revision: 5, closes_at: null, open_items: open, ...over });
const transfer = (over = {}) => ({ ...mode, transfer_id: deal, org_id: org, initiator_membership_id: me, target_membership_id: other, step_down_to_admin: true, state: 'PENDING', expires_at: '2026-12-29T10:00:00Z', created_at: '2026-12-22T10:00:00Z', operation_id: op, ...over });
function fixture(Type, answers, who = auth(), ...rest) {
  const calls = [];
  const c = new Type({ async privatePost(path, body) {
    const tail = path.slice(base.length); calls.push([tail, body]);
    const answer = answers[tail]; if (answer === undefined) throw new ApiError('denied', 'NOT_FOUND');
    return typeof answer === 'function' ? answer(body) : answer;
  } }, () => {}, () => {}, ...rest);
  c.select(who); return { c, calls, writes: () => calls.filter(([, b]) => b.operation_id) };
}
test('the company screens reach only their own routes', async () => {
  const seen = [];
  const api = new CompanyApi(async p => {
    if (p.endsWith('/session/read')) return json({}, 401);
    if (p.endsWith('/keys/login')) return json({ account: { account_id: uuid(3) }, session: { family_id: uuid(65), access_token: 'exchange' } });
    if (p.endsWith('/session/login')) return json({ account_id: uuid(3), authenticated_at: '2026-10-10T23:10:00Z', expires_at: '2099-01-01T00:00:00Z', csrf_token: 'abv_company_csrf_' + 'b'.repeat(64) });
    seen.push(p); return json({});
  });
  await api.signIn('synthetic');
  const good = ['lifecycle/open-items', 'lifecycle/change', 'ownership-transfer/read', 'ownership-transfer/propose', 'ownership-transfer/accept', 'ownership-transfer/cancel', 'tracking/policy/read', 'tracking/policy/change',
    'legal-entities/list', 'legal-entities/create', ...['read', 'identifier/read', 'withdraw', 'establishments/list', 'establishments/create', 'establishments/' + place + '/change'].map(t => 'legal-entities/' + entity + '/' + t)].map(t => base + t);
  for (const path of good) await api.privatePost(path, {});
  assert.deepEqual(seen, good);
  for (const tail of ['lifecycle/delete', 'ownership-transfer/force', 'tracking/policy/mine', 'legal-entities/' + entity + '/verify', 'legal-entities/' + entity + '/establishments/' + place + '/delete'])
    await assert.rejects(api.privatePost(base + tail, {}), { kind: 'denied' }, tail);
});
test('closing needs the exact name and a term, names the revision and refreshes the company', async () => {
  let refreshed = 0;
  const { c, writes } = fixture(Ownership, { 'lifecycle/open-items': status(), 'lifecycle/change': b => ({ ...status({ state: 'ARCHIVED', revision: 6, closes_at: b.action === 'REQUEST_CLOSURE' ? '2027-01-21T10:00:00Z' : null }), replayed: false }) }, auth(), () => { refreshed++; });
  await c.load(); assert.equal(c.state.transfer, null); assert.equal(c.state.message, '');
  assert.deepEqual(['ARCHIVE', 'RESTORE', 'REQUEST_CLOSURE', 'CANCEL_CLOSURE'].map(s => c.can(s)), [true, false, true, false]);
  for (const [name, days] of [['transportes aurora', 30], ['Transportes Aurora', 6], ['Transportes Aurora', 91], ['', 30]]) await c.change('REQUEST_CLOSURE', name, days, op);
  assert.equal(writes().length, 0);
  await c.change('REQUEST_CLOSURE', 'Transportes Aurora', 30, op);
  assert.deepEqual(writes(), [['lifecycle/change', { schema_version: 1, operation_id: op, revision: 5, action: 'REQUEST_CLOSURE', confirmation: 'Transportes Aurora', closure_days: 30 }]]);
  assert.equal(refreshed, 1); assert.deepEqual(['ARCHIVE', 'RESTORE', 'CANCEL_CLOSURE'].map(s => c.can(s)), [false, false, true]);
});
test('open work explains itself and keeps the screen; a viewer sees no company state', async () => {
  let refreshed = 0;
  const { c } = fixture(Ownership, { 'lifecycle/open-items': status(), 'lifecycle/change': () => { throw new ApiError('conflict', 'ORG_HAS_OPEN_OPERATIONS'); } }, auth(), () => { refreshed++; });
  await c.load(); await c.change('ARCHIVE', '', 0, op);
  assert.match(c.state.message, /Encerre as viagens/); assert.equal(c.state.status.revision, 5); assert.equal(refreshed, 0); assert.equal(c.retryable, false);
  for (const [fields, text] of [
    [['trips'], 'Encerre as viagens em andamento e os acordos em vigor antes de arquivar ou encerrar a empresa.'],
    [['fiscal_subscription'], 'Cancele a assinatura do Abastevo Fiscal antes de arquivar ou encerrar a empresa.'],
    [['agreements', 'fiscal_subscription'], 'Encerre as viagens em andamento e os acordos em vigor e cancele a assinatura do Abastevo Fiscal antes de arquivar ou encerrar a empresa.'],
  ]) {
    const { c: one } = fixture(Ownership, { 'lifecycle/open-items': status(), 'lifecycle/change': () => { throw new ApiError('conflict', 'ORG_HAS_OPEN_OPERATIONS', fields); } }, auth(), () => {});
    await one.load(); await one.change('ARCHIVE', '', 0, op);
    assert.equal(one.state.message, text);
  }
  const viewer = fixture(Ownership, {}, auth(['idn.employee.read']), () => {});
  await viewer.c.load(); await viewer.c.change('ARCHIVE', '', 0, op);
  assert.deepEqual(viewer.calls.map(([t]) => t), ['ownership-transfer/read']); assert.match(viewer.c.state.message, /Nenhuma transferência/);
});
test('ownership is proposed to a listed person and only the nominee accepts', async () => {
  const answers = { 'lifecycle/open-items': status(), 'settings/responsibility-members/list': { membership_id: me, members: [{ membership_id: me, display_name: 'Eu', profile_pending: false }, { membership_id: other, display_name: 'Bia', profile_pending: false }], next_after_membership_id: '' },
    'ownership-transfer/propose': { transfer: transfer(), replayed: false } };
  const { c, writes } = fixture(Ownership, answers, auth(), () => {});
  await c.load(); await c.propose(other, true, op); assert.equal(writes().length, 0);
  await c.findMembers(); assert.deepEqual(c.state.members, [{ id: other, name: 'Bia' }]);
  await c.propose(other, true, op);
  assert.deepEqual(writes()[0], ['ownership-transfer/propose', { schema_version: 1, operation_id: op, target_membership_id: other, step_down_to_admin: true }]);
  assert.equal(c.answers, 'cancel'); assert.equal(c.proposes, false); await c.answer(true, uuid(20)); assert.equal(writes().length, 1);
  let refreshed = 0; const received = transfer({ initiator_membership_id: other, target_membership_id: me });
  const nominee = fixture(Ownership, { 'ownership-transfer/read': received, 'ownership-transfer/accept': { transfer: { ...received, state: 'ACCEPTED' }, replayed: false } }, auth(['idn.employee.read']), () => { refreshed++; });
  await nominee.c.load(); assert.equal(nominee.c.answers, 'accept'); await nominee.c.answer(true, op);
  assert.deepEqual(nominee.writes()[0], ['ownership-transfer/accept', { schema_version: 1, transfer_id: deal, operation_id: op }]); assert.equal(refreshed, 1); assert.equal(nominee.c.answers, '');
  assert.throws(() => parseTransfer(transfer({ org_id: uuid(99) }), org)); assert.throws(() => parseStatus(status({ open_items: { ...open, trips: -1 } })));
});
const company = (over = {}) => ({ ...mode, id: entity, kind: 'COMPANY', legal_name: 'Aurora Ltda', identifier: '11222333000181', purpose: '', state: 'DECLARED', status_label: 'Declarado pela empresa', revision: 3, ...over });
const house = { id: place, legal_entity_id: entity, cnpj: '11222333000181', declared_role: 'HEAD_OFFICE', trade_name: 'Aurora', municipality_code: '5107925', revision: 2 };
const ack = { ...mode, legal_entity_id: entity, state: 'DECLARED', revision: 4, replayed: false };
const legalAnswers = (over = {}) => ({ 'legal-entities/list': { items: [company()], next_cursor: '' }, ['legal-entities/' + entity + '/read']: company(), ['legal-entities/' + entity + '/establishments/list']: { items: [house], next_cursor: '' }, 'legal-entities/create': ack, ...over });
const draft = { cnpj: '', role: 'BRANCH', name: 'Aurora Norte', city: '5107925' };
test('a company is declared from its number and a branch from the seen revision', async () => {
  const add = 'legal-entities/' + entity + '/establishments/create', edit = 'legal-entities/' + entity + '/establishments/' + place + '/change';
  const { c, writes } = fixture(Legal, legalAnswers({ [add]: ack, [edit]: ack }));
  await c.create('COMPANY', 'Aurora Ltda', '11.222.333/0001-81', { ...draft, city: '1' }, op); await c.create('COMPANY', '', '11222333000181', draft, op); await c.create('NATURAL_PERSON', 'Ana', '123', draft, op);
  assert.equal(writes().length, 0);
  await c.create('COMPANY', 'Aurora Ltda', '11.222.333/0001-81', draft, op);
  assert.deepEqual(writes()[0], ['legal-entities/create', { schema_version: 1, operation_id: op, kind: 'COMPANY', legal_name: 'Aurora Ltda', identifier: '11222333000181', establishment: { declared_role: 'BRANCH', trade_name: 'Aurora Norte', municipality_code: '5107925' } }]);
  await c.addPlace({ ...draft, cnpj: '11.222.333/0002-62' }, uuid(20)); await c.changePlace(place, draft, uuid(21));
  assert.deepEqual(writes()[1], [add, { schema_version: 1, operation_id: uuid(20), revision: 3, cnpj: '11222333000262', declared_role: 'BRANCH', trade_name: 'Aurora Norte', municipality_code: '5107925' }]);
  assert.equal(writes()[2][1].revision, 2); assert.ok(!('cnpj' in writes()[2][1]));
});
test('a CPF stays masked until it is asked for and a duplicate number keeps the form', async () => {
  const person = company({ kind: 'NATURAL_PERSON', legal_name: 'Ana', identifier: '***.***.***-09', purpose: 'VERIFICATION_AND_AGREEMENTS' });
  const { c, calls } = fixture(Legal, legalAnswers({ 'legal-entities/list': { items: [person], next_cursor: '' }, ['legal-entities/' + entity + '/read']: person, ['legal-entities/' + entity + '/identifier/read']: { ...mode, legal_entity_id: entity, kind: 'NATURAL_PERSON', identifier: '12345678909', audit_operation_id: op },
    'legal-entities/create': () => { throw new ApiError('invalid', 'VALIDATION_FAILED', ['identifier']); } }));
  await c.list(); await c.open(entity); assert.equal(c.state.full, ''); assert.ok(!calls.some(([t]) => t.includes('identifier') || t.includes('establishments')));
  await c.reveal(); assert.equal(c.state.full, '12345678909'); assert.match(c.state.message, /auditoria/);
  await c.create('NATURAL_PERSON', 'Ana', '123.456.789-09', draft, op); assert.match(c.state.message, /dígitos não são válidos/); assert.equal(c.state.item.id, entity);
  c.select(auth()); assert.equal(c.state.full, ''); assert.throws(() => parseEntity(company({ state: 'VERIFIED' })));
});
test('only a CNPJ takes the CNPJ mask', () => {
  assert.equal(document14('11222333000181'), '11.222.333/0001-81');
  assert.equal(document14('12ABC34501DE35'), '12.ABC.345/01DE-35');
  // A masked CPF also has 14 characters.
  for (const shown of ['***.***.***-09', '12345678909', '']) assert.equal(document14(shown), shown);
});
test('a pilot company is not offered the location rule, which the server refuses to it', async () => {
  const who = dataMode => ({ ...auth(), organization: { ...auth().organization, dataMode } });
  const { c, calls } = fixture(TrackingPolicy, {}, who('PILOT'));
  assert.equal(c.state.authority, null);
  await c.load(); assert.equal(calls.length, 0);
  c.select(who('SYNTHETIC')); assert.equal(c.state.authority.organization.dataMode, 'SYNTHETIC');
  c.select(who('PILOT')); assert.equal(c.state.authority, null);
});
test('location is asked for only with a notice already in force', async () => {
  const read = { ...mode, revision: 0, policy: 'OFF', notice_version: null, notice_in_force_at: null, effective_at: null, in_force: { policy: 'OFF', revision: 0 } };
  const { c, writes } = fixture(TrackingPolicy, { 'tracking/policy/read': read, 'tracking/policy/change': b => ({ ...mode, revision: 1, policy: b.policy, notice_version: b.notice_version ?? null, notice_in_force_at: b.notice_in_force_at ?? null, effective_at: '2026-12-22T10:00:00Z', replayed: false }) });
  await c.load();
  for (const [notice, from] of [['', '2026-12-01T10:00:00Z'], ['Aviso 1', '2026-12-01T10:00:00Z'], ['aviso-1', ''], ['aviso-1', '2099-01-01T00:00:00Z']]) await c.save('EXPECTED', notice, from, op);
  assert.equal(writes().length, 0);
  await c.save('EXPECTED', 'aviso-1', '2026-12-01T10:00:00Z', op);
  assert.deepEqual(writes()[0][1], { schema_version: 1, operation_id: op, policy: 'EXPECTED', notice_version: 'aviso-1', notice_in_force_at: '2026-12-01T10:00:00Z' });
  const later = fixture(TrackingPolicy, { 'tracking/policy/read': { ...read, revision: 4, policy: 'EXPECTED', notice_version: 'aviso-1', in_force: { policy: 'EXPECTED', revision: 4 } }, 'tracking/policy/change': { ...mode, revision: 5, policy: 'OFF', replayed: false } });
  await later.c.load(); await later.c.save('OFF', 'aviso-1', '', op);
  assert.deepEqual(later.writes()[0][1], { schema_version: 1, operation_id: op, revision: 4, policy: 'OFF' });
  assert.throws(() => parsePolicy({ ...read, policy: 'ALWAYS' }));
});

test('BR-GPS-016: an explicit stationary limit follows the policy, zero disables it', async () => {
  const read = { ...mode, revision: 2, policy: 'EXPECTED', notice_version: 'notice', notice_in_force_at: '2026-12-01T10:00:00Z', effective_at: null, in_force: { policy: 'EXPECTED', revision: 2 } };
  assert.equal(parsePolicy(read).stationaryHours, 4);
  assert.equal(parsePolicy({ ...read, stationary_hours: 0 }).stationaryHours, 0);
  const { c, writes } = fixture(TrackingPolicy, { 'tracking/policy/read': read, 'tracking/policy/change': { ...mode, revision: 3, policy: 'EXPECTED', replayed: false } });
  await c.load();
  for (const value of [-1, 0.5, 13, null]) {
    assert.throws(() => parsePolicy({ ...read, stationary_hours: value }));
    await c.save('EXPECTED', 'notice', read.notice_in_force_at, op, value);
  }
  assert.equal(writes().length, 0);
  await c.save('EXPECTED', 'notice', read.notice_in_force_at, op, 0);
  assert.equal(writes()[0][1].stationary_hours, 0);
});

test('an isolated verification label requires a current decision and what was checked', async () => {
  const { legalStatusText } = await load('legalpanel');
  const decided = '2026-12-21T09:15:00Z', until = '2027-12-21T09:15:00Z';
  const now = Date.parse('2026-12-22T00:00:00Z');
  const review = { state: 'VERIFIED', decided, until, checked: 'Inscrição da empresa' };
  assert.equal(legalStatusText(review, now), 'Verificado em 21/12/2026: Inscrição da empresa');
  assert.equal(legalStatusText(review, Date.parse(until)), 'Verificação vencida');
  assert.equal(legalStatusText({ ...review, state: 'DECLARED' }, now), 'Declarado pela empresa');
  assert.equal(legalStatusText({ ...review, state: 'REVOKED' }, now), 'Revogado');
  for (const bad of [{ checked: '' }, { decided: 'invalid' }, { until: 'invalid' }, { decided: until }]) {
    assert.doesNotMatch(legalStatusText({ ...review, ...bad }, now), /Verificado em/);
  }
});
