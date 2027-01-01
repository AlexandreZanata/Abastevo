import { type ApiError, type CompanyTransport } from './api.js';
import { CATEGORIES } from './expensereviews.js';
import { money, product, PRODUCTS, quantity } from './format.js';
import { FILL, PAYER, PAYMENT } from './fuelreviews.js';
import { HELD, resolution, undecided } from './heldreadings.js';
import { formatMeter, KINDS } from './meters.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';

export const QUEUES = {
  FUELING: { label: 'Abastecimentos', route: 'sync/reviews/fuelings/', permission: 'fuel.fueling.review' },
  EXPENSE: { label: 'Despesas avulsas', route: 'sync/reviews/expenses/', permission: 'exp.expense.review' },
} as const;
export type Queue = keyof typeof QUEUES;
export const FACTS = { 'fueling.submit': 'Abastecimento', 'fueling.correct': 'Correção de abastecimento', 'fueling.cancel': 'Cancelamento de abastecimento', 'expense.submit': 'Despesa avulsa' };
export const REASONS = { ACCESS_ENDED_BEFORE_RECEIPT: 'O acesso da pessoa terminou antes do envio', PERMISSION_CHANGED: 'O acesso da pessoa ao veículo mudou',
  ASSET_UNAVAILABLE: 'O veículo já tinha sido baixado ou estava na oficina', ORG_SUSPENDED_GRACE: 'A empresa estava suspensa', PLAN_CHANGED: 'O plano da empresa mudou',
  ORPHAN_REFERENCE: 'A viagem informada não foi encontrada', STALE_REVISION: 'O abastecimento mudou antes do envio', PERIOD_LOCKED: 'O período financeiro estava fechado' };
export const BLOCKED = { HELD_CHANGE: 'Uma correção ou um cancelamento retido não pode ser aplicado depois. Recuse com um motivo; o original continua no histórico.',
  IDENTITY_TAKEN: 'Este registro já existe na empresa. Recuse para não contar o custo duas vezes.',
  READING_DOES_NOT_FIT: 'A leitura não cabe mais no medidor do veículo. Recuse com um motivo e peça um novo registro.',
  ASSET_IN_DRAFT: 'O veículo ainda não foi ativado. Ative o veículo antes de aceitar ou recuse com um motivo.' };
const text = (v: unknown): v is string | null => v === null || validReason(v);
const amount = (v: unknown): v is string | null => v === null || typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v);
const option = <T extends object>(options: T, v: unknown) => { check(v === null || known(options, v)); return v === null ? '' : options[v as keyof T] as string; };
function person(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.employee_id) && typeof v.display_name === 'string' && v.display_name.length <= 200);
  return v.display_name || 'Pessoa sem nome no cadastro';
}
export function parseHeldCost(raw: unknown, queue: Queue) {
  const v = record(raw), c = record(v.cost);
  check(isUuid(v.review_item_id) && isUuid(v.operation_id) && typeof v.payload_digest === 'string' && /^sha256:[a-f0-9]{64}$/.test(v.payload_digest) &&
    known(FACTS, v.operation_type) && v.operation_type.startsWith(queue.toLowerCase() + '.') && known(REASONS, v.code) && known(HELD, v.state) &&
    instant(v.occurred_at) && instant(v.received_at) && instant(v.expires_at) && Date.parse(v.received_at) < Date.parse(v.expires_at) &&
    isUuid(v.asset_id) && typeof v.asset_label === 'string' && v.asset_label !== '' && typeof v.own_item === 'boolean' &&
    (v.blocked_reason === null || known(BLOCKED, v.blocked_reason)));
  check(isUuid(c.entity_id) && amount(c.quantity_milli) && amount(c.paid_centavos) && amount(c.company_centavos) && text(c.place_name) &&
    text(c.missing_reading_reason) && text(c.reason) && (c.unit === null || typeof c.unit === 'string') && (c.product === null || known(PRODUCTS, c.product)) &&
    (c.expected_revision === null || positive(c.expected_revision)));
  const reading = c.reading === null ? null : record(c.reading), trip = v.trip === null ? null : record(v.trip);
  check(!reading || known(KINDS, reading.kind) && typeof reading.value === 'string' && /^(0|[1-9]\d{0,12})$/.test(reading.value));
  check(!trip || isUuid(trip.trip_id) && typeof trip.linkable === 'boolean');
  const change = v.operation_type === 'fueling.correct' || v.operation_type === 'fueling.cancel';
  check(change === (v.blocked_reason === 'HELD_CHANGE') && (change || c.paid_centavos !== null && (queue === 'EXPENSE' || c.quantity_milli !== null && c.product !== null)));
  const key = { id: v.review_item_id, operation: v.operation_id, digest: v.payload_digest };
  const answer = v.resolution === null ? null : resolution(v.resolution, key);
  check(answer ? v.revision === 2 && v.state === 'RESOLVED_' + answer.outcome : v.revision === 1 && (v.state === 'OPEN' || v.state === 'EXPIRED_UNRESOLVED'));
  return { ...key, kind: v.operation_type, code: v.code, state: v.state, at: v.occurred_at, received: v.received_at, expires: v.expires_at,
    vehicle: v.asset_label, author: person(v.author), responsible: v.responsible === null ? '' : person(v.responsible), own: v.own_item, blocked: v.blocked_reason,
    what: c.category === null ? c.product === null ? '' : product(c.product) : option(CATEGORIES, c.category),
    quantity: c.quantity_milli === null ? '' : quantity(c.quantity_milli, c.unit ?? ''), paid: c.paid_centavos === null ? '' : money(c.paid_centavos),
    company: c.company_centavos === null || c.company_centavos === c.paid_centavos ? '' : money(c.company_centavos),
    fill: option(FILL, c.fill), payer: option(PAYER, c.payer), payment: option(PAYMENT, c.payment_method), place: c.place_name, missing: c.missing_reading_reason, note: c.reason,
    reading: reading && known(KINDS, reading.kind) ? formatMeter(reading.kind, String(reading.value)) : '',
    trip: trip ? trip.linkable === true ? 'Será vinculado à viagem informada' : 'A viagem informada não existe para esta pessoa e veículo. O custo fica sem viagem.' : '', resolution: answer };
}
export type HeldCost = ReturnType<typeof parseHeldCost>;
interface State { queue: Queue; items: HeldCost[]; cursor: string; filter: string; item: HeldCost | null }
const initial = (): State => ({ queue: 'FUELING', items: [], cursor: '', filter: 'OPEN', item: null });

export class HeldCosts extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: HeldCosts['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, Object.values(QUEUES).map(v => v.permission), initial);
  }
  // Each queue keeps the review permission of the record it would create.
  get queues(): Queue[] { return (Object.keys(QUEUES) as Queue[]).filter(q => this.has(QUEUES[q].permission)); }
  acceptable(item: HeldCost): boolean { return !item.blocked; }
  decidable(item: HeldCost): boolean { return this.active && undecided(item.state) && !item.own; }
  protected refused(error: ApiError): string {
    if (error.kind === 'conflict' && error.code !== 'SELF_APPROVAL' && error.code !== 'PERIOD_LOCKED') return 'O servidor não registrou a decisão. O registro ou o veículo mudou. Consulte novamente.';
    return super.refused(error);
  }
  async #read(base: string, signal: AbortSignal, queue: Queue, filter: string, cursor = ''): Promise<Partial<State>> {
    const raw = await this.api.privatePost(base + QUEUES[queue].route + 'list', { limit: 20, ...(filter && { state: filter }), ...(cursor && { cursor }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' &&
      raw.next_cursor.length <= 2048 && (!raw.next_cursor || raw.next_cursor !== cursor));
    const rows = [...(cursor ? this.state.items : []), ...raw.items.map(v => parseHeldCost(v, queue))];
    check(new Set(rows.map(v => v.id)).size === rows.length && (!filter || rows.every(v => v.state === filter)));
    return { queue, items: rows, cursor: raw.next_cursor, filter, item: null };
  }
  async list(queue: Queue, filter = 'OPEN', append = false) {
    const { cursor } = this.state;
    if (this.locked || !this.queues.includes(queue) || filter && !known(HELD, filter) || append && (!cursor || filter !== this.state.filter || queue !== this.state.queue)) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, signal, queue, filter, append ? cursor : '');
      return { ...page, message: page.items!.length ? 'Registros consultados.' : 'Nenhum registro nesta situação.' };
    });
  }
  async open(id: string) {
    const { items, queue } = this.state, listed = items.find(v => v.id === id);
    if (this.locked || !listed) return;
    await this.run(async (base, signal) => {
      const item = parseHeldCost(await this.api.privatePost(base + QUEUES[queue].route + id + '/read', {}, signal), queue);
      check(item.id === id && item.operation === listed.operation && item.digest === listed.digest);
      return { item, items: items.map(v => v.id === id ? item : v), message: item.own ? 'Outra pessoa deve analisar seu registro.' : '' };
    });
  }
  async resolve(decision: 'ACCEPT' | 'REFUSE', reason: string) {
    const { item, filter, queue } = this.state;
    if (this.locked || !item || !this.decidable(item) || decision === 'ACCEPT' && !this.acceptable(item)) return;
    if (!validReason(reason, decision === 'REFUSE')) { this.message('Para recusar, informe o motivo com até 280 caracteres.'); return; }
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), revision: 1, decision, reason };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + QUEUES[queue].route + item.id + '/resolve', body, signal), answer = resolution(ack.resolution, item);
      check(isDataMode(ack.data_mode) && typeof ack.replayed === 'boolean' && answer.id === body.operation_id && answer.reason === reason &&
        answer.outcome === (decision === 'ACCEPT' ? 'ACCEPTED' : 'REFUSED'));
      received(); check(!signal.aborted);
      return { ...await this.#read(base, signal, queue, filter), message: decision === 'ACCEPT' ?
        'Registro aceito. Ele ainda precisa da aprovação normal em ' + (queue === 'FUELING' ? 'Revisão de abastecimentos.' : 'Despesas avulsas.') :
        'Recusa registrada. Nenhum custo foi criado.' };
    }, true);
  }
}
