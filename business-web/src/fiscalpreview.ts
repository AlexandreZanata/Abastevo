import type { CompanyTransport } from './api.js';
import { cents } from './expensereviews.js';
import { parseEntity, parsePlace, type Place } from './legal.js';
import type { DraftParty } from './fiscalparties.js';
import type { ReviewInput, parseReview } from './fiscalreview.js';
import { record } from './model.js';
import { check, day } from './reviewqueue.js';

export const SORRISO = '5107925';
type Review = ReturnType<typeof parseReview>;
type Company = {id: string; name: string; revision: number};
type Page<T> = {items: T[]; ids: Set<string>; cursors: Set<string>; next: string};
export interface Preview {
  entities: Page<Company>; entity: Company | null;
  places: Page<Place> | null; place: Place | null;
  // The buyer that the draft froze, after the user asks for it (B-BR-FIS-239).
  buyer?: DraftParty;
  result: {xml: string; sha256: string; day: string; discount?: number; withheld?: number} | null;
}

// Check continuity before filtering, even on a page with no eligible choices.
function page<T extends Company>(raw: Record<string, unknown>, held: Page<T> | null, parse: (raw: unknown) => T & {eligible: boolean}): Page<T> {
  const next = raw.next_cursor;
  check(Array.isArray(raw.items) && raw.items.length <= 50 && typeof next === 'string' && next.length <= 8192);
  const items = held?.items.slice() ?? [], ids = new Set(held?.ids), cursors = new Set(held?.cursors);
  check(!next || !cursors.has(next));
  if (next) cursors.add(next);
  for (const row of raw.items) {
    const item = parse(row);
    check(!ids.has(item.id));
    ids.add(item.id);
    if (item.eligible) items.push(item);
  }
  return {items, ids, cursors, next};
}
export async function companies(api: CompanyTransport, base: string, signal: AbortSignal, held: Preview['entities'] | null) {
  const raw = await api.privatePost(base + 'legal-entities/list', {limit:50, state:'DECLARED', ...(held && {cursor:held.next})}, signal);
  return page<Company>(raw, held, row => {
    const {id, name, revision, state, kind} = parseEntity(row);
    check(record(row).data_mode === 'SYNTHETIC' && state === 'DECLARED');
    return {id, name, revision, eligible:kind === 'COMPANY'};
  });
}
export async function establishments(api: CompanyTransport, base: string, signal: AbortSignal, entity: Company, held: Preview['places']) {
  const path = base + 'legal-entities/' + entity.id + '/establishments/list';
  const raw = await api.privatePost(path, {limit:50, ...(held && {cursor:held.next})}, signal);
  return page<Place>(raw, held, row => {
    const place = parsePlace(row, entity.id);
    return {...place, eligible:place.city === SORRISO && cnpj(place.cnpj)};
  });
}

const fields = ['issued_at','issue_city','series','number','provider_im','municipal_code','description','simples_basis_points',
  'buyer_cnpj','buyer_name','buyer_city','buyer_postal_code','buyer_street','buyer_number','buyer_district',
  'nbs','operation','cst','classification'] as const;
// B-BR-FIS-264. Only a form that leaves the ordinary scenario carries these.
export type VariantInput = {buyer_cpf: string; rate: string; discount: string};
export type PreviewInput = Record<typeof fields[number], string> & {confirmed: boolean; variant?: VariantInput};

export function cnpj(value: string) {
  if (!/^[0-9A-Z]{12}[0-9]{2}$/.test(value) || value === '00000000000000') return false;
  // Alphanumeric CNPJ uses each ASCII code minus 48, including letters.
  for (const end of [12,13]) {
    let sum = 0;
    for (let i = 0; i < end; i++) sum += (value.charCodeAt(i) - 48) * (2 + (end - i - 1) % 8);
    const rest = sum % 11;
    if (Number(value[end]) !== (rest < 2 ? 0 : 11 - rest)) return false;
  }
  return true;
}
export function cpf(value: string) {
  if (!/^[0-9]{11}$/.test(value) || /^(.)\1+$/.test(value)) return false;
  for (const end of [9,10]) {
    let sum = 0;
    for (let i = 0; i < end; i++) sum += Number(value[i]) * (end + 1 - i);
    const rest = sum % 11;
    if (Number(value[end]) !== (rest < 2 ? 0 : 11 - rest)) return false;
  }
  return true;
}
export const line = (v: string, limit: number, address = false) => v && v === v.trim() && [...v].length <= limit &&
  !/[\p{C}\p{Default_Ignorable_Code_Point}\u2800\ufffd]|[^\S ]/u.test(v) && (!address || !/[^\x20-\xff]/.test(v));
export const code = (v: string, width: number) => v.length === width && /^[0-9]+$/.test(v) && Number(v) > 0;
export const validLocalTime = (v: string) => /^20\d\d-\d\d-\d\dT(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d)?$/.test(v) && day(v.slice(0,10));

// B-BR-FIS-104. Joint Act 27/2026 starts the RTC duty of Simples outside the
// regular regime on 1 March 2027. The older restricted Annex I disagrees for
// the first two months of the year.
export const RTC_REQUIRED = '2027-03-01';
export const rtcConflict = (competence: string) => competence >= '2027-01-01' && competence < RTC_REQUIRED;

// All four codes or none before that day. The names are those of the form.
const RTC_CODES = {nbs:'NBS do serviço', operation:'Indicador da operação', cst:'Código de situação tributária (CST)',
  classification:'Classificação tributária'} as const;
type RTCCodes = {[code in keyof typeof RTC_CODES]: string};
export function rtcMissing(v: RTCCodes, competence: string) {
  const missing = (Object.keys(RTC_CODES) as (keyof RTCCodes)[]).filter(code => !v[code]).map(code => RTC_CODES[code]);
  const required = competence >= RTC_REQUIRED;
  if (!missing.length || missing.length === 4 && !required) return '';
  return (required ? 'A partir da competência de 1º de março de 2027, informe os quatro códigos de IBS e CBS. '
    : 'Informe os quatro códigos de IBS e CBS ou deixe todos em branco. ') +
    (missing.length > 1 ? 'Faltam: ' : 'Falta: ') + missing.join(', ') + '.';
}

// LC 116/2003, art. 3, XX and XXIII to XXV place the ISS of these where the
// buyer is, so the rehearsal cannot assume Sorriso for a buyer elsewhere.
const BUYER_PLACE = ['0422','0423','0509','1501','1509','1705'];
function variation(v: VariantInput, corporate: string, city: string, service: string, gross: number) {
  check(Object.keys(v).length === 3 && [v.buyer_cpf,v.rate,v.discount].every(x => typeof x === 'string'));
  const away = city !== SORRISO, off = v.discount ? cents(v.discount) : '0';
  check(off !== null && Number(off) < gross && (!v.rate || /^[1-9]\d{0,2}$/.test(v.rate) && Number(v.rate) <= 500));
  check(v.buyer_cpf ? !corporate && cpf(v.buyer_cpf) : corporate);
  check(!away || !BUYER_PLACE.includes(service.slice(0,4)));
  check(!v.rate || !away && !v.buyer_cpf);
  check(away || v.buyer_cpf || v.rate || off !== '0');
  return {buyer_cpf:v.buyer_cpf, iss_withheld_basis_points:Number(v.rate), unconditional_discount_centavos:Number(off)};
}

export function previewRequest(input: PreviewInput, source: ReviewInput, sale: string, review: Review, entity: Company, place: Place) {
  check(Object.keys(input).length === fields.length + (input.variant ? 2 : 1) && fields.every(k => Object.hasOwn(input,k) && typeof input[k] === 'string') &&
    Object.hasOwn(input,'confirmed') && input.confirmed === true);
  const {confirmed, variant:options, ...v} = input;
  const date = v.issued_at.slice(0,10);
  check(validLocalTime(v.issued_at) && date >= source.competence && date <= review.day && v.issue_city === SORRISO &&
    code(v.buyer_city,7) && (options || v.buyer_city === SORRISO));
  check(/^[1-9]\d{0,4}$/.test(v.series) && Number(v.series) <= 49999 && /^[1-9]\d{0,14}$/.test(v.number) &&
    /^(?:0|[1-9]\d{0,3})$/.test(v.simples_basis_points) && line(v.description,2000) &&
    (!v.provider_im || line(v.provider_im,15)) && (!v.municipal_code || code(v.municipal_code,3)));
  const variant = options && variation(options,v.buyer_cnpj,v.buyer_city,source.service_code,review.amount);
  check((variant?.buyer_cpf || cnpj(v.buyer_cnpj)) && v.buyer_cnpj !== place.cnpj && line(v.buyer_name,300) && code(v.buyer_postal_code,8) &&
    line(v.buyer_street,255,true) && line(v.buyer_number,60,true) && line(v.buyer_district,60,true));
  check(!rtcMissing(v,source.competence));
  if (v.nbs) check(code(v.nbs,9) && code(v.operation,6) && code(v.classification,6) && v.cst === v.classification.slice(0,3));
  const body = {...v, ...source, sale_id:sale, legal_entity_id:entity.id, entity_revision:entity.revision,
    establishment_id:place.id, establishment_revision:place.revision, profile:variant ? 'DOMESTIC_SIMPLES_SERVICE_V1' : 'DOMESTIC_B2B_SIMPLIFIED', ...(variant && {variant}),
    issued_at:v.issued_at + (v.issued_at.length === 16 ? ':00' : '') + '-04:00',
    series:Number(v.series), number:Number(v.number), simples_basis_points:Number(v.simples_basis_points)};
  check(new TextEncoder().encode(JSON.stringify(body)).length <= 8192);
  return body;
}

// Check the transport and the expected unsigned envelope. Never interpret the
// response as markup. This is neither an XSD check nor a digital signature.
export async function parsePreview(raw: unknown, body: ReturnType<typeof previewRequest>, place: Place, review: Review) {
  const r = record(raw);
  const {xml, sha256, review_day} = r;
  check(Object.keys(r).length === 15 && r.draft_id === body.draft_id && r.sale_id === body.sale_id &&
    r.legal_entity_id === body.legal_entity_id && r.entity_revision === body.entity_revision &&
    r.establishment_id === body.establishment_id && r.establishment_revision === body.establishment_revision &&
    r.amount_centavos === review.amount && day(review_day) && review_day >= review.day && r.issuance === 'BLOCKED' &&
    r.signed === false && r.reserved === false && r.layout === '1.02' && r.environment === 2 &&
    typeof xml === 'string' && typeof sha256 === 'string' && /^[0-9a-f]{64}$/.test(sha256));
  const id = 'DPS' + body.issue_city + '2' + place.cnpj + String(body.series).padStart(5,'0') + String(body.number).padStart(15,'0');
  const reais = (value: number) => String(value).padStart(3,'0').replace(/(\d\d)$/,'.$1');
  const cities = [...xml.matchAll(/<cMun>([^<]*)/g)];
  const {buyer_cpf:person = '', iss_withheld_basis_points:withheld = 0, unconditional_discount_centavos:discount = 0} = body.variant ?? {};
  const envelope = /^<DPS xmlns="http:\/\/www\.sped\.fazenda\.gov\.br\/nfse" versao="1\.02">/.exec(xml);
  check(envelope && xml.startsWith(envelope[0] + '<infDPS Id="' + id + '"><tpAmb>2</tpAmb>') &&
    xml.endsWith('</infDPS></DPS>') && !/<[!?]|<Signature|\p{Cs}/u.test(xml) &&
    xml.includes('<dCompet>' + body.competence + '</dCompet>') && xml.includes('<dhEmi>' + body.issued_at + '</dhEmi>') &&
    xml.includes('<toma>' + (person ? '<CPF>' + person + '</CPF>' : '<CNPJ>' + body.buyer_cnpj + '</CNPJ>')) && xml.includes('<prest><CNPJ>' + place.cnpj + '</CNPJ>') &&
    xml.includes('<cTribNac>' + body.service_code + '</cTribNac>') &&
    xml.includes('<vServ>' + reais(review.amount) + '</vServ>') && cities.every(([,city]) => city === body.buyer_city) && (!body.variant || cities.length === 1) &&
    (withheld ? xml.includes('<tpRetISSQN>2</tpRetISSQN><pAliq>' + reais(withheld) + '</pAliq>') : !/<pAliq>|<tpRetISSQN>[^1]/.test(xml)) &&
    (discount ? xml.includes('<vDescCondIncond><vDescIncond>' + reais(discount) + '</vDescIncond></vDescCondIncond>') : !xml.includes('<vDesc')));
  await verifyPreviewDigest(xml,sha256);
  return {xml, sha256, day:review_day, discount, withheld};
}

export async function verifyPreviewDigest(xml: string, sha256: string) {
  const digest = new Uint8Array(await globalThis.crypto.subtle.digest('SHA-256', new TextEncoder().encode(xml)));
  check([...digest].map(byte => byte.toString(16).padStart(2,'0')).join('') === sha256);
}
