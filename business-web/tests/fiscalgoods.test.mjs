import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { compile, deferred, uuid } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {Fiscal}=await load('fiscal');
const {ApiError}=await load('api');
const {companies}=await load('fiscalpreview');
const {SCENARIOS,scenarioAt,cpf,consumerRequired}=await load('fiscalgoods');
const access='fiscal.ledger.manage', legal='org.legal_entity.manage';
const actor={accountId:uuid(1),organization:{id:uuid(2),membershipId:uuid(3),name:'Beta',dataMode:'SYNTHETIC'},permissions:[access,legal]};
const base='/v1/orgs/'+uuid(2)+'/';
const draft=uuid(4),sale=uuid(5),sku='FILTRO-01',at='2026-11-02T15:00:00Z';
const company={id:uuid(6),kind:'COMPANY',state:'DECLARED',data_mode:'SYNTHETIC',legal_name:'Empresa de teste',identifier:'ZZTEST00',revision:4};
const place={id:uuid(7),legal_entity_id:company.id,cnpj:'ZZTEST00000101',declared_role:'HEAD_OFFICE',trade_name:'Matriz',municipality_code:'5107925',revision:3};
const entities='legal-entities/list', places='legal-entities/'+company.id+'/establishments/list', path='fiscal/drafts/goods-preview';
const profile={description:'Filtro & óleo',ncm:'84212300',origin:'0',gtin:'SEM GTIN',cest:''};
const item={sku,unit:'UN',quantity_milli:0,value_centavos:0,revision:23};
const entry={operation_id:sale,recorded_at:at,original_id:'',kind:'SALE',unit:'UN',sku,quantity_delta_milli:-1250,value_delta_centavos:-1000,
  cost_centavos:1000,revenue_centavos:2500,expense_centavos:0,adjustment_centavos:0};
const form={scenario:'SIMPLES_RESALE_CASH_2026',issued_at:'2026-11-02T08:00',series:'12',number:'51',numeric_code:'48261537',
  issuer_ie:'001234567',issuer_postal_code:'78890000',issuer_street:'Rua do Teste',issuer_number:'1',issuer_district:'Bairro Teste',
  buyer_cnpj:'ZZBUYER0000140',buyer_postal_code:'78890001',buyer_street:'Rua Teste',buyer_number:'S/N',buyer_district:'Ficção',consumer_document:'',confirmed:true};
const anonymous={...form,buyer_cnpj:'',buyer_postal_code:'',buyer_street:'',buyer_number:'',buyer_district:''};
const digest=value=>createHash('sha256').update(value).digest('hex');
const pis='<PIS><PISOutr><CST>49</CST><vBC>0.00</vBC><pPIS>0.00</pPIS><vPIS>0.00</vPIS></PISOutr></PIS>';
const cofins='<COFINS><COFINSOutr><CST>49</CST><vBC>0.00</vBC><pCOFINS>0.00</pCOFINS><vCOFINS>0.00</vCOFINS></COFINSOutr></COFINS>';
const locality='<cMun>5107925</cMun><xMun>SORRISO</xMun><UF>MT</UF>';
const country='<cPais>1058</cPais><xPais>BRASIL</xPais>';
function qrFixture(key) {
  return '<infNFeSupl><qrCode>https://example.invalid/qr?p='+key+'|3|2</qrCode>'+
    '<urlChave>https://example.invalid/consulta</urlChave></infNFeSupl>';
}
function fixtureXML(model) {
  const dv=model==='55'?'3':'6';
  const key='512611'+place.cnpj+model+'012000000051148261537'+dv;
  const buyer=model==='55'?'<dest><CNPJ>'+form.buyer_cnpj+'</CNPJ><xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome><enderDest><xLgr>Rua Teste</xLgr><nro>S/N</nro><xBairro>Ficção</xBairro>'+locality+'<CEP>78890001</CEP>'+country+'</enderDest><indIEDest>9</indIEDest></dest>':'';
  return '<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe versao="4.00" Id="NFe'+key+'">'+
    '<ide><cUF>51</cUF><cNF>48261537</cNF><natOp>VENDA DE MERCADORIA</natOp><mod>'+model+'</mod><serie>12</serie><nNF>51</nNF><dhEmi>2026-11-02T08:00:00-04:00</dhEmi>'+
    '<tpNF>1</tpNF><idDest>1</idDest><cMunFG>5107925</cMunFG><tpImp>'+(model==='55'?'1':'4')+'</tpImp><tpEmis>1</tpEmis><cDV>'+dv+'</cDV><tpAmb>2</tpAmb>'+
    '<finNFe>1</finNFe><indFinal>1</indFinal><indPres>1</indPres><indIntermed>0</indIntermed><procEmi>0</procEmi><verProc>AbastevoBeta1</verProc></ide>'+
    '<emit><CNPJ>'+place.cnpj+'</CNPJ><xNome>Empresa de teste</xNome><enderEmit><xLgr>Rua do Teste</xLgr><nro>1</nro><xBairro>Bairro Teste</xBairro>'+locality+'<CEP>78890000</CEP>'+country+'</enderEmit><IE>001234567</IE><CRT>1</CRT></emit>'+buyer+
    '<det nItem="1"><prod><cProd>FILTRO-01</cProd><cEAN>SEM GTIN</cEAN><xProd>'+
    (model==='55'?'Filtro &amp; óleo':'NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL')+'</xProd>'+
    '<NCM>84212300</NCM><CFOP>5102</CFOP><uCom>UN</uCom><qCom>1.250</qCom><vUnCom>20.0000000000</vUnCom><vProd>25.00</vProd>'+
    '<cEANTrib>SEM GTIN</cEANTrib><uTrib>UN</uTrib><qTrib>1.250</qTrib><vUnTrib>20.0000000000</vUnTrib><indTot>1</indTot></prod>'+
    '<imposto><ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>'+pis+cofins+'</imposto></det>'+
    '<total><ICMSTot><vBC>0.00</vBC><vICMS>0.00</vICMS><vICMSDeson>0.00</vICMSDeson><vFCP>0.00</vFCP><vBCST>0.00</vBCST>'+
    '<vST>0.00</vST><vFCPST>0.00</vFCPST><vFCPSTRet>0.00</vFCPSTRet><vProd>25.00</vProd>'+
    '<vFrete>0.00</vFrete><vSeg>0.00</vSeg><vDesc>0.00</vDesc><vII>0.00</vII><vIPI>0.00</vIPI><vIPIDevol>0.00</vIPIDevol>'+
    '<vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS><vOutro>0.00</vOutro><vNF>25.00</vNF></ICMSTot></total>'+
    '<transp><modFrete>9</modFrete></transp><pag><detPag><indPag>0</indPag><tPag>01</tPag><vPag>25.00</vPag></detPag></pag></infNFe>'+
    (model==='65'?qrFixture(key):'')+'</NFe>';
}
function refs(model) {
  return {draft_id:draft,sale_id:sale,legal_entity_id:company.id,entity_revision:4,establishment_id:place.id,establishment_revision:3,
    product_revision:2,sku,model};
}
function result(model,xml=fixtureXML(model)) {
  return {...refs(model),quantity_milli:1250,amount_centavos:2500,unit:'UN',layout:'4.00',environment:2,issuance:'BLOCKED',
    signed:false,reserved:false,xml,sha256:digest(xml)};
}
async function fixture({model='55',authority=actor,product={},amount=2500,units=1250,routes={},write=false,stock=false}={}) {
  const overview={items:[item],drafts:[{operation_id:draft,sale_id:sale,model,recorded_at:at}],entries:[{...entry,revenue_centavos:amount,quantity_delta_milli:-units}],
    billing:{state:write?'DISABLED':'UNPAID',can_write:write,plan:'',sales:false,portal_url:''},more:false,next_cursor:''};
  const current={status:'DECLARED',sku,unit:'UN',revision:2,issuance:'BLOCKED',profile,ncm_reference:{edition:'2026-12-10',listed:true},
    ...(!stock&&{draft:{draft_id:draft,sale_id:sale,model,quantity_milli:units,amount_centavos:amount}}),...product};
  const endpoints={'fiscal/overview/read':overview,'fiscal/products/read':current,[entities]:{items:[company],next_cursor:''},
    [places]:{items:[place],next_cursor:''},[path]:result(model),...routes};
  const calls=[],lost=[];
  const c=new Fiscal({async privatePost(url,body,signal){
    assert.ok(url.startsWith(base));
    const p=url.slice(base.length);
    calls.push({path:p,body,signal});
    return typeof endpoints[p]==='function'?endpoints[p](body):endpoints[p];
  }},()=>{},e=>lost.push(e),()=>assert.fail('no navigation'));
  c.select(authority);
  await c.load();
  await c.productRead(stock?{sku}:{draft_id:draft});
  return {c,calls,lost};
}
async function ready(options) {
  const f=await fixture(options);
  await f.c.previewEntities(false,'goods');
  await f.c.previewPlaces(company.id,false,'goods');
  f.c.previewPlace(place.id,'goods');
  return f;
}

test('B-BR-FIS-031 gates the preview on whole permissions, a synthetic operator and a saved eligible draft',async()=>{
  for(const options of [{stock:true},{model:'65',amount:1000000},
    {authority:{...actor,permissions:[access],scoped:[legal]}},{authority:{...actor,permissions:[legal],scoped:[access]}},
    ...['PILOT',undefined].map(dataMode=>({authority:{...actor,organization:{...actor.organization,dataMode}}})),
    ...[{origin:'1'},{ncm:'27101234'},{cest:'0123456'}].map(patch=>({product:{profile:{...profile,...patch}}})),
    {product:{ncm_reference:{edition:'2026-12-10',listed:false}}}]){
    const {c,calls}=await ready(options);
    assert.equal(c.goodsAccess,false);
    await c.prepareGoods(form);
    assert.ok(!calls.some(row=>[entities,places,path].includes(row.path)));
  }
  assert.equal((await fixture({model:'65',amount:999999})).c.goodsAccess,true);
  assert.equal((await fixture({model:'55',amount:1000000})).c.goodsAccess,true);
});

test('goods filters incompatible legal names without removing DPS providers or losing the next page',async()=>{
  const invalid=['A','Á'.repeat(61),'a'.repeat(120),' A','A ','a\u00adb','a\u00a0b','Acme Ω'];
  const rows=invalid.map((legal_name,i)=>({...company,id:uuid(100+i),legal_name}));
  const page={items:rows,next_cursor:'next'};
  const raw=await companies({privatePost:async()=>page},base,new AbortController().signal,null);
  assert.deepEqual(raw.items.map(v=>v.name),invalid);
  const valid=['ÁB','É'.repeat(60)];
  const {c,calls}=await fixture({routes:{[entities]:({cursor})=>cursor?
    {items:valid.map((legal_name,i)=>({...company,id:uuid(200+i),legal_name})),next_cursor:''}:page}});
  await c.previewEntities(false,'goods');
  assert.deepEqual(c.state.goods.entities.items,[]);
  assert.equal(c.state.goods.entities.next,'next');
  for(const row of rows)await c.previewPlaces(row.id,false,'goods');
  assert.equal(calls.at(-1).path,entities);
  await c.previewEntities(true,'goods');
  assert.deepEqual(c.state.goods.entities.items.map(v=>v.name),valid);
});

test('B-BR-FIS-280 the whole document, all item shares and each payment agree even with a fresh digest',async()=>{
  const model='55', ids=[sale,uuid(40)];
  const document={external_number:'180',model,total_centavos:5002,discount_centavos:2,freight_centavos:4,
    items:ids.map(sale_id=>({sale_id,sku,unit:'UN',amount_centavos:2500,quantity_milli:1250,product_revision:2,
      discount_centavos:1,freight_centavos:2})),
    payments:[{method:'CASH',amount_centavos:2500},{method:'PIX',amount_centavos:2502}]};
  const view={items:[item],drafts:[{operation_id:draft,sale_id:sale,document_id:sale,model,recorded_at:at}],
    entries:ids.map((operation_id,n)=>({...entry,operation_id,document_id:sale,line_number:n+1,revenue_centavos:2501})),
    billing:{state:'DISABLED',can_write:true,plan:'',sales:false,portal_url:''},more:false,next_cursor:''};
  const product={draft:{draft_id:draft,sale_id:sale,model,quantity_milli:1250,amount_centavos:2501,document}};
  const xml=fixtureXML(model)
    .replace('<vProd>25.00</vProd><vFrete>0.00','<vProd>50.00</vProd><vFrete>0.04')
    .replace('<vDesc>0.00','<vDesc>0.02').replace('<vNF>25.00','<vNF>50.02').replace('<modFrete>9','<modFrete>0')
    .replace('<indTot>','<vFrete>0.02</vFrete><vDesc>0.01</vDesc><indTot>')
    .replace(/<det nItem="1">.*?<\/det>/,v=>v+v.replace('nItem="1"','nItem="2"'))
    .replace('</pag>','<detPag><indPag>0</indPag><tPag>17</tPag><vPag>25.02</vPag><card><tpIntegra>1</tpIntegra>'+
      '<CNPJ>ZZADQUIRENTE04</CNPJ><cAut>SIMULADO-2</cAut></card></detPag></pag>');
  for(const [before,after] of [['',''],['nItem="2"','nItem="1"'],['<vFrete>0.02','<vFrete>0.01'],['<vNF>50.02','<vNF>50.00'],
    ['<vDesc>0.01','<vDesc>0.00'],['<vPag>25.02','<vPag>25.00'],['SIMULADO-2','SIMULADO-3'],['<tpIntegra>1','<tpIntegra>2']]){
    const changed=xml.replace(before,after);
    const response={...result(model,changed),amount_centavos:5002,document};
    const {c,calls}=await ready({product,routes:{'fiscal/overview/read':view,[path]:response}});
    await c.prepareGoods(form);
    assert.deepEqual(calls.at(-1).body.document_items,ids.map(sale_id=>({sale_id,sku,product_revision:2})));
    assert.equal(!!c.state.goods?.result,!before,before);
  }
});

test('B-BR-FIS-048 adds the QR rehearsal flag only to the 24 model 65 fields, with 19 response fields and no entitlement',async()=>{
  for(const model of ['55','65']){
    const {c,calls}=await ready({model});
    assert.equal(c.writable,false);
    assert.equal(c.goodsAccess,true);
    const values=model==='55'?form:anonymous;
    await c.prepareGoods(values);
    const {confirmed,consumer_document,...fields}=values;
    assert.equal(calls.at(-1).path,path);
    assert.equal(Object.keys(calls.at(-1).body).length,model==='65'?25:24);
    assert.deepEqual(calls.at(-1).body,{...refs(model),...fields,issued_at:'2026-11-02T08:00:00-04:00',series:12,number:51,
      ...(model==='65'?{include_qr_preview:true}:{})});
    assert.equal(Object.keys(result(model)).length,19);
    assert.ok(c.state.goods?.result?.xml===fixtureXML(model));
    assert.equal(c.state.goods.result.sha256,result(model).sha256);
    assert.equal(c.state.preview,null);
    c.editPreview('goods');
    assert.equal(c.state.goods.result,null);
    c.closePreview('goods');
    assert.equal(c.state.goods,null);
    assert.equal(c.state.product.revision,2);
  }
});

test('QR mode and URLs cannot be supplied by the form and no fallback follows an incompatible response',async()=>{
  for(const model of ['55','65']){
    const {c,calls}=await ready({model});
    for(const extra of [{include_qr_preview:true},{include_qr_preview:false},{include_qr_preview:null},
      {qrCode:'PRIVATE'},{urlChave:'PRIVATE'},{qr_host:'PRIVATE'}]){
      await c.prepareGoods({...(model==='55'?form:anonymous),...extra});
    }
    assert.equal(calls.filter(row=>row.path===path).length,0);
  }
  const {c,calls}=await ready({model:'65',routes:{[path]:()=>{throw new ApiError('invalid');}}});
  await c.prepareGoods(anonymous);
  await c.retry();
  assert.equal(calls.filter(row=>row.path===path).length,1);
  assert.equal(calls.at(-1).body.include_qr_preview,true);
  assert.equal(c.state.goods,null);
  assert.equal(c.retryable,false);
});

const label='<xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome><indIEDest>9</indIEDest></dest>';
const withDest=(xml,dest)=>xml.replace('</emit><det ','</emit>'+dest+'<det ');
// Keep one unit at the changed amount, so that the price stays exact.
const priced=(xml,cents)=>{
  const total=(cents/100).toFixed(2), unit=(cents/125).toFixed(10);
  return xml.replaceAll('20.0000000000',unit).replaceAll('25.00',total);
};

test('B-BR-FIS-100 keeps the server scenario periods and names one scenario per date',()=>{
  const source=readFileSync(new URL('../../backend/internal/modules/fiscalissuance/domain/goods/scenario.go',import.meta.url),'utf8');
  const ids=Object.fromEntries([...source.matchAll(/(Scenario\w*)\s+= "([A-Z0-9_]+)"/g)].map(v=>[v[1],v[2]]));
  const rows=[...source.matchAll(/\{(Scenario\w*), "([\d-]+)", "([\d-]+)"\}/g)].map(v=>({id:ids[v[1]],from:v[2],until:v[3]}));
  assert.equal(rows.length,2);
  assert.deepEqual(SCENARIOS.map(({id,from,until})=>({id,from,until})),rows);
  for(const [date,id] of [['2025-12-31',''],['2026-01-01','SIMPLES_RESALE_CASH_2026'],['2026-12-31','SIMPLES_RESALE_CASH_2026'],
    ['2027-01-01','SIMPLES_RESALE_CASH_2027_PRE_RTC'],['2027-02-28','SIMPLES_RESALE_CASH_2027_PRE_RTC'],['2027-03-01',''],['','']]){
    assert.equal(scenarioAt(date)?.id??'',id,date);
  }
});

test('B-BR-FIS-100 sends the 2027 period once its date arrives and never beyond it',async t=>{
  t.mock.timers.enable({apis:['Date'],now:Date.parse('2027-03-10T12:00:00Z')});
  const scenario='SIMPLES_RESALE_CASH_2027_PRE_RTC';
  const prefix='512702'+place.cnpj+'55'+'0120000000511'+'48261537';
  let sum=0;
  for(let i=0;i<prefix.length;i++)sum+=(prefix.charCodeAt(prefix.length-1-i)-48)*(2+i%8);
  const digit=String(11-sum%11>=10?0:11-sum%11);
  const old=/Id="NFe([0-9A-Z]{44})"/.exec(fixtureXML('55'))[1];
  const xml=fixtureXML('55').replace(old,prefix+digit).replace('<cDV>3','<cDV>'+digit).replace('2026-11-02T08:00:00','2027-02-28T23:59:59');
  const {c,calls}=await ready({routes:{[path]:result('55',xml)}});
  for(const patch of [{issued_at:'2027-03-01T00:00',scenario},{issued_at:'2027-02-28T23:59:59'},{scenario},{issued_at:'2025-12-31T23:59:59'}]){
    await c.prepareGoods({...form,...patch});
    assert.ok(!calls.some(row=>row.path===path),Object.values(patch).join(' '));
  }
  await c.prepareGoods({...form,issued_at:'2027-02-28T23:59:59',scenario});
  assert.equal(calls.at(-1).body.scenario,scenario);
  assert.equal(c.state.goods.result.xml,xml);
});

test('B-BR-FIS-101 checks CPF digits and the MT limit at the exact centavo',async()=>{
  for(const [value,valid] of [['52998224725',true],['00000000191',true],['52998224724',false],['52998224735',false],['11111111111',false],
    ['00000000000',false],['5299822472',false],['529.982.247-25',false],['５２９９８２２４７２５',false],['',false]])assert.equal(cpf(value),valid,value);
  assert.deepEqual([99999,100000].map(consumerRequired),[false,true]);
  for(const [amount,document,sent] of [[99999,'',true],[99999,'52998224725',true],[100000,'',false],[100000,'52998224725',true],
    [100000,'ZZBUYER0000140',true],[999999,'52998224725',true],[100000,'52998224724',false],[100000,place.cnpj,false],[2500,'529.982.247-25',false]]){
    const dest=document?'<dest>'+(document.length===11?'<CPF>'+document+'</CPF>':'<CNPJ>'+document+'</CNPJ>')+label:'';
    const xml=withDest(priced(fixtureXML('65'),amount),dest);
    const {c,calls}=await ready({model:'65',amount,routes:{[path]:{...result('65',xml),amount_centavos:amount}}});
    await c.prepareGoods({...anonymous,consumer_document:document});
    const requests=calls.filter(row=>row.path===path);
    assert.equal(requests.length,sent?1:0,amount+' '+document);
    if(!sent)continue;
    assert.equal(Object.hasOwn(requests[0].body,'consumer_document'),!!document);
    assert.equal(requests[0].body.consumer_document,document||undefined);
    assert.equal(c.state.goods?.result?.xml,xml,amount+' '+document);
  }
  const invoice=await ready();
  await invoice.c.prepareGoods({...form,consumer_document:'52998224725'});
  assert.ok(!invoice.calls.some(row=>row.path===path));
});

test('B-BR-FIS-101 refuses a response that drops, swaps or adds consumer data',async()=>{
  const dest='<dest><CPF>52998224725</CPF>'+label, plain=fixtureXML('65');
  for(const [document,altered] of [['',withDest(plain,dest)],['52998224725',plain],
    ...[dest.replace('52998224725','00000000191'),dest.replaceAll('CPF','CNPJ'),dest.replace('NF-E EMITIDA','PRIVATE EMITIDA'),
      dest.replace('</CPF>','</CPF><IE>1</IE>'),dest.replace('indIEDest>9','indIEDest>1'),dest+dest,
      dest.replace('<indIEDest>','<enderDest></enderDest><indIEDest>')].map(value=>['52998224725',withDest(plain,value)])]){
    const {c}=await ready({model:'65',routes:{[path]:result('65',altered)}});
    await c.prepareGoods({...anonymous,consumer_document:document});
    assert.ok(c.state.goods===null);
    assert.doesNotMatch(c.state.message,/PRIVATE|52998224725|<NFe/);
  }
});

test('model 65 requires the single inert sibling, independently of an otherwise correct digest',async()=>{
  const model='65', xml=fixtureXML(model), key=/Id="NFe([0-9A-Z]{44})"/.exec(xml)[1];
  const group=qrFixture(key), omitted=xml.replace(group,'');
  const qr=/<qrCode>[^<]+<\/qrCode>/.exec(group)[0], lookup=/<urlChave>[^<]+<\/urlChave>/.exec(group)[0];
  const cases=[omitted,xml.replace(group,group+group),omitted.replace('</infNFe>',group+'</infNFe>'),
    xml.replace(group,group.replace(qr+lookup,lookup+qr)),xml.replace(qr,''),xml.replace(lookup,''),
    xml.replace(qr,qr+qr),xml.replace(lookup,lookup+lookup),xml.replace(qr,'<a>PRIVATE</a>'),
    xml.replace('example.invalid/qr','example.invalid.private/qr'),xml.replace('example.invalid/consulta','private.invalid/consulta'),
    xml.replace('https://example.invalid/qr','http://example.invalid/qr'),xml.replace('/qr?p=', '/qr?x='),
    xml.replace(group,qrFixture(key.slice(0,-1)+'7')),xml.replace('|3|2','|2|2'),xml.replace('|3|2','|3|1'),
    xml.replace('|3|2','%7C3%7C2'),xml.replace('|3|2','|3|2|PRIVATE'),xml.replace('<infNFeSupl>','<infNFeSupl id="1">'),
    xml.replace('<qrCode>','<qrCode><![CDATA[').replace('</qrCode>',']]></qrCode>'),
    xml.replace('</infNFe>',qr+'</infNFe>'),xml.replace('</infNFe>',lookup+'</infNFe>'),
    xml+'\n',xml.replace(group,' '+group),xml.replace(group,group.replace('</infNFeSupl>',' </infNFeSupl>')),
    xml.replace('https://example.invalid/qr','HTTPS://example.invalid/qr'),xml.replace('example.invalid/qr','example.invalid:443/qr'),
    xml.replace('example.invalid/qr','user@example.invalid/qr'),xml.replace('example.invalid/qr','exampleXinvalid/qr'),
    xml.replace('/consulta</urlChave>','/consulta#a</urlChave>'),xml.replace(group,qrFixture('')),xml.replace(group,qrFixture(key+'0')),
    xml.replace('</NFe>','<Signature/></NFe>'),xml.replaceAll(key,key.slice(0,-1)+'7').replace('<cDV>6','<cDV>7')];
  for(const [i,altered] of cases.entries()){
    assert.ok(altered!==xml,'distinct mutation '+i);
    const {c,calls}=await ready({model,routes:{[path]:result(model,altered)}});
    await c.prepareGoods(anonymous);
    assert.ok(c.state.goods===null,'reject changed supplemental data '+i);
    assert.equal(calls.filter(row=>row.path===path).length,1);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/PRIVATE|ZZTEST|qrCode|https?:|<NFe|FILTRO/i);
  }
  const {c}=await ready({model,routes:{[path]:{...result(model),sha256:digest(omitted)}}});
  await c.prepareGoods(anonymous);
  assert.ok(c.state.goods===null,'digest must cover the entire XML');
});

test('model 55 never accepts a supplementary NFC-e element even if the key and digest agree',async()=>{
  const xml=fixtureXML('55'), key=/Id="NFe([0-9A-Z]{44})"/.exec(xml)[1];
  const {c}=await ready({routes:{[path]:result('55',xml.replace('</NFe>',qrFixture(key)+'</NFe>'))}});
  await c.prepareGoods(form);
  assert.ok(c.state.goods===null);
  assert.equal(c.retryable,false);
});

test('no implicit profile or buyer, extra keys, altered numbers, invalid address or local clock',async()=>{
  const {c,calls}=await ready();
  for(const patch of [{confirmed:false},{scenario:''},{scenario:'OTHER'},{operation_id:uuid(8)},{amount_centavos:25},{provider_cnpj:place.cnpj},
    {series:'0'},{series:'890'},{number:'0'},{number:'1000000000'},{numeric_code:'11111111'},{numeric_code:'34567890'},{numeric_code:'00000051'},
    {numeric_code:'123'},{issued_at:'2026-02-29T00:00'},{issued_at:'2027-01-01T00:00'},{issued_at:'2026-01-01T08:00:00Z'},
    {issuer_ie:'000000000'},{issuer_ie:'12345678'},{issuer_postal_code:'00000000'},{issuer_street:'a'},{issuer_street:' a'},
    {issuer_number:'1 '.repeat(40)},{issuer_district:'A🌐'},{buyer_cnpj:place.cnpj},{buyer_cnpj:'ZZBUYER0000141'},
    {buyer_postal_code:''},{buyer_number:''},{buyer_district:'A\nB'},{buyer_street:'A'.repeat(61)}]){
    await c.prepareGoods({...form,...patch});
    assert.ok(!calls.some(row=>row.path===path),Object.keys(patch).join(','));
  }
  const other=await ready({model:'65'});
  for(const key of Object.keys(anonymous).filter(k=>k.startsWith('buyer_'))){
    await other.c.prepareGoods({...anonymous,[key]:form[key]});
    assert.ok(!other.calls.some(row=>row.path===path));
  }
});

test('fails closed on stale identities, modified digest, contradictory XML and signed or reserved results',async()=>{
  const xml=fixtureXML('55');
  for(const patch of [...Object.entries(refs('55')).map(([k,v])=>({[k]:typeof v==='number'?v+1:uuid(98)})),
    {layout:'4.01'},{environment:1},{issuance:'SENT'},{reserved:true},{signed:true},{quantity_milli:1251},{amount_centavos:2501},
    {unit:'KG'},{extra:'private'},{sha256:'0'.repeat(64)},{sha256:digest(xml).toUpperCase()},
    ...['<script>private</script>',xml.replace('</NFe>','<Signature/></NFe>'),xml.replace('</infNFe>','<infNFeSupl/></infNFe>'),
      xml.replace('<tpAmb>2','<tpAmb>1'),xml.replace('<mod>55','<mod>65'),xml.replace('FILTRO-01','OTHER'),xml.replace('84212300','01234567'),
      xml.replace('1.250','1.251'),xml.replace('25.00','0.25'),xml.replace('ZZBUYER0000140',place.cnpj),xml.replace('Filtro','Outro'),
      xml.replace('1482615373','1482615377').replace('<cDV>3','<cDV>7'),
      xml.replace('<tpAmb>2','<tpAmb>1</tpAmb><tpAmb>2')].map(xml=>({xml,sha256:digest(xml)}))]){
    const {c}=await ready({routes:{[path]:{...result('55'),...patch}}});
    await c.prepareGoods(form);
    assert.equal(c.state.goods,null);
    assert.equal(c.retryable,false);
    assert.doesNotMatch(c.state.message,/ZZTEST|private|<NFe|FILTRO/);
  }
});

test('scenario and contribution groups are checked even when the modified XML digest is correct',async()=>{
  for(const model of ['55','65']){
    const xml=fixtureXML(model);
    const changes=[['<indPres>1','<indPres>2'],['<indFinal>1','<indFinal>0'],['<indIntermed>0','<indIntermed>1'],
      ['<indIntermed>0</indIntermed>',''],['<idDest>1','<idDest>2'],['<finNFe>1','<finNFe>4'],
      ['<indPag>0','<indPag>1'],['<modFrete>9','<modFrete>1'],['<vPIS>0.00</vPIS><vCOFINS>0.00','<vPIS>0.01</vPIS><vCOFINS>0.00'],
      ['<vCOFINS>0.00</vCOFINS><vOutro>','<vCOFINS>0.01</vCOFINS><vOutro>']];
    for(const [name,group] of [['PIS',pis],['COFINS',cofins]]) {
      changes.push([group,''],[group,group+group],[group,group.replace('49','08')],[group,group.replace('0.00','1.00')],
        [group,group.replace('<p'+name+'>0.00','<p'+name+'>0.01')],[group,group.replace('<v'+name+'>0.00','<v'+name+'>0.01')]);
    }
    for(const [original,change] of changes){
      const altered=xml.replace(original,change);
      assert.notEqual(altered,xml);
      const {c}=await ready({model,routes:{[path]:result(model,altered)}});
      await c.prepareGoods(model==='55'?form:anonymous);
      assert.ok(!c.state.goods,original);
      assert.equal(c.retryable,false);
    }
  }
});

test('fractional prices use ten decimals with half-up rounding and no floating-point conversion',async()=>{
  const xml=fixtureXML('55').replaceAll('1.250','4.096').replaceAll('25.00','0.01').replaceAll('20.0000000000','0.0024414063');
  for(const correct of [true,false]){
    const reply={...result('55',correct?xml:xml.replaceAll('0.0024414063','0.0024414062')),amount_centavos:1,quantity_milli:4096};
    const {c}=await ready({units:4096,amount:1,routes:{[path]:reply}});
    await c.prepareGoods(form);
    assert.equal(c.state.goods?.result.xml,correct?xml:undefined);
  }
  assert.equal((await fixture({units:1,amount:10000000000})).c.goodsAccess,false);
});

test('changing a product invalidates the preview until a verified save refreshes the declaration',async()=>{
  let saved=false;
  const op=uuid(72);
  const {c,calls}=await ready({write:true,routes:{
    'fiscal/products/read':()=>({status:'DECLARED',sku,unit:'UN',revision:saved?3:2,issuance:'BLOCKED',profile,
      ncm_reference:{edition:'2026-12-10',listed:true},draft:{draft_id:draft,sale_id:sale,model:'55',quantity_milli:1250,amount_centavos:2500}}),
    'fiscal/products/save':()=>{saved=true;return {operation_id:op,replayed:false};},
  }});
  await c.prepareGoods(form);
  assert.ok(c.state.goods.result);
  c.editProduct();
  assert.equal(c.goodsAccess,false);
  assert.equal(c.state.goods,null);
  await c.previewEntities(false,'goods');
  assert.equal(calls.at(-1).path,path);
  await c.productSave({...profile,gtin:'',noGtin:true,confirmed:true},op);
  assert.equal(c.state.product.revision,3);
  assert.equal(c.goodsAccess,true);
  assert.equal(c.state.goods,null);
  assert.deepEqual(calls.slice(-2).map(v=>v.path),['fiscal/products/save','fiscal/products/read']);
});

test('stale drafts, conflicts and session loss discard the form without retaining a retry',async()=>{
  for(const [kind,code] of [['denied','NOT_FOUND'],['denied','FORBIDDEN'],['fresh',''],['invalid',''],['conflict',''],['unavailable','']]){
    const {c,lost}=await ready({routes:{[path]:()=>{throw new ApiError(kind,code);}}});
    await c.prepareGoods(form);
    assert.equal(c.state.goods,null);
    assert.equal(c.state.product,null);
    assert.equal(c.retryable,false);
    assert.equal(lost.length,kind==='fresh'?1:0);
  }
});

test('late answers never revive closed, edited or replaced data',async()=>{
  for(const model of ['55','65']){
    for(const action of [c=>c.editPreview('goods'),c=>c.closePreview('goods'),c=>c.closeProduct(),c=>c.editProduct(),c=>c.clear(),
      c=>c.select({...actor,organization:{...actor.organization,id:uuid(42)}})]){
      const pending=deferred(), values=model==='55'?form:anonymous;
      const {c,calls}=await ready({model,routes:{[path]:()=>pending.promise}});
      const request=c.prepareGoods(values);
      await c.prepareGoods(values);
      action(c);
      pending.resolve(result(model));
      await request;
      assert.equal(calls.filter(row=>row.path===path).length,1);
      assert.ok(!c.state.goods?.result);
    }
  }
});

test('profile and sale changes discard the XML before uncertain writes, even when retry remains available',async()=>{
  for(const route of ['fiscal/products/save','fiscal/entries/post']){
    const pending=deferred();
    const {c}=await ready({write:true,routes:{[route]:()=>pending.promise}});
    await c.prepareGoods(form);
    assert.ok(c.state.goods?.result);
    const posting=route==='fiscal/products/save'?c.productSave({...profile,gtin:'',noGtin:true,confirmed:true},uuid(73)):c.correct('RETURN',sale,uuid(73));
    assert.equal(c.state.goods,null);
    pending.reject(new ApiError('unavailable'));
    await posting;
    assert.equal(c.retryable,true);
    assert.equal(c.state.goods,null);
  }
});
