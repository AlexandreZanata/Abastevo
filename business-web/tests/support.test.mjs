import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Support}=await load('support');
const org=uuid(1), batch=uuid(2), operation=uuid(3), request=uuid(6);
const permission='back.support.approve';
const auth={accountId:uuid(4),organization:{id:org,name:'Empresa A',membershipId:uuid(5)},permissions:[permission]};
const root='/v1/orgs/'+org+'/support/';
const item={request_id:request,revision:1,state:'REQUESTED',views:0,expires_at:'2099-12-10T19:00:00Z'};
const approved={...item,batch_id:batch,revision:2,state:'APPROVED'};
const statement={batch_id:batch,total:3,unmatched:2,confirmed_at:'2026-12-10T19:00:00Z'};
const page={items:[item],batches:[statement],category:'FUEL_CARD_IMPORT',duration_minutes:120,data_mode:'SYNTHETIC'};
const ack={request_id:request,revision:2,decision:'APPROVE',data_mode:'SYNTHETIC',replayed:false};
function fixture(handler,who=auth){
 const calls=[],lost=[];
 const c=new Support({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
test('company support client cannot act as platform operator or change the scope',async()=>{
 const calls=[];
 const api=new CompanyApi(async(p)=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','decide'])await api.privatePost(root+suffix,{});
 for(const suffix of ['list?all','decide/','request','read','../decide','documents','location'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 await assert.rejects(api.privatePost('/v1/admin/organizations/'+org+'/support/request',{}),{kind:'denied'});
 assert.equal(calls.length,2);
});
test('support grants only one displayed exception batch; duplicate, changed and forbidden scopes fail closed',async()=>{
 for(const patch of [{items:[item,item]},{items:[{...item,views:1}]},{items:[{...approved,batch_id:undefined}]},{category:'DOCUMENTS'},{duration_minutes:121},{batches:[{...statement,unmatched:0}]},{batches:[{...statement,unmatched:4}]},{batches:[statement,statement]}]){
   const {c}=fixture(()=>({...page,...patch}));await c.list();assert.equal(c.state.items.length,0);assert.equal(c.state.batches.length,0);
 }
 const {c,calls}=fixture(p=>p.endsWith('decide')?ack:page);
 await c.list();
 for(const [id,d,b] of [[uuid(9),'APPROVE',batch],[request,'DENY',batch],[request,'END'],[request,'APPROVE'],[request,'APPROVE',uuid(9)],[request,'READ',batch]]){
   await c.decide(id,d,operation,b);
 }
 assert.equal(calls.length,1);
 await c.decide(request,'APPROVE',operation,batch);
 assert.deepEqual(calls[1].slice(0,2),[root+'decide',{schema_version:1,operation_id:operation,request_id:request,revision:1,decision:'APPROVE',batch_id:batch}]);
 assert.equal(calls[2][0],root+'list');
});
test('deny and end are separate from consent, use observed revision and transmit no batch',async()=>{
 for(const [row,decision] of [[item,'DENY'],[approved,'END'],[{...approved,state:'ACTIVE',views:2},'END']]){
   const {c,calls}=fixture(p=>p.endsWith('decide')?{...ack,decision,revision:row.revision+1}:{...page,items:[row]});
   await c.list();await c.decide(request,decision,operation);
   assert.deepEqual(calls[1][1],{schema_version:1,operation_id:operation,request_id:request,revision:row.revision,decision});
   assert.equal(calls.length,3);
 }
});
test('permission, fresh proof and company switch invalidate support controls and late responses',async()=>{
 const denied=fixture(()=>page,{...auth,permissions:['integ.connection.manage']});
 await denied.c.list();assert.equal(denied.calls.length,0);
 const wait=deferred(),{c,calls}=fixture(()=>wait.promise);const pending=c.list();
 c.select({...auth,organization:{...auth.organization,id:uuid(9)}});wait.resolve(page);await pending;
 assert.ok(calls[0][2].aborted);assert.deepEqual(c.state.items,[]);assert.deepEqual(c.state.batches,[]);
 const stale=fixture(p=>{if(p.endsWith('decide'))throw new ApiError('fresh');return page;});
 await stale.c.list();await stale.c.decide(request,'DENY',operation);
 assert.equal(stale.lost.length,1);assert.equal(stale.c.state.authority,null);
});
