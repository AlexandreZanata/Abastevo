import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid, deferred } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const { Fiscal }=await load('fiscal');
const { ApiError }=await load('api');
const { parseCash, parseHistory, cashCommand }=await load('fiscalcash');
const ledger='fiscal.ledger.manage', finance='fin.payment.record', id=uuid(3), tx=uuid(4), op=uuid(5);
const month='2026-12', at='2026-12-28T18:00:00Z', reference='TEST-123';
const actor=(...permissions)=>({accountId:uuid(1),organization:{id:uuid(2),name:'Empresa',membershipId:uuid(9)},permissions});
const item={entry_id:id,kind:'SERVICE',sku:'',recorded_at:at,face_centavos:10000,due_centavos:10000,paid_centavos:2500,
  balance_centavos:7500,direction:'IN',state:'PARTIAL',revision:2,unmatched:1};
const page={month,items:[item],more:false,next_cursor:'',receivable_centavos:'7500',payable_centavos:'0',
  inflow_centavos:'900719925474099312345',outflow_centavos:'900719925474099312346',net_centavos:'-1',unmatched:1};
const event={operation_id:tx,original_id:'',kind:'SETTLE',amount_centavos:2500,direction:'IN',method:'PIX',recorded_at:at,matched:false,reversed:false};
const history={item,events:[event],more:false,next_cursor:''};
const terms={today:'2026-12-28',item,schedule_revision:0,installments:[]};
const settle={kind:'SETTLE',amount:'75,00',method:'PIX',reference};
const match={kind:'MATCH',amount:'25',direction:'IN',original:tx,reference};
const reverse={kind:'REVERSE',original:tx};
const overview={items:[],entries:[],drafts:[],billing:{state:'DISABLED',plan:'',can_write:true,sales:false,portal_url:''},more:false,next_cursor:''};

function fixture(answer=()=>({operation_id:op,replayed:false}),owner=actor(ledger,finance),view=overview){
  const calls=[];
  const c=new Fiscal({async privatePost(path,body,signal){
    calls.push({path,body,signal});
    if(path.endsWith('/overview/read'))return view;
    if(path.endsWith('/cash/read'))return page;
    if(path.endsWith('/cash/history'))return history;
    if(path.endsWith('/cash/terms'))return terms;
    return answer(body);
  }},()=>{},()=>{},()=>{});
  c.select(owner);
  return {c,calls};
}
async function ready(c){
  await c.load();await c.cashRead(month);await c.cashOpen(id);
}

test('cash positions validate origin direction, amounts, exact flows, month, cursor and state',()=>{
  const parsed=parseCash(page,month);
  assert.equal(parsed.net,-1n);
  assert.equal(parsed.inflow,900719925474099312345n);
  for(const patch of [{month:'2026-11'},{net_centavos:'1'},{payable_centavos:'-1'},{receivable_centavos:'07'},
    {unmatched:-1},{outflow_centavos:0},{more:true},{next_cursor:'x'},{more:true,next_cursor:'x'.repeat(2049)},
    {items:[item,item]},{items:Array.from({length:51},(_,i)=>({...item,entry_id:uuid(i+4)}))}])
    assert.throws(()=>parseCash({...page,...patch},month),{kind:'unavailable'});
  for(const patch of [{kind:'COUNT'},{kind:'PURCHASE'},{sku:'X'},{recorded_at:'yesterday'},{direction:'OUT'},
    {face_centavos:0},{paid_centavos:10001},{balance_centavos:0},{state:'SETTLED'},{due_centavos:7000},
    {unmatched:1.2},{revision:0},{revision:Number.MAX_SAFE_INTEGER+1},{entry_id:'bad'}])
    assert.throws(()=>parseCash({...page,items:[{...item,...patch}]},month),{kind:'unavailable'});
});

test('history rejects crossed sources, malformed events and returned references',()=>{
  assert.throws(()=>parseHistory(history,uuid(10)),{kind:'unavailable'});
  for(const patch of [{amount_centavos:0},{amount_centavos:1.5},{operation_id:'bad'},{direction:'OUT'},{method:'BANK'},
    {recorded_at:'-'},{original_id:tx},{kind:'MATCH'},{reversed:true,matched:true},{reference},{reference_digest:'bad'}])
    assert.throws(()=>parseHistory({...history,events:[{...event,...patch}]},id),{kind:'unavailable'});
  assert.throws(()=>parseHistory({...history,events:[event,event]},id),{kind:'unavailable'});
});

test('cash commands use only current revision, exact centavos and the selected active event',()=>{
  const h=parseHistory(history,id);
  const common={entry_id:id,revision:2};
  assert.deepEqual(cashCommand(settle,h),{...common,kind:'SETTLE',method:'PIX',amount_centavos:7500,reference});
  assert.deepEqual(cashCommand(match,h),{...common,kind:'MATCH',original_id:tx,amount_centavos:2500,reference,direction:'IN'});
  assert.deepEqual(cashCommand(reverse,h),{...common,kind:'REVERSE',original_id:tx});
  for(const patch of [{kind:'REFUND'},{amount:'75,01'},{method:'BANK'},{amount:'0'},{amount:'1.001'},{reference:'lowercase'},
      {reference:'SHORT'},{reference:'A'.repeat(65)},{reference:'TEST@EMAIL'},{reference:'TEST-123 '},{reference:'_FIRST'}])
    assert.throws(()=>cashCommand({...settle,...patch},h),{kind:'invalid'});
  for(const patch of [{direction:'OUT'},{amount:'25,01'},{original:uuid(11)},{reference:''}])
    assert.throws(()=>cashCommand({...match,...patch},h),{kind:'invalid'});
  for(const flags of [{reversed:true},{matched:true}])
    assert.throws(()=>cashCommand(match,{...h,events:[{...h.events[0],...flags}]}),{kind:'invalid'});
  assert.throws(()=>cashCommand(reverse,{...h,events:[{...h.events[0],reversed:true}]}),{kind:'invalid'});
});

test('payables flip to receivables after correction, allowing only the observed refund up to the excess',()=>{
  const corrected={...item,kind:'PURCHASE',sku:'X',direction:'IN',due_centavos:0,balance_centavos:2500,state:'OVERPAID',revision:3};
  const h=parseHistory({...history,item:corrected,events:[{...event,direction:'OUT'}]},id);
  assert.throws(()=>cashCommand({...settle,amount:'1'},h),{kind:'invalid'});
  assert.throws(()=>cashCommand({...settle,kind:'REFUND',amount:'25,01'},h),{kind:'invalid'});
  assert.deepEqual(cashCommand({...settle,kind:'REFUND',amount:'25'},h),
    {entry_id:id,revision:3,kind:'REFUND',amount_centavos:2500,method:'PIX',reference});
});

test('both organization-wide permissions and server write capability are checked separately',async()=>{
  for(const who of [actor(ledger),actor(finance),{...actor(ledger),scoped:[finance]}]){
    const {c,calls}=fixture(undefined,who);
    await ready(c);await c.cashRecord(settle,op,()=>true);
    assert.ok(calls.every(x=>x.path.endsWith('/overview/read')));
  }
  const {c,calls}=fixture(undefined,undefined,{...overview,billing:{...overview.billing,can_write:false}});
  await ready(c);await c.cashRecord(settle,op,()=>true);
  assert.equal(calls.length,4);assert.equal(c.state.history.item.revision,2);
});

test('explicit consent, uncertain delivery and review after conflict never regenerate a command',async()=>{
  let attempt=0;
  const {c,calls}=fixture(()=>{if(!attempt++)throw new ApiError('unavailable');throw new ApiError('conflict','CONFLICT');});
  await ready(c);
  await c.cashRecord(settle,op,()=>false);
  assert.equal(calls.length,4);
  const copy={...settle};
  await c.cashRecord(copy,op,()=>true);
  assert.equal(c.retryable,true);copy.amount='5';copy.reference='CHANGED';
  await c.cashRecord(copy,uuid(16),()=>true);await c.retry();await c.retry();
  assert.equal(calls.length,6);
  assert.deepEqual(calls[4].body,{schema_version:1,operation_id:op,entry_id:id,revision:2,kind:'SETTLE',method:'PIX',amount_centavos:7500,reference});
  assert.deepEqual(calls[5].body,calls[4].body);assert.equal(c.retryable,false);
  assert.equal(c.state.history,null);assert.equal(c.state.cash,null);assert.match(c.state.message,/Atualize/);
  assert.ok(calls.every(x=>!x.path.includes(reference)));
});

test('receipt refreshes month and detail, while a lost refresh cannot issue a second payment',async()=>{
  const {c,calls}=fixture();
  await ready(c);await c.cashRecord(match,op,()=>true);
  assert.deepEqual(calls.slice(4).map(x=>x.path.split('/').at(-1)),['record','read','history','terms']);
  assert.deepEqual(calls[5].body,{month});assert.deepEqual(calls[6].body,{entry_id:id});
  const before=c.api.privatePost;
  c.api.privatePost=async (...args)=>{if(args[0].endsWith('cash/read'))throw new ApiError('unavailable');return before(...args);};
  await c.cashRecord(reverse,op,()=>true);await c.retry();
  assert.equal(c.retryable,false);assert.equal(calls.length,9);
});

test('month input, stale details, late replies and company changes cannot cross a reconciliation',async()=>{
  const {c,calls}=fixture();
  await c.load();
  for(const bad of ['1999-12','2100-01','2026-13','2026-1'])await c.cashRead(bad);
  assert.equal(calls.length,1);
  await c.cashRead(month);await c.cashOpen(uuid(33));
  assert.equal(calls.length,2);
  c.api.privatePost=async()=>({...history,item:{...item,revision:3}});
  await c.cashOpen(id);assert.equal(c.state.history,null);assert.match(c.state.message,/Atualize/);
  const wait=deferred(), f=fixture(()=>wait.promise);
  await ready(f.c);
  const pending=f.c.cashRecord(settle,op,()=>true);
  f.c.select(actor(ledger));wait.resolve({operation_id:op,replayed:false});await pending;
  assert.equal(f.calls.length,5);assert.equal(f.calls.at(-1).signal.aborted,true);
  assert.equal(f.c.state.cash,null);assert.equal(f.c.state.history,null);assert.equal(f.c.retryable,false);
});

test('opaque month and event cursors stay in request bodies and never mix snapshots',async()=>{
  const {c}=fixture();
  await c.load();
  const log=[];
  c.api.privatePost=async(path,body)=>{
    log.push({path,body});
    if(path.endsWith('/cash/read'))return body.cursor ? page : {...page,next_cursor:'position-token',more:true};
    if(path.endsWith('/cash/terms'))return terms;
    return body.cursor ? {...history,events:[]} : {...history,next_cursor:'older-token',more:true};
  };
  await c.cashRead(month);await c.cashRead(month,true);await c.cashOpen(id);await c.cashOpen(id,true);
  assert.deepEqual(log.map(v=>v.body),[{month},{month,cursor:'position-token'},{entry_id:id},{entry_id:id},{entry_id:id,cursor:'older-token'},{entry_id:id}]);
  assert.ok(log.every(v=>!v.path.includes('token')));
  assert.equal(c.state.cash.cursors.length,1);
  assert.equal(c.state.history.cursors.length,1);
  c.cashClose();
  assert.equal(c.state.history,null);
  await c.cashRead(month);
  c.api.privatePost=async()=>({...page,inflow_centavos:'1',outflow_centavos:'2'});
  await c.cashRead(month,true);
  assert.equal(c.state.cash,null);
  assert.throws(()=>parseCash({...page,next_cursor:'repeated',more:true},month,['repeated']),{kind:'unavailable'});
  assert.throws(()=>parseHistory({...history,next_cursor:'again',more:true},id,['again']),{kind:'unavailable'});
});

test('organization change while requesting confirmation cannot send a payment to the next company',async()=>{
  const {c,calls}=fixture();await ready(c);
  await c.cashRecord(settle,op,()=>{c.select(actor(ledger,finance));return true;});
  assert.equal(calls.length,4);
  assert.equal(c.state.history,null);
});

test('closed period discards the form and never retries a command',async()=>{
  const {c,calls}=fixture(()=>{throw new ApiError('conflict','PERIOD_LOCKED');});
  await ready(c);
  await c.cashRecord(settle,op,()=>true);await c.retry();
  assert.equal(calls.length,5);
  assert.equal(c.retryable,false);
  assert.equal(c.state.history,null);
  assert.match(c.state.message,/período financeiro está fechado/);
});

test('403 on a delegated payment hint drops all cash, leaves ledger refresh and requires company reselection',async()=>{
  for(const path of ['read','history','terms','record']){
    const {c,calls}=fixture();
    const send=c.api.privatePost;
    c.api.privatePost=async (url,...args)=>{
      if(url.endsWith('/cash/'+path))throw new ApiError('denied','FORBIDDEN');
      return send(url,...args);
    };
    await ready(c);await c.cashRecord(settle,op,()=>true);
    assert.match(c.state.message,/caixa.*delegação/i);
    assert.equal(c.retryable,false);
    assert.equal(c.state.cash,null);
    assert.equal(c.state.history,null);
    await c.load();
    assert.equal(c.writable,true);
    assert.equal(c.cashAccess,false);
    const n=calls.length;
    await c.cashRead(month);
    assert.equal(calls.length,n);
    c.select(actor(ledger,finance));
    await c.load();assert.equal(c.cashAccess,true);
  }
});

const {statementCandidates}=await load('fiscalcash');
const header='referencia;sentido;valor_centavos';
const sample='TEST-123;ENTRADA;2500';
const csv=(body)=>new TextEncoder().encode(body);
const source=parseHistory(history,id).events[0];

test('local statement preview filters by exact cents and direction and preserves distinct candidate lines',()=>{
  const bytes=csv(['\ufeff'+header,'TEST-222;SAIDA;2500',sample,'MATCH2;ENTRADA;2499','TEST-777;ENTRADA;2500',''].join('\r\n'));
  assert.deepEqual(statementCandidates(bytes,source),[{line:3,reference:'TEST-123'},{line:5,reference:'TEST-777'}]);
  assert.deepEqual(statementCandidates(bytes,{...source,direction:'OUT'}),[{line:2,reference:'TEST-222'}]);
  assert.deepEqual(statementCandidates(bytes,{...source,amount:1}),[]);
  const max=csv(header+'\n'+Array.from({length:500},(_,i)=>'TEST-'+(i+1000)+';ENTRADA;2500').join('\n'));
  assert.equal(statementCandidates(max,source).length,500);
});

test('refuse the full synthetic statement on malformed, ambiguous, repeated or excessive data',()=>{
  for(const bytes of [csv(header),csv(header+';conta\n'+sample),new Uint8Array([255]),new Uint8Array(65537),
    csv(header+'\n'+Array.from({length:501},(_,i)=>'TEST-'+(i+1000)+';ENTRADA;2500').join('\n')),
    ...[sample,'TEST-123;SAIDA;1200','OTHER3;ENTRADA;0','OTHER3;SAIDA;02500','OTHER3;SAIDA;2500;PRIVATE',
      'OTHER3;IN;2500','OTHER3;ENTRADA;2500.00','OTHER3;ENTRADA;1000000000001','OTHER3;SAIDA;1e3',
      'OTHER3;SAIDA;+2500','OTHER3;SAIDA;2500\r','OTHER3;SAIDA;2500\u0000',' OTHER3;SAIDA;2500',
      'abc123;SAIDA;20','=FORMULA;SAIDA;2500','"OTHER3";SAIDA;2500','x;SAIDA;2500','\n'].map(row=>csv([header,sample,row].join('\n')))]){
    assert.throws(()=>statementCandidates(bytes,source),e=>!String(e).includes('TEST-123')&&!String(e).includes('PRIVATE'));
  }
});
