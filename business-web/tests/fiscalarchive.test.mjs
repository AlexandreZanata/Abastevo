import assert from 'node:assert/strict';
import {createHash} from 'node:crypto';
import test from 'node:test';
import {compile,deferred,uuid} from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {FiscalArchive}=await load('fiscalarchive');
const {Reports,parameters}=await load('exports');
const {ApiError}=await load('api');
const read='fiscal.document.read',approve='fiscal.document.approve',take='fiscal.document.export';
const actor={accountId:uuid(1),organization:{id:uuid(2),name:'Empresa de teste',membershipId:uuid(3)},permissions:[read,approve],features:['fiscal']};
const base='/v1/orgs/'+actor.organization.id+'/fiscal/archive/',month='2026-12',xml='<nfeProc>Peça de teste</nfeProc>';
const sha=v=>createHash('sha256').update(v).digest('hex');
const stored=(n,patch={})=>({document_id:uuid(n),model:'55',series:1,number:n,starts_on:month+'-22',sha256:sha(xml),bytes:Buffer.byteLength(xml),
  hold_revision:0,retention_state:'NO_TERM',...patch});
const page=(items,patch={})=>({month,retention_months:0,items,more:false,next_cursor:'',...patch});
const opened=(n,patch={})=>({document_id:uuid(n),file_name:'55-001-'+String(n).padStart(9,'0')+'-'+uuid(n)+'.xml',sha256:sha(xml),xml,...patch});
function fixture(reply,who=actor){
  const calls=[],saved=[],lost=[];
  const c=new FiscalArchive({privatePost:async(path,body)=>{calls.push([path,body]);return reply(path,body,calls.length);}},()=>{},m=>lost.push(m),
    (file,name)=>saved.push({file,name}));
  c.select(who);
  return {c,calls,saved,lost};
}

test('B-BR-FIS-250 a closed Fiscal, a part of the company or another role asks the server for nothing',async()=>{
  for(const patch of [{features:undefined},{features:['agreements']},{permissions:['fiscal.ledger.manage',approve,take]},{permissions:[],scoped:[read]},{permissions:undefined}]){
    const {c,calls}=fixture(()=>page([]),{...actor,...patch});
    await c.list(month);
    assert.equal(c.state.authority,null);
    assert.deepEqual(calls,[]);
  }
  const {c,calls}=fixture(()=>page([stored(10)]),{...actor,permissions:[read]});
  for(const bad of ['','2026-13','1999-12','2026-1','2100-01'])await c.list(bad);
  assert.deepEqual(calls,[]);
  await c.list(month);
  assert.equal(c.canHold,false);
  await c.hold(c.state.items[0],'TAX_AUDIT',uuid(90));
  assert.deepEqual(calls,[[base+'list',{month}]]);
});

test('B-BR-FIS-252 and 253 each state must agree with the hold and with the term',async()=>{
  const term={retention_months:12},until='2027-12-22';
  for(const good of [page([]),page([stored(10),stored(11,{hold_revision:3,retention_state:'HELD'}),stored(12,{model:'NFSE',hold_revision:2})]),
    page([stored(10,{retention_state:'KEPT',retention_until:until}),stored(11,{retention_state:'TERM_ENDED',retention_until:until}),
      stored(12,{hold_revision:1,retention_state:'HELD',retention_until:until})],term)]){
    const {c}=fixture(()=>good);
    await c.list(month);
    assert.equal(c.state.items.length,good.items.length);
    assert.equal(c.state.month,month);
  }
  for(const [items,patch] of [[[stored(10,{retention_state:'KEPT'})]],[[stored(10,{hold_revision:1})]],[[stored(10,{retention_state:'HELD'})]],
    [[stored(10)],term],[[stored(10,{retention_state:'KEPT',retention_until:'2026-12-01'})],term],[[stored(10,{retention_until:until})]],
    [[stored(10,{starts_on:'2026-11-30'})]],[[stored(10,{sha256:'A'.repeat(64)})]],[[stored(10,{bytes:0})]],[[stored(10,{model:'57'})]],
    [[stored(10),stored(10,{number:11})]],[[stored(10,{org_id:uuid(2)})]],[[],{month:'2026-11'}],[[],{more:true,next_cursor:'x'}],[[],{next_cursor:'x'}],[[],{retention_months:-1}]]){
    const {c}=fixture(()=>page(items,patch));
    await c.list(month);
    assert.equal(c.state.month,'',JSON.stringify([items,patch]));
    assert.deepEqual(c.state.items,[]);
  }
});

test('B-BR-FIS-251 only the exact stored bytes become a file, and a bad answer keeps the list',async()=>{
  const {c,calls,saved}=fixture((path,_,n)=>path.endsWith('list')?page([stored(10),stored(11)]):n===2?opened(10):opened(11));
  await c.list(month);
  const [item]=c.state.items;
  await c.open({...item});
  assert.equal(calls.length,1,'an unlisted record');
  await c.open(item);
  assert.deepEqual(calls[1],[base+'open',{document_id:uuid(10)}]);
  assert.equal(saved[0].name,'55-001-000000010-'+uuid(10)+'.xml');
  assert.equal(await saved[0].file.text(),xml);
  for(const patch of [{xml:xml+' '},{sha256:sha('other')},{document_id:uuid(11)},{file_name:'../'+uuid(10)+'.xml'},{url:'https://invalid.invalid/'}]){
    const {c,saved}=fixture(path=>path.endsWith('list')?page([stored(10)]):opened(10,patch));
    await c.list(month);
    await c.open(c.state.items[0]);
    assert.deepEqual(saved,[],JSON.stringify(patch));
    assert.equal(c.state.items.length,1);
    assert.match(c.state.message,/não confere/);
    assert.equal(c.retryable,false);
  }
  const wait=deferred(),late=fixture(path=>path.endsWith('list')?page([stored(10)]):wait.promise);
  await late.c.list(month);
  const pending=late.c.open(late.c.state.items[0]);
  late.c.select({...actor,organization:{...actor.organization,id:uuid(77)}});
  wait.resolve(opened(10));
  await pending;
  assert.deepEqual(late.saved,[],'a file of the previous company');
});

test('B-BR-FIS-253 a hold names the revision on the screen, repeats the same operation and reads the month again',async()=>{
  let held=false,lost=true;
  const {c,calls}=fixture((path,body)=>{
    if(path.endsWith('list'))return page([stored(10,held?{hold_revision:1,retention_state:'HELD'}:{})]);
    if(lost){lost=false;throw new ApiError('unavailable');}
    held=true;
    return {operation_id:body.operation_id,replayed:false};
  });
  await c.list(month);
  await c.hold(c.state.items[0],'other',uuid(90));
  await c.hold(c.state.items[0],'TAX_AUDIT','no');
  assert.equal(calls.length,1);
  await c.hold(c.state.items[0],'TAX_AUDIT',uuid(90));
  assert.equal(c.retryable,true);
  assert.equal(c.state.items.length,1);
  await c.retry();
  assert.deepEqual(calls[1],calls[2]);
  assert.deepEqual(calls[2],[base+'hold',{schema_version:1,operation_id:uuid(90),document_id:uuid(10),action:'PLACE',reason:'TAX_AUDIT',expected_hold_revision:0}]);
  assert.equal(c.state.items[0].held,true);
  await c.hold(c.state.items[0],'LITIGATION',uuid(91));
  assert.equal(calls.at(-2)[1].action,'RELEASE');
  assert.equal(calls.at(-2)[1].expected_hold_revision,1);
  const stale=fixture(path=>{if(path.endsWith('list'))return page([stored(10)]);throw new ApiError('conflict');});
  await stale.c.list(month);
  await stale.c.hold(stale.c.state.items[0],'TAX_AUDIT',uuid(92));
  assert.deepEqual(stale.c.state.items,[]);
  assert.match(stale.c.state.message,/mudou/);
});

test('B-BR-FIS-251 pages join without a repeated document or a stuck cursor',async()=>{
  const first=Array.from({length:50},(_,i)=>stored(100+i));
  for(const [last,ok] of [[page([stored(200)]),true],[page([stored(100)]),false],[page(first.map((_,i)=>stored(300+i)),{more:true,next_cursor:'next'}),false]]){
    const {c,calls}=fixture((_,body)=>body.cursor?last:page(first,{more:true,next_cursor:'next'}));
    await c.list(month);
    await c.next();
    assert.deepEqual(calls[1],[base+'list',{month,cursor:'next'}]);
    assert.equal(c.state.items.length,ok?51:50);
  }
});

test('B-BR-FIS-254 the package of a month needs both document rights and one real month',async()=>{
  const kind='fiscal.archive_month.zip';
  assert.deepEqual(parameters(kind,{month}),{month});
  assert.deepEqual(parameters(kind,{month,day:month+'-22'}),{month,day:month+'-22'});
  for(const fields of [{},{month:'2026-13'},{month,day:'2026-11-22'},{month,day:month+'-32'},{month,state:'READY'}])
    assert.throws(()=>parameters(kind,fields),{kind:'invalid'});
  for(const [permissions,offered] of [[['rpt.export.run',read,take],true],[['rpt.export.run',read],false],[['rpt.export.run',take],false],[[read,take],false]]){
    const r=new Reports({authenticated:true},()=>{},()=>{},()=>{});
    r.select({...actor,permissions});
    assert.equal(r.allowed(kind),offered,permissions.join());
  }
});
