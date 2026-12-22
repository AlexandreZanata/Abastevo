import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';
const {load,cleanup}=compile();process.on('exit',cleanup);
const {CompanyApi,ApiError}=await load('api');
const {Budgets}=await load('budgets');
const org=uuid(1), target=uuid(2), operation=uuid(3);
const permission='budg.budget.manage', scope='org.settings.read';
const auth={accountId:uuid(4),organization:{id:org,name:'Empresa A',membershipId:uuid(5)},permissions:[permission,scope]};
const base='/v1/orgs/'+org+'/',root=base+'budgets/lines/';
const input={start:'2026-10-01',end:'2026-11-01',category:'FUEL',limit:'1200,35'};
const mode={data_mode:'SYNTHETIC'};
const row={line_id:operation,period_start:input.start,period_end:input.end,dimension:'ORGANIZATION',category:'FUEL',
  limit_centavos:'120035',consumed_centavos:'48000',pending_centavos:'72035',held_centavos:'0',available_centavos:'72035',over_committed:false};
const line=(v=row)=>({...mode,lines:[v],next_cursor:''});
const ack={...mode,line_id:operation,replayed:false};
function fixture(handler,who=auth){
 const calls=[],lost=[];
 const c=new Budgets({privatePost(p,b,s){calls.push([p,b,s]);return handler(p,b,s);}},()=>{},message=>lost.push(message));
 c.select(who);return {c,calls,lost};
}
test('budget list and create use exact private routes and refuse adjacent paths',async()=>{
 const calls=[];
 const api=new CompanyApi(async(p)=>{
  if(p.endsWith('/session/read'))return json({},401);
  if(p.endsWith('/keys/login'))return json({account:{account_id:uuid(3)},session:{family_id:uuid(65),access_token:'exchange'}});
  if(p.endsWith('/session/login'))return json({account_id:uuid(3),authenticated_at:'2026-10-10T23:10:00Z',expires_at:'2099-01-01T00:00:00Z',csrf_token:'abv_company_csrf_'+'b'.repeat(64)});
  calls.push(p);return json({});
 });
 await api.signIn('synthetic');
 for(const suffix of ['list','create'])await api.privatePost(root+suffix,{});
 for(const suffix of ['list?all','create/','change','approve','../create','hold'])await assert.rejects(api.privatePost(root+suffix,{}),{kind:'denied'});
 assert.equal(calls.length,2);
});
test('budget limits use exact cents, exclusive end and known categories, including a zero limit',async()=>{
 const {c,calls}=fixture(p=>p.endsWith('/create')?ack:line());
 for(const patch of [{limit:'100.005'},{limit:'-1'},{limit:'10.000,00'},{limit:'10000000000,01'},{start:'2026-02-29'},{end:input.start},{category:'UNSUPPORTED'},{target}])
   await c.create({...input,...patch},operation);
 assert.equal(calls.length,0);
 await c.create(input,operation);
 assert.deepEqual(calls[0].slice(0,2),[root+'create',{schema_version:1,operation_id:operation,period_start:input.start,period_end:input.end,category:'FUEL',dimension:'ORGANIZATION',limit_centavos:'120035'}]);
 assert.equal(c.state.lines[0].available,'72035');
 await c.create({...input,limit:'0',category:''},operation);assert.equal(calls[2][1].limit_centavos,'0');assert.ok(!('category' in calls[2][1]));
});
test('pending costs never consume capacity; invalid aggregates, target shapes and overcommit flags fail closed',async()=>{
 for(const patch of [{available_centavos:'0'},{limit_centavos:'0120035'},{consumed_centavos:-4},{over_committed:true},
   {dimension:'EMPLOYEE'},{target_id:target},{dimension:'INVALID'},{period_end:input.start},{held_centavos:'1'}]){
  const {c}=fixture(()=>line({...row,...patch}));await c.list();assert.equal(c.state.lines.length,0);
 }
 const {c}=fixture(()=>line({...row,consumed_centavos:'120036',available_centavos:'-1',over_committed:true}));
 await c.list();assert.equal(c.state.lines[0].available,'-1');
});
test('permission hints limit dimensions, choices are authorized, named and bound to the active selection',async()=>{
 const {c,calls}=fixture(p=>p.endsWith('settings/places/list')?{items:[{id:target,name:'Unidade',code:'ABC'}],next_cursor:''}:p.endsWith('create')?ack:line({...row,dimension:'UNIT',target_id:target}));
 await c.choose('EMPLOYEE');await c.choose('ASSET');assert.equal(calls.length,0);
 await c.choose('UNIT');assert.equal(c.state.choices[0].name,'Unidade · ABC');assert.equal(calls[0][1].kind,'UNIT');
 await c.create({...input,target:uuid(55)},operation);assert.equal(calls.length,1);
 await c.create({...input,target},operation);assert.equal(calls[1][1].target_id,target);assert.equal(calls[1][1].dimension,'UNIT');
 await c.choose('ORGANIZATION');assert.equal(c.state.choices.length,0);
 c.select({...auth,permissions:[scope]});await c.list();await c.choose('UNIT');await c.create(input,operation);assert.equal(calls.length,3);
});
test('lost acknowledgement reuses the operation, cursor pagination and authority changes never mix company data',async()=>{
 let writes=0;const late=deferred();
 const {c,calls}=fixture((p,b)=>{if(p.endsWith('list'))return b.cursor?late.promise:{...line(),next_cursor:'cursor'};
  if(!writes++)throw new ApiError('unavailable');return {...ack,replayed:true}});
 await c.create(input,operation);assert.ok(c.retryable);await c.retry();assert.deepEqual(calls[0][1],calls[1][1]);
 const wait=c.list(true);assert.equal(calls.at(-1)[1].cursor,'cursor');
 c.select({...auth,organization:{...auth.organization,id:uuid(99)}});late.resolve(line({...row,line_id:uuid(7)}));await wait;
 assert.equal(c.state.lines.length,0);assert.ok(calls.at(-1)[2].aborted);
});

test('a budget refusal leaves the expense in review without disclosing a line or retrying a decision', async () => {
  const {ExpenseReviews} = await load('expensereviews');
  const id = target, calls = [];
  const values={category:'PARKING',payer:'EMPLOYEE',paid_centavos:'1001',company_centavos:'1001',revision:1};
  const stamp={recorded_at:'2026-11-23T12:00:00Z',reason:''};
  const history=[{...values,...stamp,sequence:1,kind:'SUBMIT',state:'SUBMITTED'},{...values,...stamp,sequence:2,kind:'OPEN',state:'IN_REVIEW'}];
  const c = new ExpenseReviews({async privatePost(tail){
    calls.push(tail);
    if(tail.endsWith('/decide')) throw new ApiError('conflict','BUDGET_EXCEEDED');
    return {...history[1],expense_id:id,asset_id:uuid(23),reporting_day:'2026-11-23',history,attachments:[]};
  }},()=>{},()=>{});
  c.select({...auth,permissions:['exp.expense.review']});
  await c.open(id); await c.decide('APPROVE', ''); await c.retry();
  assert.equal(calls.length, 2);
  assert.equal(c.state.detail.review, 'IN_REVIEW');
  assert.match(c.state.message, /saldo insuficiente no orçamento/i);
  assert.doesNotMatch(c.state.message,/R\$|[0-9]/);
});
