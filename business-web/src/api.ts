import type { GoogleProof } from './companygoogle.js';
import { isUuid, record } from './model.js';
import { type Overrun, parseOverrun } from './overruns.js';

export type Failure = 'unauthenticated' | 'fresh' | 'denied' | 'unavailable' | 'cancelled' | 'limited' | 'conflict' | 'review' | 'invalid';
export interface RefusalDetail { retryAfter?: number; reasons?: Record<string, string>; noAnswer?: boolean }
export class ApiError extends Error {
  readonly code: string;
  readonly fields: readonly string[];
  // Registered range and format codes by field, for the text beside it.
  readonly reasons: Readonly<Record<string, string>>;
  // Seconds the server asked to wait; 0 when it did not say.
  readonly retryAfter: number;
  // The answer never came: no connection, or the time limit passed.
  readonly noAnswer: boolean;
  constructor(readonly kind: Failure, code = '', fields: string[] = [], readonly overrun: Overrun | null = null, detail: RefusalDetail = {}) {
    super('Company request refused');
    this.code = SAFE_CODES.has(code) ? code : '';
    this.fields = Object.freeze(fields.filter(safeField));
    this.reasons = Object.freeze(Object.fromEntries(Object.entries(detail.reasons ?? {}).filter(([field, reason]) => safeField(field) && SAFE_REASON.test(reason))));
    this.retryAfter = detail.retryAfter ?? 0;
    this.noAnswer = detail.noAnswer === true;
  }
}
const SAFE_CODES = new Set(['ORG_SETUP_INCOMPLETE','LEGAL_ENTITY_NOT_VERIFIED','OWNER_REQUIRES_PERSONAL_ACCOUNT','OPERATION_ID_REUSED','CONFLICT','ENTITLEMENT_REQUIRED','ORG_SUSPENDED','ORG_ARCHIVED','VALIDATION_FAILED','FRESH_AUTH_REQUIRED','FORBIDDEN','NOT_FOUND','UNAUTHENTICATED','RATE_LIMITED','DUPLICATE_REVIEW_REQUIRED','SELF_APPROVAL','PERIOD_LOCKED','BUDGET_EXCEEDED','SUPPLIER_DOCUMENT_TAKEN','PARTY_DOCUMENT_TAKEN','ROUTE_POINT_LIMIT','GEOFENCE_INVALID_GEOMETRY','METER_REQUIRED','READING_REQUIRED','QUOTE_REQUIRED','QUOTE_EXPIRED','OVERRUN_NOT_APPROVED','HOLD_OPEN','INVOICE_REQUIRED','CONTROL_DISABLED','FINDING_CLOSED','EXPORT_TOO_LARGE','EXPORT_FORMAT_UNAVAILABLE','EXPORT_QUEUE_FULL','EXPORT_NOT_READY','EXPORT_EXPIRED','STOCK_INSUFFICIENT','STOCK_PRODUCT_MISMATCH','STOCK_CHANGED','BANK_REFERENCE_IN_USE','OPENING_UNAVAILABLE','DRAFT_RESERVED','ESTABLISHMENT_REQUIRED','ESTABLISHMENT_DEFAULT_REQUIRED','ESTABLISHMENT_CLOSED','ESTABLISHMENT_PAIR_REFUSED','ASSET_HAS_OPEN_OPERATIONS','ASSET_IDENTIFIER_TAKEN','RESERVATION_CONFLICT','MERGE_CONFLICT','ORG_HAS_OPEN_OPERATIONS','TRANSFER_PENDING','ASSIGNMENT_OVERLAP','METER_ALREADY_IN_SERVICE','READING_ALREADY_SUPERSEDED','AMENDMENT_REQUIRED','LAST_OWNER','LAST_UNIT','STRUCTURE_IN_USE','OPEN_RESPONSIBILITIES','MANAGED_ACCOUNT_RESTRICTED','LIMIT_REACHED','EMPLOYEE_HAS_ACCESS','MEMBERSHIP_SUSPENDED',
  'account.key-invalid','account.account-suspended','account.account-deleted','account.session-budget-exhausted']);
const SAFE_REASON = /^(?:RANGE_\d{1,3}_\d{1,3}|LENGTH_1_120|IANA_TIME_ZONE_REQUIRED|DISTINCT_SCOPED_MEMBER_OR_EMPTY|REQUIRED|DUPLICATE|AFTER_TODAY|TOO_EARLY|DIFFERS_FROM_PARTY|PARTY_ERASED|NOT_MATCHING)$/;
const safeField = (value: string): boolean => ['name','registration_number','code','identifier','cnpj','time_zone','unit_id','tanks','meters','active_unit','active_owner','terms','reason','given_on','returned_on','paid_on','occurred_on','valid_to','membership_id','consumption_display','approval_levels_default','closure_period_days','trips','agreements','fiscal_subscription','buyer','supplier_id','review_required.trips','review_required.fuelings','review_required.expenses','policies.intake_window_days','policies.clock_skew_limit_seconds','policies.delegation_maximum_days','policies.invitation_validity_days','policies.activation_validity_hours','policies.require_invitation_confirmation'].includes(value) || /^responsibilities\.(?:review_fallback|platform_notices|data_protection|billing)\.(?:primary|substitute)$/.test(value);
export interface SessionView { accountId: string; authenticatedAt: string; expiresAt: string }
export interface SessionPort {
  readonly authenticated: boolean;
  readonly deadline: number;
  signIn(key: string | GoogleProof, signal?: AbortSignal): Promise<SessionView>;
  read(signal?: AbortSignal): Promise<SessionView>;
  signOut(signal?: AbortSignal): Promise<void>;
  forget(): void;
}
export interface CompanyTransport {
  privatePost(path: string, body: unknown, signal?: AbortSignal): Promise<Record<string, unknown>>;
}
export interface ExportTransport {
  readonly authenticated: boolean;
  privateExport(org: string, id: string, signal: AbortSignal): Promise<Record<string, unknown>>;
}
// EMP-CHECK-004 (EDR-329): the audited document content path only.
export interface ContentTransport {
  privateContent(path: string, body: unknown, signal?: AbortSignal): Promise<Record<string, unknown>>;
}
type Fetch = (path: string, init: RequestInit) => Promise<Response>;
const PREFIX = '/v1/org-access/session/';
const KEY_LOGIN = '/v1/accounts/keys/login';
const IDLE = 30 * 60_000;
const JSON_LIMIT = 64 * 1024;
// Only successful responses on paths already admitted by privatePost.
function successLimit(path: string): number {
  // A live page carries up to 100 positions and 50 alerts. The fence list
  // includes polygons and recipients plus up to 100 events and 100 alerts.
  if (path.endsWith('/tracking/live/list')) return 512 * 1024;
  if (path.endsWith('/tracking/geofences/list')) return 2 * 1024 * 1024;
  // Budget about 20 KiB per order across 200 rows including line items
  // and up to six bids. Keep writes and unsuccessful responses at 64 KiB.
  if (path.endsWith('/maintenance/work-orders/list') || path.endsWith('/maintenance/work-orders/review/list')) return 4 * 1024 * 1024;
  // Route responses include up to 102 annotated stops. A valid 64 KiB
  // command can expand when text is escaped and publication data is added.
  if (path.endsWith('/routes/plans/read') || path.endsWith('/routes/plans/save')) return 512 * 1024;
  // Replay returns the track with its gaps and logbook. The server leaves out
  // points of a very long trip to stay below this limit.
  if (path.endsWith('/track/replay')) return 4 * 1024 * 1024;
  if (path.endsWith('/fiscal/stock/read')) return 8192;
  // A company can declare hundreds of establishments, each in one short row.
  if (path.endsWith('/fiscal/establishments/read')) return 4 * JSON_LIMIT;
  // One stored XML of at most 1 MiB, with its markup escaped.
  if (path.endsWith('/fiscal/archive/open')) return 4 * 1024 * 1024;
  // At most 100 items, 100 postings and 100 draft references.
  if (path.endsWith('/fiscal/overview/read')) return 2 * JSON_LIMIT;
  // A preview names every problem of up to 500 lines.
  if (path.endsWith('/fueling-imports/preview')) return 4 * JSON_LIMIT;
  return JSON_LIMIT;
}
// EMP-CHECK-004 (EDR-329): one audited JPEG of at most 5 MiB, base64 in JSON.
const CONTENT_LIMIT = 8 * 1024 * 1024;
const TIMEOUT = 10_000;
// A report of 200 rows is 10 MB of JSON. The API waits as long for its content.
const EXPORT_TIMEOUT = 120_000;
// The three requests of one sign-in share this limit.
const SIGN_IN_TIMEOUT = 15_000;

// AbortSignal.any is missing before Safari 17.4, Chrome 116 and Firefox 124.
function bounded(signal?: AbortSignal, limit = TIMEOUT): AbortSignal {
  const timeout = AbortSignal.timeout(limit);
  if (!signal) return timeout;
  if (typeof AbortSignal.any === 'function') return AbortSignal.any([signal, timeout]);
  const combined = new AbortController();
  for (const source of [signal, timeout]) {
    if (source.aborted) combined.abort(source.reason);
    else source.addEventListener('abort', () => combined.abort(source.reason), { once: true });
  }
  return combined.signal;
}
const silence = (): ApiError => new ApiError('unavailable', '', [], null, { noAnswer: true });
function waitSeconds(response: Response): number {
  const seconds = Number(response.headers.get('Retry-After'));
  return Number.isSafeInteger(seconds) && seconds > 0 ? seconds : 0;
}
export class CompanyApi implements SessionPort {
  #csrf = '';
  #accountId = '';
  #expires = 0;
  #seen = 0;
  #epoch = 0;
  constructor(private readonly send: Fetch, private readonly now = () => Date.now()) {}
  get authenticated(): boolean { return this.#csrf !== '' && this.now() < this.deadline; }
  get deadline(): number { return Math.min(this.#expires, this.#seen + IDLE); }
  forget(): void { this.#epoch++; this.#csrf = ''; this.#accountId = ''; this.#expires = 0; this.#seen = 0; }
  #request(path: string, body: unknown, csrf: string, signal?: AbortSignal, keepalive = false, timeout = TIMEOUT): Promise<Response> {
    const headers: Record<string, string> = { 'Content-Type': 'application/json', Accept: 'application/json' };
    if (csrf !== '') headers['X-CSRF'] = csrf;
    return this.send(path, {
      method: 'POST', headers, body: JSON.stringify(body), credentials: 'same-origin',
      cache: 'no-store', redirect: 'error', referrerPolicy: 'no-referrer', keepalive, signal: bounded(signal, timeout),
    });
  }
  // The company plane answers a credential-free read with 401/403 when it is
  // on; 404 means it is off. Checking first keeps the account key, and the
  // account session family its login creates, out of a sign-in that cannot work.
  async #available(signal?: AbortSignal): Promise<void> {
    let response: Response;
    try {
      response = await this.#request(PREFIX + 'read', {}, '', signal);
      await response.body?.cancel();
    } catch { throw signal?.aborted ? new ApiError('cancelled') : silence(); }
    if (response.status === 401 || response.status === 403) return;
    throw new ApiError(response.status === 429 ? 'limited' : 'unavailable', '', [], null, { retryAfter: waitSeconds(response) });
  }
  // Bound decoded bytes while streaming. Refusals always keep the default.
  async #json(response: Response, limit = JSON_LIMIT): Promise<Record<string, unknown>> {
    if (!response.headers.get('Content-Type')?.toLowerCase().startsWith('application/json')) throw new ApiError('unavailable');
    const reader = response.body?.getReader();
    if (!reader) throw new ApiError('unavailable');
    let size = 0;
    const chunks: Uint8Array[] = [];
    try {
      for (;;) {
        const part = await reader.read();
        if (part.done) break;
        size += part.value.length;
        if (size > limit) { await reader.cancel(); throw new ApiError('unavailable'); }
        chunks.push(part.value);
      }
    } finally { reader.releaseLock(); }
    const bytes = new Uint8Array(size);
    let offset = 0;
    for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.length; }
    return record(JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(bytes)));
  }
  // A 401 is an invalid credential unless the registered company code says the
  // account proof is no longer fresh; an unreadable refusal stays a 401.
  async #refusal(response: Response): Promise<ApiError> {
    const error = await this.#businessError(response, 'unauthenticated');
    return error.code === 'FRESH_AUTH_REQUIRED' ? new ApiError('fresh', error.code) : error;
  }
  async #post(path: string, body: unknown, csrf: string, signal?: AbortSignal, keepalive = false, limit = JSON_LIMIT, timeout = TIMEOUT): Promise<Record<string, unknown>> {
    let answered = false;
    try {
      const response = await this.#request(path, body, csrf, signal, keepalive, timeout);
      answered = true;
      if (!response.ok) {
        if (response.status === 401) throw await this.#refusal(response);
        if (response.status === 403 || response.status === 404) {
          const denial = await this.#businessError(response, 'denied');
          // Only a real 404 permits retaining the inventory page on an exact miss.
          if (response.status === 403 && denial.code === 'NOT_FOUND' && path.endsWith('/fiscal/stock/read')) throw new ApiError('denied');
          throw denial;
        }
        if (response.status === 429) throw await this.#businessError(response, 'limited');
        if (response.status === 410 && path.includes('/reports/exports/')) throw await this.#businessError(response, 'conflict');
        if (response.status === 410 && path === KEY_LOGIN) throw await this.#businessError(response, 'denied');
        if (response.status === 409) {
          const raw = await this.#json(response);
          const refusal = record(raw.error);
          throw this.#safeError(refusal, refusal.code === 'DUPLICATE_REVIEW_REQUIRED' ? 'review' : 'conflict');
        }
        if (response.status === 422 || response.status === 400) throw await this.#businessError(response, 'invalid');
        throw new ApiError('unavailable');
      }
      if (!response.headers.get('Cache-Control')?.split(',').map(v => v.trim().toLowerCase()).includes('no-store')) throw new ApiError('unavailable');
      return await this.#json(response, limit);
    } catch (error) {
      if (signal?.aborted) throw new ApiError('cancelled');
      if (error instanceof ApiError) throw error;
      // The time limit may also cut an answer that had started.
      throw answered && !(error instanceof DOMException) ? new ApiError('unavailable') : silence();
    }
  }
  #safeError(raw: Record<string, unknown>, kind: Failure, retryAfter = 0): ApiError {
    const details = Array.isArray(raw.details) ? raw.details.slice(0, 32).map(v => record(v)) : [];
    const fields = details.map(v => v.field).filter((v): v is string => typeof v === 'string' && safeField(v));
    const reasons: Record<string, string> = {};
    for (const { field, code } of details) if (typeof field === 'string' && typeof code === 'string') reasons[field] = code;
    return new ApiError(kind, typeof raw.code === 'string' ? raw.code : '', fields, raw.code === 'BUDGET_EXCEEDED' ? parseOverrun(raw.details) : null, { retryAfter, reasons });
  }
  async #businessError(response: Response, kind: Failure): Promise<ApiError> {
    const retryAfter = waitSeconds(response);
    try { return this.#safeError(record((await this.#json(response)).error), kind, retryAfter); }
    catch { return new ApiError(kind, '', [], null, { retryAfter }); }
  }
  #view(raw: Record<string, unknown>): SessionView {
    if (!isUuid(raw.account_id) || typeof raw.authenticated_at !== 'string' || typeof raw.expires_at !== 'string' ||
        !Number.isFinite(Date.parse(raw.authenticated_at)) || !Number.isFinite(Date.parse(raw.expires_at)) ||
        Date.parse(raw.expires_at) <= this.now()) throw new ApiError('unauthenticated');
    return { accountId: raw.account_id, authenticatedAt: raw.authenticated_at, expiresAt: raw.expires_at };
  }
  #current(epoch: number): void { if (epoch !== this.#epoch) throw new ApiError('cancelled'); }
  async signIn(key: string | GoogleProof, signal?: AbortSignal): Promise<SessionView> {
    this.forget();
    const epoch = this.#epoch;
    if (typeof key !== 'string' && (!/^[a-f0-9]{64}$/.test(key.nonce) || !key.credential || key.credential.length > 4096))
      throw new ApiError('unauthenticated');
    if (typeof key === 'string' && (key.length === 0 || key.length > 256)) throw new ApiError('unauthenticated', 'account.key-invalid');
    const limit = bounded(signal, SIGN_IN_TIMEOUT);
    try {
      await this.#available(limit);
      this.#current(epoch);
      // Account proof is local to this exchange; no refresh token is kept. A
      // company_web family is single-use and never refreshes, so web sign-ins
      // do not use up the account's app session budget.
      const proof = typeof key === 'string'
        ? await this.#post(KEY_LOGIN, { account_key: key, purpose: 'company_web' }, '', limit)
        : await this.#post('/v1/accounts/providers/login', {provider: 'google', purpose: 'company_web', id_token: key.credential, nonce: key.nonce}, '', limit);
      this.#current(epoch);
      const session = record(proof.session);
      const account = record(proof.account);
      if (!isUuid(session.family_id) || typeof session.access_token !== 'string' || session.access_token.length === 0 || !isUuid(account.account_id)) throw new ApiError('unavailable');
      const raw = await this.#post(PREFIX + 'login', { family_id: session.family_id, access_token: session.access_token }, '', limit);
      this.#current(epoch);
      const view = this.#view(raw);
      if (view.accountId !== account.account_id || typeof raw.csrf_token !== 'string' || !/^abv_company_csrf_[0-9a-f]{64}$/.test(raw.csrf_token)) throw new ApiError('unauthenticated');
      this.#csrf = raw.csrf_token; this.#accountId = view.accountId;
      this.#expires = Date.parse(view.expiresAt); this.#seen = this.now();
      return view;
    } catch (error) {
      const current = epoch === this.#epoch;
      if (current) this.forget();
      // The shared limit passed and nobody left the page.
      if (current && !signal?.aborted && error instanceof ApiError && error.kind === 'cancelled') throw silence();
      throw error;
    }
  }
  async read(signal?: AbortSignal): Promise<SessionView> {
    if (!this.authenticated) { this.forget(); throw new ApiError('unauthenticated'); }
    const epoch = this.#epoch;
    try {
      const raw = await this.#post(PREFIX + 'read', {}, this.#csrf, signal);
      this.#current(epoch);
      const view = this.#view(raw);
      if (view.accountId !== this.#accountId) throw new ApiError('unauthenticated');
      this.#expires = Date.parse(view.expiresAt); this.#seen = this.now();
      return view;
    } catch (error) {
      if (epoch === this.#epoch && error instanceof ApiError && ['unauthenticated', 'fresh', 'denied'].includes(error.kind)) this.forget();
      throw error;
    }
  }
  async privatePost(path: string, body: unknown, signal?: AbortSignal): Promise<Record<string, unknown>> {
    if (!/^\/v1\/orgs\/[0-9a-f-]{36}\/documents\/[0-9a-f-]{36}\/(?:balance\/read|amount\/record|allocations\/create)$/.test(path) &&
        !/^\/v1\/org-access\/(?:contexts\/(?:list|read)|organizations\/(?:create|setups\/list))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:organization\/activate|settings\/(?:read|change|history|revision\/read|responsibility-members\/list|places\/list))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:employees\/(?:list|create|matches|[0-9a-f-]{36}\/(?:read|change|complete|rehire|driver-profile\/(?:read|change)|merge\/(?:preview|confirm)))|invitations\/(?:list|issue|[0-9a-f-]{36}\/(?:read|resend|revoke|confirm|reject|acceptance\/read)))$/.test(path) &&
        // Company closure, ownership, declared documents and the trip location rule.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:lifecycle\/(?:open-items|change)|ownership-transfer\/(?:propose|read|accept|cancel)|tracking\/policy\/(?:read|change))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/legal-entities\/(?:create|list|[0-9a-f-]{36}\/(?:read|identifier\/read|withdraw|establishments\/(?:create|list|[0-9a-f-]{36}\/change)))$/.test(path) &&
        // Current role scopes and membership actions, all rechecked by the server.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:roles\/(?:assign|list|[0-9a-f-]{36}\/(?:change|end))|delegations\/(?:list|create|[0-9a-f-]{36}\/revoke))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/memberships\/[0-9a-f-]{36}\/(?:read|suspend|reactivate|offboarding\/(?:read|complete)|devices\/(?:list|[0-9a-f-]{36}\/revoke))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:units|cost-centres|teams)\/(?:list|create|[0-9a-f-]{36}\/(?:read|change|archive|restore))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/teams\/[0-9a-f-]{36}\/members\/(?:list|[0-9a-f-]{36}\/(?:add|remove))$/.test(path) &&
        // Company fleet preparation and the scoped review queues.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fleet\/assets\/(?:coverage|create|[0-9a-f-]{36}\/(?:read|change|activate|deactivate|reactivate|dispose|disposal\/revert|archive|discard|lifecycle\/list|acquisition\/record|(?:unit|cost-centre)-allocations\/list|attachments\/(?:list|attach|[0-9a-f-]{36}\/detach)|transfers\/(?:list|create|[0-9a-f-]{36}\/cancel)|tenures\/(?:list|change)|reservations\/(?:request|[0-9a-f-]{36}\/(?:confirm|cancel))|blocks\/(?:create|[0-9a-f-]{36}\/remove)|meters\/(?:list|install)|assignments\/(?:list|create|[0-9a-f-]{36}\/end)))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fleet\/assets\/[0-9a-f-]{36}\/meters\/[0-9a-f-]{36}\/(?:latest|change|readings\/(?:list|suspect\/list|[0-9a-f-]{36}\/decide))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/sync\/reviews\/(?:meter-readings|trips|fuelings|expenses)\/(?:list|[0-9a-f-]{36}\/(?:read|resolve))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fuelings\/(?:review\/list|[0-9a-f-]{36}\/(?:void|place\/link|amendments\/(?:propose|decide|withdraw)|review\/(?:read|decide|keep-both)))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/expenses\/(?:(?:review|mine)\/list|[0-9a-f-]{36}\/(?:review\/(?:read|decide)|split\/(?:read|save)|category\/(?:read|set)|mine\/(?:read|resubmit)))$/.test(path) &&
        // EMP-TRIP-022 board: mission reads/commands and the reads it composes.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:missions\/(?:list|create|[0-9a-f-]{36}\/(?:read|plan|assign|cancel|vehicle\/change|reservations\/request|assignees\/list))|fleet\/assets\/(?:list|[0-9a-f-]{36}\/(?:availability\/read|reservations\/list|blocks\/list))|cost-centres\/list)$/.test(path) &&
        // Scoped trip review and exact meter corrections. Content stays on its audited route.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/trips\/(?:list|review\/list|open\/list|[0-9a-f-]{36}\/(?:read|review\/(?:read|decide)|amendments\/propose|close|handover(?:\/receivers\/list)?))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/checklists\/(?:templates\/(?:create|list|[0-9a-f-]{36}\/(?:read|publish|policy|archive))|assets\/[0-9a-f-]{36}\/applicable)$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/reports\/exports\/(?:request|list|[0-9a-f-]{36}\/read)$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/reports\/schedules\/(?:list|save)$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/memberships\/[0-9a-f-]{36}\/(?:notifications\/self\/(?:list|count|[0-9a-f-]{36}\/read)|notification-preferences\/self\/(?:read|update))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/integrations\/trackers\/(?:list|save|quality)$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/integrations\/connections\/(?:list|configure|[0-9a-f-]{36}\/(?:activate|disable|fuel-card\/(?:preview|confirm)))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fueling-imports\/(?:preview|confirm|list|[0-9a-f-]{36}\/(?:read|reverse))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/finance\/periods\/(?:list|(?!0000)\d{4}-(?:0[1-9]|1[0-2])\/(?:read|close|reopen))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/budgets\/(?:lines\/(?:list|create|[0-9a-f-]{36}\/exceptions\/list)|overrun\/(?:read|save))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fleet\/suppliers\/(?:create|list|names\/list|[0-9a-f-]{36}\/(?:update|archive))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/reimbursements\/(?:list|mine\/list|[0-9a-f-]{36}\/(?:read|pay|reverse))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/advances\/(?:list|mine\/list|give|[0-9a-f-]{36}\/(?:read|settle|decline|return|reverse))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/payables\/(?:list|expenses\/list|create|[0-9a-f-]{36}\/(?:read|pay|reverse|cancel))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/support\/(?:list|decide)$/.test(path) &&
        // EMP-CHECK-004 panel: run queue, run read and release, incident queue, read and decide.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:checklists\/(?:runs\/(?:list|[0-9a-f-]{36}\/release)|assets\/[0-9a-f-]{36}\/runs\/[0-9a-f-]{36}\/read)|incidents\/reports\/(?:list|[0-9a-f-]{36}\/(?:read|decide)))$/.test(path) &&
        // F5 live navigation & operations panel.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:tracking\/(?:alerts\/cases\/(?:read|change)|live\/list|geofences\/(?:list|create|[0-9a-f-]{36}\/change))|trips\/[0-9a-f-]{36}\/(?:location\/live\/read|track\/replay)|routes\/(?:plans\/(?:read|save)|suggestions\/evaluate))$/.test(path) &&
        // Company billing overview and an explicit fleet plan selection.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/subscriptions\/(?:plan\/read|vehicles\/select)$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/data\/(?:usage\/read|keys\/(?:list|issue|[0-9a-f-]{36}\/(?:rotate|revoke))|watchlists\/(?:list|create|[0-9a-f-]{36}\/disable))$/.test(path) &&
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/fiscal\/(?:overview\/read|establishments\/(?:read|default)|stock\/(?:read|history)|report\/read|journal\/read|entries\/post|drafts\/(?:create|review|preview|goods-preview)|products\/(?:read|save)|codes\/search|parties\/(?:list|read|save|erase|draft|choose)|checkout\/start|cash\/(?:read|movements|history|record|agenda|schedule|terms|compare|reconcile)|clients\/(?:list|grant|revoke)|archive\/(?:list|open|hold)|accountant\/(?:income|ageing))$/.test(path) &&
        // Management, maintenance and intelligence commands.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:intelligence\/(?:kpis\/overview|consumption\/read|findings\/(?:list|decide)|settings\/(?:read|save))|approvals\/policy\/(?:read|save)|expense-categories\/(?:list|save)|audit\/events\/list|maintenance\/(?:plans\/(?:list|save)|work-orders\/(?:list|save|review\/(?:list|decide)))|stock\/(?:tanks\/(?:list|save)|movements\/(?:list|record))|consolidation\/grants\/list)$/.test(path) &&
        // Station agreements panel: exactly the reads and commands agreements.ts sends.
        !/^\/v1\/orgs\/[0-9a-f-]{36}\/(?:station-agreements\/(?:list|propose|[0-9a-f-]{36}\/(?:read|suspend|end))|fueling-authorizations\/(?:list|issue|[0-9a-f-]{36}\/cancel)|fueling-redemptions\/list)$/.test(path)) throw new ApiError('denied');
    return this.#private(path, body, signal, successLimit(path));
  }
  // The public directory answers anyone; no session, token or company travels.
  async publicStation(cnpj: string, signal?: AbortSignal): Promise<Record<string, unknown>> {
    if (!/^[A-Z0-9]{12}[0-9]{2}$/.test(cnpj)) throw new ApiError('invalid');
    try {
      const response = await this.send('/v1/stations/by-cnpj/' + cnpj, {
        method: 'GET', headers: { Accept: 'application/json' }, credentials: 'omit',
        redirect: 'error', referrerPolicy: 'no-referrer', signal: bounded(signal),
      });
      if (response.ok) return await this.#json(response);
      await response.body?.cancel();
      throw new ApiError(response.status === 404 ? 'denied' : response.status === 400 ? 'invalid' : response.status === 429 ? 'limited' : 'unavailable');
    } catch (error) {
      if (signal?.aborted) throw new ApiError('cancelled');
      throw error instanceof ApiError ? error : new ApiError('unavailable');
    }
  }
  // EMP-CHECK-004 (EDR-329): only the audited document content path, with its
  // own bound; never reachable through privatePost.
  async privateContent(path: string, body: unknown, signal?: AbortSignal): Promise<Record<string, unknown>> {
    if (!/^\/v1\/orgs\/[0-9a-f-]{36}\/documents\/[0-9a-f-]{36}\/content\/(?:access|read)$/.test(path)) throw new ApiError('denied');
    return this.#private(path, body, signal, CONTENT_LIMIT);
  }
  // A grant is never a link and never leaves the transport. The two POSTs
  // must use the same tenant, export, CSRF session and cancellation scope.
  async privateExport(org: string, id: string, signal: AbortSignal): Promise<Record<string, unknown>> {
    if (!isUuid(org) || !isUuid(id)) throw new ApiError('denied');
    if (signal.aborted) throw new ApiError('cancelled');
    const epoch = this.#epoch;
    const base = '/v1/orgs/' + org + '/reports/exports/' + id + '/';
    const grant = await this.#private(base + 'access', {}, signal, JSON_LIMIT);
    this.#current(epoch);
    if (signal.aborted) throw new ApiError('cancelled');
    if (grant.export_id !== id || Object.keys(grant).length !== 3 || typeof grant.capability !== 'string' ||
        !/^[A-Za-z0-9_-]{1,2048}$/.test(grant.capability) || typeof grant.expires_at !== 'string' ||
        !(Date.parse(grant.expires_at) > this.now())) throw new ApiError('unavailable');
    const limit = 4 * Math.ceil(16 * 1024 * 1024 / 3) + 1024;
    const file = await this.#private(base + 'content', { capability: grant.capability }, signal, limit, EXPORT_TIMEOUT);
    this.#current(epoch);
    if (signal.aborted) throw new ApiError('cancelled');
    if (file.export_id !== id || !Object.keys(file).every(k =>
      ['export_id','media_type','sha256','row_count','byte_count','content_base64'].includes(k))) throw new ApiError('unavailable');
    return file;
  }
  async #private(path: string, body: unknown, signal: AbortSignal | undefined, limit: number, timeout = TIMEOUT): Promise<Record<string, unknown>> {
    if (!this.authenticated) { this.forget(); throw new ApiError('unauthenticated'); }
    const epoch = this.#epoch;
    try {
      const raw = await this.#post(path, body, this.#csrf, signal, false, limit, timeout);
      this.#current(epoch);
      if (!this.authenticated) { this.forget(); throw new ApiError('unauthenticated'); }
      this.#seen = this.now();
      return raw;
    } catch (error) {
      if (epoch === this.#epoch && error instanceof ApiError && ['unauthenticated', 'fresh'].includes(error.kind)) this.forget();
      throw error;
    }
  }
  // Logout is not tied to page work: keepalive lets it finish after pagehide.
  async signOut(signal?: AbortSignal): Promise<void> {
    const csrf = this.#csrf;
    this.forget();
    if (csrf === '') return;
    const raw = await this.#post(PREFIX + 'logout', {}, csrf, signal, true);
    if (raw.logged_out !== true) throw new ApiError('unavailable');
  }
}
