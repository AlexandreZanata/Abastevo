import { money } from './format.js';
import { type Authority, isUuid, record, may } from './model.js';
import { check, day, decided, instant, known, lowered, parseApprovals, parseMatches, parseReceipts, partialAck, pending, positive, ReceiptQueue, RESULT, REVIEW, type Review, STEP, validReason } from './reviewqueue.js';

export const CATEGORIES = { FINE: 'Multa', INSURANCE: 'Seguro', LEASE: 'Locação', MAINTENANCE: 'Manutenção', OTHER: 'Outra despesa', PARKING: 'Estacionamento', TOLL: 'Pedágio' };
// The states an expense can be listed by (B-BR-EMP-708).
export const LISTED = { SUBMITTED: REVIEW.SUBMITTED, IN_REVIEW: REVIEW.IN_REVIEW, RETURNED: REVIEW.RETURNED, APPROVED: REVIEW.APPROVED, REJECTED: REVIEW.REJECTED };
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
// The same amount in reais, as somebody types it in a form.
export const typed = (value: string) => value.padStart(3, '0').replace(/(\d{2})$/, ',$1');
function amounts(v: Record<string, unknown>) {
  check(known(CATEGORIES, v.category) && known(PAYERS, v.payer) && amount(v.paid_centavos) && amount(v.company_centavos) &&
    Number(v.company_centavos) <= Number(v.paid_centavos));
  return { category: v.category, payer: v.payer, paid: v.paid_centavos, company: v.company_centavos };
}
type Values = ReturnType<typeof amounts>;
function equal(a: Values, b: Values) {
  return a.paid === b.paid && a.company === b.company && a.payer === b.payer && a.category === b.category;
}
// What an approval accepted of the company's share, or '' for all of it.
function part(v: Record<string, unknown>, values: Values, approval: boolean) {
  const approved = lowered(v.approved_company_centavos);
  check(!approved || approval && Number(approved) < Number(values.company));
  return approved;
}
export function expenseRow(raw: unknown) {
  const v = record(raw), values = amounts(v);
  check(isUuid(v.expense_id) && isUuid(v.asset_id) && day(v.reporting_day) && positive(v.sequence) && positive(v.revision) &&
    v.sequence >= v.revision && known(REVIEW, v.state) && v.state !== 'DRAFT');
  // Revision is the review sequence used by commands. Version is the author's submission number.
  return { id: v.expense_id, asset: v.asset_id, day: v.reporting_day, revision: v.sequence, version: v.revision, review: v.state, ...values,
    approved: part(v, values, v.state === 'APPROVED') };
}
export function parseExpense(raw: unknown, id: string) {
  const v = record(raw), item = expenseRow(v);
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
    const approved = part(e, values, e.kind === 'APPROVE');
    check(e.revision === version && e.state === state && validReason(e.reason, e.kind === 'RETURN' || e.kind === 'REJECT' || approved !== ''));
    previous = values;
    return { ...values, approved, version, kind: e.kind, reason: e.reason, at: e.recorded_at, state };
  });
  const current = history.at(-1);
  check(current && current.version === item.version && current.state === item.review && equal(current, item) && current.approved === item.approved);
  const approvals = parseApprovals(v.approvals, item.review);
  check(!approvals || approvals.given.every(step => Number(step.approved) < Number(item.company) || !step.approved));
  check(v.linked_to_trip === undefined || typeof v.linked_to_trip === 'boolean');
  return { ...item, approvals, linked: v.linked_to_trip === true, history, attachments: parseReceipts(v.attachments), matches: parseMatches(v.receipt_matches, item.id) };
}
type Item = ReturnType<typeof expenseRow>;
type Expense = ReturnType<typeof parseExpense>;
// The most that the next approval can give: the share that was sent, or the
// lowest amount that somebody already gave (B-BR-EMP-752).
export function ceiling(detail: Expense): string {
  return (detail.approvals?.given ?? []).reduce((lowest, step) => step.approved && Number(step.approved) < Number(lowest) ? step.approved : lowest, detail.company);
}
export class ExpenseReviews extends ReceiptQueue<Item, Expense> {
  protected readonly resource = 'expenses';
  protected parseRow = expenseRow;
  protected parseDetail = parseExpense;
  #mine = false;
  #wanted: Review | '' = '';
  get mine() { return this.#mine; }
  // One state of the company history; empty lists every state.
  get wanted() { return this.#wanted; }
  protected get narrowed() { return this.#wanted ? { state: this.#wanted } : {}; }
  protected get asked() { return this.mine ? { include_approved_amount: true } : {}; }
  get canReview() { return may(this.state.authority, 'exp.expense.review'); }
  get canReadOwn() { return this.state.authority?.permissions?.includes('exp.expense.read') === true; }
  get canCorrect() { return this.mine && this.canReadOwn && this.state.authority?.permissions?.includes('exp.expense.record') === true &&
    this.state.detail?.review === 'RETURNED'; }
  protected get permission() { return this.mine ? 'exp.expense.read' : 'exp.expense.review'; }
  protected get audience() { return this.mine ? 'mine' as const : 'review' as const; }
  protected relevant({ review }: { review: Review }) { return this.mine ? review === 'RETURNED' : pending(review); }
  protected refresh(_item: Item, detail: Expense): Item {
    const { attachments: _files, matches: _same, history: _steps, approvals: _given, ...item } = detail;
    return item;
  }
  select(authority?: Authority) {
    this.#wanted = '';
    this.#mine = !may(authority, 'exp.expense.review') && authority?.permissions?.includes('exp.expense.read') === true;
    super.select(authority);
  }
  async switchTo(mine: boolean, history: boolean, wanted = '') {
    if (this.locked || (mine ? !this.canReadOwn : !this.canReview) || wanted && (mine || !history || !known(LISTED, wanted))) return;
    if (this.mine !== mine) {
      // Never carry an organization-wide cursor, selection or retry into the author's own-record view.
      this.#mine = mine;
      super.select(this.state.authority!);
    }
    this.#wanted = wanted as Review | '';
    await this.list(false, history);
  }
  // Another section opens one company expense by its identifier.
  async review(id: string) {
    if (this.locked || !this.canReview) return;
    if (this.mine) { this.#mine = false; super.select(this.state.authority!); }
    await this.open(id);
  }
  // An approval names its amount only when it accepts less than the share.
  async decide(decision: keyof typeof RESULT, reason: string, approved = '') {
    const { detail } = this.state;
    if (this.locked || this.mine || !this.canReview || !detail || !known(RESULT, decision) ||
      (decision === 'OPEN' ? detail.review !== 'SUBMITTED' : detail.review !== 'IN_REVIEW')) return;
    const approval = decision === 'APPROVE', value = approved || detail.company, less = approval && value !== detail.company, top = ceiling(detail);
    if (approved && !approval) return;
    if (approval && value !== top && (!amount(value) || value === '0' || Number(value) > Number(top))) {
      this.show({ message: 'Confira o valor aprovado. O máximo é ' + money(top) + '.' }); return;
    }
    if (!validReason(reason, decision === 'RETURN' || decision === 'REJECT' || less) || decision === 'OPEN' && reason !== '') {
      this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return;
    }
    await this.send('review/decide', { decision, reason, ...(less && { approved_company_centavos: value }) }, ack => ack.revision === detail.version &&
      (ack.sequence === detail.revision + 1 && ack.state === RESULT[decision] || approval && partialAck(ack, detail.revision)),
    decision === 'OPEN' ? 'Análise iniciada. Confira os valores antes de decidir.' : decided);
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
