import { ApiError, type CompanyTransport } from './api.js';
import { knownZone } from './companyday.js';
import { type MembershipSource } from './controller.js';
import { type Authority, type RoleGuide, type InvitationGrant, type MembershipSnapshot, type Organization, type OrganizationState, isDataMode, isUuid, record, validOrganization } from './model.js';

export const ROLES: Record<string, string> = {
  OWNER: 'Proprietário — administração e responsabilidade pela empresa',
  ADMIN: 'Administrador — configuração e gestão de acessos',
  FLEET_MANAGER: 'Gestor de frota — gestão da operação e veículos',
  SUPERVISOR: 'Supervisor — acompanhamento da equipe',
  FINANCE: 'Financeiro — despesas e finanças',
  APPROVER: 'Aprovador — análise de solicitações',
  DRIVER: 'Motorista — registros da própria operação',
  OPERATIONS_STAFF: 'Operação — apoio aos registros operacionais',
  AUDITOR: 'Auditor — vê só o registro das alterações feitas na empresa',
  DATA_MANAGER: 'Gestor de dados — tratamento dos dados da empresa',
};
export function validGrant(value: unknown): value is InvitationGrant {
  const v = record(value);
  return typeof v.role === 'string' && Object.hasOwn(ROLES, v.role) && (v.scope === 'ORG' || v.scope === 'SELF') && (v.role !== 'OWNER' || v.scope === 'ORG');
}
export const REASONS: Record<string,string> = {
  BILLING: 'situação da cobrança', TERMS: 'termos de uso', SECURITY: 'segurança',
  LEGAL: 'exigência legal', OWNER_REQUEST: 'solicitação do proprietário',
};
export function orgNotice(org: Organization): string {
  if (org.state === 'PENDING_SETUP') return 'Configuração pendente. Abra as configurações para conferir o que falta.';
  if (org.state === 'ARCHIVED') return 'Empresa arquivada. As consultas autorizadas continuam disponíveis. Fale com o proprietário para restaurá-la.';
  if (org.state === 'SUSPENDED') return 'Empresa suspensa por '+REASONS[org.reason!]+'. Você pode consultar os registros permitidos. Fale com o responsável pela empresa.';
  return '';
}
export function reachNotice(authority?: Authority): string {
  if (authority?.scoped?.length) return 'Seu acesso cobre uma parte da empresa. As listas mostram só os registros que você pode abrir.';
  // For example the auditor of one unit: the trail is read only over the whole company (B-BR-EMP-866).
  return authority?.permissions?.length === 0 ? 'Seu papel, com o alcance atual, não abre registros neste painel. Peça a um administrador da empresa para conferir o seu acesso.' : '';
}
// B-BR-EMP-865: the auditor reads the trail alone. Any other permission comes
// from a second role, which keeps all of its panels.
export function trailOnly(authority?: Authority): boolean {
  return authority?.permissions?.join() === 'audit.event.read' && !authority.scoped?.length;
}
function scopedKeys(raw: unknown): boolean {
  return raw === undefined || Array.isArray(raw) && raw.length <= 500 && new Set(raw).size === raw.length && raw.every(p => typeof p === 'string' && /^[a-z][a-z0-9_.]{1,99}$/.test(p));
}
function organization(raw: unknown): Organization {
  const v = record(raw);
  if (v.data_mode !== undefined && !isDataMode(v.data_mode)) throw new ApiError('denied');
  const result = { id: v.id, membershipId: v.membership_id, name: v.name, ...(v.data_mode ? { dataMode: v.data_mode } : {}) };
  if (!validOrganization(result)) throw new ApiError('unavailable');
  if (v.state === undefined && v.suspension_reason === undefined) return result;
  const reason = v.suspension_reason ?? '';
  if (typeof v.state !== 'string' || !['ACTIVE','PENDING_SETUP','SUSPENDED','ARCHIVED'].includes(v.state) ||
      typeof reason !== 'string' || reason && !Object.hasOwn(REASONS,reason) ||
      v.state === 'SUSPENDED' && !reason || reason && !['SUSPENDED','ARCHIVED'].includes(v.state)) throw new ApiError('denied');
  return {...result, state:v.state as OrganizationState, reason};
}
/** B-BR-EMP-644: names only; a suspended access cannot be opened. */
function suspendedNames(raw: unknown): string[] {
  if (raw === undefined) return [];
  if (!Array.isArray(raw) || raw.length > 20) throw new ApiError('denied');
  return raw.map(v => { const name = record(v).name; if (typeof name !== 'string' || !name.trim() || name.length > 240) throw new ApiError('denied'); return name; });
}
export function suspendedNotice(names: string[]): string {
  return names.length === 0 ? '' : names.length === 1 ? 'Seu acesso a '+names[0]+' está suspenso. Fale com o responsável pela empresa.' :
    'Seu acesso está suspenso em: '+names.join(', ')+'. Fale com o responsável por cada empresa.';
}
export class CurrentMemberships implements MembershipSource {
  #memberships = new Map<string, Organization>();
  #account = '';
  constructor(private readonly api: CompanyTransport) {}
  clear(): void { this.#memberships.clear(); this.#account = ''; }
  async list(accountId: string, signal: AbortSignal): Promise<MembershipSnapshot> {
    this.#memberships.clear(); this.#account = '';
    const organizations: Organization[] = [];
    let after = '', suspended: string[] = [];
    // A corrupt/cyclic/oversized directory must fail closed, never retain a partial list.
    for (let page = 0; page < 100; page++) {
      const raw = await this.api.privatePost('/v1/org-access/contexts/list', { limit: 100, ...(after ? { after_org_id: after } : {}) }, signal);
      if (raw.account_id !== accountId || !Array.isArray(raw.organizations) || raw.organizations.length > 100 || typeof raw.next_after_org_id !== 'string') throw new ApiError('denied');
      if (after === '') suspended = suspendedNames(raw.suspended_memberships);
      for (const item of raw.organizations) {
        const value = organization(item);
        if (organizations.some(o => o.id === value.id || o.membershipId === value.membershipId) || value.id <= after || organizations.length > 0 && value.id <= organizations.at(-1)!.id) throw new ApiError('denied');
        organizations.push(value);
      }
      const next = raw.next_after_org_id;
      if (next === '') {
        if (signal.aborted) throw new ApiError('cancelled');
        this.#account = accountId;
        this.#memberships = new Map(organizations.map(o => [o.id, { ...o }]));
        return { accountId, organizations, suspended };
      }
      if (!isUuid(next) || next <= after || raw.organizations.some(o => String(record(o).id) > next)) throw new ApiError('denied');
      after = next;
    }
    throw new ApiError('unavailable');
  }
  async authorize(accountId: string, orgId: string, signal: AbortSignal): Promise<Authority> {
    const entry = this.#memberships.get(orgId);
    if (accountId !== this.#account || !entry) throw new ApiError('denied');
    const membershipId = entry.membershipId;
    const raw = await this.api.privatePost('/v1/org-access/contexts/read', { organization_id: orgId, membership_id: membershipId }, signal);
    const selected = organization(raw.organization);
    if (raw.account_id !== accountId || selected.id !== orgId || selected.membershipId !== membershipId || selected.dataMode !== entry.dataMode ||
        !Array.isArray(raw.permissions) || raw.permissions.length > 500 || !raw.permissions.every(p => typeof p === 'string' && /^[a-z][a-z0-9_.]{1,99}$/.test(p)) ||
        !scopedKeys(raw.scoped_permissions) || !scopedKeys(raw.features) || !Array.isArray(raw.invitation_grants) || raw.invitation_grants.length > 20 || !raw.invitation_grants.every(validGrant) ||
        !Number.isInteger(raw.invitation_validity_days) || Number(raw.invitation_validity_days) < 0 || Number(raw.invitation_validity_days) > 365) throw new ApiError('denied');
    // Restrict pilot UI even if a role normally grants wider rights.
    // The company API rechecks every private read and command independently.
    // A server without Fiscal announces none: its activities have no screen (B-BR-FIS-190).
    const fiscal = ((raw.features ?? []) as string[]).includes('fiscal');
    const usable = (key: string) => (selected.dataMode !== 'PILOT' || !/^(gps|route|doc)\./.test(key)) && (fiscal || !key.startsWith('fiscal.'));
    // B-BR-FIS-278. Only this fresh signal can enable preparation in an open Fiscal panel.
    if (raw.fiscal_document_preparation !== undefined && typeof raw.fiscal_document_preparation !== 'boolean') throw new ApiError('denied');
    const preparation = 'fiscal.document.prepare';
    const granted = (key:string) => key !== preparation && usable(key);
    const permissions = (raw.permissions as string[]).filter(granted), scoped = ((raw.scoped_permissions ?? []) as string[]).filter(granted);
    if (fiscal && raw.fiscal_document_preparation === true) permissions.push(preparation);
    const roleGuide: RoleGuide = {};
    if (permissions.includes('auth.role.assign') && raw.role_guide !== undefined) {
      for (const [role, rule] of Object.entries(record(raw.role_guide))) {
        const v = record(rule);
        if (!Object.hasOwn(ROLES, role) || !Array.isArray(v.assigned) || !Array.isArray(v.own) ||
          !scopedKeys([...v.assigned, ...v.own])) throw new ApiError('denied');
        roleGuide[role] = { assigned: v.assigned.filter(usable), own: v.own.filter(usable) };
      }
    }
    return { accountId, organization: selected, permissions, ...(Object.keys(roleGuide).length && { roleGuide }), ...(scoped.length ? { scoped } : {}), ...(raw.features ? { features: [...raw.features as string[]] } : {}), ...(knownZone(raw.time_zone) ? { timeZone: raw.time_zone } : {}), ...(raw.consumption_display === 'L_PER_100KM' ? { consumptionPer100: true } : {}), invitationGrants: raw.invitation_grants.map(g => ({ ...g })), invitationValidityDays: Number(raw.invitation_validity_days) };
  }
}
