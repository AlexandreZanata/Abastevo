import assert from 'node:assert/strict';
import test from 'node:test';
import {compile,uuid} from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {Fiscal}=await load('fiscal');
const {parseCash,parseHistory,cashCommand,parseMovements,parseComparison,canReverse}=await load('fiscalcash');
const {ApiError}=await load('api');

const at='2026-12-28T18:00:00Z', month='2026-12', day='2026-12-28';
const actor={accountId:uuid(1),organization:{id:uuid(2),membershipId:uuid(3),name:'Empresa',dataMode:'SYNTHETIC'},
  permissions:['fiscal.ledger.manage','fin.payment.record']};
const overview={items:[],entries:[],drafts:[],billing:{state:'DISABLED',plan:'',can_write:true,sales:false,portal_url:''},more:false,next_cursor:''};
const first=uuid(10),second=uuid(11),op=uuid(15);
const open={entry_id:first,kind:'SERVICE',sku:'',recorded_at:at,face_centavos:1000,due_centavos:1000,
  paid_centavos:0,balance_centavos:1000,direction:'IN',state:'OPEN',revision:1,unmatched:0};
const next={...open,entry_id:second,balance_centavos:500,paid_centavos:500,state:'PARTIAL',revision:2};
const cash={month,items:[open,next],more:false,next_cursor:'',receivable_centavos:'1500',payable_centavos:'0',
  inflow_centavos:'500',outflow_centavos:'0',net_centavos:'500',unmatched:0,
  financial_income_centavos:'50',financial_expense_centavos:'-10'};
const payment={kind:'ALLOCATE',direction:'IN',amount:'15,20',method:'PIX',reference:'TEST-123',occurred:day,lines:[
  {id:first,principal:'10',interest:'0,50',discount:'0,20',fee:'0,10'},
  {id:second,principal:'5',interest:'',discount:'',fee:''}]};
const components={principal_centavos:1000,interest_centavos:50,discount_centavos:20,fee_centavos:10};
const allocations=[{entry_id:first,revision:1,...components},
  {entry_id:second,revision:2,principal_centavos:500,interest_centavos:0,discount_centavos:0,fee_centavos:0}];
const event={kind:'SETTLE',operation_id:uuid(14),original_id:'',recorded_at:at,direction:'IN',matched:false,reversed:false,
  method:'PIX',amount_centavos:1020,transaction_centavos:1520,...components};
const settled={...open,state:'SETTLED',paid_centavos:1000,balance_centavos:0,revision:2,unmatched:1};
const history={item:settled,events:[event],more:false,next_cursor:''};
const outgoing={...cash,items:cash.items.map(row=>({...row,direction:'OUT',kind:'EXPENSE'}))};
const writeOff={kind:'WRITE_OFF',reason:'UNCOLLECTIBLE',occurred:day};
const erased={...event,kind:'WRITE_OFF',method:'OTHER',amount_centavos:0,write_off_reason:writeOff.reason,
  interest_centavos:0,discount_centavos:0,fee_centavos:0};
delete erased.transaction_centavos;

async function setup(page=cash,owner=actor,fail=false){
  const calls=[];
  const c=new Fiscal({async privatePost(path,body){
    if(path.endsWith('overview/read'))return overview;
    if(path.endsWith('cash/read'))return page;
    if(path.endsWith('cash/history'))return {...history,item:page.items[0],events:[]};
    if(path.endsWith('cash/terms'))return {today:day,item:page.items[0],schedule_revision:0,installments:[]};
    assert.ok(path.endsWith('cash/record'));
    calls.push(structuredClone(body));
    if(fail){fail=false;throw new ApiError('unavailable');}
    return {operation_id:op,replayed:true};
  }},()=>{},()=>{},()=>{});
  c.select(owner);
  await c.load();
  await c.cashRead(month);
  return {c,calls};
}

test('B-BR-FIS-281 bank legs preserve exact principal, directions, fees and reviewed revisions on retry',async()=>{
  for(const [page,direction,amount,centavos] of [[cash,'IN','15,20',1520],[outgoing,'OUT','15,40',1540]]){
    const {c,calls}=await setup(page,actor,true);
    const input=structuredClone({...payment,direction,amount});
    await c.settle(input,op,()=>false);
    assert.deepEqual(calls,[]);
    await c.settle(input,op,()=>true);
    assert.equal(c.retryable,true);
    input.lines[0].principal='1';
    await c.retry();
    const command={schema_version:1,operation_id:op,kind:'ALLOCATE',direction,reference:payment.reference,
      amount_centavos:centavos,method:'PIX',revision:1,occurred_on:day,allocations};
    assert.deepEqual(calls,[command,command]);
  }
});

test('B-BR-FIS-281 stale, mixed, duplicate, nonpositive, rounded or unreviewed allocations never post',async()=>{
  const {c,calls}=await setup();
  for(const patch of [{lines:[]},{lines:Array(21).fill(payment.lines[0])},{direction:'OUT'},{amount:'15,19'},
    {amount:'15,21'},{method:'WIRE'},{reference:'short'},{occurred:'2026-02-29'},
    ...[{id:second},{id:uuid(99)},{principal:'11'},{principal:'10,001'},{interest:'-0,50'},
      {discount:'10,01'},{fee:'10,30'}].map(change=>({lines:[{...payment.lines[0],...change},payment.lines[1]]}))])
    await c.settle({...payment,...patch},op,()=>assert.fail('invalid command'));
  c.state.range='COMPANY';
  await c.settle(payment,op,()=>assert.fail('company sum'));
  assert.deepEqual(calls,[]);
  for(const permission of actor.permissions){
    const denied=await setup(cash,{...actor,permissions:[permission]});
    await denied.c.settle(payment,op,()=>assert.fail('missing permission'));
    assert.deepEqual(denied.calls,[]);
  }
});

test('B-BR-FIS-281 uses the selected establishment once, at the exact 20-account limit, and drops a stale consent',async()=>{
  const items=Array.from({length:20},(_,index)=>({...open,entry_id:uuid(100+index)}));
  const {c,calls}=await setup({...cash,items,receivable_centavos:'20000'});
  const lines=items.map(row=>({...payment.lines[1],principal:'10',id:row.entry_id}));
  const data={...payment,amount:'200',lines};
  c.state.site=uuid(44);
  await c.settle(data,op,()=>{c.state.site=uuid(45);return true;});
  assert.equal(calls.length,0);
  await c.settle(data,op,()=>true);
  assert.equal(calls.length,1);
  assert.equal(calls[0].establishment_id,uuid(45));
  assert.deepEqual(calls[0].allocations.map(a=>a.entry_id),items.map(i=>i.entry_id));
  assert.equal(calls[0].amount_centavos,20000);
});

test('B-BR-FIS-282 no-cash closure carries one reason and only the reviewed outstanding balance',async()=>{
  for(const [page,reason,other] of [[cash,'UNCOLLECTIBLE','FORGIVEN'],[outgoing,'FORGIVEN','UNCOLLECTIBLE']]){
    const {c,calls}=await setup(page);
    await c.settle({...writeOff,reason},op,()=>assert.fail('no history'));
    await c.cashOpen(first);
    for(const patch of [{reason:other},{reason:''},{reason,reference:'TEST-001'},{reason,fee:'1'}])
      await c.settle({...writeOff,...patch},op,()=>assert.fail('invalid reason'));
    await c.settle({...writeOff,reason},op,()=>true);
    assert.deepEqual(calls,[{schema_version:1,operation_id:op,entry_id:first,revision:1,kind:'WRITE_OFF',
      amount_centavos:1000,occurred_on:day,write_off_reason:reason}]);
  }
});

test('B-BR-FIS-281 principal, cash and financial effects remain distinct through comparison, movement and reversal',()=>{
  const page=parseCash(cash,month);
  assert.equal(page.financial.income,50n);
  assert.equal(page.financial.expense,-10n);
  for(const invalid of [{financial_income_centavos:50},{financial_expense_centavos:undefined},{financial_income_centavos:'-0'}])
    assert.throws(()=>parseCash({...cash,...invalid},month));
  const h=parseHistory(history,first);
  assert.equal(h.events[0].components.principal,1000);
  assert.equal(canReverse(h.item,h.events[0]),true);
  const proof={kind:'MATCH',amount:'15,20',reference:payment.reference,direction:'IN',original:event.operation_id};
  assert.throws(()=>cashCommand({...proof,amount:'10,20'},h));
  assert.equal(cashCommand(proof,h).amount_centavos,1520);
  const movement={entry_id:first,entry_kind:'SERVICE',sku:'',origin_day:day,reporting_day:day,event};
  const feed={items:[movement],month,inflow_centavos:'1020',outflow_centavos:'0',net_centavos:'1020',unmatched:1,more:false,next_cursor:''};
  assert.equal(parseMovements(feed,{month}).items[0].event.amount,1020);
  const line={line:2,direction:'IN',amount_centavos:1020,reference:payment.reference};
  const candidate={event,item:settled,status:'READY'};
  assert.throws(()=>parseComparison({items:[candidate]},[line]));
  const single={...event};delete single.transaction_centavos;
  assert.equal(parseComparison({items:[{...candidate,event:single}]},[line]).items[0].status,'READY');
  const undo={...single,operation_id:uuid(16),kind:'REVERSE',direction:'OUT',original_id:event.operation_id};
  const reversed={...history,events:[undo,{...event,reversed:true}]};
  assert.equal(parseHistory(reversed,first).events.length,2);
  assert.throws(()=>parseHistory({...history,events:[{...undo,fee_centavos:11,interest_centavos:51},reversed.events[1]]},first));
  for(const patch of [{amount_centavos:1000},{fee_centavos:-1},{interest_centavos:undefined},{principal_centavos:1001},
    {discount_centavos:1001},{write_off_reason:'FORGIVEN'},{reference:'TEST-123'}])
    assert.throws(()=>parseHistory({...history,events:[{...event,...patch}]},first));
});

test('B-BR-FIS-282 write-offs cannot be matched or counted as cash and retain their reason on undo',()=>{
  const snapshot={...history,item:{...settled,unmatched:0},events:[erased]};
  const h=parseHistory(snapshot,first);
  assert.equal(h.events[0].components.reason,writeOff.reason);
  assert.equal(cashCommand({kind:'REVERSE',original:erased.operation_id},h).kind,'REVERSE');
  assert.throws(()=>cashCommand({kind:'MATCH',original:erased.operation_id,direction:'IN',reference:'TEST-001',amount:'10'},h));
  for(const patch of [{matched:true},{interest_centavos:1},{amount_centavos:1000},{write_off_reason:'FORGIVEN'},
    {write_off_reason:undefined},{transaction_centavos:1000},{method:'CASH'}])
    assert.throws(()=>parseHistory({...snapshot,events:[{...erased,...patch}]},first));
  const undo={...erased,kind:'REVERSE',direction:'OUT',original_id:erased.operation_id,operation_id:uuid(16)};
  assert.equal(parseHistory({...snapshot,events:[undo,{...erased,reversed:true}]},first).events[0].components.reason,writeOff.reason);
});
