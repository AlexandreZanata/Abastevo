import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError } = await load('api');
const { Roles } = await load('roles');

const org = uuid(1), self = uuid(2), mid = uuid(3), employee = uuid(4), at = '2026-10-02T10:00:00Z';
const data = { data_mode: 'SYNTHETIC' };
const authority = (permissions = ['auth.role.assign', 'idn.membership.manage', 'org.structure.manage'], id = org) =>
  ({ accountId: uuid(5), organization: { id, name: 'Empresa sintética', membershipId: self }, permissions });
const role = { ...data, id: uuid(6), membership_id: mid, role: 'DRIVER', scope_type: 'SELF', scope_target: mid,
  assigned_by: self, revision: 1, valid_from: at, reason: 'Admissão' };
const ended = { ...role, ended_at: at, revision: 2 };
const member = { ...data, membership_id: mid, employee_id: employee, revision: 3, access_model: 'EXISTING_ACCOUNT',
  state: 'ACTIVE', suspension_origin: '', end_reason: '', observed_at: at };
const handover = { ...member, scope_version: 'ORG_F1', employee_state: 'ACTIVE', employee_revision: 4, handover_digest: 'f'.repeat(64),
  handover_state: 'REVIEW_REQUIRED', items: [{ key: 'TRIP:' + uuid(77), source_revision: 1 }],
  pending_sources: ['MANAGED_ACCESS', 'DEVICE_ENROLMENTS', 'OPERATIONAL_WORK', 'LATE_INTAKE'] };
const reason = 'Mudança de função';
const page = (items = [role], next_cursor = '') => ({ items, next_cursor });
const base = '/v1/orgs/' + org + '/';
function client(handler = () => undefined, a = authority()) {
  const calls = [], resets = [];
  const controller = new Roles({ async privatePost(path, body, signal) {
    const tail = path.slice(base.length);
    calls.push({ tail, body, signal });
    return handler(tail, body) ?? (tail === 'roles/list' ? page() : tail.endsWith('/offboarding/read') ? handover : member);
  } }, () => {}, message => resets.push(message));
  controller.select(a);
  return { controller, calls, resets };
}
const intent = { action: 'assign', role: 'APPROVER', scope: 'SELF', reason };

test('Role and membership hints are independent. No permission or grant is inferred from an invitation', async () => {
  const { controller: c, calls } = client(undefined, { ...authority([]), invitationGrants: [{ role: 'ADMIN', scope: 'ORG' }] });
  await c.list(); await c.open(mid); await c.apply(intent);
  assert.equal(calls.length, 0);
  c.select(authority(['idn.membership.manage']));
  await c.list(); await c.open(mid); await c.apply(intent);
  assert.deepEqual(calls.map(r => r.tail), ['memberships/' + mid + '/read']);
  c.select(authority(['auth.role.assign']));
  await c.open(mid); await c.apply({ action: 'suspend', reason });
  assert.deepEqual(calls.at(-1).body, { page: { limit: 20 }, membership_id: mid, state: 'ALL' });
  assert.equal(calls.length, 2);
});

test('Role list uses scoped cursors and rejects a substituted membership, invalid target or missing revision', async () => {
  const { controller: c, calls } = client((tail, body) => tail === 'roles/list' && page([role], body.page.cursor ? '' : 'second') || undefined);
  await c.list(); await c.list(true);
  assert.deepEqual(calls.map(x => x.body), [{ page: { limit: 20 }, state: 'ACTIVE' }, { page: { limit: 20, cursor: 'second' }, state: 'ACTIVE' }]);
  for (const invalid of [{ membership_id: self }, { scope_target: org }, { role: 'STATION_ADMIN' }, { revision: 0 }]) {
    const { controller } = client(tail => tail === 'roles/list' ? page([{ ...role, ...invalid }]) : undefined);
    await controller.open(mid);
    assert.equal(controller.state.phase, 'failed'); assert.equal(controller.state.items.length, 0);
  }
});

test('Role grant pins SELF to the opened member, declines invalid reasons, self-assignment and forged scopes, retries the same operation', async () => {
  let attempts = 0;
  const { controller: c, calls } = client(tail => {
    if (tail !== 'roles/assign') return;
    if (++attempts === 1) throw new ApiError('unavailable');
    return { ...role, id: uuid(10), role: 'APPROVER', reason, replayed: true };
  });
  await c.open(mid);
  for (const patch of [{ reason: '  ' }, { reason: 'x'.repeat(281) }, { reason: 'A\u200b' }, { role: 'OWNER' }, { role: 'unknown' },
    { target: org }, { scope: 'TEAM', target: uuid(55) }, { until: 'bad date' }, { action: 'end', id: uuid(9) }]) await c.apply({ ...intent, ...patch });
  assert.equal(attempts, 0);
  await c.apply(intent); await c.apply({ ...intent, reason: 'Outro' }); await c.retry();
  const writes = calls.filter(x => x.tail === 'roles/assign');
  assert.equal(writes.length, 2); assert.deepEqual(writes[1].body, writes[0].body);
  assert.deepEqual(writes[0].body, { schema_version: 1, operation_id: writes[0].body.operation_id, reason,
    membership_id: mid, role: 'APPROVER', scope: 'SELF', target_id: mid });
  assert.equal(c.state.phase, 'ready');
  const selfOnly = client(tail => tail === 'roles/list' ? page() : { ...member, membership_id: self });
  await selfOnly.controller.open(self); await selfOnly.controller.apply(intent); await selfOnly.controller.apply({ action: 'suspend', reason });
  assert.equal(selfOnly.calls.length, 2);
});

test('A revisioned change accepts only a listed structure target and validates both sides of the replacement', async () => {
  const team = uuid(50), until = '2099-01-02T03:04:05Z';
  const { controller: c, calls } = client(tail => {
    if (tail === 'teams/list') return page([{ id: team, name: 'Equipe Alfa', state: 'ACTIVE' }]);
    if (tail.endsWith('/change')) return { ...data, ended_assignment: ended, new_assignment: { ...role, id: uuid(70),
      role: 'SUPERVISOR', scope_type: 'TEAM', scope_target: team, valid_to: until, reason }, replayed: false };
  });
  await c.open(mid); await c.targets('TEAM');
  const change = { action: 'change', id: role.id, role: 'SUPERVISOR', scope: 'TEAM', target: team, until, reason };
  await c.apply({ ...change, target: uuid(33) }); await c.apply(change);
  const writes = calls.filter(x => x.tail.endsWith('/change'));
  assert.equal(writes.length, 1); assert.equal(writes[0].tail, 'roles/' + role.id + '/change');
  assert.deepEqual(writes[0].body, { schema_version: 1, operation_id: writes[0].body.operation_id, revision: 1, reason,
    role: 'SUPERVISOR', scope: 'TEAM', target_id: team, valid_to: until });
  assert.equal(c.state.phase, 'ready');
});

test('A role conflict invalidates the stale selection, never replays a stale change and fresh proof clears the session', async () => {
  const { controller: c, calls } = client(tail => { if (tail.endsWith('/end')) throw new ApiError('conflict', 'LAST_OWNER'); });
  await c.open(mid); await c.apply({ action: 'end', id: role.id, reason }); await c.retry();
  const writes = calls.filter(x => x.tail.endsWith('/end'));
  assert.equal(writes.length, 1); assert.equal(writes[0].body.revision, 1);
  assert.equal(c.state.memberId, '');
  const fresh = client(() => { throw new ApiError('fresh'); });
  await fresh.controller.list(); assert.equal(fresh.resets.length, 1); assert.equal(fresh.controller.state.authority, null);
});

test('Suspend and reactivate require the observed state and operation acknowledgement, never alter the worker record', async () => {
  let m = member;
  const { controller: c, calls } = client((tail, body) => {
    if (tail.endsWith('/read')) return m;
    if (tail.endsWith('/suspend') || tail.endsWith('/reactivate')) {
      const suspend = tail.endsWith('/suspend');
      m = { ...m, revision: m.revision + 1, state: suspend ? 'SUSPENDED' : 'ACTIVE', suspension_origin: suspend ? 'MANAGER' : '' };
      return { ...m, operation_id: body.operation_id, occurred_at: at, reason, replayed: false, notice_state: 'PENDING_NOTIFICATION_CORE' };
    }
  });
  await c.open(mid);
  for (const action of ['reactivate', 'suspend', 'suspend', 'reactivate']) await c.apply({ action, reason });
  const writes = calls.filter(x => x.body.operation_id);
  assert.deepEqual(writes.map(x => [x.tail, x.body.revision]), [['memberships/' + mid + '/suspend', 3], ['memberships/' + mid + '/reactivate', 4]]);
  assert.equal(c.state.member.state, 'ACTIVE');
});

test('Offboarding requires a fresh, complete handover and explicit acknowledgement of each pending responsibility', async () => {
  const command = { action: 'offboard', reason, flags: [handover.items[0].key] };
  const { controller: c, calls } = client((tail, body) => {
    if (tail.endsWith('/complete')) return { ...handover, operation_id: body.operation_id, reason, replayed: false, occurred_at: at,
      notice_state: 'PENDING_NOTIFICATION_CORE', state: 'ENDED', end_reason: 'OFFBOARDED', revision: 4, handover_state: 'PENDING_MANAGER' };
  });
  await c.open(mid); await c.apply(command); await c.preview();
  await c.apply({ ...command, flags: [] }); await c.apply({ ...command, flags: ['other'] }); await c.apply(command);
  const writes = calls.filter(x => x.body.operation_id);
  assert.equal(writes.length, 1);
  assert.deepEqual(writes[0].body, { schema_version: 1, operation_id: writes[0].body.operation_id, revision: 3, employee_revision: 4,
    reason, terminate_employee: false, handover_digest: handover.handover_digest, flags: command.flags });
  assert.equal(c.state.member.state, 'ENDED');
  const stale = client(tail => tail.endsWith('/offboarding/read') ? { ...handover, revision: 4 } : undefined);
  await stale.controller.open(mid); await stale.controller.preview(); await stale.controller.apply(command);
  assert.equal(stale.calls.some(x => x.body.operation_id), false);
});

test('The exit names every kind of work the person still answers for, and refuses a kind it does not know', async () => {
  const kinds = { ASSET: 'Veículo ou equipamento atribuído', DELEGATION: 'Delegação em vigor', EXPENSE_RETURNED: 'Despesa devolvida para correção',
    FUELING_RETURNED: 'Abastecimento devolvido para correção', TEAM_LINK: 'Vínculo de equipe', TRIP: 'Viagem em andamento', TRIP_RETURNED: 'Viagem devolvida para correção' };
  const read = items => client(tail => tail.endsWith('/offboarding/read') ? { ...handover, items } : undefined).controller;
  const all = read(Object.keys(kinds).map(kind => ({ key: kind + ':' + uuid(77), source_revision: 1 })));
  await all.open(mid); await all.preview();
  assert.deepEqual(all.state.handover.items.map(x => x.label), Object.values(kinds).map(x => x + ' · ' + uuid(77)));
  for (const item of [{ key: 'HOUSE:' + uuid(77), source_revision: 1 }, { key: 'ASSET:' + uuid(77), source_revision: 2 }, { key: 'ASSET:x', source_revision: 1 }]) {
    const bad = read([item]); await bad.open(mid); await bad.preview();
    assert.equal(bad.state.handover, null);
  }
});

test('A lost phone is disconnected by its exact enrolment, with an explicit cause, and the same operation is retried', async () => {
  const phone = { ...data, id: uuid(30), membership_id: mid, label: 'Celular do caminhão', state: 'ENROLLED', revision: 1, revocation_class: '', enrolled_at: at, last_sync_at: null, revoked_at: null };
  const old = { ...phone, id: uuid(31), state: 'REVOKED', revision: 2, revocation_class: 'ACCESS_ENDED', revoked_at: at };
  let lose = true, current = phone;
  const { controller: c, calls } = client((tail, body) => {
    if (tail.endsWith('/devices/list')) return { ...data, devices: body.cursor ? [old] : [current], next_cursor: body.cursor ? '' : 'second' };
    if (tail.endsWith('/revoke')) {
      if (lose) { lose = false; throw new ApiError('unavailable'); }
      current = { ...phone, state: 'REVOKED', revision: 2, revocation_class: body.revocation_class, revoked_at: at };
      return { ...data, device: current, operation_id: body.operation_id, reason: body.reason, replayed: true };
    }
  });
  const command = { action: 'revoke', id: phone.id, cause: 'LOST_OR_COMPROMISED', reason };
  await c.devices(); assert.equal(calls.length, 0);
  await c.open(mid); await c.apply(command); await c.devices();
  assert.equal(c.state.devices.length, 2);
  for (const wrong of [{ ...command, cause: undefined }, { ...command, cause: 'OTHER' }, { ...command, id: old.id }, { ...command, reason: '' }]) await c.apply(wrong);
  assert.equal(calls.some(x => x.body.operation_id), false);
  await c.apply(command); assert.equal(c.state.phase, 'failed'); await c.retry();
  const writes = calls.filter(x => x.body.operation_id);
  assert.equal(writes.length, 2); assert.deepEqual(writes[0].body, writes[1].body);
  assert.equal(writes[0].tail, 'memberships/' + mid + '/devices/' + phone.id + '/revoke');
  assert.deepEqual(writes[0].body, { schema_version: 1, operation_id: writes[0].body.operation_id, revision: 1, revocation_class: 'LOST_OR_COMPROMISED', reason });
  assert.equal(c.state.devices[0].state, 'REVOKED'); assert.equal(c.state.message, 'Aparelho desligado desta empresa.');
  for (const invalid of [{ membership_id: self }, { state: 'REVOKED' }, { revocation_class: 'ACCESS_ENDED' }, { revision: 0 }]) {
    const { controller } = client(tail => tail.endsWith('/devices/list') ? { ...data, devices: [{ ...phone, ...invalid }], next_cursor: '' } : undefined);
    await controller.open(mid); await controller.devices();
    assert.equal(controller.state.phase, 'failed'); assert.equal(controller.state.devices, null);
  }
  const denied = client(undefined, authority(['auth.role.assign']));
  await denied.controller.open(mid); await denied.controller.devices();
  assert.equal(denied.calls.some(x => x.tail.includes('/devices/')), false);
});

test('The device list says when the last record of each phone arrived, and never invents it', async () => {
  const phone = { ...data, id: uuid(30), membership_id: mid, label: 'Celular', state: 'ENROLLED', revision: 1, revocation_class: '', enrolled_at: at, last_sync_at: null, revoked_at: null };
  const read = async last_sync_at => {
    const { controller: c } = client(tail => tail.endsWith('/devices/list') ? { ...data, devices: [{ ...phone, last_sync_at }], next_cursor: '' } : undefined);
    await c.open(mid); await c.devices();
    return c.state.devices;
  };
  assert.equal((await read(null))[0].received, '');
  assert.equal((await read('2026-11-14T08:30:00Z'))[0].received, '2026-11-14T08:30:00Z');
  assert.equal(await read('ontem'), null);
});

test('An old organization can never repopulate the panel after switch, even if its transport ignores cancellation', async () => {
  const answer = deferred();
  const { controller: c, calls } = client(() => answer.promise);
  const pending = c.open(mid); c.select(authority(undefined, uuid(99))); answer.resolve(member); await pending;
  assert.equal(calls.length, 1); assert.ok(calls[0].signal.aborted);
  assert.equal(c.state.member, null); assert.equal(c.state.authority.organization.id, uuid(99));
});

test('the employee shortcut rechecks the person and the current membership before loading assignments',async()=>{
 const a=authority(['idn.employee.read','idn.membership.manage','auth.role.assign']);
 const profile={...data,id:employee,display_name:'Equipe A',registration_number:'P1',access_state:'ACTIVE',state:'ACTIVE',home_unit_id:'',profile_revision:1,work_email:'',work_phone:'',job_title:'Base',membership_id:mid};
 for(const wrong of [false,true]){
  const f=client((tail)=>tail.startsWith('employees/')?profile:tail.startsWith('memberships/')&&wrong?{...member,employee_id:uuid(42)}:undefined,a);
  await f.controller.fromEmployee({...a},employee);
  assert.equal(f.calls.length,0);
  await f.controller.fromEmployee(a,employee);
  assert.deepEqual(f.calls[0].body,{include_membership:true});
  assert.equal(f.calls.some(v=>v.tail==='roles/list'),!wrong);
  assert.equal(f.controller.state.memberId,wrong?'':mid);
 }
 const denied=client(undefined,authority(['idn.employee.read']));
 await denied.controller.fromEmployee(denied.controller.state.authority,employee);
 assert.equal(denied.calls.length,0);
});

test('role filtering remains bound to the next cursor and invalid role keys never travel',async()=>{
 const f=client(()=>page([role],'next'));
 await f.controller.list(false,false,'DRIVER'); await f.controller.list(true);
 assert.equal(f.calls.at(-1).body.role,'DRIVER');
 await f.controller.list(false,false,'UNKNOWN');assert.equal(f.calls.length,2);
});
test('termination is an explicit offboarding choice, bound to the reviewed employee revision',async()=>{
 const {controller:c,calls}=client((tail,body)=>tail.endsWith('/complete')?{...handover,operation_id:body.operation_id,reason,replayed:false,occurred_at:at,
   notice_state:'PENDING_NOTIFICATION_CORE',state:'ENDED',end_reason:'OFFBOARDED',revision:4,handover_state:'PENDING_MANAGER',employee_revision:5,employee_state:'TERMINATED'}:undefined);
 await c.open(mid);await c.preview();
 await c.apply({action:'offboard',reason,flags:[handover.items[0].key],terminate:true});
 assert.equal(calls.at(-1).body.terminate_employee,true);
 assert.equal(c.state.member.state,'ENDED');
 assert.match(c.state.message,/desligado/);
});
test('the activity guide labels every permission of the system catalog', async () => {
  const { readFileSync } = await import('node:fs');
  const { PERMISSION_LABEL } = await load('rolehelp');
  const catalog = readFileSync(new URL('../../contracts/testdata/enterprise/authorization-catalog-v12.psv', import.meta.url), 'utf8');
  assert.match(catalog, /^fiscal\.ledger\.manage\|/m);
  assert.match(PERMISSION_LABEL['fiscal.ledger.manage'], /lançamentos e rascunhos fiscais/);
  for (const line of catalog.trim().split('\n').slice(1)) assert.ok(PERMISSION_LABEL[line.split('|')[0]], line);
});
