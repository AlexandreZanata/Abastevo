import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, deferred, uuid } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const { Fiscal }=await load('fiscal');
const { ApiError }=await load('api');
const { movementFilters,parseMovements }=await load('fiscalcash');
const month='2027-01', id=uuid(1), tx=uuid(2), operation=uuid(3);
const query={month}, pending={month,status:'PENDING',method:'PIX',direction:'IN'};
const ledger='fiscal.ledger.manage', finance='fin.payment.record';
const actor=(...permissions)=>({accountId:uuid(5),organization:{id:uuid(6),name:'Empresa',membershipId:uuid(7)},permissions});
const overview={items:[],entries:[],drafts:[],more:false,next_cursor:'',
  billing:{state:'DISABLED',plan:'',can_write:true,sales:false,portal_url:''}};
const event={operation_id:tx,original_id:'',kind:'SETTLE',amount_centavos:2500,method:'PIX',direction:'IN',
  recorded_at:'2027-02-01T03:59:59.654321Z',matched:false,reversed:false};
const row={entry_id:id,entry_kind:'SERVICE',sku:'',origin_day:'2026-12-31',reporting_day:'2027-01-31',event};
const page={month,items:[row],more:false,next_cursor:'',inflow_centavos:'2500',outflow_centavos:'0',net_centavos:'2500',unmatched:1};
const empty={...page,items:[],inflow_centavos:'0',net_centavos:'0',unmatched:0};
const item={entry_id:id,kind:'SERVICE',sku:'',recorded_at:'2026-12-31T13:00:00Z',face_centavos:10000,due_centavos:10000,
  paid_centavos:2500,balance_centavos:7500,direction:'IN',state:'PARTIAL',revision:2,unmatched:1};
const match={kind:'MATCH',original:tx,amount:'25,00',direction:'IN',reference:'SYNTHETIC-91'};
const receipt={operation_id:operation,replayed:false};
const patchEvent=patch=>({...row,event:{...event,...patch}});
const reverse=patchEvent({operation_id:uuid(8),original_id:tx,kind:'REVERSE',direction:'OUT',recorded_at:'2027-02-01T03:59:59.654322Z'});
const reversed=patchEvent({reversed:true});
const pair={...page,items:[reverse,reversed],outflow_centavos:'2500',net_centavos:'0',unmatched:0};

// B-BR-FIS-043. Reporting days are independent of the origin and device months.
test('movements accept only the supported month and optional exact filters',()=>{
  assert.deepEqual(movementFilters({month,status:'',method:'',direction:''}),query);
  assert.deepEqual(movementFilters(pending),pending);
  for(const method of ['CASH','TRANSFER','PIX','CARD','OTHER'])assert.deepEqual(movementFilters({month,method}),{month,method});
  for(const patch of [{month:'1999-12'},{month:'2027-00'},{month:'2027-1'},{month:'2100-01'},{status:'ALL'},
    {status:'MATCH'},{method:'BANK'},{direction:'in'},{method:null},{cursor:'guess'},{reference:'PRIVATE'}])
    assert.throws(()=>movementFilters({...query,...patch}),{kind:'invalid'});
});

test('company-local movements preserve cash direction, origins and manual status without double counting',()=>{
  const settled=parseMovements(page,pending);
  assert.equal(settled.items[0].day,'2027-01-31');
  assert.equal(settled.items[0].origin,'2026-12-31');
  assert.equal(settled.items[0].status,'PENDING');
  assert.equal(settled.net,2500n);
  assert.equal(parseMovements(empty,pending).items.length,0);
  const undo=parseMovements(pair,query);
  assert.equal(undo.unmatched,0);
  assert.equal(undo.net,0n);
  assert.deepEqual(undo.items.map(i=>[i.status,i.event.direction]),[['REVERSAL','OUT'],['REVERSED','IN']]);
  const original={...page,items:[patchEvent({matched:true})],unmatched:0};
  assert.equal(parseMovements(original,query).items[0].status,'MATCHED');
  const expense={...row,entry_kind:'EXPENSE',event:{...event,kind:'REFUND'}};
  assert.equal(parseMovements({...page,items:[expense]},pending).items[0].event.kind,'REFUND');
  const onlyOut={...pair,items:[reverse],inflow_centavos:'0',net_centavos:'-2500'};
  assert.equal(parseMovements(onlyOut,{month,direction:'OUT'}).net,-2500n);
  for(const wrong of [original,pair,onlyOut,{...page,items:[patchEvent({method:'CARD'})]}])
    assert.throws(()=>parseMovements(wrong,pending),{kind:'unavailable'});
  const beyond={...page,more:true,next_cursor:'opaque',inflow_centavos:'900719925474099312345',
    outflow_centavos:'900719925474099312346',net_centavos:'-1'};
  assert.equal(parseMovements(beyond,query).outflow,900719925474099312346n);
});

test('a movement keeps the day it declared, which is its reporting day',()=>{
  const dated=patchEvent({occurred_on:'2027-01-31'});
  assert.equal(parseMovements({...page,items:[dated]},pending).items[0].event.occurred,'2027-01-31');
  assert.equal(parseMovements(page,pending).items[0].event.occurred,undefined);
  const both={...pair,items:[{...reverse,event:{...reverse.event,occurred_on:'2027-01-31'}},reversed]};
  assert.equal(parseMovements(both,query).items[0].event.occurred,'2027-01-31');
  const part=patchEvent({occurred_on:'2027-01-31',transaction_centavos:9000});
  assert.equal(parseMovements({...page,items:[part]},pending).items[0].event.whole,9000);
  for(const day of ['2027-01-30','2027-02-29','',null])
    assert.throws(()=>parseMovements({...page,items:[patchEvent({occurred_on:day})]},pending),{kind:'unavailable'});
});

test('reject invalid or private evidence, crossed reversals, mixed dates, cursors and invented totals',()=>{
  const bad=answer=>assert.throws(()=>parseMovements(answer,query),{kind:'unavailable'});
  for(const patch of [{month:'2026-12'},{extra:true},{net_centavos:2500},{unmatched:2},{unmatched:0},{unmatched:2**53},
    {inflow_centavos:'02500'},{inflow_centavos:'2501',net_centavos:'2501'},{outflow_centavos:'-1'},{items:[]},
    {items:[row,row]},{items:Array(51).fill(row)},{next_cursor:'x'},{more:true},{more:true,next_cursor:'X'.repeat(2049)}])
    bad({...page,...patch});
  for(const patch of [{entry_id:'bad'},{entry_id:tx},{entry_kind:'COUNT'},{entry_kind:'SALE'},{entry_kind:'EXPENSE'},
    {origin_day:'2026-02-29'},{reporting_day:'2026-12-31'},{sku:'X'},{reference:'PRIVATE'}])
    bad({...page,items:[{...row,...patch}]});
  for(const patch of [{recorded_at:'2027-02-29T00:00:00Z'},{operation_id:id},{reference_digest:'PRIVATE'},
    {kind:'MATCH',original_id:uuid(11)},{kind:'REFUND'},{amount_centavos:0},{amount_centavos:1.1},{amount_centavos:1e12+1},
    {original_id:uuid(8)},{reference:'PRIVATE'},{method:'BANK'},{direction:'OUT'},{extra:true},{matched:true,reversed:true}])
    bad({...page,items:[patchEvent(patch)]});
  for(const other of [row,{...reversed,entry_id:uuid(11)},{...reversed,event:{...reversed.event,method:'CASH'}}])
    bad({...pair,items:[reverse,other]});
  bad({...pair,items:[reversed,reverse]});
  bad({...pair,items:[{...reverse,event:{...reverse.event,direction:'IN'}},reversed],
    inflow_centavos:'5000',outflow_centavos:'0',net_centavos:'5000'});
});

function fixture(answer,who=actor(ledger,finance),write=true){
  const calls=[];
  const c=new Fiscal({async privatePost(path,body,signal){
    const action=path.split('/').at(-1);
    calls.push({action,path,body:structuredClone(body),signal});
    if(path.endsWith('/overview/read'))return {...overview,billing:{...overview.billing,can_write:write}};
    return answer(action,body);
  }},()=>{},()=>{},()=>{});
  c.select(who);
  return {c,calls};
}
const first={...page,inflow_centavos:'5000',net_centavos:'5000',unmatched:2,more:true,next_cursor:'opaque-token'};
const older=patchEvent({operation_id:uuid(11),recorded_at:'2027-02-01T03:59:59.654320Z'});
const last={...first,items:[older],more:false,next_cursor:''};

test('continuation and back navigation reauthorize the exact filter and never put a token in the URL',async()=>{
  const {c,calls}=fixture((_,body)=>body.cursor?last:first);
  await c.load();
  await c.cashMovements({month:'2100-01'});await c.cashMovements({...pending,method:'x'});
  assert.equal(calls.length,1);
  const filter={...pending};
  await c.cashMovements(filter);
  filter.method='CARD';
  await c.cashMovements(filter,1);await c.cashMovements(pending,-1);
  assert.equal(calls.length,2);
  await c.cashMovements(pending,1);
  assert.equal(c.state.movements.items[0].event.id,uuid(11));
  assert.deepEqual(calls[2].body,{...pending,cursor:'opaque-token'});
  assert.equal(calls[2].path,'/v1/orgs/'+uuid(6)+'/fiscal/cash/movements');
  await c.cashMovements(pending,1);await c.cashMovements(pending,-1);
  assert.deepEqual(calls[3].body,pending);
  assert.equal(c.state.movements.items[0].event.id,tx);
  await c.cashMovements(query);
  assert.deepEqual(calls.at(-1).body,query);
  c.clearCash();assert.equal(c.state.movements,null);
});

test('paging fails closed on drift, repeated events, token loops, bad order and truncated sums',async()=>{
  for(const patch of [{unmatched:1},{items:[row]},{items:[]},{items:[patchEvent({operation_id:uuid(30)})]},
    {inflow_centavos:'5001',net_centavos:'5001'},{more:true,next_cursor:'opaque-token'},
    {items:[{...older,event:{...older.event,amount_centavos:2499}}]}]){
    const {c}=fixture((_,body)=>body.cursor?{...last,...patch}:first);
    await c.load();await c.cashMovements(query);await c.cashMovements(query,1);
    assert.equal(c.state.movements,null);
  }
});

test('current account opens from a prior origin month, then manual match refreshes the same filtered month',async()=>{
  let matched=false;
  const {c,calls}=fixture(action=>{
    const current=matched?{...item,revision:3,unmatched:0}:item;
    if(action==='history')return {item:current,events:[{...event,matched}],more:false,next_cursor:''};
    if(action==='terms')return {item:current,today:'2027-02-01',schedule_revision:0,installments:[]};
    if(action==='record'){matched=true;return receipt;}
    return matched?empty:page;
  });
  await c.load();await c.cashMovements(pending);await c.cashOpen(tx);await c.cashOpen(uuid(12));
  assert.equal(calls.length,2);
  await c.cashOpen(id);
  assert.deepEqual(calls[2].body,{entry_id:id});
  assert.equal(c.state.history.item.id,id);
  await c.cashRecord(match,operation,()=>true);
  assert.deepEqual(calls.slice(4).map(v=>v.action),['record','movements','history','terms']);
  assert.deepEqual(calls[5].body,pending);
  assert.equal(c.state.history.item.unmatched,0);
  c.cashClose();
  assert.equal(c.state.movements.items.length,0);
  assert.equal(c.state.terms,null);
});

test('batch matching refreshes filters on receipt and resets the private comparison',async()=>{
  let matched=false;
  const {c,calls}=fixture(action=>{
    if(action==='compare')return {items:[{status:'READY',item,event}]};
    if(action==='reconcile'){matched=true;return receipt;}
    return matched?empty:page;
  });
  await c.load();await c.cashMovements(pending);
  await c.cashCompare([{line:2,reference:match.reference,direction:'IN',amount_centavos:2500}]);
  await c.cashReconcile([2],operation,()=>true);
  assert.deepEqual(calls.slice(1).map(v=>v.action),['movements','compare','reconcile','movements']);
  assert.deepEqual(calls.at(-1).body,pending);
  assert.equal(c.state.comparison,null);
  assert.equal(c.state.movements.unmatched,0);
});

test('cash membership, revocation, cancellation and organization changes fence every page',async()=>{
  for(const who of [actor(ledger),actor(finance),{...actor(ledger),scoped:[finance]}]){
    const {c,calls}=fixture(()=>page,who);
    await c.load();await c.cashMovements(query);
    assert.ok(calls.every(v=>v.action==='read'));
  }
  const blocked=fixture(()=>{throw new ApiError('denied','FORBIDDEN');});
  await blocked.c.load();await blocked.c.cashMovements(query);await blocked.c.load();
  assert.ok(!blocked.c.cashAccess&&!blocked.c.state.movements);
  for(const cancel of [c=>c.select(actor(ledger,finance)),c=>c.clearCash()]){
    const wait=deferred();
    const {c,calls}=fixture(()=>wait.promise);
    await c.load();
    const task=c.cashMovements(query);
    cancel(c);
    assert.equal(calls.at(-1).signal.aborted,true);
    wait.resolve(page);await task;
    assert.equal(c.state.movements,null);
    assert.equal(c.state.busy,false);
  }
});

test('refresh starts at the first page and changing views drops the old list and open record',async()=>{
  const cash={...empty,receivable_centavos:'0',payable_centavos:'0'};
  const agenda={period:'UNDATED',today:'2027-02-01',items:[],receivable_centavos:'0',payable_centavos:'0',more:false,next_cursor:''};
  const {c,calls}=fixture((action,body)=>{
    if(action==='read')return cash;
    if(action==='agenda')return agenda;
    if(action==='history')return {item,events:[event],more:false,next_cursor:''};
    if(action==='terms')return {item,today:'2027-02-01',schedule_revision:0,installments:[]};
    return body.cursor?last:first;
  });
  await c.load();await c.cashMovements(pending);await c.cashMovements(pending,1);await c.cashMovements(pending);
  assert.deepEqual(calls.at(-1).body,pending);
  await c.cashOpen(id);await c.cashAgenda('UNDATED');
  assert.ok(c.state.agenda&&!c.state.movements&&!c.state.history&&!c.state.terms);
  await c.cashMovements(query);
  assert.ok(c.state.movements&&!c.state.agenda&&!c.state.cash);
  await c.cashRead(month);
  assert.ok(c.state.cash&&!c.state.movements);
  await c.cashMovements(query);await c.load();
  assert.equal(c.state.movements,null);
});

test('a selected movement cannot authorize a different source kind or a payment after loss of write access',async()=>{
  for(const wrong of [true,false]){
    const account=wrong?{...item,kind:'SALE',sku:'SKU'}:item;
    const {c,calls}=fixture(action=>{
      if(action==='history')return {item:account,events:[event],more:false,next_cursor:''};
      if(action==='terms')return {item:account,today:'2027-02-01',schedule_revision:0,installments:[]};
      return page;
    },undefined,wrong);
    await c.load();await c.cashMovements(pending);await c.cashOpen(id);
    if(wrong){assert.equal(c.state.history,null);assert.equal(c.state.movements,null);}
    else assert.equal(c.state.history.item.id,id);
    await c.cashRecord(match,operation,()=>true);
    assert.ok(!calls.some(v=>v.action==='record'));
  }
});

test('lost refresh after a confirmed cash write clears movements without replaying the payment',async()=>{
  let posted=false;
  const {c,calls}=fixture(action=>{
    if(action==='history')return {item,events:[event],more:false,next_cursor:''};
    if(action==='terms')return {item,today:'2027-02-01',schedule_revision:0,installments:[]};
    if(action==='record'){posted=true;return receipt;}
    if(posted)throw new ApiError('unavailable');
    return page;
  });
  await c.load();await c.cashMovements(query);await c.cashOpen(id);
  await c.cashRecord(match,operation,()=>true);await c.retry();
  assert.equal(calls.filter(v=>v.action==='record').length,1);
  assert.equal(calls.at(-1).action,'movements');
  assert.equal(c.retryable,false);
  assert.equal(c.state.movements,null);
  assert.equal(c.state.history,null);
});
