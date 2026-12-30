import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Advances,most}=await load('advances');
const {Reimbursements}=await load('reimbursements');
const org=uuid(1),given=uuid(2),toll=uuid(3),other=uuid(4),person=uuid(8);
const RECORD='fin.payment.record',OWN='exp.expense.read',PEOPLE='idn.employee.read';
const auth=(...permissions)=>({accountId:uuid(5),organization:{id:org,name:'Empresa A',membershipId:uuid(6)},permissions});
const root='/v1/orgs/'+org+'/advances/';
// A small ledger as the server derives it: every fact follows from the entries.
const movement=(id,kind,amount,extra={})=>({entry_id:id,kind,part:kind,amount_centavos:amount,happened_on:'2026-12-10',...(kind==='SETTLEMENT'?{expense_id:toll,category:'TOLL',reporting_day:'2026-12-11'}:{method:'PIX'}),note:kind==='GIVEN'?'Viagem a Santos':'',recorded_at:'2026-12-10T12:00:00Z',...extra});
const undo=(id,of,extra={})=>({...of,entry_id:id,kind:'REVERSAL',reversed_entry_id:of.entry_id,note:'Engano',...extra});
const start=movement(given,'GIVEN','50000'),settled=movement(uuid(20),'SETTLEMENT','3250'),returned=movement(uuid(21),'RETURN','46750',{method:'CASH'});
function item(entries=[start],patch={}){
 const sums={GIVEN:0n,SETTLEMENT:0n,RETURN:0n};
 for(const e of entries)sums[e.part]+=e.kind==='REVERSAL'?-BigInt(e.amount_centavos):BigInt(e.amount_centavos);
 const open=sums.GIVEN-sums.SETTLEMENT-sums.RETURN;
 return {advance_id:given,employee_id:person,employee_name:'Pessoa sintética',given_on:'2026-12-10',state:sums.GIVEN===0n?'CANCELLED':open===0n?'ACCOUNTED':open===sums.GIVEN?'PAID':'PARTIALLY_ACCOUNTED',revision:entries.length,
  given_centavos:String(sums.GIVEN),settled_centavos:String(sums.SETTLEMENT),returned_centavos:String(sums.RETURN),open_centavos:String(open),employee_open_centavos:String(open),...patch};
}
const cost=(patch={})=>({expense_id:toll,category:'TOLL',reporting_day:'2026-12-11',remaining_centavos:'3250',revision:1,...patch});
const view=(entries=[start],costs=[cost()],patch={})=>({...item(entries),entries,costs,more_costs:false,...patch});
const page=(items=[item()],patch={})=>({items,open_records:items.length,open_centavos:String(items.reduce((n,i)=>n+BigInt(i.open_centavos),0n)),next_cursor:'',data_mode:'SYNTHETIC',...patch});
const employee={id:person,state:'ACTIVE',access_state:'ACTIVE',profile_revision:1,display_name:'Pessoa sintética',registration_number:'001',home_unit_id:'',work_email:'',work_phone:'',job_title:''};
const giving={employee:person,amount:'500,00',day:'2026-12-10',method:'PIX',reason:'Viagem a Santos'};
function fixture(handler,who=auth(RECORD,OWN,PEOPLE)){
 const calls=[],lost=[];
 const c=new Advances({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
const served=(entries,costs)=>p=>p.endsWith('/read')?view(entries,costs):page([item(entries)]);
async function opened(handler,who){const f=fixture(handler,who);await f.c.list(false,true);await f.c.open(given);return f;}

test('advances use exact private routes and refuse adjacent paths',async()=>{
 const calls=[];
 const api=new CompanyApi(async p=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','mine/list','give',given+'/read',given+'/settle',given+'/decline',given+'/return',given+'/reverse'])await api.privatePost(root+suffix,{});
 for(const suffix of ['','list/','mine','mine/give','give/x',given,given+'/pay',given+'/give',given+'/settle?x=1','../reimbursements'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,8);
});
test('a settlement sends exact cents with both revisions and shows the confirmed balance',async()=>{
 let done=false;
 const {c,calls}=await opened((p,b)=>{
  if(p.endsWith('/settle')){done=true;return {advance_id:given,entry_id:b.operation_id,revision:2,replayed:false};}
  return served(done?[start,settled]:[start],done?[]:[cost()])(p);
 });
 for(const [id,sum,note] of [[other,'1,00',''],['','1,00',''],[toll,'32,51',''],[toll,'0',''],[toll,'-1',''],[toll,'1,005',''],[toll,'1,00','a\nb']])await c.settle(id,sum,note,uuid(20));
 assert.equal(calls.length,2);assert.match(c.state.message,/não pode superar/);
 await c.settle(toll,'32,50','',uuid(20));
 assert.deepEqual(calls[2].slice(0,2),[root+given+'/settle',{schema_version:1,operation_id:uuid(20),revision:1,expense_id:toll,expense_revision:1,amount_centavos:'3250'}]);
 assert.deepEqual([c.state.detail.state,c.state.detail.settled,c.state.detail.open,c.state.written],['PARTIALLY_ACCOUNTED','3250','46750',uuid(20)]);
 // The giving is in use now: only the settlement can be undone.
 assert.deepEqual(c.state.detail.entries.map(e=>e.open),[false,true]);
});
test('no settlement exceeds the advance either',async()=>{
 const small=movement(given,'GIVEN','1000');
 const {c,calls}=await opened(served([small],[cost()]));
 await c.settle(toll,'10,01','',uuid(20));assert.equal(calls.length,2);
 assert.equal(most('1000','3250'),'1000');assert.equal(most('50000','3250'),'3250');assert.equal(most('9007199254740993','9007199254740992'),'9007199254740992');
});
test('a return and a reversal send what was seen and refuse what does not fit',async()=>{
 let now=[start,settled];
 const {c,calls}=await opened((p,b)=>{
  if(p.endsWith('/return')){now=[...now,{...returned,entry_id:b.operation_id}];return {advance_id:given,entry_id:b.operation_id,revision:3,replayed:false};}
  if(p.endsWith('/reverse')){now=[...now,undo(b.operation_id,now[2])];return {advance_id:given,entry_id:b.operation_id,revision:4,replayed:false};}
  return served(now,[])(p);
 });
 const back={amount:'467,50',day:'2026-12-10',method:'CASH',note:''};
 for(const patch of [{amount:'467,51'},{amount:'0'},{day:'2026-12-09'},{day:'2026-02-30'},{method:'CARD'},{note:'x'.repeat(281)}])await c.giveBack({...back,...patch},uuid(21));
 assert.equal(calls.length,2);
 await c.giveBack(back,uuid(21));
 assert.deepEqual(calls[2][1],{schema_version:1,operation_id:uuid(21),revision:2,amount_centavos:'46750',returned_on:'2026-12-10',method:'CASH'});
 assert.equal(c.state.detail.state,'ACCOUNTED');
 const before=calls.length;
 await c.reverse(uuid(21),'',uuid(22));await c.reverse(given,'Engano',uuid(22));await c.reverse(uuid(99),'Engano',uuid(22));assert.equal(calls.length,before);
 await c.reverse(uuid(21),'Engano',uuid(22));
 assert.deepEqual(calls[before][1],{schema_version:1,operation_id:uuid(22),revision:3,entry_id:uuid(21),reason:'Engano'});
 assert.deepEqual([c.state.detail.returned,c.state.detail.open],['0','46750']);
 assert.equal(c.state.detail.entries[3].title,'Estorno da devolução');
});
test('an advance is given only to a listed person and takes the operation as its identifier',async()=>{
 let done=false;
 const {c,calls}=fixture((p,b)=>{
  if(p.endsWith('/employees/list'))return {items:[employee],next_cursor:''};
  if(p.endsWith('/give')){done=true;return {advance_id:b.operation_id,entry_id:b.operation_id,revision:1,replayed:false};}
  return served([start],[])(p);
 });
 await c.give(giving,given);assert.equal(calls.length,0);
 await c.people();assert.equal(c.state.giving,true,c.state.message);
 for(const patch of [{employee:other},{employee:''},{amount:'0'},{amount:'1.000,00'},{day:'2026-13-01'},{method:''},{reason:''}])await c.give({...giving,...patch},given);
 assert.equal(calls.length,1);
 await c.give(giving,given);assert.ok(done);
 assert.deepEqual(calls[1].slice(0,2),[root+'give',{schema_version:1,operation_id:given,employee_id:person,amount_centavos:'50000',given_on:'2026-12-10',method:'PIX',reason:'Viagem a Santos'}]);
 assert.equal(c.state.giving,false);assert.equal(c.state.detail.open,'50000');
});
test('a balance, state, history or cost that does not add up is never shown',async()=>{
 for(const patch of [{open_centavos:'49999'},{settled_centavos:'1'},{state:'ACCOUNTED'},{given_centavos:'050000'},{employee_open_centavos:'49999'},{revision:0},{employee_name:7},{advance_id:'x'},{entries:[start]}]){
  const {c}=fixture(()=>page([{...item(),...patch}],{open_centavos:'50000'}));await c.list(false,false);assert.equal(c.state.items.length,0,JSON.stringify(patch));
 }
 {const {c}=fixture(()=>page([item([start,settled,returned])]));await c.list(false,false);assert.equal(c.state.items.length,0,'an accounted one in the open list');}
 const twice=[start,returned,undo(uuid(30),returned)];
 for(const [name,entries,facts] of [['missing entry',[start],{revision:2}],['another sum',[movement(given,'GIVEN','49999')],{}],['foreign giving',[movement(other,'GIVEN','50000')],{}],
  ['means of a settlement',[start,{...settled,method:'OTHER'}],{}],['settlement without its cost',[start,{...settled,expense_id:undefined}],{}],['unknown means',[{...start,method:'CARD'}],{}],['no reason',[{...start,note:''}],{}],
  ['reversal of nothing',[start,undo(uuid(30),returned)],{}],['reversal of another amount',[start,returned,undo(uuid(30),returned,{amount_centavos:'1'})],{}],['undone twice',[...twice,undo(uuid(31),returned)],{}]]){
  const {c}=fixture(p=>p.endsWith('/read')?{...item(name==='another sum'||name==='missing entry'?[start]:entries),entries,costs:[],more_costs:false,...facts}:page());
  await c.list(false,false);await c.open(given);assert.equal(c.state.detail,null,name);
 }
 for(const costs of [[cost({remaining_centavos:'0'})],[cost({category:''})],[cost({revision:0})],[cost(),cost()],null]){
  const {c}=await opened(p=>p.endsWith('/read')?view([start],costs):page());assert.equal(c.state.detail,null,JSON.stringify(costs));
 }
 const {c}=await opened(served([start,undo(uuid(30),start)],[]));assert.equal(c.state.detail.state,'CANCELLED');assert.ok(c.state.detail.entries.every(e=>!e.open));
});
test('an employee reads the own history and cannot open or change anything',async()=>{
 const {c,calls}=fixture(()=>page([{...item([start,settled]),entries:[start,settled]}]),auth(OWN));
 await c.list(false,false);await c.people();assert.equal(calls.length,0);
 await c.list(true,true);assert.deepEqual(calls[0].slice(0,2),[root+'mine/list',{limit:20,history:true}]);
 assert.equal(c.state.items[0].entries[1].cost,'Pedágio de 11/12/2026');assert.equal(c.state.items[0].entries[1].method,'');
 await c.open(given);await c.settle(toll,'1,00','',uuid(20));await c.reverse(uuid(20),'Motivo',uuid(22));assert.equal(calls.length,1);
 {const {c}=fixture(()=>page());await c.list(true,true);assert.equal(c.state.items.length,0,'own list without its entries');}
 c.select(auth('fleet.asset.read'));assert.equal(c.state.authority,null);
});
test('the beneficiary and a stale balance get a clear refusal; a lost answer repeats the same operation',async()=>{
 for(const [code,text] of [['SELF_APPROVAL',/Outra pessoa/],['CONFLICT',/mudou/]]){
  const {c}=await opened(p=>{if(p.endsWith('/settle'))throw new ApiError('conflict',code);return served([start],[cost()])(p);});
  await c.settle(toll,'1,00','',uuid(20));
  assert.match(c.state.message,text);assert.equal(c.retryable,false);assert.equal(c.state.detail,null);
 }
 let attempts=0;
 const {c,calls}=await opened((p,b)=>{
  if(p.endsWith('/settle')){if(!attempts++)throw new ApiError('unavailable');return {advance_id:given,entry_id:b.operation_id,revision:2,replayed:true};}
  return served(attempts?[start,settled]:[start],[cost()])(p);
 });
 await c.settle(toll,'32,50','',uuid(20));assert.ok(c.retryable);await c.retry();
 assert.deepEqual(calls[2][1],calls[3][1]);assert.equal(c.state.detail.settled,'3250');
});
test('changing the company cancels the request and drops every amount',async()=>{
 const late=deferred();
 const {c,calls}=fixture(p=>p.endsWith('/read')?late.promise:page());
 await c.list(false,false);const wait=c.open(given);
 c.select({...auth(RECORD),organization:{...auth().organization,id:uuid(99)}});late.resolve(view());await wait;
 assert.ok(calls.at(-1)[2].aborted);assert.equal(c.state.detail,null);assert.equal(c.state.items.length,0);assert.equal(c.state.total,'');
});
test('a reimbursement paid by an advance names it instead of the means',async()=>{
 const owed={expense_id:toll,source:'DIRECT',category:'TOLL',asset_id:uuid(7),reporting_day:'2026-12-11',employee_id:person,employee_name:'Pessoa sintética',state:'SETTLED',revision:2,due_centavos:'3250',paid_centavos:'3250',remaining_centavos:'0'};
 const paid={entry_id:uuid(20),kind:'PAYMENT',amount_centavos:'3250',paid_on:'2026-12-12',method:'OTHER',note:'',recorded_at:'2026-12-12T12:00:00Z'};
 for(const [advance_id,means] of [[given,'Adiantamento'],[undefined,'Outro meio'],['x',null]]){
  const c=new Reimbursements({privatePost:async p=>p.endsWith('/read')?{...owed,entries:[{...paid,...(advance_id&&{advance_id})}]}:{items:[owed],open_records:0,open_centavos:'0',next_cursor:'',data_mode:'SYNTHETIC'}},()=>{},()=>{});
  c.select(auth(RECORD));await c.list(false,true);await c.open(toll);assert.equal(c.state.detail?.entries[0].means??null,means);
 }
});

test('finance accepts only the exact amount and revisions of a live employee proposal', async()=>{
 const offer={proposal_id:uuid(78),expense_id:toll,advance_revision:1,expense_revision:1,amount_centavos:'1250',state:'PENDING'};
 const operation=uuid(94);
 const {c,calls}=await opened(p=>p.endsWith('/read')?view([start],[cost()],{proposals:[offer]}):p.endsWith('/settle')?
   {advance_id:given,revision:2,entry_id:operation,replayed:false}:page());
 await c.decide(offer.proposal_id,true,operation);
 assert.deepEqual(calls.find(([p])=>p.endsWith('/settle'))[1],{schema_version:1,operation_id:operation,revision:1,
   proposal_id:offer.proposal_id,expense_id:toll,expense_revision:1,amount_centavos:'1250'});
 const stale=await opened(p=>p.endsWith('/read')?view([start],[cost()],{proposals:[{...offer,state:'STALE'}]}):page());
 await stale.c.decide(offer.proposal_id,false,uuid(95));
 assert.equal(stale.calls.length,2);
});
