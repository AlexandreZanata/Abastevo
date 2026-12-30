import {ApiError, type CompanyTransport} from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import {type Page} from './employees.js';

export const STATES = { DRAFT: 'Rascunho', ACTIVE: 'Ativo', INACTIVE: 'Inativo', DISPOSED: 'Baixado', ARCHIVED: 'Arquivado' };
export const KINDS = { VEHICLE: 'Veículo', MACHINE: 'Máquina', IMPLEMENT: 'Implemento' };
export const PERIODS = { ACTIVE: 'Em vigor', SCHEDULED: 'Agendado', ENDED: 'Encerrado' };
export const INSTALLED = { ODOMETER: 'Hodômetro', HOUR_METER: 'Horímetro' };
export const ROLES = { PRIMARY: 'Principal', ADDITIONAL: 'Adicional', TEMPORARY: 'Temporário' };
type Row = Record<string, unknown>;
interface Tank { role: string; products: string[]; capacity_milli: string; unit: string }
export interface Asset {
  id: string; name: string; kind: keyof typeof KINDS; state: keyof typeof STATES; revision: number;
  unit_id: string; fleet_number: string; plate: string; serial_number: string; usage_basis: string; acquired_at?: string;
  category: { id: string; label: string }; tanks: Tank[]; expected_consumption: Row[];
}
export interface Unit { id: string; name: string; code: string }
export interface Meter { id: string; label: string; kind: string; removed_at?: string }
export interface Assignment {
  assignment_id: string; employee_id: string; kind: keyof typeof ROLES;
  state: keyof typeof PERIODS; valid_from: string; valid_to?: string;
}
export type Action =
  | {type:'unit'; name:string; code:string}
  | {type:'create'; profile:Row}
  | {type:'change'; asset:string; revision:number; profile:Row}
  | {type:'activate'; asset:string; revision:number}
  | {type:'meter'; asset:string; revision:number; kind:keyof typeof INSTALLED; reading:string; value:string; instant:string; zone:string; offset:number}
  | {type:'assign'; asset:string; kind:keyof typeof ROLES; people:string[]; replace:boolean; reason:string; until?:string}
  | {type:'end'; asset:string; assignment:string; reason:string};

function requireValid(value: unknown): asserts value {
  if (!value) throw new ApiError('unavailable');
}
function identifier(value: string): string {
  if (!isUuid(value)) throw new ApiError('denied');
  return value;
}
const revision = (v: unknown) => Number.isSafeInteger(v) && Number(v) > 0;
const label = (v: unknown) => typeof v === 'string' && v.trim() !== '';
const code = (set: object, v: unknown) => typeof v === 'string' && Object.hasOwn(set, v);
const stamp = (v: unknown) => typeof v === 'string' && Number.isFinite(Date.parse(v));

export function thousandths(input: string): string {
  const parts = /^(\d{1,10})(?:[,.](\d{1,3}))?$/.exec(input.trim());
  if (!parts) throw new ApiError('invalid');
  const value = BigInt(parts[1] + (parts[2] ?? '').padEnd(3, '0'));
  if (value > 1000000000000n) throw new ApiError('invalid');
  return String(value);
}
export const meterOf = (asset: Asset): keyof typeof INSTALLED => asset.usage_basis === 'HOURS' ? 'HOUR_METER' : 'ODOMETER';
export function nextStep(asset: Asset, meters: Meter[], assignments: Assignment[]) {
  if (asset.state === 'DRAFT') {
    const powered = asset.kind !== 'IMPLEMENT';
    if (!asset.unit_id || powered && !asset.tanks.length) return 'edit';
    if (powered && !meters.some(m => m.kind === meterOf(asset) && !m.removed_at)) return 'meter';
    return 'activate';
  }
  if (asset.state !== 'ACTIVE' || asset.kind === 'IMPLEMENT') return null;
  return assignments.some(a => a.state === 'ACTIVE') ? 'mission' : 'assign';
}
function parseAsset(v: Row): Asset {
  const category = record(v.category);
  requireValid(isUuid(v.id) && revision(v.revision) && isDataMode(v.data_mode) && label(v.name) &&
    code(STATES,v.state) && code(KINDS,v.kind) && label(v.usage_basis) && isUuid(category.id) && label(category.label) &&
    (isUuid(v.unit_id) || v.unit_id === '' && v.state !== 'ACTIVE') &&
    [v.plate,v.serial_number,v.fleet_number].every(x => typeof x === 'string') && (v.acquired_at === undefined || stamp(v.acquired_at)) &&
    Array.isArray(v.expected_consumption) && v.expected_consumption.every(x => label(record(x).product)) &&
    Array.isArray(v.tanks) && v.tanks.every(x => {
      const t = record(x);
      return label(t.role) && label(t.unit) && typeof t.capacity_milli === 'string' && /^[1-9]\d*$/.test(t.capacity_milli) &&
        Array.isArray(t.products) && t.products.length > 0 && t.products.every(label);
    }));
  return v as unknown as Asset;
}
export class FleetApi {
  constructor(private readonly api: CompanyTransport) {}
  #post(org:string, path:string, body:unknown, signal?:AbortSignal) {
    return this.api.privatePost('/v1/orgs/' + identifier(org) + '/' + path,body,signal);
  }
  async #page<T>(org:string, path:string, cursor:string, state:string, parse:(v:Row)=>T, signal?:AbortSignal, extra?:Row): Promise<Page<T>> {
    const body = {limit:20, ...extra, ...(state && {state}), ...(cursor && {cursor})};
    const raw = await this.#post(org,path,body,signal);
    requireValid(Array.isArray(raw.items) && raw.items.length <= body.limit && typeof raw.next_cursor === 'string' &&
      raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0));
    const ids = new Set<string>();
    const items = raw.items.map(x => {
      const v = record(x), id = v.id ?? v.assignment_id;
      requireValid(isUuid(id) && !ids.has(id) && (!state || state === v.state));
      ids.add(id);
      return parse(v);
    });
    return {items, nextCursor:raw.next_cursor};
  }
  async assets(org:string, state:string, cursor:string, signal?:AbortSignal, kind?:Asset['kind'], search = '') {
    const page = await this.#page(org,'fleet/assets/list',cursor,state,parseAsset,signal,{...(kind && {kind}), ...(search && {search})});
    requireValid(!kind || page.items.every(v => v.kind === kind));
    return page;
  }
  async detail(org:string, asset:string, signal?:AbortSignal) {
    const result = parseAsset(await this.#post(org,'fleet/assets/'+identifier(asset)+'/read',{},signal));
    requireValid(result.id === asset);
    return result;
  }
  units(org:string, cursor:string, signal?:AbortSignal) {
    return this.#page(org,'settings/places/list',cursor,'', v => {
      requireValid(isUuid(v.id) && label(v.name) && typeof v.code === 'string');
      return {id:v.id, name:String(v.name), code:v.code};
    },signal,{kind:'UNIT'});
  }
  meters(org:string, asset:string, cursor:string, signal?:AbortSignal) {
    return this.#page(org,'fleet/assets/'+identifier(asset)+'/meters/list',cursor,'', v => {
      requireValid(isUuid(v.id) && v.asset_id === asset && label(v.label) && ['ODOMETER','HOUR_METER'].includes(String(v.kind)) &&
        (v.removed_at === undefined || stamp(v.removed_at)));
      return v as unknown as Meter;
    },signal);
  }
  async coverage(org:string, assetIds:string[], start:number, end:number, signal?:AbortSignal) {
    requireValid(assetIds.length > 0 && assetIds.length <= 10 && new Set(assetIds).size === assetIds.length &&
      assetIds.every(isUuid) && Number.isFinite(start) && Number.isFinite(end) && start < end && end - start <= 168*3_600_000);
    const raw = await this.#post(org,'fleet/assets/coverage',
      {asset_ids:assetIds,starts_at:new Date(start).toISOString(),ends_at:new Date(end).toISOString()},signal);
    requireValid(Array.isArray(raw.items) && raw.items.length === assetIds.length);
    const results = raw.items.map((item,i) => {
      const row = record(item);
      requireValid(row.asset_id === assetIds[i] && Object.keys(row).length === 2);
      if (row.window === null) return null;
      const window = record(row.window);
      requireValid(typeof window.covered_by === 'number' && Number.isSafeInteger(window.covered_by) &&
        window.covered_by >= 0 && Array.isArray(window.gaps));
      let cursor = start;
      const gaps = window.gaps.map(value => {
        const gap = record(value);
        requireValid(typeof gap.start === 'string' && typeof gap.end === 'string' && stamp(gap.start) && stamp(gap.end));
        const from = Date.parse(gap.start), until = Date.parse(gap.end);
        requireValid(from >= cursor && until > from && until <= end);
        cursor = until;
        return { start:gap.start, end:gap.end };
      });
      requireValid(window.covered_by > 0 || gaps.length === 1 && Date.parse(gaps[0]!.start) === start && cursor === end);
      return { gaps, coveredBy:window.covered_by };
    });
    requireValid(raw.partial === results.some(row => !row || row.gaps.length > 0));
    return results;
  }
  assignments(org:string, asset:string, cursor:string, signal?:AbortSignal) {
    return this.#page(org,'fleet/assets/'+identifier(asset)+'/assignments/list',cursor,'', v => {
      requireValid(isUuid(v.assignment_id) && v.asset_id === asset && isUuid(v.employee_id) && code(PERIODS,v.state) &&
        code(ROLES,v.kind) && stamp(v.valid_from) && (v.valid_to === undefined || stamp(v.valid_to)));
      return v as unknown as Assignment;
    },signal);
  }
  async send(org:string, action:Action, operation:string, signal?:AbortSignal):Promise<string> {
    const write = async (path:string, body:Row) => {
      const raw = await this.#post(org,path,{...body, schema_version:1, operation_id:identifier(operation)},signal);
      requireValid(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean');
      return raw;
    };
    if (action.type === 'unit') {
      const result = await write('units/create',{name:action.name,code:action.code});
      requireValid(isUuid(result.unit_id) && result.state === 'ACTIVE' && revision(result.revision));
      return result.unit_id;
    }
    const prefix = 'fleet/assets/' + ('asset' in action ? identifier(action.asset)+'/' : '');
    let result:Row;
    switch (action.type) {
      case 'create': result = await write(prefix+'create',action.profile); break;
      case 'change': result = await write(prefix+'change',{...action.profile,revision:action.revision}); break;
      case 'activate': result = await write(prefix+'activate',{revision:action.revision}); break;
      case 'meter':
        result = await write(prefix+'meters/install',{revision:action.revision, opening_reading_id:identifier(action.reading),
          kind:action.kind,label:INSTALLED[action.kind],opening_value:action.value,occurred_at:action.instant,
          entry_zone:action.zone,device_offset_seconds:action.offset,method:'TYPED'});
        requireValid(isUuid(result.meter_id) && isUuid(result.segment_id) && result.opening_reading_id === action.reading);
        break;
      case 'assign': {
        const ids = action.people.map(identifier);
        if (!ids.length || ids.length > 100 || new Set(ids).size !== ids.length || action.kind === 'PRIMARY' && ids.length !== 1 ||
          action.kind !== 'PRIMARY' && action.replace || action.kind === 'TEMPORARY' && !action.until) throw new ApiError('invalid');
        result = await write(prefix+'assignments/create',{kind:action.kind,employee_ids:ids,...(action.replace && {replace_primary:true}),
          ...(action.reason && {reason:action.reason}),...(action.until && {valid_to:action.until})});
        requireValid(Array.isArray(result.assignment_ids) && result.assignment_ids.length === ids.length &&
          new Set(result.assignment_ids).size === ids.length && result.assignment_ids.every(isUuid));
        break;
      }
      case 'end':
        result = await write(prefix+'assignments/'+identifier(action.assignment)+'/end',action.reason ? {reason:action.reason} : {});
        requireValid(Array.isArray(result.assignment_ids) && result.assignment_ids.length === 1 && result.assignment_ids[0] === action.assignment);
        break;
    }
    requireValid(isUuid(result.asset_id) && (!('asset' in action) || result.asset_id === action.asset));
    if ('revision' in action) requireValid(revision(result.revision) && Number(result.revision) > action.revision);
    if (action.type === 'create') requireValid(result.state === 'DRAFT' && revision(result.revision));
    if (action.type === 'activate') requireValid(result.state === 'ACTIVE');
    return result.asset_id;
  }
}

// Only a transport failure leaves the original immutable intent available for explicit replay.
export class FleetCommands {
  #scope = new AbortController();
  #org = '';
  #intent: {action:Action; operation:string} | null = null;
  #sending = false;
  constructor(private readonly api:FleetApi) {}
  get pending() { return this.#intent !== null; }
  select(org:string) {
    this.#scope.abort();
    this.#scope = new AbortController();
    this.#org = org;
    this.#intent = null;
    this.#sending = false;
  }
  async submit(action:Action) {
    if (this.pending || !this.#org) throw new ApiError('denied');
    this.#intent = {action:structuredClone(action), operation:crypto.randomUUID()};
    return this.retry();
  }
  async retry() {
    const current = this.#intent;
    if (!current || this.#sending) throw new ApiError('denied');
    const signal = this.#scope.signal;
    this.#sending = true;
    try {
      const id = await this.api.send(this.#org,current.action,current.operation,signal);
      if (signal.aborted) throw new ApiError('cancelled');
      this.#intent = null;
      return {id,action:current.action};
    } catch (error) {
      if (signal.aborted) throw new ApiError('cancelled');
      if (error instanceof ApiError && !['unavailable','limited'].includes(error.kind)) this.#intent = null;
      throw error;
    } finally {
      if (!signal.aborted) this.#sending = false;
    }
  }
}

// One tank may accept several fuels. Each projection visits a tank once,
// irrespective of the number of eligible products.
export function tankPlan(assets: Asset[], product: string) {
  const totals = new Map<string, bigint>();
  const items: { asset: Asset; volumes: Map<string, bigint> }[] = [];
  let unknown = 0;
  for (const asset of assets) {
    if (asset.state !== 'ACTIVE' || asset.kind === 'IMPLEMENT') continue;
    const volumes = new Map<string, bigint>();
    if (!asset.tanks.length) unknown++;
    for (const tank of asset.tanks) {
      if (product && !tank.products.includes(product)) continue;
      const amount = BigInt(tank.capacity_milli);
      volumes.set(tank.unit, (volumes.get(tank.unit) ?? 0n) + amount);
      totals.set(tank.unit, (totals.get(tank.unit) ?? 0n) + amount);
    }
    if (volumes.size) items.push({ asset, volumes });
  }
  return { items, totals, unknown };
}

// Authorized assignment periods are half-open. Never infer an uncovered
// interval when an omitted page could supply a driver.
export function driverWindow(assignments: Assignment[], start: number, end: number, partial: boolean) {
  if (partial || !Number.isFinite(start) || !Number.isFinite(end) || end <= start) return null;
  const windows = assignments.filter(a => a.state !== 'ENDED').map(a => ({
    start: Date.parse(a.valid_from), end: a.valid_to ? Date.parse(a.valid_to) : end, open: !a.valid_to,
  })).sort((a, b) => a.start - b.start);
  const gaps: { start: string; end: string }[] = [];
  function gap(from: number, until: number) {
    gaps.push({ start: new Date(from).toISOString(), end: new Date(until).toISOString() });
  }
  let cursor = start, coveredBy = 0;
  for (const range of windows) {
    if (!Number.isFinite(range.start) || !Number.isFinite(range.end) || !range.open && range.end <= range.start) return null;
    if (range.start >= end || range.end <= start) continue;
    coveredBy++;
    if (range.start > cursor) gap(cursor, range.start);
    cursor = Math.max(cursor, range.end);
  }
  if (cursor < end) gap(cursor, end);
  return { gaps, coveredBy };
}
