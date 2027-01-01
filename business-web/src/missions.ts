import { ApiError, type CompanyTransport } from './api.js';
import { type Authority, isUuid, record } from './model.js';

// EMP-TRIP-022 mission planning and assignment board (B-BR-EMP-470..474):
// the read/command port over the existing company routes, strict parsers and
// a controller that shows only server-read state.
export const MISSION_STATES = ['DRAFT', 'PLANNED', 'ASSIGNED', 'ACCEPTED', 'DECLINED', 'IN_PROGRESS', 'COMPLETED', 'CANCELLED'] as const;
export type MissionState = typeof MISSION_STATES[number];
export type LoadKind = 'NONE' | 'CARGO' | 'PASSENGERS';
export interface MissionPlan { revision: number; destinationText: string; destinationUnitId: string; reason: string; costCentreId: string; load: LoadKind; cargo: string; passengers: number; plannedAt: string }
export interface Mission { id: string; unitId: string; assetId: string; title: string; startsAt: string; endsAt: string; state: MissionState; revision: number; assigneeId: string; answer: '' | 'ACCEPT' | 'DECLINE'; answerReason: string; plan: MissionPlan | null; updatedAt: string }
export interface Warning { code: string; availability: string }
export interface MissionAck { missionId: string; revision: number; state: MissionState; assigneeId: string; warning: Warning | null; replayed: boolean }
export interface BoardAsset { id: string; kind: string; name: string; fleetNumber: string; plate: string; unitId: string }
export const READINESS={QUALIFIED:'Atende aos requisitos',LICENCE_MISSING:'CNH incompleta',LICENCE_CATEGORY:'Categoria exigida ausente',
  LICENCE_EXPIRES:'CNH vence durante a missão',LICENCE_INVALID:'CNH vencida na saída',TRAINING_MISSING:'Capacitação ausente ou vencida',
  TRAINING_EXPIRES:'Capacitação vence durante a missão',NO_RULE:'Sem exigência definida',NO_ASSET:'Sem veículo',DISABLED:'Controle desligado'};
export interface Requirement {asset_id:string;load_kind:LoadKind;revision:number;mission_revision:number;enabled:boolean;category:string;courses:string[]}
export interface Assignee { readiness?:keyof typeof READINESS; id: string; name: string; registration: string }
export interface CostCentre { id: string; name: string; code: string }
export interface Cause { availability: string; kind: string; lifecycle: string; from: string; to: string; reasonKind: string }
export interface Availability { assetId: string; availability: string; causes: Cause[]; missing: string[]; evaluatedAt: string }
export interface Reservation { id: string; state: string; startsAt: string; endsAt: string; endCause: string }
export interface Block { id: string; reasonKind: string; validFrom: string; validTo: string; removedAt: string }
export interface Page<T> { items: T[]; nextCursor: string }
export interface Agenda { assetId: string; availability: Availability; reservations: Reservation[]; blocks: Block[]; more: boolean }
interface Comparison {
  from: string; to: string; at: string;
  rows: Array<{ asset: string; agenda: Agenda | null; counts: ReturnType<typeof conflicts> | null }>;
}
export const MAX_COMPARED = 10;
function conflicts(agenda: Agenda, from: string, to: string) {
  const start = Date.parse(from), end = Date.parse(to);
  const overlaps = (a: string, b: string) => Date.parse(a) < end && (!b || Date.parse(b) > start);
  const matching = agenda.reservations.filter(r => overlaps(r.startsAt, r.endsAt));
  const blocked = agenda.blocks.filter(b => {
    const until = [b.validTo, b.removedAt].filter(Boolean).sort((a, b) => Date.parse(a) - Date.parse(b))[0] ?? '';
    return (!until || Date.parse(until) > Date.parse(b.validFrom)) && overlaps(b.validFrom, until);
  });
  return {
    reservations: matching.filter(r => r.state === 'CONFIRMED').length,
    requests: matching.filter(r => r.state === 'REQUESTED').length,
    blocks: blocked.length,
    // An open hold has no known end, so the server refuses every later window.
    workshop: agenda.availability.causes.some(c => c.kind === 'MAINTENANCE_HOLD'),
    partial: agenda.more || agenda.availability.missing.length > 0 ||
      matching.some(r => !['REQUESTED','CONFIRMED','CANCELLED','EXPIRED','FULFILLED','NO_SHOW'].includes(r.state)),
  };
}
export type CommandKind = 'create' | 'plan' | 'assign' | 'vehicle' | 'reserve' | 'cancel';
export interface MissionCommandBody { schema_version: 1; operation_id: string; revision?: number; [field: string]: unknown }
export interface MissionSource {
  qualifications(org:string,mission:Mission,cursor:string,signal:AbortSignal):Promise<Page<Assignee>&{requirement:Requirement}>;
  saveRequirement(org:string,input:Requirement,operation:string,signal:AbortSignal):Promise<void>;
  missions(org: string, cursor: string, signal: AbortSignal): Promise<Page<Mission>>;
  mission(org: string, id: string, signal: AbortSignal): Promise<Mission>;
  assignees(org: string, mission: string, cursor: string, signal: AbortSignal): Promise<Page<Assignee>>;
  assets(org: string, cursor: string, signal: AbortSignal): Promise<Page<BoardAsset>>;
  fleetSelection(org: string, asset: string, signal: AbortSignal): Promise<BoardAsset | null>;
  costCentres(org: string, cursor: string, signal: AbortSignal): Promise<Page<CostCentre>>;
  availability(org: string, asset: string, signal: AbortSignal): Promise<Availability>;
  reservations(org: string, asset: string, signal: AbortSignal): Promise<Page<Reservation>>;
  blocks(org: string, asset: string, signal: AbortSignal): Promise<Page<Block>>;
  command(org: string, kind: CommandKind, mission: string, body: MissionCommandBody, signal: AbortSignal): Promise<MissionAck>;
}

const AVAILABILITIES = ['AVAILABLE', 'RESERVED', 'IN_USE', 'IN_MAINTENANCE', 'BLOCKED', 'UNAVAILABLE'];
// The sources the server may not have consulted (fleet AvailabilitySource, B-BR-EMP-506).
const SOURCES = ['ACTIVE_USE', 'CHECKLIST_RUN', 'MAINTENANCE_HOLD'];
const scalars = (v: unknown, limit: number): v is string => typeof v === 'string' && [...v].length <= limit;
const instant = (v: unknown): v is string => typeof v === 'string' && v.length <= 40 && Number.isFinite(Date.parse(v));
const bad = (): never => { throw new ApiError('unavailable'); };
const optional = (v: unknown, check: (v: unknown) => boolean): boolean => v === undefined || check(v);
function page<T>(raw: Record<string, unknown>, parse: (v: unknown) => T): Page<T> {
  if (!Array.isArray(raw.items) || raw.items.length > 100 || typeof raw.next_cursor !== 'string' || raw.next_cursor.length > 8192) bad();
  return { items: (raw.items as unknown[]).map(parse), nextCursor: raw.next_cursor as string };
}
function parsePlan(raw: unknown, revision: number): MissionPlan {
  const v = record(raw), d = record(v.destination), l = record(v.load);
  if (!Number.isSafeInteger(v.revision) || Number(v.revision) < 2 || Number(v.revision) > revision || !scalars(v.reason, 280) || !instant(v.planned_at) || !optional(v.cost_centre_id, isUuid)) bad();
  const text = d.kind === 'TEXT' && scalars(d.text, 280) && d.unit_id === undefined, unit = d.kind === 'UNIT' && isUuid(d.unit_id) && d.text === undefined;
  const none = l.kind === 'NONE' && l.description === undefined && l.count === undefined;
  const cargo = l.kind === 'CARGO' && scalars(l.description, 280) && l.count === undefined;
  const people = l.kind === 'PASSENGERS' && Number.isInteger(l.count) && Number(l.count) >= 1 && Number(l.count) <= 999 && l.description === undefined;
  if (!(text || unit) || !(none || cargo || people)) bad();
  return { revision: Number(v.revision), destinationText: text ? String(d.text) : '', destinationUnitId: unit ? String(d.unit_id) : '', reason: String(v.reason), costCentreId: typeof v.cost_centre_id === 'string' ? v.cost_centre_id : '',
    load: l.kind as LoadKind, cargo: cargo ? String(l.description) : '', passengers: people ? Number(l.count) : 0, plannedAt: String(v.planned_at) };
}
// A mission is usable only with the server's own invariants: an answer has
// an assignee, ACCEPTED/DECLINED carry exactly their answer (B-BR-EMP-471).
export function parseMission(raw: unknown): Mission {
  const v = record(raw), answer = v.answer === undefined ? null : record(v.answer);
  if (!isUuid(v.mission_id) || !isUuid(v.unit_id) || !optional(v.asset_id, isUuid) || !optional(v.assignee_employee_id, isUuid) || !scalars(v.title, 280) ||
      !instant(v.starts_at) || !instant(v.ends_at) || !instant(v.updated_at) || !MISSION_STATES.includes(v.state as MissionState) || !Number.isSafeInteger(v.revision) || Number(v.revision) < 1) bad();
  if (answer && (!['ACCEPT', 'DECLINE'].includes(String(answer.response)) || !optional(answer.reason, r => scalars(r, 280)) || v.assignee_employee_id === undefined)) bad();
  const response = answer ? String(answer.response) as 'ACCEPT' | 'DECLINE' : '';
  if (v.state === 'ACCEPTED' && response !== 'ACCEPT' || v.state === 'DECLINED' && response !== 'DECLINE' || v.state === 'ASSIGNED' && v.assignee_employee_id === undefined) bad();
  const revision = Number(v.revision);
  const plan = v.plan === undefined ? null : parsePlan(v.plan, revision);
  if (v.state === 'PLANNED' && !plan) bad();
  return { id: v.mission_id as string, unitId: v.unit_id as string, assetId: (v.asset_id as string | undefined) ?? '', title: v.title as string, startsAt: v.starts_at as string, endsAt: v.ends_at as string, state: v.state as MissionState, revision,
    assigneeId: (v.assignee_employee_id as string | undefined) ?? '', answer: response, answerReason: answer && typeof answer.reason === 'string' ? answer.reason : '', plan, updatedAt: v.updated_at as string };
}
const EXPECTED: Record<CommandKind, (state: string) => boolean> = {
  create: s => s === 'DRAFT', plan: s => s === 'PLANNED', assign: s => s === 'ASSIGNED', cancel: s => s === 'CANCELLED', vehicle: s => ['PLANNED', 'ASSIGNED', 'ACCEPTED', 'DECLINED'].includes(s),
  reserve: s => ['PLANNED', 'ASSIGNED', 'ACCEPTED', 'DECLINED'].includes(s),
};
// An acknowledgement must match the decision it answers; otherwise its
// outcome is unknown and only the same operation may be retried.
export function parseAck(raw: unknown, kind: CommandKind, mission: string, body: MissionCommandBody): MissionAck {
  const v = record(raw), w = v.asset_warning === undefined ? null : record(v.asset_warning);
  const revision = Number(v.revision), expected = kind === 'create' ? 1 : Number(body.revision) + 1;
  if (!isUuid(v.mission_id) || kind !== 'create' && v.mission_id !== mission || revision !== expected || !EXPECTED[kind](String(v.state)) || typeof v.replayed !== 'boolean' || !optional(v.assignee_employee_id, isUuid) ||
      kind === 'assign' && v.assignee_employee_id !== body.assignee_employee_id || !optional(v.reservation_id, isUuid) || (kind === 'reserve') !== (v.reservation_id !== undefined) || w && (kind !== 'assign' || !['ASSET_UNAVAILABLE', 'ASSET_BUSY'].includes(String(w.code)) || !AVAILABILITIES.includes(String(w.availability)))) bad();
  return { missionId: v.mission_id as string, revision, state: v.state as MissionState, assigneeId: (v.assignee_employee_id as string | undefined) ?? '', warning: w ? { code: String(w.code), availability: String(w.availability) } : null, replayed: v.replayed as boolean };
}
function parseAsset(raw: unknown): BoardAsset & { state: string } {
  const v = record(raw);
  if (!isUuid(v.id) || !['VEHICLE', 'MACHINE', 'IMPLEMENT'].includes(String(v.kind)) || !scalars(v.name, 200) || !scalars(v.fleet_number, 64) || !scalars(v.plate, 16) || typeof v.state !== 'string' || !(v.unit_id === '' || isUuid(v.unit_id))) bad();
  return { id: v.id as string, kind: v.kind as string, name: v.name as string, fleetNumber: v.fleet_number as string, plate: v.plate as string, unitId: v.unit_id as string, state: v.state as string };
}
function parseAssignee(raw: unknown): Assignee {
  const v = record(raw);
  if (!isUuid(v.employee_id) || !scalars(v.display_name, 200) || !scalars(v.registration_number, 64) || Object.keys(v).length !== 3) bad();
  return { id: v.employee_id as string, name: v.display_name as string, registration: v.registration_number as string };
}
function parseCostCentre(raw: unknown): CostCentre {
  const v = record(raw);
  if (!isUuid(v.id) || !scalars(v.name, 200) || !scalars(v.code, 64)) bad();
  return { id: v.id as string, name: v.name as string, code: v.code as string };
}
export class MissionBoardApi implements MissionSource {
  constructor(private readonly api: CompanyTransport) {}
  #path(org: string, tail: string): string { if (!isUuid(org)) throw new ApiError('denied'); return `/v1/orgs/${org}/${tail}`; }
  #id(id: string): string { if (!isUuid(id)) throw new ApiError('denied'); return id; }
  #list(cursor: string, extra: Record<string, unknown> = {}): Record<string, unknown> { return { limit: 100, ...extra, ...(cursor ? { cursor } : {}) }; }
  async missions(org: string, cursor: string, signal: AbortSignal): Promise<Page<Mission>> {
    return page(await this.api.privatePost(this.#path(org, 'missions/list'), { limit: 20, ...(cursor ? { cursor } : {}) }, signal), parseMission);
  }
  async mission(org: string, id: string, signal: AbortSignal): Promise<Mission> {
    const value = parseMission(await this.api.privatePost(this.#path(org, `missions/${this.#id(id)}/read`), {}, signal));
    if (value.id !== id) bad();
    return value;
  }
  async assignees(org: string, mission: string, cursor: string, signal: AbortSignal): Promise<Page<Assignee>> {
    return page(await this.api.privatePost(this.#path(org, `missions/${this.#id(mission)}/assignees/list`), this.#list(cursor), signal), parseAssignee);
  }
  async qualifications(org:string,mission:Mission,cursor:string,signal:AbortSignal) {
    const raw=await this.api.privatePost(this.#path(org,`missions/${this.#id(mission.id)}/assignees/list`),this.#list(cursor,{check_qualifications:true}),signal);
    const rule=record(raw.requirement);
    if(raw.data_mode!=='SYNTHETIC'||rule.mission_revision!==mission.revision||rule.asset_id!==mission.assetId||rule.load_kind!==(mission.plan?.load??'NONE')||
      typeof rule.enabled!=='boolean'||!Number.isSafeInteger(rule.revision)||Number(rule.revision)<0||
      typeof rule.category!=='string'||!['','A','ACC','B','C','D','E'].includes(rule.category)||!Array.isArray(rule.courses)||
      rule.courses.length>10||rule.courses.some(c=>typeof c!=='string'||!/^[A-Z][A-Z0-9_-]{0,31}$/.test(c)))bad();
    return {...page(raw,value=>{
      const {readiness,...person}=record(value);
      if(typeof readiness!=='string'||!Object.hasOwn(READINESS,readiness))bad();
      return {...parseAssignee(person),readiness:readiness as keyof typeof READINESS};
    }),requirement:rule as unknown as Requirement};
  }
  async saveRequirement(org:string,input:Requirement,operation:string,signal:AbortSignal) {
    const {asset_id,load_kind,revision,category,courses}=input;
    const raw=await this.api.privatePost(this.#path(org,'maintenance/plans/save'),{schema_version:1,operation_id:operation,
      action:'QUALIFICATION_POLICY',asset_id,qualification:{load_kind,revision,category,courses}},signal);
    const result=record(raw.result),saved=record(result.qualification);
    if(raw.data_mode!=='SYNTHETIC'||typeof raw.replayed!=='boolean'||result.asset_id!==asset_id||saved.load_kind!==load_kind||
      saved.revision!==revision+1||saved.category!==category||JSON.stringify(saved.courses)!==JSON.stringify(courses))bad();
  }
  // Only ACTIVE main assets can carry a mission (EDR-219, B-BR-EMP-472).
  async assets(org: string, cursor: string, signal: AbortSignal): Promise<Page<BoardAsset>> {
    const raw = page(await this.api.privatePost(this.#path(org, 'fleet/assets/list'), this.#list(cursor, { state: 'ACTIVE' }), signal), parseAsset);
    return { items: raw.items.filter(a => a.state === 'ACTIVE' && a.kind !== 'IMPLEMENT' && isUuid(a.unitId)).map(({ state: _state, ...a }) => a), nextCursor: raw.nextCursor };
  }
  async fleetSelection(org: string, asset: string, signal: AbortSignal): Promise<BoardAsset | null> {
    try {
      const row = parseAsset(await this.api.privatePost(this.#path(org, 'fleet/assets/' + this.#id(asset) + '/read'), {}, signal));
      if (row.id !== asset || row.state !== 'ACTIVE' || row.kind === 'IMPLEMENT' || !isUuid(row.unitId)) return null;
      return row;
    } catch (error) {
      if (error instanceof ApiError && error.kind === 'denied') return null;
      throw error;
    }
  }
  async costCentres(org: string, cursor: string, signal: AbortSignal): Promise<Page<CostCentre>> {
    return page(await this.api.privatePost(this.#path(org, 'settings/places/list'), this.#list(cursor, { kind: 'COST_CENTRE' }), signal), parseCostCentre);
  }
  async availability(org: string, asset: string, signal: AbortSignal): Promise<Availability> {
    const v = await this.api.privatePost(this.#path(org, `fleet/assets/${this.#id(asset)}/availability/read`), {}, signal);
    if (v.asset_id !== asset || !AVAILABILITIES.includes(String(v.availability)) || !Array.isArray(v.causes) || v.causes.length > 50 || !Array.isArray(v.missing_sources) || v.missing_sources.length > SOURCES.length || !v.missing_sources.every((s, i, all) => SOURCES.includes(String(s)) && all.indexOf(s) === i) || !instant(v.evaluated_at)) bad();
    const causes = (v.causes as unknown[]).map(raw => {
      const c = record(raw);
      if (!AVAILABILITIES.includes(String(c.availability)) || typeof c.kind !== 'string' || !optional(c.valid_from, instant) || !optional(c.valid_to, instant) || !optional(c.lifecycle_state, s => scalars(s, 40)) || !optional(c.reason_kind, s => scalars(s, 40))) bad();
      return { availability: String(c.availability), kind: c.kind as string, lifecycle: (c.lifecycle_state as string | undefined) ?? '', from: (c.valid_from as string | undefined) ?? '', to: (c.valid_to as string | undefined) ?? '', reasonKind: (c.reason_kind as string | undefined) ?? '' };
    });
    return { assetId: asset, availability: String(v.availability), causes, missing: [...v.missing_sources as string[]], evaluatedAt: v.evaluated_at as string };
  }
  // Purposes, notes and reservation people are not kept (EDR-306).
  async reservations(org: string, asset: string, signal: AbortSignal): Promise<Page<Reservation>> {
    return page(await this.api.privatePost(this.#path(org, `fleet/assets/${this.#id(asset)}/reservations/list`), this.#list(''), signal), raw => {
      const v = record(raw);
      if (!isUuid(v.reservation_id) || v.asset_id !== asset || !scalars(v.state, 40) || !instant(v.starts_at) || !instant(v.ends_at) || !optional(v.end_cause, s => scalars(s, 60))) bad();
      return { id: v.reservation_id as string, state: v.state as string, startsAt: v.starts_at as string, endsAt: v.ends_at as string, endCause: (v.end_cause as string | undefined) ?? '' };
    });
  }
  async blocks(org: string, asset: string, signal: AbortSignal): Promise<Page<Block>> {
    return page(await this.api.privatePost(this.#path(org, `fleet/assets/${this.#id(asset)}/blocks/list`), this.#list(''), signal), raw => {
      const v = record(raw);
      if (!isUuid(v.block_id) || v.asset_id !== asset || !scalars(v.reason_kind, 40) || !instant(v.valid_from) || !optional(v.valid_to, instant) || !optional(v.removed_at, instant)) bad();
      return { id: v.block_id as string, reasonKind: v.reason_kind as string, validFrom: v.valid_from as string, validTo: (v.valid_to as string | undefined) ?? '', removedAt: (v.removed_at as string | undefined) ?? '' };
    });
  }
  async command(org: string, kind: CommandKind, mission: string, body: MissionCommandBody, signal: AbortSignal): Promise<MissionAck> {
    const tail = kind === 'create' ? 'missions/create' : `missions/${this.#id(mission)}/${kind === 'vehicle' ? 'vehicle/change' : kind === 'reserve' ? 'reservations/request' : kind}`;
    return parseAck(await this.api.privatePost(this.#path(org, tail), body, signal), kind, mission, body);
  }
}

export interface PlanDraft { destination: string; reason: string; costCentreId: string; load: LoadKind; cargo: string; passengers: number }
export interface CreateDraft { title: string; startsAt: string; endsAt: string; assetId: string }
export type BoardPhase = 'closed' | 'idle' | 'loading' | 'ready' | 'failed' | 'denied';
export interface BoardState {
  phase: BoardPhase; authority: Authority | null; missions: Mission[]; cursor: string; listedAt: string;
  assets: BoardAsset[] | null; costCentres: CostCentre[] | null;
  selected: Mission | null; readAt: string; stale: boolean;
  requirement?:Requirement; assignees: Assignee[]; assigneeCursor: string; agenda: Agenda | null; comparison: Comparison | null;
  warning: Warning | null; conflict: boolean; message: string;
}
export const initialBoard = (): BoardState => ({ phase: 'closed', authority: null, missions: [], cursor: '', listedAt: '', assets: null, costCentres: null, selected: null, readAt: '', stale: false, requirement: undefined, assignees: [], assigneeCursor: '', agenda: null, comparison: null, warning: null, conflict: false, message: '' });
// The mission's exact window already asked for or confirmed on its vehicle: a
// second request would only repeat it (B-BR-EMP-840).
export function bookedWindow(mission: Mission, agenda: Agenda | null): Reservation | null {
  if (!agenda || agenda.assetId !== mission.assetId) return null;
  return agenda.reservations.find(r => ['REQUESTED', 'CONFIRMED'].includes(r.state) &&
    Date.parse(r.startsAt) === Date.parse(mission.startsAt) && Date.parse(r.endsAt) === Date.parse(mission.endsAt)) ?? null;
}
export const openMission = (mission: Mission) => mission.state !== 'CANCELLED' && mission.state !== 'COMPLETED';
export const byStart = (a: Mission, b: Mission) => Date.parse(a.startsAt) - Date.parse(b.startsAt) || a.id.localeCompare(b.id);

interface MissionFilters { text: string; state: string; day: string; sort: string }
const normalized = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

// Filter only the loaded rows. The board displays and edits times in the browser zone.
// Midnight at the end of a mission belongs to the following shift.
export function visibleMissions(rows: Mission[], vehicles: Map<string, string>, filters: MissionFilters): Mission[] {
  const words = normalized(filters.text.trim()).split(/\s+/).filter(Boolean);
  const start = new Date(filters.day + 'T00:00:00');
  const end = new Date(start);
  end.setDate(end.getDate() + 1);
  const matches = rows.filter(m => {
    if (filters.state && !(filters.state === 'OPEN' ? openMission(m) : m.state === filters.state)) return false;
    if (filters.day && !(Date.parse(m.startsAt) < end.getTime() && Date.parse(m.endsAt) > start.getTime())) return false;
    if (!words.length) return true;
    const text = normalized(m.title + ' ' + (vehicles.get(m.assetId) ?? ''));
    return words.every(word => text.includes(word));
  });
  return filters.sort === 'start' ? matches.sort(byStart) : matches;
}

// The label comes only from the server's state and answer (B-BR-EMP-471).
export function missionStateLabel(m: Mission): string {
  switch (m.state) {
    case 'DRAFT': return 'Rascunho';
    case 'PLANNED': return 'Planejada';
    case 'ASSIGNED': return 'Designada — aguardando resposta';
    case 'ACCEPTED': return m.answer === 'ACCEPT' ? 'Aceita pela pessoa designada' : 'Situação não confirmada';
    case 'DECLINED': return m.answer === 'DECLINE' ? 'Recusada pela pessoa designada' : 'Situação não confirmada';
    case 'IN_PROGRESS': return 'Em andamento';
    case 'COMPLETED': return 'Concluída';
    case 'CANCELLED': return 'Cancelada';
  }
}
const DENIED = 'Seu acesso a estas missões não pôde ser confirmado. Atualize seus acessos.';
// A held window: another reservation or block already takes this time, or the
// vehicle is in the workshop, which takes every time until its return.
const OVERLAP = 'O veículo já está reservado ou bloqueado no horário desta missão, ou está na oficina, e nada foi pedido. Veja a agenda abaixo; você pode trocar o veículo ou o planejamento. Se ele já voltou da oficina, registre a volta: na ordem de serviço, use “Liberar veículo”.';
const FRESH = 'Sua confirmação de acesso expirou. Entre novamente.';
const ASSIGNEE_PAGES = 20;
interface Intent { kind: CommandKind; mission: string; body: MissionCommandBody }
export class MissionBoardController {
  state = initialBoard();
  #epoch = 0;
  #pending = new AbortController();
  #retry: (() => Promise<void>) | null = null;
  #intent: Intent | null = null;
  constructor(private readonly source: MissionSource, private readonly render: (state: BoardState) => void, private readonly sessionLost?: (message: string) => void, private readonly now = () => new Date()) {}
  get retryable(): boolean { return this.#retry !== null; }
  get pendingWrite(): boolean { return this.#intent !== null; }
  #show(patch: Partial<BoardState>): void { this.state = { ...this.state, ...patch }; this.render(this.state); }
  #current(epoch: number): boolean { return epoch === this.#epoch && !this.#pending.signal.aborted; }
  #org(): string { const id = this.state.authority?.organization.id; if (!id) throw new ApiError('denied'); return id; }
  #stamp(): string { return this.now().toISOString(); }
  // Every scope change, refusal or reset discards private records and late work.
  clear(): void { this.#epoch++; this.#pending.abort(); this.#pending = new AbortController(); this.#retry = null; this.#intent = null; this.state = initialBoard(); this.render(this.state); }
  open(authority: Authority): void { this.clear(); this.#show({ phase: 'idle', authority }); }
  #fail(error: unknown, epoch: number): void {
    if (!this.#current(epoch) || error instanceof ApiError && error.kind === 'cancelled') return;
    if (error instanceof ApiError && ['denied', 'unauthenticated', 'fresh'].includes(error.kind)) {
      const authority = this.state.authority, session = error.kind !== 'denied';
      this.clear();
      if (session && this.sessionLost) { this.sessionLost(FRESH); return; }
      this.#show({ phase: 'denied', authority, message: session ? 'Confirme seu acesso novamente para continuar. Saia e entre no painel.' : DENIED });
      return;
    }
    if (error instanceof ApiError && error.kind === 'invalid') { this.#retry = null; this.#intent = null; this.#show({ phase: 'failed', message: 'Confira os dados informados. O servidor recusou a operação e nada foi alterado.' }); return; }
    this.#show({ phase: 'failed', message: this.#intent ? 'Não foi possível confirmar a operação. Tente novamente para consultar a mesma operação ou atualize a missão.' :
      this.state.stale ? 'A operação foi confirmada pelo servidor, mas a situação atual da missão não pôde ser consultada. Tente novamente para consultar.' : 'Não foi possível consultar o servidor. Tente novamente.' });
  }
  async #run(work: (epoch: number, signal: AbortSignal) => Promise<void>, retry: boolean): Promise<void> {
    this.#pending.abort(); this.#pending = new AbortController();
    const epoch = ++this.#epoch;
    this.#retry = retry ? () => this.#run(work, true) : null;
    this.#show({ phase: 'loading', message: '', comparison: null });
    try { await work(epoch, this.#pending.signal); } catch (error) { this.#fail(error, epoch); }
  }
  #upsert(mission: Mission): Mission[] { const found = this.state.missions.some(m => m.id === mission.id); return found ? this.state.missions.map(m => m.id === mission.id ? mission : m) : [mission, ...this.state.missions]; }
  // Optional reads: a refusal disables only their picker (EDR-305).
  async #all<T>(epoch: number, read: (cursor: string) => Promise<Page<T>>, capped?: () => void): Promise<T[] | null> {
    const items: T[] = [];
    let cursor = '';
    try {
      for (let i = 0; i < 10; i++) {
        const next = await read(cursor);
        if (!this.#current(epoch)) return null;
        items.push(...next.items);
        if (!next.nextCursor) return items;
        cursor = next.nextCursor;
      }
      capped?.();
      return items;
    } catch (error) {
      if (error instanceof ApiError && error.kind === 'denied') return null;
      throw error;
    }
  }
  async load(preferred = ''): Promise<void> {
    if (!this.state.authority) return;
    const org = this.#org();
    await this.#run(async (epoch, signal) => {
      const first = await this.source.missions(org, '', signal);
      if (!this.#current(epoch)) return;
      this.#show({ missions: first.items, cursor: first.nextCursor, listedAt: this.#stamp(), selected: null, readAt: '', requirement: undefined, assignees: [], assigneeCursor: '', agenda: null, comparison: null, warning: null, conflict: false, stale: false });
      let capped = false;
      const assets = await this.#all(epoch, cursor => this.source.assets(org, cursor, signal), () => { capped = true; });
      if (!this.#current(epoch)) return;
      // A fleet search can reach a vehicle beyond the ten-page picker. Re-read
      // that one record only, with the same authorization and eligibility rules.
      if (assets && capped && isUuid(preferred) && !assets.some(a => a.id === preferred)) {
        const selected = await this.source.fleetSelection(org, preferred, signal);
        if (selected) assets.unshift(selected);
      }
      if (!this.#current(epoch)) return;
      const costCentres = await this.#all(epoch, cursor => this.source.costCentres(org, cursor, signal));
      if (!this.#current(epoch)) return;
      this.#retry = null;
      const message = assets === null ? 'A lista de veículos não está disponível para sua conta. Criar missões e trocar veículos fica indisponível.' :
        capped ? 'A lista de veículos é parcial. Para planejar com outro veículo, busque em Veículos e condutores.' : '';
      const unavailable = preferred && assets && !assets.some(a => a.id === preferred);
      this.#show({ phase: 'ready', assets, costCentres, message: (unavailable ? 'Não foi possível confirmar o veículo escolhido. ' : '') + message });
    }, true);
  }
  async more(): Promise<void> {
    const org = this.#org(), cursor = this.state.cursor;
    if (!cursor) return;
    await this.#run(async (epoch, signal) => {
      const next = await this.source.missions(org, cursor, signal);
      if (!this.#current(epoch)) return;
      this.#retry = null;
      this.#show({ phase: 'ready', missions: [...this.state.missions, ...next.items.filter(m => !this.state.missions.some(o => o.id === m.id))], cursor: next.nextCursor });
    }, true);
  }
  // Reads the mission, its eligible assignees and its vehicle agenda.
  async #detail(org: string, id: string, epoch: number, signal: AbortSignal, patch: Partial<BoardState>): Promise<void> {
    const mission = await this.source.mission(org, id, signal);
    if (!this.#current(epoch)) return;
    this.#show({ ...patch, selected: mission, readAt: this.#stamp(), stale: false, missions: this.#upsert(mission), requirement: undefined, assignees: [], assigneeCursor: '', agenda: null });
    let assignees: Assignee[] = [], cursor = '';
    for (let i = 0; i < ASSIGNEE_PAGES; i++) {
      const next = await this.source.assignees(org, id, cursor, signal);
      if (!this.#current(epoch)) return;
      assignees = [...assignees, ...next.items];
      cursor = next.nextCursor;
      if (!cursor || assignees.length > 0) break;
    }
    this.#show({ assignees, assigneeCursor: cursor });
    if (mission.assetId) await this.#agenda(org, mission.assetId, epoch, signal);
  }
  async #readAgenda(org: string, asset: string, signal: AbortSignal): Promise<Agenda> {
    const availability = await this.source.availability(org, asset, signal);
    signal.throwIfAborted();
    const reservations = await this.source.reservations(org, asset, signal);
    signal.throwIfAborted();
    const blocks = await this.source.blocks(org, asset, signal);
    return { assetId: asset, availability, reservations: reservations.items, blocks: blocks.items,
      more: reservations.nextCursor !== '' || blocks.nextCursor !== '' };
  }
  // Only on demand. Keep mission selection and its booking state independent.
  async compare(ids: string[], from: string, to: string): Promise<void> {
    if (this.pendingWrite || this.state.phase === 'loading' || !this.state.authority) return;
    if (!instant(from) || !instant(to) || Date.parse(from) >= Date.parse(to)) {
      this.#refuse('Informe o início e o fim do período, nessa ordem.'); return;
    }
    const assets = [...new Set(ids)];
    if (!assets.length || assets.length > MAX_COMPARED || assets.length !== ids.length ||
        assets.some(id => !this.state.assets?.some(a => a.id === id))) {
      this.#refuse('Escolha de 1 a ' + MAX_COMPARED + ' veículos distintos da lista.'); return;
    }
    const org = this.#org();
    await this.#run(async (epoch, signal) => {
      const rows: Comparison['rows'] = [];
      for (const asset of assets) {
        if (!this.#current(epoch)) return;
        try {
          const agenda = await this.#readAgenda(org, asset, signal);
          rows.push({ asset, agenda, counts: conflicts(agenda, from, to) });
        } catch (error) {
          if (!(error instanceof ApiError) || error.kind !== 'unavailable') throw error;
          rows.push({ asset, agenda: null, counts: null });
        }
      }
      if (!this.#current(epoch)) return;
      this.#retry = null;
      this.#show({ phase: 'ready', comparison: { rows, from, to, at: this.#stamp() } });
    }, true);
  }
  async #agenda(org: string, asset: string, epoch: number, signal: AbortSignal): Promise<void> {
    try {
      const agenda = await this.#readAgenda(org, asset, signal);
      if (this.#current(epoch)) this.#show({ agenda });
    } catch (error) {
      if (!(error instanceof ApiError) || error.kind !== 'denied' && error.kind !== 'unavailable') throw error;
      if (this.#current(epoch)) this.#show({ agenda: null, message: 'A agenda do veículo não pôde ser consultada.' });
    }
  }
  async select(id: string): Promise<void> {
    const org = this.#org();
    this.#intent = null;
    await this.#run(async (epoch, signal) => {
      await this.#detail(org, id, epoch, signal, { warning: null, conflict: false });
      if (!this.#current(epoch)) return;
      this.#retry = null;
      this.#show({ phase: 'ready' });
    }, true);
  }
  async reload(): Promise<void> { if (this.state.selected) await this.select(this.state.selected.id); else await this.load(); }
  async checkQualifications(save?:{category:string;courses:string[];operation:string},more=false) {
    const {authority,selected:mission,requirement,assigneeCursor,assignees}=this.state;
    if(!mission?.assetId||this.state.stale||this.pendingWrite||this.state.phase==='loading'||authority?.organization.dataMode!=='SYNTHETIC'||
        !authority.permissions?.includes('maint.plan.manage')||!authority.permissions?.includes('trip.mission.manage')||
        more&&(!requirement||!assigneeCursor))return;
    if(save&&(!requirement?.enabled||!isUuid(save.operation)||save.courses.length>10||new Set(save.courses).size!==save.courses.length||
        save.courses.some(v=>!/^[A-Z][A-Z0-9_-]{0,31}$/.test(v)))){
      this.#show({message:'Informe até dez códigos diferentes. Comece por uma letra e use até 32 letras, números, traços ou sublinhados.'});return;
    }
    const org=this.#org();
    let acknowledged=false;
    await this.#run(async(epoch,signal)=>{
      if(save&&requirement&&!acknowledged){
        await this.source.saveRequirement(org,{...requirement,category:save.category,courses:save.courses},save.operation,signal);
        if(!this.#current(epoch))return;
        acknowledged=true;
      }
      const page=await this.source.qualifications(org,mission,more?assigneeCursor:'',signal);
      if(!this.#current(epoch))return;
      if(more&&page.requirement.revision!==requirement?.revision){
        this.#retry=null;
        this.#show({phase:'ready',requirement:undefined,assignees:[],assigneeCursor:'',message:'Os requisitos mudaram. Confira novamente as qualificações.'});return;
      }
      this.#retry=null;
      this.#show({phase:'ready',requirement:page.requirement,assigneeCursor:page.nextCursor,
        assignees:more?[...assignees,...page.items.filter(a=>!assignees.some(x=>x.id===a.id))]:page.items,
        message:save?'Requisitos salvos. Confira as pessoas sugeridas.':'Qualificações conferidas para o período da missão.'});
    },true);
  }
  async moreAssignees(): Promise<void> {
    if(this.state.requirement)return this.checkQualifications(undefined,true);
    const org = this.#org(), mission = this.state.selected, cursor = this.state.assigneeCursor;
    if (!mission || !cursor) return;
    await this.#run(async (epoch, signal) => {
      const next = await this.source.assignees(org, mission.id, cursor, signal);
      if (!this.#current(epoch)) return;
      this.#retry = null;
      this.#show({ phase: 'ready', assignees: [...this.state.assignees, ...next.items.filter(a => !this.state.assignees.some(o => o.id === a.id))], assigneeCursor: next.nextCursor });
    }, true);
  }
  async agendaFor(asset: string): Promise<void> {
    const org = this.#org();
    if (!this.state.assets?.some(a => a.id === asset)) return;
    await this.#run(async (epoch, signal) => { await this.#agenda(org, asset, epoch, signal); if (this.#current(epoch)) { this.#retry = null; this.#show({ phase: 'ready' }); } }, true);
  }
  #refuse(message: string): void { this.#show({ message }); }
  // One immutable operation per decision; an unknown outcome is retried only
  // as the same operation, a conflict re-reads the server (B-BR-EMP-473).
  async #write(kind: CommandKind, mission: string, fields: Record<string, unknown>, message: string): Promise<void> {
    if (this.#intent) { this.#refuse('Há uma operação sem confirmação. Tente novamente a mesma operação ou atualize a missão antes de decidir de novo.'); return; }
    const org = this.#org(), selected = this.state.selected;
    const body: MissionCommandBody = { schema_version: 1, operation_id: crypto.randomUUID(), ...(kind === 'create' ? {} : { revision: selected?.revision }), ...fields };
    const intent: Intent = { kind, mission, body: structuredClone(body) };
    this.#intent = intent;
    const attempt = (): Promise<void> => this.#run(async (epoch, signal) => {
      let ack: MissionAck;
      try { ack = await this.source.command(org, intent.kind, intent.mission, structuredClone(intent.body), signal); } catch (error) {
        if (!this.#current(epoch) || !(error instanceof ApiError) || error.kind !== 'conflict') throw error;
        this.#intent = null; this.#retry = null;
        await this.#conflict(org, intent.kind === 'create' ? '' : intent.mission, epoch, signal, error.code === 'RESERVATION_CONFLICT' ? OVERLAP : undefined);
        return;
      }
      if (!this.#current(epoch)) return;
      this.#intent = null;
      if (intent.kind === 'create') this.created?.();
      // The acknowledged write is never replayed; only the read is retried.
      const reread = (): Promise<void> => this.#run(async (e, s) => { await this.#detail(org, ack.missionId, e, s, {}); if (this.#current(e)) { this.#retry = null; this.#show({ phase: 'ready', stale: false }); } }, false).then(() => { if (this.state.phase === 'failed') this.#retry = reread; });
      this.#retry = reread;
      this.#show({ warning: ack.warning, conflict: false, stale: true, message });
      await this.#detail(org, ack.missionId, epoch, signal, { warning: ack.warning, conflict: false });
      if (!this.#current(epoch)) return;
      this.#retry = null;
      this.#show({ phase: 'ready', message: message + (ack.warning && ack.warning.availability !== 'AVAILABLE' ? ' Confira o aviso de disponibilidade do veículo.' : '') });
    }, false).then(() => { if (this.#intent === intent && this.state.phase === 'failed') this.#retry = attempt; });
    await attempt();
  }
  async #conflict(org: string, mission: string, epoch: number, signal: AbortSignal, reason?: string): Promise<void> {
    const message = reason ?? 'A missão mudou ou a ação não é mais possível na situação atual. Carregamos a versão atual do servidor; confira antes de decidir de novo.';
    if (!mission) { this.#show({ phase: 'failed', conflict: true, message }); return; }
    await this.#detail(org, mission, epoch, signal, { conflict: true, warning: null });
    if (this.#current(epoch)) this.#show({ phase: 'ready', conflict: true, message });
  }
  // Called once the server acknowledged a new mission (also on a retried operation).
  created?: () => void;
  async create(draft: CreateDraft): Promise<void> {
    const asset = this.state.assets?.find(a => a.id === draft.assetId);
    if (!asset) { this.#refuse('Escolha um veículo da lista de veículos ativos.'); return; }
    await this.#write('create', '', { unit_id: asset.unitId, asset_id: asset.id, title: draft.title, starts_at: draft.startsAt, ends_at: draft.endsAt }, 'Missão criada no servidor.');
  }
  async plan(draft: PlanDraft): Promise<void> {
    const mission = this.state.selected;
    if (!mission) return;
    if (draft.costCentreId && !this.state.costCentres?.some(c => c.id === draft.costCentreId)) { this.#refuse('Escolha um centro de custo da lista atual.'); return; }
    const load = draft.load === 'CARGO' ? { kind: 'CARGO', description: draft.cargo } : draft.load === 'PASSENGERS' ? { kind: 'PASSENGERS', count: draft.passengers } : { kind: 'NONE' };
    await this.#write('plan', mission.id, { destination: { kind: 'TEXT', text: draft.destination }, reason: draft.reason, ...(draft.costCentreId ? { cost_centre_id: draft.costCentreId } : {}), load }, 'Planejamento salvo no servidor.');
  }
  async assign(employee: string): Promise<void> {
    const mission = this.state.selected;
    if (!mission) return;
    if (!this.state.assignees.some(a => a.id === employee) || employee === mission.assigneeId) { this.#refuse('Escolha uma pessoa da lista de pessoas elegíveis desta missão.'); return; }
    await this.#write('assign', mission.id, { assignee_employee_id: employee }, 'Designação registrada no servidor. A pessoa ainda precisa responder.');
  }
  async changeVehicle(asset: string, reason: string): Promise<void> {
    const mission = this.state.selected;
    if (!mission) return;
    if (!this.state.assets?.some(a => a.id === asset) || asset === mission.assetId) { this.#refuse('Escolha outro veículo da lista de veículos ativos.'); return; }
    await this.#write('vehicle', mission.id, { asset_id: asset, reason }, 'Troca de veículo registrada no servidor.');
  }
  // The server records a request; confirming it stays with the reservation
  // manager on the vehicle's own page (B-BR-EMP-414, B-BR-EMP-840).
  async reserve(purpose: string): Promise<void> {
    const mission = this.state.selected;
    if (!mission) return;
    if (!mission.assetId) { this.#refuse('Esta missão não tem veículo. Defina o veículo antes de pedir a reserva.'); return; }
    await this.#write('reserve', mission.id, { purpose }, 'Reserva pedida. Ela só vale depois de confirmada em “Situação e agenda dos veículos”.');
  }
  async cancel(reason: string): Promise<void> {
    const mission = this.state.selected;
    if (!mission) return;
    await this.#write('cancel', mission.id, { reason }, 'Cancelamento registrado no servidor.');
  }
  async retry(): Promise<void> { await this.#retry?.(); }
}

// Keep the longest outstanding interval for each resource. This gives one
// witness per colliding departure even for deeply nested shifts.
export function missionCollisions(rows: Mission[]) {
  type Reason = 'person' | 'asset';
  const results: {first:Mission; second:Mission; reason:Reason; duration:number}[] = [];
  const active = { person: new Map<string,Mission>(), asset: new Map<string,Mission>() };
  for (const item of rows.filter(openMission).sort(byStart)) {
    const from = Date.parse(item.startsAt), to = Date.parse(item.endsAt);
    if (to <= from) continue;
    for (const reason of ['asset','person'] as const) {
      const id = reason === 'asset' ? item.assetId : item.assigneeId;
      if (!id || reason === 'person' && (item.answer === 'DECLINE' || item.state === 'DECLINED')) continue;
      const previous = active[reason].get(id);
      const until = previous ? Date.parse(previous.endsAt) : -Infinity;
      if (previous && until > from) results.push({ first:previous, second:item, reason, duration:Math.min(until,to)-from });
      if (to > until) active[reason].set(id,item);
    }
  }
  return results;
}

export function repeatDraft(item: Mission, start: string, assets: BoardAsset[]): CreateDraft | null {
  const duration = Date.parse(item.endsAt) - Date.parse(item.startsAt), from = Date.parse(start);
  const end = new Date(from + duration);
  if (duration <= 0 || !Number.isFinite(end.getTime())) return null;
  return { title:item.title, assetId:assets.some(a => a.id === item.assetId) ? item.assetId : '',
    startsAt:new Date(from).toISOString(), endsAt:end.toISOString() };
}

// Same origin unit and recorded destination are candidates for human
// review only. Match within one window of the first trip, never a chain.
export function sharedDepartures(rows: Mission[], minutes: number, now = Date.now()) {
  type Group = { items: Mission[]; passengers: number };
  const current = new Map<string, Group>(), groups: Group[] = [];
  for (const item of rows.filter(openMission).sort(byStart)) {
    const plan = item.plan, at = Date.parse(item.startsAt);
    if (!plan || at < now || item.state === 'IN_PROGRESS') continue;
    const text = plan.destinationText.trim().replace(/\s+/g, ' ').normalize('NFC').toLocaleLowerCase('pt-BR');
    if (!text && !plan.destinationUnitId) continue;
    const key = JSON.stringify([item.unitId,plan.destinationUnitId || '',text,plan.load]);
    let group = current.get(key);
    if (!group || at - Date.parse(group.items[0].startsAt) > minutes * 60_000) {
      group = { items:[], passengers:0 }; current.set(key,group); groups.push(group);
    }
    group.items.push(item);
    if (plan.load === 'PASSENGERS') group.passengers += plan.passengers;
  }
  return groups.filter(group => group.items.length > 1);
}
