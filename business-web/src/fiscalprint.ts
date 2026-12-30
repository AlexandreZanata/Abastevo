import { escapes } from './fiscalgoods.js';
import { SORRISO, line } from './fiscalpreview.js';
import { check } from './reviewqueue.js';

// Paper layout of a verified synthetic XML (B-BR-FIS-180 to 185). Pure: text
// in, pages out. The mark is part of every page and no argument touches it.
export const MARK = 'SEM VALOR FISCAL';
export interface Cell { label: string; value: string; size: number }
export type Part = { size: number; title: string } & (
  | { kind: 'cells'; cells: Cell[] }
  | { kind: 'text'; lines: string[] }
  | { kind: 'code'; shape: 'bar' | 'square'; text: string; note: string }
  | { kind: 'items'; rows: string[][]; more: boolean }
  | { kind: 'pairs'; rows: [string,string][] });
export interface Sheet { readonly mark: string; readonly page: string; readonly parts: readonly Part[] }
export interface Paper { kind: 'a4' | 'roll80' | 'roll58' | 'danfse'; title: string; sheets: Sheet[] }

interface Element { text: string; id: string; children: Map<string,Element[]> }
// Everything the two private serializers write. Another element means a
// document that these pages would misrepresent, so it is refused.
const GOODS = new Set(('NFe infNFe ide cUF cNF natOp mod serie nNF dhEmi tpNF idDest cMunFG tpImp tpEmis cDV tpAmb finNFe indFinal indPres ' +
  'indIntermed procEmi verProc emit CNPJ CPF xNome enderEmit xLgr nro xBairro cMun xMun UF CEP cPais xPais IE CRT dest enderDest indIEDest ' +
  'det prod cProd cEAN xProd NCM CFOP uCom qCom vUnCom vProd cEANTrib uTrib qTrib vUnTrib indTot imposto ICMS ICMSSN102 orig CSOSN ' +
  'PIS PISOutr CST vBC pPIS vPIS COFINS COFINSOutr pCOFINS vCOFINS total ICMSTot vICMS vICMSDeson vFCP vBCST vST vFCPST vFCPSTRet ' +
  'vFrete vSeg vDesc vII vIPI vIPIDevol vOutro vNF transp modFrete pag detPag indPag tPag vPag card tpIntegra tBand cAut infNFeSupl qrCode urlChave').split(' '));
const SERVICE = new Set(('DPS infDPS tpAmb dhEmi verAplic serie nDPS dCompet tpEmit finNFSe cLocEmi prest CNPJ IM regTrib opSimpNac regApTribSN ' +
  'regEspTrib toma CPF xNome end endNac cMun CEP xLgr nro xBairro indDest serv locPrest cLocPrestacao cServ cTribNac cTribMun cNBS xDescServ ' +
  'valores vServPrest vServ vDescCondIncond vDescIncond trib tribMun tribISSQN tpRetISSQN pAliq totTrib pTotTribSN IBSCBS indFinal cIndOp CST cClassTrib').split(' '));

function read(xml: string) {
  const token = /<(\/?)([A-Za-z][A-Za-z0-9]*)((?: [A-Za-z]+="[^"<>]*")*)>|([^<>]+)/y;
  const top: Element = {text:'',id:'',children:new Map()}, open: [string,Element][] = [['',top]];
  const known = xml.startsWith('<NFe ') ? GOODS : SERVICE;
  while (token.lastIndex < xml.length) {
    const match = token.exec(xml);
    check(match);
    const [,close,name,attributes,text] = match, [current,parent] = open[open.length - 1];
    if (text !== undefined) {
      check(current && !parent.children.size && !parent.text);
      parent.text = text.replace(/&(?:([a-z]+|#x?\d+);)?/g,(_,key) => {
        check(typeof key === 'string' && Object.hasOwn(escapes,key));
        return escapes[key];
      });
    } else if (close) {
      check(name === current);
      open.pop();
    } else {
      check(known.has(name) && !parent.text);
      const node: Element = {text:'',id:/ Id="([^"]*)"/.exec(attributes)?.[1] ?? '',children:new Map()};
      parent.children.set(name,[...parent.children.get(name) ?? [],node]);
      open.push([name,node]);
    }
  }
  check(open.length === 1 && top.children.size === 1);
  return top;
}
// A path has at most one element. Only `det` and `detPag` repeat.
function find(node: Element, path: string): Element | null {
  let current: Element = node;
  for (const name of path.split('/')) {
    const found = current.children.get(name) ?? [];
    check(found.length <= 1);
    if (!found.length) return null;
    current = found[0];
  }
  return current;
}
const optional = (node: Element, path: string) => find(node,path)?.text ?? '';
function need(node: Element, path: string) {
  const value = optional(node,path);
  check(value);
  return value;
}

const ABSENT = '-';
function decimal(value: string, places = 2) {
  const match = /^(\d+)\.(\d+)$/.exec(value);
  check(match);
  const fraction = match[2].replace(/0+$/,'').padEnd(places,'0');
  return match[1].replace(/\B(?=(?:\d{3})+$)/g,'.') + ',' + fraction;
}
function centavos(value: string) {
  check(/^\d{1,13}\.\d\d$/.test(value));
  return Number(value.replace('.',''));
}
function digits(value: string, width: number, groups = 0) {
  check(/^\d+$/.test(value) && value.length <= width);
  const full = value.padStart(width,'0');
  return groups ? full.replace(new RegExp('\\B(?=(?:\\d{' + groups + '})+$)','g'),'.') : full;
}
function masked(value: string, shape: string) {
  check(value.length === shape.replace(/[^#]/g,'').length && /^[0-9A-Z]+$/.test(value));
  let at = 0;
  return shape.replace(/#/g,() => value[at++]);
}
const cnpj = (value: string) => masked(value,'##.###.###/####-##');
const cpf = (value: string) => { check(/^\d+$/.test(value)); return masked(value,'###.###.###-##'); };
const postal = (value: string) => masked(value,'##.###-###');
// The declared civil time stays as written, whatever the device time zone.
function instant(value: string) {
  const match = /^(\d{4})-(\d\d)-(\d\d)T(\d\d:\d\d:\d\d)-04:00$/.exec(value);
  check(match);
  return {date:match[3] + '/' + match[2] + '/' + match[1],time:match[4]};
}
function meaning(value: string, table: Record<string,string>) {
  check(Object.hasOwn(table,value));
  return table[value];
}
export function cut(value: string, limit: number) {
  const points = [...value];
  return points.length > limit ? points.slice(0,limit - 3).join('') + '...' : value;
}

// Item text is monospaced, so its lines are known before drawing. A browser may
// find more places to break than a space, which never needs more lines.
export function wrapped(value: string, columns: number) {
  let lines = 1, used = 0;
  for (const word of value.split(' ')) {
    const length = [...word].length;
    if (used && used + 1 + length <= columns) { used += 1 + length; continue; }
    if (used) lines++;
    const extra = Math.max(0,Math.ceil(length / columns) - 1);
    lines += extra;
    used = length - extra * columns;
  }
  return lines;
}
export function paginate(costs: number[], first: number, rest: number, tail: number) {
  const pages: number[][] = [[]];
  let space = first;
  costs.forEach((cost,i) => {
    check(cost <= rest);
    if (cost > space) { pages.push([]); space = rest; }
    pages[pages.length - 1].push(i);
    space -= cost;
  });
  if (tail > space) pages.push([]);
  return pages;
}
function assemble(pages: Part[][]): Sheet[] {
  return pages.map((parts,i) => Object.freeze({mark:'PRÉVIA SEM EMISSÃO · ' + MARK,page:'Página ' + (i + 1) + ' de ' + pages.length,parts}));
}
const cells = (title: string, list: [string,string,number][], size = 24): Part =>
  ({kind:'cells',title,size,cells:list.map(([label,value,span]) => ({label,value:value || ABSENT,size:span}))});
const text = (lines: string[], size = 24, title = ''): Part => ({kind:'text',title,size,lines});

// Millimetres of the 200 mm printed width. A character at 17 per inch takes
// 1.5 mm and each cell keeps 1 mm of padding (MOC 7.0 Annex II, 3.1.7, 3.7.7).
export const ITEM_COLUMNS = [['Código',22],['Descrição dos produtos / serviços',49],['NCM/SH',14],['CSOSN',9],['CFOP',9],['Unid.',11],
  ['Quant.',21],['Valor unitário',21],['Valor total',20],['B. cálc. ICMS',8],['Valor ICMS',8],['Alíq. ICMS',8]] as const;
const itemCost = (row: string[]) => 1.6 + 3 * Math.max(...row.map((value,i) => wrapped(value,Math.floor((ITEM_COLUMNS[i][1] - 1) / 1.5))));

// B-BR-FIS-274. The serializer invents the acquirer. Another one could be real.
const ACQUIRER = 'ZZADQUIRENTE04';
function payments(invoice: Element): [string,string][] {
  const all = find(invoice,'pag')?.children.get('detPag') ?? [];
  check(all.length >= 1 && all.length <= 4);
  return all.map(paid => {
    const method = need(paid,'tPag'), card = find(paid,'card');
    const name = meaning(method,{'01':'Dinheiro','03':'Cartão de crédito','04':'Cartão de débito','17':'Pix'});
    check(card ? method !== '01' && need(card,'tpIntegra') === '1' && need(card,'CNPJ') === ACQUIRER && /^SIMULADO-\d$/.test(need(card,'cAut')) &&
      optional(card,'tBand') === (method === '17' ? '' : '99') : method === '01');
    return [name,need(paid,'vPag')];
  });
}

function goods(node: Element, width: 80 | 58): Paper {
  const invoice = find(node,'infNFe'), ide = invoice && find(invoice,'ide'), issuer = invoice && find(invoice,'emit');
  check(invoice && ide && issuer);
  const model = need(ide,'mod');
  check((model === '55' || model === '65') && need(ide,'tpAmb') === '2' && need(ide,'tpEmis') === '1' && need(ide,'tpNF') === '1');
  const key = masked(invoice.id.replace(/^NFe/,''),Array(11).fill('####').join(' '));
  const {date,time} = instant(need(ide,'dhEmi'));
  const number = digits(need(ide,'nNF'),9), series = digits(need(ide,'serie'),3);
  const total = (tag: string) => decimal(need(invoice,'total/ICMSTot/' + tag));
  const amount = (tag: string) => centavos(need(invoice,'total/ICMSTot/' + tag));
  const lines = invoice.children.get('det') ?? [], paid = payments(invoice), freight = amount('vFrete'), discount = amount('vDesc');
  // The items and the payments must add up to what is printed.
  const shares = (tag: string) => lines.reduce((sum,row) => sum + centavos(optional(row,'prod/' + tag) || '0.00'),0);
  check(!amount('vSeg') && !amount('vOutro') && shares('vProd') === amount('vProd') && shares('vFrete') === freight && shares('vDesc') === discount && !(freight && model === '65') &&
    need(invoice,'transp/modFrete') === (freight ? '0' : '9') && amount('vProd') + freight - discount === amount('vNF') &&
    paid.reduce((sum,[,value]) => sum + centavos(value),0) === amount('vNF'));
  const address = (path: string, from: Element) => {
    const place = find(from,path);
    check(place && need(place,'cMun') === SORRISO);
    return {street:need(place,'xLgr') + ', ' + need(place,'nro'),district:need(place,'xBairro'),city:need(place,'xMun'),state:need(place,'UF'),postal:postal(need(place,'CEP'))};
  };
  const from = address('enderEmit',issuer), name = need(issuer,'xNome'), taxpayer = cnpj(need(issuer,'CNPJ'));
  const items = lines.map(row => {
    const product = find(row,'prod'), tax = find(row,'imposto/ICMS/ICMSSN102');
    check(product && tax && need(product,'uCom') === need(product,'uTrib') && need(product,'vUnCom') === need(product,'vUnTrib'));
    return {code:need(product,'cProd'),description:need(product,'xProd'),ncm:need(product,'NCM'),cfop:need(product,'CFOP'),unit:need(product,'uCom'),
      quantity:decimal(need(product,'qCom'),3),price:decimal(need(product,'vUnCom')),amount:decimal(need(product,'vProd')),
      situation:need(tax,'orig') + need(tax,'CSOSN')};
  });
  check(items.length);

  if (model === '55') {
    const buyer = find(invoice,'dest');
    check(buyer);
    const to = address('enderDest',buyer);
    const rows = items.map(v => [v.code,v.description,v.ncm,v.situation,v.cfop,v.unit,v.quantity,v.price,v.amount,ABSENT,ABSENT,ABSENT]);
    const pages = paginate(rows.map(itemCost),92,205,0);
    return {kind:'a4',title:'DANFE · modelo 55',sheets:assemble(pages.map((page,i) => {
      const parts: Part[] = [
        text([name,from.street,from.district,from.city + ' / ' + from.state + ' · CEP ' + from.postal],10,'Identificação do emitente'),
        text(['Documento Auxiliar da Nota Fiscal Eletrônica','1 - Saída','Nº ' + digits(number,9,3),'Série ' + series,'Folha ' + (i + 1) + '/' + pages.length],4,'DANFE'),
        {kind:'code',shape:'bar',size:10,title:'Chave de acesso simulada',text:'Código de barras omitido na prévia',note:key},
        cells('',[['Natureza da operação',need(ide,'natOp'),14],['Protocolo de autorização de uso','Não autorizada. Sem protocolo.',10],
          ['Inscrição estadual',need(issuer,'IE'),8],['Inscr. estadual do subst. tribut.','',8],['CNPJ',taxpayer,8]]),
      ];
      if (!i) parts.push(
        cells('Destinatário / remetente',[['Nome / razão social',need(buyer,'xNome'),15],['CNPJ / CPF',cnpj(need(buyer,'CNPJ')),5],['Data da emissão',date,4],
          ['Endereço',to.street,12],['Bairro / distrito',to.district,5],['CEP',to.postal,3],['Data da entrada / saída','',4],
          ['Município',to.city,8],['Fone / fax','',5],['UF',to.state,2],['Inscrição estadual','',5],['Hora da entrada / saída','',4]]),
        cells('Cálculo do imposto',[['Base de cálculo do ICMS',total('vBC'),5],['Valor do ICMS',total('vICMS'),5],['Base de cálculo do ICMS ST',total('vBCST'),5],
          ['Valor do ICMS ST',total('vST'),4],['Valor total dos produtos',total('vProd'),5],['Valor do frete',total('vFrete'),4],['Valor do seguro',total('vSeg'),4],
          ['Desconto',total('vDesc'),4],['Outras despesas acessórias',total('vOutro'),4],['Valor do IPI',total('vIPI'),4],['Valor total da nota',total('vNF'),4]]),
        cells('Transportador / volumes transportados',[['Nome / razão social','',9],['Frete por conta',freight ? '0 - Remetente (CIF)' : '9 - Sem Ocorrência de Transporte',7],['Código ANTT','',2],['Placa do veículo','',2],
          ['UF','',1],['CNPJ / CPF','',3],['Endereço','',12],['Município','',7],['UF','',1],['Inscrição estadual','',4],
          ['Quantidade','',4],['Espécie','',4],['Marca','',4],['Numeração','',4],['Peso bruto','',4],['Peso líquido','',4]]));
      if (page.length) parts.push({kind:'items',size:24,title:'Dados dos produtos / serviços',rows:page.map(n => rows[n]),more:i + 1 < pages.length});
      if (!i) parts.push(text([MARK,'XML de teste sem assinatura e sem autorização.'],15,'Informações complementares'),text([],9,'Reservado ao fisco'));
      return parts;
    }))};
  }

  const buyer = find(invoice,'dest'), person = buyer && find(buyer,'CPF');
  check(!buyer || [...buyer.children.keys()].join() === (person ? 'CPF' : 'CNPJ') + ',xNome,indIEDest' && need(buyer,'indIEDest') === '9');
  const consumer = !buyer ? ['CONSUMIDOR NÃO IDENTIFICADO'] :
    ['CONSUMIDOR ' + (person ? 'CPF: ' + cpf(person.text) : 'CNPJ: ' + cnpj(need(buyer,'CNPJ'))),need(buyer,'xNome')];
  const rows = items.map((v): [string,string] => [v.code + ' · ' + v.description + ' · Qtde. ' + v.quantity + ' ' + v.unit + ' × Vl. unit. ' + v.price,v.amount]);
  const columns = width === 80 ? 46 : 32;
  const space = width === 80 ? 215 : 205;
  const added = paid.length - 1 + (discount ? 2 : 0);
  const pages = paginate(rows.map(([label,value]) => 1 + 3.2 * wrapped(label,columns - value.length - 1)),space,space,120 + 4.2 * added);
  return {kind:width === 80 ? 'roll80' : 'roll58',title:'DANFE NFC-e · modelo 65 · ' + width + ' mm',sheets:assemble(pages.map((page,i) => {
    const parts: Part[] = [text(['CNPJ ' + taxpayer,name,from.street + ', ' + from.district + ', ' + from.city + ' / ' + from.state + ', CEP ' + from.postal,
      'Documento Auxiliar da Nota Fiscal de Consumidor Eletrônica'],24,'DANFE NFC-e')];
    if (page.length) parts.push({kind:'pairs',size:24,title:'Código, descrição, quantidade, valor unitário e valor total',rows:page.map(n => rows[n])});
    if (i + 1 === pages.length) parts.push(
      {kind:'pairs',size:24,title:'Totais e pagamento',rows:[['Qtde. total de itens',String(items.length)],['Valor total R$',total('vProd')],
        ...(discount ? [['Desconto R$',total('vDesc')],['Valor a pagar R$',total('vNF')]] as [string,string][] : []),
        ['Forma de pagamento','Valor pago R$'],...paid.map(([name,value]): [string,string] => [name,decimal(value)]),['Troco R$',ABSENT]]},
      text(['Endereço de consulta omitido na prévia',key],24,'Chave de acesso simulada'),
      {kind:'code',shape:'square',size:24,title:'',text:'QR Code omitido na prévia',note:''},
      text([...consumer,'NFC-e nº ' + number,'Série ' + series + ' · ' + date + ' ' + time,'Protocolo de autorização: não há. Documento não autorizado.']),
      text(['EMITIDA EM AMBIENTE DE HOMOLOGAÇÃO – ' + MARK],24,'Mensagem fiscal'));
    return parts;
  }))};
}

function service(node: Element): Paper {
  const info = find(node,'infDPS');
  check(info && need(info,'tpAmb') === '2' && need(info,'cLocEmi') === SORRISO && need(info,'serv/locPrest/cLocPrestacao') === SORRISO &&
    need(info,'indDest') === '0');
  const get = (path: string) => optional(info,path);
  const {date,time} = instant(need(info,'dhEmi')), competence = instant(need(info,'dCompet') + 'T00:00:00-04:00').date;
  const city = 'Sorriso / MT', year = Number(need(info,'dCompet').slice(0,4));
  const nbs = get('serv/cServ/cNBS'), operation = get('IBSCBS/cIndOp');
  const description = need(info,'serv/cServ/xDescServ');
  check(line(description,2000));
  // B-BR-FIS-264. The XML only has the code of another city, never its name.
  const person = get('toma/CPF'), home = need(info,'toma/end/endNac/cMun'), discount = get('valores/vDescCondIncond/vDescIncond');
  const kept = need(info,'valores/trib/tribMun/tpRetISSQN'), rate = get('valores/trib/tribMun/pAliq');
  check(/^\d{7}$/.test(home) && !(person && get('toma/CNPJ')) && (kept === '2') === !!rate && !!discount === !!find(info,'valores/vDescCondIncond'));
  const row = (labels: string[]): [string,string,number][] => labels.map(label => [label,'',6]);
  // The limits, fixed sentences and dash come from technical note 008, 2.3 and 2.4.5.
  const parts: Part[] = [
    text(['Logomarca omitida na prévia'],6),
    text(['Documento Auxiliar da NFS-e','NFS-e SEM VALIDADE JURÍDICA'],12,'DANFSe v2.0'),
    text(['Município: ' + city,'Ambiente gerador: ' + ABSENT,'Tipo de ambiente: Homologação'],6),
    cells('',[['Chave de acesso da NFS-e','',18],['Número da NFS-e','',6],['Competência da NFS-e',competence,6],['Data e hora da emissão da NFS-e','',6],
      ['Número da DPS',need(info,'nDPS'),6],['Série da DPS',need(info,'serie'),6],['Data e hora da emissão da DPS',date + ' ' + time,6],
      ['Emitente da NFS-e',meaning(need(info,'tpEmit'),{'1':'Prestador'}),6],['Situação da NFS-e','',6],['Finalidade',meaning(need(info,'finNFSe'),{'0':'NFS-e regular'}),6]],18),
    {kind:'code',shape:'square',size:6,title:'',text:'QR Code omitido na prévia',note:'Não existe NFS-e para consultar.'},
    cells('Prestador / fornecedor',[['CNPJ / CPF / NIF',cnpj(need(info,'prest/CNPJ')),6],['Indicador municipal (inscrição)',get('prest/IM'),6],['Telefone','',6],
      ['Nome / nome empresarial','',12],['Município / sigla UF','',6],['Código IBGE / CEP','',6],
      ['Simples Nacional na data de competência',cut(meaning(need(info,'prest/regTrib/opSimpNac'),{'3':'Optante - Microempresa ou Empresa de Pequeno Porte (ME/EPP)'}),40),6],
      ['Regime de apuração tributária pelo SN',meaning(need(info,'prest/regTrib/regApTribSN'),{'1':'Regime de apuração dos tributos federais e municipal pelo SN'}),18]]),
    cells('Tomador / adquirente',[['CNPJ / CPF / NIF',person ? cpf(person) : cnpj(need(info,'toma/CNPJ')),6],['Indicador municipal (inscrição)','',6],['Telefone','',6],
      ['Nome / nome empresarial',cut(need(info,'toma/xNome'),80),12],['Município / sigla UF',home === SORRISO ? city : '',6],['Código IBGE / CEP',home + ' / ' + postal(need(info,'toma/end/endNac/CEP')),6],
      ['Endereço',cut([need(info,'toma/end/xLgr'),need(info,'toma/end/nro'),need(info,'toma/end/xBairro')].join(', '),80),12],['E-mail','',12]]),
    text(['O DESTINATÁRIO É O PRÓPRIO TOMADOR/ADQUIRENTE DA OPERAÇÃO','INTERMEDIÁRIO DA OPERAÇÃO NÃO IDENTIFICADO NA NFS-e']),
    cells('Serviço prestado',[['Código de tributação nacional / municipal',masked(need(info,'serv/cServ/cTribNac'),'##.##.##') + ' / ' + (get('serv/cServ/cTribMun') || ABSENT),6],
      ['Código da NBS',nbs && masked(nbs,'#.####.##.##'),6],['Local da prestação / sigla UF / país',city,6]]),
    text([cut(description,1300)],24,'Descrição do serviço'),
    cells('Tributação municipal (ISSQN)',[['Tipo de tributação do ISSQN',meaning(need(info,'valores/trib/tribMun/tribISSQN'),{'1':'Operação tributável'}),6],
      ['Município / sigla UF / país da incidência do ISSQN','',12],
      ['Regime especial de tributação do ISSQN',meaning(need(info,'prest/regTrib/regEspTrib'),{'0':'Nenhum'}),6],
      ...row(['Tipo de imunidade do ISSQN','Suspensão da exigibilidade do ISSQN','Número processo suspensão','BC ISSQN','Alíquota aplicada']),
      ['Retenção do ISSQN',meaning(kept,{'1':'Não Retido','2':'Retido pelo Tomador'}),6],['ISSQN apurado','',6]]),
    cells('Tributação federal (exceto CBS)',[...row(['IRRF','Contribuição previdenciária - retida','Contribuições sociais - retidas']),
      // Note 6 prints this line only for competences up to 2026.
      ...(year <= 2026 ? [...row(['PIS - débito apuração própria','COFINS - débito apuração própria']),['Descrição contrib. sociais - retidas','',12] as [string,string,number]] : [])]),
    cells('Tributação IBS / CBS',[['CST / cClassTrib',operation && need(info,'IBSCBS/valores/trib/CST') + ' / ' + need(info,'IBSCBS/valores/trib/cClassTrib'),6],
      ['Indicador de operação / código IBGE incidência / município incidência / sigla UF',operation && operation + ' / ' + ABSENT,12],
      ...row(['Exclusões e reduções da base de cálculo','Base de cálculo após exclusões e reduções','Red. alíquota IBS / red. alíquota CBS','Alíquota - IBS UF / IBS Mun',
        'Alíq. efetiva municipal - IBS','Valor apurado municipal - IBS','Alíq. efetiva estadual - IBS','Valor apurado estadual - IBS',
        'Valor total apurado - IBS','Alíquota - CBS','Alíquota efetiva - CBS','Valor total apurado - CBS'])]),
    cells('Valor total da NFS-e',[['Valor da operação / serviço','R$ ' + decimal(need(info,'valores/vServPrest/vServ')),6],
      ['Desconto incondicionado',discount && 'R$ ' + decimal(discount),6],...row(['Desconto condicionado','Total das retenções (ISSQN / federais)','Valor líquido da NFS-e','Total do IBS/CBS','Valor líquido da NFS-e + IBS/CBS'])]),
    text(['Totais Aproximados dos Tributos cfe. Lei nº 12.741/2012: Simples Nacional: ' + decimal(need(info,'valores/trib/totTrib/pTotTribSN')) + '%',
      ...(rate ? ['Alíquota do ISSQN retido, declarada na DPS: ' + decimal(rate) + '%'] : [])],24,'Informações complementares'),
  ];
  return {kind:'danfse',title:'DANFSe · prévia da DPS',sheets:assemble([parts])};
}

export function printout(xml: string, width: unknown): Paper {
  const paper = width ?? 80;
  check(paper === 80 || paper === 58);
  const top = read(xml), invoice = find(top,'NFe'), declaration = find(top,'DPS');
  check(invoice || declaration);
  return invoice ? goods(invoice,paper) : service(declaration!);
}
