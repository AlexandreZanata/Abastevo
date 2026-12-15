import { type Authority, isUuid, record } from './model.js';
import { check, day, instant, known, parseReceipts, pending, positive, ReceiptQueue, RESULT, REVIEW, type Review, STEP, validReason } from './reviewqueue.js';

export const CATEGORIES = { FINE: 'Multa', INSURANCE: 'Seguro', LEASE: 'Locação', MAINTENANCE: 'Manutenção', OTHER: 'Outra despesa', PARKING: 'Estacionamento', TOLL: 'Pedágio' };
export const PAYERS = { COMPANY: 'Empresa', EMPLOYEE: 'Funcionário' };
const amount = (v: unknown): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v) && Number(v) <= 1_000_000_000_000;

// The correction form accepts either decimal separator but never rounds a
// fraction of a cent or silently strips thousands separators.
export function cents(value: string): string | null {
  const parts = /^(\d{1,11})(?:[,.](\d{1,2}))?$/.exec(value.trim());
  if (!parts) return null;
  const result = (parts[1] + (parts[2] ?? '').padEnd(2, '0')).replace(/^0+(?=\d)/, '');
  return amount(result) ? result : null;
}
function amounts(v: Record<string, unknown>) {
  check(known(CATEGORIES, v.category) && known(PAYERS, v.payer) && amount(v.paid_centavos) && amount(v.company_centavos) &&
    Number(v.company_centavos) <= Number(v.paid_centavos));
  return { category: v.category, payer: v.payer, paid: v.paid_centavos, company: v.company_centavos };
}
type Values = ReturnType<typeof amounts>;
function equal(a: Values, b: Values) {
  return a.paid === b.paid && a.company === b.company && a.payer === b.payer && a.category === b.category;
}
function row(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.expense_id) && isUuid(v.asset_id) && day(v.reporting_day) && positive(v.sequence) && positive(v.revision) &&
    v.sequence >= v.revision && known(REVIEW, v.state) && v.state !== 'DRAFT');
  // Revision is the review sequence used by commands. Version is the author's submission number.
  return { id: v.expense_id, asset: v.asset_id, day: v.reporting_day, revision: v.sequence, version: v.revision, review: v.state, ...amounts(v) };
}
export function parseExpense(raw: unknown, id: string) {
  const v = record(raw), item = row(v);
  check(id === item.id && Array.isArray(v.history) && v.history.length === item.revision);
  let previous: Values | null = null, version = 1, state: Review = 'DRAFT';
  const history = v.history.map((raw, index) => {
    const e = record(raw), values = amounts(e);
    check(e.sequence === index + 1 && instant(e.recorded_at) && known(STEP, e.kind));
    if (state === 'DRAFT' || state === 'RETURNED') {
      check(e.kind === (state === 'DRAFT' ? 'SUBMIT' : 'RESUBMIT') && e.reason === '');
      if (state === 'RETURNED') version++;
      state = 'SUBMITTED';
    } else {
      check(previous && equal(previous, values) && known(RESULT, e.kind) &&
        (state === 'SUBMITTED' ? e.kind === 'OPEN' && e.reason === '' : state === 'IN_REVIEW' && e.kind !== 'OPEN'));
      state = RESULT[e.kind];
    }
    check(e.revision === version && e.state === state && validReason(e.reason, e.kind === 'RETURN' || e.kind === 'REJECT'));
    previous = values;
    return { ...values, version, kind: e.kind, reason: e.reason, at: e.recorded_at, state };
  });
  const current = history.at(-1);
  check(current && current.version === item.version && current.state === item.review && equal(current, item));
  check(v.linked_to_trip === undefined || typeof v.linked_to_trip === 'boolean');
  return { ...item, linked: v.linked_to_trip === true, history, attachments: parseReceipts(v.attachments) };
}
type Item = ReturnType<typeof row>;
type Expense = ReturnType<typeof parseExpense>;
export class ExpenseReviews extends ReceiptQueue<Item, Expense> {
  protected readonly resource = 'expenses';
  protected parseRow = row;
  protected parseDetail = parseExpense;
  #mine = false;
  get mine() { return this.#mine; }
  get canReview() { return this.state.authority?.permissions?.includes('exp.expense.review') === true; }
  get canReadOwn() { return this.state.authority?.permissions?.includes('exp.expense.read') === true; }
  get canCorrect() { return this.mine && this.canReadOwn && this.state.authority?.permissions?.includes('exp.expense.record') === true &&
    this.state.detail?.review === 'RETURNED'; }
  protected get permission() { return this.mine ? 'exp.expense.read' : 'exp.expense.review'; }
  protected get audience() { return this.mine ? 'mine' as const : 'review' as const; }
  protected relevant(state: Review) { return this.mine ? state === 'RETURNED' : pending(state); }
  protected refresh(_item: Item, detail: Expense): Item {
    const { attachments: _files, history: _steps, ...item } = detail;
    return item;
  }
  select(authority?: Authority) {
    this.#mine = !authority?.permissions?.includes('exp.expense.review') && authority?.permissions?.includes('exp.expense.read') === true;
    super.select(authority);
  }
  async switchTo(mine: boolean, history: boolean) {
    if (this.locked || (mine ? !this.canReadOwn : !this.canReview)) return;
    if (this.mine !== mine) {
      // Never carry an organization-wide cursor, selection or retry into the author's own-record view.
      this.#mine = mine;
      super.select(this.state.authority!);
    }
    await this.list(false, history);
  }
  async decide(decision: keyof typeof RESULT, reason: string) {
    const { detail } = this.state;
    if (this.locked || this.mine || !this.canReview || !detail || !known(RESULT, decision) ||
      (decision === 'OPEN' ? detail.review !== 'SUBMITTED' : detail.review !== 'IN_REVIEW')) return;
    if (!validReason(reason, decision === 'RETURN' || decision === 'REJECT') || decision === 'OPEN' && reason !== '') {
      this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return;
    }
    await this.send('review/decide', { decision, reason }, ack => ack.sequence === detail.revision + 1 &&
      ack.revision === detail.version && ack.state === RESULT[decision],
    decision === 'OPEN' ? 'Análise iniciada. Confira os valores antes de decidir.' : 'Decisão registrada no servidor.');
  }
  async resubmit(input: Record<string, unknown>) {
    const { detail } = this.state;
    if (this.locked || !this.canCorrect || !detail) return;
    let values: Values;
    try { values = amounts(input); } catch {
      this.show({ message: 'Confira os valores. A parte da empresa não pode superar o valor pago.' }); return;
    }
    await this.send('mine/resubmit', { category: values.category, payer: values.payer, paid_centavos: values.paid, company_centavos: values.company },
      ack => ack.sequence === detail.revision + 1 && ack.revision === detail.version + 1 && ack.state === 'SUBMITTED',
      'Correção enviada para nova análise.');
  }
}
