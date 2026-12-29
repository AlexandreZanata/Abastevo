import { ApiError, type CompanyTransport } from './api.js';
import { FleetApi, type Asset, type Meter } from './fleet.js';
import { latest } from './meters.js';
import { type Authority, isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, known, positive } from './reviewqueue.js';
import { supplierNames, type SupplierName } from './suppliers.js';

export const TABS = { plans: 'maint.plan.manage', orders: 'maint.workorder.manage', review: 'maint.workorder.review' };
export const DUE = { UPCOMING: 'Próxima', DUE: 'Vencendo', OVERDUE: 'Vencida', SKIPPED: 'Dispensada', DONE: 'Concluída' };
export const KINDS = { CORRECTIVE: 'Corretiva', PREVENTIVE: 'Preventiva', INSPECTION: 'Inspeção' };
export const LINES = { SERVICE: 'Serviço', PART: 'Peça', LABOR: 'Mão de obra' };
export const STATES = { DRAFT: 'Rascunho', REQUESTED: 'Solicitada', QUOTED: 'Orçada', APPROVED: 'Aprovada', SCHEDULED: 'Agendada',
  IN_EXECUTION: 'Em execução', COMPLETED: 'Concluída', CLOSED: 'Fechada', REJECTED: 'Recusada', CANCELLED: 'Cancelada' };
export const ACTIONS = { QUOTE: 'Registrar orçamento', SCHEDULE: 'Confirmar agendamento', START: 'Iniciar serviço', COMPLETE: 'Concluir serviço',
  RELEASE_HOLD: 'Liberar veículo', CLOSE: 'Fechar e lançar despesa', CANCEL: 'Cancelar ordem', APPROVE: 'Aprovar', RETURN: 'Devolver orçamento', REJECT: 'Recusar' };
export const OCCURRENCES = { RECOMPUTE: 'Recalcular', COMPLETE_OCCURRENCE: 'Registrar manutenção realizada', SKIP_OCCURRENCE: 'Dispensar esta ocorrência' };
type Tab = keyof typeof TABS;
type Action = keyof typeof ACTIONS;
type Row = Record<string, unknown>;
export interface Fields { [key: string]: string | undefined }
export interface OrderFields {
  quote?: string; until?: string; reason?: string; invoice?: string; supplier?: string;
  lines?: Fields[]; discount?: string; paid?: string;
}

function valid(condition: unknown): asserts condition { if (!condition) throw new ApiError('invalid'); }
const amount = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const label = (v: unknown, n: number) => typeof v === 'string' && v.trim().length && [...v].length <= n && !/[\p{Cc}\p{Cs}]/u.test(v);
// Convert decimal text without binary floating-point rounding. Meter
// readings are in metres and seconds; costs use cents or milli-reais.
function scaled(value: string | undefined, scale: number, max = Number.MAX_SAFE_INTEGER): number {
  const match = /^([0-9]{1,16})(?:[.,]([0-9]{1,6}))?$/.exec(value?.trim() ?? '');
  valid(match);
  const fraction = match[2] ?? '', power = 10n ** BigInt(fraction.length);
  const numerator = BigInt(match[1] + fraction) * BigInt(scale);
  valid(numerator % power === 0n);
  const n = Number(numerator / power);
  valid(amount(n) && n <= max); return n;
}
const positiveField = (value: string | undefined, scale: number, max?: number) => {
  const result = scaled(value, scale, max); valid(result > 0); return result;
};
export function planCommand(v: Fields) {
  valid(label(v.name, 160) && day(v.baseline) && day(v.date) && (v.rebase === 'ACTUAL' || v.rebase === 'SCHEDULED'));
  const data: Row = { name: v.name!.trim(), baseline_day: v.baseline, eval_day: v.date, rebase_rule: v.rebase, blocking: v.blocking === 'yes' };
  valid(v.distance || v.hours || v.months || v.days);
  if (v.distance || v.leadKm || v.km || v.baseKm) {
    const n = positiveField(v.distance, 1000, 1e12);
    Object.assign(data, { distance_interval_m: n, distance_lead_m: positiveField(v.leadKm, 1000, n),
      baseline_odometer_m: scaled(v.baseKm, 1000), current_odometer_m: scaled(v.km, 1000) });
  }
  if (v.hours || v.leadHours || v.hoursNow || v.baseHours) {
    const n = positiveField(v.hours, 3600, 1e9);
    Object.assign(data, { hour_interval_s: n, hour_lead_s: positiveField(v.leadHours, 3600, n),
      baseline_hour_s: scaled(v.baseHours, 3600), current_hour_s: scaled(v.hoursNow, 3600) });
  }
  if (v.months) data.time_interval_months = positiveField(v.months, 1, 120);
  if (v.days) data.time_interval_days = positiveField(v.days, 1, 3650);
  if (v.months || v.days) data.time_lead_days = positiveField(v.leadDays, 1, 2147483647);
  else valid(!v.leadDays);
  return data;
}
export function amounts(v: OrderFields) {
  valid(v.lines?.length);
  const lines = v.lines.map(l => {
    valid(known(LINES, l.kind));
    // LABOR uses seconds of work at an hourly rate.
    const quantity = positiveField(l.quantity, l.kind === 'LABOR' ? 3600 : 1000);
    const price = scaled(l.price, 1000);
    valid(BigInt(quantity) * BigInt(price) <= 9223372036854757807n);
    return { kind: l.kind, quantity_milli: quantity, unit_price_milli: price };
  });
  return { lines, discount_cents: scaled(v.discount || '0', 100), paid_cents: scaled(v.paid, 100) };
}
function parsePlan(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.id) && isUuid(v.asset_id) && label(v.name, 160) && typeof v.name === 'string' && typeof v.blocking === 'boolean' &&
    (v.state === 'ACTIVE' || v.state === 'ARCHIVED') && isUuid(v.occurrence_id) && known(DUE, v.occurrence_state) && positive(v.revision) &&
    (v.due_day === undefined || day(v.due_day)) && (v.projected_due_day === undefined || day(v.projected_due_day)) &&
    (v.due_odometer_m === undefined || amount(v.due_odometer_m)) && (v.due_hour_s === undefined || amount(v.due_hour_s)));
  return { id: v.id, asset: v.asset_id, name: v.name, active: v.state === 'ACTIVE', occurrence: v.occurrence_id, state: v.occurrence_state,
    blocking: v.blocking, due: v.due_day, projected: v.projected_due_day, metres: v.due_odometer_m, seconds: v.due_hour_s };
}
function parseOrder(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.id) && positive(v.number) && isUuid(v.asset_id) && known(KINDS, v.kind) && known(STATES, v.state) &&
    typeof v.description === 'string' && isUuid(v.requester_membership_id) && positive(v.revision) &&
    (v.selector_membership_id === undefined || isUuid(v.selector_membership_id)) &&
    (v.quote_required === undefined || typeof v.quote_required === 'boolean') &&
    amount(v.tolerance_percent) && v.tolerance_percent <= 100 && typeof v.hold_open === 'boolean' && typeof v.arithmetic_mismatch === 'boolean' &&
    amount(v.parts_cents) && amount(v.service_cents) && amount(v.discount_cents) &&
    (v.approved_cents === undefined || amount(v.approved_cents)) && (v.selected_quote_cents === undefined || amount(v.selected_quote_cents)) &&
    (v.paid_cents === undefined || amount(v.paid_cents)) && (v.quote_valid_until === undefined || day(v.quote_valid_until)) &&
    (v.supplier_id === undefined || isUuid(v.supplier_id)) &&
    (v.reason === undefined || typeof v.reason === 'string') && (v.invoice_document_id === undefined || isUuid(v.invoice_document_id)) &&
    (v.invoice_required === undefined || typeof v.invoice_required === 'boolean') &&
    (v.state !== 'CLOSED' || isUuid(v.expense_id) && !v.hold_open));
  return { id: v.id, number: v.number, revision: v.revision, asset: v.asset_id, state: v.state, kind: v.kind, description: v.description,
    requester: v.requester_membership_id, selector: v.selector_membership_id, quoteRequired: v.quote_required, hold: v.hold_open, quote: v.selected_quote_cents, until: v.quote_valid_until, approved: v.approved_cents,
    tolerance: v.tolerance_percent, paid: v.paid_cents, parts: v.parts_cents, service: v.service_cents, discount: v.discount_cents,
    mismatch: v.arithmetic_mismatch, supplier: v.supplier_id, invoice: v.invoice_document_id, required: v.invoice_required, reason: v.reason };
}
type Order = ReturnType<typeof parseOrder>;
type Plan = ReturnType<typeof parsePlan>;
type Slot = { plan: Plan; kind: 'estimate' | 'due' | 'undated'; day: string };
// Calendar days already belong to the company. Do not shift them through the
// browser timezone or treat a meter projection as a contractual due date.
export function serviceCalendar(plans: Plan[], period = ''): Slot[] {
  const slots: Slot[] = [];
  for (const plan of plans) {
    if (!plan.active || plan.state === 'DONE' || plan.state === 'SKIPPED') continue;
    if (plan.due) slots.push({ plan, day: plan.due, kind: 'due' });
    if (plan.projected) slots.push({ plan, day: plan.projected, kind: 'estimate' });
    if (!plan.due && !plan.projected) slots.push({ plan, day: '', kind: 'undated' });
  }
  const priority = (p: Plan) => (p.blocking ? 0 : 3) + (p.state === 'OVERDUE' ? 0 : p.state === 'DUE' ? 1 : 2);
  return slots.filter(s => !period || (s.day.slice(0, 7) || 'undated') === period)
    .sort((a, b) => Number(!a.day) - Number(!b.day) || a.day.localeCompare(b.day) ||
      priority(a.plan) - priority(b.plan) || a.kind.localeCompare(b.kind) || a.plan.name.localeCompare(b.plan.name, 'pt-BR'));
}
export type Service = 'oil' | 'inspection' | 'orders';
interface State {
  focus?: { asset: string; service: Service; odometer?: { km: string; at: string } };
  suppliers: SupplierName[]; vehicles: Asset[]; cursor: string; tab: Tab | ''; plans: Plan[]; orders: Order[];
}
const route = (tab: Tab) => 'maintenance/' + ({ plans: 'plans/', orders: 'work-orders/', review: 'work-orders/review/' })[tab];

export class Maintenance extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Maintenance['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, Object.values(TABS), () => ({ suppliers: [], vehicles: [], cursor: '', tab: '', plans: [], orders: [] }));
  }
  protected refused(error: ApiError): string {
    switch (error.code) {
      case 'NOT_FOUND': return 'Registro indisponível. Para anexar uma nota, use um documento seu já armazenado nesta empresa.';
      case 'METER_REQUIRED': return 'O plano exige um medidor desse tipo em serviço no veículo.';
      case 'QUOTE_REQUIRED': return 'Registre o orçamento antes de avançar.';
      case 'QUOTE_EXPIRED': return 'O orçamento venceu. Solicite outro orçamento.';
      case 'OVERRUN_NOT_APPROVED': return 'O valor pago supera a tolerância aprovada. O fechamento foi recusado.';
      case 'HOLD_OPEN': return 'Libere o veículo antes de fechar a ordem.';
      case 'INVOICE_REQUIRED': return 'É preciso apresentar a nota fiscal antes de fechar a ordem.';
    }
    return super.refused(error);
  }
  async fromFleet(owner: Authority, asset: string, service: Service, meter?: Meter) {
    const tab = service === 'orders' ? 'orders' : 'plans';
    if (this.locked || !this.active || this.state.authority !== owner || !isUuid(asset) ||
      !this.has('fleet.asset.read') || !this.has(TABS[tab])) return;
    await this.run(async (base, signal) => {
      const vehicle = await new FleetApi(this.api).detail(owner.organization.id, asset, signal);
      check(vehicle.state === 'ACTIVE' && (service !== 'oil' || vehicle.kind !== 'IMPLEMENT'));
      const records = await this.#read(base, tab, signal);
      let odometer;
      if (tab === 'plans' && meter?.kind === 'ODOMETER' && isUuid(meter.id) && !meter.removed_at) {
        const raw = await this.api.privatePost(base + 'fleet/assets/' + asset + '/meters/' + meter.id + '/latest', {}, signal);
        const detail = latest(raw, asset, meter);
        if (!detail.removed && detail.current) {
          const value = detail.current.value.padStart(4, '0');
          odometer = { km: value.slice(0, -3) + ',' + value.slice(-3), at: detail.current.at };
        }
      }
      return { ...records, ...await this.#suppliers(signal), vehicles: [vehicle], cursor: '', focus: { asset, service, odometer },
        message: 'Veículo confirmado. Confira o histórico antes de criar outro registro.' };
    });
  }
  async vehicles(append = false) {
    const { vehicles, cursor, authority } = this.state;
    if (this.locked || !authority || !this.has('fleet.asset.read') || append && !cursor) return;
    await this.run(async (_, signal) => {
      const page = await new FleetApi(this.api).assets(authority.organization.id, 'ACTIVE', append ? cursor : '', signal);
      const items = [...(append ? vehicles : []), ...page.items];
      check(new Set(items.map(v => v.id)).size === items.length);
      return { ...(!append && await this.#suppliers(signal)), vehicles: items, focus: undefined, cursor: page.nextCursor, message: items.length ? 'Frota ativa consultada.' : 'Não há veículos ativos acessíveis.' };
    });
  }
  // Names only help to choose and to read. An order can be opened without them.
  async #suppliers(signal: AbortSignal): Promise<{ suppliers?: SupplierName[] }> {
    const { authority } = this.state;
    if (!authority || !this.has('fleet.asset.read') || !this.has(TABS.orders) && !this.has(TABS.review)) return {};
    try { return { suppliers: await supplierNames(this.api, authority.organization.id, signal) }; }
    catch (e) {
      if (e instanceof ApiError && (e.kind === 'fresh' || e.kind === 'unauthenticated')) throw e;
      return {};
    }
  }
  async #read(base: string, tab: Tab, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + route(tab) + 'list', {}, signal);
    check(isDataMode(raw.data_mode));
    const rows = tab === 'plans' ? raw.plans ?? [] : raw.work_orders;
    check(Array.isArray(rows));
    const plans = tab === 'plans' ? rows.map(parsePlan) : [];
    const orders = tab === 'plans' ? [] : rows.map(parseOrder);
    check(orders.length <= 200 && new Set([...plans, ...orders].map(v => v.id)).size === rows.length);
    return { plans, orders, tab };
  }
  async list(tab: Tab) {
    if (this.locked || !known(TABS, tab) || !this.has(TABS[tab])) return;
    await this.run(async (base, signal) => {
      const patch = { ...await this.#read(base, tab, signal), ...(tab !== 'plans' && await this.#suppliers(signal)) };
      return { ...patch, focus: undefined, message: patch.plans.length || patch.orders.length ? 'Dados confirmados pelo servidor.' : 'Nenhum registro encontrado.' };
    });
  }
  #canCreate(tab: 'plans' | 'orders', asset: string) {
    return !this.locked && this.active && this.has(TABS[tab]) && this.state.vehicles.some(v => v.id === asset);
  }
  #offered(id?: string) { return !id || this.state.suppliers.some(v => v.id === id && !v.archived); }
  async create(asset: string, v: Fields, operation: string) {
    if (!this.#canCreate('orders', asset)) return;
    if (!known(KINDS, v.kind) || !label(v.description, 1000) || !/^\d{1,3}$/.test(v.tolerance ?? '') || Number(v.tolerance) > 100 || !this.#offered(v.supplier)) {
      this.message('Confira o tipo, a descrição e a tolerância de 0 a 100%.'); return;
    }
    await this.#submit('orders', { action: 'CREATE', asset_id: asset, kind: v.kind, description: v.description!.trim(),
      tolerance_percent: Number(v.tolerance), ...(v.supplier && { supplier_id: v.supplier }), ...(v.invoice === 'yes' && { invoice_required: true }) }, operation);
  }
  async addPlan(asset: string, v: Fields, operation: string) {
    if (!this.#canCreate('plans', asset)) return;
    let payload: Row;
    try { payload = planCommand(v); }
    catch { this.message('Confira as datas e complete os intervalos, avisos e leituras de cada critério escolhido.'); return; }
    await this.#submit('plans', { action: 'SAVE', asset_id: asset, ...payload }, operation);
  }
  async occurrence(plan: Plan, action: keyof typeof OCCURRENCES, v: Fields, operation: string) {
    if (this.locked || !this.active || !this.state.plans.includes(plan) || !plan.active || !known(OCCURRENCES, action)) return;
    const fields: Row = { action, plan_id: plan.id, eval_day: v.date };
    try {
      valid(day(v.date));
      if (plan.metres !== undefined) fields.current_odometer_m = scaled(v.km, 1000);
      if (plan.seconds !== undefined) fields.current_hour_s = scaled(v.hoursNow, 3600);
      if (action === 'SKIP_OCCURRENCE') { valid(label(v.reason, 500)); fields.reason = v.reason; }
      if (action === 'RECOMPUTE' && plan.metres !== undefined && (v.windowDay || v.windowKm)) {
        valid(day(v.windowDay) && v.windowDay < v.date);
        fields.window_start_day = v.windowDay; fields.window_start_odom = scaled(v.windowKm, 1000);
      }
    } catch { this.message('Confira a data, as leituras do medidor e o motivo da dispensa.'); return; }
    await this.#submit('plans', fields, operation);
  }
  actions(v: Order): Action[] {
    if (!this.active || !this.state.orders.includes(v)) return [];
    if (this.state.tab === 'review') {
      const member = this.state.authority?.organization.membershipId;
      if (!this.has(TABS.review) || member === v.requester || member === v.selector) return [];
      if (v.state === 'QUOTED' && v.selector && !v.quoteRequired && v.quote !== undefined) return ['APPROVE','RETURN','REJECT'];
      return v.state === 'REQUESTED' || v.state === 'QUOTED' ? ['REJECT'] : [];
    }
    if (this.state.tab !== 'orders' || !this.has(TABS.orders)) return [];
    const allowed: Action[] = [];
    switch (v.state) {
      case 'REQUESTED': case 'QUOTED': allowed.push('QUOTE', 'CANCEL'); break;
      case 'APPROVED': allowed.push('SCHEDULE','START','CANCEL'); break;
      case 'SCHEDULED': allowed.push('START','CANCEL'); break;
      case 'IN_EXECUTION': allowed.push('COMPLETE'); break;
      case 'COMPLETED': if (!v.hold) allowed.push('CLOSE'); allowed.push('START'); break;
    }
    if (v.hold) allowed.push('RELEASE_HOLD');
    return allowed;
  }
  async change(v: Order, action: Action, fields: OrderFields, operation: string) {
    const tab = this.state.tab;
    if (this.locked || !this.actions(v).includes(action) || !tab) return;
    const payload: Row = { work_order_id: v.id, revision: v.revision, ...(tab === 'review' ? { decision: action } : { action }) };
    try {
      if (action === 'QUOTE') {
        payload.selected_quote_cents = scaled(fields.quote, 100);
        if (fields.until) { valid(day(fields.until)); payload.quote_valid_until = fields.until; }
        valid(this.#offered(fields.supplier));
        if (fields.supplier) payload.supplier_id = fields.supplier;
      }
      if (action === 'APPROVE') payload.approved_cents = v.quote;
      if (['RETURN','CANCEL','REJECT'].includes(action) || action === 'APPROVE' && fields.reason) {
        valid(label(fields.reason, 500)); payload.reason = fields.reason;
      }
      if (action === 'COMPLETE') Object.assign(payload, amounts(fields));
      if ((action === 'COMPLETE' || action === 'CLOSE') && fields.invoice) {
        valid(isUuid(fields.invoice)); payload.invoice_document_id = fields.invoice;
      }
    } catch { this.message('Confira os valores, as datas e o motivo desta alteração.'); return; }
    await this.#submit(tab, payload, operation);
  }
  async #submit(tab: Tab, fields: Row, operation: string) {
    if (!this.has(TABS[tab]) || !isUuid(operation)) return;
    const body = { ...fields, schema_version: 1, operation_id: operation };
    await this.run(async (base, signal, received) => {
      const path = base + route(tab) + (tab === 'review' ? 'decide' : 'save');
      const raw = await this.api.privatePost(path, body, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean');
      const result = record(tab === 'review' ? raw.work_order : raw.result);
      const id = tab === 'plans' ? result.plan_id ?? fields.plan_id : tab === 'review' ? result.id : result.work_order_id;
      check(isUuid(id) && (!fields.work_order_id || fields.work_order_id === id) && (!fields.plan_id || fields.plan_id === id));
      received(); check(!signal.aborted);
      const current = await this.#read(base, tab, signal);
      if (tab === 'review') {
        check(result.revision === Number(fields.revision) + 1);
        if (fields.decision === 'APPROVE') {
          check(result.state === 'APPROVED' && result.approved_cents === fields.approved_cents);
          return { ...current, message: 'Aprovação registrada. Fila atualizada.' };
        }
        if (fields.decision === 'REJECT') {
          check(result.state === 'REJECTED' && result.reason === fields.reason);
          return { ...current, message: 'Recusa registrada. Fila atualizada.' };
        }
        check(result.state === 'QUOTED' && result.quote_required === true && result.reason === fields.reason);
        return { ...current, message: 'Orçamento devolvido. Aguarde uma nova cotação.' };
      }
      if (tab === 'plans') {
        const plan = current.plans.find(p => p.id === id);
        check(plan && plan.occurrence === (result.next_occurrence_id ?? result.occurrence_id) && (!fields.asset_id || plan.asset === fields.asset_id));
      } else {
        const order = current.orders.find(w => w.id === id);
        check(order && (!fields.asset_id || order.asset === fields.asset_id) && positive(result.revision) &&
          result.revision === Number(fields.revision ?? 0) + 1 && order.revision >= result.revision &&
          (order.revision > result.revision || (fields.action === 'RELEASE_HOLD' ? order.hold === false && result.hold_open === false : order.state === result.state)));
      }
      return { ...current, message: tab === 'plans' ? 'Plano atualizado. Confira a próxima ocorrência.' : 'Ordem atualizada. Confira a revisão atual.' };
    }, true);
  }
}
