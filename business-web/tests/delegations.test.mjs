import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {ApiError}=await load('api');
const {Delegations,period,lastDay}=await load('delegations');
const org=uuid(1),id=uuid(2),operation=uuid(3),me=uuid(5),joao=uuid(6),source=uuid(7),unit=uuid(8),carla=uuid(9);
const auth={accountId:uuid(4),organization:{id:org,name:'Empresa A',membershipId:me},permissions:['auth.delegation.manage']};
const root='/v1/orgs/'+org+'/delegations/',mode={data_mode:'SYNTHETIC'};
const now=new Date(2026,11,22,10,30).getTime(),iso=(...at)=>new Date(...at).toISOString();
const row={id,delegator:{membership_id:me,name:'Ana'},delegate:{membership_id:joao,name:'João'},role:'SUPERVISOR',scope_type:'ORG',scope_target:org,scope_name:'',
 valid_from:'2026-12-22T11:00:00Z',valid_to:'2027-01-15T03:00:00Z',reason:'Férias',revision:1,state:'ACTIVE',may_revoke:true,created_at:'2026-12-22T11:00:00Z',...mode};
const options={maximum_days:30,sources:[{assignment_id:source,role:'FLEET_MANAGER',scope_type:'ORG',scope_target:org,scope_name:'',roles:['FLEET_MANAGER','SUPERVISOR']}],
 substitutes:[{membership_id:joao,name:'João'}],more_substitutes:false,units:[{id:unit,name:'Norte'}]};
const page=(...items)=>({...mode,items,next_cursor:'',at:'2026-12-22T12:00:00Z'});
const reply=(p,b)=>p.endsWith('list')?{...page(row),...(b.options&&{options})}:{...row,id:p.endsWith('create')?b.operation_id:id,replayed:false};
const intent={source,role:'SUPERVISOR',unit:'',member:joao,start:'',end:'2027-01-10',reason:' Férias '};
function fixture(handler=reply,who=auth){
 const calls=[],lost=[];
 const c=new Delegations({async privatePost(p,b,s){calls.push([p,b]);return handler(p,b,s);}},()=>{},message=>lost.push(message),()=>now);
 c.select(who);return {c,calls,lost};
}
test('the section is offered only with its permission, also for a part of the company',async()=>{
 const {c,calls}=fixture();
 c.select({...auth,permissions:['fleet.asset.read']});await c.list();await c.prepare();assert.equal(c.state.authority,null);assert.equal(calls.length,0);
 c.select({...auth,permissions:[],scoped:['auth.delegation.manage']});await c.list();
 assert.deepEqual(calls,[[root+'list',{page:{limit:20},history:false}]]);assert.equal(c.state.items[0].to.name,'João');
});
test('a wrong role, place, state or person fails closed',async()=>{
 for(const bad of [{role:'OWNER'},{role:'DRIVER'},{scope_type:'SELF'},{scope_target:unit},{scope_type:'UNIT'},{state:'OPEN'},{revision:0},{valid_to:'2026-12-22T11:00:00Z'},{valid_to:undefined},
   {delegate:row.delegator},{delegate:{membership_id:joao}},{reason:''},{ended_at:'2026-12-23T11:00:00Z'},{state:'ENDED'},{data_mode:'LIVE'}]){
  const {c}=fixture(()=>page({...row,...bad}));await c.list();assert.equal(c.state.items.length,0,JSON.stringify(bad));
 }
 const {c}=fixture(()=>page(row,row));await c.list();assert.equal(c.state.items.length,0);
 for(const bad of [{maximum_days:181},{maximum_days:0},{sources:[{...options.sources[0],roles:['OWNER']}]},{units:[{id:unit}]},{substitutes:[{membership_id:'x',name:'x'}]}]){
  const other=fixture(()=>({...page(),options:{...options,...bad}}));await other.c.prepare();assert.equal(other.c.state.choices,null,JSON.stringify(bad));
 }
});
test('creating sends only what was offered: now by default, until the last instant of the day',async()=>{
 const {c,calls}=fixture();await c.give(intent,operation);assert.equal(calls.length,0,'nothing was offered yet');
 await c.prepare(' jo ');assert.deepEqual(calls[0][1],{page:{limit:20},history:false,options:true,search:'jo'});
 await c.give(intent,operation);
 assert.deepEqual(calls[1],[root+'create',{schema_version:1,operation_id:operation,assignment_id:source,membership_id:joao,role:'SUPERVISOR',scope:'ORG',target_id:org,reason:'Férias',valid_to:iso(2027,0,10,23,59,59)}]);
 assert.equal(calls[2][0],root+'list');assert.equal(c.state.saved,1);assert.equal(c.state.choices,null);
 await c.prepare();await c.give({...intent,unit,start:'2026-12-28',role:'FLEET_MANAGER'},operation);
 const sent=calls[4][1];assert.equal(sent.scope,'UNIT');assert.equal(sent.target_id,unit);assert.equal(sent.valid_from,iso(2026,11,28));
});
test('what was not offered, a bad day or a missing reason is not sent',async()=>{
 const {c,calls}=fixture();await c.prepare();
 for(const bad of [{source:uuid(20)},{role:'FINANCE'},{role:'OWNER'},{member:carla},{unit:uuid(21)},{reason:'  '},{reason:'x'.repeat(281)},{end:''},{end:'2026-12-21'},{start:'2026-12-20'},{start:'2027-01-11'},{end:'2027-01-21'}])
  await c.give({...intent,...bad},operation);
 await c.give(intent,'not-an-operation');assert.equal(calls.length,1);
 await c.give({...intent,end:'2027-01-21'},operation);assert.match(c.state.message,/30 dias.*20\/01\/2027/);
});
test('the last offered day fits the limit from any hour of the start',()=>{
 for(const hour of [0,10,23]){
  const from=new Date(2026,11,22,hour,59).getTime(),last=lastDay(from,30);
  assert.ok(period('',last,from).until-from<=30*86400000);
 }
 assert.equal(period('2026-12-22','2026-12-22',now).from,now,'today starts now');
 assert.equal(period('x','2026-12-22',now),null);
});
test('refusals are explained in plain words and only wrong data keeps the form',async()=>{
 for(const [error,text,kept] of [[new ApiError('invalid','VALIDATION_FAILED',['valid_to']),/máximo de 30 dias/,true],[new ApiError('invalid','VALIDATION_FAILED',['membership_id']),/outra pessoa com acesso ativo/,true],
   [new ApiError('denied','FORBIDDEN'),/só pode passar uma função que tem agora/,false],[new ApiError('denied','ORG_SUSPENDED'),/suspensa/,false],[new ApiError('conflict','CONFLICT'),/igual neste período/,false]]){
  const {c}=fixture((p,b)=>{if(p.endsWith('create'))throw error;return reply(p,b);});
  await c.prepare();await c.give(intent,operation);assert.match(c.state.message,text);assert.equal(!!c.state.choices,kept);assert.equal(c.state.saved,0);
 }
});
test('ending names the revision once; another person\'s row and a stale one are not sent',async()=>{
 const {c,calls}=fixture();await c.list();const v=c.state.items[0];
 await c.end({...v},operation);assert.equal(calls.length,1);
 await c.end(v,operation);assert.deepEqual(calls[1],[root+id+'/revoke',{schema_version:1,operation_id:operation,revision:1}]);assert.match(c.state.message,/encerrada/);
 const other=fixture(()=>page({...row,may_revoke:false}));await other.c.list();await other.c.end(other.c.state.items[0],operation);assert.equal(other.calls.length,1);
});
test('a suspended company creates none and still ends one',async()=>{
 const {c,calls}=fixture(undefined,{...auth,organization:{...auth.organization,state:'SUSPENDED',reason:'SECURITY'}});
 await c.prepare();assert.equal(calls.length,0);await c.list();await c.end(c.state.items[0],operation);assert.equal(calls[1][0],root+id+'/revoke');
});
test('an unconfirmed creation repeats the same request; leaving the company drops a late answer',async()=>{
 let fail=true;
 const {c,calls}=fixture((p,b)=>{if(p.endsWith('create')&&fail){fail=false;throw new ApiError('unavailable');}return reply(p,b);});
 await c.prepare();await c.give(intent,operation);assert.equal(c.retryable,true);await c.give(intent,uuid(30));assert.equal(calls.length,2);
 await c.retry();assert.deepEqual(calls[2],calls[1]);assert.equal(c.state.saved,1);
 const late=deferred(),other=fixture(()=>late.promise);const work=other.c.list();other.c.clear();late.resolve(page(row));await work;assert.equal(other.c.state.items.length,0);
 const lost=fixture(()=>{throw new ApiError('fresh');});await lost.c.list();assert.equal(lost.lost.length,1);assert.equal(lost.c.state.authority,null);
});
