import { ApiError, type CompanyTransport } from './api.js';
import { EmployeeAccessApi } from './employees.js';
import { type Asset, FleetApi, PERIODS, STATES } from './fleet.js';
import { MissionBoardApi } from './missions.js';
import { type Authority, isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';
import { supplierNames, type SupplierName } from './suppliers.js';

const READ = 'fleet.asset.read', MANAGE = 'fleet.asset.manage', BOOK = 'fleet.reservation.manage', PEOPLE = 'idn.employee.read', NAMES = 'org.settings.read';
export const DISPOSAL = { SALE: 'Venda', WRITE_OFF: 'Perda total ou sucata', RETURN_TO_HOLDER: 'Devolução ao proprietário' };
export const BLOCK = { ADMINISTRATIVE: 'Administrativo', SAFETY: 'Segurança', DOCUMENT: 'Documentação', INVESTIGATION: 'Apuração', LENT_OUT: 'Emprestado' };
export const BOOKING = { REQUESTED: 'Aguardando confirmação', CONFIRMED: 'Confirmada', FULFILLED: 'Utilizada', CANCELLED: 'Cancelada', NO_SHOW: 'Não utilizada', EXPIRED: 'Vencida sem confirmação' };
export const MOVE = { SCHEDULED: 'Agendada', APPLIED: 'Feita', CANCELLED: 'Desfeita antes do início' };
export const TENURE = { OWNED: 'Próprio', LEASED: 'Arrendado', RENTED: 'Alugado', THIRD_PARTY: 'De terceiro', LOANED: 'Emprestado à empresa' };
export const COMMAND = { DEACTIVATE: 'Retirado de uso', REACTIVATE: 'Voltou ao uso', DISPOSE: 'Baixado', REVERT_DISPOSAL: 'Baixa desfeita', ARCHIVE: 'Arquivado' };
const FROM = { DEACTIVATE: ['ACTIVE'], REACTIVATE: ['INACTIVE'], DISPOSE: ['ACTIVE', 'INACTIVE'], REVERT_DISPOSAL: ['DISPOSED'], ARCHIVE: ['DISPOSED'], DISCARD: ['DRAFT'] };
const ROUTE = { DEACTIVATE: 'deactivate', REACTIVATE: 'reactivate', DISPOSE: 'dispose', REVERT_DISPOSAL: 'disposal/revert', ARCHIVE: 'archive', DISCARD: 'discard' };
const RESULT = { DEACTIVATE: 'INACTIVE', REACTIVATE: 'ACTIVE', DISPOSE: 'DISPOSED', REVERT_DISPOSAL: 'INACTIVE', ARCHIVE: 'ARCHIVED', DISCARD: '' };
const DONE: Record<Change, string> = {
  DEACTIVATE: 'Veículo retirado de uso. Novas missões ficam bloqueadas.', REACTIVATE: 'Veículo de volta ao uso.', DISPOSE: 'Baixa registrada. O histórico do veículo foi mantido.',
  REVERT_DISPOSAL: 'Baixa desfeita. O veículo está inativo; reative-o para voltar a usar.', ARCHIVE: 'Veículo arquivado. A placa e o número de frota podem ser usados em outro cadastro.', DISCARD: 'Rascunho descartado.',
};
export type Change = keyof typeof FROM;
export type AssetState = keyof typeof STATES;
export interface Step { revision: number; what: string; at: string; reason: string; disposal: string; disposedAt: string }
export interface Booking { id: string; person: string; purpose: string; from: string; to: string; state: keyof typeof BOOKING; note: string }
export interface Hold { id: string; kind: keyof typeof BLOCK; note: string; from: string; to: string; removed: string; reason: string }
export interface Link { id: string; implement: string; powered: string; state: keyof typeof PERIODS; from: string; to: string; reason: string }
export interface Belonging { id: string; name: string; from: string; to: string }
export interface Move { id: string; unit: string; centre: string; at: string; reason: string; state: keyof typeof MOVE; undone: string }
export interface Tenure { id: string; kind: keyof typeof TENURE; supplier: string; contract: string; from: string; to: string; end: string }
interface Person { id: string; name: string }
interface State {
  filter: AssetState; items: Asset[]; cursor: string; item: Asset | null; steps: Step[]; bookings: Booking[]; blocks: Hold[]; links: Link[];
  names: Record<string, string>; pairs: Person[]; pairsCursor: string; belonging: { units: Belonging[]; centres: Belonging[]; moves: Move[]; places: Person[]; costs: Person[]; partial: boolean } | null;
  held: { periods: Tenure[]; cursor: string; suppliers: SupplierName[] } | null;
  more: { steps: string; bookings: string; blocks: string; links: string }; people: Person[]; peopleCursor: string; evaluated: string; saved: string;
}
const nothing = () => ({ steps: '', bookings: '', blocks: '', links: '' });
const initial = (): State => ({ filter: 'ACTIVE', items: [], cursor: '', item: null, steps: [], bookings: [], blocks: [], links: [], names: {}, pairs: [], pairsCursor: '', belonging: null, held: null, more: nothing(), people: [], peopleCursor: '', evaluated: '', saved: '' });
const when = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{1,9})?(?:Z|[+-]\d\d:\d\d)$/.test(v) && Number.isFinite(Date.parse(v));
const maybe = (v: unknown): v is string | undefined => v === undefined || when(v);
const note = (v: unknown): v is string | undefined => v === undefined || validReason(v, false);

export function parseStep(raw: unknown): Step {
  const v = record(raw);
  check(positive(v.revision) && known(COMMAND, v.command) && known(STATES, v.from_state) && known(STATES, v.to_state) && validReason(v.reason, false) &&
    when(v.recorded_at) && maybe(v.disposed_at) && (v.disposal_kind === undefined || known(DISPOSAL, v.disposal_kind)));
  return { revision: v.revision, what: COMMAND[v.command], at: v.recorded_at, reason: v.reason, disposal: v.disposal_kind ? DISPOSAL[v.disposal_kind] : '', disposedAt: v.disposed_at ?? '' };
}
export function parseBooking(raw: unknown, asset: string): Booking {
  const v = record(raw);
  check(isUuid(v.reservation_id) && v.asset_id === asset && (v.employee_id === undefined || isUuid(v.employee_id)) && validReason(v.purpose) &&
    when(v.starts_at) && when(v.ends_at) && Date.parse(v.starts_at) < Date.parse(v.ends_at) && known(BOOKING, v.state) && note(v.end_reason));
  return { id: v.reservation_id, person: v.employee_id ?? '', purpose: v.purpose, from: v.starts_at, to: v.ends_at, state: v.state, note: v.end_reason ?? '' };
}
export function parseHold(raw: unknown, asset: string): Hold {
  const v = record(raw);
  check(isUuid(v.block_id) && v.asset_id === asset && known(BLOCK, v.reason_kind) && note(v.note) && when(v.valid_from) && maybe(v.valid_to) &&
    maybe(v.removed_at) && note(v.removal_reason));
  return { id: v.block_id, kind: v.reason_kind, note: v.note ?? '', from: v.valid_from, to: v.valid_to ?? '', removed: v.removed_at ?? '', reason: v.removal_reason ?? '' };
}
export function parseLink(raw: unknown, asset: string): Link {
  const v = record(raw);
  check(isUuid(v.attachment_id) && isUuid(v.implement_id) && isUuid(v.powered_asset_id) && v.implement_id !== v.powered_asset_id &&
    [v.implement_id, v.powered_asset_id].includes(asset) && known(PERIODS, v.state) && when(v.valid_from) && maybe(v.valid_to) && note(v.detach_reason));
  return { id: v.attachment_id, implement: v.implement_id, powered: v.powered_asset_id, state: v.state, from: v.valid_from, to: v.valid_to ?? '', reason: v.detach_reason ?? '' };
}
export function parseBelonging(raw: unknown, key: 'unit_id' | 'cost_centre_id', names: Person[]): Belonging {
  const v = record(raw), id = v[key];
  check(isUuid(id) && when(v.valid_from) && maybe(v.valid_to));
  return { id, name: names.find(n => n.id === id)?.name ?? '', from: v.valid_from, to: v.valid_to ?? '' };
}

export function parseMove(raw: unknown): Move {
  const v = record(raw);
  check(isUuid(v.transfer_id) && isUuid(v.unit_id) && (v.cost_centre_id === undefined || isUuid(v.cost_centre_id)) && when(v.effective_at) &&
    validReason(v.reason) && known(MOVE, v.state) && (v.cancelled_at !== undefined) === (v.state === 'CANCELLED') && maybe(v.cancelled_at) && note(v.cancel_reason));
  return { id: v.transfer_id, unit: v.unit_id, centre: v.cost_centre_id ?? '', at: v.effective_at, reason: v.reason, state: v.state, undone: v.cancel_reason ?? '' };
}

const day = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d\d-\d\d$/.test(v) && !Number.isNaN(Date.parse(v)) && new Date(v).toISOString().startsWith(v);
export function parseTenure(raw: unknown): Tenure {
  const v = record(raw), owned = v.kind === 'OWNED';
  check(isUuid(v.tenure_id) && known(TENURE, v.kind) && (owned ? v.supplier_id === undefined && v.supplier_name === undefined : isUuid(v.supplier_id) && validReason(v.supplier_name)) &&
    note(v.contract_reference) && when(v.starts_at) && maybe(v.ends_at) && (v.expected_end === undefined || day(v.expected_end)));
  return { id: v.tenure_id, kind: v.kind, supplier: owned ? '' : v.supplier_name as string, contract: v.contract_reference ?? '', from: v.starts_at, to: v.ends_at ?? '', end: v.expected_end ?? '' };
}

// EMP-FLEET-003, 004, 007 and 008. One vehicle at a time: what it is now, why it
// changed, who booked it and what blocks it. The server owns every rule; a
// change always names the revision that the person saw.
export class Vehicles extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Vehicles['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [READ], initial);
  }
  get manages(): boolean { return this.active && this.has(MANAGE); }
  get books(): boolean { return this.active && this.has(BOOK); }
  can(change: Change): boolean { return this.manages && !!this.state.item && FROM[change].includes(this.state.item.state); }
  get bookable(): boolean { return this.books && this.state.item?.state === 'ACTIVE'; }
  get blockable(): boolean { return this.books && ['ACTIVE', 'INACTIVE'].includes(this.state.item?.state ?? ''); }
  get acquirable(): boolean { return this.manages && ['DRAFT', 'ACTIVE', 'INACTIVE'].includes(this.state.item?.state ?? ''); }
  get linkable(): boolean { return this.manages && ['ACTIVE', 'INACTIVE'].includes(this.state.item?.state ?? ''); }
  get movable(): boolean { return this.linkable && !!this.state.belonging && !this.state.belonging.partial; }
  // The place the next transfer starts from: the open period of each list.
  get place(): { unit: string; centre: string } {
    const open = (all: Belonging[] = []) => all.find(v => !v.to)?.id ?? '';
    return { unit: open(this.state.belonging?.units), centre: open(this.state.belonging?.centres) };
  }
  get standing(): Move | undefined { return this.state.belonging?.moves.find(v => v.state !== 'CANCELLED'); }
  protected override refused(error: ApiError): string {
    if (error.code === 'ASSET_HAS_OPEN_OPERATIONS') return 'Este veículo tem viagem, missão ou ordem de serviço aberta. Encerre essas operações antes de continuar.';
    if (error.code === 'RESERVATION_CONFLICT') return 'O veículo já está reservado ou bloqueado nesse período, ou está na oficina. Escolha outro horário. Se ele foi para a oficina, nenhum horário serve até alguém registrar a volta: na ordem de serviço, use “Liberar veículo”.';
    if (error.code === 'ASSET_IDENTIFIER_TAKEN') return 'Outro veículo já usa esta placa ou este número de frota.';
    if (error.kind === 'invalid' && ['active_unit', 'tanks', 'meters', 'unit_id'].some(f => error.fields.includes(f))) return 'Faltam a unidade, o tanque ou o medidor. Complete o cadastro em Frota antes de reativar.';
    return super.refused(error);
  }
  // A refusal that changed nothing keeps the vehicle and the form on screen.
  protected override kept(error: ApiError): Partial<State> {
    const { authority: _authority, busy: _busy, message: _message, ...shown } = this.state;
    return error.kind === 'invalid' || error.code === 'ASSET_HAS_OPEN_OPERATIONS' || error.code === 'RESERVATION_CONFLICT' ? shown : { filter: shown.filter };
  }
  async list(filter = this.state.filter, append = false): Promise<void> {
    const { authority, cursor, items } = this.state;
    if (this.locked || !authority || !known(STATES, filter) || append && (!cursor || filter !== this.state.filter)) return;
    await this.run(async (_, signal) => {
      const page = await new FleetApi(this.api).assets(authority.organization.id, filter, append ? cursor : '', signal);
      const all = [...(append ? items : []), ...page.items];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { ...initial(), filter, items: all, cursor: page.nextCursor, message: all.length ? '' : 'Nenhum veículo nesta situação.' };
    });
  }
  async #page<T>(path: string, cursor: string, parse: (raw: unknown) => T, signal: AbortSignal, limit = 20) {
    const raw = await this.api.privatePost(path, { limit, ...(cursor && { cursor }) }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= limit && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 2048 &&
      (!raw.next_cursor || raw.next_cursor !== cursor) && maybe(raw.evaluated_at));
    return { items: raw.items.map(parse), cursor: raw.next_cursor, evaluated: raw.evaluated_at ?? '' };
  }
  async #read(base: string, id: string, signal: AbortSignal) {
    const at = base + 'fleet/assets/' + id + '/';
    const [item, steps, bookings, blocks, links] = await Promise.all([
      new FleetApi(this.api).detail(this.state.authority!.organization.id, id, signal),
      this.#page(at + 'lifecycle/list', '', parseStep, signal),
      this.#page(at + 'reservations/list', '', v => parseBooking(v, id), signal),
      this.#page(at + 'blocks/list', '', v => parseHold(v, id), signal),
      this.#page(at + 'attachments/list', '', v => parseLink(v, id), signal),
    ]);
    return { item, steps: steps.items, bookings: bookings.items, blocks: blocks.items, links: links.items, evaluated: bookings.evaluated,
      names: await this.#names(links.items, item, signal), pairs: [], pairsCursor: '', belonging: null, held: null,
      more: { steps: steps.cursor, bookings: bookings.cursor, blocks: blocks.cursor, links: links.cursor },
      items: this.state.items.map(v => v.id === id ? item : v).filter(v => v.state === this.state.filter) };
  }
  // The list names only identifiers. Each one is read with this person's own
  // access, so an equipment of another unit stays without a name.
  async #names(links: Link[], item: Asset, signal: AbortSignal): Promise<Record<string, string>> {
    const names: Record<string, string> = { ...this.state.names, ...Object.fromEntries(this.state.items.map(v => [v.id, v.name])), [item.id]: item.name };
    const missing = [...new Set(links.flatMap(v => [v.implement, v.powered]))].filter(id => !names[id]).slice(0, 10);
    const source = new FleetApi(this.api), org = this.state.authority!.organization.id;
    await Promise.all(missing.map(async id => {
      try { names[id] = (await source.detail(org, id, signal)).name; }
      catch (e) { if (!(e instanceof ApiError) || e.kind !== 'denied') throw e; }
    }));
    return names;
  }
  async open(id: string): Promise<void> {
    if (this.locked || !this.state.items.some(v => v.id === id)) return;
    await this.run(async (base, signal) => ({ ...await this.#read(base, id, signal), message: '' }));
  }
  // A vehicle selected on the fleet page may not be on the current agenda page.
  // Keep the list cursor intact and read its details under the very same context.
  async fromFleet(owner: Authority, id: string): Promise<void> {
    if (this.locked || this.state.authority !== owner || !isUuid(id)) return;
    await this.run(async (base, signal) => ({ ...await this.#read(base, id, signal), message: '' }));
  }
  async next(list: 'steps' | 'bookings' | 'blocks' | 'links'): Promise<void> {
    const { item, more } = this.state;
    if (this.locked || !item || !more[list]) return;
    await this.run(async (base, signal) => {
      const at = base + 'fleet/assets/' + item.id + '/', cursor = more[list], done = (next: string) => ({ more: { ...more, [list]: next }, message: '' });
      if (list === 'steps') { const p = await this.#page(at + 'lifecycle/list', cursor, parseStep, signal); return { ...done(p.cursor), steps: [...this.state.steps, ...p.items] }; }
      if (list === 'bookings') { const p = await this.#page(at + 'reservations/list', cursor, v => parseBooking(v, item.id), signal); return { ...done(p.cursor), bookings: [...this.state.bookings, ...p.items] }; }
      if (list === 'links') {
        const p = await this.#page(at + 'attachments/list', cursor, v => parseLink(v, item.id), signal);
        return { ...done(p.cursor), links: [...this.state.links, ...p.items], names: await this.#names(p.items, item, signal) };
      }
      const p = await this.#page(at + 'blocks/list', cursor, v => parseHold(v, item.id), signal);
      return { ...done(p.cursor), blocks: [...this.state.blocks, ...p.items] };
    });
  }
  async findPeople(append = false): Promise<void> {
    const { authority, people, peopleCursor } = this.state;
    if (this.locked || !authority || !this.bookable || !this.has(PEOPLE) || append && !peopleCursor) return;
    await this.run(async (_, signal) => {
      const page = await new EmployeeAccessApi(this.api).employees(authority.organization.id, 'ACTIVE', append ? peopleCursor : '', signal);
      const all = [...(append ? people : []), ...page.items.map(v => ({ id: v.id, name: [v.displayName, v.registrationNumber].filter(Boolean).join(' · ') || 'Funcionário sem nome' }))];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { people: all, peopleCursor: page.nextCursor, message: all.length ? '' : 'Nenhum funcionário ativo.' };
    });
  }
  async change(change: Change, operation: string, fields: { reason?: string; kind?: string; at?: string } = {}): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !isUuid(operation) || !this.can(change)) return;
    const explained = change === 'DEACTIVATE' || change === 'DISPOSE' || change === 'REVERT_DISPOSAL';
    if (explained && !validReason(fields.reason)) { this.message('Informe o motivo com até 280 caracteres.'); return; }
    if (change === 'DISPOSE' && (!known(DISPOSAL, fields.kind) || !when(fields.at))) { this.message('Informe o tipo e a data da baixa.'); return; }
    const body = { schema_version: 1, operation_id: operation, revision: item.revision,
      ...(explained && { reason: fields.reason }), ...(change === 'DISPOSE' && { kind: fields.kind, disposed_at: fields.at }) };
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + item.id + '/' + ROUTE[change], body, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === item.id && positive(raw.revision) &&
        (change === 'DISCARD' ? raw.discarded === true : raw.state === RESULT[change]));
      received();
      if (change === 'DISCARD') return { ...initial(), filter: this.state.filter, items: this.state.items.filter(v => v.id !== item.id), cursor: this.state.cursor, saved: operation, message: DONE[change] };
      return { ...await this.#read(base, item.id, signal), saved: operation, message: DONE[change] };
    }, true);
  }
  async acquired(at: string, operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.acquirable || !isUuid(operation)) return;
    if (!instant(at)) { this.message('Informe a data e a hora da aquisição.'); return; }
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + item.id + '/acquisition/record', { schema_version: 1, operation_id: operation, revision: item.revision, acquired_at: at }, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === item.id && raw.state === item.state && positive(raw.revision));
      received();
      return { ...await this.#read(base, item.id, signal), saved: operation, message: 'Data de aquisição registrada.' };
    }, true);
  }
  // Implements are picked for a vehicle or machine, and the other way around.
  async findPairs(append = false): Promise<void> {
    const { authority, item, pairs, pairsCursor } = this.state;
    if (this.locked || !authority || !item || !this.linkable || append && !pairsCursor) return;
    await this.run(async (_, signal) => {
      const source = new FleetApi(this.api), org = authority.organization.id;
      const [kind = '', from = ''] = append ? pairsCursor.split(' ') : [item.kind === 'IMPLEMENT' ? 'VEHICLE' : 'IMPLEMENT'];
      let page = await source.assets(org, 'ACTIVE', from, signal, kind as Asset['kind']), at: string = kind;
      if (kind === 'VEHICLE' && !page.items.length) { at = 'MACHINE'; page = await source.assets(org, 'ACTIVE', '', signal, 'MACHINE'); }
      const all = [...(append ? pairs : []), ...page.items.map(v => ({ id: v.id, name: [v.name, v.fleet_number, v.plate].filter(Boolean).join(' · ') }))];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { pairs: all, pairsCursor: page.nextCursor ? at + ' ' + page.nextCursor : at === 'VEHICLE' ? 'MACHINE ' : '',
        message: all.length ? '' : item.kind === 'IMPLEMENT' ? 'Nenhum veículo ou máquina em uso.' : 'Nenhum implemento em uso.' };
    });
  }
  async attach(other: string, from: string, operation: string): Promise<void> {
    const { item, pairs } = this.state;
    if (this.locked || !item || !this.linkable || !isUuid(operation)) return;
    if (!pairs.some(v => v.id === other) || from && !instant(from)) { this.message('Escolha o equipamento e confira o início.'); return; }
    const [implement, powered] = item.kind === 'IMPLEMENT' ? [item.id, other] : [other, item.id];
    await this.#link(implement + '/attachments/attach', { powered_asset_id: powered, ...(from && { valid_from: from }) }, implement, operation, 'Implemento engatado.');
  }
  async detach(id: string, reason: string, operation: string): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item || !this.manages || !isUuid(operation) || !this.state.links.some(v => v.id === id && v.state !== 'ENDED')) return;
    if (!validReason(reason, false)) { this.message('O motivo aceita até 280 caracteres, em uma linha.'); return; }
    await this.#link(item.id + '/attachments/' + id + '/detach', reason ? { reason } : {}, item.id, operation, 'Implemento desengatado.', id);
  }
  async #link(path: string, body: object, asset: string, operation: string, message: string, id = ''): Promise<void> {
    const { item } = this.state;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + path, { schema_version: 1, operation_id: operation, ...body }, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === asset && isUuid(raw.attachment_id) && (!id || raw.attachment_id === id));
      received();
      return { ...await this.#read(base, item!.id, signal), saved: operation, message };
    }, true);
  }
  async belongings(): Promise<void> {
    const { item } = this.state;
    if (this.locked || !item) return;
    await this.run(async (base, signal) => ({ belonging: await this.#belonging(base, item.id, signal), message: '' }));
  }
  async #belonging(base: string, id: string, signal: AbortSignal): Promise<State['belonging']> {
    const at = base + 'fleet/assets/' + id + '/', org = this.state.authority!.organization.id;
    const none = { items: [] }, named = this.whole(NAMES);
    const [units, centres] = await Promise.all([named ? new FleetApi(this.api).units(org, '', signal) : none,
      named ? new MissionBoardApi(this.api).costCentres(org, '', signal) : none]);
    const [byUnit, byCentre, moves] = await Promise.all([
      this.#page(at + 'unit-allocations/list', '', v => parseBelonging(v, 'unit_id', units.items), signal, 100),
      this.#page(at + 'cost-centre-allocations/list', '', v => parseBelonging(v, 'cost_centre_id', centres.items), signal, 100),
      this.#page(at + 'transfers/list', '', parseMove, signal, 100),
    ]);
    const plain = (all: { id: string; name: string }[]) => all.map(({ id, name }) => ({ id, name }));
    return { units: byUnit.items, centres: byCentre.items, moves: moves.items, places: plain(units.items), costs: plain(centres.items), partial: !!(byUnit.cursor || byCentre.cursor) };
  }
  // The whole destination travels, so what the person left as it was is said
  // too, and a transfer recorded meanwhile refuses this one.
  async move(fields: { unit: string; centre: string; at: string; reason: string }, operation: string): Promise<void> {
    const { belonging } = this.state, now = this.place;
    if (this.locked || !belonging || !this.movable || !isUuid(operation)) return;
    if (!belonging.places.some(v => v.id === fields.unit) && fields.unit !== now.unit || fields.centre && fields.centre !== now.centre && !belonging.costs.some(v => v.id === fields.centre)) return;
    if (fields.unit === now.unit && fields.centre === now.centre) { this.message('Escolha outra unidade ou outro centro de custo.'); return; }
    if (!validReason(fields.reason) || fields.at && !instant(fields.at)) { this.message('Informe o motivo com até 280 caracteres e confira a data.'); return; }
    await this.#transfer('create', { unit_id: fields.unit, cost_centre_id: fields.centre, ...(fields.at && { effective_at: fields.at }), reason: fields.reason, expected_transfer_id: this.standing?.id ?? '' },
      operation, operation, fields.at && Date.parse(fields.at) > Date.now() ? 'Transferência agendada.' : 'Veículo transferido. Os registros anteriores não mudam.');
  }
  async undoMove(id: string, operation: string): Promise<void> {
    if (this.locked || !this.movable || !isUuid(operation) || this.standing?.id !== id || this.standing.state !== 'SCHEDULED') return;
    await this.#transfer(id + '/cancel', {}, id, operation, 'Transferência agendada desfeita.');
  }
  // A member who covers only the unit the vehicle left can no longer open it.
  async #transfer(path: string, body: object, id: string, operation: string, message: string): Promise<void> {
    const { item } = this.state;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + item!.id + '/transfers/' + path, { schema_version: 1, operation_id: operation, ...body }, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === item!.id && raw.transfer_id === id && when(raw.effective_at));
      received();
      try { return { ...await this.#read(base, item!.id, signal), belonging: await this.#belonging(base, item!.id, signal), saved: operation, message }; }
      catch (e) {
        if (!(e instanceof ApiError) || e.kind !== 'denied') throw e;
        return { ...initial(), filter: this.state.filter, items: this.state.items.filter(v => v.id !== item!.id), cursor: this.state.cursor, saved: operation, message: message + ' Ele agora está fora do seu acesso.' };
      }
    }, true);
  }
  async holdings(append = false): Promise<void> {
    const { item, held } = this.state;
    if (this.locked || !item || append && !held?.cursor) return;
    await this.run(async (base, signal) => {
      if (!append) return { held: await this.#held(base, item.id, signal), message: '' };
      const page = await this.#page(base + 'fleet/assets/' + item.id + '/tenures/list', held!.cursor, parseTenure, signal);
      return { held: { ...held!, periods: [...held!.periods, ...page.items], cursor: page.cursor }, message: '' };
    });
  }
  async #held(base: string, id: string, signal: AbortSignal): Promise<State['held']> {
    const [page, suppliers] = await Promise.all([this.#page(base + 'fleet/assets/' + id + '/tenures/list', '', parseTenure, signal),
      this.acquirable ? supplierNames(this.api, this.state.authority!.organization.id, signal) : []]);
    return { periods: page.items, cursor: page.cursor, suppliers: suppliers.filter(v => !v.archived) };
  }
  // The period the person saw goes along, so a change made meanwhile refuses
  // this one. No stored period is written again.
  async hold(fields: { kind: string; supplier: string; contract: string; from: string; end: string }, operation: string): Promise<void> {
    const { item, held } = this.state, { kind } = fields;
    if (this.locked || !item || !held || !this.acquirable || !isUuid(operation) || !known(TENURE, kind)) return;
    const owned = kind === 'OWNED';
    if (!owned && !held.suppliers.some(v => v.id === fields.supplier)) { this.message('Escolha de quem é o veículo. Cadastre o dono em Fornecedores.'); return; }
    if (!owned && (!validReason(fields.contract, false) || fields.contract.length > 80 || fields.end && !day(fields.end))) { this.message('O contrato aceita até 80 caracteres. Confira também a data de término.'); return; }
    if (fields.from && (!instant(fields.from) || Date.parse(fields.from) > Date.now())) { this.message('O início não pode ficar no futuro.'); return; }
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + item.id + '/tenures/change', { schema_version: 1, operation_id: operation, kind,
        ...(!owned && { supplier_id: fields.supplier, ...(fields.contract && { contract_reference: fields.contract }), ...(fields.end && { expected_end: fields.end }) }),
        ...(fields.from && { starts_at: fields.from }), expected_tenure_id: held.periods[0]?.id ?? '' }, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === item.id && raw.tenure_id === operation && when(raw.starts_at));
      received();
      return { held: await this.#held(base, item.id, signal), saved: operation, message: 'Posse registrada. Os períodos anteriores não mudam.' };
    }, true);
  }
  async #write(path: string, body: object, key: 'reservation_id' | 'block_id', operation: string, message: string, id = ''): Promise<void> {
    const { item } = this.state;
    if (!item) return;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + 'fleet/assets/' + item.id + '/' + path, { schema_version: 1, operation_id: operation, ...body }, signal);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && raw.asset_id === item.id && isUuid(raw[key]) && (!id || raw[key] === id));
      received();
      return { ...await this.#read(base, item.id, signal), saved: operation, message };
    }, true);
  }
  async book(fields: { from: string; to: string; person: string; purpose: string; confirm: boolean }, operation: string): Promise<void> {
    if (this.locked || !this.bookable || !isUuid(operation)) return;
    if (!instant(fields.from) || !instant(fields.to) || Date.parse(fields.from) >= Date.parse(fields.to) || !validReason(fields.purpose)) {
      this.message('Informe início, fim depois do início e a finalidade com até 280 caracteres.'); return;
    }
    if (fields.person && !this.state.people.some(v => v.id === fields.person)) return;
    await this.#write('reservations/request', { starts_at: fields.from, ends_at: fields.to, purpose: fields.purpose, ...(fields.person && { employee_id: fields.person }), ...(fields.confirm && { confirm: true }) },
      'reservation_id', operation, fields.confirm ? 'Reserva confirmada.' : 'Reserva pedida. Falta confirmar.');
  }
  async decide(id: string, action: 'confirm' | 'cancel', operation: string, reason = ''): Promise<void> {
    const booking = this.state.bookings.find(v => v.id === id);
    if (this.locked || !this.books || !booking || !isUuid(operation) || !(booking.state === 'REQUESTED' || action === 'cancel' && booking.state === 'CONFIRMED')) return;
    if (!validReason(reason, false)) { this.message('O motivo aceita até 280 caracteres, em uma linha.'); return; }
    await this.#write('reservations/' + id + '/' + action, reason ? { reason } : {}, 'reservation_id', operation, action === 'confirm' ? 'Reserva confirmada.' : 'Reserva cancelada.', id);
  }
  async block(fields: { kind: string; note: string; from: string; to: string }, operation: string): Promise<void> {
    if (this.locked || !this.blockable || !isUuid(operation)) return;
    if (!known(BLOCK, fields.kind) || !validReason(fields.note, false) || [fields.from, fields.to].some(v => v && !instant(v)) || fields.from && fields.to && Date.parse(fields.from) >= Date.parse(fields.to)) {
      this.message('Confira o motivo e o período do bloqueio.'); return;
    }
    await this.#write('blocks/create', { reason_kind: fields.kind, ...(fields.note && { note: fields.note }), ...(fields.from && { valid_from: fields.from }), ...(fields.to && { valid_to: fields.to }) },
      'block_id', operation, 'Bloqueio registrado. Viagens em andamento continuam.');
  }
  async unblock(id: string, reason: string, operation: string): Promise<void> {
    if (this.locked || !this.books || !isUuid(operation) || !this.state.blocks.some(v => v.id === id && !v.removed)) return;
    if (!validReason(reason)) { this.message('Informe o motivo da liberação com até 280 caracteres.'); return; }
    await this.#write('blocks/' + id + '/remove', { reason }, 'block_id', operation, 'Veículo liberado.', id);
  }
}
