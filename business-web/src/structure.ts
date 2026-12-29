import { ApiError, type CompanyTransport } from './api.js';
import { EmployeeAccessApi } from './employees.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive } from './reviewqueue.js';

const MANAGE = 'org.structure.manage', PEOPLE = 'idn.employee.read';
export const KIND = { units: 'Unidades', 'cost-centres': 'Centros de custo', teams: 'Equipes' };
export const STATE = { ACTIVE: 'Ativos', ARCHIVED: 'Arquivados' };
export const MOVE = { archive: 'Arquivar', restore: 'Restaurar' };
export type Kind = keyof typeof KIND;
type Condition = keyof typeof STATE;
const ACK: Record<Kind, string> = { units: 'unit_id', 'cost-centres': 'cost_centre_id', teams: 'team_id' };
const NOUN: Record<Kind, string> = { units: 'Unidade', 'cost-centres': 'Centro de custo', teams: 'Equipe' };

export interface Entry { id: string; name: string; code: string; zone: string; establishment: string; city: string; unit: string; state: Condition; revision: number }
export interface Member { employee: string; name: string; since: string }
interface Choice { id: string; name: string }
export interface Fields { name: string; code?: string; zone?: string; unit?: string }
interface State {
  kind: Kind; filter: Condition; items: Entry[]; cursor: string; item: Entry | null;
  units: Choice[]; members: Member[]; membersCursor: string; people: Choice[]; peopleSearch: string; peopleCursor: string; saved: string;
}
const initial = (): State => ({ kind: 'units', filter: 'ACTIVE', items: [], cursor: '', item: null, units: [], members: [], membersCursor: '', people: [], peopleSearch: '', peopleCursor: '', saved: '' });
const label = (v: unknown): v is string => typeof v === 'string' && v.trim() === v && v !== '' && [...v].length <= 120 && !/[\p{Cc}\p{Cs}]/u.test(v);
const text = (v: unknown, limit: number): v is string => typeof v === 'string' && v.length <= limit;

export function parseEntry(kind: Kind, raw: unknown): Entry {
  const v = record(raw), code = v.code ?? '', unit = v.unit_id ?? '', establishment = v.establishment_id ?? '';
  check(isUuid(v.id) && label(v.name) && known(STATE, v.state) && positive(v.revision) && isDataMode(v.data_mode) && text(code, 480) &&
    (kind === 'teams' ? unit === '' || isUuid(unit) : label(code)) && (establishment === '' || isUuid(establishment)));
  const zone = v.time_zone ?? '', city = v.municipality_code ?? '';
  check(kind !== 'units' || text(zone, 128) && zone !== '' && typeof city === 'string' && /^(?:[1-9]\d{6})?$/.test(city));
  return { id: v.id, name: v.name, code, zone: String(zone), city: String(city), establishment, unit: String(unit), state: v.state, revision: v.revision };
}

// EMP-ORG-015. One register at a time. Every change names the revision that
// the person saw, and the server decides whether a record may be archived.
export class Structure extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Structure['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], initial);
  }
  get people(): boolean { return this.has(PEOPLE); }
  protected override refused(error: ApiError): string {
    if (error.code === 'LAST_UNIT') return 'A empresa precisa manter pelo menos uma unidade ativa.';
    if (error.code === 'STRUCTURE_IN_USE') return 'Este cadastro ainda está em uso por funcionários, veículos, orçamentos ou operações abertas. Transfira ou encerre esses vínculos antes de arquivar.';
    if (error.fields.includes('code')) return 'Este código já está em uso ou foi usado por outro cadastro.';
    if (error.fields.includes('name')) return 'Já existe um cadastro ativo com este nome.';
    return super.refused(error);
  }
  // A refused value or a record in use changed nothing, so the person keeps
  // the list and the form. Any other refusal keeps only the chosen register.
  protected override kept(error: ApiError): Partial<State> {
    const { authority: _authority, busy: _busy, message: _message, ...shown } = this.state;
    if (error.kind === 'invalid' || error.code === 'LAST_UNIT' || error.code === 'STRUCTURE_IN_USE') return shown;
    return { kind: shown.kind, filter: shown.filter };
  }
  async #page(base: string, kind: Kind, filter: Condition, cursor: string, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + kind + '/list', { limit: 50, state: filter, ...(cursor && { cursor }) }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= 50 && text(raw.next_cursor, 8192) && (!raw.next_cursor || raw.next_cursor !== cursor));
    const items = raw.items.map(v => parseEntry(kind, v));
    check(items.every(v => v.state === filter));
    return { items, cursor: raw.next_cursor };
  }
  async #choices(base: string, signal: AbortSignal): Promise<Choice[]> {
    const units: Choice[] = [];
    let cursor = '';
    do {
      const page = await this.#page(base, 'units', 'ACTIVE', cursor, signal);
      units.push(...page.items.map(v => ({ id: v.id, name: v.name + ' · ' + v.code })));
      cursor = page.cursor;
    } while (cursor && units.length < 500);
    return units;
  }
  async list(kind = this.state.kind, filter = this.state.filter, append = false): Promise<void> {
    const cursor = append ? this.state.cursor : '';
    if (this.locked || !known(KIND, kind) || !known(STATE, filter) || append && !cursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, kind, filter, cursor, signal);
      const items = [...(append ? this.state.items : []), ...page.items];
      check(new Set(items.map(v => v.id)).size === items.length);
      const units = kind === 'teams' && !append ? await this.#choices(base, signal) : this.state.units;
      return { ...initial(), kind, filter, items, cursor: page.cursor, units, message: items.length ? '' : 'Nenhum registro nesta consulta.' };
    });
  }
  async #members(base: string, team: string, cursor: string, signal: AbortSignal) {
    const raw = await this.api.privatePost(base + 'teams/' + team + '/members/list', { limit: 20, state: 'ACTIVE', ...(cursor && { cursor }) }, signal);
    check(Array.isArray(raw.items) && raw.items.length <= 20 && text(raw.next_cursor, 8192) && (!raw.next_cursor || raw.next_cursor !== cursor));
    const org = this.state.authority!.organization.id, source = new EmployeeAccessApi(this.api);
    const members = await Promise.all(raw.items.map(async value => {
      const v = record(value);
      check(v.team_id === team && isUuid(v.employee_id) && v.state === 'ACTIVE' && instant(v.started_at));
      const name = this.people ? (await source.employee(org, v.employee_id, signal)).displayName : '';
      return { employee: v.employee_id, name: name || 'Funcionário sem nome', since: v.started_at };
    }));
    return { members, membersCursor: raw.next_cursor };
  }
  async #open(base: string, kind: Kind, id: string, signal: AbortSignal) {
    const item = parseEntry(kind, await this.api.privatePost(base + kind + '/' + id + '/read', {}, signal));
    check(item.id === id);
    const links = kind === 'teams' ? await this.#members(base, id, '', signal) : { members: [], membersCursor: '' };
    return { item, ...links, items: this.state.items.map(v => v.id === id ? item : v).filter(v => v.state === this.state.filter) };
  }
  async open(id: string): Promise<void> {
    const { kind, items } = this.state;
    if (this.locked || !items.some(v => v.id === id)) return;
    await this.run(async (base, signal) => ({ ...await this.#open(base, kind, id, signal), people: [], peopleCursor: '', message: '' }));
  }
  async moreMembers(): Promise<void> {
    const { item, membersCursor, members } = this.state;
    if (this.locked || !item || !membersCursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#members(base, item.id, membersCursor, signal);
      const all = [...members, ...page.members];
      check(new Set(all.map(v => v.employee)).size === all.length);
      return { members: all, membersCursor: page.membersCursor, message: '' };
    });
  }
  async findPeople(append = false, search = ''): Promise<void> {
    if (append) search = this.state.peopleSearch;
    const { authority, item, people, peopleCursor } = this.state;
    if (this.locked || !authority || !item || this.state.kind !== 'teams' || !this.people || append && !peopleCursor) return;
    await this.run(async (_, signal) => {
      const page = await new EmployeeAccessApi(this.api).employees(authority.organization.id, 'ACTIVE', append ? peopleCursor : '', signal, search ? { search } : {});
      const all = [...(append ? people : []), ...page.items.map(v => ({ id: v.id, name: [v.displayName, v.registrationNumber, v.jobTitle].filter(Boolean).join(' · ') || 'Funcionário sem nome' }))];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { people: all, peopleSearch: search, peopleCursor: page.nextCursor, message: all.length ? '' : 'Nenhum funcionário ativo.' };
    });
  }
  #valid(kind: Kind, v: Fields): boolean {
    return label(v.name) && (kind === 'teams' ? !v.unit || this.state.units.some(u => u.id === v.unit) || v.unit === this.state.item?.unit : label(v.code)) &&
      (kind !== 'units' || v.zone === undefined || v.zone === '' || /^[A-Za-z0-9_+\-/]{1,128}$/.test(v.zone));
  }
  // Absent unit fields would be cleared by the server, so an edit returns
  // the stored establishment and municipality unchanged.
  #body(kind: Kind, v: Fields, item: Entry | null): Record<string, unknown> {
    if (kind === 'teams') return { name: v.name, unit_id: v.unit ?? '' };
    if (kind === 'cost-centres') return { name: v.name, code: v.code };
    return { name: v.name, code: v.code, time_zone: v.zone || item?.zone || '', establishment_id: item?.establishment ?? '', municipality_code: item?.city ?? '' };
  }
  #ack(kind: Kind, raw: Record<string, unknown>, id = ''): string {
    const found = raw[ACK[kind]];
    check(isUuid(found) && (!id || found === id) && known(STATE, raw.state) && positive(raw.revision) && typeof raw.replayed === 'boolean');
    return found;
  }
  async create(fields: Fields, operation: string): Promise<void> {
    const { kind } = this.state;
    if (this.locked || !this.active || !isUuid(operation)) return;
    if (!this.#valid(kind, fields)) { this.message('Preencha os campos com até 120 caracteres, em uma linha.'); return; }
    const body = { schema_version: 1, operation_id: operation, ...this.#body(kind, fields, null) };
    await this.run(async (base, signal, received) => {
      const id = this.#ack(kind, await this.api.privatePost(base + kind + '/create', body, signal));
      received();
      const page = await this.#page(base, kind, 'ACTIVE', '', signal);
      return { ...page, filter: 'ACTIVE' as const, item: null, members: [], membersCursor: '', saved: id, message: NOUN[kind] + ': cadastro salvo.' };
    }, true);
  }
  async change(fields: Fields, operation: string): Promise<void> {
    const { kind, item } = this.state;
    if (this.locked || !this.active || !item || !isUuid(operation)) return;
    if (!this.#valid(kind, fields)) { this.message('Preencha os campos com até 120 caracteres, em uma linha.'); return; }
    await this.#write(kind, item, '/change', { ...this.#body(kind, fields, item) }, operation, 'Alterações salvas.');
  }
  async move(action: keyof typeof MOVE, operation: string): Promise<void> {
    const { kind, item } = this.state;
    if (this.locked || !this.active || !item || !isUuid(operation) || !known(MOVE, action) || (action === 'archive') !== (item.state === 'ACTIVE')) return;
    await this.#write(kind, item, '/' + action, {}, operation, action === 'archive' ? 'Cadastro arquivado. O histórico foi mantido.' : 'Cadastro restaurado.');
  }
  async link(action: 'add' | 'remove', employee: string, operation: string): Promise<void> {
    const { kind, item, members, people } = this.state;
    if (this.locked || !this.active || kind !== 'teams' || item?.state !== 'ACTIVE' || !isUuid(operation) ||
        (action === 'add' ? !people.some(v => v.id === employee) : !members.some(v => v.employee === employee))) return;
    if (action === 'add' && members.some(v => v.employee === employee)) { this.message('Este funcionário já faz parte da equipe.'); return; }
    await this.#write(kind, item, '/members/' + employee + '/' + action, {}, operation, action === 'add' ? 'Funcionário incluído na equipe.' : 'Funcionário retirado da equipe.');
  }
  async #write(kind: Kind, item: Entry, tail: string, fields: Record<string, unknown>, operation: string, message: string): Promise<void> {
    const body = { schema_version: 1, operation_id: operation, revision: item.revision, ...fields };
    await this.run(async (base, signal, received) => {
      this.#ack(kind, await this.api.privatePost(base + kind + '/' + item.id + tail, body, signal), item.id);
      received();
      return { ...await this.#open(base, kind, item.id, signal), saved: operation, message };
    }, true);
  }
}
