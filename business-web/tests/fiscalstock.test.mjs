import assert from 'node:assert/strict';
import test from 'node:test';
import {compile,deferred,uuid} from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {Fiscal}=await load('fiscal');
const {ApiError}=await load('api');
const role='fiscal.ledger.manage';
const actor={accountId:uuid(1),organization:{id:uuid(2),name:'Empresa de teste',membershipId:uuid(3)},permissions:[role]};
const base='/v1/orgs/'+actor.organization.id+'/fiscal/', sku='MESA-01', unit='UN';
const at='2026-12-23T01:10:00Z', day='2026-12-22';
function move(revision,kind,q,v,quantity,value,revenue=0,cost=0,expense=0,adjustment=0,source=0){
  return {revision,kind,operation_id:uuid(100+revision),original_id:source?uuid(100+source):'',reporting_day:day,recorded_at:at,
    quantity_delta_milli:q,value_delta_centavos:v,quantity_after_milli:quantity,value_after_centavos:value,
    revenue_centavos:revenue,cost_centavos:cost,expense_centavos:expense,adjustment_centavos:adjustment};
}
const first=move(1,'PURCHASE',2000,201,2000,201);
const sale=move(2,'SALE',-1000,-101,1000,100,800,101);
const restock=move(3,'PURCHASE',1000,500,2000,600);
const returned=move(100,'RETURN',1000,101,3000,701,-800,-101,0,0,2);
const count=move(101,'COUNT',0,0,3000,701);
function page(movements,revision,next_cursor=''){
  const last=movements.at(-1),newest=movements[0];
  return {sku,unit,revision,opening_quantity_milli:last.quantity_after_milli-last.quantity_delta_milli,
    opening_value_centavos:last.value_after_centavos-last.value_delta_centavos,
    closing_quantity_milli:newest.quantity_after_milli,closing_value_centavos:newest.value_after_centavos,
    movements,more:!!next_cursor,next_cursor};
}
const unchanged=Array.from({length:96},(_,i)=>move(99-i,'COUNT',0,0,2000,600));
const recent=page([count,returned,...unchanged.slice(0,48)],101,'from-fifty-one');
const middle=page([...unchanged.slice(48),restock,sale],101,'from-one'), end=page([first],101);
const withRow=(p,i,patch)=>p.movements.map((row,n)=>n===i?{...row,...patch}:row);
const pages=[recent,middle,end];
function entry({reporting_day,revision,quantity_after_milli,value_after_centavos,...fields}){return {...fields,sku,unit};}
function overview(head=recent,entries=[count,returned,restock,sale,first].map(entry)){
  return {items:[{sku,unit,revision:head.revision,quantity_milli:head.closing_quantity_milli,value_centavos:head.closing_value_centavos}],
    entries,drafts:[],more:false,next_cursor:'',billing:{state:'UNPAID',can_write:false,sales:false,plan:'',portal_url:''}};
}
async function fixture(responses=pages,view=overview(),who=actor){
  const calls=[],lost=[];
  const c=new Fiscal({async privatePost(path,body,signal){
    if(path===base+'overview/read')return view;
    if(path===base+'products/read')return {sku,unit,status:'MISSING',revision:0,issuance:'BLOCKED'};
    calls.push({path,body,signal});
    const reply=responses[calls.length-1];
    return typeof reply==='function'?reply():reply;
  }},()=>{},m=>lost.push(m),()=>assert.fail('no navigation'));
  c.select(who);
  await c.load();
  return {c,calls,lost};
}

test('B-BR-FIS-033 reads a fixed SKU revision without a subscription and rechecks each return page',async()=>{
  const {c,calls}=await fixture([...pages,{...middle,next_cursor:'fresh-one'},recent]);
  for(const bad of ['',sku.toLowerCase(),'UNKNOWN','../sku',{},null])await c.stockOpen(bad);
  await c.stockOlder();
  await c.stockNewer();
  assert.deepEqual(calls,[]);
  await c.stockOpen(sku);
  assert.equal(c.state.stock.movements[1].original,sale.operation_id);
  assert.equal(c.state.stock.movements[0].day,day);
  assert.deepEqual(c.state.stock.opening,{quantity:2000,value:600});
  assert.doesNotMatch(JSON.stringify(c.state.stock),/from-fifty-one|portal_url|billing/);
  assert.equal(c.writable,false);
  await c.stockOlder();
  assert.equal(c.state.stock.index,1);
  assert.equal(c.state.stock.movements.at(-1).cost,101);
  await c.stockOlder();
  await c.stockOlder();
  assert.deepEqual(c.state.stock.opening,{quantity:0,value:0});
  await c.stockNewer();
  await c.stockNewer();
  await c.stockNewer();
  assert.equal(c.state.stock.index,0);
  assert.deepEqual(calls.map(v=>v.body),['','from-fifty-one','from-one','from-fifty-one',''].map(cursor=>
    ({sku,revision:101,...(cursor&&{cursor})})));
  assert.ok(calls.every(v=>v.path===base+'stock/history'));
  c.closeStock();
  assert.equal(c.state.stock,null);
  assert.equal(c.state.stockItem,null);
  await c.stockOlder();
  assert.equal(calls.length,5);
});

test('zero carrying amount, zero count, count surplus, shortage, withdrawal and reversal remain distinct',async()=>{
  const rows=[move(7,'REVERSAL',1000,0,1000,0,0,0,0,0,6),move(6,'WITHDRAWAL',-1000,0,0,0),
    move(5,'COUNT',-1000,-1,1000,0,0,0,0,-1),move(4,'COUNT',1000,1,2000,1,0,0,0,1),
    move(3,'SALE',-1000,-1,1000,0,10,1),move(2,'PURCHASE',2000,1,2000,1),move(1,'COUNT',0,0,0,0)];
  const head=page(rows,7);
  const {c}=await fixture([head],overview(head,[]));
  await c.stockOpen(sku);
  assert.equal(c.state.stock.movements.length,7);
  assert.deepEqual(c.state.stock.closing,{quantity:1000,value:0});
});

test('refuses malformed, wrong-pool, mispriced and out-of-bounds replies without reflecting the payload',async()=>{
  const wrong=[{unit:'L'},{sku:'OTHER'},{revision:4},{revision:'5'},{secret:1},{movements:[]},{movements:Array(51).fill(count)},
    {closing_quantity_milli:3001},{opening_value_centavos:1},{opening_quantity_milli:-1},{closing_value_centavos:null},
    {more:false},{next_cursor:''},{next_cursor:' '.repeat(12)},{next_cursor:'x'.repeat(2049)},
    ...[{original_id:null},{revision:4},{revision:5.25},{operation_id:'PRIVATE'},{reporting_day:'2026-02-30'},
      {recorded_at:'2026-02-30T10:00:00Z'},{recorded_at:'2026-01-01T24:00:00Z'},{kind:'SERVICE'},{kind:'EXPENSE'},
      {sku},{revenue_centavos:null},{quantity_after_milli:999},{value_after_centavos:698},{expense_centavos:1},
      {quantity_delta_milli:0.2},{value_delta_centavos:-1},{adjustment_centavos:1},{quantity_after_milli:1_000_000_001},
      {value_after_centavos:1_000_000_000_001}].map(patch=>({movements:withRow(recent,0,patch)}))];
  for(const patch of wrong){
    const {c}=await fixture([{...recent,...patch}]);
    await c.stockOpen(sku);
    assert.equal(c.state.stock,null,JSON.stringify(patch));
    assert.equal(c.state.stockItem,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/PRIVATE|MESA-01|from-fifty-one/);
  }
  // Internally balanced, yet half-up COGS for 1 of 2 units worth R$ 2.01 must be R$ 1.01.
  const rounding=page([move(2,'SALE',-1000,-100,1000,101,800,100),first],2);
  const {c}=await fixture([rounding],overview(rounding,[]));
  await c.stockOpen(sku);
  assert.equal(c.state.stock,null);
});

test('matches visible journal facts, draft identities, final opening and cross-page movement links',async()=>{
  for(const entries of [[entry({...returned,revenue_centavos:-799})],[{...entry(count),sku:'OTHER'}],
    [entry({...count,recorded_at:'2026-12-23T02:10:00Z'})],[entry({...sale,corrected:false})]]){
    const {c}=await fixture([recent],overview(recent,entries));
    await c.stockOpen(sku);
    assert.equal(c.state.stock,null);
  }
  const v=overview(recent,[]);
  v.drafts=[{operation_id:count.operation_id,sale_id:uuid(300),model:'55',recorded_at:at}];
  const {c}=await fixture([recent],v);
  await c.stockOpen(sku);
  assert.equal(c.state.stock,null);
  for(const patch of [{closing_value_centavos:601},{revision:3},{next_cursor:'from-fifty-one'},
    {movements:withRow(middle,48,{revision:4})},{movements:withRow(middle,48,{operation_id:count.operation_id})},
    {movements:withRow(middle,49,{revenue_centavos:799})},{movements:withRow(middle,49,{operation_id:uuid(999)})}]){
    const {c}=await fixture([recent,{...middle,...patch},end],overview(recent,[]));
    await c.stockOpen(sku);
    await c.stockOlder();
    await c.stockOlder();
    assert.equal(c.state.stock,null,JSON.stringify(patch));
  }
  for(const invalid of [page([{...first,quantity_delta_milli:1000}],101),{...end,next_cursor:'foreign',more:true}]){
    const {c}=await fixture([recent,middle,invalid],overview(recent,[]));
    await c.stockOpen(sku);
    await c.stockOlder();
    await c.stockOlder();
    assert.equal(c.state.stock,null);
  }
  const copy={...recent,movements:withRow(recent,0,{reporting_day:'2026-12-23'})};
  const {c:back}=await fixture([recent,middle,copy],overview(recent,[]));
  await back.stockOpen(sku);
  await back.stockOlder();
  await back.stockNewer();
  assert.equal(back.state.stock,null);
});

test('discard on closing, product selection, lost authority, overview refresh or a late result',async()=>{
  for(const whom of [{...actor,permissions:[],scoped:[role]},{...actor,organization:{...actor.organization,state:'SUSPENDED'}}]){
    const {c,calls}=await fixture([],overview(),whom);
    await c.stockOpen(sku);
    assert.deepEqual(calls,[]);
  }
  for(const action of [c=>c.closeStock(),c=>c.clear(),c=>c.select({...actor,organization:{...actor.organization,id:uuid(90)}})]){
    const wait=deferred(),{c,calls}=await fixture([()=>wait.promise]);
    const pending=c.stockOpen(sku);
    await c.stockOpen(sku);
    action(c);
    wait.resolve(recent);
    await pending;
    assert.equal(calls.length,1);
    assert.equal(c.state.stock,null);
    assert.equal(c.state.stockItem,null);
  }
  const {c}=await fixture([recent,recent]);
  await c.stockOpen(sku);
  await c.productRead({sku});
  assert.equal(c.state.stock,null);
  await c.stockOpen(sku);
  assert.equal(c.state.product,null);
  await c.load();
  assert.equal(c.state.stock,null);
  for(const kind of ['denied','unavailable','unauthenticated']){
    const {c,lost}=await fixture([recent,()=>{throw new ApiError(kind,'NOT_FOUND');}]);
    await c.stockOpen(sku);
    await c.stockOlder();
    assert.equal(c.state.stockItem,null);
    assert.equal(c.state.stock,null);
    assert.equal(c.retryable,false);
    assert.equal(lost.length,Number(kind==='unauthenticated'));
  }
});


test('window size is fixed even when omitted rows would not change either balance',async()=>{
  const complete=Array.from({length:50},(_,i)=>move(50-i,'COUNT',0,0,0,0));
  const all=page(complete,50);
  const {c}=await fixture([all],overview(all,[]));
  await c.stockOpen(sku);
  assert.equal(c.state.stock.movements.length,50);
  assert.equal(c.state.stock.more,false);
  for(const window of [page(complete.slice(0,-1),50,'extra'),page(complete.slice(1,-1),49,'extra'),
    page(recent.movements.slice(0,-1),101,'incomplete')]){
    const {c}=await fixture([window],overview(window,[]));
    await c.stockOpen(sku);
    assert.equal(c.state.stock,null);
  }
});

test('a request for a different SKU cannot reuse history or cursors',async()=>{
  const other='BOMBA-02';
  const second={...page([first],1),sku:other};
  const view=overview(recent,[]);
  view.items.push({sku:other,unit,quantity_milli:2000,value_centavos:201,revision:1});
  const {c,calls}=await fixture([recent,second],view);
  await c.stockOpen(sku);
  await c.stockOpen(other);
  await c.stockOlder();
  assert.equal(c.state.stockItem.sku,other);
  assert.equal(c.state.stock.index,0);
  assert.deepEqual(calls.map(row=>row.body),[{sku,revision:101},{sku:other,revision:1}]);
});

test('the centavo survives a large moving-average calculation and a complete sale',async()=>{
  const high=page([
    move(3,'SALE',-1,-1000,0,0,1,1000),
    move(2,'SALE',-999_999_999,-999_999_999_000,1,1000,1,999_999_999_000),
    move(1,'PURCHASE',1_000_000_000,1_000_000_000_000,1_000_000_000,1_000_000_000_000)
  ],3);
  const {c}=await fixture([high],overview(high,[]));
  await c.stockOpen(sku);
  assert.deepEqual(c.state.stock.closing,{quantity:0,value:0});
  assert.equal(c.state.stock.movements[1].cost,999_999_999_000);
});

test('an uncertain inventory posting immediately invalidates the open stock card',async()=>{
  const v=overview();
  v.billing={...v.billing,state:'DISABLED',can_write:true};
  const {c}=await fixture([recent,()=>{throw new ApiError('unavailable');}],v);
  await c.stockOpen(sku);
  assert.ok(c.state.stock);
  await c.post({kind:'PURCHASE',sku,unit,quantity:'1',amount:'2'},uuid(808));
  assert.equal(c.retryable,true);
  assert.equal(c.state.stockItem,null);
  assert.equal(c.state.stock,null);
});
