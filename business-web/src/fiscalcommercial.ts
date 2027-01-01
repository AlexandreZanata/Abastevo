import { stockQuantity } from './fiscalcorrection.js';
import { integer, occurredInput, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export const TENDERS = {CASH:'Dinheiro', PIX:'Pix', CREDIT_CARD:'Cartão de crédito', DEBIT_CARD:'Cartão de débito'};
export interface CommercialInput {
  model:string; number:string; occurred?:string; discount:string; freight:string;
  items:{sku:string; unit:string; quantity:string; amount:string}[];
  payments:{method:string; amount:string}[];
}
type Item = {sku:string; unit:string; quantity_milli:number; amount_centavos:number};
type Payment = {method:keyof typeof TENDERS; amount_centavos:number};
type Header = {model:'55'|'65'; external_number:string; discount_centavos:number; freight_centavos:number};
type Order = Header & {items:Item[]; payments:Payment[]};

function header(model:unknown, number:unknown, discount:number, freight:number): Header {
  check((model === '55' || model === '65') && typeof number === 'string' && /^[1-9][0-9]{0,8}$/.test(number) &&
    discount >= 0 && freight >= 0 && (!freight || model === '55'));
  return {model,external_number:number,discount_centavos:discount,freight_centavos:freight};
}
function item(sku:unknown, unit:unknown, quantity:number, amount:number): Item {
  check(validCode(sku) && typeof unit === 'string' && /^(UN|L|KG|M)$/.test(unit) && quantity > 0 && amount > 0);
  return {sku,unit,quantity_milli:quantity,amount_centavos:amount};
}
function payment(method:unknown, amount:number): Payment {
  check(known(TENDERS,method) && amount > 0);
  return {method,amount_centavos:amount};
}

// B-BR-FIS-261. Compare integer remainders. Ties go to the earlier line.
function split(items:Item[], gross:number, amount:number) {
  const total = BigInt(gross);
  const shares = items.map(({amount_centavos}, index) => {
    const n = BigInt(amount_centavos) * BigInt(amount);
    return {index, quotient:Number(n / total), remainder:n % total};
  });
  const values = shares.map(s => s.quotient);
  const extra = amount - values.reduce((sum,v) => sum + v,0);
  shares.sort((a,b) => a.remainder === b.remainder ? a.index - b.index : a.remainder > b.remainder ? -1 : 1);
  for (const {index} of shares.slice(0,extra)) values[index]++;
  return values;
}

function allocate(order:Order) {
  const {items,payments,discount_centavos:discount,freight_centavos:freight} = order;
  check(items.length > 0 && items.length <= 20 && payments.length > 0 && payments.length <= 4);
  const gross = items.reduce((sum,i) => sum + i.amount_centavos,0);
  const total = gross - discount + freight;
  check(discount < gross && freight <= gross && total <= 1_000_000_000_000 && (order.model !== '65' || total < 1_000_000) &&
    payments.reduce((sum,p) => sum + p.amount_centavos,0) === total);
  const discounts = split(items,gross,discount), freights = split(items,gross,freight);
  const lines = items.map((i,n) => {
    check(i.amount_centavos - discounts[n] + freights[n] > 0 && items.every(other => other.sku !== i.sku || other.unit === i.unit));
    return {...i, discount_centavos:discounts[n], freight_centavos:freights[n]};
  });
  return {...order, items:lines, total_centavos:total};
}
export type CommercialReview = ReturnType<typeof allocate>;
export const net = (line:CommercialReview['items'][number]) => line.amount_centavos - line.discount_centavos + line.freight_centavos;

export function commercialInput(input:CommercialInput) {
  const money = (v:string) => v.trim() ? scaledStock(v,2) : 0;
  const document = {
    ...header(input.model,input.number,money(input.discount),money(input.freight)),
    items:input.items.map(i => item(i.sku,i.unit,stockQuantity(i.quantity),money(i.amount))),
    payments:input.payments.map(p => payment(p.method,money(p.amount))),
  };
  return {command:{kind:'COMMERCIAL',document,...occurredInput(input.occurred)}, review:allocate(document)};
}

// B-BR-FIS-280. Recompute every share before the document reaches the panel.
// Return a canonical key order so the preview can compare its snapshot exactly.
export function parseDocument(raw:unknown) {
  const d = record(raw);
  check(Object.keys(d).length === 7 && Array.isArray(d.items) && d.items.length <= 20 &&
    Array.isArray(d.payments) && d.payments.length <= 4);
  const rows = d.items.map(record);
  const order = allocate({
    ...header(d.model,d.external_number,integer(d.discount_centavos),integer(d.freight_centavos)),
    items:rows.map(i => item(i.sku,i.unit,integer(i.quantity_milli,1_000_000_000),integer(i.amount_centavos))),
    payments:d.payments.map(value => {
      const p = record(value);
      check(Object.keys(p).length === 2);
      return payment(p.method,integer(p.amount_centavos));
    }),
  });
  check(d.total_centavos === order.total_centavos);
  const revisions = new Map<string,number>();
  const items = order.items.map((line,n) => {
    const row = rows[n], revision = integer(row.product_revision,Number.MAX_SAFE_INTEGER);
    check(Object.keys(row).length === 8 && isUuid(row.sale_id) && revision >= 0 &&
      (!revisions.has(line.sku) || revisions.get(line.sku) === revision) &&
      row.discount_centavos === line.discount_centavos && row.freight_centavos === line.freight_centavos);
    revisions.set(line.sku,revision);
    return {...line,sale_id:row.sale_id,product_revision:revision};
  });
  check(new Set(items.map(i => i.sale_id)).size === items.length);
  return {...order,items};
}
export type CommercialDocument = ReturnType<typeof parseDocument>;
export const references = (doc:CommercialDocument) => doc.items.map(({sale_id,sku,product_revision}) => ({sale_id,sku,product_revision}));
