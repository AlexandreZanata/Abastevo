// Form validation. Pure functions, DOM-free. The server is authoritative;
// these checks only fail fast with friendly messages.

export const REASON_MIN = 10;
export const REASON_MAX = 500;
export const SEARCH_MIN = 3;
export const TIERS = ['PRO', 'CONTRIBUTOR', 'ENTERPRISE'] as const;
export type Tier = (typeof TIERS)[number];

export function reasonError(raw: string): string | null {
  const length = Array.from(raw.trim()).length;
  if (length < REASON_MIN || length > REASON_MAX) {
    return `Motivo deve ter de ${REASON_MIN} a ${REASON_MAX} caracteres.`;
  }
  return null;
}

// The same words in a row, whatever the case, the spacing and the punctuation:
// the rule of the server for a reason that would keep a removed name.
export function repeatsName(reason: string, name: string): boolean {
  const words = (raw: string): string => ` ${raw.normalize('NFC').toLowerCase().split(/[^\p{L}\p{M}\p{Nd}]+/u).filter(Boolean).join(' ')} `;
  return words(reason).includes(words(name));
}

export function isTier(raw: string): raw is Tier {
  return (TIERS as readonly string[]).includes(raw);
}

export function isUuid(raw: string): boolean {
  return /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(raw);
}

export function searchError(raw: string): string | null {
  if (raw.trim().length < SEARCH_MIN) {
    return `Busca precisa de ao menos ${SEARCH_MIN} caracteres.`;
  }
  return null;
}

const DATE_PATTERN = /^(\d{4})-(\d{2})-(\d{2})$/;

// Calendar days are Brazilian days. Brazil has had no DST since 2019, so the
// civil offset is a fixed UTC-03:00.
export const BRAZIL_OFFSET = '-03:00';
const BRAZIL_OFFSET_MS = -3 * 60 * 60 * 1000;
const HOUR_MS = 60 * 60 * 1000;
const DAY_MS = 24 * HOUR_MS;

// ENT-04: now + 1h <= end_at <= now + 5 years, where the server counts
// 5 years as 5 x 365 days.
export const GRANT_MIN_MS = HOUR_MS;
export const GRANT_MAX_DAYS = 5 * 365;
export const GRANT_MAX_MS = GRANT_MAX_DAYS * DAY_MS;

// Today's calendar date in Brazil, as a UTC-midnight Date (UTC getters on a
// shifted instant).
function brazilToday(now: Date): Date {
  const shifted = new Date(now.getTime() + BRAZIL_OFFSET_MS);
  return new Date(Date.UTC(shifted.getUTCFullYear(), shifted.getUTCMonth(), shifted.getUTCDate()));
}

function formatDate(date: Date): string {
  const year = String(date.getUTCFullYear()).padStart(4, '0');
  const month = String(date.getUTCMonth() + 1).padStart(2, '0');
  const day = String(date.getUTCDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

// Instant check mirroring the server window, both bounds inclusive.
export function endInstantError(endAt: Date, now: Date = new Date()): string | null {
  const end = endAt.getTime();
  if (end < now.getTime() + GRANT_MIN_MS) {
    return 'Data final deve ser ao menos 1 hora depois de agora.';
  }
  if (end > now.getTime() + GRANT_MAX_MS) {
    return `Data final deve estar dentro de 5 anos (${GRANT_MAX_DAYS} dias).`;
  }
  return null;
}

// Optional end date. Empty means open-ended. A provided date must be a real
// calendar day; the instant actually sent (end of that day in Brazil) must
// fit the ENT-04 window. The server stays authoritative.
export function endDateError(raw: string, now: Date = new Date()): string | null {
  const trimmed = raw.trim();
  if (trimmed === '') {
    return null;
  }
  const match = DATE_PATTERN.exec(trimmed);
  if (match === null) {
    return 'Data final deve estar no formato AAAA-MM-DD.';
  }
  const year = Number.parseInt(match[1], 10);
  const month = Number.parseInt(match[2], 10);
  const day = Number.parseInt(match[3], 10);
  const date = new Date(Date.UTC(year, month - 1, day));
  if (
    date.getUTCFullYear() !== year ||
    date.getUTCMonth() !== month - 1 ||
    date.getUTCDate() !== day
  ) {
    return 'Data final inválida.';
  }
  if (date < brazilToday(now)) {
    return 'Data final não pode estar no passado.';
  }
  return endInstantError(new Date(toEndOfDayIso(trimmed)), now);
}

export function defaultEndDate(now: Date = new Date()): string {
  const date = brazilToday(now);
  date.setUTCDate(date.getUTCDate() + 30);
  return formatDate(date);
}

// Last second of the picked calendar day in Brazil, as RFC 3339.
export function toEndOfDayIso(date: string): string {
  return `${date}T23:59:59${BRAZIL_OFFSET}`;
}

export const ROLES = [
  'project_creator',
  'community_moderator',
  'station_reviewer',
  'contributor_curator',
  'support_agent',
] as const;
export type StaffRole = (typeof ROLES)[number];

export function isRole(raw: string): raw is StaffRole {
  return (ROLES as readonly string[]).includes(raw);
}

export const CLAIM_STATES = ['PENDING', 'APPROVED', 'REJECTED', 'WITHDRAWN', 'EXPIRED'] as const;

export function isClaimState(raw: string): boolean {
  return raw === '' || (CLAIM_STATES as readonly string[]).includes(raw);
}

// GitHub login rules (mirror CTB-03): 1–39 chars, alphanumerics or hyphen,
// no leading/trailing hyphen, no double hyphen.
export function githubLoginError(raw: string): string | null {
  const login = raw.trim();
  if (
    login.length < 1 ||
    login.length > 39 ||
    login.startsWith('-') ||
    login.endsWith('-') ||
    login.includes('--') ||
    !/^[A-Za-z0-9-]+$/.test(login)
  ) {
    return 'Login do GitHub inválido.';
  }
  return null;
}

export const FORUM_TITLE_MAX = 120;
export const FORUM_EXCERPT_MAX = 400;
export const FORUM_BODY_MAX = 4000;
export const FORUM_LANDING_ROUTE_MAX = 120;
const FORUM_LANDING_ROUTE_PATTERN = /^\/(guias|ferramentas)\/[a-z0-9]+(?:-[a-z0-9]+)*\/$/;

export const FORUM_CATEGORIES = [
  'FUELS',
  'ELECTRIC',
  'TRAFFIC_RULES',
  'VEHICLES_TECH',
  'ROADS_MOBILITY',
  'DRIVER_ECONOMY',
  'ABASTEVO_DATA',
] as const;
export type ForumCategory = (typeof FORUM_CATEGORIES)[number];

export const FORUM_KINDS = ['EDITORIAL', 'NEWS', 'TOPIC', 'BULLETIN'] as const;
export type ForumKind = (typeof FORUM_KINDS)[number];

export function isForumCategory(raw: string): raw is ForumCategory {
  return (FORUM_CATEGORIES as readonly string[]).includes(raw);
}

export function isForumKind(raw: string): raw is ForumKind {
  return (FORUM_KINDS as readonly string[]).includes(raw);
}

export function forumTitleError(raw: string): string | null {
  const trimmed = raw.trim();
  const count = Array.from(trimmed).length;
  if (count === 0) {
    return 'Título é obrigatório.';
  }
  if (count > FORUM_TITLE_MAX) {
    return `Título deve ter no máximo ${FORUM_TITLE_MAX} caracteres.`;
  }
  return null;
}

export function forumExcerptError(raw: string): string | null {
  const count = Array.from(raw.trim()).length;
  if (count > FORUM_EXCERPT_MAX) {
    return `Resumo deve ter no máximo ${FORUM_EXCERPT_MAX} caracteres.`;
  }
  return null;
}

export function forumBodyError(raw: string): string | null {
  const count = Array.from(raw.trim()).length;
  if (count > FORUM_BODY_MAX) {
    return `Corpo do texto deve ter no máximo ${FORUM_BODY_MAX} caracteres.`;
  }
  return null;
}

export function forumLandingRouteError(raw: string): string | null {
  const trimmed = raw.trim();
  if (trimmed.length === 0) {
    return null;
  }
  if (trimmed.length > FORUM_LANDING_ROUTE_MAX || !FORUM_LANDING_ROUTE_PATTERN.test(trimmed)) {
    return 'Guia ou ferramenta da landing deve usar o formato /guias/<slug>/ ou /ferramentas/<slug>/.';
  }
  return null;
}
