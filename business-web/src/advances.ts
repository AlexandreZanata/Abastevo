import { type CompanyTransport } from './api.js';
import { CATEGORY } from './budgets.js';
import { EmployeeAccessApi } from './employees.js';
import { DatedPanel } from './companyday.js';
import { cents } from './expensereviews.js';
import { isDataMode, isUuid, record } from './model.js';
import { MEANS } from './reimbursements.js';
import { check, day, instant, known, positive, validReason } from './reviewqueue.js';

const ROOT = 'advances/', RECORD = 'fin.payment.record', OWN = 'exp.expense.read', PEOPLE = 'idn.employee.read';
export const SITUATION = { PAID: 'Entregue, nada acertado', PARTIALLY_ACCOUNTED: 'Acertado em parte', ACCOUNTED: 'Acertado', CANCELLED: 'Cancelado' };
export const PROPOSAL = { PENDING: 'Aguardando decisão', ACCEPTED: 'Acerto aprovado', DECLINED: 'Recusada', STALE: 'Saldo ou despesa mudou', REVERSED: 'Acerto estornado' };
export const ENTRY = { GIVEN: 'Entrega', SETTLEMENT: 'Acerto com despesa', RETURN: 'Devolução' };
const UNDONE = { GIVEN: 'Estorno da entrega', SETTLEMENT: 'Estorno do acerto', RETURN: 'Estorno da devolução' };
const amount = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,12})$/.test(v);
const total = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(v);

function situation(given: bigint, open: bigint): keyof typeof SITUATION {
  return given === 0n ? 'CANCELLED' : open === 0n ? 'ACCOUNTED' : open === given ? 'PAID' : 'PARTIALLY_ACCOUNTED';
}
// Never present a balance that its own parts do not add up to.
function row(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.advance_id) && isUuid(v.employee_id) && typeof v.employee_name === 'string' && v.employee_name.length <= 200 && day(v.given_on) &&
    positive(v.revision) && amount(v.given_centavos) && amount(v.settled_centavos) && amount(v.returned_centavos) && amount(v.open_centavos) && total(v.employee_open_centavos));
  const given = BigInt(v.given_centavos), open = BigInt(v.open_centavos);
  check(given === BigInt(v.settled_centavos) + BigInt(v.returned_centavos) + open && BigInt(v.employee_open_centavos) >= open && v.state === situation(given, open));
  return { id: v.advance_id, employee: v.employee_name || 'Funcionário ' + v.employee_id.slice(-8), day: v.given_on, revision: v.revision, state: situation(given, open),
    given: v.given_centavos, settled: v.settled_centavos, returned: v.returned_centavos, open: v.open_centavos, employeeOpen: v.employee_open_centavos };
}
function movement(raw: unknown) {
  const e = record(raw), back = e.kind === 'REVERSAL', settles = e.part === 'SETTLEMENT';
  check(isUuid(e.entry_id) && known(ENTRY, e.part) && (back || e.kind === e.part) && amount(e.amount_centavos) && e.amount_centavos !== '0' && day(e.happened_on) &&
    instant(e.recorded_at) && validReason(e.note, back || e.part === 'GIVEN') && (back ? isUuid(e.reversed_entry_id) : e.reversed_entry_id === undefined));
  let method = '', cost = '';
  if (settles) {
    check(e.method === undefined && isUuid(e.expense_id) && known(CATEGORY, e.category) && e.category !== '' && day(e.reporting_day));
    cost = CATEGORY[e.category] + ' de ' + e.reporting_day.split('-').reverse().join('/');
  } else {
    check(known(MEANS, e.method) && e.expense_id === undefined && e.category === undefined && e.reporting_day === undefined);
    method = MEANS[e.method];
  }
  return { id: e.entry_id, part: e.part, back, title: back ? UNDONE[e.part] : ENTRY[e.part], amount: e.amount_centavos, day: e.happened_on, method, cost, note: e.note,
    at: e.recorded_at, reverses: typeof e.reversed_entry_id === 'string' ? e.reversed_entry_id : '' };
}
function movements(raw: unknown, item: ReturnType<typeof row>) {
  check(Array.isArray(raw) && raw.length === item.revision);
  const list = raw.map(movement), sums = { GIVEN: 0n, SETTLEMENT: 0n, RETURN: 0n };
  for (const [i, e] of list.entries()) {
    const undone = list.slice(0, i).find(other => other.id === e.reverses);
    check(!e.back || undone && !undone.back && undone.part === e.part && undone.amount === e.amount && list.filter(other => other.reverses === e.reverses).length === 1);
    sums[e.part] += e.back ? -BigInt(e.amount) : BigInt(e.amount);
  }
  check(new Set(list.map(e => e.id)).size === list.length && list[0].id === item.id && list.filter(e => e.part === 'GIVEN' && !e.back).length === 1 &&
    String(sums.GIVEN) === item.given && String(sums.SETTLEMENT) === item.settled && String(sums.RETURN) === item.returned);
  // The giving can only be undone while nothing uses it.
  return list.map(e => ({ ...e, open: !e.back && !list.some(other => other.reverses === e.id) && (e.part !== 'GIVEN' || item.open === item.given) }));
}
export function parseAdvance(raw: unknown, id: string) {
  const v = record(raw), item = row(v);
  check(item.id === id && Array.isArray(v.costs) && v.costs.length <= 100 && typeof v.more_costs === 'boolean' && (item.open !== '0' || !v.costs.length));
  const costs = v.costs.map(raw => {
    const c = record(raw);
    check(isUuid(c.expense_id) && known(CATEGORY, c.category) && c.category !== '' && day(c.reporting_day) && amount(c.remaining_centavos) && c.remaining_centavos !== '0' && positive(c.revision));
    return { id: c.expense_id, category: c.category, day: c.reporting_day, left: c.remaining_centavos, revision: c.revision };
  });
  check(new Set(costs.map(c => c.id)).size === costs.length);
  const offers = v.proposals ?? [];
  check(Array.isArray(offers) && offers.length <= 100);
  const proposals = offers.map(raw => {
    const p = record(raw);
    check(isUuid(p.proposal_id) && isUuid(p.expense_id) && positive(p.advance_revision) && positive(p.expense_revision) &&
      amount(p.amount_centavos) && p.amount_centavos !== '0' && known(PROPOSAL, p.state));
    const cost = costs.find(c => c.id === p.expense_id);
    if (p.state === 'PENDING') check(p.advance_revision === item.revision && BigInt(p.amount_centavos) <= BigInt(item.open) &&
      (cost ? p.expense_revision === cost.revision && BigInt(p.amount_centavos) <= BigInt(cost.left) : v.more_costs));
    return { id: p.proposal_id, state: p.state, amount: p.amount_centavos, cost };
  });
  check(new Set(proposals.map(p => p.id)).size === proposals.length);
  return { ...item, entries: movements(v.entries, item), costs, proposals, more: v.more_costs };
}
function listed(raw: unknown, mine: boolean) {
  const item = row(raw), { entries } = record(raw);
  check(mine || entries === undefined);
  return { ...item, entries: mine ? movements(entries, item) : [] };
}
// The largest amount that a settlement can take from both sides.
export const most = (open: string, left: string): string => BigInt(open) < BigInt(left) ? open : left;
export interface GivingInput { employee: string; amount: string; day: string; method: string; reason: string }
interface State {
  mine: boolean; history: boolean; items: ReturnType<typeof listed>[]; cursor: string; records: number; total: string;
  detail: ReturnType<typeof parseAdvance> | null; giving: boolean; people: { id: string; name: string }[]; more: string; written: string;
}
const initial = (): State => ({ mine: false, history: false, items: [], cursor: '', records: 0, total: '', detail: null, giving: false, people: [], more: '', written: '' });

export class Advances extends DatedPanel<State> {
  constructor(api: CompanyTransport, render: (state: Advances['state']) => void, lost: (message: string) => void, now?: () => Date) {
    super(api, render, lost, [RECORD, OWN], initial, now);
  }
  get canRecord() { return this.has(RECORD); }
  get canReadOwn() { return this.has(OWN); }
  get canGive() { return this.active && this.canRecord && this.has(PEOPLE); }
  async #page(base: string, signal: AbortSignal, mine: boolean, history: boolean, cursor = '') {
    const raw = await this.api.privatePost(base + ROOT + (mine ? 'mine/list' : 'list'), { limit: 20, ...(cursor && { cursor }), ...(history && { history }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.open_records === 'number' &&
      Number.isSafeInteger(raw.open_records) && raw.open_records >= 0 && total(raw.open_centavos) &&
      typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const items = [...(cursor ? this.state.items : []), ...raw.items.map(item => listed(item, mine))];
    check(new Set(items.map(item => item.id)).size === items.length && (history || items.every(item => item.open !== '0')));
    return { mine, history, items, cursor: raw.next_cursor, records: raw.open_records, total: raw.open_centavos };
  }
  async #detail(base: string, signal: AbortSignal, id: string) {
    return parseAdvance(await this.api.privatePost(base + ROOT + id + '/read', {}, signal), id);
  }
  async list(mine: boolean, history: boolean, append = false) {
    const { cursor } = this.state;
    if (this.locked || (mine ? !this.canReadOwn : !this.canRecord) || append && (!cursor || mine !== this.state.mine || history !== this.state.history)) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, signal, mine, history, append ? cursor : '');
      return { ...page, detail: null, giving: false, message: page.items.length ? 'Adiantamentos consultados.' : history ? 'Ainda não há adiantamentos.' : 'Nenhum adiantamento em aberto.' };
    });
  }
  async open(id: string) {
    if (this.locked || !this.canRecord || this.state.mine || !this.state.items.some(item => item.id === id)) return;
    await this.run(async (base, signal) => ({ detail: await this.#detail(base, signal, id), giving: false, message: 'Adiantamento consultado.' }));
  }
  // Opens the form with the active employees, one page at a time.
  async people(append = false) {
    const { authority, people, more } = this.state;
    if (!authority || this.locked || !this.canGive || append && !more) return;
    await this.run(async (_, signal) => {
      const page = await new EmployeeAccessApi(this.api).employees(authority.organization.id, 'ACTIVE', append ? more : '', signal);
      check(page.items.every(value => value.state === 'ACTIVE'));
      const all = [...(append ? people : []), ...page.items.map(value => ({ id: value.id, name: [value.displayName, value.registrationNumber].filter(Boolean).join(' · ') }))];
      check(new Set(all.map(item => item.id)).size === all.length && (!page.nextCursor || page.nextCursor !== more));
      return { people: all, more: page.nextCursor, giving: true, detail: null, message: all.length ? 'Selecione quem recebeu o dinheiro.' : 'Nenhum funcionário ativo.' };
    });
  }
  async give(v: GivingInput, operation: string) {
    const value = cents(v.amount);
    if (this.locked || !this.canGive || !this.state.giving || !isUuid(operation)) return;
    if (value === null || value === '0' || !this.state.people.some(p => p.id === v.employee) || !day(v.day) || v.day > this.today || !known(MEANS, v.method) || !validReason(v.reason)) {
      this.message('Confira quem recebeu, o valor, a data, o meio e o motivo, em uma linha de até 280 caracteres.'); return;
    }
    await this.#write('', 'give', { employee_id: v.employee, amount_centavos: value, given_on: v.day, method: v.method, reason: v.reason }, operation, 'Adiantamento registrado.');
  }
  async settle(cost: string, sum: string, note: string, operation: string) {
    const { detail } = this.state, value = cents(sum), chosen = detail?.costs.find(c => c.id === cost);
    if (!this.#ready(operation) || !detail) return;
    if (!chosen || value === null || value === '0' || BigInt(value) > BigInt(most(detail.open, chosen.left)) || !validReason(note, false)) {
      this.message('Confira a despesa e o valor, que não pode superar o que está em aberto no adiantamento nem o que falta pagar da despesa.'); return;
    }
    await this.#write(detail.id, 'settle', { expense_id: cost, expense_revision: chosen.revision, amount_centavos: value, ...(note && { note }) }, operation, 'Acerto registrado.');
  }
  async decide(id: string, approve: boolean, operation: string) {
    const { detail } = this.state, proposal = detail?.proposals.find(p => p.id === id && p.state === 'PENDING');
    if (!this.#ready(operation) || !detail || !proposal) return;
    if (!approve) return this.#write(detail.id, 'decline', { proposal_id: id }, operation, 'Proposta recusada. O saldo foi mantido.');
    const cost = proposal.cost;
    if (!cost) return;
    await this.#write(detail.id, 'settle', { proposal_id: id, expense_id: cost.id, expense_revision: cost.revision,
      amount_centavos: proposal.amount }, operation, 'Acerto da proposta registrado.');
  }
  async giveBack(v: { amount: string; day: string; method: string; note: string }, operation: string) {
    const { detail } = this.state, value = cents(v.amount);
    if (!this.#ready(operation) || !detail) return;
    if (value === null || value === '0' || BigInt(value) > BigInt(detail.open) || !day(v.day) || v.day < detail.day || v.day > this.today || !known(MEANS, v.method) || !validReason(v.note, false)) {
      this.message('Confira o valor, que não pode superar o que está em aberto, a data da devolução e o meio.'); return;
    }
    await this.#write(detail.id, 'return', { amount_centavos: value, returned_on: v.day, method: v.method, ...(v.note && { note: v.note }) }, operation, 'Devolução registrada.');
  }
  async reverse(entry: string, reason: string, operation: string) {
    const { detail } = this.state;
    if (!this.#ready(operation) || !detail?.entries.some(e => e.id === entry && e.open)) return;
    if (!validReason(reason)) { this.message('Informe o motivo do estorno em uma linha de até 280 caracteres.'); return; }
    await this.#write(detail.id, 'reverse', { entry_id: entry, reason }, operation, 'Estorno registrado.');
  }
  #ready(operation: string) { return !this.locked && this.active && this.canRecord && isUuid(operation); }
  // A new advance takes the operation as its identifier and starts at 1.
  async #write(advance: string, command: string, body: Record<string, string | number>, operation: string, message: string) {
    const { detail, history, mine } = this.state, id = advance || operation, revision = advance && detail ? detail.revision : 0;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + (advance && advance + '/') + command, { schema_version: 1, operation_id: operation, ...(revision && { revision }), ...body }, signal);
      check(ack.advance_id === id && typeof ack.replayed === 'boolean' && (command === 'decline'
        ? ack.proposal_id === body.proposal_id : ack.entry_id === operation && ack.revision === revision + 1));
      received(); check(!signal.aborted);
      const current = await this.#detail(base, signal, id);
      return { ...await this.#page(base, signal, false, !mine && history), detail: current, giving: false, people: [], more: '', written: operation, message };
    }, true);
  }
}
