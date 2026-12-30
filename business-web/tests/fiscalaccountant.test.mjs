import assert from 'node:assert/strict';
import test from 'node:test';
import {compile,uuid} from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {BUCKETS,FiscalAccountant,parseAgeing,parseIncome}=await load('fiscalaccountant');
const {monthSpan}=await load('fiscalvalues');
const {FORMATS,Reports,parameters}=await load('exports');
const {ApiError}=await load('api');
const read='fiscal.ledger.read',cash='fin.payment.record';
const actor={accountId:uuid(1),organization:{id:uuid(2),name:'Empresa de teste',membershipId:uuid(3)},permissions:[read,cash],features:['fiscal']};
const base='/v1/orgs/'+actor.organization.id+'/fiscal/accountant/';
const row=(gross,returned=0,cost=0,patch={})=>({gross_revenue_centavos:String(gross),returned_centavos:String(returned),reversed_centavos:'0',revenue_centavos:String(gross-returned),
  cost_centavos:String(cost),gross_profit_centavos:String(gross-returned-cost),expense_centavos:'10',adjustment_centavos:'-5',result_centavos:String(gross-returned-cost-15),entries:2,...patch});
const total=(gross,returned,cost,n)=>row(gross,returned,cost,{expense_centavos:String(10*n),adjustment_centavos:String(-5*n),result_centavos:String(gross-returned-cost-15*n),entries:2*n});
const income=(patch={})=>({as_of:'2026-12-29T12:00:00.123456Z',from:'2026-11',to:'2026-12',months:[{month:'2026-11',...row(500,0,200)},{month:'2026-12',...row(100,300,-50)}],total:total(600,300,150,2),...patch});
const side=(...amounts)=>({total_centavos:String(amounts.reduce((a,b)=>a+b,0)),buckets:Object.keys(BUCKETS).map((bucket,i)=>({bucket,amount_centavos:String(amounts[i]??0),parts:amounts[i]?1:0}))});
const ageing=(patch={})=>({as_of:'2026-12-29T12:00:00Z',today:'2026-12-29',receivable:side(100,20,0,0,3,7),payable:side(),...patch});
function fixture(reply,who=actor){
  const calls=[],lost=[];
  const c=new FiscalAccountant({privatePost:async(path,body)=>{calls.push([path,body]);return reply(path,body);}},()=>{},m=>lost.push(m));
  c.select(who);
  return {c,calls,lost};
}

test('B-BR-FIS-190 a closed switch hides all five Fiscal exports even with the full rights', async()=>{
  const calls=[];
  const r=new Reports({authenticated:true,privatePost:async path=>{calls.push(path);return {};}},()=>{},()=>{},()=>{});
  const permissions=['rpt.export.run',read,cash,'fiscal.document.read','fiscal.document.export'];
  const kinds=Object.keys(FORMATS).filter(kind=>kind.startsWith('fiscal.'));
  assert.equal(kinds.length,5);
  for(const features of [undefined,[],['agreements']]){
    r.select({...actor,permissions,features});
    assert.deepEqual(kinds.filter(kind=>r.allowed(kind)),[]);
    await r.request('fiscal.open_balance.csv',{},uuid(5));
    assert.deepEqual(calls,[]);
  }
  r.select({...actor,permissions});
  assert.deepEqual(kinds.filter(kind=>r.allowed(kind)),kinds);
});

test('B-BR-FIS-256 a closed Fiscal, another role or a part of the company asks for nothing',async()=>{
  for(const patch of [{features:undefined},{permissions:['fiscal.ledger.manage',cash]},{permissions:[],scoped:[read]},{permissions:undefined}]){
    const {c,calls}=fixture(()=>income(),{...actor,...patch});
    await c.statement('2026-11','2026-12');
    await c.balances();
    assert.equal(c.state.authority,null);
    assert.deepEqual(calls,[]);
  }
  const {c,calls}=fixture(()=>income(),{...actor,permissions:[read]});
  assert.equal(c.cash,false);
  await c.balances();
  assert.deepEqual(calls,[]);
  await c.statement('2026-11','2026-12');
  assert.deepEqual(calls,[[base+'income',{from:'2026-11',to:'2026-12'}]]);
});

test('B-BR-FIS-257 the period has one to twelve whole months',async()=>{
  for(const [from,to,n] of [['2026-12','2026-12',1],['2026-01','2026-12',12],['2026-03','2027-02',12],['2026-01','2027-01',0],['2026-12','2026-11',0],['2026-13','2026-13',0],['','',0],['1999-12','2000-01',0]])
    assert.equal(monthSpan(from,to),n,from+' '+to);
  const {c,calls}=fixture(()=>income());
  await c.statement('2026-12','2026-11');
  assert.match(c.state.message,/1 a 12 meses/);
  assert.deepEqual(calls,[]);
});

test('B-BR-FIS-257 only figures that add up reach the screen',()=>{
  const shown=parseIncome(income(),'2026-11','2026-12');
  assert.equal(shown.total.revenue,300n);
  assert.equal(shown.total.result,120n);
  assert.equal(shown.months[1].revenue,-200n);
  assert.equal(shown.asOf,'2026-12-29T12:00:00.123456Z');
  assert.equal(parseIncome(income({as_of:'1970-01-01T00:00:00Z'}),'2026-11','2026-12').asOf,'');
  const months=income().months;
  for(const patch of [{total:total(600,300,151,2)},{total:{...income().total,entries:5}},{months:[months[0]]},{months:[months[1],months[0]]},{months:[months[0],{...months[1],month:'2027-01'}]},
    {from:'2026-10'},{as_of:''},{org_id:'x'},{months:[months[0],{...months[1],returned_centavos:'0'}]},{months:[months[0],{...months[1],gross_profit_centavos:'0'}]},
    {months:[months[0],{...months[1],note:1}]},{months:[{...months[0],cost_centavos:200},months[1]]}])
    assert.throws(()=>parseIncome(income(patch),'2026-11','2026-12'),{kind:'unavailable'},JSON.stringify(patch).slice(0,80));
});

test('B-BR-FIS-258 the buckets are the whole balance, in their order',()=>{
  const shown=parseAgeing(ageing());
  assert.equal(shown.receivable.total,130n);
  assert.deepEqual(shown.receivable.buckets.map(b=>b.amount),[100n,20n,0n,0n,3n,7n]);
  const good=side(100,20);
  for(const receivable of [{...good,total_centavos:'121'},{...good,buckets:good.buckets.slice(1)},{...good,buckets:[...good.buckets].reverse()},side(100,-20),
    {...good,buckets:good.buckets.map(b=>({...b,parts:1}))},{...good,note:1}])
    assert.throws(()=>parseAgeing(ageing({receivable})),{kind:'unavailable'});
  assert.throws(()=>parseAgeing(ageing({today:'2026-12-32'})),{kind:'unavailable'});
});

test('a refusal of cash names who may read it, and a company change drops the figures',async()=>{
  let refusal='limited';
  const {c}=fixture(path=>{if(path.endsWith('ageing'))throw new ApiError(refusal);return income();});
  await c.statement('2026-11','2026-12');
  assert.equal(c.state.income.months.length,2);
  await c.balances();
  assert.equal(c.state.income.months.length,2);
  refusal='denied';
  await c.balances();
  assert.match(c.state.message,/cargo Financeiro atribuído diretamente/);
  assert.equal(c.state.income,null);
  await c.statement('2026-11','2026-12');
  c.select({...actor,organization:{...actor.organization,id:uuid(9)}});
  assert.equal(c.state.income,null);
});

test('B-BR-FIS-256 and 259 the files take their period and the rights of what they show',()=>{
  const period={from:'2026-01',to:'2026-12'};
  for(const kind of ['fiscal.entries.csv','fiscal.income_statement.csv','fiscal.cash.csv']){
    assert.deepEqual(parameters(kind,period),period);
    for(const fields of [{},{from:'2026-01'},{from:'2026-12',to:'2026-01'},{from:'2025-12',to:'2026-12'},{...period,state:'READY'}])
      assert.throws(()=>parameters(kind,fields),{kind:'invalid'});
  }
  assert.deepEqual(parameters('fiscal.open_balance.csv',{}),{});
  assert.throws(()=>parameters('fiscal.open_balance.csv',period),{kind:'invalid'});
  const offered=permissions=>{const r=new Reports({authenticated:true},()=>{},()=>{},()=>{});r.select({...actor,permissions});return Object.keys(FORMATS).filter(k=>k.startsWith('fiscal.')&&r.allowed(k));};
  assert.deepEqual(offered(['rpt.export.run',read]),['fiscal.entries.csv','fiscal.income_statement.csv']);
  assert.deepEqual(offered(['rpt.export.run',read,cash]),['fiscal.entries.csv','fiscal.income_statement.csv','fiscal.open_balance.csv','fiscal.cash.csv']);
  assert.deepEqual(offered(['rpt.export.run',cash]),[]);
  assert.deepEqual(offered([read,cash]),[]);
});
