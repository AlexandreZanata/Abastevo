import { isDataMode, type Authority, isUuid, record, may } from './model.js';
import { check, day, instant, known, pending, positive, RESULT, REVIEW, ReviewQueue, STEP, validReason, type Decision } from './reviewqueue.js';

export const OPERATION = { IN_PROGRESS: 'Em andamento', PAUSED: 'Pausada', COMPLETED: 'Concluída', CANCELLED: 'Cancelada' };
export const MISSING = { NOT_FINISHED: 'viagem em andamento', READING_ABSENT: 'leitura ausente', DIFFERENT_SEGMENT: 'leituras de segmentos diferentes',
  DECREASING: 'leitura decrescente', CANCELLED: 'viagem cancelada' };
const METERS = { ODOMETER: 1_000_000_000_000, HOUR_METER: 3_600_000_000 };
const revision = (v: unknown): v is number => positive(v) && v <= 1_000_000;
const exact = (v: unknown): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,12})$/.test(v) && Number(v) <= METERS.ODOMETER;
function summary(v: Record<string, unknown>) {
  check(isUuid(v.trip_id) && isUuid(v.asset_id) && isUuid(v.driver_employee_id) && day(v.reporting_day) && known(REVIEW, v.review_state) && revision(v.revision));
  return { id: v.trip_id, asset: v.asset_id, driver: v.driver_employee_id, day: v.reporting_day, review: v.review_state, revision: v.revision };
}
function row(raw: unknown) {
  const v = record(raw);
  check(instant(v.submitted_at));
  return { ...summary(v), submitted: v.submitted_at };
}
export function usage(raw: unknown, rev: number) {
  const v = record(raw);
  check(v.revision === rev);
  if (v.status === 'MEASURED') {
    check(known(METERS, v.kind) && exact(v.distance) && Number(v.distance) <= METERS[v.kind] && v.reason === null);
    return { revision: rev, distance: v.distance, kind: v.kind, reason: null };
  }
  check(v.status === 'NOT_MEASURED' && known(MISSING, v.reason) && v.kind === null && v.distance === null);
  return { revision: rev, distance: null, kind: null, reason: v.reason };
}
function correction(raw: unknown) {
  if (raw === null) return null;
  const v = record(raw);
  check(isUuid(v.meter_id) && isUuid(v.reading_id) && isUuid(v.new_reading_id) && exact(v.from) && exact(v.to) && v.from !== v.to);
  return { from: v.from, to: v.to };
}
export function closure(raw: unknown) {
  if (raw === null) return null;
  const v = record(raw);
  check(isUuid(v.closer_membership_id) && validReason(v.reason) && validReason(v.missing_reading_reason) && instant(v.closed_at));
  return { reason: v.reason, missing: v.missing_reading_reason, at: v.closed_at };
}
// The review entries of a trip and its approved revision, zero without one.
export function entries(raw: unknown, last: number) {
  check(Array.isArray(raw));
  let effective = 0;
  const history = raw.map((item, index) => {
    const e = record(item);
    check(e.sequence === index + 1 && known(STEP, e.kind) && revision(e.revision) && e.revision <= last &&
      known(REVIEW, e.state) && instant(e.recorded_at) && isUuid(e.actor_membership_id) &&
      validReason(e.reason, ['REJECT', 'RETURN', 'AMEND'].includes(e.kind)) && e.state === (known(RESULT, e.kind) ? RESULT[e.kind] : 'SUBMITTED'));
    if (e.state === 'APPROVED') effective = e.revision;
    return { kind: e.kind, revision: e.revision, state: e.state, at: e.recorded_at, actor: e.actor_membership_id, reason: e.reason };
  });
  return { history, effective };
}
export function parseTrip(raw: unknown, id: string) {
  const v = record(raw), base = summary(v);
  check(isDataMode(v.data_mode) && base.id === id && known(OPERATION, v.operational_state) && instant(v.started_at) &&
    (v.finished_at === null || instant(v.finished_at)) && Array.isArray(v.amendments));
  const closed = closure(v.closure);
  check(!(closed && v.finished_at) && (v.operational_state === 'COMPLETED') === Boolean(closed || v.finished_at) &&
    (base.review === 'DRAFT' || v.operational_state === 'COMPLETED'));
  const { history, effective } = entries(v.history, base.revision);
  const last = history.at(-1);
  check((last?.state ?? 'DRAFT') === base.review && (last?.revision ?? 1) === base.revision && v.effective_revision === effective &&
    (effective === 0) === (v.effective_usage === null));
  const proposals = history.filter(e => e.kind === 'AMEND');
  check(proposals.length === v.amendments.length);
  const amendments = v.amendments.map((item, index) => {
    const a = record(item), entry = proposals[index];
    check(a.revision === entry.revision && a.reason === entry.reason && a.author_membership_id === entry.actor && revision(a.base_revision) &&
      a.base_revision < entry.revision && known(REVIEW, a.review_state) && instant(a.recorded_at) && ['AMEND', 'EDIT'].includes(String(a.intent)));
    const start = correction(a.start_reading), end = correction(a.end_reading);
    check(start || end);
    return { revision: entry.revision, review: a.review_state, usage: usage(a.usage, entry.revision), start, end };
  });
  return { ...base, history, amendments, closure: closed, started: v.started_at, finished: v.finished_at, operational: v.operational_state,
    effective: effective === 0 ? null : usage(v.effective_usage, effective) };
}
export type Trip = ReturnType<typeof parseTrip>;
export function canAmend(authority: Authority | null, trip: Trip): boolean {
  return Boolean(may(authority, 'meter.reading.correct') && trip.effective && !pending(trip.review));
}

// The text field accepts kilometres or decimal hours. Parse whole and
// fractional digits separately so no binary float is rounded into a reading.
export function reading(kind: string, input: string) {
  check(known(METERS, kind));
  const odometer = kind === 'ODOMETER', scale = odometer ? 3 : 2;
  const parts = /^(\d{1,10})(?:[,.](\d{1,3}))?$/.exec(input.trim());
  check(parts && (parts[2]?.length ?? 0) <= scale);
  const units = Number(parts[1] + (parts[2] ?? '').padEnd(scale, '0')) * (odometer ? 1 : 36);
  check(units <= METERS[kind]);
  return { kind, value: String(units) };
}

export class TripReviews extends ReviewQueue<ReturnType<typeof row>, Trip> {
  protected readonly permission = 'trip.trip.review';
  protected readonly resource = 'trips';
  protected parseRow = row;
  protected parseDetail = parseTrip;
  async decide(decision: Decision, reason: string): Promise<void> {
    const { detail } = this.state;
    if (this.locked || !detail || !pending(detail.review) || !known(RESULT, decision) || String(decision) === 'OPEN') return;
    if (!validReason(reason, decision !== 'APPROVE')) {
      this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return;
    }
    await this.send('review/decide', { decision, reason }, ack =>
      isDataMode(ack.data_mode) && ack.trip_id === detail.id && ack.revision === detail.revision && ack.decision === decision &&
        ack.reason === reason && ack.review_state === RESULT[decision] && instant(ack.recorded_at),
    'Decisão registrada no servidor.');
  }
  async amend(kind: string, start: string, end: string, reason: string): Promise<void> {
    const { authority, detail } = this.state;
    if (this.locked || !detail || !canAmend(authority, detail)) return;
    if (!validReason(reason)) { this.show({ message: 'Informe o motivo em uma linha de até 280 caracteres.' }); return; }
    const fields: Record<string, unknown> = { reason };
    try {
      check(start || end);
      if (start) fields.start_reading = reading(kind, start);
      if (end) fields.end_reading = reading(kind, end);
    } catch { this.show({ message: 'Confira a leitura inicial ou final e a unidade escolhida.' }); return; }
    await this.send('amendments/propose', fields, ack => isDataMode(ack.data_mode) && ack.trip_id === detail.id &&
      ack.revision === detail.revision + 1 && ack.review_state === 'SUBMITTED' && instant(ack.recorded_at) &&
      ack.intent === (detail.review === 'RETURNED' ? 'EDIT' : 'AMEND') &&
      ack.base_revision === (detail.review === 'RETURNED' ? detail.revision : detail.effective?.revision),
    'Correção enviada para análise. A revisão anterior continua em vigor até a aprovação.');
  }
}
