import { type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known } from './reviewqueue.js';

// Fixed copy of what kept a figure from existing (BR-FUEL-028..036).
export const REASON = {
  PENDING_REVIEW: 'há abastecimento aguardando revisão',
  DECLARED_GAP: 'um abastecimento recusado entrou no tanque',
  READING_MISSING: 'há abastecimento sem leitura do medidor',
  READING_SUSPECT: 'há leitura do medidor em dúvida',
  READING_ORDER: 'as leituras do medidor não avançam',
  METER_CHANGED: 'o medidor foi trocado',
  MIXED_PRODUCTS: 'houve mais de um combustível no mesmo tanque',
  PRODUCT_NOT_ACCEPTED: 'há combustível que o tanque cadastrado não aceita',
  SHARED_USAGE: 'o cadastro tem tanques ou fontes de energia diferentes',
  CNG_METHOD_UNSUPPORTED: 'o cálculo ainda não atende GNV',
  METHOD_UNSUPPORTED: 'o cálculo ainda não atende esta unidade',
  NO_FULL_TANK: 'nenhum abastecimento completou o tanque',
  TANK_GROUP_NOT_ANCHORED: 'nem todos os tanques do veículo ficaram cheios com a mesma leitura',
  IMPORTED_MIX: 'o intervalo mistura abastecimento registrado e histórico importado',
  IMPORTED_ORDER: 'há mais de um abastecimento no mesmo dia, e a planilha não diz a ordem',
};
type Reason = keyof typeof REASON;
type Basis = 'DISTANCE' | 'HOURS';
const LIMIT = 50, SPANS = 100, MONTHS = 36, ID = 'kpi.dashboard.read', VERSION = 'fuel-consumption-v1';
const amount = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const named = (v: unknown): v is string => typeof v === 'string' && v.trim() !== '';
const flag = (v: unknown): v is true | undefined => v === undefined || v === true;
const date = (v: unknown): v is string | undefined => v === undefined || day(v);
const basis = (v: unknown): v is Basis => v === 'DISTANCE' || v === 'HOURS';

// A figure is complete or absent. A partial one is refused, never shown.
function figures(v: Record<string, unknown>, measured: boolean) {
  check(basis(v.basis) && named(v.product) && amount(v.usage) && amount(v.quantity_milli) && amount(v.cost_centavos) &&
    (measured ? v.usage > 0 && v.quantity_milli > 0 : v.usage === 0 && v.quantity_milli === 0 && v.cost_centavos === 0));
  return { basis: v.basis, product: v.product, usage: v.usage, quantity: v.quantity_milli, cost: v.cost_centavos };
}
function parseVehicle(raw: unknown) {
  const v = record(raw), waiting = record(v.waiting);
  check(isUuid(v.asset_id) && named(v.name) && typeof v.identifier === 'string' && Array.isArray(v.totals) && amount(waiting.fuelings) &&
    (waiting.since === undefined || instant(waiting.since)) && date(waiting.since_day) && (waiting.since !== undefined || waiting.since_day === undefined) && (waiting.reason === undefined || known(REASON, waiting.reason)) &&
    (waiting.since !== undefined || waiting.reason !== undefined || waiting.fuelings === 0) && (waiting.reason_detail === undefined || named(waiting.reason_detail)));
  // A precise cause that this panel does not know leaves the reason as it is.
  const reason: Reason | '' = known(REASON, waiting.reason_detail) ? waiting.reason_detail : waiting.reason ?? '';
  const totals = v.totals.map(value => {
    const t = record(value);
    check(amount(t.spans) && amount(t.insufficient) && t.spans + t.insufficient > 0 && flag(t.imported));
    return { ...figures(t, t.spans > 0), spans: t.spans, insufficient: t.insufficient, imported: !!t.imported };
  });
  return { id: v.asset_id, name: v.name, identifier: v.identifier, totals,
    waiting: { since: waiting.since ?? '', sinceDay: waiting.since_day ?? '', fuelings: waiting.fuelings, reason } };
}
function parseAllocation(raw: unknown, tripRequired: boolean) {
  const v = record(raw);
  check(typeof v.label === 'string' && (v.status === 'ALLOCATED' || v.status === 'INSUFFICIENT_DATA') && amount(v.usage) && amount(v.quantity_milli) && amount(v.cost_centavos));
  if (tripRequired) check(isUuid(v.trip_id));
  else check(v.trip_id === undefined && v.status === 'ALLOCATED');
  if (v.status === 'ALLOCATED') {
    check(v.label === 'alocado' && v.reason === undefined);
    return { tripId: v.trip_id as string | undefined, label: v.label, status: v.status, reason: '' as Reason | '', usage: v.usage, quantity: v.quantity_milli, cost: v.cost_centavos };
  }
  check(v.label === '' && known(REASON, v.reason) && v.usage === 0 && v.quantity_milli === 0 && v.cost_centavos === 0);
  return { tripId: v.trip_id as string, label: v.label, status: v.status, reason: v.reason as Reason, usage: v.usage, quantity: v.quantity_milli, cost: v.cost_centavos };
}
function parseSpan(raw: unknown) {
  const v = record(raw);
  // What closed the span is a fueling record or a line of a batch, never both.
  check(instant(v.opened_at) && instant(v.closed_at) && flag(v.imported) && date(v.opened_day) && date(v.closed_day) && (v.closed_by_import_id === undefined
    ? isUuid(v.closed_by_fueling_id) && v.closed_by_line === undefined && v.closed_day === undefined
    : isUuid(v.closed_by_import_id) && amount(v.closed_by_line) && v.closed_by_fueling_id === undefined && v.imported) && (v.opened_day === undefined || v.imported) && amount(v.opening_reading) && amount(v.closing_reading) &&
    amount(v.fuelings) && v.fuelings > 0 && (v.reason === undefined || known(REASON, v.reason)) &&
    (v.trip_allocations === undefined || Array.isArray(v.trip_allocations)) && (v.trip_allocations === undefined || v.trip_allocations.length <= 100));
  const reason: Reason | '' = v.reason ?? '';
  const figure = figures(v, !reason);
  check(reason || v.closing_reading - v.opening_reading === figure.usage);
  const allocations = (v.trip_allocations ?? []).map(item => parseAllocation(item, true));
  const unassigned = v.unassigned_allocation === undefined ? undefined : parseAllocation(v.unassigned_allocation, false);
  if (reason) check(allocations.every(a => a.status === 'INSUFFICIENT_DATA') && unassigned === undefined);
  else check(allocations.every(a => reason === '' && (a.status === 'ALLOCATED' || a.reason === 'READING_MISSING' || a.reason === 'METHOD_UNSUPPORTED')));
  return { ...figure, imported: !!v.imported, opened: v.opened_at, closed: v.closed_at, openedDay: v.opened_day ?? '', closedDay: v.closed_day ?? '', from: v.opening_reading, to: v.closing_reading,
    fuelings: v.fuelings, reason, allocations, unassigned };
}
// Approved records and imported history are two amounts and are never added.
function parseMonth(raw: unknown) {
  const v = record(raw);
  check(typeof v.month === 'string' && day(v.month + '-01') && amount(v.approved_centavos) && amount(v.approved_fuelings) && amount(v.imported_centavos) && amount(v.imported_fuelings) &&
    v.approved_fuelings + v.imported_fuelings > 0 && (v.approved_fuelings > 0 || v.approved_centavos === 0) && (v.imported_fuelings > 0 || v.imported_centavos === 0));
  return { month: v.month, approved: v.approved_centavos, approvedCount: v.approved_fuelings, imported: v.imported_centavos, importedCount: v.imported_fuelings };
}
export type Month = ReturnType<typeof parseMonth>;
export type Vehicle = ReturnType<typeof parseVehicle>;
export type Span = ReturnType<typeof parseSpan>;

interface Period { start: string; end: string }
interface State { vehicles: Vehicle[]; cursor: string; period: Period; opened: string; spans: Span[]; months: Month[]; older: boolean }
const initial = (): State => ({ vehicles: [], cursor: '', period: { start: '', end: '' }, opened: '', spans: [], months: [], older: false });

export class Consumption extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Consumption['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [ID], initial);
  }
  async #read(base: string, period: Period, signal: AbortSignal, more: Record<string, string>) {
    const raw = await this.api.privatePost(base + 'intelligence/consumption/read',
      { ...(period.start && { period_start: period.start }), ...(period.end && { period_end: period.end }), ...more }, signal);
    const v = record(raw.consumption);
    check(isDataMode(raw.data_mode) && v.method_version === VERSION && Array.isArray(v.vehicles) && v.vehicles.length <= LIMIT &&
      Array.isArray(v.spans) && v.spans.length <= SPANS && (v.next_cursor === null || isUuid(v.next_cursor) && v.vehicles.length > 0) &&
      Array.isArray(v.months) && v.months.length <= MONTHS && typeof v.older_months === 'boolean');
    const months = v.months.map(parseMonth);
    check(months.every((m, i) => !i || m.month < months[i - 1].month));
    return { vehicles: v.vehicles.map(parseVehicle), spans: v.spans.map(parseSpan), cursor: v.next_cursor ?? '', months, older: v.older_months };
  }
  async list(period: Period = this.state.period, append = false) {
    const { cursor, vehicles, months, older } = this.state;
    if (this.locked || append && !cursor) return;
    if ([period.start, period.end].some(v => v && !day(v)) || period.start && period.end && period.start > period.end) {
      this.message('Confira as datas do período.'); return;
    }
    await this.run(async (base, signal) => {
      const page = await this.#read(base, period, signal, append ? { cursor } : {});
      check(!page.spans.length);
      const all = [...(append ? vehicles : []), ...page.vehicles];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { vehicles: all, cursor: page.cursor, period, opened: '', spans: [], ...(append ? { months, older } : { months: page.months, older: page.older }),
        message: all.length ? 'Consumo consultado.' : 'Nenhum veículo tem abastecimento registrado ou importado.' };
    });
  }
  async open(id: string) {
    const { vehicles, cursor, period } = this.state;
    if (this.locked || !vehicles.some(v => v.id === id)) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, period, signal, { asset_id: id });
      const [found] = page.vehicles;
      check(page.vehicles.length === 1 && found?.id === id && !page.cursor);
      return { vehicles: vehicles.map(v => v.id === id ? found : v), cursor, opened: id, spans: page.spans, months: page.months, older: page.older,
        message: page.spans.length ? 'Intervalos consultados.' : 'Nenhum intervalo entre tanques cheios neste período.' };
    });
  }
}
