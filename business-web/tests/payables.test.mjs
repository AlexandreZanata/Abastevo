import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Payables,sum}=await load('payables');
const org=uuid(1),bill=uuid(2),fuel=uuid(3),toll=uuid(4),station=uuid(8),workshop=uuid(9),asset=uuid(7);
const RECORD='fin.payment.record';
const auth=(...permissions)=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:uuid(6)},permissions});
const root='/v1/orgs/'+org+'/payables/';
const cost=(id=fuel,amount='81240',patch={})=>({expense_id:id,source:'FUELING',category:'FUEL',asset_id:asset,reporting_day:'2026-12-05',amount_centavos:amount,payment_method:'SUPPLIER_ACCOUNT',...patch});
const offered=(id,amount)=>cost(id,amount,{supplier_id:station,supplier_name:'Posto da Serra'});
const record={entry_id:bill,kind:'RECORDED',note:'',recorded_at:'2026-12-06T12:00:00Z'};
const payment=(id,amount,patch={})=>({entry_id:id,kind:'PAYMENT',amount_centavos:amount,paid_on:'2026-12-09',method:'BANK_SLIP',note:'',recorded_at:'2026-12-09T12:00:00Z',...patch});
const undo=(id,of,patch={})=>({...of,entry_id:id,kind:'REVERSAL',reversed_entry_id:of.entry_id,note:'Engano',...patch});
const stop=id=>({entry_id:id,kind:'CANCELLATION',note:'Fornecedor errado',recorded_at:'2026-12-10T12:00:00Z'});
// The balance as the server derives it from the lines and the entries.
function item(entries=[record],lines=[cost()],patch={}){
 let paid=0n;for(const e of entries)if(e.amount_centavos)paid+=e.kind==='PAYMENT'?BigInt(e.amount_centavos):-BigInt(e.amount_centavos);
 const cancelled=entries.at(-1).kind==='CANCELLATION',owed=cancelled?0n:lines.reduce((n,l)=>n+BigInt(l.amount_centavos),0n),left=owed>paid?owed-paid:0n;
 return {payable_id:bill,supplier_id:station,supplier_name:'Posto da Serra',document_number:'NF 4512',due_on:'2026-12-10',overdue:false,
  state:cancelled?'CANCELLED':paid>owed?'OVERPAID':paid===owed?'SETTLED':paid===0n?'OPEN':'PARTIALLY_SETTLED',revision:entries.length,expenses:lines.length,
  owed_centavos:String(owed),paid_centavos:String(paid),remaining_centavos:String(left),supplier_open_centavos:String(left),...patch};
}
const view=(entries=[record],lines=[cost()],patch={})=>({...item(entries,lines),lines,entries,...patch});
const page=(items=[item()],patch={})=>{const open=items.filter(i=>i.remaining_centavos!=='0');return {items,open_records:open.length,open_centavos:sum(open.map(i=>i.remaining_centavos)),overdue_records:0,overdue_centavos:'0',next_cursor:'',data_mode:'SYNTHETIC',...patch};};
const costs=(items,patch={})=>({items,next_cursor:'',data_mode:'SYNTHETIC',...patch});
const names={items:[[station,'Posto da Serra',false],[workshop,'Oficina Central',false],[uuid(10),'Posto Fechado',true]].map(([supplier_id,name,archived])=>({supplier_id,name,kinds:['STATION'],archived})),next_cursor:'',data_mode:'SYNTHETIC'};
function fixture(handler,who=auth(RECORD)){
 const calls=[],lost=[];
 const c=new Payables({async privatePost(p,b,s){if(p.endsWith('/suppliers/names/list'))return names;calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
const served=(entries,lines)=>p=>p.endsWith('/read')?view(entries,lines):page([item(entries,lines)]);
async function opened(handler){const f=fixture(handler);await f.c.list(true);await f.c.open(bill);return f;}

test('payables use exact private routes and refuse adjacent paths',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','expenses/list','create',bill+'/read',bill+'/pay',bill+'/reverse',bill+'/cancel'])await api.privatePost(root+suffix,{});
 for(const suffix of ['','list/','mine/list','expenses','expenses/create','create/x',bill,bill+'/update',bill+'/delete',bill+'/pay?x=1','../reimbursements'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,7);
});
test('a new payable names the expenses and their exact sum and takes the operation as its identifier',async()=>{
 let done=false;
 const lines=[cost(),cost(toll,'9007199254740993',{source:'DIRECT',category:'TOLL',payment_method:undefined})];
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/expenses/list'))return costs([offered(fuel,'81240'),lines[1]]);
  if(p.endsWith('/create')){done=true;return {payable_id:b.operation_id,entry_id:b.operation_id,revision:1,replayed:false};}
  return served([record],lines)(p);
 });
 const input={supplier:station,document:'NF 4512',due:'2026-12-10',costs:[fuel,toll]};
 await c.record(input,bill);assert.equal(calls.length,0);
 await c.start();assert.deepEqual(calls[0].slice(0,2),[root+'expenses/list',{limit:100}]);
 assert.deepEqual([c.state.creating,c.state.costs[0].supplier,c.state.costs[0].declared,c.state.costs[1].declared],[true,'Posto da Serra','Conta no fornecedor','']);
 // An archived supplier is not offered.
 assert.deepEqual(c.state.suppliers.map(s=>s.name),['Posto da Serra','Oficina Central']);
 for(const patch of [{supplier:''},{supplier:uuid(10)},{costs:[]},{costs:[fuel,uuid(99)]},{costs:[fuel,fuel]},{document:'x'.repeat(61)},{document:'a\nb'},{due:'2026-02-30'},{due:'1999-12-31'},{due:'2100-01-01'}])await c.record({...input,...patch},bill);
 assert.equal(calls.length,1);
 await c.record(input,bill);assert.ok(done);
 assert.deepEqual(calls[1].slice(0,2),[root+'create',{schema_version:1,operation_id:bill,supplier_id:station,expense_ids:[fuel,toll],amount_centavos:'9007199254822233',document_number:'NF 4512',due_on:'2026-12-10'}]);
 assert.deepEqual([c.state.creating,c.state.detail.owed,c.state.detail.paid,c.state.message],[false,'9007199254822233','0','Conta registrada. Nenhum pagamento foi feito.']);
});
test('the expenses shown can be the ones on account or of the chosen supplier',async()=>{
 const {c,calls}=fixture((p,b)=>costs([offered(b.cursor?toll:fuel,'100')],{next_cursor:b.cursor?'':'next'}));
 await c.start('SUPPLIER','');assert.equal(calls.length,0);assert.match(c.state.message,/Escolha o fornecedor/);
 await c.start('ACCOUNT');await c.start('ACCOUNT','',true);
 assert.deepEqual(calls.map(x=>x[1]),[{limit:100,on_account:true},{limit:100,cursor:'next',on_account:true}]);
 assert.deepEqual([c.state.costs.length,c.state.more],[2,'']);
 await c.start('SUPPLIER',station);assert.deepEqual(calls[2][1],{limit:100,supplier_id:station});assert.equal(c.state.costs.length,1);
});
test('payments, reversals and cancellation send what was seen and refuse what does not fit',async()=>{
 let now=[record];
 const {c,calls}=await opened((p,b)=>{
  const next={pay:()=>payment(b.operation_id,b.amount_centavos),reverse:()=>undo(b.operation_id,now[1]),cancel:()=>stop(b.operation_id)}[p.split('/').at(-1)];
  if(next){now=[...now,next()];return {payable_id:bill,entry_id:b.operation_id,revision:now.length,replayed:false};}
  return served(now)(p);
 });
 const input={amount:'500,00',day:'2026-12-09',method:'BANK_SLIP',note:''};
 for(const patch of [{amount:'812,41'},{amount:'0'},{amount:'-1'},{amount:'1,005'},{day:'2026-12-04'},{day:'2026-02-30'},{method:'PAYROLL'},{method:''},{note:'x'.repeat(281)}])await c.pay({...input,...patch},uuid(20));
 assert.equal(calls.length,2);assert.match(c.state.message,/não pode superar/);assert.equal(c.cancellable,true);
 await c.pay(input,uuid(20));
 assert.deepEqual(calls[2].slice(0,2),[root+bill+'/pay',{schema_version:1,operation_id:uuid(20),revision:1,amount_centavos:'50000',paid_on:'2026-12-09',method:'BANK_SLIP'}]);
 assert.deepEqual([c.state.detail.state,c.state.detail.left,c.cancellable],['PARTIALLY_SETTLED','31240',false]);
 let before=calls.length;
 await c.cancel('Motivo',uuid(21));await c.reverse(bill,'Motivo',uuid(21));await c.reverse(uuid(20),'',uuid(21));assert.equal(calls.length,before);
 await c.reverse(uuid(20),'Engano',uuid(21));
 assert.deepEqual(calls[before][1],{schema_version:1,operation_id:uuid(21),revision:2,entry_id:uuid(20),reason:'Engano'});
 assert.deepEqual([c.state.detail.state,c.state.detail.paid,c.state.detail.entries.map(e=>e.open)],['OPEN','0',[false,false,false]]);
 before=calls.length;await c.cancel('',uuid(22));assert.equal(calls.length,before);
 await c.cancel('Fornecedor errado',uuid(22));
 assert.deepEqual(calls[before].slice(0,2),[root+bill+'/cancel',{schema_version:1,operation_id:uuid(22),revision:3,reason:'Fornecedor errado'}]);
 assert.deepEqual([c.state.detail.state,c.state.detail.owed,c.cancellable],['CANCELLED','0',false]);
});
test('a balance, state, history or line that does not add up is never shown',async()=>{
 for(const patch of [{remaining_centavos:'1'},{state:'SETTLED'},{state:'PAID'},{owed_centavos:'081240'},{supplier_open_centavos:'81239'},{revision:0},{expenses:0},{supplier_name:''},{document_number:'a\nb'},{due_on:'2026-02-30'},{overdue:1},{overdue:true,due_on:''}]){
  const {c}=fixture(()=>page([{...item(),...patch}],{open_centavos:'81240',open_records:1}));await c.list(false);assert.equal(c.state.items.length,0,JSON.stringify(patch));
 }
 for(const patch of [{overdue_records:2},{overdue_centavos:'81241'},{open_records:-1},{next_cursor:7}]){
  const {c}=fixture(()=>page(undefined,patch));await c.list(false);assert.equal(c.state.items.length,0,JSON.stringify(patch));
 }
 {const {c}=fixture(()=>page([item([record,payment(uuid(20),'81240')])]));await c.list(false);assert.equal(c.state.items.length,0,'a paid one in the open list');}
 {const {c}=fixture(()=>page());await c.list(false,workshop);assert.equal(c.state.items.length,0,'another supplier in the filter');}
 const paid=payment(uuid(20),'500'),undone=undo(uuid(21),paid);
 for(const [name,entries,lines,facts] of [['missing entry',[record],[cost()],{revision:2}],['missing line',[record],[cost()],{expenses:2}],['lines of another sum',[record],[cost(fuel,'81239')],{owed_centavos:'81240',remaining_centavos:'81240',supplier_open_centavos:'81240'}],
  ['no record',[paid],[cost()],{}],['foreign record',[{...record,entry_id:uuid(99)}],[cost()],{}],['reversal of nothing',[record,undone],[cost()],{paid_centavos:'0',state:'OPEN',remaining_centavos:'81240',supplier_open_centavos:'81240'}],
  ['reversal of another amount',[record,paid,undo(uuid(21),paid,{amount_centavos:'1'})],[cost()],{}],['undone twice',[record,paid,undone,undo(uuid(22),paid)],[cost()],{paid_centavos:'0',state:'OPEN',remaining_centavos:'81240'}],
  ['cancelled in the middle',[record,stop(uuid(23)),paid],[cost()],{}],['unknown means',[record,{...paid,method:'PAYROLL'}],[cost()],{}],['amount in a cancellation',[record,{...stop(uuid(23)),amount_centavos:'1'}],[cost()],{}],
  ['the same line twice',[record],[cost(),cost()],{}],['declared means of a direct expense',[record],[cost(fuel,'81240',{source:'DIRECT'})],{}],['unknown category',[record],[cost(fuel,'81240',{category:''})],{}]]){
  const {c}=fixture(p=>p.endsWith('/read')?view(entries,lines,facts):page());
  await c.list(false);await c.open(bill);assert.equal(c.state.detail,null,name);
 }
});
test('a lower cost reads as paid above and an empty one never reads as paid',async()=>{
 {const {c}=await opened(served([record,payment(uuid(20),'81240')],[cost(fuel,'71505')]));
 assert.deepEqual([c.state.detail.state,c.state.detail.over,c.state.detail.left],['OVERPAID','9735','0']);}
 const {c}=await opened(served([record],[cost(fuel,'0')]));
 assert.deepEqual([c.state.detail.state,c.cancellable],['NOTHING',true]);
});
test('only who records payments sees the panel and a suspended company changes nothing',async()=>{
 const {c,calls}=fixture(()=>page());
 for(const other of ['exp.expense.read','exp.expense.review','fleet.supplier.manage','org.audit.read']){c.select(auth(other));assert.equal(c.state.authority,null,other);}
 c.select({...auth(RECORD),organization:{...auth().organization,state:'SUSPENDED'}});await c.start();assert.equal(calls.length,0);
 await c.list(false);await c.record({supplier:station,document:'',due:'',costs:[fuel]},bill);await c.cancel('Motivo',uuid(20));assert.equal(calls.length,1);
});
test('a stale balance gets a clear refusal and a lost answer repeats the same operation',async()=>{
 {const {c}=await opened(p=>{if(p.endsWith('/pay'))throw new ApiError('conflict','CONFLICT');return served([record])(p);});
 await c.pay({amount:'1,00',day:'2026-12-09',method:'PIX',note:''},uuid(20));
 assert.match(c.state.message,/mudou/);assert.deepEqual([c.retryable,c.state.detail],[false,null]);}
 let attempts=0;
 const {c,calls}=await opened((p,b)=>{
  if(p.endsWith('/pay')){if(!attempts++)throw new ApiError('unavailable');return {payable_id:bill,entry_id:b.operation_id,revision:2,replayed:true};}
  return served(attempts?[record,payment(uuid(20),'100')]:[record])(p);
 });
 await c.pay({amount:'1,00',day:'2026-12-09',method:'BANK_SLIP',note:''},uuid(20));assert.ok(c.retryable);await c.retry();
 assert.deepEqual(calls[2][1],calls[3][1]);assert.equal(c.state.detail.paid,'100');
});
test('changing the company cancels the request and drops every amount',async()=>{
 const late=deferred();
 const {c,calls}=fixture(p=>p.endsWith('/read')?late.promise:page());
 await c.list(false);const wait=c.open(bill);
 c.select({...auth(RECORD),organization:{...auth().organization,id:uuid(99)}});late.resolve(view());await wait;
 assert.ok(calls.at(-1)[2].aborted);assert.deepEqual([c.state.detail,c.state.items.length,c.state.total,c.state.suppliers.length],[null,0,'',0]);
});
