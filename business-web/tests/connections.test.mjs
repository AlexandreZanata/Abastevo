import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, deferred, json, uuid } from './support.mjs';
const {load,cleanup}=compile(); process.on('exit',cleanup);
const {ApiError,CompanyApi}=await load('api');
const {Connections,HEADER,amounts}=await load('connections');
const org=uuid(1), id=uuid(2), approval=uuid(3), account=uuid(4), op=uuid(5);
const manage='integ.connection.manage', run='import.batch.run', review='fuel.fueling.review';
const authority={accountId:uuid(9),organization:{id:org,membershipId:uuid(10),name:'Empresa A'},permissions:[manage,run,review]};
const other={...authority,organization:{id:uuid(11),membershipId:uuid(12),name:'Empresa B'}};
const base='/v1/orgs/'+org+'/integrations/connections/', card=id+'/fuel-card/';
const at='2026-11-01T18:00:00Z';
const connection={id,label:'Conta de teste',kind:'FUEL_CARD_STATEMENT',provider:'synthetic-card',state:'ACTIVE',revision:2,changed_at:at,approval_current:true};
const list=(row=connection)=>({connections:[row],next_cursor:''});
const csv=HEADER+'\n'+uuid(6)+',,'+at+',BRL,31900\n'+uuid(7)+','+uuid(8)+','+at+',BRL,650\n';
const file=new Blob([csv]);
const rows=[{row:1,paid_centavos:31900,status:'REVIEW_REQUIRED'},{row:2,paid_centavos:650,status:'LINKED'}];
const preview={rows,preview_token:'opaque_preview-1',replayed:false};
function fixture(handler,permissions=authority.permissions){
 const calls=[],lost=[];
 const courier={privatePost(path,b,signal){calls.push([path,structuredClone(b),signal]);return handler(path.slice(base.length),b,signal);}};
 const c=new Connections(courier,()=>{},message=>lost.push(message));
 c.select({...authority,permissions});
 return {c,calls,lost};
}
test('company POST paths admit exactly six integration actions, never vendor, public or accounting transports',async()=>{
 const sent=[];
 const api=new CompanyApi(async(path)=>{
  if(path.endsWith('/session/read'))return json({},401);
  if(path.endsWith('/keys/login'))return json({account:{account_id:account},session:{family_id:uuid(65),access_token:'exchange'}});
  if(path.endsWith('/session/login'))return json({account_id:account,authenticated_at:at,expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  sent.push(path);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','configure',id+'/activate',id+'/disable',card+'preview',card+'confirm'])await api.privatePost(base+suffix,{});
 for(const suffix of ['approvals','configure/','list?all','id/activate',id+'/delete',id+'/webhook',id+'/accounting/'+op,card+'preview/',card+'import',card+'preview?key=bad'])await assert.rejects(api.privatePost(base+suffix,{}),{kind:'denied'});
 await assert.rejects(api.privatePost('/v1/integrations/orgs/'+org+'/connections/'+id+'/accounting/'+op,{}),{kind:'denied'});
 assert.equal(sent.length,6);
});
test('only the current reviewed CSV mapping leaves the browser; no card numbers, currency conversions, duplicate candidates or rounding',()=>{
 assert.deepEqual(amounts(csv),[31900,650]);
 assert.deepEqual(amounts(csv.replaceAll('\n','\r\n').replace('BRL','"BRL"')),[31900,650]);
 for(const invalid of [csv.replace('BRL','USD'),csv.replace(uuid(6),'1234567890123456'),csv.replace('31900','319.00'),
   csv.replace('31900','0001'),csv.replace('31900','0'),csv.replace('31900','1000000000001'),csv.replace(at,'2026-02-31T18:00:00Z'),
   csv.replace(at,'2026-10-31T18:00:00.000Z'),csv.replace(uuid(6),uuid(7)),csv.replace(',,',','+uuid(8)+','),
   csv.replace('currency','card_number'),HEADER+'\n',csv+' '.repeat(65536)])assert.throws(()=>amounts(invalid),{kind:'invalid'});
});
test('only an existing scoped approval can configure; lifecycle changes pin IDs and displayed revisions, including retries',async()=>{
 const configured={...connection,state:'CONFIGURED',revision:1};
 let n=0;
 const {c,calls}=fixture((p,b)=>{
   if(p==='configure'&&!n++)throw new ApiError('unavailable');
   if(p==='configure')return {connection:configured,replayed:true};
   return {connection:p.endsWith('/activate')?connection:{...connection,state:'DISABLED',revision:3},replayed:false};
 });
 await c.configure(approval,1,connection.label,id);
 assert.ok(c.retryable);await c.configure(approval,1,'other',op);await c.retry();assert.equal(c.retryable,false);
 const request={schema_version:1,operation_id:id,label:connection.label,approval_id:approval,approval_revision:1};
 assert.deepEqual(calls.map(x=>x.slice(0,2)),Array(2).fill([base+'configure',request]));
 await c.set(id,'activate',op);await c.set(id,'activate',uuid(19));await c.set(id,'disable',uuid(18));
 assert.deepEqual(calls.slice(2).map(x=>x[1]),[{schema_version:1,operation_id:op,revision:1},{schema_version:1,operation_id:uuid(18),revision:2}]);
 assert.equal(c.state.items[0].state,'DISABLED');assert.ok(!JSON.stringify(c.state).includes(approval));
});
test('withdrawn, disabled, unregistered or restricted connectors never authorize a statement; removal stays possible',async()=>{
 for(const patch of [{approval_current:false},{state:'DISABLED'},{state:'DEGRADED'},{kind:'TELEMATICS'},{kind:'FISCAL_LOOKUP',state:'CONFIGURED'}]){
  const {c,calls}=fixture(()=>list({...connection,...patch})); await c.list();await c.preview(id,account,file,op);assert.equal(calls.length,1);
  if(!c.state.items[0].current||patch.kind==='FISCAL_LOOKUP'){await c.set(id,'activate',op);assert.equal(calls.length,1);}
 }
 for(const permissions of [[],[run],[review],[manage],[manage,run],[manage,review]]){
  const {c,calls}=fixture(()=>list(),permissions);await c.list();await c.preview(id,account,file,op);
  assert.equal(calls.length,permissions.includes(manage)?1:0);
 }
 const {c,calls}=fixture(()=>preview,[run,review]);
 await c.list();await c.configure(approval,1,'n',op);await c.preview(id,account,file,op);assert.equal(calls.length,1);
 const denied=fixture(()=>list({...connection,approval_current:false}));await denied.c.list();
 assert.ok(denied.c.permits(denied.c.state.items[0],'disable'));
});
test('private preview and explicit confirmation bind the exact file, source and outcomes. Unknown acknowledgements retain the same operation',async()=>{
 let attempt=0;
 const {c,calls}=fixture(p=>{
   if(p==='list')return list();
   if(p.endsWith('/preview'))return preview;
   if(!attempt++)throw new ApiError('unavailable');
   return {rows,replayed:true};
 });
 await c.list();await c.confirm();await c.preview(id,account,file,op);
 assert.equal(c.state.phase,'preview');assert.equal(c.state.rows.length,2);assert.equal(calls.length,2);
 for(const value of [preview.preview_token,csv,account,uuid(6)])assert.ok(!JSON.stringify(c.state).includes(value));
 await c.list();await c.set(id,'disable',uuid(99));assert.equal(calls.length,2);
 await c.confirm();assert.ok(c.retryable);await c.retry();await c.confirm();
 const request={schema_version:1,operation_id:op,source_account_id:account,csv};
 assert.deepEqual(calls.slice(1).map(v=>v.slice(0,2)),[[base+card+'preview',request],...Array(2).fill([base+card+'confirm',{...request,preview_token:preview.preview_token}])]);
 assert.equal(c.state.phase,'confirmed'); c.discard();assert.equal(c.state.rows.length,0);
});
test('hidden fields, mismatched responses, invalid UTF-8 and tampering never become actionable previews',async()=>{
 const bad=fixture(()=>list({...connection,credential_ref:uuid(39)}));await bad.c.list();assert.equal(bad.c.state.items.length,0);
 for(const response of [{...preview,preview_token:'https://invalid.invalid'},{...preview,rows:rows.slice(0,1)},
  {...preview,rows:[{...rows[0],paid_centavos:1},rows[1]]},{...preview,rows:[{...rows[0],status:'APPROVED'},rows[1]]}]){
  const {c,calls}=fixture(()=>response,[run,review]);await c.preview(id,account,file,op);await c.confirm();
  assert.equal(calls.length,1);assert.equal(c.state.rows.length,0);
 }
 const {c,calls}=fixture(()=>preview,[run,review]);
 for(const file of [new Blob([new Uint8Array([255,255])]),new Blob(['x'.repeat(65537)]),new Blob(['invalid data'])])await c.preview(id,account,file,op);
 assert.equal(calls.length,0);
});
test('scope cancellation fences file reads, previews and confirmations; refusals clear proof and metadata',async()=>{
 for(const stage of ['input','preview','confirm']){
  const wait=deferred();
  const {c,calls}=fixture(path=>stage==='preview'||path.endsWith('/confirm')?wait.promise:preview,[run,review]);
  const input=stage==='input'?{size:1,arrayBuffer:()=>wait.promise}:file;
  let pending=c.preview(id,account,input,op);
  if(stage==='confirm'){await pending;pending=c.confirm();}
  if(stage==='preview')await new Promise(resolve=>setImmediate(resolve));
  c.select(other);wait.resolve(stage==='input'?await file.arrayBuffer():stage==='preview'?preview:{rows,replayed:false});
  await pending;await c.confirm();assert.equal(c.state.rows.length,0);assert.equal(c.state.authority.organization.id,other.organization.id);
  assert.equal(calls.length,stage==='input'?0:stage==='preview'?1:2);
 }
 for(const kind of ['conflict','denied','invalid','fresh']){
  const {c,calls,lost}=fixture(path=>{if(path.endsWith('/confirm'))throw new ApiError(kind);return preview;},[run,review]);
  await c.preview(id,account,file,op);await c.confirm();await c.confirm();
  assert.equal(c.retryable,false);assert.equal(calls.length,2);assert.equal(c.state.rows.length,0);assert.equal(lost.length,kind==='fresh'?1:0);
 }
});
