import { ApiError } from './api.js';
import { isUuid, record } from './model.js';
import { check, known } from './reviewqueue.js';

// The sum of every establishment, only in the report and in the cash reads.
export const COMPANY = 'ALL';
export const RANGES = {'': 'Só deste estabelecimento', [COMPANY]: 'Soma de toda a empresa'};
const ROLES = {HEAD_OFFICE:'Matriz', BRANCH:'Filial', NOT_INFORMED:'Estabelecimento'};
// The refusals that tell a panel to ask for an establishment (B-BR-FIS-202).
const UNNAMED = ['ESTABLISHMENT_REQUIRED','ESTABLISHMENT_DEFAULT_REQUIRED'];
export const unnamed = (error: unknown) => error instanceof ApiError && UNNAMED.includes(error.code);

function site(raw: unknown) {
  const r = record(raw);
  check(Object.keys(r).length === 7 && isUuid(r.establishment_id) && typeof r.name === 'string' && r.name.length <= 120 &&
    typeof r.cnpj_suffix === 'string' && /^[0-9A-Z]{4}[0-9]{2}$/.test(r.cnpj_suffix) && known(ROLES,r.role) &&
    typeof r.legal_group === 'number' && Number.isSafeInteger(r.legal_group) && r.legal_group > 0 &&
    typeof r.default === 'boolean' && typeof r.active === 'boolean');
  const suffix = r.cnpj_suffix.slice(0,4) + '-' + r.cnpj_suffix.slice(4);
  const label = (r.name.trim() || ROLES[r.role]) + ' · CNPJ final ' + suffix + (r.active ? '' : ' · retirado do cadastro');
  return {id:r.establishment_id, label, group:r.legal_group, home:r.default, active:r.active};
}
export type Site = ReturnType<typeof site>;

export function parseSites(raw: unknown) {
  const r = record(raw);
  check(Object.keys(r).length === 4 && Array.isArray(r.establishments) && typeof r.required === 'boolean' &&
    typeof r.default_required === 'boolean' && typeof r.company === 'boolean');
  const items = r.establishments.map(site);
  check(new Set(items.map(i => i.id)).size === items.length && items.filter(i => i.home).length <= 1 &&
    (!r.default_required || r.required && !items.some(i => i.home)));
  // Different legal roots can have both the same name and the same CNPJ ending.
  // Put the distinguishing part first so a narrow select still shows it.
  if (new Set(items.map(i => i.label)).size !== items.length) {
    const short = new Set(items.map(i => i.id.slice(-8))).size === items.length;
    for (const i of items) i.label = (short ? 'ID final ' + i.id.slice(-8) : 'ID ' + i.id) + ' · ' + i.label;
  }
  return {items, required:r.required, undecided:r.default_required, company:r.company};
}
export type Sites = ReturnType<typeof parseSites>;

// Keep the current choice while it exists. Otherwise start where the earlier
// postings are, and never in a place that only keeps history.
export function pick(sites: Sites, wanted: string): string {
  const {items} = sites;
  return (items.find(i => i.id === wanted) ?? items.find(i => i.home && i.active) ?? items.find(i => i.active) ?? items[0])?.id ?? '';
}

// Where stock of one establishment can go (B-BR-FIS-205).
export function destinations(sites: Sites | null, from: string): Site[] {
  const origin = sites?.items.find(i => i.id === from);
  return origin ? sites!.items.filter(i => i.active && i.id !== from && i.group === origin.group) : [];
}

// The establishments of a signed client. One establishment needs no list.
export function grantSites(sites: Sites | null, chosen: readonly string[]) {
  if (!sites) return {};
  if (!chosen.length || chosen.length > 20 || new Set(chosen).size !== chosen.length ||
    !chosen.every(id => sites.items.some(i => i.id === id))) throw new ApiError('invalid');
  return {establishment_ids:[...chosen]};
}
export function parseGrantSites(value: unknown): string[] {
  if (value === undefined) return [];
  check(Array.isArray(value) && value.length > 0 && value.length <= 20 && value.every(isUuid) && new Set(value).size === value.length);
  return value;
}
