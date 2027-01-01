import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import test from 'node:test';
import { compile, uuid, deferred } from './support.mjs';

const {load, cleanup} = compile();
process.on('exit', cleanup);
const {Fiscal} = await load('fiscal');
const {localDateCaption, validatePreviewText} = await load('fiscalpreviewpanel');
const {ApiError} = await load('api');
const {cpf, rtcConflict} = await load('fiscalpreview');
const base = '/v1/orgs/' + uuid(2) + '/';
const access = 'fiscal.ledger.manage', manage = 'org.legal_entity.manage';
const actor = {accountId:uuid(1), organization:{id:uuid(2), membershipId:uuid(3), name:'Teste', dataMode:'SYNTHETIC'}, permissions:[access,manage]};
const sale = uuid(4), draft = uuid(5);
const doc = {operation_id:draft, sale_id:sale, model:'NFSE', recorded_at:'2026-12-20T23:00:00Z'};
const view = {items:[], entries:[], drafts:[doc], more:false, next_cursor:'',
  billing:{state:'UNPAID', plan:'', can_write:false, sales:false, portal_url:''}};
const service = {operation_id:sale, kind:'SERVICE', sku:'', unit:'', recorded_at:doc.recorded_at, original_id:'',
  quantity_delta_milli:0, value_delta_centavos:0, cost_centavos:0, revenue_centavos:12345, expense_centavos:0, adjustment_centavos:0};
const editable = {...view, entries:[service,{...service,operation_id:uuid(44)}], billing:{...view.billing,state:'DISABLED',can_write:true}};
const facts = {draft_id:draft, competence:'2026-11-01', regime:'SIMPLES_ME_EPP', provider_city:'5107925', service_city:'5107925', service_code:'010101'};
const result = {draft_id:draft, sale_id:sale, amount_centavos:12345, issuance:'BLOCKED', review_day:'2027-02-28',
  findings:['NATIONAL_REVIEW','VERIFY_CLASSIFICATION','VERIFY_TAX_RULES','VERIFY_CREDENTIALS']};
const company = {id:uuid(6), kind:'COMPANY', legal_name:'Empresa sintética', data_mode:'SYNTHETIC', identifier:'ZZTEST00000101', state:'DECLARED', revision:3};
const house = {id:uuid(7), legal_entity_id:company.id, cnpj:company.identifier, declared_role:'HEAD_OFFICE', trade_name:'Matriz', municipality_code:'5107925', revision:2};
const form = {confirmed:true, issued_at:'2026-12-01T12:10', issue_city:'5107925', series:'12', number:'51', provider_im:'', municipal_code:'',
  description:'Teste <serviço> & dados fictícios', simples_basis_points:'0', buyer_cnpj:'ZZTEST00000292', buyer_name:'Teste & Cia', buyer_city:'5107925',
  buyer_postal_code:'78890000', buyer_street:'Rua Sintética', buyer_number:'S/N', buyer_district:'Ficção', nbs:'', operation:'', cst:'', classification:''};
const ids = {draft_id:draft, sale_id:sale, legal_entity_id:company.id, entity_revision:3, establishment_id:house.id, establishment_revision:2};
const xml = '<DPS xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.02"><infDPS Id="DPS51079252ZZTEST0000010100012000000000000051"><tpAmb>2</tpAmb><dhEmi>2026-12-01T12:10:00-04:00</dhEmi><prest><CNPJ>ZZTEST00000101</CNPJ></prest><toma><CNPJ>ZZTEST00000292</CNPJ></toma><cTribNac>010101</cTribNac><dCompet>2026-11-01</dCompet><xDescServ>Ficção &amp; teste</xDescServ><vServ>123.45</vServ></infDPS></DPS>';
const digest = raw => createHash('sha256').update(raw).digest('hex');
const answer = {...ids, amount_centavos:12345, review_day:'2027-02-28', issuance:'BLOCKED', signed:false, reserved:false, layout:'1.02', environment:2, xml, sha256:digest(xml)};
const entities = 'legal-entities/list', places = 'legal-entities/' + company.id + '/establishments/list', preview = 'fiscal/drafts/preview';

async function fixture(overrides = {}, user = actor, input = facts) {
  const calls = [], lost = [], rendered = [];
  const endpoints = {'fiscal/overview/read':view, 'fiscal/drafts/review':result,
    [entities]:{items:[company],next_cursor:''}, [places]:{items:[house],next_cursor:''}, [preview]:answer, ...overrides};
  const c = new Fiscal({async privatePost(url,body,signal) {
    assert.ok(url.startsWith(base));
    const path = url.slice(base.length);
    calls.push({path,body,signal});
    return typeof endpoints[path] === 'function' ? endpoints[path](body) : endpoints[path];
  }}, state => rendered.push(!!state.preview?.result), message => lost.push(message), () => assert.fail('no redirect'));
  c.select(user);
  await c.load();
  if (input) await c.review(input);
  return {c,calls,lost,rendered};
}
async function prepared(overrides = {}, input = facts) {
  const f = await fixture(overrides, actor, input);
  await f.c.previewEntities();
  await f.c.previewPlaces(company.id);
  f.c.previewPlace(house.id);
  return f;
}

test('local time caption stays in Sorriso civil time and clears on empty or incomplete dates',()=>{
  assert.equal(localDateCaption('2026-11-02T08:00'),'2 de novembro de 2026 às 08:00:00 (MT)');
  assert.equal(localDateCaption('2027-01-01T00:00:01'),'1 de janeiro de 2027 às 00:00:01 (MT)');
  for(const input of ['', '2026-11', '2027-02-29T00:00', '2027-01-01T00:00Z']) assert.equal(localDateCaption(input),'');
});

test('B-BR-FIS-027 requires both company-wide permissions, synthetic mode and an eligible review before listing',async()=>{
  for (const user of [{...actor,permissions:[access],scoped:[manage]}, {...actor,permissions:[manage],scoped:[access]},
    ...['PILOT',undefined].map(dataMode=>({...actor,organization:{...actor.organization,dataMode}}))]){
    const {c,calls} = await fixture({},user);
    assert.equal(c.previewAccess,false);
    await c.previewEntities();
    assert.equal(calls.some(r=>r.path===entities),false);
  }
  for (const input of [null,{...facts,service_code:'990301'},{...facts,regime:'MEI'}]){
    const response=input?.regime==='MEI'?{...result,findings:['MEI_REVIEW',...result.findings.slice(1)]}:result;
    const {c,calls}=await fixture({'fiscal/drafts/review':response},actor,input);
    await c.previewEntities();
    assert.equal(c.previewAccess,false);
    assert.equal(calls.some(r=>r.path===entities),false);
  }
});

test('pages synthetic companies and matching establishments, then binds the exact read-only request to both revisions',async()=>{
  const {c,calls}=await fixture({
    [entities]:({cursor})=>cursor?{items:[company],next_cursor:''}:{items:[{...company,kind:'NATURAL_PERSON',id:uuid(8)}],next_cursor:'next'},
    [places]:({cursor})=>cursor?{items:[house],next_cursor:''}:{items:[{...house,municipality_code:'5103403',id:uuid(9)}],next_cursor:'page'},
  });
  assert.equal(c.writable,false);
  await c.previewEntities();
  assert.deepEqual(c.state.preview.entities.items,[]);
  await c.previewEntities(true);
  await c.previewPlaces(uuid(8));
  await c.previewPlaces(company.id);
  assert.deepEqual(c.state.preview.places.items,[]);
  await c.previewPlaces(company.id,true);
  c.previewPlace(house.id);
  await c.preparePreview(form);
  assert.deepEqual(calls.slice(2,-1).map(v=>[v.path,v.body]),[
    [entities,{limit:50,state:'DECLARED'}],[entities,{limit:50,state:'DECLARED',cursor:'next'}],
    [places,{limit:50}],[places,{limit:50,cursor:'page'}],
  ]);
  const {confirmed,...fields}=form;
  assert.equal(calls.at(-1).path,preview);
  assert.deepEqual(calls.at(-1).body,{...fields,...facts,...ids,issued_at:'2026-12-01T12:10:00-04:00',series:12,number:51,simples_basis_points:0,profile:'DOMESTIC_B2B_SIMPLIFIED'});
  assert.equal(c.state.preview.result.xml,xml);
  assert.equal(c.state.preview.result.sha256,answer.sha256);
  c.editPreview();
  assert.equal(c.state.preview.result,null);
  c.closePreview();
  assert.equal(c.state.preview,null);
});

test('invalid inputs never submit or infer fields, including registration, profile, size, local time and tax dependencies',async()=>{
  const {c,calls}=await prepared();
  for (const patch of [{confirmed:false},{provider_cnpj:company.identifier},{amount_centavos:5},{operation_id:uuid(10)},{profile:'other'},
    {buyer_cnpj:company.identifier},{buyer_cnpj:'ZZTEST00000291'},{buyer_cnpj:'zztest00000292'},{buyer_name:' '},
    {description:'a\nb'},{description:'teste\u200b'},{description:'x'.repeat(2001)},{description:'😃'.repeat(2000)},
    {buyer_city:'5103403'},{issue_city:''},{buyer_street:'Rua Ω'},{buyer_postal_code:'00000000'}, {buyer_number:'1 '},{buyer_district:''},
    {issued_at:'2026-12-01T10:24:00Z'},{issued_at:'2026-10-31T23:59'},{issued_at:'2026-11-31T10:00'},{issued_at:'2027-03-01T00:00'},
    {series:'0'},{series:'50000'},{number:'1000000000000000'},{simples_basis_points:''},{simples_basis_points:'10000'},
    {provider_im:'x'.repeat(16)},{municipal_code:'000'},{operation:'010101'},{nbs:'000000000'},
    {nbs:'123456789',operation:'010101',cst:'200',classification:'000001'}]){
    await c.preparePreview({...form,...patch});
    assert.equal(calls.some(v=>v.path===preview),false, Object.keys(patch).join(','));
  }
  // B-BR-FIS-104. Optional in January and February, required from 1 March.
  for (const competence of ['2027-01-01','2027-02-28']) {
    const plain = xml.replace('2026-11-01',competence).replace('2026-12-01T12:10:00','2027-02-28T12:30:45');
    const early = await prepared({[preview]:{...answer,xml:plain,sha256:digest(plain)}},{...facts,competence});
    await early.c.preparePreview({...form,issued_at:'2027-02-28T12:30:45'});
    assert.equal(early.c.state.preview.result.xml,plain);
    // All four codes or none, and the message names what is missing.
    const codes = {nbs:'123456789',operation:'010101',cst:'000',classification:'000001'};
    for (const [filled,missing] of [
      [['nbs'],'Faltam: Indicador da operação, Código de situação tributária (CST), Classificação tributária.'],
      [['operation','cst','classification'],'Falta: NBS do serviço.'],
      [['nbs','operation','cst'],'Falta: Classificação tributária.']]) {
      const sent = early.calls.length;
      await early.c.preparePreview({...form,issued_at:'2027-02-28T12:30:45',...Object.fromEntries(filled.map(k=>[k,codes[k]]))});
      assert.equal(early.calls.length,sent,filled.join());
      assert.equal(early.c.state.message,'Informe os quatro códigos de IBS e CBS ou deixe todos em branco. ' + missing);
    }
  }
  assert.deepEqual(['2026-12-31','2027-01-01','2027-02-28','2027-03-01',''].map(rtcConflict),[false,true,true,false,false]);
  const future = {...facts,competence:'2027-03-01'};
  const xml2027 = xml.replace('2026-11-01','2027-03-01').replace('2026-12-01T12:10:00','2027-03-01T12:30:45');
  const next = await prepared({'fiscal/drafts/review':{...result,review_day:'2027-03-02'},
    [preview]:{...answer,review_day:'2027-03-02',xml:xml2027,sha256:digest(xml2027)}},future);
  const later={...form,issued_at:'2027-03-01T12:30:45'};
  await next.c.preparePreview(later);
  assert.equal(next.calls.some(v=>v.path===preview),false);
  assert.equal(next.c.state.message,'A partir da competência de 1º de março de 2027, informe os quatro códigos de IBS e CBS. ' +
    'Faltam: NBS do serviço, Indicador da operação, Código de situação tributária (CST), Classificação tributária.');
  await next.c.preparePreview({...later,nbs:'123456789',operation:'010101',cst:'000',classification:'000001'});
  assert.equal(next.calls.at(-1).body.issued_at,'2027-03-01T12:30:45-04:00');
  assert.equal(next.c.state.preview.result.xml,xml2027);
});

// B-BR-FIS-264 to 268.
const person='52998224725', blank={buyer_cpf:'',rate:'',discount:''};
const wide = (changes, buyer={}) => ({...form,...(changes.buyer_cpf && {buyer_cnpj:''}),...buyer,variant:{...blank,...changes}});
const home='<cMun>5107925</cMun>', issue=(city=home,tail='<tpRetISSQN>1</tpRetISSQN>',from=xml)=>
  from.replace('</CNPJ></toma>','</CNPJ>'+city+'</toma>').replace('</infDPS>',tail+'</infDPS>');

test('B-BR-FIS-264 sends a variant only as one complete object under its own profile',async()=>{
  const cases=[
    [wide({buyer_cpf:person}),{buyer_cpf:person,iss_withheld_basis_points:0,unconditional_discount_centavos:0},
      issue().replace('<CNPJ>ZZTEST00000292</CNPJ>','<CPF>'+person+'</CPF>'),{discount:0,withheld:0}],
    [wide({},{buyer_city:'3550308'}),{buyer_cpf:'',iss_withheld_basis_points:0,unconditional_discount_centavos:0},issue('<cMun>3550308</cMun>'),{discount:0,withheld:0}],
    [wide({rate:'201'}),{buyer_cpf:'',iss_withheld_basis_points:201,unconditional_discount_centavos:0},
      issue(home,'<tpRetISSQN>2</tpRetISSQN><pAliq>2.01</pAliq>'),{discount:0,withheld:201}],
    [wide({discount:'3,45'}),{buyer_cpf:'',iss_withheld_basis_points:0,unconditional_discount_centavos:345},
      issue(home,'<vDescCondIncond><vDescIncond>3.45</vDescIncond></vDescCondIncond><tpRetISSQN>1</tpRetISSQN>'),{discount:345,withheld:0}],
  ];
  for(const [i,[input,variant,raw,shown]] of cases.entries()) {
    const {c,calls}=await prepared({[preview]:{...answer,xml:raw,sha256:digest(raw)}});
    await c.preparePreview(input);
    const {body}=calls.at(-1);
    assert.equal(calls.at(-1).path,preview,'case '+i);
    assert.equal(body.profile,'DOMESTIC_SIMPLES_SERVICE_V1');
    assert.deepEqual(body.variant,variant);
    assert.equal(Object.keys(body).length,32);
    assert.equal('rate' in body||'discount' in body||'buyer_cpf' in body,false);
    assert.deepEqual(c.state.preview.result,{xml:raw,sha256:digest(raw),day:'2027-02-28',...shown});
    // A reply for another scenario is refused, including the ordinary one.
    for(const [j,[,,other]] of [...cases.entries(),[9,[0,0,issue()]]]) {
      if(i===j) continue;
      const wrong=await prepared({[preview]:{...answer,xml:other,sha256:digest(other)}});
      await wrong.c.preparePreview(input);
      assert.equal(wrong.c.state.preview,null,i+' accepted '+j);
      assert.doesNotMatch(wrong.c.state.message,/52998|ZZTEST/);
    }
    const ordinary=await prepared({[preview]:{...answer,xml:raw,sha256:digest(raw)}});
    await ordinary.c.preparePreview(form);
    assert.equal(ordinary.c.state.preview,null);
  }
});

test('B-BR-FIS-265 to 268 refuse contradictory variants before any request',async()=>{
  const {c,calls}=await prepared();
  for(const input of [wide({}),wide({buyer_cpf:'52998224724'}),wide({buyer_cpf:'11111111111'}),wide({buyer_cpf:'529.982.247-25'}),
    {...wide({buyer_cpf:person}),buyer_cnpj:form.buyer_cnpj},wide({discount:'1'},{buyer_cnpj:''}),wide({discount:'1'},{buyer_cnpj:company.identifier}),
    wide({buyer_cpf:person,rate:'201'}),wide({rate:'201'},{buyer_city:'3550308'}),wide({rate:'501'}),wide({rate:'0'}),wide({rate:'2,01'}),
    wide({discount:'123,45'}),wide({discount:'-1'}),wide({discount:'1.000,00'}),wide({discount:'0,001'}),wide({discount:'0'}),
    wide({},{buyer_city:'355030'}),wide({},{buyer_city:'0000000'}),{...form,variant:null},{...form,variant:undefined},{...form,variant:{buyer_cpf:person}},
    {...form,variant:{...blank,rate:201}},{...wide({discount:'1'}),profile:'x'},{...wide({discount:'1'}),variant:{...blank,discount:'1',iss:'1'}}]) {
    await c.preparePreview(input);
    assert.equal(calls.some(v=>v.path===preview),false,JSON.stringify(input.variant??null));
  }
  const labor=await prepared({},{...facts,service_code:'170501'});
  await labor.c.preparePreview(wide({},{buyer_city:'3550308'}));
  assert.equal(labor.calls.some(v=>v.path===preview),false);
  assert.deepEqual([person,'52998224724','00000000000','5299822472',''].map(cpf),[true,false,false,false,false]);
});

test('mismatched identities, hashes and active documents fail closed with no replay or private echoes',async()=>{
  for (const patch of [
    ...Object.entries(ids).map(([key,v])=>({[key]:typeof v==='number'?v+1:uuid(99)})),
    {amount_centavos:1},{review_day:'2027-02-30'},{issuance:'SENT'},{signed:true},{reserved:true},{environment:1},{layout:'1.01'},
    {sha256:'0'.repeat(64)},{sha256:answer.sha256.toUpperCase()},{unexpected:'private-detail'},
    ...['<script>private-detail</script>',xml.replace('123.45','1.00'),xml.replace('</DPS>','<Signature/></DPS>'),
      xml.replace('DPS51079252','DPS51079251'),xml.replace('ZZTEST00000292','ZZBUYER0000140'),
      xml.replace('2026-11-01','2026-11-02'),xml.replace('12:10:00','20:10:00'),xml.replace('>010101<','>140101<')
    ].map(xml=>({xml,sha256:digest(xml)}))
  ]){
    const {c}=await prepared({[preview]:{...answer,...patch}});
    await c.preparePreview(form);
    assert.equal(c.state.preview,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/private-detail|ZZTEST|<DPS/);
  }
});

test('never revives discarded inputs, late responses, conflicts or a lost session',async()=>{
  for (const action of ['closePreview','editPreview','discardReview','clear']){
    const pending=deferred(),{c,calls}=await prepared({[preview]:()=>pending.promise});
    const request=c.preparePreview(form);
    await c.preparePreview(form);
    c[action]();
    pending.resolve(answer);
    await request;
    assert.equal(calls.filter(r=>r.path===preview).length,1);
    assert.ok(!c.state.preview?.result);
  }
  for (const kind of ['denied','conflict','invalid','fresh','unavailable']){
    const {c,lost}=await prepared({[preview]:()=>{throw new ApiError(kind);}});
    await c.preparePreview(form);
    assert.equal(c.state.preview,null);
    assert.equal(c.state.view,null);
    assert.equal(c.retryable,false);
    assert.equal(lost.length,kind==='fresh'?1:0);
  }
});

test('switching provider, switching company or reloading discards the preview and its references',async()=>{
  const {c}=await prepared();
  await c.preparePreview(form);
  await c.previewPlaces('');
  assert.equal(c.state.preview.place,null);
  assert.equal(c.state.preview.result,null);
  await c.load();
  assert.equal(c.state.reviewInput,null);
  assert.equal(c.state.preview,null);
  const pending=deferred();
  const next=await fixture({[entities]:()=>pending.promise});
  const load=next.c.previewEntities();
  next.c.select({...actor,organization:{...actor.organization,id:uuid(12)}});
  pending.resolve({items:[company],next_cursor:''});
  await load;
  assert.equal(next.c.state.preview,null);
  assert.equal(next.c.state.reviewInput,null);
});

test('Unicode fields count code points, retain excess input for correction and clear validity on reset',async()=>{
  const {c,calls}=await prepared();
  const accepted={...form};
  for (const [key,max] of [['description',2000],['buyer_name',300],['provider_im',15]]) {
    const value='a'.repeat(max-1)+'🌐';
    let message;
    const field={value,setCustomValidity:text=>{message=text;}};
    validatePreviewText(field,max);
    assert.equal(message,'');
    accepted[key]=value;
    field.value+='b';
    validatePreviewText(field,max);
    assert.match(message,new RegExp(String(max)));
    assert.equal(field.value,value+'b');
    await c.preparePreview({...form,[key]:field.value});
    assert.notEqual(calls.at(-1).path,preview);
    field.value='';
    validatePreviewText(field,max);
    assert.equal(message,'');
  }
  await c.preparePreview(accepted);
  assert.equal(calls.at(-1).path,preview);
  for (const key of ['description','buyer_name','provider_im']) assert.equal(calls.at(-1).body[key],accepted[key]);
});

test('a correction clears the matching review before sending, through lost replies and an exact retry',async()=>{
  for (const kind of ['RETURN','REVERSAL']) {
    const pending=deferred(), replay=deferred(), operation=uuid(45), visibleAtSend=[];
    const corrected={...service,operation_id:operation,kind,original_id:sale,revenue_centavos:-12345};
    let writes=0;
    const {c,calls,rendered}=await prepared({
      'fiscal/overview/read':()=>writes ? {...editable,drafts:[],entries:[corrected,...editable.entries]} : editable,
      'fiscal/entries/post':()=>{
        visibleAtSend.push(rendered.at(-1));
        return ++writes===1 ? pending.promise : replay.promise;
      },
    });
    await c.preparePreview(form);
    assert.equal(rendered.at(-1),true);
    const overview=c.state.view;
    const cleared=()=>{
      assert.equal(rendered.at(-1),false);
      assert.equal(c.state.review,null);
      assert.equal(c.state.reviewInput,null);
      assert.equal(c.state.preview,null);
      assert.equal(c.previewAccess,false);
    };
    const request=c.correct(kind,sale,operation);
    assert.equal(c.state.busy,true);
    assert.deepEqual(visibleAtSend,[false]);
    cleared();
    pending.reject(new ApiError('unavailable'));
    await request;
    assert.equal(c.retryable,true);
    assert.equal(c.state.view,overview);
    cleared();
    await c.review(facts);
    await c.correct(kind,sale,uuid(46));
    const retry=c.retry();
    assert.equal(c.state.busy,true);
    assert.deepEqual(visibleAtSend,[false,false]);
    cleared();
    replay.resolve({operation_id:operation,replayed:true});
    await retry;
    assert.equal(c.retryable,false);
    assert.equal(c.state.view.drafts.length,0);
    cleared();
    const payload = {schema_version:1,operation_id:operation,kind,original_id:sale};
    assert.deepEqual(calls.filter(row=>row.path==='fiscal/entries/post').map(row=>row.body),[payload,payload]);
  }
});

test('unsubmitted and unrelated corrections leave the reviewed sale intact',async()=>{
  const pending=deferred();
  const {c,calls}=await prepared({'fiscal/overview/read':editable,'fiscal/entries/post':()=>pending.promise});
  await c.preparePreview(form);
  await c.correct('RETURN',sale,'');
  await c.correct('INVALID',sale,uuid(45));
  assert.equal(calls.at(-1).path,preview);
  assert.equal(c.state.preview.result.xml,xml);
  const request=c.correct('REVERSAL',uuid(44),uuid(45));
  assert.equal(c.state.busy,true);
  assert.equal(c.state.preview.result.xml,xml);
  pending.reject(new ApiError('unavailable'));
  await request;
  await c.correct('REVERSAL',sale,uuid(46));
  assert.equal(c.retryable,true);
  assert.equal(c.state.preview.result.xml,xml);
  assert.equal(calls.filter(row=>row.path==='fiscal/entries/post').length,1);
});

test('rejects mixed registries, duplicate pages, recycled cursors and unrelated places',async()=>{
  for (const page of [{items:[{...company,data_mode:'PILOT'}],next_cursor:''},{items:[{...company,state:'REVOKED'}],next_cursor:''},
    {items:[company,company],next_cursor:''},{items:[company],next_cursor:'loop'}]){
    const {c}=await fixture({[entities]:page});
    await c.previewEntities();
    await c.previewEntities(true);
    assert.equal(c.state.preview,null);
  }
  const {c}=await fixture({[places]:{items:[{...house,legal_entity_id:uuid(9)}],next_cursor:''}});
  await c.previewEntities();
  await c.previewPlaces(company.id);
  assert.equal(c.state.preview,null);
});
