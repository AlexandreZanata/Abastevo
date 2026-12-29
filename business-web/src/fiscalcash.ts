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
export const batchLimit = 20;
export interface StatementLine {
  line: number; reference: string; direction: keyof typeof DIRECTIONS; amount_centavos: number;
}

// Only the normalized three-column profile is supported. Do not infer
// delimiters, discard unknown columns, coerce cells or skip malformed rows.
export function statementLines(bytes: Uint8Array) {
  requireInput(bytes.byteLength <= statementLimit);
  const rows = new TextDecoder('utf-8', {fatal:true}).decode(bytes).split(/\r?\n/);
  if (rows.at(-1) === '') rows.pop();
  requireInput(rows[0] === 'referencia;sentido;valor_centavos' && rows.length >= 2 && rows.length <= 501);
  const used = new Set<string>();
  const lines: StatementLine[] = [];
  for (let i = 1; i < rows.length; i++) {
    const cells = rows[i].split(';');
    const [reference, sign, amount] = cells;
    requireInput(cells.length === 3 && referencePattern.test(reference) && !used.has(reference) &&
      (sign === 'ENTRADA' || sign === 'SAIDA') && /^[1-9][0-9]{0,12}$/.test(amount) && Number(amount) <= 1_000_000_000_000);
    used.add(reference);
    lines.push({line:i + 1, reference, direction:sign === 'ENTRADA' ? 'IN' : 'OUT', amount_centavos:Number(amount)});
  }
  return lines;
}

export function statementCandidates(bytes: Uint8Array, event: CashEvent) {
  requireInput(!event.original && !event.matched && !event.reversed);
  return statementLines(bytes).filter(row => row.direction === event.direction && row.amount_centavos === event.amount)
    .map(({line,reference}) => ({line,reference}));
}

export function selectedLines(rows: StatementLine[]) {
  requireInput(rows.length > 0 && rows.length <= batchLimit &&
    new Set(rows.map(r => r.reference)).size === rows.length && new Set(rows.map(r => r.line)).size === rows.length);
  return rows.map(({line,reference,direction,amount_centavos}) => {
    requireInput(Number.isInteger(line) && line >= 2 && line <= 501 && typeof reference === 'string' &&
      referencePattern.test(reference) && known(DIRECTIONS,direction) && Number.isSafeInteger(amount_centavos) &&
      amount_centavos > 0 && amount_centavos <= 1_000_000_000_000);
    return {reference,direction,amount_centavos};
  });
}

// Keep the references out of renderable state. A second, independent selection
// may only narrow the reviewed snapshot, never replace its order or revisions.
export function parseComparison(raw: unknown, rows: StatementLine[]) {
  const lines = selectedLines(rows);
  const result = record(raw), answers = result.items;
  check(Object.keys(result).length === 1 && Array.isArray(answers) && answers.length === rows.length);
  const events = new Set<string>(), entries = new Map<string,{item:Position; count:number}>();
  const items = rows.map(({line,direction,amount_centavos:amount},index) => {
    const r = record(answers[index]);
    if (r.status === 'UNRESOLVED') {
      check(Object.keys(r).length === 1);
      return Object.freeze({line,direction,amount,status:'UNRESOLVED' as const});
    }
    check(r.status === 'READY' && Object.keys(r).length === 3 &&
      Object.keys(record(r.item)).length === 12 && Object.keys(record(r.event)).length === 9);
    const item = Object.freeze(position(r.item)), event = Object.freeze(cashEvent(r.event,item));
    check(!event.original && !event.matched && !event.reversed && event.direction === direction && event.amount === amount &&
      !events.has(event.id) && !entries.has(event.id) && !events.has(item.id));
    const entry = entries.get(item.id) ?? {item,count:0};
    entry.count++;
    check(entry.count <= item.unmatched && Object.entries(item).every(([key,v]) => v === entry.item[key as keyof Position]));
    entries.set(item.id,entry);
    events.add(event.id);
    return Object.freeze({line,direction,amount,status:'READY' as const,item,event});
  });
  function choose(selection: number[]) {
    const selected = new Set(selection);
    requireInput(selected.size > 0 && selected.size === selection.length);
    const matches = items.flatMap((row,i) => {
      if (!selected.has(row.line)) return [];
      requireInput(row.status === 'READY');
      return [{row,command:{...lines[i],entry_id:row.item.id,original_id:row.event.id,revision:row.item.revision}}];
    });
    requireInput(matches.length === selected.size);
    return {proof:matches.map(m => m.row),lines:matches.map(m => m.command)};
  }
  return Object.freeze({items:Object.freeze(items),choose});
}
export type Comparison = ReturnType<typeof parseComparison>;
export type Proof = ReturnType<Comparison['choose']>['proof'];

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
