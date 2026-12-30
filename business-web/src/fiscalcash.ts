import { componentFields, METHODS, readComponents, referencePattern } from './fiscalsettlement.js';
import { ofxLines } from './fiscalofx.js';
import { ApiError } from './api.js';
import { keyCount, occurredInput, occurrence, integer, monthPattern, signedCents, tally, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, day, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export { METHODS };
export const DIRECTIONS = { IN: 'Entrada', OUT: 'Saída' };
export const POSITIONS = { OPEN: 'Em aberto', PARTIAL: 'Parcial', SETTLED: 'Quitado', OVERPAID: 'Valor a devolver', CANCELLED: 'Cancelado' };
export const EVENTS = { SETTLE: 'Baixa', REFUND: 'Devolução', REVERSE: 'Estorno', MATCH: 'Conferência manual', WRITE_OFF:'Baixa sem movimento de caixa' };
export const origins = { SALE: 'IN', SERVICE: 'IN', PURCHASE: 'OUT', EXPENSE: 'OUT', OPENING_RECEIVABLE: 'IN', OPENING_PAYABLE: 'OUT' } as const;
const opposite = (direction: string) => direction === 'IN' ? 'OUT' : 'IN';

function moment(value: unknown): string {
  check(typeof value === 'string' && day(value.slice(0,10)) &&
    /^.{10}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(value) &&
    Number.isFinite(Date.parse(value)));
  return value;
}

// Only a purchase can be corrected after payments, above or below its face.
const limit = (kind: unknown, face: number) => kind === 'PURCHASE' ? 1_000_000_000_000 : face;

export function position(raw: unknown) {
  const r = record(raw);
  check(isUuid(r.entry_id) && known(origins, r.kind) && known(POSITIONS, r.state) && known(DIRECTIONS, r.direction));
  check(r.kind === 'SALE' || r.kind === 'PURCHASE' ? validCode(r.sku) : r.sku === '');
  const face = integer(r.face_centavos), due = integer(r.due_centavos), paid = integer(r.paid_centavos);
  const balance = integer(r.balance_centavos), revision = tally(r.revision), unmatched = tally(r.unmatched);
  const normal = origins[r.kind];
  const state = paid > due ? 'OVERPAID' : !due ? 'CANCELLED' : !paid ? 'OPEN' : paid === due ? 'SETTLED' : 'PARTIAL';
  check(r.returned === undefined || r.returned === true && r.kind === 'SALE' && due <= face && revision > 1);
  check(face > 0 && due >= 0 && (due === 0 || due === face || r.kind === 'PURCHASE' || r.returned === true) &&
    paid >= 0 && paid <= limit(r.kind,face) && revision > 0 &&
    balance === Math.abs(due - paid) && r.state === state && unmatched < revision &&
    r.direction === (paid > due ? opposite(normal) : normal));
  return { id:r.entry_id, kind:r.kind, sku:r.sku as string, at:moment(r.recorded_at), occurred:occurrence(r), state:r.state, direction:r.direction,
    face, due, paid, balance, revision, unmatched };
}
export type Position = ReturnType<typeof position>;

export function page(r: Record<string, unknown>, size: number, cursors: readonly string[]) {
  const next = r.next_cursor;
  check(typeof next === 'string' && next.length <= 2048 && !!next === r.more &&
    (!next || size > 0 && !cursors.includes(next)));
  return {next, cursors};
}

// Present only from the month of an active opening cash.
function cashBalance(raw: unknown, month: string) {
  const r = record(raw), start = r.opening_day, opening = integer(r.opening_centavos);
  check(Object.keys(r).length === 4 && isUuid(r.entry_id) && day(start) && start.slice(0,7) <= month && opening > 0);
  return {id:r.entry_id, day:start, opening, closing:signedCents(r.closing_centavos)};
}

// One row per establishment with an opening, only in the sum of the company.
function cashBalances(raw: unknown, month: string) {
  const r = record(raw);
  check(Object.keys(r).length === 2 && Array.isArray(r.items) && r.items.length > 0);
  const items = r.items.map(value => {
    const {establishment_id:site, ...rest} = record(value);
    check(isUuid(site));
    return {site, ...cashBalance(rest,month)};
  });
  const closing = signedCents(r.closing_centavos);
  check(new Set(items.map(i => i.site)).size === items.length && closing === items.reduce((sum,i) => sum + i.closing, 0n));
  return {items, closing};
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
  const balance = Object.hasOwn(r,'balance') ? cashBalance(r.balance,month) : null;
  const balances = Object.hasOwn(r,'balances') ? cashBalances(r.balances,month) : null;
  check(!balance || !balances);
  const financial = Object.hasOwn(r,'financial_income_centavos') || Object.hasOwn(r,'financial_expense_centavos')
    ? {income:signedCents(r.financial_income_centavos),expense:signedCents(r.financial_expense_centavos)} : null;
  return {month, items, balance, balances, financial, receivable, payable, inflow, outflow, net, unmatched, ...page(r, items.length, cursors)};
}

function cashEvent(raw: unknown, item: Pick<Position,'id'|'kind'|'face'>) {
  const r = record(raw);
  check(isUuid(r.operation_id) && r.operation_id !== item.id && known(EVENTS, r.kind) && known(DIRECTIONS, r.direction) &&
    known(METHODS, r.method) && typeof r.matched === 'boolean' && typeof r.reversed === 'boolean' &&
    typeof r.original_id === 'string' && !('reference' in r || 'reference_digest' in r));
  const amount = integer(r.amount_centavos);
  const components = readComponents(r,origins[item.kind],amount,limit(item.kind,item.face));
  // Present only when this payment is a part of a larger bank transaction.
  const divided = Object.hasOwn(r,'transaction_centavos'), whole = divided ? integer(r.transaction_centavos) : amount;
  check(!divided || whole > amount && !r.original_id);
  if (r.kind === 'SETTLE' || r.kind === 'REFUND' || r.kind === 'WRITE_OFF') {
    const original = origins[item.kind];
    check(r.original_id === '' && !(r.reversed && r.matched) &&
      r.direction === (r.kind === 'REFUND' ? opposite(original) : original));
  } else {
    check(!r.reversed && !r.matched && isUuid(r.original_id) && r.original_id !== r.operation_id && r.original_id !== item.id);
  }
  return {id:r.operation_id, kind:r.kind, original:r.original_id, at:moment(r.recorded_at), occurred:occurrence(r), amount, whole, direction:r.direction,
    method:r.method, matched:r.matched, reversed:r.reversed, components};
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
      (e.kind === 'REVERSE' ? source.reversed && e.direction !== source.direction && JSON.stringify(e.components) === JSON.stringify(source.components) :
        source.kind !== 'WRITE_OFF' && (source.matched || source.reversed) && e.direction === source.direction));
  }
  return {item, events, ...page(r, events.length, cursors)};
}

export type CashPage = ReturnType<typeof parseCash>;
export type CashHistory = ReturnType<typeof parseHistory>;
export type CashEvent = CashHistory['events'][number];
export interface CashInput {
  kind: Exclude<keyof typeof EVENTS,'WRITE_OFF'>; amount?: string; method?: string; reference?: string; direction?: string; original?: string; whole?: string; occurred?: string;
}

export function canReverse(item: Position, event: CashEvent, events:CashEvent[] = []) {
  if (event.reversed || event.original || events.some(e => e.kind === 'WRITE_OFF' && !e.reversed && e.id !== event.id)) return false;
  return event.kind === 'REFUND' ? item.paid + event.amount <= limit(item.kind,item.face) : item.paid >= (event.components?.principal ?? event.amount);
}

function requireInput(condition: unknown): asserts condition {
  if (!condition) throw new ApiError('invalid');
}
export const statementLimit = 64 * 1024;
export const batchLimit = 20;
export interface StatementLine {
  line: number; reference: string; direction: keyof typeof DIRECTIONS; amount_centavos: number;
}

// Keep CSV strict. An XML document must match the entire synthetic OFX profile.
export function statementLines(bytes: Uint8Array) {
  requireInput(bytes.byteLength <= statementLimit);
  const text = new TextDecoder('utf-8', {fatal:true}).decode(bytes);
  if (text.startsWith('<')) return ofxLines(text,referencePattern);
  const rows = text.split(/\r?\n/);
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
  requireInput(!event.original && !event.matched && !event.reversed && event.kind !== 'WRITE_OFF');
  return statementLines(bytes).filter(row => row.direction === event.direction && row.amount_centavos === event.whole)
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
      keyCount(r.item,12,'occurred_on','returned') && keyCount(r.event,9,'occurred_on',...componentFields));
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
    requireInput(source && canReverse(item, source,events));
    return {...common, kind, original_id:source.id};
  }
  requireInput(typeof reference === 'string' && referencePattern.test(reference));
  const amount = scaledStock(input.amount ?? '', 2);
  requireInput(amount > 0);
  if (kind === 'MATCH') {
    requireInput(source && source.kind !== 'WRITE_OFF' && !source.original && !source.matched && !source.reversed &&
      amount === source.whole && direction === source.direction);
    return {...common, kind, original_id:source.id, amount_centavos:amount, direction, reference};
  }
  requireInput(kind === (item.state === 'OVERPAID' ? 'REFUND' : 'SETTLE') && amount <= item.balance &&
    known(METHODS, method));
  const whole = input.whole?.trim() ? scaledStock(input.whole, 2) : amount;
  requireInput(whole >= amount);
  return {...common, kind, amount_centavos:amount, method, reference, ...(whole > amount && {transaction_centavos:whole}), ...occurredInput(input.occurred)};
}

// B-BR-FIS-043. The payment month and the month of the originating
// account are independent. Never infer either from the device clock.
export interface MovementInput { month:string; status?:string; method?:string; direction?:string }
export function movementFilters(input: MovementInput) {
  const {month,status='',method='',direction=''} = input;
  requireInput(Object.keys(input).every(k => ['month','status','method','direction'].includes(k)) &&
    typeof month === 'string' && monthPattern.test(month) && (status === '' || status === 'PENDING') &&
    (method === '' || known(METHODS,method)) && (direction === '' || known(DIRECTIONS,direction)));
  return Object.freeze({month,...(status ? {status} : {}),...(method ? {method} : {}),...(direction ? {direction} : {})});
}
export type MovementFilters = ReturnType<typeof movementFilters>;
export const MOVEMENT_STATES = {
  PENDING:'A conferir', MATCHED:'Conferido manualmente', REVERSED:'Estornado', REVERSAL:'Estorno registrado',
};

function movementLine(raw: unknown, filters: MovementFilters) {
  const r = record(raw);
  check(Object.keys(r).length === 6 && isUuid(r.entry_id) && known(origins,r.entry_kind) &&
    day(r.origin_day) && day(r.reporting_day) && r.reporting_day.slice(0,7) === filters.month &&
    keyCount(r.event,9,'transaction_centavos','occurred_on',...componentFields));
  check(r.entry_kind === 'SALE' || r.entry_kind === 'PURCHASE' ? validCode(r.sku) : r.sku === '');
  const event = cashEvent(r.event,{id:r.entry_id,kind:r.entry_kind,face:1_000_000_000_000});
  const status: keyof typeof MOVEMENT_STATES = event.kind === 'REVERSE' ? 'REVERSAL' :
    event.reversed ? 'REVERSED' : event.matched ? 'MATCHED' : 'PENDING';
  check(event.kind !== 'MATCH' && event.kind !== 'WRITE_OFF' && !event.components?.reason && (event.occurred ?? r.reporting_day) === r.reporting_day && (!filters.method || filters.method === event.method) &&
    (!filters.direction || filters.direction === event.direction) && (!filters.status || status === filters.status));
  return {id:r.entry_id,kind:r.entry_kind,sku:r.sku as string,origin:r.origin_day,day:r.reporting_day,event,status};
}

type Movement = ReturnType<typeof movementLine>;
type Boundary = {cursor:string; inflow:bigint; outflow:bigint; pending:number; last:string};
export interface MovementPage {
  filters:MovementFilters; items:Movement[]; inflow:bigint; outflow:bigint; net:bigint; unmatched:number;
  trail:readonly Boundary[]; end:Boundary;
}

// Preserve sub-millisecond order even across offsets. Comparing only the
// device's Date value would incorrectly break ties using the operation ID.
function orderKey(line: Movement) {
  const {at,id} = line.event;
  const fraction = at.match(/\.(\d+)/)?.[1] ?? '';
  check(fraction.length <= 9);
  return line.day + new Date(at).toISOString().slice(0,19) + fraction.padEnd(9,'0') + id;
}

export function sameFilters(a:MovementFilters,b:MovementFilters) {
  return a.month === b.month && a.status === b.status && a.method === b.method && a.direction === b.direction;
}

// Keep one cursor and the running boundary per page, not previous rows.
// Returning to the first page always obtains a new snapshot.
export function parseMovements(raw:unknown, filters:MovementFilters, trail:readonly Boundary[] = [], previous?:MovementPage): MovementPage {
  const r = record(raw);
  check(Object.keys(r).length === 8 && r.month === filters.month && monthPattern.test(filters.month) &&
    Array.isArray(r.items) && r.items.length <= 50);
  const inflow = signedCents(r.inflow_centavos), outflow = signedCents(r.outflow_centavos), net = signedCents(r.net_centavos);
  const unmatched = tally(r.unmatched);
  check(inflow >= 0n && outflow >= 0n && net === inflow - outflow &&
    !(filters.direction === 'IN' && outflow || filters.direction === 'OUT' && inflow));
  if (trail.length) check(previous && sameFilters(filters,previous.filters) && r.items.length &&
    previous.inflow === inflow && previous.outflow === outflow && previous.unmatched === unmatched);
  const {next} = page(r,r.items.length,trail.map(b=>b.cursor));
  check(!next || !!next.trim());
  const before = trail.at(-1) ?? {inflow:0n,outflow:0n,pending:0,last:''};
  const end = {...before,cursor:next};
  const items = r.items.map(value => movementLine(value,filters));
  const events = new Map(items.map(i => [i.event.id,i]));
  const entries = new Map(items.map(i => [i.id,i]));
  const reversed = new Set<string>();
  check(events.size === items.length);
  for (const line of items) {
    const key = orderKey(line), e = line.event, entry = entries.get(line.id)!;
    check((!end.last || key < end.last) && !events.has(line.id) &&
      entry.kind === line.kind && entry.sku === line.sku && entry.origin === line.origin);
    end.last = key;
    if (e.original) {
      check(!entries.has(e.original) && !reversed.has(e.original));
      reversed.add(e.original);
      const original = events.get(e.original);
      if (original) check(original.id === line.id && original.event.reversed && original.event.amount === e.amount &&
        original.event.method === e.method && original.event.direction !== e.direction && JSON.stringify(original.event.components) === JSON.stringify(e.components));
    }
    if (e.direction === 'IN') end.inflow += BigInt(e.amount);
    else end.outflow += BigInt(e.amount);
    if (line.status === 'PENDING') end.pending++;
  }
  check(end.inflow <= inflow && end.outflow <= outflow && end.pending <= unmatched &&
    !!next === (end.inflow < inflow || end.outflow < outflow) &&
    (next ? !filters.status || end.pending < unmatched : end.pending === unmatched));
  return {filters,items,inflow,outflow,net,unmatched,trail,end};
}
