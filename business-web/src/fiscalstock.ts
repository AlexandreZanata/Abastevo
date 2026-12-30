import type { CompanyTransport } from './api.js';
import type { Fiscal, FiscalEntry } from './fiscal.js';
import { integer, tally } from './fiscalvalues.js';
import { record } from './model.js';
import { check, day } from './reviewqueue.js';

type Overview = NonNullable<Fiscal['state']['view']>;
export type StockItem = Overview['items'][number];
type Balance = {quantity:number; value:number};
type Movement = FiscalEntry & {revision:number; day:string; after:Balance};
type Position = {cursor:string; revision:number; closing:Balance; newer?:Movement; digest?:string};
export interface StockPage {
  index:number; opening:Balance; closing:Balance; movements:Movement[]; more:boolean; trace:StockTrace;
}

const fields = ['revision','operation_id','original_id','kind','recorded_at','reporting_day','quantity_delta_milli',
  'value_delta_centavos','quantity_after_milli','value_after_centavos','revenue_centavos','cost_centavos',
  'expense_centavos','adjustment_centavos'];
const effects = ['quantity','value','cost','expense','adjustment','revenue'] as const;
function balance(q:unknown,v:unknown): Balance {
  const quantity = integer(q,1_000_000_000), value = integer(v);
  check(quantity >= 0 && value >= 0 && (quantity > 0 || !value));
  return {quantity,value};
}
const same = (a:Balance,b:Balance) => a.quantity === b.quantity && a.value === b.value;

function movement(raw:unknown, item:StockItem, decode:(row:unknown)=>FiscalEntry): Movement {
  const r = record(raw), at = r.recorded_at;
  const linked = Object.hasOwn(r,'corrects_id'), old = Object.hasOwn(r,'unit');
  check(Object.keys(r).length === fields.length + Number(linked) + Number(old) && (!old || r.unit !== item.unit) && fields.every(k => Object.hasOwn(r,k)) &&
    r.kind !== 'EXPENSE' && r.kind !== 'SERVICE' && day(r.reporting_day) && typeof at === 'string' && day(at.slice(0,10)) &&
    /^.{10}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(at) &&
    Number.isFinite(Date.parse(at)));
  // Reuse the overview's operation shapes, including return and reversal signs.
  const e = decode({...r,sku:item.sku,unit:old ? r.unit : item.unit,recorded_at:new Date(at).toISOString()});
  const after = balance(r.quantity_after_milli,r.value_after_centavos);
  return {...e,at,revision:tally(r.revision),day:r.reporting_day,after};
}

function before(m:Movement): Balance {
  const b = balance(m.after.quantity - m.quantity,m.after.value - m.value);
  if (!m.original && (!m.corrects || m.kind === 'SUPPLIER_RETURN') && m.quantity < 0) {
    // Half up at the centavo. A product of the two bounds exceeds 2^53.
    const q = BigInt(b.quantity);
    check(BigInt(-m.value) === (BigInt(b.value) * BigInt(-m.quantity) + q / 2n) / q);
  }
  return b;
}
// An item can only change unit from zero, with a new original movement.
function starts(m:Movement) {
  return !m.original && !m.corrects && m.after.quantity === m.quantity && m.after.value === m.value;
}
function correction(source:FiscalEntry, undo:Movement) {
  check(!source.original && source.sku === undo.sku && source.unit === undo.unit && source.corrects === undo.corrects &&
    (undo.kind === 'REVERSAL' || source.kind === 'SALE') && effects.every(k => source[k] === -undo[k]));
}

// Keep only page boundaries, operation identities and unresolved corrections
// while open. Every visit, including going back, needs a fresh authorized read.
export class StockTrace {
  readonly #positions:Position[];
  readonly #seen = new Set<string>();
  readonly #pending = new Map<string,Movement>();
  readonly #entries:Map<string,FiscalEntry>;
  readonly #drafts:Overview['drafts'];
  constructor(view:Overview, readonly item:StockItem, private readonly place:object = {}) {
    this.#drafts = view.drafts;
    this.#positions = [{cursor:'',revision:item.revision,closing:balance(item.quantity,item.value)}];
    this.#entries = new Map(view.entries.map(e => [e.id,e]));
  }
  private match(m:Movement) {
    const visible = this.#entries.get(m.id), undo = this.#pending.get(m.id);
    check(!this.#seen.has(m.id) && !this.#drafts.some(d => d.id === m.id ||
      d.sale === m.id && (d.model === 'NFSE' || m.kind !== 'SALE' || undo)));
    if (visible) check(visible.kind === m.kind && visible.original === m.original && visible.corrects === m.corrects &&
      visible.sku === m.sku && visible.unit === m.unit && visible.at === m.at &&
      visible.corrected === !!undo && effects.every(k => visible[k] === m[k]));
    if (undo) {
      correction(m,undo);
      if (undo.kind === 'REVERSAL') check(same(m.after,before(undo)));
      this.#pending.delete(m.id);
    }
    if (m.original) {
      check(!this.#seen.has(m.original) && !this.#pending.has(m.original) &&
        !this.#drafts.some(d => d.id === m.original || d.sale === m.original));
      const source = this.#entries.get(m.original);
      if (source) {
        check(source.corrected);
        correction(source,m);
      }
      this.#pending.set(m.original,m);
    }
    this.#seen.add(m.id);
  }
  async read(api:CompanyTransport, base:string, signal:AbortSignal, index:number,
    decode:(row:unknown)=>FiscalEntry): Promise<StockPage> {
    const {sku,unit,revision} = this.item, position = this.#positions[index];
    const {cursor} = position;
    const body = {sku,revision,...(cursor && {cursor}),...this.place};
    check(new TextEncoder().encode(JSON.stringify(body)).length <= 8192);
    const r = record(await api.privatePost(base+'fiscal/stock/history',body,signal));
    check(Object.keys(r).length === 10 && r.sku === sku && r.unit === unit && r.revision === revision &&
      Array.isArray(r.movements) && r.movements.length === Math.min(position.revision,50));
    const closing = balance(r.closing_quantity_milli,r.closing_value_centavos);
    const opening = balance(r.opening_quantity_milli,r.opening_value_centavos);
    check(same(closing,position.closing));
    const movements = r.movements.map(v => movement(v,this.item,decode));
    let expected = closing, high = position.revision, newer = position.newer;
    for (const m of movements) {
      check(high > 0 && m.revision === high && same(m.after,expected) && (newer ? newer.unit === m.unit || starts(newer) : m.unit === unit));
      newer = m;
      expected = before(m);
      high--;
    }
    const more = high > 0, next = r.next_cursor;
    check(same(expected,opening) && r.more === more && typeof next === 'string' && next.length <= 2048 &&
      (more ? next.trim() !== '' && !this.#positions.some((p,i) => i !== index+1 && p.cursor === next)
        : next === '' && !opening.quantity && !opening.value));

    // An opaque cursor may rotate, but the normalized page for this high-water
    // mark must never change. Do not retain the full history to compare it.
    const bytes = new TextEncoder().encode(JSON.stringify(movements));
    const digest = String(new Uint8Array(await globalThis.crypto.subtle.digest('SHA-256',bytes)));
    if (position.digest) check(position.digest === digest);
    else {
      for (const m of movements) this.match(m);
      check(this.#pending.size <= high && (more || [...this.#entries.values()].every(e => e.sku !== sku || this.#seen.has(e.id))));
      position.digest = digest;
    }
    if (more) {
      const older = this.#positions[index+1];
      if (older) older.cursor = next;
      else this.#positions.push({cursor:next,revision:high,closing:opening,newer});
    }
    return {index,opening,closing,movements,more,trace:this};
  }
}
