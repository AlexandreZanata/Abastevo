import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { compile, uuid, deferred } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const { Fiscal }=await load('fiscal');
const { ApiError }=await load('api');
const { DOCUMENTS, LIMITS, parseClients, publicFingerprint, grantInput, endingSoon, SCOPE_LABELS }=await load('fiscalclients');
const owner='subs.plan.manage', fiscal='fiscal.ledger.manage';
const actor=(...permissions)=>({accountId:uuid(1),organization:{id:uuid(2),name:'Empresa',membershipId:uuid(9)},permissions});
const path='/v1/orgs/'+uuid(2)+'/fiscal/clients/';
const id=uuid(10),operation=uuid(11);
// RFC 8032 public verification key for Ed25519 test 1.
const bytes=Buffer.from('d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a','hex');
const key='ed25519:'+bytes.toString('base64url');
const digest=createHash('sha256').update(bytes).digest('hex');
const grant={key,days:'15',scopes:['ledger.read','cash.write']};
const client={client_id:id,scopes:['ledger.read'],fingerprint:'b'.repeat(64),created_at:'2026-12-22T12:30:00Z',expires_at:'2027-01-31T12:30:00Z'};
const empty={since:0,replays:0,refusals:0,quota_exceeded:0,rate_limited:0};
const activity={since:1797811210,replays:4,refusals:8,quota_exceeded:0,rate_limited:3};
const legacy={enabled:true,plan:'STARTER',term_start:1797811200,term_end:1800489600,limit:25000,used:20000,clients:[client]};
const list={...legacy,activity};
const disabled={enabled:false,plan:'',term_start:0,term_end:0,limit:0,used:0,clients:[client],activity:empty};

function fixture(data=list,answer=body=>({operation_id:body.operation_id,replayed:false}),who=actor(owner,fiscal)){
  const calls=[],lost=[];
  const c=new Fiscal({async privatePost(url,body,signal){
    calls.push({url,body:structuredClone(body),signal});
    if(url===path+'list')return typeof data==='function'?data():data;
    return answer(body,url);
  }},()=>{},msg=>lost.push(msg),()=>{});
  c.select(who);
  return {c,calls,lost};
}

test('only canonical unpadded Ed25519 public bytes, explicit scopes and expiry are admitted',async()=>{
  assert.equal(await publicFingerprint(key),digest);
  assert.deepEqual(grantInput(grant),{public_key:key,days:15,scopes:grant.scopes});
  for(const wrong of ['',key+'=',key+' ',key.slice(0,-1),key.replace('ed25519','other'),key.slice(0,-1)+'p',
    key+key.slice(8),key.replace('ed25519:',''),key.replace('ed25519:','ed25519:/'),
    ...[0,1].map(first=>'ed25519:'+Buffer.alloc(32).fill(first,0,1).toString('base64url'))]){
    assert.throws(()=>grantInput({...grant,key:wrong}),{kind:'invalid'});
  }
  for(const patch of [{days:'0'},{days:'91'},{days:'10.0'},{days:' 5'},{days:'1e1'},{scopes:[]},
    {scopes:['cash.read','cash.read']},{scopes:['ledger.admin']},{scopes:['__proto__']}])
    assert.throws(()=>grantInput({...grant,...patch}),{kind:'invalid'});
  assert.equal(grantInput({...grant,days:'1'}).days,1);
  assert.equal(grantInput({...grant,days:'90'}).days,90);
});

test('owner list verifies shared quotas, periods, 80 percent threshold, safe counts and metadata only',()=>{
  for(const [plan,limit] of [['STARTER',25000],['BUSINESS',150000],['SCALE',1000000]]){
    const page=(used)=>parseClients({...list,plan,limit,used},true);
    assert.equal(page(limit*4/5-1).warning,false);
    assert.equal(page(limit*4/5).warning,true);
    assert.equal(page(limit).remaining,0);
    assert.equal(page(limit).exhausted,true);
  }
  assert.equal(parseClients(disabled,true).clients.length,1);
  assert.equal(parseClients(disabled,true).warning,false);
  for(const patch of [{plan:'TEST'},{enabled:1},{used:0.1},{used:-1},{used:25001},{limit:25001},{term_start:0},
    {term_end:1},{term_end:2**54},{clients:[client,client]},{clients:[{...client,client_id:'bad'}]},
    {clients:[{...client,fingerprint:'A'.repeat(64)}]},{clients:[{...client,scopes:[]}]},
    {clients:[{...client,scopes:['ledger.read','ledger.read']}]},{clients:[{...client,scopes:['admin']}]},
    {clients:[{...client,expires_at:client.created_at}]},{clients:[{...client,expires_at:'2029-12-22T12:00:00Z'}]},
    {clients:[{...client,public_key:key}]},{clients:[{...client,extra:'hidden'}]},{clients:Array(21).fill(client)}])
    assert.throws(()=>parseClients({...list,...patch},true),{kind:'unavailable'});
  for(const patch of [{plan:'SCALE'},{term_start:1},{used:1},{limit:1},{term_end:1}])
    assert.throws(()=>parseClients({...disabled,...patch},true),{kind:'unavailable'});
});

test('B-BR-FIS-237: keys that end within 14 days are named earliest first, by client ID only',()=>{
  const now=Date.parse('2027-01-10T12:00:00Z'),at=(n,expires_at)=>({...client,client_id:uuid(n),fingerprint:String(n).padStart(64,'0'),created_at:'2026-12-22T12:30:00Z',expires_at});
  const {clients}=parseClients({...list,clients:[at(1,'2027-01-24T12:00:01Z'),at(2,'2027-01-24T12:00:00Z'),at(3,'2027-01-11T12:00:00Z'),at(4,'2027-03-01T12:00:00Z')]},true);
  const soon=endingSoon(clients,now);
  assert.deepEqual(soon,[{id:uuid(3).slice(0,8),expires:'2027-01-11T12:00:00Z'},{id:uuid(2).slice(0,8),expires:'2027-01-24T12:00:00Z'}]);
  assert.deepEqual(endingSoon([],now),[]);
  // A slow device still names a key that the server has just listed.
  assert.equal(endingSoon(clients,Date.parse('2027-01-12T12:00:00Z'))[0].expires,'2027-01-11T12:00:00Z');
});

test('BUC-FIS-ACTIVITY requires the requested shape and never infers earlier observations from paid usage',()=>{
  assert.equal(parseClients(legacy).activity,null);
  assert.equal(parseClients(legacy,false).activity,null);
  for(const data of [legacy,{...list,activity:null},{...list,other:1},{...legacy,unknown:activity},
    {...list,activity:{...activity,client_id:id}},{...list,activity:{...activity,quota_exceeded:undefined}},
    {...disabled,activity},{...list,activity:[activity]}])
    assert.throws(()=>parseClients(data,true),{kind:'unavailable'});
  assert.throws(()=>parseClients(list,false),{kind:'unavailable'});
  assert.deepEqual(parseClients({...list,activity:empty},true).activity,empty);
  assert.deepEqual(parseClients(list,true).activity,activity);
  for(const since of [list.term_start,list.term_end-1]){
    const counts={since,replays:Number.MAX_SAFE_INTEGER,refusals:Number.MAX_SAFE_INTEGER,
      quota_exceeded:Number.MAX_SAFE_INTEGER-1,rate_limited:1};
    assert.deepEqual(parseClients({...list,used:list.limit,activity:counts},true).activity,counts);
  }
  for(const patch of [{since:0},{since:list.term_start-1},{since:list.term_end},{refusals:1},
    {quota_exceeded:6},{refusals:Number.MAX_SAFE_INTEGER,quota_exceeded:Number.MAX_SAFE_INTEGER-1,rate_limited:2},
    ...Object.keys(activity).flatMap(k=>[-1,0.001,null,undefined,'2',2**53].map(v=>({[k]:v})))])
    assert.throws(()=>parseClients({...list,activity:{...activity,...patch}},true),{kind:'unavailable'});
});

test('all owner refreshes request activity and discard an old observation on malformed or inaccessible replies',async()=>{
  for(const mode of ['refresh','grant','revoke','denied','fresh']){
    let first=true;
    const {c,calls}=fixture(()=>{
      if(first){first=false;return list;}
      if(mode==='denied'||mode==='fresh')throw new ApiError(mode);
      return legacy;
    });
    await c.listClients();
    assert.deepEqual(c.state.clients.activity,activity);
    if(mode==='grant')await c.grantClient(grant,operation,()=>true);
    else if(mode==='revoke')await c.revokeClient(id,operation,()=>true);
    else await c.listClients();
    assert.deepEqual(calls.filter(r=>r.url===path+'list').map(r=>r.body),[{include_activity:true},{include_activity:true}]);
    assert.equal(c.state.clients,null);
    assert.equal(c.retryable,false);
  }
});

test('a billing hold, loss of the owner role or a late list response clears private term activity',async()=>{
  const {c}=fixture();
  await c.listClients();
  assert.deepEqual(c.state.clients.activity,activity);
  c.api.privatePost=async()=>({items:[],entries:[],drafts:[],more:false,next_cursor:'',
    billing:{state:'REVIEW',plan:'',can_write:false,sales:false,portal_url:''}});
  await c.load();
  assert.ok(c.state.view);
  assert.equal(c.state.clients,null);
  const pending=deferred();
  const f=fixture(()=>pending.promise);
  const load=f.c.listClients();
  f.c.select(actor(fiscal));
  pending.resolve(list);await load;
  assert.equal(f.c.state.clients,null);
  assert.equal(f.c.clientAccess,false);
});

test('only organization owners load or administer clients, fresh proof failure resets all data',async()=>{
  for(const who of [actor(fiscal),actor(owner),{...actor(fiscal),scoped:[owner]}]){
    const {c,calls}=fixture(list,undefined,who);
    await c.listClients();await c.grantClient(grant,operation,()=>true);await c.revokeClient(id,operation,()=>true);
    assert.equal(calls.length,0);
  }
  const {c,lost}=fixture(()=>{throw new ApiError('fresh');});
  await c.listClients();assert.equal(c.state.authority,null);assert.equal(c.state.clients,null);assert.equal(lost.length,1);
});

test('disabled billing preserves confirmed revocation but never grants or revokes arbitrary clients',async()=>{
  const {c,calls}=fixture(disabled);
  await c.listClients();
  await c.grantClient(grant,operation,()=>true);
  await c.revokeClient(uuid(35),operation,()=>true);
  await c.revokeClient(id,operation,()=>false);
  assert.equal(calls.length,1);
  await c.revokeClient(id,operation,()=>true);
  assert.deepEqual(calls.map(x=>x.url),[path+'list',path+'revoke',path+'list']);
  assert.deepEqual(calls[1].body,{operation_id:operation,schema_version:1,client_id:id});
});

test('rotation adds a distinct confirmed client, shows the public digest and never revokes automatically',async()=>{
  let current=list;
  const {c,calls}=fixture(()=>current,body=>{
    current={...list,clients:[client,{...client,client_id:operation,fingerprint:digest,scopes:grant.scopes}]};
    return {operation_id:body.operation_id,replayed:false};
  });
  await c.listClients();
  await c.grantClient(grant,operation,()=>false);
  assert.equal(calls.length,1);
  await c.grantClient(grant,operation,proof=>{assert.deepEqual(proof,{fingerprint:digest,days:15,scopes:grant.scopes});return true;});
  assert.deepEqual(calls.map(x=>x.url),[path+'list',path+'grant',path+'list']);
  assert.deepEqual(calls[1].body,{schema_version:1,operation_id:operation,public_key:key,days:15,scopes:grant.scopes});
  assert.equal(c.state.clients.clients.length,2);
  assert.ok(!JSON.stringify(c.state).includes(key));
  await c.grantClient(grant,uuid(12),()=>true);
  assert.equal(calls.length,3);
});

test('limit of 20 live clients suppresses grants but allows reviewing the list',async()=>{
  const clients=Array.from({length:20},(_,i)=>({...client,client_id:uuid(13+i),fingerprint:i.toString(16).padStart(64,'0')}));
  const {c,calls}=fixture({...list,clients});
  await c.listClients();
  await c.grantClient(grant,operation,()=>true);
  assert.equal(calls.length,1);
});

test('lost grant acknowledgement freezes payload, post-receipt list failure never retries the grant',async()=>{
  let writes=0;
  const {c,calls}=fixture(()=>{if(writes===2)throw new ApiError('unavailable');return list;},body=>{
    if(!writes++)throw new ApiError('unavailable');return {operation_id:body.operation_id,replayed:true};
  });
  await c.listClients();
  const input={...grant,scopes:[...grant.scopes]};
  await c.grantClient(input,operation,()=>true);
  input.scopes.push('ledger.write');input.days='30';
  assert.equal(c.retryable,true);await c.revokeClient(id,uuid(17),()=>true);
  await c.retry();await c.retry();
  assert.deepEqual(calls.map(x=>x.url),[path+'list',path+'grant',path+'grant',path+'list']);
  assert.deepEqual(calls[1].body,calls[2].body);
  assert.deepEqual(calls[2].body.scopes,grant.scopes);
  assert.equal(c.retryable,false);assert.equal(c.state.clients,null);
});

test('late digest, consent, response and retry cannot cross a company change',async()=>{
  const f=fixture();
  await f.c.listClients();
  const pending=f.c.grantClient(grant,operation,()=>true);
  f.c.select(actor(fiscal));
  await pending;
  assert.equal(f.calls.length,1);assert.equal(f.c.state.clients,null);
  const changed=fixture();
  await changed.c.listClients();
  await changed.c.revokeClient(id,operation,()=>{changed.c.select(actor(owner,fiscal));return true;});
  assert.equal(changed.calls.length,1);
  const wait=deferred(), {c,calls}=fixture(list,()=>wait.promise);
  await c.listClients();
  const late=c.revokeClient(id,operation,()=>true);
  c.select(actor(fiscal));wait.resolve({operation_id:operation,replayed:false});
  await late;await c.retry();
  assert.equal(calls.length,2);assert.equal(calls[1].signal.aborted,true);assert.equal(c.state.clients,null);
});

test('a conflicting client grant requires checking the list before authorizing another key',async()=>{
  const {c,calls}=fixture(list,()=>{throw new ApiError('conflict','CONFLICT');});
  await c.listClients();
  await c.grantClient(grant,operation,()=>true);
  assert.match(c.state.message,/lista de clientes/);
  assert.equal(c.state.clients,null);
  await c.retry();
  await c.grantClient(grant,uuid(101),()=>true);
  assert.equal(calls.length,2);
});

test('six independent scopes never widen legacy cash permissions or imply a read',async()=>{
  const all=['ledger.read','ledger.write','cash.read','cash.write','schedule.read','schedule.write'];
  assert.deepEqual(Object.keys(SCOPE_LABELS),all);
  assert.match(SCOPE_LABELS['schedule.read'],/agenda.*parcelas.*saldos/);
  assert.match(SCOPE_LABELS['schedule.write'],/Criar, substituir e remover/);
  for(const scopes of [...all.map(value=>[value]),all,['cash.read','cash.write']]){
    const grantList={...list,clients:[{...client,scopes}]};
    assert.deepEqual(parseClients(grantList,true).clients[0].scopes,scopes);
    const {c,calls}=fixture(grantList);
    await c.listClients();
    await c.grantClient({...grant,scopes},operation,proof=>{assert.deepEqual(proof.scopes,scopes);return true;});
    assert.deepEqual(calls[1].body.scopes,scopes);
  }
  for(const scopes of [['schedule'],['schedule.manage'],['schedule.read','schedule.read'],[...all,'schedule.write']]){
    assert.throws(()=>grantInput({...grant,scopes}),{kind:'invalid'});
    assert.throws(()=>parseClients({...list,clients:[{...client,scopes}]},true),{kind:'unavailable'});
  }
});

// B-BR-FIS-245. The server, the panel, the price model and the public page
// name the same allowances.
test('every place names the same plan allowances',()=>{
  const read=path=>readFileSync(new URL('../../'+path,import.meta.url),'utf8');
  const code=read('backend/internal/modules/fiscalissuance/domain/client/client.go');
  const enforced=name=>{
    const body=code.match(new RegExp('^func '+name+'\\(plan string\\) int64 \\{\\n([^]*?)\\n\\}','m'))[1];
    return Object.fromEntries([...body.matchAll(/case "([A-Z]+)":\s+return (\d+)/g)].map(([,plan,limit])=>[plan,Number(limit)]));
  };
  assert.deepEqual(enforced('Limit'),LIMITS);
  assert.deepEqual(enforced('DocumentLimit'),DOCUMENTS);
  const model=[...read('scripts/fiscal_pricing/model.py').matchAll(/Plan\("(\w+)", \d+, (\d+), (\d+),/g)];
  assert.deepEqual(Object.fromEntries(model.map(([,plan,documents,calls])=>[plan.toUpperCase(),[Number(documents),Number(calls)]])),
    Object.fromEntries(Object.keys(LIMITS).map(plan=>[plan,[DOCUMENTS[plan],LIMITS[plan]]])));
  const offers=[...read('landing/static/fiscal/index.html').matchAll(/<h3>(Starter|Business|Scale)<\/h3>[^]*?<\/article>/g)];
  assert.equal(offers.length,3);
  for(const [card,plan] of offers)
    assert.match(card,new RegExp('\\b'+DOCUMENTS[plan.toUpperCase()].toLocaleString('pt-BR')+' documentos\\b'));
});
