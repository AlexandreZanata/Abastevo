import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Reimbursements}=await load('reimbursements');
const org=uuid(1),expense=uuid(2),first=uuid(3),second=uuid(4);
const RECORD='fin.payment.record',OWN='exp.expense.read';
const auth=(...permissions)=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:uuid(6)},permissions});
const root='/v1/orgs/'+org+'/reimbursements/';
const item=(paid='0',due='3250',revision=1)=>{const left=BigInt(due)>BigInt(paid)?BigInt(due)-BigInt(paid):0n;return {expense_id:expense,source:'DIRECT',category:'TOLL',asset_id:uuid(7),reporting_day:'2026-11-20',
  employee_id:uuid(8),employee_name:'Pessoa sintética',state:paid==='0'?'OPEN':left===0n?BigInt(paid)>BigInt(due)?'OVERPAID':'SETTLED':'PARTIALLY_SETTLED',revision,due_centavos:due,paid_centavos:paid,remaining_centavos:String(left)};};
const entry=(id,kind,amount,extra={})=>({entry_id:id,kind,amount_centavos:amount,paid_on:'2026-11-21',method:'PIX',note:'',recorded_at:'2026-11-21T12:00:00Z',...extra});
const page=(items=[item()],patch={})=>({items,open_records:items.length,open_centavos:String(items.reduce((n,i)=>n+BigInt(i.remaining_centavos),0n)),next_cursor:'',data_mode:'SYNTHETIC',...patch});
const input={amount:'20,00',day:'2026-11-21',method:'PIX',note:''};
function fixture(handler,who=auth(RECORD,OWN)){
 const calls=[],lost=[];
 const c=new Reimbursements({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
test('reimbursements use exact private routes and refuse adjacent paths',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','mine/list',expense+'/read',expense+'/pay',expense+'/reverse'])await api.privatePost(root+suffix,{});
 for(const suffix of ['','list/','mine','mine/read',expense,expense+'/delete',expense+'/pay?x=1','../payments'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,5);
});
test('a payment sends exact cents and the revision seen, then shows the confirmed state',async()=>{
 let paid=false;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/pay')){paid=true;return {entry_id:b.operation_id,revision:2,replayed:false};}
  const now=paid?item('2000','3250',2):item();
  return p.endsWith('/read')?{...now,entries:paid?[entry(first,'PAYMENT','2000')]:[]}:page([now]);
 });
 await c.list(false,false);await c.open(expense);
 for(const patch of [{amount:'0'},{amount:'32,51'},{amount:'-1'},{amount:'1,005'},{day:'2026-11-19'},{day:'2026-02-30'},{method:'CARD'},{note:'a\nb'},{note:'x'.repeat(281)}])await c.pay({...input,...patch},first);
 assert.equal(calls.length,2);assert.match(c.state.message,/Confira o valor/);
 await c.pay(input,first);
 assert.deepEqual(calls[2].slice(0,2),[root+expense+'/pay',{schema_version:1,operation_id:first,revision:1,amount_centavos:'2000',paid_on:'2026-11-21',method:'PIX'}]);
 assert.equal(c.state.detail.state,'PARTIALLY_SETTLED');assert.equal(c.state.detail.left,'1250');assert.equal(c.state.written,first);
 assert.equal(c.state.detail.entries[0].open,true);
});
test('only a payment still standing can be reversed, with a reason',async()=>{
 const reversed=[entry(first,'PAYMENT','2000'),entry(second,'REVERSAL','2000',{note:'Pessoa errada',reversed_entry_id:first})];
 let done=false;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/reverse')){done=true;return {entry_id:b.operation_id,revision:3,replayed:false};}
  const now=done?item('0','3250',3):item('2000','3250',2);
  return p.endsWith('/read')?{...now,entries:done?reversed:reversed.slice(0,1)}:page([now]);
 });
 await c.list(false,false);await c.open(expense);
 await c.reverse(first,'',second);await c.reverse(uuid(9),'Pessoa errada',second);assert.equal(calls.length,2);
 await c.reverse(first,'Pessoa errada',second);
 assert.deepEqual(calls[2][1],{schema_version:1,operation_id:second,revision:2,entry_id:first,reason:'Pessoa errada'});
 assert.equal(c.state.detail.state,'OPEN');assert.ok(c.state.detail.entries.every(e=>!e.open));
 await c.reverse(first,'De novo',uuid(10));assert.equal(calls.length,5);
});
test('a state, balance or history that does not add up is never shown',async()=>{
 for(const patch of [{state:'SETTLED'},{remaining_centavos:'3249'},{paid_centavos:'1'},{due_centavos:'03250'},{category:'CARD'},{source:'IMPORT'},{revision:0},{employee_name:7},{expense_id:'x'}]){
  const {c}=fixture(()=>page([{...item(),...patch}],{open_centavos:'3250'}));await c.list(false,false);assert.equal(c.state.items.length,0,JSON.stringify(patch));
 }
 {const {c}=fixture(()=>page([item('3250')]));await c.list(false,false);assert.equal(c.state.items.length,0,'a settled one in the open list');}
 for(const entries of [[],[entry(first,'PAYMENT','1999')],[entry(first,'PAYMENT','2000',{method:'CARD'})],[entry(first,'REVERSAL','2000',{note:'x'})],[entry(first,'PAYMENT','2000',{reversed_entry_id:second})]]){
  const {c}=fixture(p=>p.endsWith('/read')?{...item('2000','3250',2),entries}:page([item('2000','3250',2)]));
  await c.list(false,false);await c.open(expense);assert.equal(c.state.detail,null);
 }
 const {c}=fixture(()=>page([item('3250','0',2)]));await c.list(false,false);assert.equal(c.state.items[0].state,'OVERPAID');
});
test('an employee sees only the own list and cannot open, pay or reverse',async()=>{
 const {c,calls}=fixture(()=>page([item('3250','3250',2)],{open_records:0,open_centavos:'0'}),auth(OWN));
 await c.list(false,false);assert.equal(calls.length,0);
 await c.list(true,true);assert.deepEqual(calls[0].slice(0,2),[root+'mine/list',{limit:20,history:true}]);
 await c.open(expense);await c.pay(input,first);await c.reverse(first,'Motivo',second);assert.equal(calls.length,1);
 c.select(auth('fleet.asset.read'));assert.equal(c.state.authority,null);
});
test('the beneficiary and a stale payment get a clear refusal; a lost answer repeats the same operation',async()=>{
 const base=(p)=>p.endsWith('/read')?{...item(),entries:[]}:page();
 for(const [code,text] of [['SELF_APPROVAL',/Outra pessoa/],['CONFLICT',/mudou/]]){
  const {c}=fixture(p=>{if(p.endsWith('/pay'))throw new ApiError('conflict',code);return base(p);});
  await c.list(false,false);await c.open(expense);await c.pay(input,first);
  assert.match(c.state.message,text);assert.equal(c.retryable,false);assert.equal(c.state.detail,null);
 }
 let attempts=0;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/pay')){if(!attempts++)throw new ApiError('unavailable');return {entry_id:b.operation_id,revision:2,replayed:true};}
  const now=attempts?item('2000','3250',2):item();return p.endsWith('/read')?{...now,entries:attempts?[entry(first,'PAYMENT','2000')]:[]}:page([now]);
 });
 await c.list(false,false);await c.open(expense);await c.pay(input,first);assert.ok(c.retryable);await c.retry();
 assert.deepEqual(calls[2][1],calls[3][1]);assert.equal(c.state.detail.paid,'2000');
});
test('changing the company cancels the request and drops every amount',async()=>{
 const late=deferred();
 const {c,calls}=fixture(p=>p.endsWith('/read')?late.promise:page());
 await c.list(false,false);const wait=c.open(expense);
 c.select({...auth(RECORD),organization:{...auth().organization,id:uuid(99)}});late.resolve({...item(),entries:[]});await wait;
 assert.ok(calls.at(-1)[2].aborted);assert.equal(c.state.detail,null);assert.equal(c.state.items.length,0);assert.equal(c.state.total,'');
});
