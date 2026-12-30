import { type CompanyTransport } from './api.js';
import { cents } from './expensereviews.js';
import { CATEGORY } from './budgets.js';
import { DatedPanel } from './companyday.js';
import { isDataMode, isUuid, record } from './model.js';
import { check, day, instant, known, positive, validReason } from './reviewqueue.js';

const ROOT = 'reimbursements/', RECORD = 'fin.payment.record', OWN = 'exp.expense.read';
export const SITUATION = { OPEN: 'A pagar', PARTIALLY_SETTLED: 'Pago em parte', SETTLED: 'Pago', OVERPAID: 'Pago e despesa anulada' };
export const MEANS = { PIX: 'Pix', TRANSFER: 'Transferência', CASH: 'Dinheiro', PAYROLL: 'Folha de pagamento', OTHER: 'Outro meio' };
const amount = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,12})$/.test(v);

// The server derives the state from two exact amounts. Never present one that
// does not follow from them.
function situation(due: bigint, paid: bigint): keyof typeof SITUATION {
  return paid > due ? 'OVERPAID' : paid === due ? 'SETTLED' : paid === 0n ? 'OPEN' : 'PARTIALLY_SETTLED';
}
function row(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.expense_id) && isUuid(v.employee_id) && isUuid(v.asset_id) && (v.source === 'DIRECT' || v.source === 'FUELING') &&
    known(CATEGORY, v.category) && day(v.reporting_day) && typeof v.employee_name === 'string' && v.employee_name.length <= 200 &&
    positive(v.revision) && amount(v.due_centavos) && amount(v.paid_centavos) && amount(v.remaining_centavos));
  const due = BigInt(v.due_centavos), paid = BigInt(v.paid_centavos), left = due > paid ? due - paid : 0n;
  check(v.remaining_centavos === String(left) && v.state === situation(due, paid));
  return { id: v.expense_id, employeeId: v.employee_id, employee: v.employee_name || 'Funcionário ' + v.employee_id.slice(-8), category: v.category, day: v.reporting_day,
    revision: v.revision, due: v.due_centavos, paid: v.paid_centavos, left: v.remaining_centavos, state: situation(due, paid) };
}
export function parseReimbursement(raw: unknown, id: string) {
  const v = record(raw), item = row(v);
  check(item.id === id && Array.isArray(v.entries) && v.entries.length === item.revision - 1);
  let balance = 0n;
  const entries = v.entries.map(raw => {
    const e = record(raw);
    check(isUuid(e.entry_id) && (e.kind === 'PAYMENT' || e.kind === 'REVERSAL') && amount(e.amount_centavos) && e.amount_centavos !== '0' &&
      day(e.paid_on) && known(MEANS, e.method) && instant(e.recorded_at) && validReason(e.note, e.kind === 'REVERSAL') &&
      (e.kind === 'REVERSAL' ? isUuid(e.reversed_entry_id) : e.reversed_entry_id === undefined) &&
      (e.advance_id === undefined || isUuid(e.advance_id)));
    balance += e.kind === 'PAYMENT' ? BigInt(e.amount_centavos) : -BigInt(e.amount_centavos);
    return { id: e.entry_id, payment: e.kind === 'PAYMENT', amount: e.amount_centavos, day: e.paid_on, means: e.advance_id === undefined ? MEANS[e.method] : 'Adiantamento', note: e.note,
      at: e.recorded_at, reverses: typeof e.reversed_entry_id === 'string' ? e.reversed_entry_id : '' };
  });
  check(String(balance) === item.paid);
  return { ...item, entries: entries.map(e => ({ ...e, open: e.payment && !entries.some(other => other.reverses === e.id) })) };
}
export interface PaymentInput { amount: string; day: string; method: string; note: string }
interface State {
  mine: boolean; history: boolean; items: ReturnType<typeof row>[]; cursor: string; records: number; total: string;
  detail: ReturnType<typeof parseReimbursement> | null; written: string;
}
const initial = (): State => ({ mine: false, history: false, items: [], cursor: '', records: 0, total: '', detail: null, written: '' });

export class Reimbursements extends DatedPanel<State> {
  constructor(api: CompanyTransport, render: (state: Reimbursements['state']) => void, lost: (message: string) => void, now?: () => Date) {
    super(api, render, lost, [RECORD, OWN], initial, now);
  }
  get canRecord() { return this.has(RECORD); }
  get canReadOwn() { return this.has(OWN); }
  async #page(base: string, signal: AbortSignal, mine: boolean, history: boolean, cursor = '') {
    const raw = await this.api.privatePost(base + ROOT + (mine ? 'mine/list' : 'list'), { limit: 20, ...(cursor && { cursor }), ...(history && { history }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.open_records === 'number' &&
      Number.isSafeInteger(raw.open_records) && raw.open_records >= 0 && typeof raw.open_centavos === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(raw.open_centavos) &&
      typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const items = [...(cursor ? this.state.items : []), ...raw.items.map(row)];
    check(new Set(items.map(item => item.id)).size === items.length && (history || items.every(item => item.state !== 'SETTLED')));
    return { mine, history, items, cursor: raw.next_cursor, records: raw.open_records, total: raw.open_centavos };
  }
  async #detail(base: string, signal: AbortSignal, id: string) {
    return parseReimbursement(await this.api.privatePost(base + ROOT + id + '/read', {}, signal), id);
  }
  async list(mine: boolean, history: boolean, append = false) {
    const { cursor } = this.state;
    if (this.locked || (mine ? !this.canReadOwn : !this.canRecord) || append && (!cursor || mine !== this.state.mine || history !== this.state.history)) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, signal, mine, history, append ? cursor : '');
      return { ...page, detail: null, message: page.items.length ? 'Reembolsos consultados.' : history ? 'Ainda não há reembolsos.' : 'Nenhum reembolso em aberto.' };
    });
  }
  async open(id: string) {
    if (this.locked || !this.canRecord || this.state.mine || !this.state.items.some(item => item.id === id)) return;
    await this.run(async (base, signal) => ({ detail: await this.#detail(base, signal, id), message: 'Pagamentos consultados.' }));
  }
  async pay(v: PaymentInput, operation: string) {
    const { detail } = this.state, value = cents(v.amount);
    if (this.locked || !this.active || !this.canRecord || !detail || !isUuid(operation)) return;
    if (value === null || value === '0' || BigInt(value) > BigInt(detail.left) || !day(v.day) || v.day < detail.day || v.day > this.today || !known(MEANS, v.method) || !validReason(v.note, false)) {
      this.message('Confira o valor, que não pode superar o que falta pagar, a data do pagamento e o meio.'); return;
    }
    await this.#write('pay', { amount_centavos: value, paid_on: v.day, method: v.method, ...(v.note && { note: v.note }) }, operation, 'Pagamento registrado.');
  }
  async reverse(entry: string, reason: string, operation: string) {
    const { detail } = this.state;
    if (this.locked || !this.active || !this.canRecord || !detail?.entries.some(e => e.id === entry && e.open) || !isUuid(operation)) return;
    if (!validReason(reason)) { this.message('Informe o motivo do estorno em uma linha de até 280 caracteres.'); return; }
    await this.#write('reverse', { entry_id: entry, reason }, operation, 'Estorno registrado.');
  }
  async #write(command: 'pay' | 'reverse', body: Record<string, string>, operation: string, message: string) {
    const { detail, history } = this.state;
    if (!detail) return;
    const { id, revision } = detail;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + id + '/' + command, { schema_version: 1, operation_id: operation, revision, ...body }, signal);
      check(ack.entry_id === operation && ack.revision === revision + 1 && typeof ack.replayed === 'boolean');
      received(); check(!signal.aborted);
      const current = await this.#detail(base, signal, id);
      return { ...await this.#page(base, signal, false, history), detail: current, written: operation, message };
    }, true);
  }
}
