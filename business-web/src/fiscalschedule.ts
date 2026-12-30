import { ApiError } from './api.js';
import { DIRECTIONS, origins, page, position, type Position } from './fiscalcash.js';
import { integer, keyCount, monthPattern, signedCents, tally, validCode } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, day, known } from './reviewqueue.js';
import { scaledStock } from './stock.js';

export const DUE_STATES = {
  OVERDUE:'Em atraso', TODAY:'Vence hoje', UPCOMING:'A vencer', UNDATED:'Sem vencimento', PAID:'Quitada', CANCELLED:'Cancelada',
};
export const MAX_LINES = 60;
export interface Proposal { date: string; amount: string }

const date = (v: unknown): v is string => day(v) && monthPattern.test(v.slice(0,7));
const status = (due: string, today: string) => due < today ? 'OVERDUE' : due === today ? 'TODAY' : 'UPCOMING';
export const validPeriod = (v: string) => v === 'OVERDUE' || v === 'UNDATED' || monthPattern.test(v);
function requireInput(v: unknown): asserts v { if (!v) throw new ApiError('invalid'); }
function current(v: unknown): asserts v { if (!v) throw new ApiError('conflict','CONFLICT'); }

export function amountText(value: number) {
  return String(Math.floor(value / 100)) + ',' + String(value % 100).padStart(2,'0');
}

// Derive each date directly from the first calendar month. An earlier
// February clamp must never shift the March anchor or use device time.
export function monthlySchedule(face: number, first: string, quantity: string): Proposal[] {
  const size = Number(quantity);
  requireInput(Number.isSafeInteger(face) && face > 0 && face <= 1_000_000_000_000 && date(first) &&
    typeof quantity === 'string' && /^[1-9][0-9]?$/.test(quantity) && size <= MAX_LINES && size <= face);
  const [year, month, anchor] = first.split('-').map(Number);
  return Array.from({length:size}, (_,index) => {
    const end = new Date(Date.UTC(year, month + index, 0));
    requireInput(end.getUTCFullYear() <= 2099);
    end.setUTCDate(Math.min(anchor, end.getUTCDate()));
    return {date:end.toISOString().slice(0,10), amount:amountText(Math.floor(face / size) + (index < face % size ? 1 : 0))};
  });
}

export function parseTerms(raw: unknown, item: Position) {
  const r = record(raw), pos = position(r.item), today = r.today;
  check(Object.keys(r).length === 4 && keyCount(r.item,12,'occurred_on','returned') &&
    date(today) && Array.isArray(r.installments) && r.installments.length <= MAX_LINES);
  current((Object.keys(pos) as (keyof Position)[]).every(k => pos[k] === item[k]));
  const revision = tally(r.schedule_revision);
  let last = '', sum = 0;
  const lines = r.installments.map((rawLine, index) => {
    const l = record(rawLine);
    check(Object.keys(l).length === 6 && l.number === index+1 && date(l.due_date) && last < l.due_date);
    const amount = integer(l.amount_centavos);
    check(amount > 0);
    const paid = item.due ? Math.min(amount, Math.max(0, item.paid - sum)) : 0;
    const balance = item.due ? amount - paid : 0;
    const state: keyof typeof DUE_STATES = !item.due ? 'CANCELLED' : balance ? status(l.due_date, today) : 'PAID';
    check(l.paid_centavos === paid && l.balance_centavos === balance && l.state === state);
    last = l.due_date;
    sum += amount;
    return {number:index+1,date:last,amount,paid,balance,state};
  });
  check(!lines.length || revision > 0 && (item.due ? sum === item.due : item.kind === 'PURCHASE' || sum === item.face));
  return {item, today, revision, lines};
}
export type Terms = ReturnType<typeof parseTerms>;
export const plannable = (item: Position) => item.state === 'OPEN' || item.state === 'PARTIAL';

// A distinct null intent is required for removal. An incomplete editor,
// a missing row or an empty proposal must not accidentally clear a plan.
export function scheduleCommand(proposal: readonly Proposal[] | null, terms: Terms) {
  const {item, lines, revision} = terms;
  requireInput(plannable(item) && (proposal === null ? lines.length > 0 :
    Array.isArray(proposal) && proposal.length > 0 && proposal.length <= MAX_LINES));
  let sum = 0, previous = '', changed = lines.length !== proposal?.length;
  const installments = (proposal ?? []).map((row,index) => {
    requireInput(date(row.date) && row.date > previous && typeof row.amount === 'string');
    const amount = scaledStock(row.amount,2);
    requireInput(amount > 0);
    if (lines[index]?.date !== row.date || lines[index]?.amount !== amount) changed = true;
    sum += amount;
    previous = row.date;
    return {due_date:row.date,amount_centavos:amount};
  });
  requireInput(proposal === null || changed && sum === item.due);
  return {entry_id:item.id,revision:item.revision,schedule_revision:revision,installments};
}

function agendaLine(raw: unknown, period: string, today: string) {
  const r = record(raw);
  check(Object.keys(r).length === 8 && isUuid(r.entry_id) && known(origins,r.kind) && known(DIRECTIONS,r.direction));
  check(r.kind === 'SALE' || r.kind === 'PURCHASE' ? validCode(r.sku) : r.sku === '');
  const number = tally(r.number), balance = integer(r.balance_centavos);
  check(balance > 0 && typeof r.due_date === 'string');
  const state: keyof typeof DUE_STATES = period === 'UNDATED' ? 'UNDATED' : status(r.due_date,today);
  check(r.state === state && (period === 'UNDATED' ? number === 0 && r.due_date === '' :
    number > 0 && number <= MAX_LINES && r.direction === origins[r.kind] && date(r.due_date) &&
      (period === 'OVERDUE' ? state === 'OVERDUE' : r.due_date.slice(0,7) === period)));
  return {id:r.entry_id,kind:r.kind,sku:r.sku as string,direction:r.direction,number,date:r.due_date,balance,state};
}
type AgendaLine = ReturnType<typeof agendaLine>;
export interface Agenda {
  period: string; today: string; items: AgendaLine[]; next: string; cursors: readonly string[];
  receivable: bigint; payable: bigint; seenIn: bigint; seenOut: bigint;
}

export function parseAgenda(raw: unknown, period: string, previous?: Agenda): Agenda {
  const r = record(raw), today = r.today;
  check(Object.keys(r).length === 7 && validPeriod(period) && r.period === period && date(today) &&
    Array.isArray(r.items) && r.items.length <= 50);
  const receivable = signedCents(r.receivable_centavos), payable = signedCents(r.payable_centavos);
  check(receivable >= 0n && payable >= 0n);
  if (previous) check(previous.next && previous.period === period && previous.today === today &&
    previous.receivable === receivable && previous.payable === payable && r.items.length > 0);
  const cursors = previous ? [...previous.cursors,previous.next] : [];
  const paging = page(r,r.items.length,cursors);
  let seenIn = previous?.seenIn ?? 0n, seenOut = previous?.seenOut ?? 0n;
  let last = previous?.items.at(-1);
  const keys = new Set<string>();
  const items = r.items.map(value => {
    const line = agendaLine(value,period,today);
    const key = line.id + '/' + line.number;
    check(!keys.has(key) && (!last || last.date < line.date || last.date === line.date &&
      (last.id < line.id || last.id === line.id && last.number < line.number)));
    keys.add(key);
    if (line.direction === 'IN') seenIn += BigInt(line.balance);
    else seenOut += BigInt(line.balance);
    last = line;
    return line;
  });
  check(seenIn <= receivable && seenOut <= payable && !!paging.next === (seenIn < receivable || seenOut < payable));
  return {period,today,items,receivable,payable,seenIn,seenOut,...paging};
}

// A snapshot can be older than the current account. Never attribute a
// payment to an old installment or a refund to a superseded obligation.
export function verifyAgenda(agenda: Agenda, terms: Terms) {
  const {item,lines} = terms;
  for (const row of agenda.items) {
    if (row.id !== item.id) continue;
    current(agenda.today === terms.today && item.kind === row.kind && item.sku === row.sku && item.direction === row.direction);
    const line = lines[row.number-1];
    current(row.number ? line && line.date === row.date && line.balance === row.balance && line.state === row.state :
      (!lines.length || item.state === 'OVERPAID') && row.balance === item.balance);
  }
}
