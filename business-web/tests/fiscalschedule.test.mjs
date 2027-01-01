import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid, deferred } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const { Fiscal }=await load('fiscal');
const { ApiError }=await load('api');
const { parseHistory }=await load('fiscalcash');
const { monthlySchedule, parseTerms, scheduleCommand, parseAgenda }=await load('fiscalschedule');
const id=uuid(3), op=uuid(4), ledger='fiscal.ledger.manage', finance='fin.payment.record';
const actor=(...permissions)=>({accountId:uuid(1),organization:{id:uuid(2),name:'Empresa',membershipId:uuid(9)},permissions});
const today='2027-02-28';
const item={entry_id:id,kind:'SERVICE',sku:'',recorded_at:'2027-01-20T19:45:00Z',face_centavos:10000,due_centavos:10000,paid_centavos:4000,
  balance_centavos:6000,direction:'IN',state:'PARTIAL',revision:2,unmatched:1};
const detail={item,events:[],more:false,next_cursor:''};
const history=parseHistory(detail,id);
const rows=[{date:'2027-01-31',amount:'33,34'},{date:'2027-02-28',amount:'33,33'},{date:'2027-03-31',amount:'33,33'}];
const lines=[{number:1,due_date:rows[0].date,amount_centavos:3334,paid_centavos:3334,balance_centavos:0,state:'PAID'},
  {number:2,due_date:rows[1].date,amount_centavos:3333,paid_centavos:666,balance_centavos:2667,state:'TODAY'},
  {number:3,due_date:rows[2].date,amount_centavos:3333,paid_centavos:0,balance_centavos:3333,state:'UPCOMING'}];
const terms={item,today,schedule_revision:1,installments:lines};
const empty={...terms,schedule_revision:0,installments:[]};
const row={entry_id:id,kind:'SERVICE',sku:'',direction:'IN',number:2,due_date:today,balance_centavos:2667,state:'TODAY'};
const agenda={period:'2027-02',today,items:[row],receivable_centavos:'2667',payable_centavos:'0',next_cursor:'',more:false};
const undated={...agenda,period:'UNDATED',receivable_centavos:'6000',items:[{...row,number:0,due_date:'',balance_centavos:6000,state:'UNDATED'}]};
const overview={items:[],entries:[],drafts:[],billing:{state:'DISABLED',plan:'',can_write:true,sales:false,portal_url:''},more:false,next_cursor:''};

test('monthly proposals retain the anchor day and allocate every centavo once',()=>{
  assert.deepEqual(monthlySchedule(10000,'2027-01-31','3'),rows);
  assert.deepEqual(monthlySchedule(5,'2028-01-31','3'),[
    {date:'2028-01-31',amount:'0,02'},{date:'2028-02-29',amount:'0,02'},{date:'2028-03-31',amount:'0,01'}]);
  assert.equal(monthlySchedule(1,'2099-12-31','1')[0].amount,'0,01');
  for(let n=1;n<=60;n++){
    const face=1_000_000_000_000;
    const result=monthlySchedule(face,'2026-12-31',String(n));
    assert.equal(result.length,n);
    assert.equal(result.reduce((s,row)=>s+Number(row.amount.replace(',','')),0),face);
  }
  for(const [face,first,n] of [[1,today,'2'],[1e12+1,today,'2'],[1.1,today,'1'],[100,today,'0'],[100,today,'61'],
    [100,today,'1.5'],[100,today,'1e1'],[100,'2026-02-29','2'],[100,'2099-12-31','2'],[100,'1999-12-31','2']])
    assert.throws(()=>monthlySchedule(face,first,n),{kind:'invalid'});
});

test('terms require the selected cash snapshot, FIFO balances, dates, line order and exact face',()=>{
  const current=parseTerms(terms,history.item);
  assert.equal(current.revision,1);
  assert.deepEqual(current.lines.map(i=>i.balance),[0,2667,3333]);
  for(const patch of [{item:{...item,revision:3}},{item:{...item,entry_id:uuid(12)}}])
    assert.throws(()=>parseTerms({...terms,...patch},history.item),{kind:'conflict'});
  for(const patch of [{today:'2027-02-29'},{schedule_revision:0},{schedule_revision:2**53},{extra:true},{installments:[lines[0]]},
    {installments:[lines[0],{...lines[1],number:1},lines[2]]},{installments:[lines[0],{...lines[1],due_date:lines[0].due_date},lines[2]]},
    {installments:[lines[0],{...lines[1],state:'OVERDUE'},lines[2]]},{installments:[lines[0],{...lines[1],paid_centavos:0},lines[2]]},
    {installments:[lines[0],{...lines[1],balance_centavos:1},lines[2]]},{installments:[lines[0],{...lines[1],extra:true},lines[2]]}])
    assert.throws(()=>parseTerms({...terms,...patch},history.item),{kind:'unavailable'});
  const cancelled={...item,due_centavos:0,state:'OVERPAID',direction:'OUT',balance_centavos:4000,revision:3};
  const corrected={...terms,item:cancelled,installments:lines.map(i=>({...i,state:'CANCELLED',paid_centavos:0,balance_centavos:0}))};
  const plan=parseTerms(corrected,parseHistory({...detail,item:cancelled},id).item);
  assert.equal(plan.lines.length,3);
  assert.throws(()=>scheduleCommand(null,plan),{kind:'invalid'});
  assert.throws(()=>scheduleCommand(rows,plan),{kind:'invalid'});
});

test('only explicit removal sends [], replacements include both revisions and full face including paid amounts',()=>{
  const current=parseTerms(terms,history.item);
  const first=parseTerms(empty,history.item);
  const cleared=parseTerms({...empty,schedule_revision:2},history.item);
  const body=scheduleCommand(rows,first);
  assert.deepEqual(body,{entry_id:id,revision:2,schedule_revision:0,installments:lines.map(({due_date,amount_centavos})=>({due_date,amount_centavos}))});
  assert.deepEqual(scheduleCommand(null,current),{entry_id:id,revision:2,schedule_revision:1,installments:[]});
  assert.equal(scheduleCommand(rows,cleared).schedule_revision,2);
  assert.equal(scheduleCommand([{date:today,amount:'100'}],current).installments.length,1);
  for(const bad of [null,[],[{date:today,amount:'60'}],[{date:'2027-02-29',amount:'100'}],[{date:today,amount:'100.001'}],
    [{date:today,amount:'100'},{date:'2027-03-01',amount:'0'}],Array(61).fill(rows[1]),[rows[2],rows[1],rows[0]],[rows[0],rows[1],rows[1]]])
    assert.throws(()=>scheduleCommand(bad,cleared),{kind:'invalid'});
  assert.throws(()=>scheduleCommand(rows,current),{kind:'invalid'});
  assert.throws(()=>scheduleCommand([],current),{kind:'invalid'});
});

test('agenda validates closed objects, direction, limits, due date, company day and full-result totals',()=>{
  const overdue={...agenda,period:'OVERDUE',today:'2027-03-01',items:[{...row,state:'OVERDUE'}]};
  assert.equal(parseAgenda(overdue,'OVERDUE').items[0].state,'OVERDUE');
  assert.equal(parseAgenda(undated,'UNDATED').items[0].number,0);
  const refund={...undated,receivable_centavos:'0',payable_centavos:'6000',items:[{...undated.items[0],direction:'OUT'}]};
  assert.equal(parseAgenda(refund,'UNDATED').payable,6000n);
  const beyond={...agenda,receivable_centavos:'900719925474099312345',more:true,next_cursor:'a'};
  assert.equal(parseAgenda(beyond,agenda.period).receivable,900719925474099312345n);
  for(const patch of [{period:'OVERDUE'},{today:'2027-03-01'},{extra:1},{receivable_centavos:'1'},
    {receivable_centavos:'002667'},{payable_centavos:'-1'},{payable_centavos:0},{more:true},{next_cursor:'x'},
    {items:[row,row]},{items:Array(51).fill(row)},{items:[{...row,direction:'OUT'}]},{items:[{...row,kind:'EXPENSE'}]},
    {items:[{...row,due_date:'2027-01-31'}]},{items:[{...row,sku:'X'}]},{items:[{...row,balance_centavos:0}]},
    {items:[{...row,state:'PAID'}]},{items:[{...row,state:'OVERDUE'}]},{items:[{...row,number:0}]},{items:[{...row,number:61}]},
    {items:[{...row,extra:'bad'}]},{items:[{...row,entry_id:uuid(9)},row],receivable_centavos:'5334'}])
    assert.throws(()=>parseAgenda({...agenda,...patch},agenda.period),{kind:'unavailable'});
  assert.throws(()=>parseAgenda({...undated,items:[row]},'UNDATED'),{kind:'unavailable'});
});

function fixture(callback,who=actor(ledger,finance),write=true){
  const calls=[];
  const c=new Fiscal({async privatePost(path,body,signal){
    const action=path.split('/').at(-1);
    calls.push({path,action,body:structuredClone(body),signal});
    if(path.endsWith('/overview/read'))return {...overview,billing:{...overview.billing,can_write:write}};
    if(action==='history')return detail;
    return callback(action,body);
  }},()=>{},()=>{},()=>{});
  c.select(who);
  return {c,calls};
}
async function opened(c){
  await c.load();await c.cashAgenda('UNDATED');await c.cashOpen(id);
}

test('a confirmed plan refreshes terms and due agenda, and back discards the selected account',async()=>{
  let saved=false;
  const {c,calls}=fixture(action=>{
    if(action==='agenda')return saved?{...undated,items:[],receivable_centavos:'0'}:undated;
    if(action==='terms')return saved?terms:empty;
    if(action==='schedule'){saved=true;return {operation_id:op,replayed:false};}
  });
  await opened(c);
  await c.cashSchedule(rows,op,()=>false);
  assert.equal(calls.length,4);
  await c.cashSchedule(rows,op,()=>true);
  assert.deepEqual(calls[4].body,{schema_version:1,operation_id:op,...scheduleCommand(rows,parseTerms(empty,history.item))});
  assert.equal(c.state.terms.revision,1);
  assert.equal(c.state.agenda.items.length,0);
  c.cashClose();
  assert.equal(c.state.history,null);assert.equal(c.state.terms,null);assert.ok(c.state.agenda);
});

test('stale agenda, denied finance authority and read-only access cannot schedule',async()=>{
  for(const who of [actor(ledger),actor(finance),{...actor(ledger),scoped:[finance]}]){
    const {c,calls}=fixture(()=>undated,who);
    await opened(c);await c.cashSchedule(rows,op,()=>true);
    assert.ok(calls.every(v=>v.path.endsWith('overview/read')));
  }
  const noWrite=fixture(action=>action==='agenda'?undated:empty,undefined,false);
  await opened(noWrite.c);await noWrite.c.cashSchedule(rows,op,()=>true);
  assert.equal(noWrite.calls.length,4);
  const stale=fixture(action=>action==='agenda'?undated:terms);
  await opened(stale.c);
  assert.equal(stale.c.state.history,null);assert.match(stale.c.state.message,/Atualize/);
  const denied=fixture(action=>{if(action==='agenda')return undated;throw new ApiError('denied','FORBIDDEN');});
  await opened(denied.c);await denied.c.load();
  assert.ok(!denied.c.cashAccess&&!denied.c.state.agenda&&!denied.c.state.terms);
});

test('identical command retry is possible only before acknowledgement, never after conflict or lost read',async()=>{
  for(const failure of ['read','conflict']){
    let attempt=0;
    const {c,calls}=fixture(action=>{
      if(action==='agenda'){if(attempt>1)throw new ApiError('unavailable');return undated;}
      if(action==='terms')return empty;
      if(!attempt++)throw new ApiError('unavailable');
      if(failure==='conflict')throw new ApiError('conflict','CONFLICT');
      return {operation_id:op,replayed:true};
    });
    await opened(c);
    const copy=structuredClone(rows);
    await c.cashSchedule(copy,op,()=>true);
    assert.equal(c.retryable,true);
    copy[0].amount='5,00';
    await c.retry();await c.retry();
    assert.deepEqual(calls[4].body,calls[5].body);
    assert.equal(calls.filter(v=>v.action==='schedule').length,2);
    assert.equal(c.retryable,false);assert.equal(c.state.terms,null);assert.equal(c.state.agenda,null);
  }
});

test('a context switch during consent or a request never crosses companies',async()=>{
  const wait=deferred();
  const {c,calls}=fixture(action=>action==='agenda'?undated:action==='terms'?empty:wait.promise);
  await opened(c);
  await c.cashSchedule(rows,op,()=>{c.select(actor(ledger,finance));return true;});
  assert.equal(calls.length,4);
  await opened(c);
  const pending=c.cashSchedule(rows,op,()=>true);
  c.select(actor(ledger,finance));wait.resolve({operation_id:op,replayed:false});await pending;await c.retry();
  assert.equal(calls.at(-1).signal.aborted,true);
  assert.equal(c.state.history,null);assert.equal(c.state.terms,null);assert.equal(c.state.agenda,null);
});

test('agenda filters and private continuation tokens never mix totals, order or company day',async()=>{
  for(const patch of [{},{today:'2027-03-01'},{payable_centavos:'1'},{more:true,next_cursor:'private-token'},{items:[row]}]){
    const {c,calls}=fixture((action,body)=>{
      assert.equal(action,'agenda');
      return body.cursor?{...agenda,receivable_centavos:'5334',items:[{...row,entry_id:uuid(9)}],...patch}:
        {...agenda,receivable_centavos:'5334',more:true,next_cursor:'private-token'};
    });
    await c.load();
    for(const invalid of ['ANY','UNDATED ','2027-13','1999-12','2099-99','2027-2'])await c.cashAgenda(invalid);
    assert.equal(calls.length,1);
    await c.cashAgenda('2027-02');await c.cashAgenda('OVERDUE',true);await c.cashOpen(uuid(888));
    assert.equal(calls.length,2);
    await c.cashAgenda('2027-02',true);
    assert.equal(calls.length,3);
    assert.deepEqual(calls[2].body,{period:'2027-02',cursor:'private-token'});
    assert.ok(!calls[2].path.includes('private-token'));
    if(Object.keys(patch).length)assert.equal(c.state.agenda,null);
    else assert.equal(c.state.agenda.items[0].id,uuid(9));
  }
});
