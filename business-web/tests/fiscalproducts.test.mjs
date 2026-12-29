import assert from 'node:assert/strict';
import test from 'node:test';
import { compile, deferred, uuid } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {Fiscal}=await load('fiscal');
const {parseProduct}=await load('fiscalproducts');
const {profileRows}=await load('fiscalproductpanel');
const {ApiError}=await load('api');
const permission='fiscal.ledger.manage';
const actor={accountId:uuid(1),organization:{id:uuid(2),membershipId:uuid(3),name:'Empresa de teste',dataMode:'SYNTHETIC'},permissions:[permission]};
const prefix='/v1/orgs/'+uuid(2)+'/fiscal/';
const clock='2027-02-03T21:00:00Z', sale=uuid(4), draft=uuid(5), op=uuid(6), sku='FILTRO-01';
const original={operation_id:sale,kind:'SALE',original_id:'',recorded_at:clock,sku,unit:'UN',quantity_delta_milli:-1250,
  value_delta_centavos:-205,cost_centavos:205,revenue_centavos:9725,expense_centavos:0,adjustment_centavos:0};
const item={sku,unit:'UN',quantity_milli:0,value_centavos:0,revision:72};
const source={operation_id:draft,sale_id:sale,model:'55',recorded_at:clock};
const overview={items:[item],drafts:[source],entries:[original],more:false,next_cursor:'',
  billing:{state:'DISABLED',plan:'',can_write:true,sales:false,portal_url:''}};
const missing={sku,unit:'UN',revision:0,status:'MISSING',issuance:'BLOCKED'};
const goods={draft_id:draft,sale_id:sale,model:'55',quantity_milli:1250,amount_centavos:9725};
const profile={description:'Filtro de óleo · teste',ncm:'00123456',origin:'0',gtin:'00123457',cest:'0001234'};
const input={...profile,noGtin:false,confirmed:true};
const reference={edition:'2026-12-10',listed:false};
const declared={...missing,status:'DECLARED',revision:1,profile,ncm_reference:reference};
const receipt={operation_id:op,replayed:false};
const save='products/save', read='products/read';
async function fixture(endpoints={},authority=actor) {
  const calls=[],lost=[];
  const routes={'overview/read':overview,[read]:missing,[save]:receipt,...endpoints};
  const c=new Fiscal({async privatePost(url,body,signal) {
    assert.ok(url.startsWith(prefix));
    const route=url.slice(prefix.length);
    calls.push({route,body,signal});
    const response=routes[route];
    return typeof response==='function'?response(body):response;
  }},()=>{},e=>lost.push(e),()=>assert.fail('no redirect'));
  c.select(authority);
  await c.load();
  return {c,calls,lost};
}

test('B-BR-FIS-029 only reads a visible SKU or open 55/65 draft with company-wide access, even at zero balance',async()=>{
  for (const authority of [{...actor,permissions:[],scoped:[permission]},{...actor,organization:{...actor.organization,state:'SUSPENDED'}}]) {
    const {c,calls}=await fixture({},authority);
    await c.productRead({sku});
    assert.equal(calls.length,0);
  }
  const {c,calls}=await fixture({'overview/read':{...overview,billing:{...overview.billing,can_write:false},
    drafts:[source,{...source,sale_id:uuid(90),operation_id:uuid(91),model:'NFSE'}]}});
  for(const request of [{},{sku:'UNKNOWN'},{draft_id:uuid(91)},{draft_id:uuid(93)},{sku,draft_id:draft},{sku,unit:'UN'}]) {
    await c.productRead(request);
  }
  assert.equal(calls.length,1);
  await c.productRead({sku});
  assert.equal(c.state.product.revision,0);
  assert.equal(c.state.product.profile,null);
  await c.productSave(input,op);
  assert.deepEqual(calls.slice(1).map(({route,body})=>[route,body]),[[read,{sku}]]);
  c.closeProduct();
  assert.equal(c.state.product,null);
  assert.equal(c.state.productSelection,null);
});

test('declared profile and original draft survive paginated sales but must agree with every visible fact',async()=>{
  for (const model of ['55','65']) {
    for (const partial of [false,true]) {
      const {c,calls}=await fixture({'overview/read':{...overview,drafts:[{...source,model}],...(partial&&{items:[],entries:[],more:true,next_cursor:'next'})},
        [read]:{...declared,draft:{...goods,model}}});
      await c.productRead({draft_id:draft});
      assert.deepEqual(calls.at(-1).body,{draft_id:draft});
      assert.deepEqual(c.state.product.profile,profile);
      assert.deepEqual(c.state.product.draft,{id:draft,sale,model,quantity:1250,amount:9725});
    }
  }
  for (const result of [declared,{...declared,sku:'OTHER',draft:goods},{...declared,unit:'KG',draft:goods},
    ...[{draft_id:uuid(9)},{sale_id:uuid(10)},{model:'65'},{model:'NFSE'},{quantity_milli:1251},{amount_centavos:9726},
      {quantity_milli:0},{amount_centavos:0},{amount_centavos:'9725'},{other:true}].map(patch=>({...declared,draft:{...goods,...patch}}))]){
    const {c}=await fixture({[read]:result});
    await c.productRead({draft_id:draft});
    assert.equal(c.state.product,null);
    assert.equal(c.retryable,false);
  }
});

test('BUC-FIS-NCM-02 shows both dated outcomes next to the saved code alone',async()=>{
  for(const listed of [true,false])for(const selection of [{sku},{draft_id:draft}]) {
    const ncm_reference={...reference,listed};
    const {c}=await fixture({[read]:{...declared,ncm_reference,...('draft_id' in selection&&{draft:goods})}});
    await c.productRead(selection);
    assert.deepEqual(c.state.product?.ncmReference,ncm_reference);
    const rows=profileRows(c.state.product.profile,c.state.product.ncmReference);
    assert.deepEqual(rows.slice(1,3),[['NCM',profile.ncm],['NCM na lista do MDIC de 10/12/2026',
      listed?'Consta na lista. A classificação ainda requer conferência.':'Não consta na lista. Confira o código e a vigência.']]);
    assert.doesNotMatch(JSON.stringify(profileRows({...profile,ncm:'01234567'})),/MDIC|lista|2026/);
  }
});

test('BUC-FIS-NCM-02 refuses absent, mixed, unpinned or malformed reference data',async()=>{
  const {ncm_reference,...absent}=declared;
  const malformed=[null,undefined,[],{},true,{listed:true},{edition:reference.edition},
    {...reference,edition:'2026-12-11'},{...reference,edition:'10/12/2026'},{...reference,listed:'false'},
    {...reference,listed:1},{...reference,listed:null},{...reference,rate:'PRIVATE'}];
  for(const reply of [absent,{...missing,ncm_reference},{...missing,ncm_reference:null},
    ...malformed.map(value=>({...declared,ncm_reference:value}))]){
    const {c}=await fixture({[read]:reply});
    await c.productRead({sku});
    assert.equal(c.state.product,null);
    assert.equal(c.state.view,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/PRIVATE|MDIC|FILTRO/);
  }
});

test('BUC-FIS-NCM-02 never sends the read-only reference and rechecks it after an edit',async()=>{
  let reads=0;
  const next={...profile,ncm:'01012100'};
  const {c,calls}=await fixture({[read]:()=>reads++?{...declared,profile:next,revision:2,ncm_reference:{...reference,listed:true}}:declared});
  await c.productRead({sku});
  assert.equal(c.state.product?.ncmReference.listed,false);
  for(const extra of [{ncm_reference:reference},{ncmReference:reference},reference])await c.productSave({...input,...extra},op);
  assert.equal(calls.length,2);
  await c.productSave({...input,ncm:next.ncm},op);
  assert.deepEqual(calls[2].body,{schema_version:1,operation_id:op,sku,expected_revision:1,profile:next});
  assert.equal(c.state.product.ncmReference.listed,true);
  assert.equal(c.state.product.profile.ncm,next.ncm);
});

test('a missing product or draft is distinct from denied access and clears prior fields',async()=>{
  for(const code of ['NOT_FOUND','FORBIDDEN']) for(const selection of [{sku},{draft_id:draft}]) {
    let reads=0;
    const {c,calls}=await fixture({[read]:()=>{
      if(!reads++)return declared;
      throw new ApiError('denied',code);
    }});
    await c.productRead({sku});
    assert.deepEqual(c.state.product.profile,profile);
    await c.productRead(selection);
    assert.equal(c.state.product,null);
    assert.equal(c.state.productSelection,null);
    assert.equal(c.state.view,null);
    assert.equal(c.retryable,false);
    assert.match(c.state.message,code==='NOT_FOUND'?/Produto ou rascunho indisponível/:/recusou o acesso/);
    assert.doesNotMatch(c.state.message,/Declaração registrada|FILTRO/);
    assert.equal(calls.length,3);
  }
});

test('a missing draft after an acknowledged declaration preserves the receipt and never retries the save',async()=>{
  for(const stage of ['save','draft','sku']) {
    let reads=0;
    const selection=stage==='sku'?{sku}:{draft_id:draft};
    const {c,calls}=await fixture({[read]:()=>{
      if(!reads++)return stage==='sku'?missing:{...missing,draft:goods};
      throw new ApiError('denied','NOT_FOUND');
    },[save]:()=>{
      if(stage==='save')throw new ApiError('denied','NOT_FOUND');
      return receipt;
    }});
    await c.productRead(selection);
    await c.productSave(input,op);
    assert.equal(c.state.product,null);
    assert.equal(c.state.productSelection,null);
    assert.equal(c.state.view,null);
    assert.equal(c.retryable,false);
    if(stage==='save')assert.doesNotMatch(c.state.message,/Declaração registrada/);
    if(stage==='draft')assert.match(c.state.message,/Declaração registrada\. Rascunho indisponível\..*SKU/);
    if(stage==='sku')assert.match(c.state.message,/Declaração registrada\. Produto indisponível/);
    await c.retry();
    assert.equal(calls.filter(v=>v.route===save).length,1);
  }
});

test('a draft cannot double as the original sale of itself or another off-page journal reference',async()=>{
  for (const sale_id of [draft,uuid(99)]) {
    const drafts=[{...source,sale_id},{...source,operation_id:uuid(99),sale_id:uuid(98),model:'NFSE'}];
    const raw={...declared,draft:{...goods,sale_id}};
    const {c,calls}=await fixture({'overview/read':{...overview,entries:[],drafts,more:true,next_cursor:'next'},[read]:raw});
    await c.productRead({draft_id:draft});
    assert.equal(c.state.view,null);
    assert.equal(c.state.product,null);
    assert.equal(calls.length,1);
    const view={entries:[],items:[],drafts:drafts.map(d=>({id:d.operation_id,sale:d.sale_id,model:d.model}))};
    assert.throws(()=>parseProduct(raw,{draft_id:draft},view),{kind:'unavailable'});
  }
});

test('malformed, unbound or permissive product responses never enter the view',async()=>{
  for (const reply of [{...missing,sku:'OTHER'},{...missing,unit:'KG'},{...missing,profile:null},{...missing,revision:2},
    {...missing,status:'DECLARED'},{...declared,status:'MISSING'},{...declared,revision:0},{...declared,revision:2**53},
    {...declared,draft:goods},{...declared,issuance:'ALLOWED'},{...declared,other:'PRIVATE'},
    ...[{gtin:''},{cest:undefined},{description:'PRIVATE\u00ad'},{origin:'9'},{ncm:'00000000'},{customer:'PRIVATE'}].map(patch=>({...declared,profile:{...profile,...patch}}))]){
    const {c}=await fixture({[read]:reply});
    await c.productRead({sku});
    assert.equal(c.state.product,null);
    assert.equal(c.state.view,null);
    assert.doesNotMatch(c.state.message,/PRIVATE|FILTRO/);
  }
});

test('review is explicit, preserves leading zeroes, rejects malformed profiles and never infers SEM GTIN',async()=>{
  const {c,calls}=await fixture();
  await c.productRead({sku});
  for (const patch of [{confirmed:false},{extra:true},{description:''},{description:' outer'},{description:'Espaço '},{description:'a\nb'},
    {description:'x'.repeat(121)},{description:'Emoji 🌐'},{description:'a\u00a0b'},{description:'a\u007fb'},
    {ncm:'00000000'},{ncm:'0012345'},{ncm:12345678},{origin:'9'},{origin:0},{origin:''},{origin:'00'},
    {gtin:'00123456'},{gtin:''},{gtin:'SEM GTIN'},{gtin:'00000000'},{gtin:'0001234567'},{noGtin:true},
    {cest:'0000000'},{cest:'123-456'},{cest:'00123456'},{cest:null}]) {
    await c.productSave({...input,...patch},op);
    assert.equal(calls.length,2,Object.keys(patch).join(','));
  }
  await c.productSave(input,'not-an-operation');
  assert.equal(calls.length,2);
  assert.equal(c.state.product.revision,0);
});

test('saves the observed product revision independently of stock and refreshes the same declaration',async()=>{
  const options=[{gtin:'00123457'},{gtin:'036000291452'},{gtin:'4006381333931'},{gtin:'10012345000017'},{gtin:'',noGtin:true}];
  for(const choice of options) {
    const fields={...input,...choice,cest:'',origin:'8',description:'Á'.repeat(120)};
    const next={...profile,cest:'',origin:'8',description:fields.description,gtin:fields.gtin||'SEM GTIN'};
    let reads=0;
    const {c,calls}=await fixture({[read]:()=>({...declared,draft:goods,...(reads++&&{revision:2,profile:next})})});
    await c.productRead({draft_id:draft});
    await c.productSave(fields,op);
    assert.deepEqual(calls.slice(1).map(({route,body})=>[route,body]),[[read,{draft_id:draft}],
      [save,{schema_version:1,operation_id:op,sku,expected_revision:1,profile:next}],[read,{draft_id:draft}]]);
    assert.equal(c.state.product.revision,2);
    assert.deepEqual(c.state.product.profile,next);
  }
});

test('ambiguous saves freeze the exact initial declaration and retry without trusting edits',async()=>{
  let writes=0;
  const {c,calls}=await fixture({[read]:()=>writes?declared:missing,[save]:()=>{
    if(!writes++)throw new ApiError('unavailable');
    return {...receipt,replayed:true};
  }});
  await c.productRead({sku});
  const mutable={...input};
  await c.productSave(mutable,op);
  assert.equal(c.retryable,true);
  mutable.description='Outros dados';
  await c.productSave(mutable,uuid(7));
  await c.productRead({draft_id:draft});
  await c.retry();
  const expected={schema_version:1,operation_id:op,sku,expected_revision:0,profile};
  assert.deepEqual(calls.slice(2).map(({route,body})=>[route,body]),[[save,expected],[save,expected],[read,{sku}]]);
  assert.equal(c.state.product.revision,1);
  assert.equal(c.retryable,false);
});

test('a malformed receipt keeps the exact retry available after closing without reopening the profile',async()=>{
  for (const invalid of [{operation_id:uuid(89),replayed:false},{...receipt,replayed:'yes'},{...receipt,extra:true}]){
    let writes=0;
    const {c,calls}=await fixture({[save]:()=>writes++?{...receipt,replayed:true}:invalid});
    await c.productRead({sku});
    await c.productSave(input,op);
    assert.equal(c.retryable,true);
    c.closeProduct();
    assert.equal(c.retryable,true);
    await c.retry();
    assert.deepEqual(calls.map(v=>v.route),['overview/read',read,save,save]);
    assert.deepEqual(calls[2].body,calls[3].body);
    assert.equal(c.retryable,false);
    assert.equal(c.state.product,null);
    assert.equal(c.state.productSelection,null);
  }
});

test('a later concurrent revision is shown as current, while a changed off-page sale is refused',async()=>{
  const next={...declared,draft:goods,profile:{...profile,origin:'7'},revision:3};
  for (const changed of [false,true]){
    let reads=0;
    const {c}=await fixture({
      'overview/read':{...overview,items:[],entries:[],more:true,next_cursor:'other-page'},
      [read]:()=>!reads++?{...missing,draft:goods}:changed?{...next,draft:{...goods,amount_centavos:9726}}:next
    });
    await c.productRead({draft_id:draft});
    await c.productSave(input,op);
    assert.equal(c.retryable,false);
    if (changed) assert.equal(c.state.product,null);
    else {
      assert.equal(c.state.product.revision,3);
      assert.deepEqual(c.state.product.profile,next.profile);
      assert.match(c.state.message,/revisão posterior/);
      await c.load();
      assert.equal(c.state.product,null);
      assert.equal(c.state.productSelection,null);
    }
  }
});

test('conflict and acknowledged read failure drop stale information without repeating the write',async()=>{
  for(const kind of ['conflict','fresh','denied','stale','unavailable','altered']){
    let posted=false;
    const {c,calls,lost}=await fixture({[save]:()=>{
      posted=true;
      if(['conflict','fresh','denied'].includes(kind))throw new ApiError(kind);
      return receipt;
    },[read]:()=>{
      if(posted&&kind==='unavailable')throw new ApiError('unavailable');
      return posted&&kind==='altered'?{...declared,profile:{...profile,origin:'7'}}:missing;
    }});
    await c.productRead({sku});
    await c.productSave(input,op);
    await c.retry();
    await c.productSave(input,uuid(7));
    assert.equal(calls.filter(v=>v.route===save).length,1);
    assert.equal(c.retryable,false);
    assert.equal(c.state.product,null);
    assert.equal(c.state.view,null);
    assert.equal(lost.length,kind==='fresh'?1:0);
  }
});

test('closing, changing organization or receiving a late refresh cannot resurrect private product fields',async()=>{
  for(const phase of ['read','save','refresh']) for(const action of ['close','switch']){
    const late=deferred(),started=deferred();
    let posted=false;
    const pause=()=>{started.resolve();return late.promise;};
    const {c,calls}=await fixture({[read]:()=>phase==='read'||posted?pause():missing,[save]:()=>{
      posted=true;
      return phase==='save'?pause():receipt;
    }});
    const first=c.productRead({sku});
    if(phase!=='read')await first;
    const request=phase==='read'?first:c.productSave(input,op);
    await started.promise;
    if(action==='close')c.closeProduct();
    else c.select({...actor,organization:{...actor.organization,id:uuid(98)}});
    assert.equal(c.state.product,null);
    late.resolve(phase==='save'?receipt:declared);
    await request;
    assert.equal(c.state.product,null);
    assert.equal(c.state.productSelection,null);
    assert.equal(calls.at(-1).signal.aborted,action==='switch');
    assert.equal(c.retryable,false);
  }
});

test('draft correction discards the product check even if the server acknowledgement never arrives',async()=>{
  for(const kind of ['RETURN','REVERSAL']){
    const lost=deferred();
    const {c}=await fixture({[read]:{...declared,draft:goods},'entries/post':()=>lost.promise});
    await c.productRead({draft_id:draft});
    assert.equal(c.state.product.draft.id,draft);
    const posting=c.correct(kind,sale,op);
    assert.equal(c.state.product,null);
    lost.reject(new ApiError('unavailable'));
    await posting;
    assert.equal(c.retryable,true);
    assert.equal(c.state.product,null);
  }
});
