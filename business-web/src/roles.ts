import { isDataMode, type Authority, type RoleGuide, isUuid, record, may, validOrganization } from './model.js';
import { ApiError, type CompanyTransport } from './api.js';
import { ROLES } from './company.js';
import { EmployeeAccessApi, parseEmployee } from './employees.js';
import { check, instant, known, positive, validReason } from './reviewqueue.js';

export const SCOPES = { SELF: 'Somente os próprios registros', ORG: 'Toda a empresa', UNIT: 'Unidade', COST_CENTRE: 'Centro de custo', TEAM: 'Equipe', ASSET: 'Veículo ou equipamento' };
export const STATES = { INVITED: 'Convite em aberto', ACTIVE: 'Acesso ativo', SUSPENDED: 'Acesso suspenso', ENDED: 'Vínculo encerrado' };
const directories = { UNIT: 'units', COST_CENTRE: 'cost-centres', TEAM: 'teams', ASSET: 'fleet/assets' };
// What a person who leaves still answers for (BR-IDN-028).
const WORK = { TEAM_LINK: 'Vínculo de equipe', TRIP: 'Viagem em andamento', ASSET: 'Veículo ou equipamento atribuído', DELEGATION: 'Delegação em vigor',
  FUELING_RETURNED: 'Abastecimento devolvido para correção', EXPENSE_RETURNED: 'Despesa devolvida para correção', TRIP_RETURNED: 'Viagem devolvida para correção' };
const settings = { review_fallback: 'Revisão de contingência', platform_notices: 'Avisos da plataforma', data_protection: 'Proteção de dados', billing: 'Cobrança' };
type Scope = keyof typeof SCOPES;
type Json = Record<string, unknown>;
export interface Assignment {
  id: string; memberId: string; role: string; scope: Scope; target: string;
  from: string; until: string; ended: string; revision: number; reason: string;
}
function inForce(item: Assignment, now: number) {
  return !item.ended && Date.parse(item.from) <= now && (!item.until || Date.parse(item.until) > now);
}

export function endingRoles(items: Assignment[], days: number, now = Date.now()) {
  return items.filter(a => inForce(a, now) && a.until && Date.parse(a.until) <= now + days * 86_400_000)
    .sort((a, b) => Date.parse(a.until) - Date.parse(b.until));
}

// This compares direct grants only. Neither a broader scope nor an
// own-record grant can stand in for an exact assigned-scope grant.
export function roleImpact(item: Assignment, items: Assignment[], guide: RoleGuide | undefined, now = Date.now()) {
  const granted = guide?.[item.role];
  if (!guide || !granted || !inForce(item, now)) return null;
  const others = items.filter(a => a.id !== item.id && a.memberId === item.memberId && a.scope === item.scope &&
    a.target === item.target && inForce(a, now));
  if (others.some(a => !guide[a.role])) return null;
  const unique = (mode: 'assigned' | 'own') => granted[mode].filter(k => !others.some(a => guide[a.role][mode].includes(k)));
  const assigned = unique('assigned'), own = unique('own');
  return { assigned, own, overlap: granted.own.length + granted.assigned.length - assigned.length - own.length };
}

interface Member { employee: string; state: keyof typeof STATES; managed: boolean; revision: number; origin: string }
export const DEVICE_STATES = { ENROLLED: 'Em uso nesta empresa', REVOKED: 'Desligado desta empresa' };
export const REVOCATIONS = { LOST_OR_COMPROMISED: 'Perdido, roubado ou comprometido', ACCESS_ENDED: 'Deixou de ser usado no trabalho' };
export interface Device { id: string; label: string; state: keyof typeof DEVICE_STATES; revision: number; cause: string; enrolled: string; received: string; revoked: string }
interface Handover { digest: string; revision: number; items: { key: string; label: string; revision: number }[] }
interface Target { id: string; name: string }
export interface RoleIntent {
  action: 'assign' | 'end' | 'change' | 'suspend' | 'reactivate' | 'offboard' | 'revoke';
  reason: string; cause?: string; id?: string; role?: string; scope?: string; target?: string; until?: string; flags?: string[]; terminate?: boolean;
}
interface State {
  phase: 'closed' | 'idle' | 'loading' | 'failed' | 'ready' | 'denied';
  authority: Authority | null; memberId: string; member: Member | null; name: string;
  items: Assignment[]; cursor: string; history: boolean; role: string; message: string;
  handover: Handover | null; devices: Device[] | null; scope: string; targets: Target[]; more: string;
}
function initial(): State {
  return { phase: 'closed', authority: null, memberId: '', member: null, name: '', items: [], cursor: '', history: false, role: '', message: '',
    handover: null, devices: null, scope: '', targets: [], more: '' };
}
const reason = (s: unknown): s is string => validReason(s) && !/\p{Cf}/u.test(s);
function assignment(raw: unknown, org: string, member: string): Assignment {
  const v = record(raw);
  check(isDataMode(v.data_mode) && isUuid(v.id) && isUuid(v.membership_id) && (!member || member === v.membership_id) &&
    known(ROLES, v.role) && known(SCOPES, v.scope_type) && isUuid(v.scope_target) && instant(v.valid_from) && isUuid(v.assigned_by) &&
    reason(v.reason) && positive(v.revision) && (v.ended_at === undefined ? v.revision === 1 : instant(v.ended_at) && v.revision > 1) &&
    (v.valid_to === undefined || instant(v.valid_to) && Date.parse(v.valid_to) > Date.parse(v.valid_from)));
  check(v.role !== 'OWNER' || v.scope_type === 'ORG');
  check(v.scope_type === 'ORG' ? v.scope_target === org : v.scope_type === 'SELF' ? v.scope_target === v.membership_id :
    v.scope_target !== org && v.scope_target !== v.membership_id);
  return { id: v.id, memberId: v.membership_id, role: v.role, scope: v.scope_type, target: v.scope_target, revision: v.revision,
    from: v.valid_from, ended: typeof v.ended_at === 'string' ? v.ended_at : '', until: v.valid_to ?? '', reason: v.reason };
}
function membership(v: Json, id: string): Member {
  check(isDataMode(v.data_mode) && v.membership_id === id && isUuid(v.employee_id) && positive(v.revision) &&
    known(STATES, v.state) && (v.access_model === 'EXISTING_ACCOUNT' || v.access_model === 'MANAGED') &&
    typeof v.suspension_origin === 'string' && typeof v.end_reason === 'string');
  const suspended = v.suspension_origin === 'MANAGER' || v.suspension_origin === 'EMPLOYEE_INACTIVE';
  check(v.state === 'ENDED' ? (suspended || !v.suspension_origin) && ['OFFBOARDED','LEFT','ACCOUNT_DELETED','ORGANIZATION_CLOSED','ADMISSION_ENDED'].includes(v.end_reason)
    : !v.end_reason && (v.state === 'SUSPENDED' ? suspended : !v.suspension_origin));
  return { employee: v.employee_id, managed: v.access_model === 'MANAGED', revision: v.revision, state: v.state, origin: v.suspension_origin };
}
function device(raw: unknown, member: string): Device {
  const v = record(raw);
  check(isUuid(v.id) && v.membership_id === member && typeof v.label === 'string' && v.label.length > 0 && v.label.length <= 80 && positive(v.revision) &&
    known(DEVICE_STATES, v.state) && instant(v.enrolled_at) && (v.last_sync_at === null || instant(v.last_sync_at)) && (v.state === 'ENROLLED' ? v.revocation_class === '' && v.revoked_at === null
      : known(REVOCATIONS, v.revocation_class) && instant(v.revoked_at)));
  return { id: v.id, label: v.label, state: v.state, revision: v.revision, enrolled: v.enrolled_at, received: v.last_sync_at ?? '', revoked: typeof v.revoked_at === 'string' ? v.revoked_at : '',
    cause: known(REVOCATIONS, v.revocation_class) ? REVOCATIONS[v.revocation_class] : '' };
}
function handover(v: Json): Handover {
  check(v.scope_version === 'ORG_F1' && positive(v.employee_revision) && typeof v.handover_digest === 'string' &&
    /^[0-9a-f]{64}$/.test(v.handover_digest) && Array.isArray(v.items) && v.items.length <= 500 &&
    v.handover_state === (!v.items.length ? 'NONE' : v.state === 'ENDED' ? 'PENDING_MANAGER' : 'REVIEW_REQUIRED'));
  let last = '';
  const items = v.items.map(raw => {
    const { key, source_revision: revision } = record(raw);
    check(typeof key === 'string' && key > last && positive(revision));
    last = key;
    const [kind, ref, slot, extra] = key.split(':');
    if (kind === 'SETTING') {
      check(!extra && key.split(':').length === 3 && known(settings, ref) && (slot === 'primary' || slot === 'substitute'));
      return { key, revision, label: settings[ref] + (slot === 'primary' ? ' · titular' : ' · substituto') };
    }
    check(slot === undefined && isUuid(ref) && known(WORK, kind) && (kind === 'TEAM_LINK' || revision === 1));
    return { key, revision, label: WORK[kind] + ' · ' + ref };
  });
  return { digest: v.handover_digest, revision: v.employee_revision, items };
}
function page(raw: Json, cursor: string) {
  check(Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 &&
    (!raw.next_cursor || cursor !== raw.next_cursor && raw.items.length > 0));
  return { items: raw.items, cursor: raw.next_cursor };
}

type Task = (org: string, signal: AbortSignal) => Promise<void>;
export class Roles {
  state = initial();
  #scope = new AbortController();
  #retry: Task | null = null;
  #writing = false;
  constructor(private readonly api: CompanyTransport, private readonly render: (state: State) => void, private readonly reset: (message: string) => void) {}
  get locked() { return !this.state.authority || this.state.phase === 'loading' || this.#writing; }
  get retryable() { return this.#retry !== null; }
  get roles() { return !!this.state.authority?.permissions?.includes('auth.role.assign'); }
  get manage() { return !!this.state.authority?.permissions?.includes('idn.membership.manage'); }
  get own() { return this.state.memberId === this.state.authority?.organization.membershipId; }
  get editable() { return !!this.state.memberId && (!this.manage || this.state.member?.state === 'ACTIVE' || this.state.member?.state === 'SUSPENDED'); }
  canTarget(scope: string): boolean {
    return known(directories, scope) && may(this.state.authority, scope === 'ASSET' ? 'fleet.asset.read' : 'org.structure.manage');
  }
  #show(patch: Partial<State>) {
    this.state = { ...this.state, ...patch }; this.render(this.state);
  }
  clear() {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null; this.#writing = false;
    this.#show(initial());
  }
  select(authority?: Authority) {
    this.clear();
    if (authority && validOrganization(authority.organization) && isUuid(authority.accountId) &&
        authority.permissions?.some(p => p === 'auth.role.assign' || p === 'idn.membership.manage')) this.#show({ authority, phase: 'idle' });
  }
  async retry() {
    if (this.#retry && this.state.phase === 'failed') await this.#run(this.#retry, this.#writing);
  }
  async #run(work: Task, write = false) {
    const { authority } = this.state;
    if (!authority || this.state.phase === 'loading') return;
    const signal = this.#scope.signal;
    this.#retry = null; this.#writing = write;
    this.#show({ phase: 'loading', message: '' });
    try {
      await work(authority.organization.id, signal);
    } catch (error) {
      if (signal.aborted) return;
      if (error instanceof ApiError) {
        if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
          this.clear(); this.reset('Sua confirmação de acesso expirou. Entre novamente.'); return;
        }
        if (error.kind === 'denied') {
          this.clear(); this.#show({ phase: 'denied', message: 'A empresa não autorizou a consulta ou a mudança. Confirme seu acesso novamente.' }); return;
        }
        if (error.kind === 'conflict' || error.kind === 'invalid' || error.kind === 'review') {
          this.#writing = false;
          const message = error.code === 'LAST_OWNER' ? 'A empresa precisa manter um proprietário ativo. Confira as atribuições.' :
            error.code === 'OPEN_RESPONSIBILITIES' ? 'As pendências mudaram. Consulte o vínculo e confira cada responsabilidade novamente.' :
            error.code === 'MANAGED_ACCOUNT_RESTRICTED' ? 'Esta mudança não está disponível para um acesso gerenciado.' :
            'Mudança não confirmada. Consulte o vínculo atualizado e confira os dados antes de continuar.';
          this.#show({ ...initial(), authority, phase: 'failed', message }); return;
        }
      }
      this.#retry = work;
      this.#show({ phase: 'failed', message: write ? 'Confirmação pendente. Tente novamente com a mesma operação.' :
        'Não foi possível consultar os dados. Tente novamente.' });
    }
  }
  #post(org: string, tail: string, body: Json, signal: AbortSignal) {
    return this.api.privatePost('/v1/orgs/' + org + '/' + tail, body, signal);
  }
  async list(next = false, history = false, role = '') {
    if (next) role = this.state.role;
    if (role && !known(ROLES, role)) return;
    if (this.locked || !this.roles || next && !this.state.cursor) return;
    const cursor = next ? this.state.cursor : '', member = next ? this.state.memberId : '';
    if (next) history = this.state.history;
    if (!next) this.#show({ ...initial(), authority: this.state.authority, phase: 'idle' });
    await this.#run(async (org, signal) => {
      const result = await this.#list(org, signal, member, cursor, history, role);
      if (!signal.aborted) this.#show({ ...result, phase: 'ready', history, role, message: result.items.length ? '' : 'Nenhum papel encontrado.' });
    });
  }
  async #list(org: string, signal: AbortSignal, member: string, cursor: string, history: boolean, role = '') {
    const result = page(await this.#post(org, 'roles/list', { page: { limit: 20, ...(cursor && { cursor }) },
      ...(role && { role }), ...(member && { membership_id: member }), state: history ? 'ALL' : 'ACTIVE' }, signal), cursor);
    const items = result.items.map(row => assignment(row, org, member));
    check((!role || items.every(i => i.role === role)) && new Set(items.map(i => i.id)).size === items.length && (history || items.every(i => !i.ended)));
    return { items, cursor: result.cursor };
  }
  async fromEmployee(owner: Authority, id: string) {
    if (this.state.authority !== owner || !this.manage || !owner.permissions?.includes('idn.employee.read') || !isUuid(id)) return;
    await this.#open('', '', id);
  }
  async open(memberId: string, message = '') { await this.#open(memberId, message); }
  async #open(id: string, message: string, employeeId = '') {
    if (this.locked) return;
    if (!employeeId && !isUuid(id)) { this.#show({ message: 'Confira o código do vínculo.' }); return; }
    this.#show({ ...initial(), authority: this.state.authority, phase: 'idle' });
    await this.#run(async (org, signal) => {
      let member: Member | null = null, name = '', memberId = id, expectedState = '';
      if (employeeId) {
        const raw = await this.#post(org, 'employees/' + employeeId + '/read', { include_membership: true }, signal);
        if (signal.aborted) return;
        const profile = parseEmployee(raw);
        check(profile.id === employeeId && ['ACTIVE', 'SUSPENDED'].includes(profile.accessState) && isUuid(raw.membership_id));
        memberId = raw.membership_id;
        expectedState = profile.accessState;
        name = [profile.displayName, profile.registrationNumber].filter(Boolean).join(' · ');
      }
      if (this.manage) {
        const raw = await this.#post(org, 'memberships/' + memberId + '/read', {}, signal);
        if (signal.aborted) return;
        member = membership(raw, memberId); check(instant(raw.observed_at));
        if (employeeId) check(member.employee === employeeId && member.state === expectedState);
        else if (this.state.authority?.permissions?.includes('idn.employee.read')) {
          const profile = await new EmployeeAccessApi(this.api).employee(org, member.employee, signal);
          if (signal.aborted) return;
          check(profile.id === member.employee);
          name = [profile.displayName, profile.registrationNumber].filter(Boolean).join(' · ');
        }
      }
      const result = this.roles ? await this.#list(org, signal, memberId, '', true) : { items: [], cursor: '' };
      if (!signal.aborted) this.#show({ ...result, memberId, member, name, history: true, phase: 'ready', message });
    });
  }
  async targets(scope: string, next = false) {
    if (this.locked || !this.editable || !this.roles) return;
    if (!next) this.#show({ targets: [], more: '', scope });
    if (!known(directories, scope) || !this.canTarget(scope) || next && (!this.state.more || this.state.scope !== scope)) return;
    const cursor = this.state.more;
    await this.#run(async (org, signal) => {
      const result = page(await this.#post(org, directories[scope] + '/list', { limit: 20, state: 'ACTIVE', ...(cursor && { cursor }) }, signal), cursor);
      if (signal.aborted) return;
      const targets = result.items.map(raw => {
        const v = record(raw);
        check(v.state === 'ACTIVE' && isUuid(v.id) && v.id !== org && v.id !== this.state.memberId && reason(v.name));
        return { id: v.id, name: [v.name, v.code, v.fleet_number, v.plate].filter(reason).join(' · ') };
      });
      check(new Set(targets.map(v => v.id)).size === targets.length);
      this.#show({ phase: 'ready', targets, more: result.cursor, message: targets.length ? '' : 'Nenhum destino ativo neste alcance.' });
    });
  }
  async preview() {
    const { member, memberId } = this.state;
    if (this.locked || this.own || !this.manage || !this.editable || !member || member.managed) return;
    this.#show({ handover: null });
    await this.#run(async (org, signal) => {
      const raw = await this.#post(org, 'memberships/' + memberId + '/offboarding/read', {}, signal);
      if (signal.aborted) return;
      const current = membership(raw, memberId);
      if (current.revision !== member.revision || current.employee !== member.employee || current.state !== member.state || current.managed)
        throw new ApiError('conflict');
      this.#show({ phase: 'ready', handover: handover(raw) });
    });
  }
  // Every enrolment of this membership; nothing about the person's account or
  // other companies is part of it.
  async devices(message = '') {
    const { memberId } = this.state;
    if (this.locked || !this.manage || !memberId) return;
    await this.#run(async (org, signal) => {
      const devices: Device[] = [];
      for (let cursor = ''; ;) {
        const raw = await this.#post(org, 'memberships/' + memberId + '/devices/list', { limit: 100, ...(cursor && { cursor }) }, signal);
        if (signal.aborted) return;
        check(Array.isArray(raw.devices) && raw.devices.length <= 100 && typeof raw.next_cursor === 'string' && (!raw.next_cursor || raw.next_cursor !== cursor));
        devices.push(...(raw.devices as unknown[]).map(row => device(row, memberId)));
        if (!raw.next_cursor) break;
        cursor = String(raw.next_cursor);
      }
      check(new Set(devices.map(d => d.id)).size === devices.length);
      this.#show({ phase: 'ready', devices, message: message || (devices.length ? '' : 'Esta pessoa ainda não conectou um aparelho à empresa.') });
    });
  }
  async apply(input: RoleIntent) {
    if (this.locked || !this.editable) return;
    if (!reason(input.reason)) { this.#show({ message: 'Informe um motivo válido de até 280 caracteres.' }); return; }
    const command = this.#command(input);
    if (!command) { this.#show({ message: 'Confira o vínculo, o alcance e os campos da mudança.' }); return; }
    const { memberId } = this.state;
    const body = { schema_version: 1, operation_id: crypto.randomUUID(), reason: input.reason.trim(), ...command.body };
    await this.#run(async (org, signal) => {
      const raw = await this.#post(org, command.path, body, signal);
      if (signal.aborted) return;
      check(typeof raw.replayed === 'boolean' && isDataMode(raw.data_mode));
      const ended = command.verify(raw, org, body);
      this.#writing = false;
      if (ended) {
        this.#show({ ...initial(), phase: 'ready', authority: this.state.authority, memberId, name: this.state.name, member: ended, message: command.message });
      } else if (this.own) {
        this.clear(); this.reset('Seu papel mudou. Entre novamente para confirmar o acesso atual.');
      } else {
        // A successful command is never retried if only the subsequent read fails.
        this.#show({ phase: 'idle' });
        if (input.action === 'revoke') await this.devices(command.message);
        else await this.open(memberId, command.message);
      }
    }, true);
  }
  #command(input: RoleIntent) {
    const { memberId, member, handover: review, items, targets, authority } = this.state;
    const { action, role, scope, target, until } = input;
    if (action === 'assign' || action === 'change' || action === 'end') {
      const old = action === 'assign' ? undefined : items.find(a => a.id === input.id && a.memberId === memberId && !a.ended);
      if (!this.roles || action !== 'assign' && !old || this.own && action === 'assign') return;
      const body: Json = old ? { revision: old.revision } : { membership_id: memberId };
      if (action !== 'end') {
        if (!known(ROLES, role) || !known(SCOPES, scope) || role === 'OWNER' && scope !== 'ORG' || until && (!instant(until) || Date.parse(until) <= Date.now())) return;
        if (known(directories, scope)) {
          if (!this.canTarget(scope) || scope !== this.state.scope || !targets.some(t => t.id === target)) return;
        } else if (target) return;
        Object.assign(body, { role, scope, target_id: scope === 'ORG' ? authority!.organization.id : scope === 'SELF' ? memberId : target, ...(until && { valid_to: until }) });
      }
      return { path: 'roles/' + (old ? old.id + '/' : '') + action, body,
        message: action === 'end' ? 'Papel encerrado.' : action === 'change' ? 'Papel substituído.' : 'Papel atribuído.',
        verify(raw: Json, org: string, request: Json) {
          if (old) {
            const ended = assignment(action === 'end' ? raw : raw.ended_assignment, org, memberId);
            check(ended.id === old.id && ended.ended && ended.revision === old.revision + 1 && ended.role === old.role && ended.target === old.target && ended.scope === old.scope);
          }
          if (action !== 'end') {
            const added = assignment(old ? raw.new_assignment : raw, org, memberId);
            check(added.id !== old?.id && added.revision === 1 && added.role === role && added.scope === scope &&
              added.target === request.target_id && added.reason === request.reason &&
              (until ? Date.parse(added.until) === Date.parse(until) : !added.until));
          }
          return null;
        } };
    }
    if (action === 'revoke') {
      const old = this.state.devices?.find(d => d.id === input.id && d.state === 'ENROLLED');
      if (!this.manage || !old || !known(REVOCATIONS, input.cause)) return;
      return { path: 'memberships/' + memberId + '/devices/' + old.id + '/revoke', body: { revision: old.revision, revocation_class: input.cause },
        message: 'Aparelho desligado desta empresa.',
        verify(raw: Json, _org: string, request: Json) {
          const result = device(raw.device, memberId);
          check(result.id === old.id && result.state === 'REVOKED' && result.revision === old.revision + 1 &&
            raw.operation_id === request.operation_id && raw.reason === request.reason);
          return null;
        } };
    }
    if (this.own || !this.manage || !member) return;
    const body: Json = { revision: member.revision };
    let message = '', state = '';
    if (action === 'offboard' && review && !member.managed) {
      if (!Array.isArray(input.flags) || input.flags.length !== review.items.length || !review.items.every((item, i) => input.flags![i] === item.key)) return;
      Object.assign(body, { employee_revision: review.revision, handover_digest: review.digest, flags: [...input.flags], terminate_employee: input.terminate === true });
      message = (body.terminate_employee ? 'Funcionário desligado e vínculo encerrado.' : 'Vínculo encerrado. O cadastro da pessoa foi mantido.') + (input.flags.length ? ' A gestão deve acompanhar as pendências.' : '');
      state = 'ENDED';
    } else if (action === 'suspend' && member.state === 'ACTIVE') {
      state = 'SUSPENDED'; message = 'Acesso suspenso.';
    } else if (action === 'reactivate' && member.state === 'SUSPENDED') {
      state = 'ACTIVE'; message = 'Acesso reativado.';
    } else return;
    return { path: 'memberships/' + memberId + '/' + (action === 'offboard' ? 'offboarding/complete' : action), body, message,
      verify(raw: Json, _org: string, request: Json) {
        const result = membership(raw, memberId);
        check(result.revision === member.revision + 1 && result.state === state && result.managed === member.managed && result.employee === member.employee &&
          raw.operation_id === request.operation_id && raw.reason === request.reason && instant(raw.occurred_at) && raw.notice_state === 'PENDING_NOTIFICATION_CORE');
        if (action === 'offboard') {
          const confirmed = handover(raw);
          check(confirmed.revision === review!.revision + (request.terminate_employee ? 1 : 0) &&
            (!request.terminate_employee || raw.employee_state === 'TERMINATED') && raw.end_reason === 'OFFBOARDED' && confirmed.digest === review!.digest && confirmed.items.length === review!.items.length &&
            confirmed.items.every((item, i) => item.key === review!.items[i].key && item.revision === review!.items[i].revision));
          return result;
        }
        return null;
      } };
  }
}
