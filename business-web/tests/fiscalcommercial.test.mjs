import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, uuid } from './support.mjs';

const {load, cleanup} = compile();
process.on('exit', cleanup);
const {Fiscal, parseOverview} = await load('fiscal');
const {ApiError} = await load('api');
const {parseProduct} = await load('fiscalproducts');
const {eligible} = await load('fiscalgoods');
const perms = ['fiscal.ledger.manage','fin.payment.record','fiscal.document.prepare'];
const actor = {accountId:uuid(1), organization:{id:uuid(2), membershipId:uuid(3), name:'Empresa', dataMode:'SYNTHETIC'}, permissions:perms};
const source = uuid(100), draft = uuid(110), recorded_at = '2026-12-22T16:00:00Z';
const first = {sku:'OLEO', unit:'L', quantity:'1,25', amount:'1,00'};
const second = {sku:'FILTRO', unit:'UN', quantity:'2', amount:'2,00'};
const input = {number:'8401', model:'55', discount:'0,10', freight:'0,05', items:[first,second],
  payments:[{method:'PIX',amount:'2'},{method:'CASH',amount:'0,95'}], occurred:'2026-12-22'};
const payload = {external_number:input.number, model:'55', discount_centavos:10, freight_centavos:5,
  items:[{sku:'OLEO',unit:'L',quantity_milli:1250,amount_centavos:100},{sku:'FILTRO',unit:'UN',quantity_milli:2000,amount_centavos:200}],
  payments:[{method:'PIX',amount_centavos:200},{method:'CASH',amount_centavos:95}]};
const document = {...payload,total_centavos:295,items:payload.items.map((row,i)=>({...row,sale_id:uuid(100+i),product_revision:i+1,
  discount_centavos:i?7:3,freight_centavos:i?3:2}))};
const entries = document.items.map((row,i)=>({kind:'SALE',operation_id:row.sale_id,document_id:source,line_number:i+1,
  original_id:'',recorded_at,sku:row.sku,unit:row.unit,quantity_delta_milli:-row.quantity_milli,value_delta_centavos:-10,
  revenue_centavos:i?196:99,cost_centavos:10,expense_centavos:0,adjustment_centavos:0}));
const overview = {items:[],entries,drafts:[{operation_id:draft,sale_id:source,document_id:source,recorded_at,model:'55'}],
  more:false,next_cursor:'',billing:{state:'DISABLED',can_write:true,sales:false,plan:'',portal_url:''}};
const profile = {description:'Produto de teste',ncm:'94033000',origin:'0',gtin:'SEM GTIN',cest:''};
const product = {status:'DECLARED',issuance:'BLOCKED',sku:'OLEO',unit:'L',revision:1,profile,ncm_reference:{edition:'2026-12-10',listed:true}};
const raw = {...product,draft:{draft_id:draft,sale_id:source,model:'55',amount_centavos:99,quantity_milli:1250,document}};

async function setup(who=actor, answer=()=>assert.fail('unexpected request'), view=overview) {
  const calls=[];
  const c=new Fiscal({async privatePost(path,body) {
    if (path.endsWith('overview/read')) return view;
    calls.push({path,body:structuredClone(body)});
    return answer(path,body);
  }},()=>{},()=>{},()=>assert.fail('navigation'));
  c.select(who);
  await c.load();
  return {c,calls};
}

test('B-BR-FIS-278 component sales allow only quantity returns, even when the first line is off page',async()=>{
  for(const subset of [entries,[entries[0]],[entries[1]],[]]) {
    const {c,calls}=await setup(actor,undefined,{...overview,entries:subset});
    assert.deepEqual(c.state.view.sales,[]);
    assert.deepEqual(c.state.view.open,[]);
    for(const row of entries) {
      await c.correct('RETURN',row.operation_id,uuid(120));
      await c.correct('REVERSAL',row.operation_id,uuid(121));
      await c.draft(row.operation_id,'55',uuid(122));
    }
    await c.replaceDraft(draft,uuid(123));
    assert.deepEqual(calls,[]);
  }
  for(const change of [{document_id:'x'},{document_id:uuid(90)},{line_number:2},{line_number:undefined},{kind:'SERVICE'},
    {line_number:0},{line_number:21},{document_id:undefined},{corrected:true}])
    assert.throws(()=>parseOverview({...overview,entries:[{...entries[0],...change}]}));
  assert.throws(()=>parseOverview({...overview,drafts:[{...overview.drafts[0],document_id:uuid(91)}]}));
});

test('B-BR-FIS-278 a return on any line retires the open preview, even if the receipt is lost',async()=>{
  const item = {sku:'FILTRO', unit:'UN', quantity_milli:3000, value_centavos:200, revision:3};
  const {c,calls}=await setup(actor,(path,body)=>{
    if (path.endsWith('products/read')) return body.draft_id ? raw : {...product,sku:item.sku,unit:item.unit,revision:2};
    throw new ApiError('unavailable');
  },{...overview,items:[item]});
  await c.productRead({draft_id:draft});
  assert.ok(eligible(c.state.product));
  const fields={id:entries[1].operation_id,quantity:'1'};
  await c.returnGoods(fields,uuid(124),()=>false);
  assert.ok(eligible(c.state.product));
  await c.returnGoods(fields,uuid(124),()=>true);
  assert.equal(calls.at(-1).body.corrects_id,fields.id);
  assert.equal(c.retryable,true);
  assert.equal(c.state.product,null);
});

test('B-BR-FIS-278 and 279 direct rights, reviewed consent and one replayable command for every line and settlement',async()=>{
  for(const permission of perms) {
    const {c,calls}=await setup({...actor,permissions:perms.filter(p=>p!==permission),scoped:[permission]});
    await c.commercial(input,source,()=>assert.fail('missing permission'));
    assert.deepEqual(calls,[]);
  }
  let firstTry=true;
  const {c,calls}=await setup(actor,(_,body)=>{
    if(firstTry) { firstTry=false; throw new ApiError('unavailable'); }
    return {operation_id:body.operation_id,replayed:true};
  });
  await c.commercial(input,source,()=>false);
  assert.deepEqual(calls,[]);
  await c.commercial(input,source,proof=>proof.total_centavos===295);
  assert.equal(c.retryable,true);
  assert.deepEqual(calls[0].body,{schema_version:1,operation_id:source,kind:'COMMERCIAL',occurred_on:input.occurred,document:payload});
  assert.ok(calls[0].path.endsWith('fiscal/entries/post'));
  await c.retry();
  assert.equal(calls.length,2);
  assert.deepEqual(calls[0],calls[1]);
});

test('B-BR-FIS-279 rejects excess detail, mismatched payments, invalid numbers, dates, quantities, freight or zero net lines',async()=>{
  const {c,calls}=await setup();
  const cash=amount=>[{method:'CASH',amount}];
  for(const patch of [{items:[]},{items:Array(21).fill(first)},{number:'0123'},{number:'1.0'},{number:'1234567890'},
    {model:'65'},{model:'NFSE'},{discount:'3'},{freight:'3,01'},{payments:[]},{payments:cash('2,94')},{payments:cash('2,96')},
    {payments:Array(5).fill({method:'PIX',amount:'0,59'})},{payments:[{method:'CARD',amount:'2,95'}]},
    {items:[first,{...second,quantity:'1.500'}]},{items:[{...first,amount:'0,01'},second],discount:'1,99',freight:'0',payments:cash('0,02')},
    {occurred:'2026-02-30'},{model:'65',items:[{...first,amount:'10000'}],discount:'0',freight:'0',payments:cash('10000')}])
    await c.commercial({...input,...patch},source,()=>assert.fail(JSON.stringify(patch)));
  assert.deepEqual(calls,[]);
});

test('B-BR-FIS-280 repeated products stay ordered and the largest remainders go to the first tied positions',async()=>{
  const {c,calls}=await setup(actor,(_,body)=>({operation_id:body.operation_id,replayed:false}));
  const many={...input,discount:'0,01',freight:'0,02',items:Array(20).fill(first),payments:[
    {method:'CREDIT_CARD',amount:'4'},{method:'DEBIT_CARD',amount:'6'},{method:'PIX',amount:'0,01'},{method:'CASH',amount:'10'}]};
  let review;
  await c.commercial(many,uuid(150),v=>{review=v;return true;});
  assert.deepEqual(review.items.slice(0,3).map(i=>[i.discount_centavos,i.freight_centavos]),[[1,1],[0,1],[0,0]]);
  assert.equal(review.total_centavos,2001);
  assert.equal(calls[0].body.document.items.length,20);
  assert.equal(calls[0].body.document.payments.length,4);
});

test('B-BR-FIS-280 product selection verifies the sale links, revisions, gross amounts, shares and payments',async()=>{
  const view=parseOverview(overview), select={draft_id:draft};
  assert.deepEqual(parseProduct(raw,select,view).draft.document,document);
  for(const patch of [{total_centavos:294},{model:'65'},{external_number:'x'},{payments:[payload.payments[0]]},
    {items:[...document.items].reverse()},{items:document.items.map(v=>({...v,sale_id:source}))},
    {items:[document.items[0],{...document.items[1],product_revision:-1}]},{items:[{...document.items[0],product_revision:2},document.items[1]]},
    {items:[document.items[0],{...document.items[1],freight_centavos:4}]},{extra:'secret'}])
    assert.throws(()=>parseProduct({...raw,draft:{...raw.draft,document:{...document,...patch}}},select,view));
  assert.throws(()=>parseProduct({...raw,draft:{...raw.draft,document:undefined}},select,view));
  for(const revision of [2,3]) {
    const {c,calls}=await setup(actor,(_,body)=>body.draft_id?raw:{...product,sku:'FILTRO',unit:'UN',revision});
    await c.productRead(select);
    assert.deepEqual(calls.map(row=>row.body),[select,{sku:'FILTRO'}]);
    assert.equal(eligible(c.state.product),revision===2);
  }
});
