import { type ApiError, type CompanyTransport } from './api.js';
import { HELD, resolution, undecided } from './heldreadings.js';
import { formatMeter, KINDS } from './meters.js';
import { isDataMode, type Authority, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, labels, validReason } from './reviewqueue.js';

export const FACTS = { 'trip.start': 'Início de viagem', 'trip.finish': 'Encerramento de viagem', 'trip.event.record': 'Ocorrência da viagem', 'trip.submit': 'Envio para análise',
  'trip.pause': 'Pausa', 'trip.resume': 'Retomada', 'trip.cancel': 'Cancelamento' };
export const REASONS = { ASSET_BUSY: 'O veículo já estava em outra viagem', ASSET_UNAVAILABLE: 'O veículo não estava disponível',
  PERMISSION_CHANGED: 'O acesso do motorista mudou', TRIP_ALREADY_CLOSED: 'A viagem já estava encerrada', ORPHAN_REFERENCE: 'A missão ou o checklist da viagem não foi encontrado',
  ACCESS_ENDED_BEFORE_RECEIPT: 'O acesso do motorista terminou antes do envio', STALE_REVISION: 'A viagem mudou antes do recebimento' };
export const TRIP_STATE = { IN_PROGRESS: 'Em andamento', PAUSED: 'Pausada', COMPLETED: 'Encerrada', CANCELLED: 'Cancelada' };
const ROOT = 'sync/reviews/trips/', REVIEW = 'trip.trip.review';
const text = (v: unknown): v is string | null => v === null || validReason(v);

function conflicting(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.trip_id) && known(TRIP_STATE, v.operational_state) && instant(v.started_at) && (v.finished_at === null || instant(v.finished_at)));
  return { id: v.trip_id, state: v.operational_state, started: v.started_at, finished: v.finished_at };
}
export function parseHeldTrip(raw: unknown, authority: Authority) {
  const v = record(raw), fact = record(v.fact);
  check(isUuid(v.review_item_id) && isUuid(v.operation_id) && typeof v.payload_digest === 'string' && /^sha256:[a-f0-9]{64}$/.test(v.payload_digest) &&
    isUuid(v.author_account_id) && isUuid(v.author_membership_id) && isUuid(v.author_employee_id) && instant(v.received_at) && instant(v.expires_at) &&
    Date.parse(v.received_at) < Date.parse(v.expires_at) && known(FACTS, v.operation_type) && known(REASONS, v.code) && known(HELD, v.state) &&
    isUuid(fact.trip_id) && instant(fact.occurred_at) && Array.isArray(v.conflicting_trips));
  const start = v.operation_type === 'trip.start';
  check(start ? isUuid(fact.asset_id) && isUuid(fact.driver_employee_id) : fact.asset_id === null && fact.driver_employee_id === null);
  const reading = fact.reading === null ? null : record(fact.reading);
  check(text(fact.missing_reading_reason) && (!reading || known(KINDS, reading.kind) && typeof reading.value === 'string' && /^(0|[1-9]\d{0,12})$/.test(reading.value)));
  const event = fact.event === null ? null : record(fact.event), step = fact.transition === null ? null : record(fact.transition);
  const note = event?.text ?? step?.reason ?? null;
  check(text(note));
  const key = { id: v.review_item_id, operation: v.operation_id, digest: v.payload_digest };
  const answer = v.resolution === null ? null : resolution(v.resolution, key);
  check(answer ? v.revision === 2 && v.state === 'RESOLVED_' + answer.outcome : v.revision === 1 && (v.state === 'OPEN' || v.state === 'EXPIRED_UNRESOLVED'));
  // Enrollment and account identifiers are checked, never kept.
  return { ...key, kind: v.operation_type, code: v.code, state: v.state, trip: fact.trip_id, at: fact.occurred_at, received: v.received_at, expires: v.expires_at,
    asset: start ? fact.asset_id as string : '', driver: v.author_employee_id, missing: fact.missing_reading_reason, note,
    reading: reading && known(KINDS, reading.kind) ? formatMeter(reading.kind, String(reading.value)) : '',
    own: v.author_account_id === authority.accountId || v.author_membership_id === authority.organization.membershipId,
    trips: v.conflicting_trips.map(conflicting), resolution: answer };
}
export type HeldTrip = ReturnType<typeof parseHeldTrip>;
interface State { items: HeldTrip[]; cursor: string; filter: string; item: HeldTrip | null; vehicle: string; author: string }
const initial = (): State => ({ items: [], cursor: '', filter: 'OPEN', item: null, vehicle: '', author: '' });

export class HeldTrips extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: HeldTrips['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [REVIEW], initial);
  }
  // Only a held start can create its trip. Any other held fact is kept for
  // history and can only be refused with a reason.
  acceptable(item: HeldTrip): boolean { return item.kind === 'trip.start'; }
  decidable(item: HeldTrip): boolean { return this.active && undecided(item.state) && !item.own; }
  protected refused(error: ApiError): string {
    if (error.kind === 'conflict' && error.code !== 'SELF_APPROVAL' && error.code !== 'PERIOD_LOCKED') {
      return 'O servidor não registrou a decisão. O registro mudou ou o veículo tem outra viagem no mesmo período. Consulte novamente.';
    }
    return super.refused(error);
  }
  async #read(base: string, signal: AbortSignal, filter: string, cursor = ''): Promise<Partial<State>> {
    const { authority, items } = this.state;
    const raw = await this.api.privatePost(base + ROOT + 'list', { limit: 20, ...(filter && { state: filter }), ...(cursor && { cursor }) }, signal);
    check(authority && isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' &&
      raw.next_cursor.length <= 2048 && (!raw.next_cursor || raw.next_cursor !== cursor));
    const rows = [...(cursor ? items : []), ...raw.items.map(v => parseHeldTrip(v, authority))];
    check(new Set(rows.map(v => v.id)).size === rows.length && (!filter || rows.every(v => v.state === filter)));
    return { items: rows, cursor: raw.next_cursor, filter, item: null, vehicle: '', author: '' };
  }
  async list(filter = 'OPEN', append = false) {
    const { cursor } = this.state;
    if (this.locked || filter && !known(HELD, filter) || append && (!cursor || filter !== this.state.filter)) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, signal, filter, append ? cursor : '');
      return { ...page, message: page.items!.length ? 'Registros consultados.' : 'Nenhum registro nesta situação.' };
    });
  }
  async open(id: string) {
    const { authority, items } = this.state, listed = items.find(v => v.id === id);
    if (this.locked || !authority || !listed) return;
    await this.run(async (base, signal) => {
      const item = parseHeldTrip(await this.api.privatePost(base + ROOT + id + '/read', {}, signal), authority);
      check(item.id === id && item.operation === listed.operation && item.digest === listed.digest && item.trip === listed.trip);
      const names = await labels(this.api, authority, item, signal);
      return { item, items: items.map(v => v.id === id ? item : v), vehicle: names.vehicle, author: names.driver, message: item.own ? 'Outra pessoa deve analisar seu registro.' : '' };
    });
  }
  async resolve(decision: 'ACCEPT' | 'REFUSE', reason: string) {
    const { item, filter } = this.state;
    if (this.locked || !item || !this.decidable(item) || decision === 'ACCEPT' && !this.acceptable(item)) return;
    if (!validReason(reason, decision === 'REFUSE')) { this.message('Para recusar, informe o motivo com até 280 caracteres.'); return; }
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), revision: 1, decision, reason };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + item.id + '/resolve', body, signal), answer = resolution(ack.resolution, item);
      check(isDataMode(ack.data_mode) && typeof ack.replayed === 'boolean' && answer.id === body.operation_id && answer.reason === reason &&
        answer.outcome === (decision === 'ACCEPT' ? 'ACCEPTED' : 'REFUSED'));
      received(); check(!signal.aborted);
      return { ...await this.#read(base, signal, filter), message: decision === 'ACCEPT' ? 'Início aceito. A viagem foi criada com o horário do aparelho.' :
        'Recusa registrada. O motorista verá o motivo na próxima sincronização.' };
    }, true);
  }
}
