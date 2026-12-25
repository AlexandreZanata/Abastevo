import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Schedules,parseSchedules}=await load('schedules');
const org=uuid(1),me=uuid(6),other=uuid(7),operation=uuid(3),root='/v1/orgs/'+org+'/reports/schedules/';
const PERMISSIONS=['rpt.export.run','kpi.dashboard.read','trip.trip.read'];
const auth=(state='ACTIVE',permissions=PERMISSIONS)=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:me,state},permissions});
const row=(patch={})=>({id:uuid(20),owner_membership_id:me,report_kind:'rpt.period_summary.pdf',cadence:'WEEKLY',recipient_membership_ids:[me],
  state:'ACTIVE',pause_reason:'',revision:1,next_due_at:'2026-12-28T09:00:00Z',last_run_at:'',...patch});
const candidates=[{membership_id:me,name:'Ana',report_kinds:['rpt.period_summary.pdf','rpt.trip_logbook.pdf']},{membership_id:other,name:'',report_kinds:['rpt.period_summary.pdf']}];
const view=(rows=[row()],patch={})=>({enabled:true,schedules:rows,candidates,data_mode:'SYNTHETIC',...patch});
function fixture({rows=[row()],enabled=true,list,save}={},who=auth()){
 const calls=[],lost=[];let stored=rows;
 const routes={list:list??(()=>view(stored,{enabled})),save:save??(b=>{
   const current=stored.find(r=>r.id===b.schedule_id);
   const next=b.action==='CREATE'?row({id:uuid(30),report_kind:b.report_kind,cadence:b.cadence,recipient_membership_ids:[...b.recipient_membership_ids].sort()})
     :{...current,state:{PAUSE:'PAUSED',RESUME:'ACTIVE',END:'ENDED'}[b.action],revision:b.revision+1,next_due_at:b.action==='RESUME'?'2027-01-04T09:00:00Z':''};
   stored=[...stored.filter(r=>r.id!==next.id),next];
   return {schedule:next,replayed:false,operation_id:b.operation_id,data_mode:'SYNTHETIC'};})};
 const c=new Schedules({async privatePost(p,b,s){calls.push([p,b,s]);return routes[p.split('/').at(-1)](b,p,s);}},()=>{},m=>lost.push(m));
 c.select(who);return {c,calls,lost,writes:()=>calls.filter(([p])=>p.endsWith('/save'))};
}
test('schedules use two exact private routes',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','save'])await api.privatePost(root+suffix,{});
 for(const suffix of ['','run','list?x=1',uuid(20),uuid(20)+'/save','save/'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,2);
});
test('nothing is read before the member asks, and the list is kept as the server answered',async()=>{
 const {c,calls}=fixture({enabled:false});assert.equal(calls.length,0);await c.load();
 assert.deepEqual(calls.map(x=>x.slice(0,2)),[[root+'list',{}]]);
 assert.equal(c.state.enabled,false);assert.equal(c.state.schedules.length,1);assert.equal(c.state.candidates.length,2);
 assert.match(c.state.message,/desligados/);
});
test('a schedule is created with the chosen kind, cadence and recipients',async()=>{
 const {c,writes}=fixture({rows:[]});await c.load();
 assert.deepEqual(c.kinds().map(k=>k[0]),['rpt.period_summary.pdf','rpt.trip_logbook.pdf']);
 await c.create({kind:'rpt.period_summary.pdf',cadence:'MONTHLY',recipients:[me,other]},operation);
 assert.deepEqual(writes()[0].slice(0,2),[root+'save',{schema_version:1,operation_id:operation,action:'CREATE',report_kind:'rpt.period_summary.pdf',cadence:'MONTHLY',recipient_membership_ids:[me,other]}]);
 assert.equal(c.state.schedules.length,1);assert.match(c.state.message,/Agendamento criado/);
});
test('a create the server would refuse is not sent',async()=>{
 const {c,writes}=fixture({rows:[]});await c.load();
 for(const choice of [{kind:'rpt.fueling_statement.pdf',cadence:'WEEKLY',recipients:[me]},{kind:'org.full_export.zip',cadence:'WEEKLY',recipients:[me]},
   {kind:'rpt.period_summary.pdf',cadence:'DAILY',recipients:[me]},{kind:'rpt.period_summary.pdf',cadence:'WEEKLY',recipients:[]},
   {kind:'rpt.trip_logbook.pdf',cadence:'WEEKLY',recipients:[other]},{kind:'rpt.period_summary.pdf',cadence:'WEEKLY',recipients:[me,me]},
   {kind:'rpt.period_summary.pdf',cadence:'WEEKLY',recipients:Array.from({length:11},(_,i)=>uuid(40+i))}])await c.create(choice,operation);
 assert.equal(writes().length,0);assert.notEqual(c.state.message,'');
});
test('pause, resume and end send the listed revision; only the owner resumes',async()=>{
 const {c,writes}=fixture();await c.load();
 await c.change(uuid(20),'PAUSE',operation);
 assert.deepEqual(writes()[0][1],{schema_version:1,operation_id:operation,action:'PAUSE',schedule_id:uuid(20),revision:1});
 assert.equal(c.state.schedules[0].state,'PAUSED');
 await c.change(uuid(20),'RESUME',uuid(4));await c.change(uuid(20),'END',uuid(8));
 assert.deepEqual(writes().map(w=>w[1].revision),[1,2,3]);assert.equal(c.state.schedules[0].state,'ENDED');
 await c.change(uuid(20),'END',uuid(9));assert.equal(writes().length,3);
 const theirs=fixture({rows:[row({owner_membership_id:other,state:'PAUSED',next_due_at:''})]});await theirs.c.load();
 await theirs.c.change(uuid(20),'RESUME',operation);assert.equal(theirs.writes().length,0);
 assert.deepEqual(theirs.c.actions(theirs.c.state.schedules[0]),['END']);
});
test('a stored schedule without a due instant is confirmed by its owner only while schedules run',async()=>{
 const stored=row({next_due_at:''});
 const on=fixture({rows:[stored]});await on.c.load();assert.deepEqual(on.c.actions(on.c.state.schedules[0]),['RESUME','PAUSE','END']);
 const off=fixture({rows:[stored],enabled:false});await off.c.load();assert.deepEqual(off.c.actions(off.c.state.schedules[0]),['PAUSE','END']);
 await off.c.create({kind:'rpt.period_summary.pdf',cadence:'WEEKLY',recipients:[me]},operation);assert.equal(off.writes().length,0);
 const old=fixture({rows:[row({state:'PAUSED',report_kind:'consolidated',pause_reason:'REPORT_KIND_UNSUPPORTED',next_due_at:'',recipient_membership_ids:null})]});
 await old.c.load();assert.deepEqual(old.c.actions(old.c.state.schedules[0]),['END']);
});
test('a refusal keeps what was consulted, a conflict asks for a new read and an unconfirmed command repeats',async()=>{
 const bad=fixture({save:()=>{throw new ApiError('invalid','VALIDATION_FAILED');}});await bad.c.load();
 await bad.c.change(uuid(20),'PAUSE',operation);assert.match(bad.c.state.message,/destinatário/);assert.equal(bad.c.state.schedules.length,1);
 const stale=fixture({save:()=>{throw new ApiError('conflict','CONFLICT');}});await stale.c.load();
 await stale.c.change(uuid(20),'PAUSE',operation);assert.match(stale.c.state.message,/20 agendamentos|Consulte/);assert.equal(stale.c.state.schedules,null);
 let broken=true;const lossy=fixture({save:b=>{if(broken){broken=false;throw new ApiError('unavailable');}return {schedule:row({state:'PAUSED',revision:2}),replayed:true,operation_id:b.operation_id,data_mode:'SYNTHETIC'};}});
 await lossy.c.load();await lossy.c.change(uuid(20),'PAUSE',operation);assert.equal(lossy.c.retryable,true);
 await lossy.c.retry();assert.equal(lossy.c.retryable,false);assert.deepEqual(lossy.writes()[0][1],lossy.writes()[1][1]);
});
test('no right, a suspended company and a late answer send or show nothing',async()=>{
 const none=fixture({},auth('ACTIVE',['kpi.dashboard.read']));await none.c.load();assert.equal(none.calls.length,0);assert.equal(none.c.state.authority,null);
 const held=fixture({},auth('SUSPENDED'));await held.c.load();await held.c.change(uuid(20),'END',operation);assert.equal(held.writes().length,0);
 const gate=deferred(),late=fixture({list:()=>gate.promise});const pending=late.c.load();late.c.clear();gate.resolve(view());await pending;assert.equal(late.c.state.schedules,null);
});
test('malformed answers are refused',()=>{
 assert.equal(parseSchedules(view()).schedules[0].revision,1);
 for(const bad of [{id:'x'},{owner_membership_id:''},{state:'RUNNING'},{revision:0},{next_due_at:'tomorrow'},{recipient_membership_ids:[1]},{report_kind:''}])
   assert.throws(()=>parseSchedules(view([row(bad)])),JSON.stringify(bad));
 for(const bad of [{enabled:'yes'},{data_mode:'X'},{candidates:null},{candidates:[{membership_id:'x',name:'',report_kinds:[]}]}])
   assert.throws(()=>parseSchedules(view([],bad)),JSON.stringify(bad));
});
