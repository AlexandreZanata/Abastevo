import test from 'node:test';
import assert from 'node:assert/strict';
import {compile,uuid} from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CurrentMemberships,orgNotice,reachNotice,trailOnly,ROLES}=await load('company');
const {onboarding}=await load('overview');
const company={id:uuid(1),membership_id:uuid(2),name:'Synthetic'};
async function context(fields){
 const source=new CurrentMemberships({privatePost:async()=>({account_id:uuid(3),organizations:[{...company,...fields}],next_after_org_id:''})});
 return (await source.list(uuid(3),new AbortController().signal)).organizations[0];
}
test('B-BR-EMP-171 marks read-only organizations with plain reasons and refuses unknown lifecycle data',async()=>{
 const suspension=await context({state:'SUSPENDED',suspension_reason:'TERMS'});
 assert.match(orgNotice(suspension),/suspensa.*termos/i);
 assert.match(orgNotice(await context({state:'ARCHIVED',suspension_reason:''})),/arquivada/i);
 assert.match(orgNotice(await context({state:'PENDING_SETUP',suspension_reason:''})),/configuração/i);
 assert.equal(orgNotice(await context({state:'ACTIVE',suspension_reason:''})),'');
 for (const item of [{state:'CLOSED'},{state:'SUSPENDED'},{state:'UNKNOWN'},{state:'ACTIVE',suspension_reason:'SECURITY'},
   {state:'ARCHIVED',suspension_reason:'unknown'},{suspension_reason:'TERMS'}]) await assert.rejects(context(item));
});
test('B-BR-EMP-701 keeps partial permissions apart, opens lists with them and refuses a malformed answer',async()=>{
 const {may,partial}=await load('model'),{ExpenseReviews}=await load('expensereviews'),{Vehicles}=await load('vehicles');
 const read=async(fields,mode)=>{
  const row={...company,...(mode?{data_mode:mode}:{})};
  const source=new CurrentMemberships({privatePost:async p=>p.endsWith('contexts/read')?{account_id:uuid(3),organization:row,permissions:['fuel.fueling.review'],
   invitation_grants:[],invitation_validity_days:7,...fields}:{account_id:uuid(3),organizations:[row],next_after_org_id:''}});
  await source.list(uuid(3),new AbortController().signal);
  return source.authorize(uuid(3),company.id,new AbortController().signal);
 };
 const whole=await read({}),some=await read({scoped_permissions:['fleet.asset.read','exp.expense.review','gps.trail.read']});
 assert.equal('scoped' in whole,false); assert.equal(reachNotice(whole),''); assert.equal(may(whole,'fleet.asset.read'),false);
 assert.equal(may(some,'fleet.asset.read'),true); assert.equal(partial(some,'fleet.asset.read'),true);
 assert.equal(may(some,'fuel.fueling.review'),true); assert.equal(partial(some,'fuel.fueling.review'),false);
 assert.equal(may(null,'fleet.asset.read'),false); assert.match(reachNotice(some),/uma parte da empresa/);
 assert.deepEqual((await read({scoped_permissions:['fleet.asset.read','gps.trail.read']},'PILOT')).scoped,['fleet.asset.read']);
 // B-BR-FIS-190: only the server announces an optional surface.
 assert.equal('features' in whole,false); assert.deepEqual((await read({features:['fiscal']})).features,['fiscal']);
 for (const bad of ['fiscal',[1],['fiscal','fiscal'],null]) await assert.rejects(read({features:bad}));
 // B-BR-FIS-278. The fresh preparation signal is separate from the read permissions.
 const prepare='fiscal.document.prepare', enabled={features:['fiscal'],permissions:['fiscal.ledger.manage',prepare]};
 for (const signal of [false,undefined]) {
  const result=await read({...enabled,fiscal_document_preparation:signal});
  assert.deepEqual(result.permissions,['fiscal.ledger.manage']);
 }
 assert.deepEqual((await read({...enabled,fiscal_document_preparation:true})).permissions,['fiscal.ledger.manage',prepare]);
 assert.deepEqual((await read({...enabled,permissions:[],fiscal_document_preparation:true})).permissions,[prepare]);
 assert.deepEqual((await read({...enabled,features:[],fiscal_document_preparation:true})).permissions,[]);
 for (const malformed of [1,'true',null,{}]) await assert.rejects(read({...enabled,fiscal_document_preparation:malformed}));
 const fiscal=['fiscal.ledger.manage','fiscal.ledger.read','fiscal.document.read','fiscal.document.export','fiscal.document.approve'];
 const grants={permissions:['auth.role.assign',...fiscal],scoped_permissions:fiscal,role_guide:{FINANCE:{assigned:[...fiscal,'fin.payment.record'],own:[]}}};
 for (const mode of [undefined,'PILOT']) {
  const closed=await read(grants,mode),open=await read({...grants,features:['fiscal']},mode);
  assert.deepEqual([closed.permissions,closed.scoped,closed.roleGuide.FINANCE.assigned],[['auth.role.assign'],undefined,['fin.payment.record']]);
  assert.deepEqual([open.permissions,open.scoped,open.roleGuide.FINANCE.assigned],[grants.permissions,fiscal,[...fiscal,'fin.payment.record']]);
 }
 for (const bad of ['fleet.asset.read',[1],['Fleet'],['fleet.asset.read','fleet.asset.read'],null]) await assert.rejects(read({scoped_permissions:bad}));
 const make=who=>{const c=new ExpenseReviews({privatePost:async()=>({})},()=>{},()=>{});c.select(who);return c;};
 assert.equal(make(some).canReview,true); assert.equal(make(whole).state.authority,null);
 const cars=new Vehicles({privatePost:async()=>({})},()=>{},()=>{}); cars.select(some);
 assert.equal(cars.has('fleet.asset.read'),true); assert.equal(cars.whole('fleet.asset.read'),false);
});
test('JRN-01 suggests one next step using only confirmed records, never guesses from incomplete pages',()=>{
 const empty={items:[],nextCursor:''}, one=data=>({items:[data],nextCursor:''});
 const invites=one({state:'ACCEPTED',grants:[{role:'DRIVER'}]});
 const vehicle=one({state:'ACTIVE',kind:'VEHICLE'});
 assert.equal(onboarding(empty,empty,empty).target,'employees-title');
 assert.equal(onboarding(one({state:'EXPIRED',grants:[]}),empty,empty).target,'employees-title');
 assert.equal(onboarding(invites,empty,empty).target,'fleet-title');
 assert.equal(onboarding(invites,vehicle,empty).target,'missions-title');
 assert.equal(onboarding(invites,vehicle,one({state:'COMPLETED'})).completed,1);
 const partial=onboarding({...invites,nextCursor:'more'},vehicle,empty);
 assert.equal(partial.partial,true);
 assert.equal(partial.target,'');
 assert.equal(onboarding(one({state:'ACCEPTED',grants:[{role:'ADMIN'}]}),vehicle,empty).target,'employees-title');
});

test('Manager summary keeps only open work, orders by actual start and preserves the source page',()=>{
 const empty={items:[],nextCursor:''};
 const items=[
  {state:'CANCELLED',id:'cancelled',startsAt:'2026-02-10T08:00:00Z'},
  {state:'ASSIGNED',id:'c',startsAt:'2026-02-10T10:00:00Z'},
  {state:'COMPLETED',id:'complete',startsAt:'2026-02-10T09:00:00Z'},
  {state:'ACCEPTED',id:'b',startsAt:'2026-02-10T07:00:00-03:00'},
  {state:'DECLINED',id:'a',startsAt:'2026-02-10T09:55:00Z'},
  {state:'IN_PROGRESS',id:'d',startsAt:'2026-02-10T13:10:00Z'},
 ];
 const view=onboarding(empty,empty,{items,nextCursor:'further'});
 assert.equal(view.partial,true);
 assert.equal(view.open,4);
 assert.equal(view.completed,1);
 assert.deepEqual(view.agenda.map(m=>m.id),['a','b','c']);
 assert.equal(items[0].id,'cancelled');
 assert.equal(view.target,'');
 assert.deepEqual(onboarding(empty,empty,empty).agenda,[]);
});

test('only who reads nothing but the trail gets the first screen of the auditor', () => {
  const of = (permissions, scoped) => ({ permissions, ...(scoped && { scoped }) });
  assert.equal(trailOnly(of(['audit.event.read'])), true);
  assert.equal(trailOnly(of(['audit.event.read'], [])), true);
  // The second role of a manager, a driver, a data manager and a unit supervisor.
  for (const other of [undefined, of([]), of([], ['audit.event.read']), of(['audit.event.read', 'org.settings.read']),
    of(['audit.event.read', 'exp.expense.read']), of(['data.usage.read', 'audit.event.read']),
    of(['audit.event.read'], ['fleet.asset.read'])]) assert.equal(trailOnly(other), false);
  assert.match(ROLES.AUDITOR, /vê só o registro das alterações/);
});

test('a role that opens nothing with its reach says so on the first screen', () => {
  // An auditor of one unit: the trail is read only over the whole company.
  assert.match(reachNotice({ permissions: [] }), /não abre registros neste painel/);
  assert.match(reachNotice({ permissions: [], scoped: ['trip.trip.read'] }), /uma parte da empresa/);
  for (const other of [undefined, {}, { permissions: ['audit.event.read'] }]) assert.equal(reachNotice(other), '');
});

test('a supervisor reads just the permitted pages and never gets a company-wide onboarding claim', async () => {
  const { overviewSources } = await load('overview');
  const active = { state: 'ACTIVE' };
  const scope = (permissions, scoped = [], organization = active) => overviewSources({ organization, permissions, scoped });
  assert.deepEqual(scope([], ['fleet.asset.read']), { fleet: true, missions: false, invites: false, limited: true });
  assert.deepEqual(scope(['trip.mission.manage']), { fleet: false, missions: true, invites: false, limited: false });
  assert.equal(scope(['audit.event.read']), null);
  assert.equal(scope(['fleet.asset.read'], [], { state: 'ARCHIVED' }), null);
  const empty = { items: [], nextCursor: '' };
  const fleet = onboarding(null, empty, null);
  assert.equal(fleet.active, 0);
  assert.equal(fleet.accepted, null);
  assert.equal(fleet.completed, null);
  assert.equal(fleet.open, null);
  assert.equal(fleet.target, 'fleet-title');
  assert.equal(onboarding(empty, empty, empty, true).target, 'missions-title');
  assert.equal(onboarding(null, null, { ...empty, nextCursor: 'next' }).target, '');
});
