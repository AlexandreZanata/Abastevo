import { type Preview, SORRISO, cnpj, code, line, validLocalTime, verifyPreviewDigest } from './fiscalpreview.js';
import { type CommercialDocument, parseDocument, references } from './fiscalcommercial.js';
import type { Product } from './fiscalproducts.js';
import { record } from './model.js';
import { check } from './reviewqueue.js';

// B-BR-FIS-100. The same reviewed periods as the server, by local civil date.
// A test compares both tables. No scenario covers 2027-03-01 or later.
export const SCENARIOS = [
  {id:'SIMPLES_RESALE_CASH_2026', from:'2026-01-01', until:'2026-12-31', label:'Revenda à vista · Simples Nacional · 2026'},
  {id:'SIMPLES_RESALE_CASH_2027_PRE_RTC', from:'2027-01-01', until:'2027-02-28',
    label:'Revenda à vista · Simples sem IBS e CBS regular · janeiro e fevereiro de 2027'}
] as const;
export const scenarioAt = (date: string) => SCENARIOS.find(row => row.from <= date && date <= row.until);
// B-BR-FIS-101. Portaria SEFAZ-MT 177/2021, art. 8, II, "a", in centavos.
export const consumerRequired = (amount: number) => amount >= 100_000;
export function cpf(value: string) {
  if (!/^[0-9]{11}$/.test(value) || /^(.)\1{10}$/.test(value)) return false;
  for (const end of [9,10]) {
    let sum = 0;
    for (let i = 0; i < end; i++) sum += Number(value[i]) * (end + 1 - i);
    const rest = sum % 11;
    if (Number(value[end]) !== (rest < 2 ? 0 : 11 - rest)) return false;
  }
  return true;
}
export const consumerDocument = (value: string, issuer: string) => value !== issuer && (cpf(value) || cnpj(value));

const recipient = 'NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL';
const anonymousLabel = 'NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL';
const buyerFields = ['buyer_cnpj','buyer_postal_code','buyer_street','buyer_number','buyer_district'] as const;
const fields = ['scenario','issued_at','series','number','numeric_code','issuer_ie','issuer_postal_code',
  'issuer_street','issuer_number','issuer_district','consumer_document',...buyerFields] as const;
export type GoodsInput = Record<typeof fields[number],string> & {confirmed:boolean};
type Entity = NonNullable<Preview['entity']>;
type Place = NonNullable<Preview['place']>;
type Draft = NonNullable<Product['draft']>;
type Eligible = Product & {draft:Draft; profile:NonNullable<Product['profile']>};

// Price is BRL per unit. The journal records centavos and thousandths of
// units. Preserve all ten decimal places and round ties up with integers.
function scaledPrice(draft: Pick<Draft,'quantity'|'amount'>) {
  const q = BigInt(draft.quantity);
  return (BigInt(draft.amount) * 100_000_000_000n + q / 2n) / q;
}
export const saleAmount = (draft:Draft) => draft.document?.total_centavos ?? draft.amount;
function suitable(product: Product | undefined) {
  return !!(product?.profile && product.ncmReference?.listed && product.revision > 0 &&
    product.profile.origin === '0' && !product.profile.cest && !product.profile.ncm.startsWith('27'));
}
export function eligible(product: Product | null): product is Eligible {
  if (!product?.draft || !suitable(product) || !(product.draft.model === '55' ||
    product.draft.model === '65' && saleAmount(product.draft) < 1_000_000)) return false;
  if (!product.draft.document) return scaledPrice(product.draft) < 10n ** 21n;
  return product.draft.document.items.every(i => {
    const line = product.products?.get(i.sku);
    return suitable(line) && line?.revision === i.product_revision && line.unit === i.unit &&
      scaledPrice({quantity:i.quantity_milli,amount:i.amount_centavos}) < 10n ** 21n;
  });
}

export function validNumericCode(value: string, number: string) {
  return /^[0-9]{8}$/.test(value) && !/^(.)\1{7}$/.test(value) && !'01234567890123456'.includes(value) &&
    Number(value) !== Number(number);
}
export const validIssuer = (entity: Entity) => entity.name.length >= 2 && !!line(entity.name,60,true);
const address = (postal: string, street: string, number: string, district: string) =>
  code(postal,8) && street.length >= 2 && district.length >= 2 &&
  line(street,60,true) && line(number,60,true) && line(district,60,true);

export function goodsRequest(input: GoodsInput, product: Product, entity: Entity, place: Place) {
  check(eligible(product) && validIssuer(entity) && Object.keys(input).length === fields.length + 1 && fields.every(key =>
    Object.hasOwn(input,key) && typeof input[key] === 'string') && Object.hasOwn(input,'confirmed') && input.confirmed === true);
  const {confirmed,consumer_document:document,...v} = input;
  check(validLocalTime(v.issued_at) && scenarioAt(v.issued_at.slice(0,10))?.id === v.scenario &&
    /^[1-9]\d{0,2}$/.test(v.series) && Number(v.series) <= 889 && /^[1-9]\d{0,8}$/.test(v.number) &&
    validNumericCode(v.numeric_code,v.number) && code(v.issuer_ie,9) &&
    address(v.issuer_postal_code,v.issuer_street,v.issuer_number,v.issuer_district));
  if (product.draft.model === '55') {
    check(!document && cnpj(v.buyer_cnpj) && v.buyer_cnpj !== place.cnpj &&
      address(v.buyer_postal_code,v.buyer_street,v.buyer_number,v.buyer_district));
  } else {
    check(buyerFields.every(key => v[key] === '') &&
      (document ? consumerDocument(document,place.cnpj) : !consumerRequired(saleAmount(product.draft))));
  }
  const body = {...v, draft_id:product.draft.id, sale_id:product.draft.sale, sku:product.sku, model:product.draft.model,
    ...(product.draft.model === '65' ? {include_qr_preview:true} : {}),
    ...(product.draft.document ? {document_items:references(product.draft.document)} : {}),
    ...(document ? {consumer_document:document} : {}),
    product_revision:product.revision, legal_entity_id:entity.id, entity_revision:entity.revision,
    establishment_id:place.id, establishment_revision:place.revision, series:Number(v.series), number:Number(v.number),
    issued_at:v.issued_at + (v.issued_at.length === 16 ? ':00' : '') + '-04:00'};
  check(Date.parse(body.issued_at) <= Date.now() && new TextEncoder().encode(JSON.stringify(body)).length <= 8192);
  return body;
}

type Request = ReturnType<typeof goodsRequest>;
const identifiers = ['draft_id','sale_id','sku','model','product_revision','legal_entity_id','entity_revision',
  'establishment_id','establishment_revision'] as const;
function decimal(value: number | bigint, scale: number) {
  const digits = String(value).padStart(scale+1,'0');
  return digits.slice(0,-scale) + '.' + digits.slice(-scale);
}

// Read the fixed, compact envelope as text only. No DOM, links or external
// entities. These checks bind the displayed fields, without claiming XSD validity.
function single(xml: string, tag: string) {
  const start = '<' + tag + '>', end = '</' + tag + '>';
  const i = xml.indexOf(start), j = xml.indexOf(end);
  check(i >= 0 && j >= i + start.length && i === xml.lastIndexOf(start) && j === xml.lastIndexOf(end));
  return xml.slice(i + start.length,j);
}
export const escapes: Record<string,string> = {amp:'&',lt:'<',gt:'>',apos:"'",quot:'"','#39':"'",'#34':'"','#x27':"'",'#x22':'"'};
function matches(xml: string, expected: Record<string,string>) {
  for (const [tag,value] of Object.entries(expected)) {
    const text = single(xml,tag);
    check(!text.includes('<') && text.replace(/&(amp|lt|gt|apos|quot|#39|#34|#x27|#x22);/g,(_,key) => escapes[key]) === value);
  }
}
function localAddress(xml: string, street: string, number: string, district: string, postal: string) {
  matches(xml,{xLgr:street,nro:number,xBairro:district,CEP:postal,cMun:SORRISO,UF:'MT'});
}

const invoiceEnd = /<\/infNFe><\/NFe>$/;
const consumerEnd = /<\/infNFe><infNFeSupl><qrCode>https:\/\/example\.invalid\/qr\?p=([0-9A-Z]{44})\|3\|2<\/qrCode><urlChave>https:\/\/example\.invalid\/consulta<\/urlChave><\/infNFeSupl><\/NFe>$/;

export async function parseGoods(raw: unknown, body: Request, product: Product, entity: Entity, place: Place) {
  const r = record(raw);
  const {xml,sha256} = r;
  check(eligible(product) && body.model === product.draft.model &&
    (body.model === '65' ? body.include_qr_preview === true : !Object.hasOwn(body,'include_qr_preview')) &&
    Object.keys(r).length === (product.draft.document ? 20 : 19) && identifiers.every(key => r[key] === body[key]) &&
    r.unit === product.unit && r.quantity_milli === product.draft.quantity && r.amount_centavos === saleAmount(product.draft) &&
    r.layout === '4.00' && r.environment === 2 && r.issuance === 'BLOCKED' && r.signed === false && r.reserved === false &&
    typeof xml === 'string' && typeof sha256 === 'string' && /^[0-9a-f]{64}$/.test(sha256));
  const envelope = /^<NFe xmlns="http:\/\/www\.portalfiscal\.inf\.br\/nfe"><infNFe (?:versao="4\.00" Id="NFe([0-9A-Z]{44})"|Id="NFe([0-9A-Z]{44})" versao="4\.00")>/.exec(xml);
  check(envelope && !/\p{Cs}/u.test(xml));
  const key = envelope[1] || envelope[2];
  const prefix = '51' + body.issued_at.slice(2,4) + body.issued_at.slice(5,7) + place.cnpj + body.model + String(body.series).padStart(3,'0') +
    String(body.number).padStart(9,'0') + '1' + body.numeric_code;
  // Verify the access key embedded by the server, including alphanumeric
  // CNPJ characters. This is a consistency check, never a reservation.
  let sum = 0;
  for (let i = 0; i < prefix.length; i++) sum += (prefix.charCodeAt(prefix.length - 1 - i) - 48) * (2 + i % 8);
  const digit = 11 - sum % 11;
  check(key.slice(0,-1) === prefix && key.slice(-1) === String(digit >= 10 ? 0 : digit));
  // B-BR-FIS-048. Match the whole fixed ending as text, independently of the
  // digest, and compare its key with the verified one. It is never a link.
  const end = (body.model === '65' ? consumerEnd : invoiceEnd).exec(xml);
  check(end && end[1] === (body.model === '65' ? key : undefined));
  const data = xml.slice(envelope[0].length,end.index);
  check(!/<[!?]|<[^>]*:|<\/?(?:NFe|infNFe|Signature|infNFeSupl|qrCode|urlChave|script|IBSCBS|CEST)\b/i.test(data));
  matches(data,{cUF:'51',cMunFG:SORRISO,tpAmb:'2',mod:body.model,tpImp:body.model === '55' ? '1' : '4',tpEmis:'1',
    cNF:body.numeric_code,cDV:key.slice(-1),serie:String(body.series),nNF:String(body.number),dhEmi:body.issued_at});
  matches(single(data,'ide'),{tpNF:'1',idDest:'1',finNFe:'1',indFinal:'1',indPres:'1',indIntermed:'0'});
  const issuer = single(data,'emit');
  matches(issuer,{CNPJ:place.cnpj,xNome:entity.name,IE:body.issuer_ie,CRT:'1'});
  localAddress(single(issuer,'enderEmit'),body.issuer_street,body.issuer_number,body.issuer_district,body.issuer_postal_code);
  if (body.model === '55') {
    const buyer = single(data,'dest');
    matches(buyer,{CNPJ:body.buyer_cnpj,indIEDest:'9',xNome:recipient});
    localAddress(single(buyer,'enderDest'),body.buyer_street,body.buyer_number,body.buyer_district,body.buyer_postal_code);
  } else {
    // The consumer group is fixed apart from the document. Compare it whole.
    const document = body.consumer_document, tag = document?.length === 11 ? 'CPF' : 'CNPJ';
    const dest = document ? '<dest><' + tag + '>' + document + '</' + tag + '><xNome>' + recipient + '</xNome><indIEDest>9</indIEDest></dest>' : '';
    check(data.includes('</emit>' + dest + '<det ') && data.split(/<dest\b/).length === (dest ? 2 : 1));
  }
  const {draft} = product;
  if (draft.document) {
    const doc = parseDocument(r.document);
    check(JSON.stringify(doc) === JSON.stringify(draft.document) &&
      JSON.stringify(body.document_items) === JSON.stringify(references(doc)));
    verifyDocument(data,doc,product);
  } else {
    check(!Object.hasOwn(body,'document_items') && !Object.hasOwn(r,'document') &&
      data.includes('<det nItem="1">') && data.split('<det ').length === 2);
    verifyLine(data,product,draft,body.model === '65',0,0);
    const total = decimal(draft.amount,2);
    matches(single(data,'ICMSTot'),{vProd:total,vNF:total,vPIS:'0.00',vCOFINS:'0.00',vFrete:'0.00',vDesc:'0.00'});
    matches(single(data,'transp'),{modFrete:'9'});
    matches(single(data,'detPag'),{indPag:'0',tPag:'01',vPag:total});
  }
  await verifyPreviewDigest(xml,sha256);
  return {xml,sha256,day:body.issued_at.slice(0,10)};
}

function verifyLine(data:string, product:Product, item:Pick<Draft,'quantity'|'amount'>, anonymous:boolean, discount:number, freight:number) {
  const {profile} = product;
  check(profile);
  const qty = decimal(item.quantity,3), price = decimal(scaledPrice(item),10), prod = single(data,'prod');
  matches(prod,{cProd:product.sku,cEAN:profile.gtin,cEANTrib:profile.gtin,CFOP:'5102',NCM:profile.ncm,
    xProd:anonymous ? anonymousLabel : profile.description,uCom:product.unit,uTrib:product.unit,
    qCom:qty,qTrib:qty,vUnCom:price,vUnTrib:price,vProd:decimal(item.amount,2),indTot:'1'});
  for (const [tag,value] of Object.entries({vDesc:discount,vFrete:freight})) {
    if (value) matches(prod,{[tag]:decimal(value,2)});
    else check(!prod.includes('<' + tag));
  }
  // Bind each zero to the right contribution. A matching total or digest
  // alone cannot show that both item-level groups use the selected scenario.
  const tax = single(data,'imposto');
  matches(single(tax,'ICMSSN102'),{orig:'0',CSOSN:'102'});
  for (const name of ['PIS','COFINS']) {
    const group = single(tax,name);
    check(group === '<' + name + 'Outr><CST>49</CST><vBC>0.00</vBC><p' + name + '>0.00</p' + name +
      '><v' + name + '>0.00</v' + name + '></' + name + 'Outr>');
  }
}

// Compare each ordered line and simulated payment with the reviewed document.
function verifyDocument(data:string, doc:CommercialDocument, product:Product) {
  const rows = Array.from(data.matchAll(/<det nItem="([0-9]+)">([\s\S]*?)<\/det>/g));
  check(rows.length === doc.items.length && data.match(/<det\b/g)?.length === rows.length);
  for (const [n,i] of doc.items.entries()) {
    const p = product.products?.get(i.sku);
    check(p && rows[n][1] === String(n+1));
    verifyLine(rows[n][2],p,{quantity:i.quantity_milli,amount:i.amount_centavos},doc.model === '65' && n === 0,
      i.discount_centavos,i.freight_centavos);
  }
  const gross = doc.items.reduce((sum,i) => sum+i.amount_centavos,0);
  matches(single(data,'ICMSTot'),{vProd:decimal(gross,2),vNF:decimal(doc.total_centavos,2),vPIS:'0.00',vCOFINS:'0.00',
    vFrete:decimal(doc.freight_centavos,2),vDesc:decimal(doc.discount_centavos,2)});
  matches(single(data,'transp'),{modFrete:doc.freight_centavos ? '0' : '9'});
  const methods = {CASH:'01', CREDIT_CARD:'03', DEBIT_CARD:'04', PIX:'17'};
  const payments = doc.payments.map((p,n) => {
    const brand = p.method === 'PIX' ? '' : '<tBand>99</tBand>';
    const card = p.method === 'CASH' ? '' : '<card><tpIntegra>1</tpIntegra><CNPJ>ZZADQUIRENTE04</CNPJ>' +
      brand + '<cAut>SIMULADO-' + (n+1) + '</cAut></card>';
    return '<detPag><indPag>0</indPag><tPag>' + methods[p.method] + '</tPag><vPag>' + decimal(p.amount_centavos,2) +
      '</vPag>' + card + '</detPag>';
  });
  check(single(data,'pag') === payments.join('') && data.match(/<detPag>/g)?.length === payments.length);
}
