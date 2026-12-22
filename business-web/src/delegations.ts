import { type ApiError, type CompanyTransport } from './api.js';
import { ROLES } from './company.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';

const DAY = 86_400_000;
export const PASSED = { FLEET_MANAGER: ROLES.FLEET_MANAGER, SUPERVISOR: ROLES.SUPERVISOR, FINANCE: ROLES.FINANCE, APPROVER: ROLES.APPROVER };
export const PLACES = { ORG: 'Toda a empresa', UNIT: 'Unidade', COST_CENTRE: 'Centro de custo', TEAM: 'Equipe', ASSET: 'Veículo ou equipamento' };
export const STANDING = { SCHEDULED: 'Agendada', ACTIVE: 'Valendo', INEFFECTIVE: 'Sem efeito agora', ENDED: 'Encerrada' };
type Role = keyof typeof PASSED;
const label = (v: unknown): v is string => typeof v === 'string' && [...v].length <= 200 && !/[\p{Cc}\p{Cs}]/u.test(v);
export interface Person { id: string; name: string }
interface Place { scope: keyof typeof PLACES; target: string; name: string }

function person(raw: unknown): Person {
  const v = record(raw);
  check(isUuid(v.membership_id) && label(v.name));
  return { id: v.membership_id, name: v.name || 'Pessoa sem nome' };
}
function place(v: Record<string, unknown>, organization: string): Place {
  check(known(PLACES, v.scope_type) && isUuid(v.scope_target) && label(v.scope_name) && (v.scope_type === 'ORG') === (v.scope_target === organization));
  return { scope: v.scope_type, target: v.scope_target, name: v.scope_name };
}
export const placeName = (v: Place): string => PLACES[v.scope] + (v.name ? ' ' + v.name : '');
function parse(raw: unknown, organization: string) {
  const v = record(raw);
  check(isUuid(v.id) && known(PASSED, v.role) && instant(v.valid_from) && instant(v.valid_to) && Date.parse(v.valid_to) > Date.parse(v.valid_from) &&
    validReason(v.reason) && positive(v.revision) && known(STANDING, v.state) && typeof v.may_revoke === 'boolean' && !(v.may_revoke && v.state === 'ENDED') &&
    (v.ended_at === undefined || instant(v.ended_at) && v.state === 'ENDED') && isDataMode(v.data_mode));
  const from = person(v.delegator), to = person(v.delegate);
  check(from.id !== to.id);
  return { id: v.id, from, to, role: v.role, place: place(v, organization), start: v.valid_from, end: v.valid_to, reason: v.reason,
    revision: v.revision, state: v.state, revocable: v.may_revoke, ended: typeof v.ended_at === 'string' ? v.ended_at : '' };
}
export type Delegation = ReturnType<typeof parse>;
function choices(raw: unknown, organization: string) {
  const v = record(raw);
  check(positive(v.maximum_days) && v.maximum_days <= 180 && Array.isArray(v.sources) && Array.isArray(v.substitutes) && v.substitutes.length <= 100 &&
    typeof v.more_substitutes === 'boolean' && Array.isArray(v.units) && v.units.length <= 100);
  const sources = v.sources.map(value => {
    const s = record(value), roles = s.roles;
    check(isUuid(s.assignment_id) && typeof s.role === 'string' && Object.hasOwn(ROLES, s.role) && Array.isArray(roles) &&
      roles.every((r): r is Role => known(PASSED, r)) && (s.valid_to === undefined || instant(s.valid_to)));
    return { id: s.assignment_id, role: ROLES[s.role], place: place(s, organization), roles: roles as Role[], end: typeof s.valid_to === 'string' ? s.valid_to : '' };
  }).filter(s => s.roles.length > 0);
  const units = v.units.map(value => {
    const u = record(value);
    check(isUuid(u.id) && label(u.name));
    return { id: u.id, name: u.name };
  });
  return { maximum: v.maximum_days, sources, units, people: v.substitutes.map(person), more: v.more_substitutes };
}
export type Choices = ReturnType<typeof choices>;

// A day chosen in the browser: the start is its first instant, or now when it
// is today or empty, and the end its last one. The server judges both.
export function period(start: string, end: string, now: number): { from: number; until: number } | null {
  const first = start ? new Date(start + 'T00:00:00').getTime() : now, until = new Date(end + 'T23:59:59').getTime();
  if (!Number.isFinite(first) || !Number.isFinite(until)) return null;
  const today = new Date(now); today.setHours(0, 0, 0, 0);
  if (first < today.getTime()) return null;
  const from = Math.max(first, now);
  return until > from ? { from, until } : null;
}
// The last day whose end still fits in the limit of the company.
export function lastDay(from: number, maximum: number): string {
  const at = new Date(from + maximum * DAY);
  at.setDate(at.getDate() - 1);
  return [at.getFullYear(), at.getMonth() + 1, at.getDate()].map(n => String(n).padStart(2, '0')).join('-');
}

export interface Intent { source: string; role: string; unit: string; member: string; start: string; end: string; reason: string }
interface State { items: Delegation[]; cursor: string; history: boolean; choices: Choices | null; search: string; saved: number }
const initial = (): State => ({ items: [], cursor: '', history: false, choices: null, search: '', saved: 0 });
export class Delegations extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Delegations['state']) => void, lost: (message: string) => void, private readonly now = () => Date.now()) {
    super(api, render, lost, ['auth.delegation.manage'], initial);
  }
  get self(): string { return this.state.authority?.organization.membershipId ?? ''; }
  protected refused(error: ApiError): string {
    if (error.fields.includes('valid_to')) return 'O fim passa do máximo de ' + (this.state.choices?.maximum ?? 90) + ' dias desta empresa. Escolha um dia antes.';
    if (error.fields.includes('membership_id')) return 'Escolha outra pessoa com acesso ativo nesta empresa.';
    if (error.code === 'ORG_SUSPENDED') return 'A empresa está suspensa. Você ainda pode encerrar uma substituição.';
    if (error.code === 'FORBIDDEN') return 'Você só pode passar uma função que tem agora, no mesmo lugar ou em uma parte dele.';
    if (error.kind === 'conflict') return 'Já existe uma substituição igual neste período, ou ela mudou. Consulte a lista antes de continuar.';
    return super.refused(error);
  }
  // Refused data leaves the form as it is; anything else must be read again.
  protected kept(error: ApiError): Partial<State> {
    const { items, cursor, history, choices, search, saved } = this.state;
    return error.kind === 'invalid' ? { items, cursor, history, choices, search, saved } : { history, saved };
  }
  async #read(base: string, history: boolean, signal: AbortSignal, more: { cursor?: string; search?: string } = {}): Promise<Partial<State>> {
    const organization = this.state.authority!.organization.id, { cursor = '', search } = more;
    const body = { page: { limit: 20, ...(cursor && { cursor }) }, history, ...(search !== undefined && { options: true, ...(search && { search }) }) };
    const raw = await this.api.privatePost(base + 'delegations/list', body, signal);
    check(isDataMode(raw.data_mode) && instant(raw.at) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' &&
      (!raw.next_cursor || raw.next_cursor !== cursor && raw.items.length > 0) && (search !== undefined) === (raw.options !== undefined));
    const items = [...(cursor ? this.state.items : []), ...raw.items.map(v => parse(v, organization))];
    check(new Set(items.map(v => v.id)).size === items.length);
    return { items, cursor: raw.next_cursor, history, ...(search !== undefined && { choices: choices(raw.options, organization), search }) };
  }
  async list(history = this.state.history, append = false) {
    const { cursor } = this.state;
    if (this.locked || append && !cursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, history, signal, append ? { cursor } : {});
      return { ...page, message: page.items!.length ? 'Substituições consultadas.' : history ? 'Ainda não há substituições.' : 'Nenhuma substituição valendo ou agendada.' };
    });
  }
  // What this person can pass now and to whom, read when the form opens.
  async prepare(search = '') {
    const wanted = search.trim();
    if (this.locked || !this.active || [...wanted].length > 80) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, this.state.history, signal, { search: wanted });
      const { sources, people, more } = page.choices!;
      return { ...page, message: !sources.length ? 'Nenhuma das suas funções pode ser passada para outra pessoa.' : !people.length ? 'Ninguém com acesso ativo encontrado.' :
        more ? 'Há mais pessoas. Procure pelo nome.' : 'Escolha a função, a pessoa e até quando.' };
    });
  }
  async give(v: Intent, operation: string) {
    const options = this.state.choices, source = options?.sources.find(s => s.id === v.source);
    if (this.locked || !this.active || !isUuid(operation) || !options) return;
    const unit = v.unit && source?.place.scope === 'ORG' ? options.units.find(u => u.id === v.unit) : undefined;
    if (!source || !source.roles.includes(v.role as Role) || !options.people.some(p => p.id === v.member) || v.unit && !unit) { this.message('Escolha a função, o lugar e a pessoa da lista.'); return; }
    if (!validReason(v.reason)) { this.message('Escreva o motivo em até 280 caracteres.'); return; }
    const now = this.now(), when = period(v.start, v.end, now);
    if (!when) { this.message('Confira os dias: o começo é hoje ou depois, e o fim não vem antes dele.'); return; }
    if (when.until - when.from > options.maximum * DAY) { this.message('O máximo nesta empresa é de ' + options.maximum + ' dias. O último dia possível é ' + lastDay(when.from, options.maximum).split('-').reverse().join('/') + '.'); return; }
    await this.#command('create', operation, { schema_version: 1, operation_id: operation, assignment_id: source.id, membership_id: v.member, role: v.role,
      scope: unit ? 'UNIT' : source.place.scope, target_id: unit ? unit.id : source.place.target, reason: v.reason.trim(),
      ...(when.from > now && { valid_from: new Date(when.from).toISOString() }), valid_to: new Date(when.until).toISOString() },
      'Substituição criada. A pessoa recebeu um aviso e vê as novas telas ao atualizar o painel.');
  }
  async end(v: Delegation, operation: string) {
    if (this.locked || !isUuid(operation) || !v.revocable || !this.state.items.includes(v)) return;
    await this.#command(v.id + '/revoke', v.id, { schema_version: 1, operation_id: operation, revision: v.revision }, 'Substituição encerrada. Ela já não vale.');
  }
  async #command(path: string, id: string, body: Record<string, unknown>, message: string) {
    const { history, saved } = this.state, organization = this.state.authority!.organization.id;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'delegations/' + path, body, signal);
      check(typeof ack.replayed === 'boolean' && parse(ack, organization).id === id);
      received(); check(!signal.aborted);
      return { ...await this.#read(base, history, signal), choices: null, search: '', saved: saved + 1, message };
    }, true);
  }
}
