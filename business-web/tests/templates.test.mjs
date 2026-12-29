import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { ApiError, CompanyApi } = await load('api');
const { Templates, parseTemplate, definition, policy } = await load('templates');
const org = uuid(1), id = uuid(2), asset = uuid(3), category = uuid(4), at = '2026-11-10T14:00:00Z';
const prefix = '/v1/orgs/' + org + '/', data = { data_mode: 'SYNTHETIC' };
const authority = (permissions = ['check.template.manage','fleet.asset.read']) =>
  ({ accountId: uuid(5), organization: { id: org, membershipId: uuid(6), name: 'Empresa de teste' }, permissions });
const rule = { mode: 'BLOCK', validity_seconds: 43200 };
const context = 'DEPARTURE', name = 'Inspeção de saída';
const item = (label, optional = false, critical = false) => ({ label, critical, optional, photo_on_not_ok: false });
const items = [item('Luzes', true), item('Freios', false, true), item('Pneus')];
const draft = { name, target_kind: 'ORGANIZATION', target_ids: [], items };
const selected = { ...draft, version: 1, published_at: at, items: items.map((it, i) => ({ ...it, position: i + 1 })) };
const summary = { template_id: id, context, name, target_kind: 'ORGANIZATION', revision: 1, version: 1, state: 'ACTIVE', policy_revision: 1, created_at: at };
const view = { ...data, ...summary, policy: { ...rule, revision: 1, effective_at: at }, selected_version: selected };
const assetData = { ...data, id: asset, name: 'Caminhão sintético', kind: 'VEHICLE', category: { id: category, label: 'Caminhão' }, fleet_number: 'FR-1',
  unit_id: uuid(10), state: 'ACTIVE', revision: 1, serial_number: '', plate: '', usage_basis: 'DISTANCE', expected_consumption: [], tanks: [] };
const page = (items, next_cursor = '') => ({ items, next_cursor });
const ack = { ...data, template_id: id, revision: 1, version: 1, policy_revision: 1, replayed: false, state: 'ACTIVE' };

function client(handler = () => undefined, auth = authority()) {
  const calls = [], lost = [];
  const c = new Templates({ async privatePost(path, body, signal) {
    const tail = path.slice(prefix.length); calls.push({ tail, body, signal });
    return handler(tail, body) ?? (tail === 'fleet/assets/list' ? page([assetData]) : tail.endsWith('/list') ? page([summary]) : view);
  } }, () => {}, message => lost.push(message));
  c.select(auth);
  return { c, calls, lost };
}

test('B-BR-EMP-330 and 333 enforce exact target, item and policy bounds and keep item order', () => {
  assert.deepEqual(definition(draft).items, items);
  for (const patch of [{ name: ' ' }, { name: 'x'.repeat(81) }, { target_kind: 'ASSETS' }, { target_kind: 'CATEGORIES', target_ids: [id, id] },
    { target_ids: [asset] }, { items: [] }, { items: Array(41).fill(items[0]) }, { items: [item('Freios', true, true)] },
    { items: [item('x\nx')] }, { items: [item('x'.repeat(121))] }]) assert.throws(() => definition({ ...draft, ...patch }));
  assert.deepEqual(policy(rule), rule);
  for (const patch of [{ mode: 'IGNORE' }, { validity_seconds: 3599 }, { validity_seconds: 259201 }, { validity_seconds: 4200.5 }])
    assert.throws(() => policy({ ...rule, ...patch }));
});

test('BUC-EMP-166 validates identity, historical version, explicit policy revision and item positions', () => {
  assert.equal(parseTemplate(view, id).selected_version.items[1].label, 'Freios');
  for (const invalid of [{ template_id: org }, { policy_revision: 2 }, { version: 3 }, { state: 'ARCHIVED' },
    { selected_version: { ...selected, items: [selected.items[2]] } }, { selected_version: { ...selected, items: [] } }])
    assert.throws(() => parseTemplate({ ...view, ...invalid }, id));
});

test('A new departure checklist publishes the exact ordered definition once, even when the reply is lost', async () => {
  let attempts = 0;
  const { c, calls } = client(tail => {
    if (!tail.endsWith('/create')) return;
    if (++attempts === 1) throw new ApiError('unavailable');
    return { ...ack, replayed: true };
  });
  await c.create(context, draft, rule); await c.create('RETURN', draft, rule); await c.retry();
  assert.equal(attempts, 2); assert.deepEqual(calls[0].body, calls[1].body);
  assert.deepEqual(calls[0].body, { schema_version: 1, operation_id: calls[0].body.operation_id, context, name, target_kind: 'ORGANIZATION', items, policy: rule });
  assert.equal(calls[2].tail, 'checklists/templates/' + id + '/read');
  assert.equal(c.state.detail.revision, 1);
});

test('Publication, policy and archive use distinct revision counters. Archived and historical versions are read-only', async () => {
  let current = view;
  const { c, calls } = client((tail, body) => {
    if (tail.endsWith('/read')) return body.version === 1 ? { ...current, selected_version: selected } : current;
    if (tail.endsWith('/publish')) current = { ...view, revision: 2, version: 2, selected_version: { ...selected, version: 2, name: 'Saída revisada' } };
    else if (tail.endsWith('/policy')) current = { ...current, revision: 3, policy_revision: 2, policy: { ...view.policy, mode: 'WARN', revision: 2 } };
    else if (tail.endsWith('/archive')) current = { ...current, revision: 4, state: 'ARCHIVED', archived_at: at };
    else return;
    return { ...ack, state: current.state, revision: current.revision, version: current.version, policy_revision: current.policy_revision };
  });
  await c.open(id); await c.publish({ ...draft, name: 'Saída revisada' }); await c.open(id, 1);
  assert.equal(c.state.detail.selected_version.name, name);
  await c.archive(); await c.open(id); await c.changePolicy({ ...rule, mode: 'WARN' }); await c.archive();
  await c.changePolicy(rule); await c.publish(draft); await c.archive();
  const writes = calls.filter(x => x.body.operation_id);
  assert.deepEqual(writes.map(x => x.body.revision), [1,2,3]);
  assert.equal(writes[0].body.context, undefined); assert.equal(writes[0].body.policy, undefined);
  assert.equal(writes[1].body.mode, 'WARN'); assert.equal(c.state.detail.state, 'ARCHIVED');
});

test('A stale revision refreshes without replay. A changed company cancels a late read and proof loss closes private data', async () => {
  const { c, calls } = client(tail => { if (tail.endsWith('/archive')) throw new ApiError('conflict'); });
  await c.open(id); await c.archive(); await c.retry();
  assert.equal(calls.filter(x => x.body.operation_id).length, 1);
  assert.equal(calls.at(-1).tail, 'checklists/templates/' + id + '/read');
  const answer = deferred(), old = client(() => answer.promise);
  const pending = old.c.list(); old.c.clear(); answer.resolve(page([summary])); await pending;
  assert.deepEqual(old.c.state.items, []); assert.ok(old.calls[0].signal.aborted);
  const fresh = client(() => { throw new ApiError('fresh'); });
  await fresh.c.list(); assert.equal(fresh.lost.length, 1); assert.equal(fresh.c.state.authority, null);
});

test('Applicable read is independently gated by fleet visibility, with no template management or leaked other targets', async () => {
  const applicable = { ...data, match: 'CATEGORY', required: true, asset_id: asset, context, evaluated_at: at,
    template: { template_id: id, name, version: 1, items: selected.items, published_at: at }, policy: view.policy };
  const { c, calls } = client(tail => tail.endsWith('/applicable') ? applicable : undefined, authority(['fleet.asset.read']));
  await c.list(); await c.create(context, draft, rule); await c.open(id); await c.applicable(asset, context);
  assert.equal(calls.length, 0);
  await c.directory(); await c.applicable(asset, context);
  assert.equal(c.state.match.match, 'CATEGORY'); assert.equal(c.state.detail, null);
  const none = client(tail => tail.endsWith('/applicable') ? { ...data, asset_id: asset, context, match: 'NONE', required: false, evaluated_at: at } : undefined);
  await none.c.directory(); await none.c.applicable(asset, context); assert.equal(none.c.state.match.required, false);
  const leaked = client(tail => tail.endsWith('/applicable') ? { ...applicable, template: { ...applicable.template, target_ids: [asset] } } : undefined);
  await leaked.c.directory(); await leaked.c.applicable(asset, context); assert.equal(leaked.c.state.match, null);
});

test('Paths for templates and applicability are distinct from runs and cannot be used for arbitrary template actions', async () => {
  const api = new CompanyApi(() => assert.fail());
  for (const path of ['templates/list','templates/create', ...['read','publish','policy','archive'].map(action => 'templates/' + id + '/' + action), 'assets/' + asset + '/applicable']) {
    await assert.rejects(api.privatePost(prefix + 'checklists/' + path, {}), e => e.kind === 'unauthenticated');
  }
  for (const path of ['templates/' + id + '/delete', 'templates/' + id + '/publish?force', 'templates/policy', 'assets/' + asset + '/publish']) {
    await assert.rejects(api.privatePost(prefix + 'checklists/' + path, {}), e => e.kind === 'denied');
  }
});

test('a fleet shortcut verifies the vehicle and asks the server for its departure checklist',async()=>{
  const owner=authority(['fleet.asset.read']);
  const {c,calls}=client((tail,body)=>tail.endsWith('/read')?assetData:{...data,asset_id:asset,context:body.context,required:false,match:'NONE',evaluated_at:at},owner);
  await c.fromFleet({...owner},asset); assert.equal(calls.length,0);
  await c.fromFleet(owner,asset);
  assert.equal(calls[1].tail,'checklists/assets/'+asset+'/applicable');
  assert.equal(c.state.match.context,'DEPARTURE');assert.equal(c.state.match.asset,asset);
});

test('a vehicle pinned from the fleet can also occur on the next directory page', async () => {
  const owner = authority();
  let pages = 0;
  const { c } = client(tail => {
    if (tail === 'fleet/assets/list') return ++pages === 1 ? page([{...assetData,id:uuid(19)}], 'more') : page([assetData]);
    if (tail.endsWith('/read')) return assetData;
    return {...data, asset_id:asset, context, required:false, match:'NONE', evaluated_at:at};
  }, owner);
  await c.directory();
  await c.fromFleet(owner, asset);
  await c.directory(true);
  assert.equal(c.state.phase, 'ready');
  assert.equal(c.state.nextAsset, '');
  assert.equal(c.state.assets.length, 2);
});
