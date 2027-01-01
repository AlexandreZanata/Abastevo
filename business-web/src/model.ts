// Company UI values carry account and membership identity explicitly.
export type DataMode = 'SYNTHETIC' | 'PILOT';
export function isDataMode(value: unknown): value is DataMode {
  return value === 'SYNTHETIC' || value === 'PILOT';
}
export type OrganizationState = 'ACTIVE' | 'PENDING_SETUP' | 'SUSPENDED' | 'ARCHIVED';
export interface Organization { id: string; name: string; membershipId: string; state?: OrganizationState; reason?: string; dataMode?: DataMode }
export interface MembershipSnapshot { accountId: string; organizations: Organization[]; suspended?: string[] }
export interface InvitationGrant { role: string; scope: 'ORG' | 'SELF' }
export interface RoleGuide { [role: string]: { assigned: string[]; own: string[] } }
export interface Authority { roleGuide?: RoleGuide; accountId: string; organization: Organization; permissions?: string[]; scoped?: string[]; features?: string[]; invitationGrants?: InvitationGrant[]; invitationValidityDays?: number; timeZone?: string; consumptionPer100?: boolean }
// `features` are the optional surfaces that this server mounts.
// `scoped` are the permissions held only over some units, cost centres, teams or
// vehicles: the lists show that part, and the server decides each record again.
export function may(authority: Authority | null | undefined, key: string): boolean {
  return authority?.permissions?.includes(key) === true || partial(authority, key);
}
export function partial(authority: Authority | null | undefined, key: string): boolean {
  return authority?.scoped?.includes(key) === true && !authority.permissions?.includes(key);
}
export type Route = { kind: 'login' | 'overview' | 'not-found' | 'create' } | { kind: 'organization' | 'setup'; id: string };
export const HOME = '/empresas/';
export const LOGIN = '/empresas/entrar/';
export const CREATE = '/empresas/criar/';
export function isUuid(value: unknown): value is string {
  return typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(value) && value !== '00000000-0000-0000-0000-000000000000';
}
export function route(path: string, search = ''): Route {
  if (search !== '') return { kind: 'not-found' };
  if (path === HOME) return { kind: 'overview' };
  if (path === LOGIN) return { kind: 'login' };
  if (path === CREATE) return { kind: 'create' };
  const setup = /^\/empresas\/organizacoes\/([^/]+)\/configuracao\/$/.exec(path);
  if (setup) return isUuid(setup[1]) ? { kind: 'setup', id: setup[1] } : { kind: 'not-found' };
  const match = /^\/empresas\/organizacoes\/([^/]+)\/$/.exec(path);
  return match && isUuid(match[1]) ? { kind: 'organization', id: match[1] } : { kind: 'not-found' };
}
export function organizationPath(id: string): string {
  if (!isUuid(id)) throw new Error('Invalid organization reference');
  return `/empresas/organizacoes/${id}/`;
}
export function setupPath(id: string): string {
  if (!isUuid(id)) throw new Error('Invalid organization reference');
  return `/empresas/organizacoes/${id}/configuracao/`;
}
export function record(value: unknown): Record<string, unknown> {
  return value !== null && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {};
}
export function validOrganization(value: unknown): value is Organization {
  const v = record(value);
  return (v.dataMode === undefined || isDataMode(v.dataMode)) && isUuid(v.id) && isUuid(v.membershipId) && typeof v.name === 'string' && v.name.trim().length > 0 && v.name.length <= 200;
}
export function validSnapshot(value: unknown, accountId: string): value is MembershipSnapshot {
  const v = record(value);
  return v.accountId === accountId && isUuid(accountId) && Array.isArray(v.organizations) &&
    v.organizations.every(validOrganization) && new Set(v.organizations.map(o => o.id)).size === v.organizations.length &&
    new Set(v.organizations.map(o => o.membershipId)).size === v.organizations.length;
}
