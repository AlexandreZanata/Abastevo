import { ApiError } from './api.js';
import { integer, monthPattern, signedCents, tally, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, day, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export const METHODS = { PIX: 'Pix', CASH: 'Dinheiro', CARD: 'Cartão', TRANSFER: 'Transferência', OTHER: 'Outro' };
export const DIRECTIONS = { IN: 'Entrada', OUT: 'Saída' };
export const POSITIONS = { OPEN: 'Em aberto', PARTIAL: 'Parcial', SETTLED: 'Quitado', OVERPAID: 'Valor a devolver', CANCELLED: 'Cancelado' };
export const EVENTS = { SETTLE: 'Baixa', REFUND: 'Devolução', REVERSE: 'Estorno', MATCH: 'Conferência manual' };
export const origins = { SALE: 'IN', SERVICE: 'IN', PURCHASE: 'OUT', EXPENSE: 'OUT' } as const;
const opposite = (direction: string) => direction === 'IN' ? 'OUT' : 'IN';

function moment(value: unknown): string {
  check(typeof value === 'string' && day(value.slice(0,10)) &&
    /^.{10}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(value) &&
    Number.isFinite(Date.parse(value)));
  return value;
}

export function position(raw: unknown) {
  const r = record(raw);
  check(isUuid(r.entry_id) && known(origins, r.kind) && known(POSITIONS, r.state) && known(DIRECTIONS, r.direction));
  check(r.kind === 'SALE' || r.kind === 'PURCHASE' ? validCode(r.sku) : r.sku === '');
  const face = integer(r.face_centavos), due = integer(r.due_centavos), paid = integer(r.paid_centavos);
  const balance = integer(r.balance_centavos), revision = tally(r.revision), unmatched = tally(r.unmatched);
  const normal = origins[r.kind];
  const state = !due ? paid ? 'OVERPAID' : 'CANCELLED' : !paid ? 'OPEN' : paid === due ? 'SETTLED' : 'PARTIAL';
  check(face > 0 && (due === 0 || due === face) && paid >= 0 && paid <= face && revision > 0 &&
    balance === Math.abs(due - paid) && r.state === state && unmatched < revision &&
    r.direction === (paid > due ? opposite(normal) : normal));
  return { id:r.entry_id, kind:r.kind, sku:r.sku as string, at:moment(r.recorded_at), state:r.state, direction:r.direction,
    face, due, paid, balance, revision, unmatched };
}
export type Position = ReturnType<typeof position>;

export function page(r: Record<string, unknown>, size: number, cursors: readonly string[]) {
  const next = r.next_cursor;
  check(typeof next === 'string' && next.length <= 2048 && !!next === r.more &&
    (!next || size > 0 && !cursors.includes(next)));
  return {next, cursors};
}

export function parseCash(raw: unknown, month: string, cursors: readonly string[] = []) {
  const r = record(raw);
  check(monthPattern.test(month) && r.month === month && Array.isArray(r.items) && r.items.length <= 50);
  const receivable = signedCents(r.receivable_centavos), payable = signedCents(r.payable_centavos);
  const inflow = signedCents(r.inflow_centavos), outflow = signedCents(r.outflow_centavos), net = signedCents(r.net_centavos);
  const unmatched = tally(r.unmatched);
  const items = r.items.map(position);
  check(receivable >= 0n && payable >= 0n && inflow >= 0n && outflow >= 0n && net === inflow - outflow &&
    new Set(items.map(i => i.id)).size === items.length);
  return {month, items, receivable, payable, inflow, outflow, net, unmatched, ...page(r, items.length, cursors)};
}

function cashEvent(raw: unknown, item: Position) {
  const r = record(raw);
  check(isUuid(r.operation_id) && r.operation_id !== item.id && known(EVENTS, r.kind) && known(DIRECTIONS, r.direction) &&
    known(METHODS, r.method) && typeof r.matched === 'boolean' && typeof r.reversed === 'boolean' &&
    typeof r.original_id === 'string' && !('reference' in r || 'reference_digest' in r));
  const amount = integer(r.amount_centavos);
  check(amount > 0 && amount <= item.face);
  if (r.kind === 'SETTLE' || r.kind === 'REFUND') {
    const original = origins[item.kind];
    check(r.original_id === '' && !(r.reversed && r.matched) &&
      r.direction === (r.kind === 'SETTLE' ? original : opposite(original)));
  } else {
    check(!r.reversed && !r.matched && isUuid(r.original_id) && r.original_id !== r.operation_id && r.original_id !== item.id);
  }
  return {id:r.operation_id, kind:r.kind, original:r.original_id, at:moment(r.recorded_at), amount, direction:r.direction,
    method:r.method, matched:r.matched, reversed:r.reversed};
}

export function parseHistory(raw: unknown, id: string, cursors: readonly string[] = []) {
  const r = record(raw), item = position(r.item);
  check(item.id === id && Array.isArray(r.events) && r.events.length <= 50);
  const events = r.events.map(e => cashEvent(e, item));
  const entries = new Map(events.map(e => [e.id, e]));
  check(entries.size === events.length);
  const links = new Set<string>();
  for (const e of events) {
    if (!e.original) continue;
    const key = e.kind + e.original;
    check(!links.has(key));
    links.add(key);
    const source = entries.get(e.original);
    if (source) check(!source.original && source.method === e.method && source.amount === e.amount &&
      (e.kind === 'REVERSE' ? source.reversed && e.direction !== source.direction :
        (source.matched || source.reversed) && e.direction === source.direction));
  }
  return {item, events, ...page(r, events.length, cursors)};
}

export type CashPage = ReturnType<typeof parseCash>;
export type CashHistory = ReturnType<typeof parseHistory>;
export type CashEvent = CashHistory['events'][number];
export interface CashInput {
  kind: keyof typeof EVENTS; amount?: string; method?: string; reference?: string; direction?: string; original?: string;
}

export function canReverse(item: Position, event: CashEvent) {
  if (event.reversed || event.original) return false;
  return event.kind === 'SETTLE' ? item.paid >= event.amount : item.paid + event.amount <= item.face;
}

function requireInput(condition: unknown): asserts condition {
  if (!condition) throw new ApiError('invalid');
}
const referencePattern = /^[A-Z0-9][A-Z0-9_-]{5,63}$/;
export const statementLimit = 64 * 1024;

// Only the normalized three-column profile is supported. Do not infer
// delimiters, discard unknown columns, coerce cells or skip malformed rows.
export function statementCandidates(bytes: Uint8Array, event: CashEvent) {
  requireInput(bytes.byteLength <= statementLimit && !event.original && !event.matched && !event.reversed);
  const rows = new TextDecoder('utf-8', {fatal:true}).decode(bytes).split(/\r?\n/);
  if (rows.at(-1) === '') rows.pop();
  requireInput(rows[0] === 'referencia;sentido;valor_centavos' && rows.length >= 2 && rows.length <= 501);
  const used = new Set<string>();
  const candidates: {line:number; reference:string}[] = [];
  for (let i = 1; i < rows.length; i++) {
    const cells = rows[i].split(';');
    const [reference, sign, amount] = cells;
    requireInput(cells.length === 3 && referencePattern.test(reference) && !used.has(reference) &&
      (sign === 'ENTRADA' || sign === 'SAIDA') && /^[1-9][0-9]{0,12}$/.test(amount) && Number(amount) <= 1_000_000_000_000);
    used.add(reference);
    if ((sign === 'ENTRADA' ? 'IN' : 'OUT') === event.direction && Number(amount) === event.amount) {
      candidates.push({line:i + 1, reference});
    }
  }
  return candidates;
}

export function cashCommand(input: CashInput, history: CashHistory) {
  const {kind, original, method, direction, reference} = input;
  const {item,events} = history;
  const source = events.find(e => e.id === original);
  const common = {entry_id:item.id, revision:item.revision};
  if (kind === 'REVERSE') {
    requireInput(source && canReverse(item, source));
    return {...common, kind, original_id:source.id};
  }
  requireInput(typeof reference === 'string' && referencePattern.test(reference));
  const amount = scaledStock(input.amount ?? '', 2);
  requireInput(amount > 0);
  if (kind === 'MATCH') {
    requireInput(source && !source.original && !source.matched && !source.reversed &&
      amount === source.amount && direction === source.direction);
    return {...common, kind, original_id:source.id, amount_centavos:amount, direction, reference};
  }
  requireInput(kind === (item.state === 'OVERPAID' ? 'REFUND' : 'SETTLE') && amount <= item.balance &&
    known(METHODS, method));
  return {...common, kind, amount_centavos:amount, method, reference};
}
