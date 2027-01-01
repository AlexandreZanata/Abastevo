import { ApiError, type CompanyTransport } from './api.js';
import { FleetApi, type Asset, type Meter } from './fleet.js';
import { ORDER_STATES } from './format.js';
import { latest } from './meters.js';
import { type Authority, isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known, parseApprovals, positive } from './reviewqueue.js';
import { supplierNames, type SupplierName } from './suppliers.js';

export const TABS = { plans: 'maint.plan.manage', orders: 'maint.workorder.manage', review: 'maint.workorder.review' };
export const DUE = { UPCOMING: 'Próxima', DUE: 'Vencendo', OVERDUE: 'Vencida', SKIPPED: 'Dispensada', DONE: 'Concluída' };
export const KINDS = { CORRECTIVE: 'Corretiva', PREVENTIVE: 'Preventiva', INSPECTION: 'Inspeção' };
// New orders are corrective or preventive; an older inspection stays readable.
export const NEW_KINDS = { CORRECTIVE: KINDS.CORRECTIVE, PREVENTIVE: KINDS.PREVENTIVE };
export const LINES = { SERVICE: 'Serviço', PART: 'Peça', LABOR: 'Mão de obra' };
export const STATES = ORDER_STATES;
export const ACTIONS = { QUOTE: 'Registrar orçamento', SCHEDULE: 'Confirmar agendamento', START: 'Iniciar serviço', COMPLETE: 'Concluir serviço',
  START_HOLD: 'Entregar veículo à oficina', RELEASE_HOLD: 'Liberar veículo', CLOSE: 'Fechar e lançar despesa', CANCEL: 'Cancelar ordem', APPROVE: 'Aprovar', RETURN: 'Devolver orçamento', REJECT: 'Recusar' };
export const OCCURRENCES = { RECOMPUTE: 'Recalcular', COMPLETE_OCCURRENCE: 'Registrar manutenção realizada', SKIP_OCCURRENCE: 'Dispensar esta ocorrência' };
// A usage trigger without a reading after the last service decides nothing.
export const USES = { DISTANCE: 'a quilometragem', HOURS: 'as horas de uso' };
type Tab = keyof typeof TABS;
type Action = keyof typeof ACTIONS;
type Row = Record<string, unknown>;
export interface Fields { [key: string]: string | undefined }
export interface OrderFields {
  bids?: Fields[]; choice?: number; quote?: string; until?: string; reason?: string; invoice?: string; supplier?: string;
  lines?: Fields[]; discount?: string; paid?: string;
  // When the step happened, and the meter of a completion or of a return.
  at?: string; km?: string; hours?: string; unread?: string;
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
export const PART_UNITS = {UNIT:'un.', LITRE:'L', KG:'kg', METRE:'m'};
function parsePart(raw:unknown, code:string) {
  const p=record(raw);
  check(typeof p.enabled==='boolean' && p.part_code===code && amount(p.revision) &&
    amount(p.quantity_milli) && amount(p.value_centavos) &&
    typeof p.part_name==='string' && typeof p.part_unit==='string');
  if (p.revision) check(p.enabled && code && label(p.part_name,160) && known(PART_UNITS,p.part_unit));
  else check(!p.part_name && !p.part_unit && !p.quantity_milli && !p.value_centavos);
  return {enabled:p.enabled, code, name:p.part_name, unit:p.part_unit, quantity:p.quantity_milli,
    value:p.value_centavos, revision:p.revision};
}

// The manager confirms the amount, not an editable supplier price. The
// server checks it against the locked balance when completing the order.
export function stockLine(l:Fields) {
  valid(label(l.code,64) && known(PART_UNITS,l.unit));
  const available = positiveField(l.available,1), value = scaled(l.value,1,1e12);
  const quantity = positiveField(l.quantity,1000,1e9);
  valid(quantity<=available);
  const total=(BigInt(value)*BigInt(quantity)+BigInt(available)/2n)/BigInt(available);
  return {kind:'PART', part_code:l.code!, part_unit:l.unit, quantity_milli:quantity, line_total_cents:Number(total)};
}

function issuedParts(lines:unknown) {
  if (lines===undefined) return [];
  check(Array.isArray(lines));
  return lines.flatMap(raw=>{
    const item=record(raw);
    if (item.part_code===undefined) return [];
    check(item.kind==='PART' && typeof item.part_code==='string' && label(item.part_code,64) &&
      known(PART_UNITS,item.part_unit) && positive(item.quantity_milli) && amount(item.line_total_cents));
    return [{code:item.part_code, unit:PART_UNITS[item.part_unit], quantity:item.quantity_milli, cost:item.line_total_cents}];
  });
}
export function amounts(v: OrderFields) {
  valid(v.lines?.length);
  const issued=new Set<string>();
  const lines = v.lines.map(l => {
    if(l.kind==='STOCK'){
      const line=stockLine(l);
      valid(!issued.has(line.part_code));issued.add(line.part_code);
      return line;
    }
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
    (v.occurrence_revision === undefined || positive(v.occurrence_revision)) &&
    (v.due_day === undefined || day(v.due_day)) && (v.projected_due_day === undefined || day(v.projected_due_day)) &&
    (v.due_odometer_m === undefined || amount(v.due_odometer_m)) && (v.due_hour_s === undefined || amount(v.due_hour_s)) &&
    (v.remaining_m === undefined || typeof v.remaining_m === 'number' && Number.isSafeInteger(v.remaining_m)) &&
    (v.missing_reading === undefined || typeof v.missing_reading === 'boolean') &&
    (v.insufficient_triggers === undefined || Array.isArray(v.insufficient_triggers) && v.insufficient_triggers.every(t => known(USES, t))));
  return { id: v.id, asset: v.asset_id, name: v.name, active: v.state === 'ACTIVE', occurrence: v.occurrence_id, occurrenceRevision:v.occurrence_revision, state: v.occurrence_state,
    blocking: v.blocking, due: v.due_day, projected: v.projected_due_day, metres: v.due_odometer_m, remaining: v.remaining_m, seconds: v.due_hour_s,
    unknown: (v.insufficient_triggers as (keyof typeof USES)[] | undefined) ?? [], silent: v.missing_reading === true };
}
export function workshopOffer(v: Fields) {
  const parts = v.parts?.trim() ?? '', service = v.service?.trim() ?? '';
  const parts_cents = scaled(v.partsCost || '0',100,1e12), labor_cents = scaled(v.serviceCost || '0',100,1e12);
  const days = scaled(v.days,1,3650), warranty_days = scaled(v.warranty,1,36500);
  valid(isUuid(v.supplier) && day(v.until) && (parts || service) && parts_cents + labor_cents <= 1e12 &&
    (parts ? label(parts,500) : !parts_cents) && (service ? label(service,500) : !labor_cents));
  return {supplier_id:v.supplier, parts, service, parts_cents, labor_cents,days,warranty_days,valid_until:v.until};
}
function comparison(value: unknown) {
  if (value === undefined) return;
  const row=record(value);
  check(Array.isArray(row.offers) && row.offers.length >= 2 && row.offers.length <= 6 &&
    positive(row.revision) && isUuid(row.selected) && typeof row.reason==='string' && label(row.reason,500));
  const offers=row.offers.map(v=>{
    const offer=record(v);
    check(isUuid(offer.supplier_id) && amount(offer.parts_cents) && amount(offer.labor_cents) &&
      amount(offer.days) && amount(offer.warranty_days) && day(offer.valid_until) &&
      typeof offer.parts==='string' && typeof offer.service==='string');
    return offer as ReturnType<typeof workshopOffer>;
  });
  check(offers.some(v=>v.supplier_id===row.selected) && new Set(offers.map(v=>v.supplier_id)).size===offers.length);
  return {offers, selected:row.selected, reason:row.reason, revision:row.revision};
}
// BR-MAINT-021: one quote is under approval and the others are history.
function quotes(value: unknown) {
  if (value === undefined) return [];
  check(Array.isArray(value) && value.length <= 60);
  const rows = value.map(raw => {
    const v = record(raw);
    check(positive(v.revision) && typeof v.selected === 'boolean' && amount(v.total_cents) &&
      (v.supplier_id === undefined || isUuid(v.supplier_id)) && (v.valid_until === undefined || day(v.valid_until)) &&
      (v.recorded_at === undefined || instant(v.recorded_at)));
    return { revision: v.revision, selected: v.selected, total: v.total_cents, supplier: v.supplier_id, until: v.valid_until, at: v.recorded_at };
  });
  check(!rows.length || rows.filter(v => v.selected).length === 1);
  return rows;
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
    (v.occurrence_recalculated === undefined || typeof v.occurrence_recalculated === 'boolean') &&
    (v.state !== 'CLOSED' || isUuid(v.expense_id) && !v.hold_open));
  check(v.created_at === undefined || instant(v.created_at));
  // BR-MAINT-022: who is missing, while the quote waits for more than one person.
  check(v.approvals === undefined || v.state === 'QUOTED');
  const approvals = parseApprovals(v.approvals, 'IN_REVIEW');
  return { components:componentLines(v.component_lines,v.id,v.asset_id),issued:issuedParts(v.lines), comparison:comparison(v.comparison), quotes: quotes(v.quotes), approvals, id: v.id, created: v.created_at, number: v.number, revision: v.revision, asset: v.asset_id, state: v.state, kind: v.kind, description: v.description,
    requester: v.requester_membership_id, selector: v.selector_membership_id, quoteRequired: v.quote_required, hold: v.hold_open, quote: v.selected_quote_cents, until: v.quote_valid_until, approved: v.approved_cents,
    tolerance: v.tolerance_percent, paid: v.paid_cents, parts: v.parts_cents, service: v.service_cents, discount: v.discount_cents,
    mismatch: v.arithmetic_mismatch, supplier: v.supplier_id, invoice: v.invoice_document_id, required: v.invoice_required, reason: v.reason,
    recalculated: v.occurrence_recalculated === true };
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
// Never blend two meters, two company days that are actually the same
// day, or a correction that reversed the measured distance.
export function serviceEstimate(data: unknown, target: number, remainingM?: number) {
  if (!data || typeof data !== 'object' || !amount(target)) return null;
  const {start_day: start, end_day: end, from_m: from, to_m: to} = record(data);
  if (!day(start) || !day(end) || start >= end ||
      typeof from !== 'string' || typeof to !== 'string' || !/^\d+$/.test(from) || !/^\d+$/.test(to) ||
      !amount(Number(from)) || !amount(Number(to)) || Number(to) <= Number(from)) return null;
  const elapsed = (Date.parse(end)-Date.parse(start))/86400000;
  if (elapsed < 7 || elapsed > 30) return null;
  // The target may still be on the previous dial. Only the server knows
  // how far the vehicle travelled across replacements and rollovers.
  const use = BigInt(to)-BigInt(from), remaining = BigInt(Math.max(0,remainingM ?? (target-Number(to))));
  const delta = (remaining*BigInt(elapsed)+use-1n)/use;
  if (delta > 3650n) return null;
  const when = Date.parse(end) + Number(delta)*86400000;
  if (when > Date.parse('9999-12-31')) return null;
  return {start, end, from:Number(from)/1000, to:Number(to)/1000, elapsed, due:new Date(when).toISOString().slice(0,10),
    daily:Number(use)/1000/elapsed, overdue:remaining === 0n};
}

export const TYRE_EVENTS={INSTALL:'Instalar',ROTATE:'Fazer rodízio',TRANSFER:'Transferir',REMOVE:'Retirar',RETREAD:'Recapar',SCRAP:'Descartar'};
export const COMPONENT_KINDS={BATTERY:'Bateria',PART:'Peça identificada',OTHER:'Outro componente'};
const TRACKED_KINDS={...COMPONENT_KINDS,TYRE:'Pneu'};
function parseEvent(raw:unknown) {
  const e=record(raw);
  check(known(TYRE_EVENTS,e.kind) && isUuid(e.work_order_id) && isUuid(e.asset_id) && instant(e.at) && amount(e.cost_cents) && typeof e.position==='string');
  return {kind:e.kind,work:e.work_order_id,asset:e.asset_id,at:e.at,cost:e.cost_cents,position:e.position};
}
function componentLines(raw:unknown, order:string, asset:string) {
  if(raw===undefined)return [];
  check(Array.isArray(raw));
  return raw.map(item=>{
    const line=record(item), event=parseEvent(line);
    check(event.work===order && event.asset===asset && isUuid(line.component_id) && known(TRACKED_KINDS,line.component_kind) &&
      typeof line.serial_number==='string' && label(line.serial_number,120));
    return {...event,serial:line.serial_number,type:TRACKED_KINDS[line.component_kind]};
  });
}
export const TYRE_STATES={INSTALLED:'Instalado',REMOVED:'Retirado',SCRAPPED:'Descartado'};
function parseTyre(raw:unknown) {
  const v=record(raw);
  check(typeof v.enabled==='boolean' && typeof v.serial_number==='string' && amount(v.revision) &&
    amount(v.cost_cents) && (v.distance_m===undefined||amount(v.distance_m)) &&
    Array.isArray(v.events) && v.events.length===v.revision && typeof v.position==='string');
  const events=v.events.map(parseEvent);
  const type=known(TRACKED_KINDS,v.component_kind)?v.component_kind:undefined;
  const measured=v.distance_m!==undefined || v.usage_s!==undefined;
  check((v.usage_s===undefined || amount(v.usage_s)) &&
    (v.usage_status===undefined || v.usage_status===(measured?'COMPUTED':'INSUFFICIENT_DATA')));
  const state=known(TYRE_STATES,v.state)?v.state:undefined;
  check(v.revision ? state&&isUuid(v.asset_id)&&isUuid(v.component_id) : !state&&!v.component_id);
  return {enabled:v.enabled,serial:v.serial_number,id:v.component_id,asset:v.asset_id,state,revision:v.revision,events,
    position:v.position,cost:v.cost_cents,distance_m:v.distance_m,usage_s:v.usage_s,type};
}
type HistoryFilter = Partial<Record<'state'|'asset_id'|'supplier_id'|'period_start'|'period_end',string>>;
function parseDocuments(raw:Row){
  check(Array.isArray(raw.document_kinds)&&Array.isArray(raw.compliance));
  const kinds=raw.document_kinds.map(item=>{
    const k=record(item);
    check(typeof k.item_kind==='string'&&label(k.item_kind,64)&&positive(k.lead_days)&&k.lead_days<=180&&
      typeof k.blocking==='boolean'&&typeof k.enabled==='boolean'&&positive(k.revision));
    return {kind:k.item_kind,days:k.lead_days,blocking:k.blocking,enabled:k.enabled,revision:k.revision};
  });
  const records=raw.compliance.map(item=>{
    const e=record(item);
    check(e.subject_kind==='ASSET'&&isUuid(e.subject_id)&&isUuid(e.id)&&typeof e.item_kind==='string'&&
      day(e.expiry_day)&&known(DUE,e.state)&&positive(e.revision));
    return {id:e.id,asset:e.subject_id,kind:e.item_kind,day:e.expiry_day,state:e.state,revision:e.revision};
  });
  return {kinds,records};
}
function parsePolicies(raw:unknown,claims:boolean) {
  check(Array.isArray(raw));
  return raw.map(value=>{
    const p=record(value),assets=p.asset_ids,entries=p.incidents??[];
    check(isUuid(p.policy_id)&&typeof p.policy_number==='string'&&typeof p.insurer_name==='string'&&
      day(p.valid_from)&&day(p.expiry_day)&&known(DUE,p.state)&&Array.isArray(assets)&&assets.every(isUuid)&&
      Array.isArray(entries)&&(claims||!entries.length));
    const incidents=entries.map(item=>{
      const r=record(item);
      check(isUuid(r.incident_report_id)&&day(r.day)&&isUuid(r.asset_id)&&assets.includes(r.asset_id)&&
        known({NONE:0,OPEN:0,SETTLED:0,DENIED:0},r.claim_state));
      let claim;
      if(r.claim_state!=='NONE'){
        const c=record(r.insurance_claim);
        check(typeof c.claim_number==='string'&&day(c.opened_on)&&(r.claim_state==='OPEN'||day(c.settled_on)));
        claim={number:c.claim_number,opened:c.opened_on,settled:day(c.settled_on)?c.settled_on:''};
      }
      return {id:r.incident_report_id,day:r.day,asset:r.asset_id,state:r.claim_state,claim};
    });
    return {id:p.policy_id,number:p.policy_number,insurer:p.insurer_name,from:p.valid_from,to:p.expiry_day,state:p.state,assets,incidents};
  });
}
interface State {
  policies?:ReturnType<typeof parsePolicies>;
  documents?:ReturnType<typeof parseDocuments>;
  insurance?:boolean;
  component?:ReturnType<typeof parseTyre>;
  part?: ReturnType<typeof parsePart>;
  tyre?: ReturnType<typeof parseTyre>;
  history: HistoryFilter; older: string;
  focus?: { asset: string; service: Service; odometer?: { km: string; at: string } };
  suppliers: SupplierName[]; vehicles: Asset[]; cursor: string; tab: Tab | ''; plans: Plan[]; orders: Order[];
}
const route = (tab: Tab) => 'maintenance/' + ({ plans: 'plans/', orders: 'work-orders/', review: 'work-orders/review/' })[tab];

export class Maintenance extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Maintenance['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, Object.values(TABS), () => ({ history: {}, older: '', suppliers: [], vehicles: [], cursor: '', tab: '', plans: [], orders: [] }));
  }
  protected refused(error: ApiError): string {
    switch (error.code) {
      case 'NOT_FOUND': return 'Registro indisponível. Para anexar uma nota, use um documento seu já armazenado nesta empresa.';
      case 'METER_REQUIRED': return 'O plano exige um medidor desse tipo em serviço no veículo.';
      case 'READING_REQUIRED': return 'Informe a leitura do medidor ou o motivo de não ter a leitura. Se os campos não aparecem, atualize a página.';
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
      const records = await this.#read(base, tab, signal, tab === 'orders' ? {asset_id:asset} : {});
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
  async estimate(v: Plan) {
    const owner = this.state.authority;
    type Estimate = NonNullable<ReturnType<typeof serviceEstimate>> & {meterId:string;revision:number};
    let estimate: Estimate|null = null;
    if (!owner || !this.has('fleet.asset.read') || !this.state.plans.includes(v) ||
        v.metres === undefined || v.unknown.includes('DISTANCE')) return null;
    await this.run(async (base, signal) => {
      const fleet = new FleetApi(this.api);
      let cursor = '';
      const seen = new Set<string>();
      try {
        do {
          const page = await fleet.meters(owner.organization.id,v.asset,cursor,signal);
          if (signal.aborted) return {message:''};
          const meter = page.items.find(m => m.kind === 'ODOMETER' && !m.removed_at);
          if (meter) {
            const raw = await this.api.privatePost(base+'fleet/assets/'+v.asset+'/meters/'+meter.id+'/latest',{},signal);
            const info = latest(raw,v.asset,meter);
            const result = serviceEstimate(raw.service_window,v.metres!,v.remaining);
            if (result && info.current && !info.removed && Number(info.current.value)/1000===result.to) {
              const revision=record(raw.service_window).revision;
              if (positive(revision)) estimate={...result,meterId:meter.id,revision};
            }
            break;
          }
          check(!seen.has(page.nextCursor));
          cursor = page.nextCursor; seen.add(cursor);
        } while (cursor);
      } catch (err) {
        if (err instanceof ApiError && ['fresh','unauthenticated','denied'].includes(err.kind)) throw err;
        return {message:'Não foi possível consultar o histórico do medidor. A avaliação manual continua disponível.'};
      }
      return {message:estimate ? 'Projeção atualizada pelas leituras confirmadas.' : 'Histórico insuficiente para projetar.'};
    });
    return this.state.authority === owner && this.state.plans.includes(v) ? estimate as Estimate|null : null;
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
  async #read(base: string, tab: Tab, signal: AbortSignal, history: HistoryFilter & {work_order_id?:string} = {}, cursor = '') {
    const raw = await this.api.privatePost(base + route(tab) + 'list', { ...history, ...(cursor && {cursor}) }, signal);
    check(isDataMode(raw.data_mode));
    const rows = tab === 'plans' ? raw.plans ?? [] : raw.work_orders;
    check(Array.isArray(rows));
    const plans = tab === 'plans' ? rows.map(parsePlan) : [];
    const orders = tab === 'plans' ? [] : rows.map(parseOrder);
    check(orders.length <= 200 && new Set([...plans, ...orders].map(v => v.id)).size === rows.length);
    const older = raw.next_cursor ?? '';
    check(typeof older === 'string' && older.length <= 2048 && (!older || older !== cursor && orders.length > 0));
    return { plans, orders, tab, history, older, part:undefined,component:undefined,tyre:undefined,insurance:undefined,policies:undefined,documents:undefined };
  }
  async part(code:string, command?:Row) {
    if(this.locked || !this.has(TABS.orders) || this.state.tab!=='orders' || this.state.authority?.organization.dataMode==='PILOT' ||
        (command && !this.active)) return;
    code=code.trim();
    if(!label(code,64)){this.message('Informe o código da peça com até 64 caracteres.'); return;}
    await this.run(async(base,signal,received)=>{
      const path=base+route('orders');
      if(command){
        const ack=await this.api.privatePost(path+'save',{...command,schema_version:1},signal);
        check(isDataMode(ack.data_mode) && typeof ack.replayed==='boolean');
        const result=record(ack.result);
        check(command.action==='ENABLE_PARTS'||command.action==='DISABLE_PARTS'?result.parts_enabled===(command.action==='ENABLE_PARTS'):
          result.part_code===code && amount(result.quantity_milli) && amount(result.value_centavos));
        received();check(!signal.aborted);
      }
      const response=await this.api.privatePost(path+'list',{part_code:code},signal);
      check(isDataMode(response.data_mode));
      const part=parsePart(response.part,code);
      return {part,message:!part.enabled?'Controle de peças desativado.':part.revision?'Saldo de peças atualizado.':'Código livre para o primeiro recebimento.'};
    },!!command);
  }
  async receivePart(fields:Fields, operation:string) {
    const item=this.state.part;
    if(!item?.enabled || !isUuid(operation)) return;
    const name=item.name || fields.name?.trim(), unit=item.unit || fields.unit;
    let quantity,value;
    try {
      valid(label(name,160) && known(PART_UNITS,unit));
      quantity=positiveField(fields.quantity,1000,1e9);
      value=scaled(fields.amount,100,1e12);
    } catch {this.message('Confira a peça, a unidade, a quantidade e o valor total da entrada.');return;}
    await this.part(item.code,{action:'PART_MOVEMENT',operation_id:operation,part_code:item.code,
      part_name:name,part_unit:unit,part_delta_milli:quantity,part_amount_centavos:value});
  }
  async documents(command?:Row) {
    if(this.locked||!this.has(TABS.plans)||this.state.tab!=='plans'||command&&!this.active)return;
    await this.run(async(base,signal,received)=>{
      const path=base+route('plans');
      if(command){
        const ack=await this.api.privatePost(path+'save',{schema_version:1,...command},signal);
        check(isDataMode(ack.data_mode)&&typeof ack.replayed==='boolean');
        const result=record(ack.result);
        if(command.action==='COMPLIANCE_UPSERT'||command.action==='COMPLIANCE_SKIP'){
          check(isUuid(result.compliance_item_id)&&known(DUE,result.state));
        }else{
          check(result.item_kind===command.item_kind&&result.revision===Number(command.revision??0)+1&&
            result.enabled===(command.action==='CONFIGURE_DOCUMENT_KIND'));
        }
        received();check(!signal.aborted);
      }
      const result=await this.api.privatePost(path+'list',{document_kinds:true},signal);
      check(isDataMode(result.data_mode));
      return {documents:parseDocuments(result),message:command?'Registro confirmado. Vencimentos atualizados.':'Vencimentos consultados.'};
    },!!command);
  }
  async configureKind(kind:string,lead:string,blocking:boolean,revision:number,operation:string,retire=false){
    kind=kind.trim();
    const current=this.state.documents?.kinds.find(v=>v.kind===kind);
    if(!this.state.documents||!isUuid(operation)||!label(kind,64)||!/^[1-9]\d{0,2}$/.test(lead)||Number(lead)>180||
       (current?.revision??0)!==revision||retire&&!current?.enabled){
      this.message('Confira o tipo e o prazo de 1 a 180 dias. Para alterar um tipo existente, selecione Editar.');
      return;
    }
    await this.documents({action:retire?'RETIRE_DOCUMENT_KIND':'CONFIGURE_DOCUMENT_KIND',item_kind:kind,
      ...(revision?{revision}:{}),lead_days:Number(lead),blocking:!retire&&blocking,operation_id:operation});
  }
  async renew(kind:string,asset:string,expiry:string,operation:string){
    if(!isUuid(operation)||!day(expiry)||!this.state.vehicles.some(v=>v.state==='ACTIVE'&&v.id===asset)||
      !this.state.documents?.kinds.some(k=>k.enabled&&k.kind===kind))return;
    await this.documents({action:'COMPLIANCE_UPSERT',item_kind:kind,subject_kind:'ASSET',subject_id:asset,expiry_day:expiry,operation_id:operation});
  }
  async skipDocument(id:string,reason:string,operation:string){
    const record=this.state.documents?.records.find(r=>r.id===id);
    if(!record||!isUuid(operation)||!label(reason,500)||record.state==='DONE'||record.state==='SKIPPED')return;
    await this.documents({action:'COMPLIANCE_SKIP',compliance_item_id:id,revision:record.revision,reason:reason.trim(),operation_id:operation});
  }
  insurance(enabled?:boolean,operation?:string) {
    if(enabled===undefined)return this.#insurance();
    if(isUuid(operation))return this.#insurance({action:enabled?'ENABLE_INSURANCE':'DISABLE_INSURANCE',operation_id:operation});
  }
  policy(insurer:string,number:string,from:string,to:string,assets:string[],operation:string) {
    if(!this.state.insurance||!isUuid(operation)||!this.has('fleet.asset.read'))return;
    if(!label(insurer,160)||!label(number,80)||!day(from)||!day(to)||from>to||!assets.length||
      !assets.every(id=>this.state.vehicles.some(v=>v.id===id&&v.state==='ACTIVE'))){
      this.message('Confira seguradora, número, veículos e período de cobertura.');return;
    }
    return this.#insurance({action:'INSURANCE_SAVE',operation_id:operation,insurer_name:insurer.trim(),
      policy_number:number.trim(),valid_from:from,expiry_day:to,asset_ids:assets});
  }
  claim(id:string,report:string,state:'OPEN'|'SETTLED'|'DENIED',number:string,date:string,operation:string) {
    if(!this.state.insurance||!isUuid(operation)||!this.whole('check.incident.manage'))return;
    const r=this.state.policies?.find(p=>p.id===id)?.incidents.find(i=>i.id===report);
    if(!r||!day(date)||date<r.day||!label(number,80)||
      (state==='OPEN'?r.state!=='NONE':r.state!=='OPEN'||!r.claim||r.claim.number!==number||date<r.claim.opened)){
      this.message('Confira a ocorrência, o número e a data do sinistro.');return;
    }
    return this.#insurance({action:'INSURANCE_CLAIM',operation_id:operation,policy_id:id,incident_report_id:report,
      claim_state:state,insurance_claim:{claim_number:number.trim(),opened_on:r.claim?.opened??date,...(state==='OPEN'?{}:{settled_on:date})}});
  }
  async #insurance(command?:Row) {
    if(this.locked || !this.has(TABS.plans) || this.state.tab!=='plans' || this.state.authority?.organization.dataMode==='PILOT' ||
       (command&&!this.active))return;
    await this.run(async(base,signal,received)=>{
      const path=base+route('plans');
      if(command){
        const ack=await this.api.privatePost(path+'save',{schema_version:1,...command},signal);
        const result=record(ack.result);
        check(isDataMode(ack.data_mode)&&typeof ack.replayed==='boolean');
        if(command.action==='INSURANCE_SAVE')check(isUuid(result.policy_id));
        else if(command.action==='INSURANCE_CLAIM')check(result.policy_id===command.policy_id&&result.claim_state===command.claim_state);
        else check(result.insurance_enabled===(command.action==='ENABLE_INSURANCE'));
        received();check(!signal.aborted);
      }
      const claims=this.whole('check.incident.manage');
      const response=await this.api.privatePost(path+'list',{insurance:true,...(claims?{include_claims:true}:{})},signal);
      check(isDataMode(response.data_mode) && typeof response.insurance_enabled==='boolean');
      return {insurance:response.insurance_enabled,policies:parsePolicies(response.policies,claims),
        message:response.insurance_enabled?'Controle de seguros ativo.':'Controle de seguros desativado.'};
    },!!command);
  }
  tyre(serial:string, command?:Row){ return this.#tracked('tyre',serial,command); }
  component(serial:string,command?:Row){return this.#tracked('component',serial,command);}
  async #tracked(key:'tyre'|'component',serial:string,command?:Row) {
    if (this.locked || !this.has(TABS.orders) || this.state.tab!=='orders' || command&&!this.active ||
        this.state.authority?.organization.dataMode==='PILOT') return;
    const normalized=serial.trim().replace(/\s+/g,' ').toUpperCase();
    if(normalized && !label(normalized,120)) {this.message('Confira a identificação do item.');return;}
    const control=key==='tyre'?'TYRES':'COMPONENTS';
    await this.run(async(base,signal,received)=>{
      const path=base+route('orders');
      if(command) {
        const response=await this.api.privatePost(path+'save',{...command,schema_version:1},signal);
        check(isDataMode(response.data_mode)&&typeof response.replayed==='boolean');
        const result=record(response.result);
        check(command.action==='ENABLE_'+control||command.action==='DISABLE_'+control?
          result[control.toLowerCase()+'_enabled']===(command.action==='ENABLE_'+control):
          isUuid(result.component_id)&&result.work_order_id===command.work_order_id&&result.revision===Number(command.revision??0)+1);
        received();check(!signal.aborted);
      }
      const response=await this.api.privatePost(path+'list',{[key+'_serial']:normalized},signal);
      check(isDataMode(response.data_mode));
      const item=parseTyre(response[key]);
      check(item.serial===normalized && (!item.state || (key==='component'?known(COMPONENT_KINDS,item.type):!item.type||item.type==='TYRE')));
      const orders=command?.work_order_id && item.type ? this.state.orders.map(order=>{
        const lines=item.events.filter(e=>e.work===order.id);
        if(!lines.length)return order;
        return {...order,components:[...order.components.filter(l=>l.serial!==item.serial),
          ...lines.map(e=>({...e,serial:item.serial,type:TRACKED_KINDS[item.type!]}))]};
      }) : this.state.orders;
      return {[key]:item,orders,message:!item.enabled?'Controle individual desativado.':command?'Registro confirmado. Histórico atualizado.':
        item.state?'Histórico confirmado.':'Identificação livre para a primeira instalação.'};
    },!!command);
  }
  moveTyre(work:string,kind:string,position:string,cost:string,operation:string) {
    return this.#moveTracked('tyre',work,'TYRE',kind,position,cost,operation);
  }
  moveComponent(work:string,type:string,kind:string,position:string,cost:string,operation:string) {
    return this.#moveTracked('component',work,type,kind,position,cost,operation);
  }
  async #moveTracked(key:'tyre'|'component',work:string,type:string,kind:string,position:string,cost:string,operation:string) {
    const h=this.state[key], order=this.state.orders.find(v=>v.id===work);
    if(!h?.enabled||!order||!known(TYRE_EVENTS,kind)||!h.serial||!isUuid(operation)||h.state==='SCRAPPED')return;
    if(key==='component' && (!known(COMPONENT_KINDS,type) || kind==='RETREAD' || (h.type && h.type!==type)))return;
    let cents;
    try { cents=scaled(cost,100,1e12); }
    catch {this.message('Informe o custo em reais, com até duas casas decimais.');return;}
    const slot=['INSTALL','ROTATE','TRANSFER'].includes(kind)?position.trim():'';
    if(slot && !label(slot,64))return;
    const event={kind,cost_cents:cents};
    await this.#tracked(key,h.serial,{...(key==='tyre'?{action:'TYRE_EVENT',tyre:event}:
      {action:'COMPONENT_EVENT',component_kind:type,component_event:event}),operation_id:operation,serial_number:h.serial,
      ...(isUuid(h.id)?{component_id:h.id,revision:h.revision}:{}),work_order_id:work,asset_id:order.asset,position:slot});
  }
  async moreOrders() {
    const {tab, orders, older, history} = this.state;
    if (this.locked || !tab || tab === 'plans' || !this.has(TABS[tab]) || !older) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, tab, signal, history, older);
      const all = orders.concat(page.orders);
      check(new Set(all.map(v => v.id)).size === all.length);
      return { orders:all, older:page.older, message:'Mais ' + page.orders.length + ' ordens consultadas.' };
    });
  }
  async list(tab: Tab, history: HistoryFilter = {}) {
    if (this.locked || !known(TABS, tab) || !this.has(TABS[tab])) return;
    await this.run(async (base, signal) => {
      const patch = { ...await this.#read(base, tab, signal, tab==='plans'?{}:history), ...(tab !== 'plans' && await this.#suppliers(signal)) };
      return { ...patch, focus: undefined, message: patch.plans.length || patch.orders.length ? 'Dados confirmados pelo servidor.' : 'Nenhum registro encontrado.' };
    });
  }
  #canCreate(tab: 'plans' | 'orders', asset: string) {
    return !this.locked && this.active && this.has(TABS[tab]) && this.state.vehicles.some(v => v.id === asset);
  }
  #offered(id?: string) { return !id || this.state.suppliers.some(v => v.id === id && !v.archived); }
  async create(asset: string, v: Fields, operation: string) {
    if (!this.#canCreate('orders', asset)) return;
    if (!known(NEW_KINDS, v.kind) || !label(v.description, 1000) || !/^\d{1,3}$/.test(v.tolerance ?? '') || Number(v.tolerance) > 100 || !this.#offered(v.supplier)) {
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
  async occurrence(plan: Plan, action: keyof typeof OCCURRENCES, v: Fields, operation: string,
                   basis?: {meterId:string;revision:number}) {
    if (this.locked || !this.active || !this.state.plans.includes(plan) || !plan.active || !known(OCCURRENCES, action)) return;
    const fields: Row = { action, plan_id: plan.id, eval_day: v.date };
    if (plan.occurrenceRevision) {
      fields.occurrence_id=plan.occurrence;
      fields.revision=plan.occurrenceRevision;
    }
    try {
      valid(day(v.date));
      if (plan.metres !== undefined) fields.current_odometer_m = scaled(v.km, 1000);
      if (plan.seconds !== undefined) fields.current_hour_s = scaled(v.hoursNow, 3600);
      if (action === 'SKIP_OCCURRENCE') { valid(label(v.reason, 500)); fields.reason = v.reason; }
      if (action === 'RECOMPUTE' && plan.metres !== undefined && (v.windowDay || v.windowKm)) {
        valid(day(v.windowDay) && v.windowDay < v.date);
        fields.window_start_day = v.windowDay; fields.window_start_odom = scaled(v.windowKm, 1000);
        if (basis) {
          valid(plan.occurrenceRevision && isUuid(basis.meterId) && positive(basis.revision));
          fields.service_meter_id=basis.meterId; fields.reading_revision=basis.revision;
        }
      }
    } catch { this.message('Confira a data, as leituras do medidor e o motivo da dispensa.'); return; }
    await this.#submit('plans', fields, operation);
  }
  actions(v: Order): Action[] {
    if (!this.active || !this.state.orders.includes(v)) return [];
    if (this.state.tab === 'review') {
      const member = this.state.authority?.organization.membershipId;
      if (!this.has(TABS.review) || member === v.requester || member === v.selector) return [];
      if (v.state === 'QUOTED' && v.selector && !v.quoteRequired && v.quote !== undefined)
        return v.approvals && !v.approvals.open ? ['RETURN','REJECT'] : ['APPROVE','RETURN','REJECT'];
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
    else if (['REQUESTED','QUOTED','APPROVED','SCHEDULED','IN_EXECUTION'].includes(v.state)) allowed.push('START_HOLD');
    return allowed;
  }
  async change(v: Order, action: Action, fields: OrderFields, operation: string) {
    const tab = this.state.tab;
    if (this.locked || !this.actions(v).includes(action) || !tab) return;
    const payload: Row = { work_order_id: v.id, revision: v.revision, ...(tab === 'review' ? { decision: action } : { action }) };
    try {
      if (action === 'QUOTE' && fields.bids) {
        const offers=fields.bids.map(workshopOffer);
        const winner=offers[fields.choice ?? -1];
        valid(winner && offers.length>=2 && offers.length<=6 && offers.every(v=>this.#offered(v.supplier_id)) &&
          new Set(offers.map(v=>v.supplier_id)).size===offers.length && label(fields.reason,500));
        payload.comparison={offers,reason:fields.reason!.trim()};
        payload.selected_quote_cents=winner.parts_cents+winner.labor_cents;
        payload.quote_valid_until=winner.valid_until;
        payload.supplier_id=winner.supplier_id;
      } else if (action === 'QUOTE') {
        payload.selected_quote_cents = scaled(fields.quote, 100);
        if (fields.until) { valid(day(fields.until)); payload.quote_valid_until = fields.until; }
        valid(this.#offered(fields.supplier));
        if (fields.supplier) payload.supplier_id = fields.supplier;
      }
      if (action === 'APPROVE') payload.approved_cents = v.quote;
      if (['RETURN','CANCEL','REJECT'].includes(action) || action === 'APPROVE' && fields.reason) {
        valid(label(fields.reason, action === 'APPROVE' ? 280 : 500)); payload.reason = fields.reason;
      }
      if (action === 'COMPLETE') Object.assign(payload, amounts(fields));
      if (['START','START_HOLD','COMPLETE','RELEASE_HOLD'].includes(action) && fields.at) {
        valid(instant(fields.at)); payload.occurred_at = fields.at;
      }
      if (action === 'COMPLETE' || action === 'RELEASE_HOLD') {
        if (fields.km) payload.reading_odometer_m = scaled(fields.km, 1000);
        if (fields.hours) payload.reading_hour_s = scaled(fields.hours, 3600);
        if (fields.unread) { valid(!fields.km && !fields.hours && label(fields.unread, 200)); payload.missing_reading_reason = fields.unread.trim(); }
      }
      if ((action === 'COMPLETE' || action === 'CLOSE') && fields.invoice) {
        valid(isUuid(fields.invoice)); payload.invoice_document_id = fields.invoice;
      }
    } catch { this.message('Confira os valores, as datas, a leitura e o motivo desta alteração.'); return; }
    await this.#submit(tab, payload, operation);
  }
  async #submit(tab: Tab, fields: Row, operation: string) {
    if (!this.has(TABS[tab]) || !isUuid(operation)) return;
    const body = { ...fields, schema_version: 1, operation_id: operation };
    const filters = tab !== 'plans' && this.state.tab === tab ? this.state.history : {};
    await this.run(async (base, signal, received) => {
      const path = base + route(tab) + (tab === 'review' ? 'decide' : 'save');
      const raw = await this.api.privatePost(path, body, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean');
      const result = record(tab === 'review' ? raw.work_order : raw.result);
      const id = tab === 'plans' ? result.plan_id ?? fields.plan_id : tab === 'review' ? result.id : result.work_order_id;
      check(isUuid(id) && (!fields.work_order_id || fields.work_order_id === id) && (!fields.plan_id || fields.plan_id === id));
      received(); check(!signal.aborted);
      const current = await this.#read(base, tab, signal, filters);
      if (tab === 'review') {
        if (fields.decision === 'APPROVE' && result.state === 'QUOTED') {
          check(result.revision === fields.revision && parseApprovals(result.approvals, 'IN_REVIEW')?.given.length);
          return { ...current, message: 'Sua aprovação foi registrada. O serviço só é liberado depois da aprovação de outra pessoa.' };
        }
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
        let order = current.orders.find(w => w.id === id);
        const visible = !!order;
        if (!order) {
          // Older records and changes that leave a filter are outside page one.
          // Confirm the exact revision without appending an out-of-scope row.
          check(!signal.aborted);
          const exact = await this.#read(base, tab, signal, {work_order_id:id});
          check(exact.orders.length === 1 && !exact.older && exact.orders[0].id === id);
          order = exact.orders[0];
        }
        check(order && (!fields.asset_id || order.asset === fields.asset_id) && positive(result.revision) &&
          result.revision === Number(fields.revision ?? 0) + 1 && order.revision >= result.revision &&
          (order.revision > result.revision || (fields.action === 'RELEASE_HOLD' || fields.action === 'START_HOLD' ? order.hold === result.hold_open && result.hold_open === (fields.action === 'START_HOLD') : order.state === result.state)));
        if (!visible) return { ...current, message: `Ordem atualizada. OS nº ${order.number} · ${STATES[order.state]} · revisão ${order.revision}. A consulta voltou à primeira página.` };
      }
      return { ...current, message: tab === 'plans' ? 'Plano atualizado. Confira a próxima ocorrência.' : 'Ordem atualizada. Confira a revisão atual.' };
    }, true);
  }
}
