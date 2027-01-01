import { ApiError } from './api.js';
import { parseGrantSites } from './fiscalsites.js';
import { keyCount, tally } from './fiscalvalues.js';
import { isUuid, record } from './model.js';
import { check, day, known } from './reviewqueue.js';

export const SCOPE_LABELS = {
  'ledger.read': 'Consultar lançamentos, estoque e relatórios',
  'ledger.write': 'Registrar lançamentos e criar rascunhos',
  'cash.read': 'Consultar contas e histórico de caixa',
  'cash.write': 'Registrar baixas, devoluções, estornos e conferências',
  'schedule.read': 'Consultar agenda, parcelas e saldos das contas',
  'schedule.write': 'Criar, substituir e remover planos de vencimento',
};
const SCOPE_COUNT = Object.keys(SCOPE_LABELS).length;
// Signed calls that the server enforces per paid term. Offers must show these.
export const LIMITS = {STARTER:25_000, BUSINESS:150_000, SCALE:1_000_000};
// Documents that the private journal accepts per paid term (B-BR-FIS-245).
export const DOCUMENTS = {STARTER:100, BUSINESS:1_000, SCALE:5_000};
export const CLIENT_LIMIT = 20;
type Scope = keyof typeof SCOPE_LABELS;
export interface GrantInput { key: string; scopes: string[]; days: string; sites?: string[] }
export interface ClientReview { fingerprint: string; scopes: Scope[]; days: number; sites?: string[] }

function scopes(values: unknown): values is Scope[] {
  return Array.isArray(values) && values.length > 0 && values.length <= SCOPE_COUNT && values.every(v => known(SCOPE_LABELS, v)) &&
    new Set(values).size === values.length;
}

function publicBytes(value: string): Uint8Array<ArrayBuffer> {
  if (typeof value !== 'string' || !/^ed25519:[A-Za-z0-9_-]{43}$/.test(value)) throw new ApiError('invalid');
  const encoded = value.slice(8).replaceAll('-', '+').replaceAll('_', '/') + '=';
  const decoded = atob(encoded);
  // Reject noncanonical padding bits as well as the wrong byte length.
  if (decoded.length !== 32 || btoa(decoded) !== encoded) throw new ApiError('invalid');
  // Match the two reserved encodings refused by the Go grant decoder.
  if (decoded.charCodeAt(0) <= 1 && decoded.slice(1) === '\0'.repeat(31)) throw new ApiError('invalid');
  const bytes = new Uint8Array(32);
  for (let index = 0; index < bytes.length; index++) bytes[index] = decoded.charCodeAt(index);
  return bytes;
}

export async function publicFingerprint(value: string): Promise<string> {
  const bytes = publicBytes(value);
  try {
    const hash = new Uint8Array(await globalThis.crypto.subtle.digest('SHA-256', bytes));
    return Array.from(hash, n => n.toString(16).padStart(2, '0')).join('');
  } finally { bytes.fill(0); }
}

export function grantInput(input: GrantInput) {
  if (!scopes(input.scopes) || typeof input.days !== 'string' || !/^(?:[1-9]|[1-8][0-9]|90)$/.test(input.days))
    throw new ApiError('invalid');
  publicBytes(input.key).fill(0);
  return {public_key:input.key, scopes:[...input.scopes], days:Number(input.days)};
}

function timestamp(value: unknown): string {
  check(typeof value === 'string' && day(value.slice(0,10)) &&
    /^.{10}T(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?(?:Z|[+-](?:[01]\d|2[0-3]):[0-5]\d)$/.test(value) &&
    Number.isFinite(Date.parse(value)));
  return value;
}

function client(raw: unknown) {
  const r = record(raw);
  check(keyCount(r,5,'establishment_ids') && isUuid(r.client_id) && typeof r.fingerprint === 'string' &&
    /^[0-9a-f]{64}$/.test(r.fingerprint) && scopes(r.scopes));
  const created = timestamp(r.created_at), expires = timestamp(r.expires_at);
  const lifetime = Date.parse(expires) - Date.parse(created);
  check(lifetime > 0 && lifetime <= 90 * 86400_000);
  return {id:r.client_id, fingerprint:r.fingerprint, scopes:[...r.scopes], created, expires, sites:parseGrantSites(r.establishment_ids)};
}
export type Client = ReturnType<typeof client>;

// B-BR-FIS-237. The device clock picks the 14 days. The server alone decides
// whether a key still works. No key and no fingerprint belongs in the notice.
export function endingSoon(clients: readonly Client[], now = Date.now()) {
  return clients.filter(item => Date.parse(item.expires) <= now + 14 * 86400_000)
    .sort((a,b) => Date.parse(a.expires) - Date.parse(b.expires)).map(item => ({id:item.id.slice(0,8), expires:item.expires}));
}

function parseActivity(raw: unknown, start: number, end: number) {
  const r = record(raw);
  check(Object.keys(r).length === 5);
  const since = tally(r.since), replays = tally(r.replays), refusals = tally(r.refusals);
  const quota_exceeded = tally(r.quota_exceeded), rate_limited = tally(r.rate_limited);
  // The two reasons are disjoint. Subtract before comparing to keep the
  // arithmetic exact even at the maximum representable count.
  check(quota_exceeded <= refusals && rate_limited <= refusals - quota_exceeded);
  check(since ? since >= start && since < end : !replays && !refusals);
  return {since,replays,refusals,quota_exceeded,rate_limited};
}

export function parseClients(raw: unknown, includeActivity = false) {
  const r = record(raw);
  check(Object.keys(r).length === (includeActivity ? 8 : 7) && typeof r.enabled === 'boolean' &&
    Array.isArray(r.clients) && r.clients.length <= CLIENT_LIMIT);
  const start = tally(r.term_start), end = tally(r.term_end), limit = tally(r.limit), used = tally(r.used);
  const plan = r.plan;
  check(r.enabled ? known(LIMITS, plan) && limit === LIMITS[plan] && used <= limit &&
    start > 0 && end > start && end <= 253402300799 : plan === '' && !start && !end && !limit && !used);
  const clients = r.clients.map(client);
  check(new Set(clients.map(v => v.id)).size === clients.length &&
    new Set(clients.map(v => v.fingerprint)).size === clients.length);
  const activity = includeActivity ? parseActivity(r.activity,start,end) : null;
  return {enabled:r.enabled, plan, start, end, limit, used, remaining:limit-used, clients, activity,
    warning:r.enabled && used*5 >= limit*4, exhausted:r.enabled && used === limit};
}
export type ClientList = ReturnType<typeof parseClients>;
