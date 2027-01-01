import { ApiError, type CompanyTransport } from './api.js';
import { isDataMode, isUuid, partial, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check } from './reviewqueue.js';

type Json = Record<string, unknown>;
interface Source { label: string; one: string; many: string; permission: string; route: string; id: string; held?: true; quotes?: true }
// B-BR-EMP-709: each queue is the first page of the list its own section reads.
export const QUEUES = {
  trips: { label: 'Viagens', one: 'viagem para analisar', many: 'viagens para analisar', permission: 'trip.trip.review', route: 'trips/review/list', id: 'trip_id' },
  fuels: { label: 'Abastecimentos', one: 'abastecimento para analisar', many: 'abastecimentos para analisar', permission: 'fuel.fueling.review', route: 'fuelings/review/list', id: 'fueling_id' },
  expenses: { label: 'Despesas avulsas', one: 'despesa para analisar', many: 'despesas para analisar', permission: 'exp.expense.review', route: 'expenses/review/list', id: 'expense_id' },
  quotes: { label: 'Orçamentos de manutenção', one: 'orçamento para aprovar', many: 'orçamentos para aprovar', permission: 'maint.workorder.review', route: 'maintenance/work-orders/review/list', id: 'id', quotes: true },
  heldtrips: { label: 'Viagens retidas', one: 'registro para conferir', many: 'registros para conferir', permission: 'trip.trip.review', route: 'sync/reviews/trips/list', id: 'review_item_id', held: true },
  heldfuels: { label: 'Abastecimentos retidos', one: 'registro para conferir', many: 'registros para conferir', permission: 'fuel.fueling.review', route: 'sync/reviews/fuelings/list', id: 'review_item_id', held: true },
  heldexpenses: { label: 'Despesas retidas', one: 'registro para conferir', many: 'registros para conferir', permission: 'exp.expense.review', route: 'sync/reviews/expenses/list', id: 'review_item_id', held: true },
  heldreadings: { label: 'Leituras retidas', one: 'leitura para conferir', many: 'leituras para conferir', permission: 'meter.reading.correct', route: 'sync/reviews/meter-readings/list', id: 'review_item_id', held: true },
} satisfies Record<string, Source>;
export type Queue = keyof typeof QUEUES;
const KEYS = Object.keys(QUEUES) as Queue[], PAGE = 20, ORDERS = 200;
// `own` are the records the member made, which another person decides
// (BR-REV-003); a queue whose list has no author leaves it at zero. `state`
// is the held situation to open, because a late record keeps waiting.
export type Pending = { key: Queue } & ({ failed: true } | { failed: false; count: number; more: boolean; own: number; state: string });
interface State { queues: Pending[] | null; checked: string }
const initial = (): State => ({ queues: null, checked: '' });

export class Approvals extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Approvals['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [...new Set(KEYS.map(key => QUEUES[key].permission))], initial);
  }
  // Maintenance orders have no unit in their review: only a permission over
  // the whole company opens that queue.
  get allowed(): Queue[] {
    return KEYS.filter(key => 'quotes' in QUEUES[key] ? this.whole(QUEUES[key].permission) : this.has(QUEUES[key].permission));
  }
  get limited(): boolean { return this.allowed.some(key => partial(this.state.authority, QUEUES[key].permission)); }
  async #page(source: Source, base: string, body: Json, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + source.route, source.quotes ? {} : { limit: PAGE, ...body }, signal);
    const rows = source.quotes ? raw.work_orders : raw.items;
    check(isDataMode(raw.data_mode) && Array.isArray(rows) && rows.length <= (source.quotes ? ORDERS : PAGE) && (source.quotes || typeof raw.next_cursor === 'string'));
    const items = rows.map(record);
    check(items.every(v => isUuid(v[source.id])) && new Set(items.map(v => v[source.id])).size === items.length);
    return { items, more: source.quotes ? rows.length === ORDERS : raw.next_cursor !== '' };
  }
  async #queue(key: Queue, base: string, signal: AbortSignal): Promise<Pending> {
    const source: Source = QUEUES[key], me = this.state.authority!.organization.membershipId, account = this.state.authority!.accountId;
    try {
      if (source.held) {
        const [open, late] = [await this.#page(source, base, { state: 'OPEN' }, signal), await this.#page(source, base, { state: 'EXPIRED_UNRESOLVED' }, signal)];
        const items = [...open.items, ...late.items];
        return { key, failed: false, count: items.length, more: open.more || late.more, state: open.items.length ? 'OPEN' : late.items.length ? 'EXPIRED_UNRESOLVED' : 'OPEN',
          own: items.filter(v => v.own_item === true || v.author_membership_id === me || v.author_account_id === account).length };
      }
      const { items, more } = await this.#page(source, base, {}, signal);
      // An order without a chosen quote waits for the workshop, not for this member.
      const waiting = source.quotes ? items.filter(v => v.state === 'QUOTED' && v.quote_required !== true && v.selected_quote_cents !== undefined) : items;
      return { key, failed: false, count: waiting.length, more, state: '',
        own: source.quotes ? waiting.filter(v => v.requester_membership_id === me || v.selector_membership_id === me || v.approvals !== undefined && record(v.approvals).open_to_you === false).length : 0 };
    } catch (e) {
      if (signal.aborted || e instanceof ApiError && (e.kind === 'fresh' || e.kind === 'unauthenticated')) throw e;
      return { key, failed: true };
    }
  }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const queues = await Promise.all(this.allowed.map(key => this.#queue(key, base, signal)));
      const known = queues.filter(q => !q.failed), total = known.reduce((sum, q) => sum + q.count, 0), failed = queues.length - known.length;
      const exact = !failed && !known.some(q => q.more);
      const found = total === 0 ? '' : (exact ? '' : 'Pelo menos ') + total + (total === 1 ? ' registro aguarda' : ' registros aguardam') + ' decisão.';
      return { queues, checked: new Date().toISOString(), message: [found || (exact ? 'Nada aguarda decisão agora.' : ''),
        failed ? 'Não foi possível consultar ' + (failed === 1 ? 'uma das filas' : failed + ' filas') + '. Atualize para tentar novamente.' : ''].filter(Boolean).join(' ') };
    });
  }
}
