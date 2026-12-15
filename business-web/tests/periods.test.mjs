import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, json, deferred } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Periods}=await load('periods');
const close='fin.period.close',reopen='fin.period.reopen';
const org=uuid(1),id=uuid(2),month='2026-10',at='2026-10-31T22:15:45.123456Z';
const auth={accountId:uuid(3),organization:{id:org,name:'Empresa A',membershipId:uuid(4)},permissions:[close,reopen]};
const root='/v1/orgs/'+org+'/finance/periods/';
const initial={data_mode:'SYNTHETIC',period:month,period_id:null,time_basis:'REPORTING_DAY',start_day:'2026-10-01',end_day:'2026-11-01',state:'OPEN',revision:1,history:[]};
const reason='  Correção aprovada pelos responsáveis financeiros  ';
const history=['LOCK','REOPEN','RELOCK'].map((kind,i)=>({kind,revision:i+2,from_state:['OPEN','LOCKED','REOPENED'][i],to_state:i===1?'REOPENED':'LOCKED',
  authority:i===1?reopen:close,reason:i===1?reason:'',actor_account_id:auth.accountId,actor_membership_id:auth.organization.membershipId,operation_id:uuid(10+i),recorded_at:at}));
const detail=n=>n===1?initial:{...initial,revision:n,period_id:id,state:history[n-2].to_state,history:history.slice(0,n-1)};
const ack=n=>({period:month,period_id:id,kind:history[n-2].kind,state:history[n-2].to_state,revision:n,recorded_at:at,replayed:false,data_mode:'SYNTHETIC'});
function fixture(handler,who=auth){
 const calls=[],lost=[];
 const c=new Periods({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
test('calendar month routes are private and admit no extra verbs, dates, guessed paths or queries',async()=>{
 const calls=[];
 const api=new CompanyApi(async(p)=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:at,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','0001-01/read','2026-10/close','9999-12/reopen'])await api.privatePost(root+suffix,{});
 for(const suffix of ['list?all','0000-01/read','2026-13/read','2026-0/read','2026-10/read/','2026-10/approve','2026-10-01/close'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,4);
});
test('BUC-EMP-108 lock, reopen with the exact private reason and relock show complete server history',async()=>{
 let rev=1;
 const {c,calls}=fixture(p=>p.endsWith('/read')?detail(rev):ack(++rev));
 await c.read(month);
 for(let i=0;i<3;i++){
   assert.equal(c.state.detail.revision,i+1);
   await c.change(history[i].reason,uuid(10+i));
   assert.deepEqual(calls[1+i*2].slice(0,2),[root+month+'/'+(i===1?'reopen':'close'),{schema_version:1,operation_id:uuid(10+i),revision:i+1,...(i===1?{reason}:{})}]);
   assert.equal(c.state.detail.history.length,i+1);
 }
 assert.equal(c.state.detail.history[1].reason,reason);assert.equal(c.state.detail.state,'LOCKED');
});
test('reject invalid dates and malformed transitions, only whole-organization capabilities expose changes',async()=>{
 const {c,calls}=fixture(()=>initial,{...auth,permissions:[reopen]});
 await c.read(month);await c.list();assert.equal(calls.length,0);
 c.select(auth);for(const m of ['0000-12','2026-13','2026-9','2026-10-01'])await c.read(m);
 assert.equal(calls.length,0);
 for(const who of [{...auth,permissions:[close]},{...auth,organization:{...auth.organization,state:'ARCHIVED'}}]){
  const test=fixture(()=>detail(2),who);await test.c.read(month);assert.equal(test.c.canChange,false);await test.c.change('correção',uuid(20));assert.equal(test.calls.length,1);
 }
 for(const v of [{...detail(2),end_day:'2026-10-31'},{...initial,revision:2},{...detail(3),history:[history[1]]},
   {...detail(2),history:[{...history[0],authority:reopen}]},{...detail(2),period_id:null},{...initial,period:'2026-09'}]){
  const {c}=fixture(()=>v);await c.read(month);assert.equal(c.state.detail,null);
 }
 const locked=fixture(()=>detail(2));await locked.c.read(month);
 for(const text of ['', ' \u3000 ', 'a\nb','a'.repeat(281)])await locked.c.change(text,uuid(60));
 assert.equal(locked.calls.length,1);assert.equal(locked.c.state.detail.revision,2);
});
test('locked list binds filter and cursor; denial or another organization clears every open detail',async()=>{
 const wait=deferred();
 const {c,calls}=fixture((p,b)=>p.endsWith('list')?b.cursor?{items:[],next_cursor:''}:{items:[detail(2)],next_cursor:'position_1'}:wait.promise);
 await c.list('LOCKED');await c.next();
 assert.deepEqual(calls.map(x=>x[1]),[{state:'LOCKED',limit:20},{state:'LOCKED',limit:20,cursor:'position_1'}]);
 assert.equal(c.state.items.length,1);
 const pending=c.read(month);c.select({...auth,organization:{...auth.organization,id:uuid(6)}});wait.resolve(detail(3));await pending;
 assert.equal(c.state.items.length,0);assert.equal(c.state.detail,null);assert.ok(calls.at(-1)[2].aborted);
});
test('lost acknowledgement retries the identical command, then uses a read; stale conflicts never resubmit',async()=>{
 let writes=0;
 const {c,calls}=fixture(p=>{if(p.endsWith('/read'))return detail(writes?2:1);if(!writes++)throw new ApiError('unavailable');return {...ack(2),replayed:true}});
 await c.read(month);await c.change('',uuid(10));assert.ok(c.retryable);await c.change('',uuid(22));await c.retry();
 assert.deepEqual(calls[1][1],calls[2][1]);assert.equal(calls.length,4);assert.equal(c.state.detail.state,'LOCKED');
 let n=0;
 const stale=fixture(p=>{if(p.endsWith('/read'))return detail(++n);throw new ApiError('conflict');});
 await stale.c.read(month);await stale.c.change('',uuid(32));await stale.c.retry();
 assert.equal(stale.c.state.detail.revision,2);assert.equal(stale.calls.length,3);assert.match(stale.c.state.message,/mudou/);
});
test('confirmed writes are never replayed after a failed refresh, and revoked authority purges reasons',async()=>{
 let read=0;
 const {c,calls}=fixture(p=>{if(!p.endsWith('/read'))return ack(2);if(read++)throw new ApiError('unavailable');return initial});
 await c.read(month);await c.change('',uuid(10));await c.retry();assert.equal(c.retryable,false);assert.equal(calls.length,3);assert.equal(c.state.detail,null);
 for(const kind of ['denied','fresh','unauthenticated']){
  const f=fixture(p=>{if(p.endsWith('/read'))return detail(3);throw new ApiError(kind);});
  await f.c.read(month);await f.c.change('',uuid(12));assert.equal(f.c.state.detail,null);assert.equal(f.lost.length,kind==='denied'?0:1);
 }
});
