import test from 'node:test';
import assert from 'node:assert/strict';
import { compile, uuid, deferred, json } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {Parties,blank,buyerGap,buyerNote,buyerRefusal,parseDraftParty,problems,searchText}=await load('fiscalparties');
const {Fiscal}=await load('fiscal');
const {ApiError,CompanyApi}=await load('api');

const access='fiscal.ledger.manage', base='/v1/orgs/'+uuid(2)+'/fiscal/parties/';
const actor=(patch={},...permissions)=>({accountId:uuid(1),organization:{id:uuid(2),name:'Empresa',membershipId:uuid(9),dataMode:'SYNTHETIC',...patch},
  permissions:permissions.length?permissions:[access]});
// Synthetic documents: only the check digits are right.
const CPF='12345678909', CNPJ='11222333000181', LETTERS='12ABC34501DE35';
const party=(patch={})=>({...blank(),name:'Cliente de teste',...patch});
const placed={street:'Rua das Flores',street_number:'10',district:'Centro',postal_code:'78890000',municipality_code:'5107925'};
const row=(n,patch={})=>({party_id:uuid(n),revision:1,role:'CUSTOMER',name:'Cliente '+n,document_kind:'CPF',document_masked:'***.***.***-09',municipality_code:'',...patch});
const page=(items,next='')=>({items,more:!!next,next_cursor:next});
const view=(n,revision,value)=>({party_id:uuid(n),revision,state:value?'ACTIVE':'ERASED',recorded_at:'2026-12-29T12:00:00.5Z',
  document_kind:!value?.document?'':value.document.length===11?'CPF':'CNPJ',...(value&&{party:value})});
const frozen=(n,revision,value)=>{const {recorded_at,...rest}=view(n,revision,value);return rest;};
const choice=(patch={})=>({draft_id:uuid(50),model:'55',choice:0,reserved:false,...patch});
const ids={operation:uuid(70),nonce:uuid(71),party:uuid(72)};

function fixture(answer,who=actor(),entitled=true){
  const calls=[],lost=[];
  const c=new Parties({async privatePost(url,body,signal){
    assert.ok(url.startsWith(base)||url.endsWith('/fleet/suppliers/names/list'),url);
    calls.push({url:url.slice(base.length),body:structuredClone(body),signal});
    return answer(url.slice(base.length),body,calls.length);
  }},()=>{},message=>lost.push(message),()=>entitled);
  c.follow(who);
  return {c,calls,lost};
}
const receipt=body=>({operation_id:body.operation_id,replayed:false});

test('B-BR-FIS-230: the panel refuses the shapes that the server refuses, by field',()=>{
  for(const good of [{},{document:CPF},{document:CNPJ},{document:LETTERS},{...placed},{...placed,complement:'Sala 2'},{ie_indicator:'1',state_registration:'134567890'},
    {ie_indicator:'2'},{ie_indicator:'9',state_registration:'12'},{role:'BOTH',supplier_id:uuid(5)},{municipality_code:'3550308'},{name:'Ação & Cia'}])
    assert.deepEqual(problems(party(good)),{},JSON.stringify(good));
  for(const [bad,...fields] of [[{role:'OTHER'},'role'],[{name:'A'},'name'],[{name:' Ana'},'name'],[{name:'Zoë 漢'},'name'],[{name:'x'.repeat(161)},'name'],
    [{document:'12345678900'},'document'],[{document:'123.456.789-09'},'document'],[{document:'11111111111'},'document'],[{document:LETTERS.toLowerCase()},'document'],
    [{ie_indicator:'1'},'state_registration'],[{ie_indicator:'2',state_registration:'123'},'state_registration'],[{ie_indicator:'9',state_registration:'ISENTO'},'state_registration'],
    [{ie_indicator:'3'},'ie_indicator'],[{street:'Rua A'},'street_number','district','postal_code','municipality_code'],[{complement:'Sala'},'street','street_number','district','postal_code','municipality_code'],
    [{...placed,postal_code:'00000000'},'postal_code'],[{municipality_code:'9907925'},'municipality_code'],[{supplier_id:uuid(5)},'supplier_id'],[{role:'SUPPLIER',supplier_id:'x'},'supplier_id']])
    assert.deepEqual(Object.keys(problems(party(bad))).sort(),fields.sort(),JSON.stringify(bad));
});

test('a search sends a part of a name or one complete document, and never a mistyped one',()=>{
  assert.equal(searchText('  '),'');
  assert.equal(searchText(' Ana '),'Ana');
  assert.equal(searchText('123.456.789-09'),CPF);
  assert.equal(searchText('11.222.333/0001-81'),CNPJ);
  assert.equal(searchText('12.abc.345/01de-35'),LETTERS);
  for(const bad of ['a','123.456.789-00','11222333000180','漢字','x'.repeat(61)])assert.throws(()=>searchText(bad),{kind:'invalid'},bad);
});

test('B-BR-FIS-235: a list with a complete CPF, an unknown field or a repeated party is refused',async()=>{
  for(const bad of [page([row(10,{document_masked:CPF})]),page([row(10,{document_kind:'',document_masked:'***.***.***-09'})]),page([row(10),row(10)]),
    page([{...row(10),street:'Rua A'}]),{...page([row(10)]),total:1},{...page([row(10)]),more:true},page([],'next'),page([row(10,{revision:0})])]){
    const {c}=fixture(()=>bad);
    await c.find('','');
    assert.equal(c.state.list,null);
    assert.match(c.state.message,/Não foi possível confirmar/);
  }
  const {c,calls}=fixture((path,body)=>body.cursor?page([row(12,{document_kind:'CNPJ',document_masked:LETTERS})]):page([row(10),row(11,{document_kind:'',document_masked:''})],'one'));
  await c.find('CUSTOMER','Ana');
  await c.more();
  assert.deepEqual(calls.map(v=>v.body),[{role:'CUSTOMER',search:'Ana'},{role:'CUSTOMER',search:'Ana',cursor:'one'}]);
  assert.deepEqual(c.state.list.items.map(v=>v.id),[uuid(10),uuid(11),uuid(12)]);
  await c.find('','12345678900');
  assert.equal(calls.length,2);
  assert.match(c.state.message,/Confira os dígitos/);
});

test('saving names the reviewed revision, carries a nonce and reads the record back',async()=>{
  const value=party({document:CPF});
  const {c,calls}=fixture((path,body)=>path==='save'?receipt(body):path==='read'?view(72,1,value):page([row(72)]));
  c.create();
  await c.save(value,ids,()=>false);
  await c.save(party({name:'A'}),ids,()=>true);
  assert.equal(calls.length,0);
  assert.match(c.state.message,/Confira os campos/);
  await c.save(value,ids,()=>true);
  assert.deepEqual(calls[0],{...calls[0],url:'save',body:{schema_version:1,operation_id:ids.operation,privacy_nonce:ids.nonce,party_id:ids.party,expected_revision:0,party:value}});
  assert.equal(c.state.open.revision,1);
  assert.match(c.state.message,/Cadastro salvo/);
  assert.deepEqual(calls.map(v=>v.url),['save','read']);
});

test('a lost answer repeats the identical command, and only that',async()=>{
  let fail=true;
  const {c,calls}=fixture((path,body)=>{
    if(path!=='save')return view(72,1,party());
    if(fail){fail=false;throw new ApiError('unavailable');}
    return receipt(body);
  });
  c.create();
  await c.save(party(),ids,()=>true);
  assert.equal(c.retryable,true);
  c.release();
  await c.find('','');
  assert.equal(calls.length,1);
  await c.retry();
  assert.deepEqual(calls[1].body,calls[0].body);
  assert.equal(c.state.open.revision,1);
});

test('a taken document keeps the form, a stale revision drops it, and a fresh sign-in ends the session',async()=>{
  for(const [error,kept,text] of [[new ApiError('conflict','PARTY_DOCUMENT_TAKEN'),true,/Outro cadastro ativo/],[new ApiError('conflict','CONFLICT'),false,/mudou/],
    [new ApiError('invalid','VALIDATION_FAILED',['supplier_id'],null,{reasons:{supplier_id:'NOT_MATCHING'}}),true,/fornecedor vinculado/],
    [new ApiError('denied','ENTITLEMENT_REQUIRED'),false,/consultar e apagar/]]){
    const {c}=fixture(()=>{throw error;});
    c.create();
    const {open}=c.state;
    await c.save(party(),ids,()=>true);
    assert.equal(c.state.open===open,kept,error.code);
    assert.equal(c.state.busy,false);
    assert.equal(c.retryable,false);
    assert.match(c.state.message,text);
  }
  const {c,lost}=fixture(()=>{throw new ApiError('fresh','FRESH_AUTH_REQUIRED');});
  c.create();
  await c.save(party(),ids,()=>true);
  assert.equal(c.state.open,null);
  assert.equal(lost.length,1);
});

test('B-BR-FIS-232: a pilot never sends a private field, and a read-only plan can still erase',async()=>{
  const pilot=fixture((path,body)=>path==='save'?receipt(body):view(72,1,party()),actor({dataMode:'PILOT'}));
  pilot.c.create();
  for(const patch of [{document:CPF},{state_registration:'123'},placed])await pilot.c.save(party(patch),ids,()=>true);
  assert.equal(pilot.calls.length,0);
  await pilot.c.save(party(),ids,()=>true);
  assert.equal(pilot.calls.length,2);

  const {c,calls}=fixture((path,body)=>path==='erase'?receipt(body):path==='read'?view(10,3,party()):page(calls.some(v=>v.url==='erase')?[]:[row(10)]),actor(),false);
  c.create();
  assert.equal(c.state.open,null);
  await c.find('','');
  await c.read(uuid(10));
  await c.save(party(),ids,()=>true);
  await c.erase(ids.operation,value=>{assert.equal(value.name,'Cliente de teste');return false;});
  assert.equal(calls.length,2);
  await c.erase(ids.operation,()=>true);
  assert.deepEqual(calls[2].body,{schema_version:1,operation_id:ids.operation,party_id:uuid(10),expected_revision:3});
  assert.equal(c.state.open,null);
  assert.deepEqual(c.state.list.items,[]);
  assert.match(c.state.message,/Dados apagados/);
});

test('B-BR-FIS-233: a draft freezes the listed revision and a reserved one is not asked again',async()=>{
  let current=choice();
  const {c,calls}=fixture((path,body)=>path==='choose'?receipt(body):path==='draft'?current:page([row(10,{revision:4}),row(11,{role:'SUPPLIER'})]));
  await c.openDraft(uuid(50));
  await c.find('','');
  const [buyer,supplier]=c.state.list.items;
  await c.choose(supplier,ids.operation,()=>true);
  await c.choose(null,ids.operation,()=>true);
  assert.equal(calls.length,2);
  current=choice({choice:1,frozen:frozen(10,4,party({document:CPF}))});
  await c.choose(buyer,ids.operation,()=>true);
  assert.deepEqual(calls[2].body,{schema_version:1,operation_id:ids.operation,draft_id:uuid(50),expected_choice:0,party_id:uuid(10),party_revision:4});
  assert.equal(c.state.draft.frozen.revision,4);
  current=choice({choice:2});
  await c.choose(null,uuid(73),()=>true);
  assert.deepEqual(calls[4].body,{schema_version:1,operation_id:uuid(73),draft_id:uuid(50),expected_choice:1});
  assert.equal(c.state.draft.frozen,null);
  current=choice({choice:2,reserved:true});
  await c.openDraft(uuid(50));
  await c.choose(buyer,uuid(74),()=>true);
  assert.equal(calls.length,7);
  for(const bad of [choice({draft_id:uuid(51)}),choice({frozen:frozen(10,4,party())}),choice({model:'57'}),choice({choice:1,frozen:view(10,4,party())}),choice({extra:1})])
    assert.throws(()=>parseDraftParty(bad,uuid(50)),{kind:'unavailable'});
  assert.equal(parseDraftParty(choice({choice:1,frozen:frozen(10,4)}),uuid(50)).frozen.party,null);
});

test('another company, a closed section and a late answer leave no person behind',async()=>{
  const wait=deferred(),{c,calls}=fixture(path=>path==='read'?wait.promise:page([row(10)]));
  await c.find('','');
  const reading=c.read(uuid(10));
  c.follow(actor({id:uuid(3)}));
  assert.equal(calls[1].signal.aborted,true);
  wait.resolve(view(10,1,party()));
  await reading;
  assert.equal(c.state.open,null);
  assert.equal(c.state.list,null);
  const again=fixture(()=>page([row(10)]));
  await again.c.find('','');
  again.c.release();
  assert.equal(again.c.state.list,null);
  again.c.follow(null);
  await again.c.find('','');
  assert.equal(again.calls.length,1);
});

test('a missing fleet permission keeps the typed record',async()=>{
  const {c}=fixture(()=>{throw new ApiError('denied','FORBIDDEN');});
  c.create();
  const {open}=c.state;
  await c.loadSuppliers();
  assert.equal(c.state.open,open);
  assert.match(c.state.message,/sem o vínculo/);
});

test('B-BR-FIS-234: a preview explains what a buyer lacks and when it differs',()=>{
  const full=party({document:CNPJ,...placed});
  assert.equal(buyerGap('55',full),'');
  assert.equal(buyerGap('NFSE',{...full,ie_indicator:'2'}),'');
  assert.match(buyerGap('55',{...full,ie_indicator:'2'}),/não contribuinte/);
  assert.match(buyerGap('55',{...full,document:CPF}),/CNPJ/);
  assert.match(buyerGap('55',{...full,municipality_code:'3550308'}),/Sorriso/);
  for(const document of [CPF,CNPJ]) {
    for(const municipality_code of ['5107925','3550308']) {
      assert.equal(buyerGap('NFSE',{...full,document,municipality_code}),'');
    }
  }
  for(const document of ['','12345678900']) assert.match(buyerGap('NFSE',{...full,document}),/CPF ou CNPJ/);
  assert.match(buyerGap('NFSE',party({document:CPF})),/endereço completo/);
  assert.match(buyerGap('NFSE',{...full,complement:'Sala'}),/complemento/);
  assert.equal(buyerGap('65',party()),'');
  assert.match(buyerNote(parseDraftParty(choice(),uuid(50))),/ainda não tem/);
  assert.match(buyerNote(parseDraftParty(choice({choice:1,frozen:frozen(10,1)}),uuid(50))),/apagados/);
  assert.match(buyerNote(parseDraftParty(choice({choice:1,frozen:frozen(10,1,full)}),uuid(50))),/Confira antes/);
  const refusal=code=>buyerRefusal(new ApiError('invalid','VALIDATION_FAILED',['buyer'],null,{reasons:{buyer:code}}));
  assert.match(refusal('DIFFERS_FROM_PARTY').explanation,/diferente do cliente/);
  assert.match(refusal('PARTY_ERASED').explanation,/apagados/);
  assert.equal(refusal('REQUIRED'),null);
  assert.equal(buyerRefusal(new ApiError('invalid')),null);
});

test('a refused buyer keeps the preview form of the Fiscal panel, and any other refusal does not',()=>{
  const c=new Fiscal({},()=>{},()=>{},()=>{});
  const held={...c.state,authority:actor()};
  c.state=held;
  const differs=buyerRefusal(new ApiError('invalid','VALIDATION_FAILED',['buyer'],null,{reasons:{buyer:'DIFFERS_FROM_PARTY'}}));
  assert.equal(c.kept(differs),held);
  assert.deepEqual(c.kept(new ApiError('invalid')),{cashBlocked:false,sites:null,site:'',range:''});
  assert.match(c.refused(differs),/mude a escolha/);
});

test('the transport admits the six registry paths, their codes and nothing near them',async()=>{
  const now=Date.parse('2026-12-29T18:00:00Z'),calls=[];
  const session={account_id:uuid(1),authenticated_at:new Date(now).toISOString(),expires_at:new Date(now+3600_000).toISOString()};
  let refusal=null;
  const api=new CompanyApi(async (path,init)=>{
    if(path.endsWith('/session/read')&&init.headers['X-CSRF']===undefined)return json({error:{code:'UNAUTHENTICATED'}},401);
    if(path.endsWith('/keys/login'))return json({account:{account_id:uuid(1)},session:{family_id:uuid(2),access_token:'synthetic'}});
    if(path.includes('/org-access/session/'))return json({...session,csrf_token:'abv_company_csrf_'+'a'.repeat(64)});
    calls.push(path);
    return refusal?json({error:refusal[1]},refusal[0]):json({});
  },()=>now);
  await api.signIn('synthetic-key');
  for(const name of ['list','read','save','erase','draft','choose'])await api.privatePost(base+name,{});
  assert.equal(calls.length,6);
  for(const name of ['','export','read/','lists','save?x=1','../clients/list'])await assert.rejects(api.privatePost(base+name,{}),{kind:'denied'},name);
  assert.equal(calls.length,6);
  refusal=[409,{code:'PARTY_DOCUMENT_TAKEN'}];
  await assert.rejects(api.privatePost(base+'save',{}),{kind:'conflict',code:'PARTY_DOCUMENT_TAKEN'});
  for(const [field,code] of [['buyer','DIFFERS_FROM_PARTY'],['buyer','PARTY_ERASED'],['supplier_id','NOT_MATCHING']]){
    refusal=[422,{code:'VALIDATION_FAILED',details:[{field,code}]}];
    await assert.rejects(api.privatePost(base+'save',{}),error=>error.reasons[field]===code&&error.fields.includes(field));
  }
});
