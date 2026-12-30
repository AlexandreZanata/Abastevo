import type { Fiscal } from './fiscal.js';
import { type CommercialDocument, net, parseDocument } from './fiscalcommercial.js';
import { integer, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check } from './reviewqueue.js';

type Overview = NonNullable<Fiscal['state']['view']>;
export type ProductSelection = {sku: string} | {draft_id: string};
export interface Profile { description: string; ncm: string; origin: string; gtin: string; cest: string }
export interface ProductInput extends Profile { noGtin: boolean; confirmed: boolean }
const NCM_EDITION = '2026-12-10';
export interface Product {
  sku: string; unit: string; revision: number; profile: Profile | null;
  ncmReference: {edition: typeof NCM_EDITION; listed: boolean} | null;
  draft: {id: string; sale: string; model: '55' | '65'; quantity: number; amount: number; document?: CommercialDocument} | null;
  products?: ReadonlyMap<string,Product>;
}
export const NO_GTIN = 'SEM GTIN';
export function validGTIN(value: string): boolean {
  if (![8,12,13,14].includes(value.length) || !nonzero(value)) return false;
  let total = 0, weight = 1;
  for (let i = value.length - 1; i >= 0; i--) {
    total += Number(value[i]) * weight;
    weight = 4 - weight;
  }
  return total % 10 === 0;
}
const nonzero = (value: string) => /^[0-9]+$/.test(value) && /[1-9]/.test(value);
export const validDescription = (value: string) =>
  /^[\x20-\x7e\xa1-\xac\xae-\xff]{1,120}$/.test(value) && value === value.trim();

function parseProfile(raw: unknown): Profile {
  const p = record(raw);
  const {description,ncm,origin,gtin,cest} = p;
  check(Object.keys(p).length === 5 && typeof description === 'string' && validDescription(description) &&
    typeof ncm === 'string' && ncm.length === 8 && nonzero(ncm) &&
    typeof origin === 'string' && /^[0-8]$/.test(origin) &&
    typeof gtin === 'string' && (gtin === NO_GTIN || validGTIN(gtin)) &&
    typeof cest === 'string' && (!cest || cest.length === 7 && nonzero(cest)));
  return {description,ncm,origin,gtin,cest};
}

export function productProfile(input: ProductInput): Profile {
  const {confirmed,noGtin,...fields} = input;
  check(confirmed === true && typeof noGtin === 'boolean' &&
    (noGtin ? fields.gtin === '' : fields.gtin !== NO_GTIN));
  return parseProfile({...fields, gtin:noGtin ? NO_GTIN : fields.gtin});
}

export function productSelection(raw: ProductSelection, view: Overview): ProductSelection | null {
  const f = record(raw);
  if (Object.keys(f).length !== 1) return null;
  if (validCode(f.sku) && view.items.some(i => i.sku === f.sku)) return {sku:f.sku};
  if (isUuid(f.draft_id) && view.drafts.some(d => d.id === f.draft_id && d.model !== 'NFSE')) return {draft_id:f.draft_id};
  return null;
}

function parseNcmReference(raw: unknown): NonNullable<Product['ncmReference']> {
  const ref = record(raw);
  check(Object.keys(ref).length === 2 && ref.edition === NCM_EDITION && typeof ref.listed === 'boolean');
  return {edition:ref.edition,listed:ref.listed};
}

export function parseProduct(raw: unknown, selection: ProductSelection, view: Overview, expectedUnit?:string): Product {
  const p = record(raw);
  const {sku,unit} = p;
  const revision = integer(p.revision,Number.MAX_SAFE_INTEGER);
  const byDraft = 'draft_id' in selection;
  check(validCode(sku) && typeof unit === 'string' && /^(UN|L|KG|M)$/.test(unit) && p.issuance === 'BLOCKED' &&
    revision >= 0 && p.status === (revision ? 'DECLARED' : 'MISSING') &&
    Object.hasOwn(p,'profile') === !!revision && Object.hasOwn(p,'ncm_reference') === !!revision &&
    Object.hasOwn(p,'draft') === byDraft && Object.keys(p).length === 5 + (revision ? 2 : 0) + Number(byDraft));
  const profile = revision ? parseProfile(p.profile) : null;
  const ncmReference = revision ? parseNcmReference(p.ncm_reference) : null;
  const stock = view.items.find(i => i.sku === sku);
  check(!stock || stock.unit === unit);
  if (!byDraft) {
    check((stock || expectedUnit === unit) && sku === selection.sku);
    return {sku,unit,revision,profile,ncmReference,draft:null};
  }
  // The sale or inventory can be outside this page of the journal.
  const source = view.drafts.find(v => v.id === selection.draft_id);
  const d = record(p.draft);
  const quantity = integer(d.quantity_milli,1_000_000_000), amount = integer(d.amount_centavos);
  check(source && !view.drafts.some(other => other.id === source.sale) &&
    Object.keys(d).length === 5 + Number(!!source.document) && d.draft_id === source.id && d.sale_id === source.sale &&
    (d.model === '55' || d.model === '65') && d.model === source.model && quantity > 0 && amount > 0);
  const sale = view.entries.find(e => e.id === source.sale);
  check(!sale || sale.kind === 'SALE' && !sale.corrected && !sale.returned && sale.sku === sku && sale.unit === unit &&
    sale.quantity === -quantity && sale.revenue === amount);
  const document = source.document && parseDocument(d.document);
  if (document) {
    const first = document.items[0];
    check(document.model === d.model && first.sale_id === source.sale && first.sku === sku && first.unit === unit &&
      first.product_revision === revision && first.quantity_milli === quantity && net(first) === amount);
    for (const [n,item] of document.items.entries()) {
      const entry = view.entries.find(e => e.id === item.sale_id);
      check(!entry || entry.document === source.sale && entry.line === n + 1 && entry.sku === item.sku && entry.unit === item.unit &&
        entry.quantity === -item.quantity_milli && entry.revenue === net(item) && !entry.returned);
    }
    for (const e of view.entries) if (e.document === source.sale) check(e.line && document.items[e.line-1]?.sale_id === e.id);
  } else check(!Object.hasOwn(d,'document'));
  return {sku,unit,revision,profile,ncmReference,draft:{id:source.id,sale:source.sale,model:d.model,quantity,amount,...(document && {document})}};
}

// The draft supplies the ordered references, including products outside the
// current stock page. Fetch each profile once and bind it to that revision.
export async function readProducts(first:Product, view:Overview, read:(sku:string)=>Promise<unknown>) {
  const doc = first.draft?.document;
  if (!doc) return first;
  const products = new Map<string,Product>([[first.sku,{...first,draft:null}]]);
  for (const item of doc.items) {
    if (products.has(item.sku)) continue;
    const current = parseProduct(await read(item.sku), {sku:item.sku}, view, item.unit);
    check(current.revision === item.product_revision && current.unit === item.unit);
    products.set(current.sku,current);
  }
  return {...first,products};
}

export function verifySavedProduct(current: Product, previous: Product, submitted: Profile) {
  check(current.sku === previous.sku && previous.unit === current.unit &&
    current.draft?.quantity === previous.draft?.quantity && current.draft?.amount === previous.draft?.amount &&
    current.revision > previous.revision && current.profile);
  // A replay can legitimately reveal a more recent declaration from another member.
  if (current.revision === previous.revision + 1) {
    for (const key of Object.keys(submitted) as (keyof Profile)[]) check(current.profile[key] === submitted[key]);
  }
}
