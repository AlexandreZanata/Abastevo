import { ApiError, type CompanyTransport } from './api.js';
import { expenseRow } from './expensereviews.js';
import { FleetApi } from './fleet.js';
import { fuelRow, tripPurchases } from './fuelreviews.js';
import { formatMeter, KINDS } from './meters.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known, positive, REVIEW, validReason } from './reviewqueue.js';
import { closure, entries, OPERATION, usage } from './tripreviews.js';

// B-BR-EMP-705: three texts, never one derived from another.
export const ANALYSIS = { ...REVIEW, DRAFT: 'Ainda não enviada para análise' };
export const ENDED = { FINISH: 'Encerrada pelo motorista', CLOSURE: 'Encerrada pela gestão', CANCELLATION: 'Cancelada' };
export const FACT = { START: 'Início da viagem', NOTE: 'Anotação', STOP: 'Parada', ARRIVAL: 'Chegada', DEPARTURE: 'Saída', INCIDENT: 'Ocorrência relatada', DAMAGE: 'Dano relatado',
  PAUSE: 'Pausa', RESUME: 'Retomada', CANCEL: 'Cancelamento', HANDOVER: 'Troca de responsável', CLOSURE: 'Encerramento pela gestão', FINISH: 'Fim da viagem' };
const REASONED = ['CANCEL', 'HANDOVER', 'CLOSURE'], READ = 'trip.trip.read';
const label = (v: unknown, limit: number): v is string => typeof v === 'string' && [...v].length <= limit;
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const person = (v: string) => v || 'Pessoa sem nome no cadastro';
export const received = (held: number, at = ''): string => 'Recebida pelo servidor' + (at && ' em ' + at) + (held === 0 ? '' : held === 1 ? ' · 1 registro desta viagem aguarda conferência' :
  ' · ' + held + ' registros desta viagem aguardam conferência');

function item(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.trip_id) && isUuid(v.asset_id) && isUuid(v.responsible_membership_id) && label(v.asset_label, 400) && v.asset_label && label(v.responsible_name, 200) &&
    instant(v.started_at) && day(v.reporting_day) && known(OPERATION, v.operational_state) && known(REVIEW, v.review_state) && count(v.held_records) &&
    (v.ended_at === null ? v.ended_by === null : instant(v.ended_at) && known(ENDED, v.ended_by)));
  const ended = known(ENDED, v.ended_by) ? v.ended_by : null;
  check(v.operational_state === 'CANCELLED' ? ended === 'CANCELLATION' : v.operational_state === 'COMPLETED' ? ended === 'FINISH' || ended === 'CLOSURE' : !ended);
  return { id: v.trip_id, assetId: v.asset_id, vehicle: v.asset_label, driver: person(v.responsible_name), started: v.started_at, ended: v.ended_at as string | null, by: ended, day: v.reporting_day,
    operation: v.operational_state, review: v.review_state, held: v.held_records };
}
function reading(raw: unknown) {
  const v = record(raw);
  check(typeof v.corrected === 'boolean' && (v.missing_reason === null || validReason(v.missing_reason)));
  if (v.value === null) return 'Ausente' + (v.missing_reason ? ' — ' + v.missing_reason : '');
  check(known(KINDS, v.kind) && typeof v.value === 'string' && /^(0|[1-9]\d{0,12})$/.test(v.value));
  return formatMeter(v.kind, v.value) + (v.corrected ? ' (corrigida e aprovada)' : '');
}
export function parseTripRecord(raw: unknown, id: string) {
  const v = record(raw), base = item(v);
  check(isDataMode(v.data_mode) && base.id === id && positive(v.revision) && positive(v.operational_revision) && instant(v.received_at) &&
    Array.isArray(v.handovers) && Array.isArray(v.timeline) && v.timeline.length > 0 && v.timeline.length <= 150 && typeof v.timeline_truncated === 'boolean');
  const { history, effective } = entries(v.history, v.revision);
  check((history.at(-1)?.state ?? 'DRAFT') === base.review && v.effective_revision === effective);
  const closed = closure(v.closure);
  check(Boolean(closed) === (base.by === 'CLOSURE'));
  const handovers = v.handovers.map(raw => {
    const h = record(raw);
    check(instant(h.handed_over_at) && label(h.from_name, 200) && label(h.to_name, 200) && validReason(h.reason));
    return { at: h.handed_over_at, who: 'De ' + person(h.from_name) + ' para ' + person(h.to_name) };
  });
  const timeline = v.timeline.map(raw => {
    const f = record(raw);
    check(known(FACT, f.fact_type) && instant(f.at) && instant(f.received_at) && (f.reason === null || validReason(f.reason) && REASONED.includes(f.fact_type)));
    return { kind: f.fact_type, at: f.at, received: f.received_at, reason: f.reason ?? '',
      who: f.fact_type === 'HANDOVER' ? handovers.find(h => h.at === f.at)?.who ?? '' : '' };
  });
  // BR-FLEET-033. An earlier server does not answer the equipment.
  const implementIds = v.implement_ids ?? [];
  check(Array.isArray(implementIds) && implementIds.every(isUuid) && new Set(implementIds).size === implementIds.length && !implementIds.includes(base.assetId));
  return { ...base, revision: v.revision, received: v.received_at, implementIds: implementIds as string[], start: reading(v.start_reading),
    final: v.final_reading === null ? closed ? 'Ausente — ' + closed.missing : base.ended ? 'Sem leitura final' : 'A viagem ainda está aberta' : reading(v.final_reading),
    usage: usage(v.usage, effective || v.revision), approved: effective > 0, closed, history, timeline, truncated: v.timeline_truncated };
}
export type Trip = ReturnType<typeof item>;
export type TripRecord = ReturnType<typeof parseTripRecord>;

// A stop, note or missing upload is not evidence of a pause. Never infer
// driving hours from the time outside of explicitly recorded pauses.
export function pauseTimeline(trip: TripRecord) {
  if (trip.operation !== 'COMPLETED' || !trip.ended || trip.held || trip.truncated) return null;
  const start = Date.parse(trip.started), end = Date.parse(trip.ended);
  const first = trip.timeline[0], last = trip.timeline.at(-1);
  if (first?.kind !== 'START' || !last || last.kind !== trip.by || Date.parse(first.at) !== start || Date.parse(last.at) !== end || end < start) return null;
  const segments: { from: string; to: string }[] = [];
  let from = '', paused = 0, previous = start;
  for (const f of trip.timeline.slice(1, -1)) {
    const at = Date.parse(f.at);
    if (at < previous || at > end || ['START', 'CANCEL', 'CLOSURE', 'FINISH'].includes(f.kind)) return null;
    previous = at;
    if (f.kind === 'PAUSE') {
      if (from) return null;
      from = f.at;
    }
    if (f.kind === 'RESUME') {
      if (!from) return null;
      paused += at - Date.parse(from);
      segments.push({ from, to: f.at }); from = '';
    }
  }
  return from ? null : { elapsed: end - start, paused, segments };
}

// Compare each next start with the latest recorded end so nested trips
// cannot mask an overlap. An open trip has no end to compare against.
export function turnarounds(items: Trip[], minutes: number) {
  const latest = new Map<string, Trip>(), hits: { previous: Trip; next: Trip; gap: number }[] = [];
  const sorted = items.filter(t => t.operation !== 'CANCELLED' && (!t.ended || Date.parse(t.ended) >= Date.parse(t.started)))
    .sort((a, b) => Date.parse(a.started) - Date.parse(b.started));
  for (const next of sorted) {
    const previous = latest.get(next.assetId);
    if (previous?.ended) {
      const gap = Date.parse(next.started) - Date.parse(previous.ended);
      if (gap < minutes * 60_000) hits.push({ previous, next, gap });
    }
    if (next.ended && (!previous?.ended || Date.parse(next.ended) >= Date.parse(previous.ended))) latest.set(next.assetId, next);
  }
  return hits;
}

type Costs<T> = { state: 'denied' | 'failed' } | { state: 'ready'; items: T[]; more: boolean; purchases?: ReturnType<typeof tripPurchases> };
export interface Filter { operation: string; review: string; from: string; to: string; search: string }
export const EVERY: Filter = { operation: '', review: '', from: '', to: '', search: '' };
interface State {
  items: Trip[]; cursor: string; filter: Filter; trip: TripRecord | null; implements: string[];
  fuels: Costs<ReturnType<typeof fuelRow>>; expenses: Costs<ReturnType<typeof expenseRow>>;
}
const initial = (): State => ({ items: [], cursor: '', filter: EVERY, trip: null, implements: [], fuels: { state: 'denied' }, expenses: { state: 'denied' } });

export class TripList extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: TripList['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [READ], initial);
  }
  // A lost answer keeps the list and the filters; a refusal removes the records.
  protected kept(error: ApiError): Partial<State> {
    const { items, cursor, filter } = this.state;
    return error.kind === 'denied' || error.kind === 'conflict' ? { filter } : { items, cursor, filter };
  }
  async list(filter: Filter = EVERY, append = false) {
    const { items } = this.state, cursor = append ? this.state.cursor : '';
    if (this.locked || append && !cursor) return;
    const wanted = append ? this.state.filter : { ...filter, search: filter.search.trim() }, { operation, review, from, to, search } = wanted;
    if (operation && !known(OPERATION, operation) || review && !known(ANALYSIS, review) || from && !day(from) || to && !day(to) || from && to && from > to) {
      this.message('Confira o período. O primeiro dia não pode ser depois do último.'); return;
    }
    if ([...search].length > 80 || /\p{Cc}/u.test(search)) { this.message('Use até 80 caracteres na busca.'); return; }
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'trips/list', { limit: 20, ...(cursor && { cursor }), ...(operation && { operational_state: operation }),
        ...(review && { review_state: review }), ...(from && { from_day: from }), ...(to && { to_day: to }), ...(search && { search }) }, signal);
      check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && label(raw.next_cursor, 8192) &&
        (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
      const page = raw.items.map(item), rows = [...(append ? items : []), ...page];
      check(new Set(rows.map(v => v.id)).size === rows.length && page.every(v => (!operation || v.operation === operation) && (!review || v.review === review) &&
        (!from || v.day >= from) && (!to || v.day <= to)));
      return { items: rows, cursor: raw.next_cursor, filter: wanted, trip: null,
        message: rows.length ? 'Viagens consultadas. Da mais recente para a mais antiga.' : 'Nenhuma viagem encontrada com estes filtros.' };
    });
  }
  // B-BR-EMP-707: the costs keep the permission of their own review section. A
  // refused or late cost list never hides the trip.
  async #costs<T extends { id: string }>(permission: string, route: string, parse: (raw: unknown) => T, trip: string, signal: AbortSignal): Promise<Costs<T>> {
    if (!this.has(permission)) return { state: 'denied' };
    try {
      const raw = await this.api.privatePost(route, { limit: 20, history: true, trip_id: trip }, signal);
      check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && label(raw.next_cursor, 8192));
      const items = raw.items.map(v => parse(v));
      check(new Set(items.map(v => v.id)).size === items.length);
      const purchases = permission === 'fuel.fueling.review' && raw.trip_purchases !== undefined
        ? tripPurchases(raw.trip_purchases) : undefined;
      return { state: 'ready', items, more: raw.next_cursor !== '', ...(purchases && { purchases }) };
    } catch (e) {
      if (e instanceof ApiError && (e.kind === 'fresh' || e.kind === 'unauthenticated')) throw e;
      return { state: 'failed' };
    }
  }
  // The trip names only identifiers. Each equipment is read with this person's
  // own access, so one of another unit stays a reference.
  async #equipment(ids: string[], signal: AbortSignal): Promise<string[]> {
    const source = new FleetApi(this.api), org = this.state.authority!.organization.id;
    return Promise.all(ids.map(async (id, i) => {
      if (i < 10 && this.has('fleet.asset.read')) {
        try { return (await source.detail(org, id, signal)).name; }
        catch (e) { if (!(e instanceof ApiError) || e.kind === 'fresh' || e.kind === 'unauthenticated') throw e; }
      }
      return 'Referência ' + id.slice(-8);
    }));
  }
  async open(id: string) {
    if (this.locked || !this.state.items.some(v => v.id === id)) return;
    await this.run(async (base, signal) => {
      const trip = parseTripRecord(await this.api.privatePost(base + 'trips/' + id + '/read', {}, signal), id);
      const [equipment, fuels, expenses] = await Promise.all([this.#equipment(trip.implementIds, signal), this.#costs('fuel.fueling.review', base + 'fuelings/review/list', fuelRow, id, signal),
        this.#costs('exp.expense.review', base + 'expenses/review/list', expenseRow, id, signal)]);
      // The list repeats what the trip says now.
      return { trip, implements: equipment, fuels, expenses, message: '', items: this.state.items.map(v => v.id === id ? { ...v, assetId: trip.assetId, vehicle: trip.vehicle, started: trip.started, operation: trip.operation, review: trip.review, held: trip.held, ended: trip.ended, by: trip.by } : v) };
    });
  }
}
