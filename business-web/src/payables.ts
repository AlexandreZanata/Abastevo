import { type CompanyTransport } from './api.js';
import { CATEGORY } from './budgets.js';
import { DatedPanel } from './companyday.js';
import { cents } from './expensereviews.js';
import { PAYMENT } from './fuelreviews.js';
import { isDataMode, isUuid, record } from './model.js';
import { check, day, instant, known, positive, validReason } from './reviewqueue.js';
import { supplierNames } from './suppliers.js';

const ROOT = 'payables/', RECORD = 'fin.payment.record', MOST = 100;
export const SITUATION = { OPEN: 'Em aberto', PARTIALLY_SETTLED: 'Paga em parte', SETTLED: 'Paga', OVERPAID: 'Paga acima do devido', CANCELLED: 'Cancelada', NOTHING: 'Nada a pagar' };
// A supplier is paid by bank slip or card and never through the payroll.
export const PAID_BY = { PIX: 'Pix', TRANSFER: 'Transferência', BANK_SLIP: 'Boleto', CARD: 'Cartão', CASH: 'Dinheiro', OTHER: 'Outro meio' };
export const SHOWN = { ALL: 'Todas as despesas sem conta', ACCOUNT: 'Lançadas na conta do fornecedor', SUPPLIER: 'Ligadas ao fornecedor escolhido' };
export type Shown = keyof typeof SHOWN;
const amount = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(v);
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const line = (v: unknown, limit: number): v is string => typeof v === 'string' && !/[\p{Cc}\p{Cs}]/u.test(v) && [...v].length <= limit;
export const sum = (values: string[]): string => String(values.reduce((all, v) => all + BigInt(v), 0n));

function situation(owed: bigint, paid: bigint): 'OPEN' | 'PARTIALLY_SETTLED' | 'SETTLED' | 'OVERPAID' {
  return paid > owed ? 'OVERPAID' : paid === owed ? 'SETTLED' : paid === 0n ? 'OPEN' : 'PARTIALLY_SETTLED';
}
// Never present a balance that its own parts do not add up to. Nothing owed and
// nothing paid is not a payment, so it has its own name.
function row(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.payable_id) && isUuid(v.supplier_id) && line(v.supplier_name, 120) && v.supplier_name !== '' && line(v.document_number, 60) &&
    (v.due_on === '' || day(v.due_on)) && typeof v.overdue === 'boolean' && positive(v.revision) && positive(v.expenses) && v.expenses <= MOST &&
    amount(v.owed_centavos) && amount(v.paid_centavos) && amount(v.remaining_centavos) && amount(v.supplier_open_centavos));
  const owed = BigInt(v.owed_centavos), paid = BigInt(v.paid_centavos), left = owed > paid ? owed - paid : 0n, cancelled = v.state === 'CANCELLED';
  check(v.remaining_centavos === String(left) && BigInt(v.supplier_open_centavos) >= left && (!v.overdue || left > 0n && v.due_on !== '') &&
    (cancelled ? owed === 0n && paid === 0n : v.state === situation(owed, paid)));
  const state: keyof typeof SITUATION = cancelled ? 'CANCELLED' : owed === 0n && paid === 0n ? 'NOTHING' : situation(owed, paid);
  return { id: v.payable_id, supplierId: v.supplier_id, supplier: v.supplier_name, document: v.document_number, due: v.due_on as string, late: v.overdue, state, revision: v.revision, expenses: v.expenses,
    owed: v.owed_centavos, paid: v.paid_centavos, left: v.remaining_centavos, over: String(paid > owed ? paid - owed : 0n), supplierOpen: v.supplier_open_centavos };
}
function cost(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.expense_id) && isUuid(v.asset_id) && (v.source === 'DIRECT' || v.source === 'FUELING') && known(CATEGORY, v.category) && v.category !== '' &&
    day(v.reporting_day) && amount(v.amount_centavos) && (v.payment_method === undefined || v.source === 'FUELING' && known(PAYMENT, v.payment_method)) &&
    (v.supplier_id === undefined ? v.supplier_name === undefined : isUuid(v.supplier_id) && line(v.supplier_name, 120)) &&
    (v.linked_supplier_name === undefined || line(v.linked_supplier_name, 120)));
  return { id: v.expense_id, category: CATEGORY[v.category], day: v.reporting_day, amount: v.amount_centavos, declared: v.payment_method === undefined ? '' : PAYMENT[v.payment_method],
    supplierId: typeof v.supplier_id === 'string' ? v.supplier_id : '', supplier: typeof v.supplier_name === 'string' ? v.supplier_name : '',
    linked: typeof v.linked_supplier_name === 'string' ? v.linked_supplier_name : '' };
}
export type Cost = ReturnType<typeof cost>;
const ENTRY = { RECORDED: 'Conta registrada', PAYMENT: 'Pagamento registrado', REVERSAL: 'Estorno de pagamento', CANCELLATION: 'Conta cancelada' };
function movement(raw: unknown) {
  const e = record(raw);
  check(isUuid(e.entry_id) && known(ENTRY, e.kind) && instant(e.recorded_at) && validReason(e.note, e.kind === 'REVERSAL' || e.kind === 'CANCELLATION') &&
    (e.kind === 'REVERSAL' ? isUuid(e.reversed_entry_id) : e.reversed_entry_id === undefined));
  let value = '', on = '', method = '';
  if (e.kind === 'PAYMENT' || e.kind === 'REVERSAL') {
    check(amount(e.amount_centavos) && e.amount_centavos !== '0' && day(e.paid_on) && known(PAID_BY, e.method));
    value = e.amount_centavos; on = e.paid_on; method = PAID_BY[e.method];
  } else check(e.amount_centavos === undefined && e.paid_on === undefined && e.method === undefined);
  return { id: e.entry_id, kind: e.kind, title: ENTRY[e.kind], amount: value, day: on, method, note: e.note, at: e.recorded_at, reverses: typeof e.reversed_entry_id === 'string' ? e.reversed_entry_id : '' };
}
export function parsePayable(raw: unknown, id: string) {
  const v = record(raw), item = row(v);
  check(item.id === id && Array.isArray(v.lines) && v.lines.length === item.expenses && Array.isArray(v.entries) && v.entries.length === item.revision);
  const lines = v.lines.map(cost), entries = v.entries.map(movement);
  let paid = 0n;
  for (const [i, e] of entries.entries()) {
    const undone = entries.slice(0, i).find(other => other.id === e.reverses);
    check((e.kind === 'RECORDED') === (i === 0) && (e.kind !== 'CANCELLATION' || i === entries.length - 1) &&
      (e.kind !== 'REVERSAL' || !!undone && undone.kind === 'PAYMENT' && undone.amount === e.amount && entries.filter(other => other.reverses === e.reverses).length === 1));
    if (e.amount) paid += e.kind === 'PAYMENT' ? BigInt(e.amount) : -BigInt(e.amount);
  }
  check(entries[0].id === item.id && new Set(entries.map(e => e.id)).size === entries.length && new Set(lines.map(l => l.id)).size === lines.length &&
    String(paid) === item.paid && (entries[entries.length - 1].kind === 'CANCELLATION') === (item.state === 'CANCELLED') &&
    (item.state === 'CANCELLED' || sum(lines.map(l => l.amount)) === item.owed));
  return { ...item, lines, first: lines.map(l => l.day).sort()[0], entries: entries.map(e => ({ ...e, open: e.kind === 'PAYMENT' && !entries.some(other => other.reverses === e.id) })) };
}
export interface RecordInput { supplier: string; document: string; due: string; costs: string[] }
export interface PaymentInput { amount: string; day: string; method: string; note: string }
interface State {
  history: boolean; supplier: string; items: ReturnType<typeof row>[]; cursor: string; records: number; total: string; lateRecords: number; late: string;
  detail: ReturnType<typeof parsePayable> | null; suppliers: { id: string; name: string }[];
  creating: boolean; shown: Shown; costs: Cost[]; more: string; written: string;
}
const initial = (): State => ({ history: false, supplier: '', items: [], cursor: '', records: 0, total: '', lateRecords: 0, late: '', detail: null, suppliers: [],
  creating: false, shown: 'ALL', costs: [], more: '', written: '' });

export class Payables extends DatedPanel<State> {
  constructor(api: CompanyTransport, render: (state: Payables['state']) => void, lost: (message: string) => void, now?: () => Date) {
    super(api, render, lost, [RECORD], initial, now);
  }
  async #page(base: string, signal: AbortSignal, history: boolean, supplier: string, cursor = '') {
    const raw = await this.api.privatePost(base + ROOT + 'list', { limit: 20, ...(cursor && { cursor }), ...(history && { history }), ...(supplier && { supplier_id: supplier }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && count(raw.open_records) && amount(raw.open_centavos) &&
      count(raw.overdue_records) && raw.overdue_records <= raw.open_records && amount(raw.overdue_centavos) && BigInt(raw.overdue_centavos) <= BigInt(raw.open_centavos) &&
      typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const items = [...(cursor ? this.state.items : []), ...raw.items.map(row)];
    check(new Set(items.map(item => item.id)).size === items.length && (!supplier || items.every(item => item.supplierId === supplier)) &&
      (history || items.every(item => item.left !== '0' || item.state === 'OVERPAID')));
    return { history, supplier, items, cursor: raw.next_cursor, records: raw.open_records, total: raw.open_centavos, lateRecords: raw.overdue_records, late: raw.overdue_centavos };
  }
  async #detail(base: string, signal: AbortSignal, id: string) {
    return parsePayable(await this.api.privatePost(base + ROOT + id + '/read', {}, signal), id);
  }
  async #costs(base: string, signal: AbortSignal, shown: Shown, supplier: string, cursor = '') {
    const raw = await this.api.privatePost(base + ROOT + 'expenses/list', { limit: MOST, ...(cursor && { cursor }), ...(shown === 'ACCOUNT' && { on_account: true }), ...(shown === 'SUPPLIER' && { supplier_id: supplier }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= MOST && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 &&
      (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const costs = [...(cursor ? this.state.costs : []), ...raw.items.map(cost)];
    check(new Set(costs.map(c => c.id)).size === costs.length && costs.every(c => c.amount !== '0'));
    return { costs, more: raw.next_cursor, shown };
  }
  // The names come with the first list, so that both the filter and the form
  // have them. Only a supplier in use can receive a new payable.
  async #names(signal: AbortSignal) {
    const { authority, suppliers } = this.state;
    return suppliers.length || !authority ? suppliers : (await supplierNames(this.api, authority.organization.id, signal)).filter(v => !v.archived).map(({ id, name }) => ({ id, name }));
  }
  async list(history: boolean, supplier = '', append = false) {
    const { cursor } = this.state;
    if (this.locked || supplier && !isUuid(supplier) || append && (!cursor || history !== this.state.history || supplier !== this.state.supplier)) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, signal, history, supplier, append ? cursor : '');
      return { ...page, suppliers: await this.#names(signal), detail: null, creating: false,
        message: page.items.length ? 'Contas consultadas.' : supplier ? 'Nenhuma conta deste fornecedor nesta lista.' : history ? 'Ainda não há contas registradas.' : 'Nenhuma conta em aberto.' };
    });
  }
  async open(id: string) {
    if (this.locked || !this.state.items.some(item => item.id === id)) return;
    await this.run(async (base, signal) => ({ detail: await this.#detail(base, signal, id), creating: false, message: 'Conta consultada.' }));
  }
  // Opens the form, or changes which expenses it shows.
  async start(shown: Shown = 'ALL', supplier = '', append = false) {
    const { more, creating } = this.state;
    if (this.locked || !this.active || append && (!creating || !more || shown !== this.state.shown)) return;
    if (shown === 'SUPPLIER' && !this.state.suppliers.some(s => s.id === supplier)) { this.message('Escolha o fornecedor antes de mostrar só as despesas ligadas a ele.'); return; }
    await this.run(async (base, signal) => {
      const page = await this.#costs(base, signal, shown, supplier, append ? more : ''), suppliers = await this.#names(signal);
      return { ...page, suppliers, creating: true, detail: null, message: !suppliers.length ? 'Cadastre o fornecedor antes de registrar uma conta.' :
        page.costs.length ? 'Marque as despesas que a empresa deve ao fornecedor.' : 'Nenhuma despesa aprovada sem conta neste filtro.' };
    });
  }
  async record(v: RecordInput, operation: string) {
    const { costs, suppliers, creating } = this.state, chosen = costs.filter(c => v.costs.includes(c.id));
    if (this.locked || !this.active || !creating || !isUuid(operation)) return;
    if (!suppliers.some(s => s.id === v.supplier) || !chosen.length || chosen.length !== v.costs.length || chosen.length > MOST) {
      this.message('Escolha o fornecedor e de 1 a 100 despesas.'); return;
    }
    if (!validReason(v.document, false) || !line(v.document, 60) || v.due && (!day(v.due) || v.due < '2000-01-01' || v.due > '2099-12-31')) {
      this.message('Confira o número do documento, em uma linha de até 60 caracteres, e o vencimento.'); return;
    }
    await this.#write('', 'create', { supplier_id: v.supplier, expense_ids: chosen.map(c => c.id), amount_centavos: sum(chosen.map(c => c.amount)),
      ...(v.document && { document_number: v.document }), ...(v.due && { due_on: v.due }) }, operation, 'Conta registrada. Nenhum pagamento foi feito.');
  }
  async pay(v: PaymentInput, operation: string) {
    const { detail } = this.state, value = cents(v.amount);
    if (!this.#ready(operation) || !detail) return;
    if (value === null || value === '0' || BigInt(value) > BigInt(detail.left) || !day(v.day) || v.day < detail.first || v.day > this.today || !known(PAID_BY, v.method) || !validReason(v.note, false)) {
      this.message('Confira o valor, que não pode superar o que falta pagar, a data do pagamento e o meio.'); return;
    }
    await this.#write(detail.id, 'pay', { amount_centavos: value, paid_on: v.day, method: v.method, ...(v.note && { note: v.note }) }, operation, 'Pagamento registrado.');
  }
  async reverse(entry: string, reason: string, operation: string) {
    const { detail } = this.state;
    if (!this.#ready(operation) || !detail?.entries.some(e => e.id === entry && e.open)) return;
    if (!validReason(reason)) { this.message('Informe o motivo do estorno em uma linha de até 280 caracteres.'); return; }
    await this.#write(detail.id, 'reverse', { entry_id: entry, reason }, operation, 'Estorno registrado.');
  }
  async cancel(reason: string, operation: string) {
    const { detail } = this.state;
    if (!this.#ready(operation) || !detail || !this.cancellable) return;
    if (!validReason(reason)) { this.message('Informe o motivo do cancelamento em uma linha de até 280 caracteres.'); return; }
    await this.#write(detail.id, 'cancel', { reason }, operation, 'Conta cancelada. As despesas voltaram a ficar sem conta.');
  }
  get cancellable(): boolean { const { detail } = this.state; return this.active && !!detail && detail.state !== 'CANCELLED' && detail.paid === '0'; }
  #ready(operation: string) { return !this.locked && this.active && isUuid(operation); }
  // A new payable takes the operation as its identifier and starts at 1.
  async #write(payable: string, command: string, body: Record<string, string | string[]>, operation: string, message: string) {
    const { detail, history, supplier } = this.state, id = payable || operation, revision = payable && detail ? detail.revision : 0;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + (payable && payable + '/') + command, { schema_version: 1, operation_id: operation, ...(revision && { revision }), ...body }, signal);
      check(ack.payable_id === id && ack.entry_id === operation && ack.revision === revision + 1 && typeof ack.replayed === 'boolean');
      received(); check(!signal.aborted);
      const current = await this.#detail(base, signal, id);
      return { ...await this.#page(base, signal, history, supplier === current.supplierId ? supplier : ''), suppliers: await this.#names(signal), detail: current, creating: false, costs: [], more: '', written: operation, message };
    }, true);
  }
}
