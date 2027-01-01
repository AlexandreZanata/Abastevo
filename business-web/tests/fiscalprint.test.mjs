import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { compile, root } from './support.mjs';

const {load,cleanup}=compile();
process.on('exit',cleanup);
const {ITEM_COLUMNS,MARK,cut,paginate,printout,wrapped}=await load('fiscalprint');
const label='NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL';
const zero='<vBC>0.00</vBC><vICMS>0.00</vICMS><vBCST>0.00</vBCST><vST>0.00</vST><vFrete>0.00</vFrete><vSeg>0.00</vSeg>'+
  '<vDesc>0.00</vDesc><vIPI>0.00</vIPI><vOutro>0.00</vOutro>';
const place=(tag,street='Rua &lt;teste&gt; &amp; apoio')=>'<'+tag+'><xLgr>'+street+'</xLgr><nro>S/N</nro><xBairro>Centro</xBairro>'+
  '<cMun>5107925</cMun><xMun>SORRISO</xMun><UF>MT</UF><CEP>78890000</CEP></'+tag+'>';
function det(n,{sku='MESA-01',text='Mesa',price='20.4880000000'}={}) {
  return '<det nItem="'+n+'"><prod><cProd>'+sku+'</cProd><xProd>'+text+'</xProd><NCM>94033000</NCM><CFOP>5102</CFOP><uCom>M</uCom>'+
    '<qCom>1234.250</qCom><vUnCom>'+price+'</vUnCom><vProd>25287.31</vProd><uTrib>M</uTrib><qTrib>1234.250</qTrib><vUnTrib>'+price+'</vUnTrib></prod>'+
    '<imposto><ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS></imposto></det>';
}
function goods(model,items=[det(1)]) {
  const key='512612ZZTEST00000101'+model+'0010000000071482615370', total=(2528731*items.length/100).toFixed(2);
  return '<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe versao="4.00" Id="NFe'+key+'"><ide><natOp>VENDA DE MERCADORIA</natOp><mod>'+model+
    '</mod><serie>1</serie><nNF>7</nNF><dhEmi>2026-12-22T11:00:09-04:00</dhEmi><tpNF>1</tpNF><tpEmis>1</tpEmis><tpAmb>2</tpAmb></ide>'+
    '<emit><CNPJ>ZZTEST00000101</CNPJ><xNome>Oficina sintética</xNome>'+place('enderEmit')+'<IE>000000001</IE></emit>'+
    (model==='55'?'<dest><CNPJ>ZZBUYER0000140</CNPJ><xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome>'+place('enderDest','Rua do comprador')+'</dest>':'')+
    items.join('')+'<total><ICMSTot>'+zero+'<vProd>'+total+'</vProd><vNF>'+total+'</vNF></ICMSTot></total><transp><modFrete>9</modFrete></transp>'+
    '<pag><detPag><tPag>01</tPag><vPag>'+total+'</vPag></detPag></pag></infNFe>'+
    (model==='65'?'<infNFeSupl><qrCode>https://example.invalid/qr?p='+key+'|3|2</qrCode><urlChave>https://example.invalid/consulta</urlChave></infNFeSupl>':'')+'</NFe>';
}
function dps({text='Manutenção &lt;teste&gt; &amp; revisão',competence='2026-11-01',rtc=true}={}) {
  return '<DPS xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.02"><infDPS Id="DPS1"><tpAmb>2</tpAmb><dhEmi>2026-11-02T08:00:00-04:00</dhEmi>'+
    '<serie>1</serie><nDPS>7</nDPS><dCompet>'+competence+'</dCompet><tpEmit>1</tpEmit><finNFSe>0</finNFSe><cLocEmi>5107925</cLocEmi><prest><CNPJ>ZZTEST00000101</CNPJ>'+
    '<regTrib><opSimpNac>3</opSimpNac><regApTribSN>1</regApTribSN><regEspTrib>0</regEspTrib></regTrib></prest><toma><CNPJ>ZZBUYER0000140</CNPJ>'+
    '<xNome>Compradora sintética</xNome><end><endNac><cMun>5107925</cMun><CEP>78890000</CEP></endNac><xLgr>Rua Sintética</xLgr><nro>2</nro><xBairro>Bairro</xBairro></end></toma>'+
    '<indDest>0</indDest><serv><locPrest><cLocPrestacao>5107925</cLocPrestacao></locPrest><cServ><cTribNac>140101</cTribNac><cNBS>120012000</cNBS><xDescServ>'+text+'</xDescServ></cServ></serv>'+
    '<valores><vServPrest><vServ>165.00</vServ></vServPrest><trib><tribMun><tribISSQN>1</tribISSQN><tpRetISSQN>1</tpRetISSQN></tribMun><totTrib><pTotTribSN>6.07</pTotTribSN></totTrib></trib></valores>'+
    (rtc?'<IBSCBS><indFinal>0</indFinal><cIndOp>050101</cIndOp><valores><trib><CST>000</CST><cClassTrib>000001</cClassTrib></trib></valores></IBSCBS>':'')+'</infDPS></DPS>';
}
const flat=value=>JSON.stringify(value);
function cell(sheet,title,name) {
  const part=sheet.parts.find(p=>p.kind==='cells'&&p.title===title);
  return part.cells.find(c=>c.label===name)?.value;
}

test('B-BR-FIS-180 marks every page of every layout and exposes no choice about it',()=>{
  assert.equal(MARK,'SEM VALOR FISCAL');
  const many=Array.from({length:120},(_,i)=>det(i+1));
  for(const xml of [goods('55'),goods('55',many),goods('65'),goods('65',many),dps()]) {
    for(const width of [80,58]) {
      const paper=printout(xml,width);
      assert.ok(paper.sheets.length>=1);
      for(const [i,sheet] of paper.sheets.entries()) {
        assert.equal(sheet.mark,'PRÉVIA SEM EMISSÃO · SEM VALOR FISCAL');
        assert.equal(sheet.page,'Página '+(i+1)+' de '+paper.sheets.length);
      }
      assert.ok(Object.isFrozen(paper.sheets[0]));
    }
  }
  assert.equal(printout.length,2);
  const source=fs.readFileSync(path.join(root,'src/fiscalprintpanel.ts'),'utf8');
  // The renderer writes the mark itself instead of trusting a caller.
  assert.equal(source.match(/sheet\.mark/g)?.length,2);
  assert.doesNotMatch(source,/localStorage|sessionStorage|console\.|clipboard|innerHTML|createObjectURL|history\.|<svg|canvas|'img'|'a'|location/);
});

test('B-BR-FIS-181 reads each DANFE value from the XML and keeps absent fields as a dash',()=>{
  const {kind,title,sheets}=printout(goods('55'));
  assert.equal(kind,'a4');
  assert.equal(title,'DANFE · modelo 55');
  assert.equal(sheets.length,1);
  const [sheet]=sheets, text=flat(sheet);
  for(const value of ['Oficina sintética','Rua <teste> & apoio, S/N','ZZ.TES.T00/0001-01','ZZ.BUY.ER0/0001-40','78.890-000','SORRISO',
    '25.287,31','22/12/2026','000.000.007','001','9 - Sem Ocorrência de Transporte','5126 12ZZ TEST 0000 0101 5500 1000 0000 0714 8261 5370']) {
    assert.ok(text.includes(JSON.stringify(value).slice(1,-1)),value);
  }
  assert.equal(cell(sheet,'Transportador / volumes transportados','Placa do veículo'),'-');
  assert.equal(cell(sheet,'Destinatário / remetente','Data da entrada / saída'),'-');
  assert.equal(cell(sheet,'','Protocolo de autorização de uso'),'Não autorizada. Sem protocolo.');
  const items=sheet.parts.find(p=>p.kind==='items');
  assert.deepEqual(items.rows,[['MESA-01','Mesa','94033000','0102','5102','M','1.234,250','20,488','25.287,31','-','-','-']]);
  assert.deepEqual(items.rows[0].length,ITEM_COLUMNS.length);
});

test('B-BR-FIS-182 never exposes an address, symbol or drawable code',()=>{
  for(const xml of [goods('55'),goods('65'),dps()]) {
    const text=flat(printout(xml));
    assert.doesNotMatch(text,/https?:|example|\binvalid\b|consulta<|\|3\|2|www\.|gov\.br|data:/i);
    const codes=printout(xml).sheets[0].parts.filter(p=>p.kind==='code');
    assert.equal(codes.length,1);
    assert.match(codes[0].text,/omitido na prévia/);
  }
});

test('NFC-e follows its divisions and offers only the two paper widths',()=>{
  assert.equal(printout(goods('65')).kind,'roll80');
  assert.equal(printout(goods('65'),58).kind,'roll58');
  for(const width of [57,0,100,'80',NaN]) assert.throws(()=>printout(goods('65'),width));
  const text=flat(printout(goods('65',[det(1,{text:label})]),58));
  const order=['ZZ.TES.T00/0001-01','Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica',label,'Qtde. total de itens','Valor total R$','Dinheiro',
    'Endereço de consulta omitido na prévia','QR Code omitido na prévia','CONSUMIDOR NÃO IDENTIFICADO','NFC-e nº 000000007','EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – SEM VALOR FISCAL'];
  let last=-1;
  for(const value of order) { const at=text.indexOf(value); assert.ok(at>last,value); last=at; }
  assert.ok(text.includes('Série 001 · 22/12/2026 11:00:09'));
  assert.ok(text.includes('Documento não autorizado'));
});

test('B-BR-FIS-181 identifies the consumer only from the reviewed recipient group',()=>{
  const name='NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL', plain=goods('65');
  const known=(id,rest='<indIEDest>9</indIEDest>')=>plain.replace('</emit>','</emit><dest>'+id+'<xNome>'+name+'</xNome>'+rest+'</dest>');
  for(const [id,shown] of [['<CPF>52998224725</CPF>','CONSUMIDOR CPF: 529.982.247-25'],['<CNPJ>ZZBUYER0000140</CNPJ>','CONSUMIDOR CNPJ: ZZ.BUY.ER0/0001-40']])
    for(const width of [80,58]) {
      const text=flat(printout(known(id),width));
      assert.ok(text.includes(shown)&&text.includes(name)&&!text.includes('NÃO IDENTIFICADO'));
    }
  const id='<CPF>52998224725</CPF>';
  for(const xml of [known(''),known('<CPF>5299822472</CPF>'),known('<CPF>5299822472A</CPF>'),known(id+'<CNPJ>ZZBUYER0000140</CNPJ>'),known(id,''),
    known(id,'<indIEDest>1</indIEDest>'),known(id,'<IE>1</IE><indIEDest>9</indIEDest>'),known(id).replace('<det ','<dest>'+id+'</dest><det ')])
    assert.throws(()=>printout(xml),e=>!/5299|ZZBUYER/.test(e.message));
  // A model 55 invoice keeps requiring a complete company recipient.
  assert.throws(()=>printout(goods('55').replace('<CNPJ>ZZBUYER0000140</CNPJ>',id)));
});

test('DANFSe keeps a single page, the official test line and a dash for values only an NFS-e has',()=>{
  const {kind,sheets}=printout(dps());
  assert.equal(kind,'danfse');
  assert.equal(sheets.length,1);
  const [sheet]=sheets,text=flat(sheet);
  for(const value of ['DANFSe v2.0','Documento Auxiliar da NFS-e','NFS-e SEM VALIDADE JURÍDICA','14.01.01 / -','1.2001.20.00','R$ 165,00',
    'O DESTINATÁRIO É O PRÓPRIO TOMADOR/ADQUIRENTE DA OPERAÇÃO','INTERMEDIÁRIO DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e','000 / 000001','6,07%',
    'Optante - Microempresa ou Empresa de ...','Manutenção <teste> & revisão','Sorriso / MT']) assert.ok(text.includes(value),value);
  assert.equal(cell(sheet,'','Chave de acesso da NFS-e'),'-');
  assert.equal(cell(sheet,'Valor total da NFS-e','Valor líquido da NFS-e'),'-');
  assert.equal(cell(sheet,'Tributação municipal (ISSQN)','BC ISSQN'),'-');
  const federal=options=>printout(dps(options)).sheets[0].parts.find(p=>p.title==='Tributação federal (exceto CBS)').cells.length;
  assert.equal(federal()-federal({competence:'2027-01-01'}),3);
  assert.equal(cell(printout(dps({rtc:false})).sheets[0],'Tributação IBS / CBS','CST / cClassTrib'),'-');
  const long=printout(dps({text:'🌐'.repeat(1301)})).sheets[0].parts.find(p=>p.title==='Descrição do serviço').lines[0];
  assert.ok(long==='🌐'.repeat(1297)+'...');
  assert.equal(cut('a'.repeat(80),80).length,80);
  assert.equal(cut('a'.repeat(81),80),'a'.repeat(77)+'...');
});

test('B-BR-FIS-264 prints each service variant from its own fields only',()=>{
  const plain=dps({rtc:false}), sheet=xml=>printout(xml).sheets[0], buyer='Tomador / adquirente', iss='Tributação municipal (ISSQN)', totals='Valor total da NFS-e';
  const person=sheet(plain.replace('<CNPJ>ZZBUYER0000140</CNPJ>','<CPF>52998224725</CPF>'));
  assert.equal(cell(person,buyer,'CNPJ / CPF / NIF'),'529.982.247-25');
  const away=sheet(plain.replace('<cMun>5107925','<cMun>3550308'));
  assert.equal(cell(away,buyer,'Município / sigla UF'),'-');
  assert.equal(cell(away,buyer,'Código IBGE / CEP'),'3550308 / 78.890-000');
  assert.equal(cell(away,'Serviço prestado','Local da prestação / sigla UF / país'),'Sorriso / MT');
  const kept=sheet(plain.replace('<tpRetISSQN>1</tpRetISSQN>','<tpRetISSQN>2</tpRetISSQN><pAliq>2.01</pAliq>'));
  assert.equal(cell(kept,iss,'Retenção do ISSQN'),'Retido pelo Tomador');
  // Only the authority applies a rate and calculates the amounts.
  for(const name of ['Alíquota aplicada','ISSQN apurado','BC ISSQN']) assert.equal(cell(kept,iss,name),'-');
  assert.ok(flat(kept).includes('Alíquota do ISSQN retido, declarada na DPS: 2,01%'));
  const less=sheet(plain.replace('</vServPrest>','</vServPrest><vDescCondIncond><vDescIncond>1000.05</vDescIncond></vDescCondIncond>'));
  assert.equal(cell(less,totals,'Desconto incondicionado'),'R$ 1.000,05');
  assert.equal(cell(less,totals,'Valor líquido da NFS-e'),'-');
  assert.equal(cell(sheet(plain),totals,'Desconto incondicionado'),'-');
  for(const [a,b] of [['<CNPJ>ZZBUYER0000140</CNPJ>','<CNPJ>ZZBUYER0000140</CNPJ><CPF>52998224725</CPF>'],['<CNPJ>ZZBUYER0000140</CNPJ>','<CPF>5299822472</CPF>'],
    ['<cMun>5107925','<cMun>355030'],['</tpRetISSQN>','</tpRetISSQN><pAliq>2.01</pAliq>'],['<tpRetISSQN>1','<tpRetISSQN>3'],
    ['</vServPrest>','</vServPrest><vDescCondIncond></vDescCondIncond>'],['</vServPrest>','</vServPrest><vDescCondIncond><vDescCond>1.00</vDescCond></vDescCondIncond>']]) {
    const altered=plain.replace(a,b);
    assert.notEqual(altered,plain);
    assert.throws(()=>printout(altered),e=>!/52998|ZZBUYER/.test(e.message));
  }
});

// B-BR-FIS-274. Bytes of the Go serializer, compared there on every run.
const sample=name=>fs.readFileSync(new URL('../../contracts/testdata/enterprise/fiscal/goods-document-'+name+'.xml',import.meta.url),'utf8');
test('B-BR-FIS-274 prints several items, shares and payments exactly as serialized',()=>{
  const [invoice]=printout(sample('55-3')).sheets, tax='Cálculo do imposto';
  assert.deepEqual(invoice.parts.find(p=>p.kind==='items').rows,[
    ['MESA-01','Mesa <A> & sintética','94033000','0102','5102','UN','2,500','49,38','123,45','-','-','-'],
    ['CAD-02',"Cadeira 'B' \"sintética\"",'94033000','0102','5102','KG','3,000','0,3333333333','1,00','-','-','-'],
    ['MESA-01','Mesa <A> & sintética','94033000','0102','5102','UN','1,000','70,00','70,00','-','-','-']]);
  for(const [name,value] of [['Valor total dos produtos','194,45'],['Valor do frete','7,77'],['Desconto','10,01'],['Valor total da nota','192,21']]) assert.equal(cell(invoice,tax,name),value);
  assert.equal(cell(invoice,'Transportador / volumes transportados','Frete por conta'),'0 - Remetente (CIF)');
  for(const width of [80,58]) {
    const {sheets}=printout(sample('65-3'),width);
    assert.equal(sheets.length,1);
    assert.deepEqual(sheets[0].parts.find(p=>p.title==='Totais e pagamento').rows,[['Qtde. total de itens','3'],['Valor total R$','194,45'],['Desconto R$','10,01'],
      ['Valor a pagar R$','184,44'],['Forma de pagamento','Valor pago R$'],['Dinheiro','4,44'],['Pix','100,00'],['Cartão de crédito','50,00'],['Cartão de débito','30,00'],['Troco R$','-']]);
    assert.equal(sheets[0].parts.find(p=>p.kind==='pairs').rows.length,3);
  }
  for(const [name,width] of [['55-20',80],['65-20',80],['65-20',58]]) {
    const {sheets}=printout(sample(name),width), text=flat(sheets);
    assert.ok(sheets.length>1,name);
    assert.deepEqual([...text.matchAll(/X(\d{4})X/g)].map(m=>Number(m[1])),Array.from({length:20},(_,i)=>i+1));
    assert.doesNotMatch(text,/ZZADQUIRENTE|SIMULADO|https?:/);
  }
  // Without a discount the two extra lines do not appear.
  assert.doesNotMatch(flat(printout(goods('65'))),/Desconto R|Valor a pagar/);
});

test('B-BR-FIS-274 refuses shares, payments or acquirers that do not belong to the document',()=>{
  const cases=[['55-3','<vFrete>4.93','<vFrete>4.94'],['55-3','<vDesc>6.36</vDesc>',''],['55-3','<modFrete>0','<modFrete>9'],['55-3','<vNF>192.21','<vNF>192.22'],['55-3','<vProd>1.00','<vProd>1.01'],['55-3','<vProd>194.45','<vProd>194.46'],
    ['65-3','<vPag>100.00','<vPag>100.01'],['65-3','<vDesc>10.01','<vDesc>10.02'],['65-3','ZZADQUIRENTE04','ZZTEST00000101'],['65-3','SIMULADO-2','123456'],['65-3','<tBand>99','<tBand>01'],
    ['65-3','<tPag>17','<tPag>03'],['65-3','<tPag>17','<tPag>15'],['65-3','<tPag>17','<tPag>01'],['65-3','<tpIntegra>1','<tpIntegra>2'],['65-3','<vPag>4.44','<vPag>4.4'],
    ['65-3','</pag>','</pag><pag><detPag><tPag>01</tPag><vPag>1.00</vPag></detPag></pag>'],['65-3','</vProd><cEANTrib>','</vProd><vFrete>1.00</vFrete><cEANTrib>'],
    // The assessed layout has groups that no reviewed paper shows.
    ['65-3','<ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102>','<ICMS40><orig>0</orig><CST>41</CST></ICMS40>'],['65-3','</ICMSTot>','</ICMSTot><IBSCBSTot></IBSCBSTot>']];
  for(const [name,a,b] of cases) {
    const xml=sample(name), altered=xml.replace(a,b);
    assert.notEqual(altered,xml,a);
    assert.throws(()=>printout(altered),e=>!/ZZTEST|ZZADQ|<|Teste/.test(e.message),a+' '+b);
  }
  // Nothing to pay still needs one payment line, and a fifth is not in the rules.
  const free=goods('65').replaceAll('25287.31','0.00'), line=/<detPag>.*<\/detPag>/;
  assert.equal(printout(free).sheets.length,1);
  assert.throws(()=>printout(free.replace(line,'')));
  assert.throws(()=>printout(free.replace(line,all=>all.repeat(5))));
});

test('refuses real, signed, authorized, incomplete or unsupported documents',()=>{
  const cases=[];
  for(const model of ['55','65']) {
    const xml=goods(model);
    cases.push(...[['<tpAmb>2','<tpAmb>1'],['<tpAmb>2</tpAmb>',''],['</NFe>','<Signature>x</Signature></NFe>'],['</infNFe>','</infNFe><protNFe>1</protNFe>'],
      ['<modFrete>9','<modFrete>1'],['<tPag>01','<tPag>17'],['<mod>'+model,'<mod>57'],['</emit>','</emit><emit><CNPJ>x</CNPJ></emit>'],
      ['ICMSSN102>','ICMS00>'],['<xProd>','<infAdProd>x</infAdProd><xProd>'],['<vUnTrib>20','<vUnTrib>21'],['<tpEmis>1','<tpEmis>9'],
      ['<vProd>25287.31','<vProd>1e6'],['-04:00','Z'],['<vDesc>0.00','<vDesc>1.00'],['<nNF>7','<nNF>a'],['</prod>','</prod><!-- x -->'],
      ['<NFe ','<!DOCTYPE x><NFe '],['</det>','</det> tail'],['</NFe>','']].map(([a,b])=>[xml,xml.replaceAll(a,b)]));
    cases.push([xml,xml.replace(/<det[^]*<\/det>/,'')],[xml,'<nfeProc>'+xml+'</nfeProc>'],[xml,xml+xml]);
  }
  const service=dps();
  cases.push(...[['<tpAmb>2','<tpAmb>1'],['</infDPS>','</infDPS><Signature>x</Signature>'],['<opSimpNac>3','<opSimpNac>8'],['<cLocPrestacao>5107925','<cLocPrestacao>5103403'],
    ['<indDest>0','<indDest>1'],['</toma>','</toma><interm>x</interm>'],['<vServ>165.00','<vServ>R$'],['<tpRetISSQN>1','<tpRetISSQN>2'],
    ['<tribISSQN>1','<tribISSQN>9']].map(([a,b])=>[service,service.replace(a,b)]),[service,'<NFSe>'+service+'</NFSe>'],[service,''],[service,'texto']);
  for(const [i,[xml,altered]] of cases.entries()) {
    assert.notEqual(altered,xml,'mutation '+i);
    assert.throws(()=>printout(altered),e=>!/ZZTEST|<|Oficina/.test(e.message),'case '+i);
  }
});

test('B-BR-FIS-183 numbers pages, keeps whole items in order and repeats the identification',()=>{
  assert.deepEqual(paginate([4,4,4],10,20,0),[[0,1],[2]]);
  assert.deepEqual(paginate([4,4],10,10,3),[[0,1],[]]);
  assert.deepEqual(paginate([4],10,10,6),[[0]]);
  assert.deepEqual(paginate([4],10,10,7),[[0],[]]);
  assert.throws(()=>paginate([11],10,10,0));
  const texts=Array.from({length:60},(_,i)=>det(i+1,{sku:'A'.repeat(34)+'-'+String(i+1).padStart(4,'0'),text:'W'.repeat(120),price:'99999999999.1234567891'}));
  const {sheets}=printout(goods('55',texts));
  assert.ok(sheets.length>3);
  assert.equal(cell(sheets[0],'Cálculo do imposto','Valor total da nota'),'1.517.238,60');
  const rows=sheets.flatMap(s=>s.parts.filter(p=>p.kind==='items').flatMap(p=>p.rows.map(r=>r[0].slice(-4))));
  assert.deepEqual(rows,texts.map((_,i)=>String(i+1).padStart(4,'0')));
  for(const [i,sheet] of sheets.entries()) {
    const text=flat(sheet);
    for(const value of ['Oficina sintética','DANFE','Código de barras omitido na prévia','VENDA DE MERCADORIA','000000001','ZZ.TES.T00/0001-01','Folha '+(i+1)+'/'+sheets.length]) assert.ok(text.includes(value),value);
    assert.equal(text.includes('Destinatário / remetente'),i===0);
  }
  const roll=printout(goods('65',texts.slice(0,30)),58).sheets;
  assert.ok(roll.length>1);
  assert.equal(roll.filter(s=>flat(s).includes('CONSUMIDOR')).length,1);
  assert.ok(flat(roll.at(-1)).includes('CONSUMIDOR'));
  for(const [text,cols,lines] of [['',5,1],['abcde',5,1],['abcdef',5,2],['🌐'.repeat(6),5,2],['ab cd',5,1],['abc def',5,2],['ab cdefghijkl',5,3],['abcdefg hij',5,3],['abcdefg hi',5,2]]) assert.equal(wrapped(text,cols),lines);
});
