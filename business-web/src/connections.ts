import { ApiError, type CompanyTransport } from './api.js';
import { FleetApi } from './fleet.js';
import { type Board, type TrackerConfig, type Tracker, trackerAccess, trackerIssue, trackerRow, signalRows, uniqueTrackers, sameBinding,
  validLabel as label, validProvider } from './trackers.js';
import { type Authority, isUuid, record, validOrganization } from './model.js';
import { check, day, instant, known, positive } from './reviewqueue.js';

export const KINDS = {
  TELEMATICS: 'Telemetria', FUEL_CARD_STATEMENT: 'Cartão de combustível', FISCAL_LOOKUP: 'Consulta fiscal',
  DOCUMENT_EXTRACTION: 'Extração de documentos', OUTBOUND_WEBHOOK: 'Webhook de frota', ACCOUNTING_EXPORT: 'Exportação contábil',
};
export const STATES = { CONFIGURED: 'Configurada', ACTIVE: 'Ativa', DEGRADED: 'Com falhas', DISABLED: 'Desativada' };
export const OUTCOMES = { REVIEW_REQUIRED: 'Requer revisão', LINKED: 'Vinculada a um abastecimento aprovado' };
export const HEADER = 'transaction_id,fueling_id,occurred_at,currency,paid_centavos';
const MAX = 64 * 1024; // orgapi.MaxBodyBytes applies to the complete JSON envelope.
const size = (s: string) => new TextEncoder().encode(s).length;
function valid(condition: unknown): asserts condition { if (!condition) throw new ApiError('invalid'); }
function parseConnection(raw: unknown) {
  const v = record(raw);
  check(Object.keys(v).length === 8 && isUuid(v.id) && label(v.label) && known(KINDS, v.kind) && known(STATES, v.state) &&
    validProvider(v.provider) &&
    positive(v.revision) && instant(v.changed_at) && typeof v.approval_current === 'boolean');
  return { id: v.id, label: v.label, kind: v.kind, provider: v.provider, state: v.state, revision: v.revision,
    changed: v.changed_at, current: v.approval_current };
}
export type Connection = ReturnType<typeof parseConnection>;
export const card = (v: Connection) => v.kind === 'FUEL_CARD_STATEMENT' && v.current && v.state === 'ACTIVE';
export const restricted = (v: Connection) => v.kind === 'FISCAL_LOOKUP' || v.kind === 'DOCUMENT_EXTRACTION' ||
  v.kind === 'ACCOUNTING_EXPORT' && v.provider !== 'accounting-csv-v1';

// Every field in the admitted mapping is an identifier, instant, currency or
// integer. None admits embedded quotes, delimiters, card numbers or free text.
// Reject other inputs locally, before any statement bytes leave this device.
export function amounts(csv: string): number[] {
  valid(size(csv) <= MAX);
  const lines = csv.split(/\r?\n/).filter(line => line !== '').map(line => line.split(',').map(field =>
    /^"[^"]*"$/.test(field) ? field.slice(1, -1) : field));
  valid(lines.length > 1 && lines.shift()?.join(',') === HEADER);
  const transactions = new Set<string>(), candidates = new Set<string>();
  return lines.map(fields => {
    const [source, fueling, at, currency, amount] = fields;
    valid(fields.length === 5 && isUuid(source) && !transactions.has(source) &&
      (!fueling || isUuid(fueling) && !candidates.has(fueling)) && currency === 'BRL' &&
      instant(at) && day(at.slice(0, 10)) && !at.startsWith('0000') && Number(at.slice(11, 13)) < 24 &&
      /^\d{2}(?:\.\d{0,8}[1-9])?Z$/.test(at.slice(17)) &&
      /^[1-9]\d{0,12}$/.test(amount) && Number(amount) <= 1_000_000_000_000);
    transactions.add(source); if (fueling) candidates.add(fueling);
    return Number(amount);
  });
}
function outcomes(raw: unknown, expected: number[]) {
  check(Array.isArray(raw) && raw.length === expected.length);
  return raw.map((item, i) => {
    const row = record(item);
    check(Object.keys(row).length === 3 && row.row === i + 1 && row.paid_centavos === expected[i] && known(OUTCOMES, row.status));
    return { number: i + 1, cents: expected[i], status: row.status };
  });
}
type Json = Record<string, unknown>;
type Action = 'activate' | 'disable';
type Receipt = { path: string; body: Json };
interface State {
  board: Board | null; saved: string;
  authority: Authority | null; busy: boolean; message: string; items: Connection[]; cursor: string;
  phase: 'idle' | 'preview' | 'confirmed'; rows: ReturnType<typeof outcomes>;
}
type Work = (base: string, signal: AbortSignal) => Promise<Partial<State>>;
function initial(): State {
  return { board: null, saved: '', authority: null, busy: false, message: '', items: [], cursor: '', phase: 'idle', rows: [] };
}
function refusal(error: ApiError, statement: boolean, tracker: boolean): string {
  if (error.code === 'ENTITLEMENT_REQUIRED') return 'A empresa não tem acesso ativo a esta integração.';
  if (error.kind === 'denied') return 'Acesso negado. Verifique a empresa, a aprovação, a conta de origem e suas permissões.';
  if (error.kind === 'limited') return 'Muitas solicitações. Tente novamente em instantes.';
  if (tracker && error.kind === 'conflict') return 'Confira se o veículo ou o aparelho já tem vínculo ou se a aprovação mudou. Consulte os rastreadores novamente.';
  if (tracker && error.kind === 'invalid') return 'Confira os dados do rastreador e se o veículo permanece ativo.';
  if (error.kind === 'conflict') return statement ? 'Os dados mudaram ou há transações conflitantes. Confira o extrato e gere outra prévia.' :
    'Confira a revisão e a liberação do provedor. Consulte as conexões novamente.';
  if (error.kind === 'invalid') return statement ? 'Confira o CSV, a conta de origem e o limite da conexão. Gere outra prévia antes de confirmar.' :
    'Confira o nome, o ID da aprovação e a revisão.';
  return 'Não foi possível verificar os dados no servidor. Tente novamente.';
}

export class Connections {
  state = initial();
  #scope = new AbortController();
  #comparison?: AbortController;
  #retry: Work | null = null;
  #retryTracker = false;
  #receipt: Receipt | null = null;
  constructor(private readonly api: CompanyTransport, private readonly render: (state: State) => void,
    private readonly lost: (message: string) => void) {}
  get manage(): boolean { return !!this.state.authority?.permissions?.includes('integ.connection.manage'); }
  get importer(): boolean {
    const permissions = this.state.authority?.permissions;
    return !!permissions?.includes('import.batch.run') && permissions.includes('fuel.fueling.review');
  }
  get retryable(): boolean { return !!this.#retry; }
  get locked(): boolean { return this.state.busy || this.retryable || this.state.phase === 'preview'; }
  permits(item: Connection, action: Action): boolean {
    return this.manage && (action === 'disable' ? item.state !== 'DISABLED' :
      action === 'activate' && item.current && item.state !== 'ACTIVE' && !restricted(item));
  }
  clear(): void {
    this.clearQuality();
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null; this.#receipt = null;
    this.state = initial(); this.render(this.state);
  }
  select(authority?: Authority): void {
    this.clear();
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization)) {
      this.state.authority = authority; this.render(this.state);
    }
  }
  discard(): void {
    if (this.state.busy || this.retryable) return;
    this.#receipt = null; this.state.rows = []; this.state.phase = 'idle'; this.state.message = '';
    this.render(this.state);
  }
  async #run(work: Work, command = false, statement = false, tracker = false, comparison?: AbortSignal): Promise<void> {
    const { authority, busy } = this.state;
    if (!authority || busy || tracker && !this.hardware || this.#retry && this.#retry !== work || !(statement ? this.importer : this.manage)) return;
    const signal = this.#scope.signal;
    this.state.busy = true; this.render(this.state);
    try {
      const patch = await work('/v1/orgs/' + authority.organization.id + '/integrations/connections/', comparison ?? signal);
      if (signal.aborted || comparison?.aborted) return;
      this.#retry = null;
      if (patch.phase !== 'preview') this.#receipt = null;
      // The same connection can be open in the device and provider views.
      // Apply a lifecycle response in both, retaining their independent pages.
      if (patch.board && !patch.items) {
        const byID = new Map(patch.board.items.flatMap(t => t.connection ? [[t.connection.id,t.connection] as const] : []));
        if (this.state.items.some(c => byID.has(c.id))) patch.items = this.state.items.map(v => byID.get(v.id) ?? v);
      } else if (patch.board === undefined && patch.items && this.state.board) {
        const byID = new Map(patch.items.map(c => [c.id,c]));
        const items = this.state.board.items.map(t => t.connection && byID.has(t.connection.id)
          ? { ...t, connection: byID.get(t.connection.id)! } : t);
        patch.board = { ...this.state.board, items };
      }
      // A registry or connection update can change the installation being
      // compared. Only a new signal query may populate a refreshed board.
      if (patch.board && !comparison) delete patch.board.quality;
      Object.assign(this.state, { rows: [], phase: 'idle' }, patch);
    } catch (e) {
      if (signal.aborted) return;
      const error = e instanceof ApiError ? e : new ApiError('unavailable');
      if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
        this.clear(); this.lost('Entre novamente para confirmar sua identidade.'); return;
      }
      if (comparison?.aborted && error.kind !== 'denied') return;
      this.#retry = command && error.kind === 'unavailable' ? work : null;
      this.#retryTracker = tracker;
      if (this.#retry) this.state.message = 'Sem confirmação do servidor. Tente novamente com o mesmo pedido.';
      else {
        this.#receipt = null;
        if (error.kind === 'denied' || error.kind === 'conflict' || tracker && !command) {
          this.state.items = []; this.state.cursor = ''; this.state.board = null;
        }
        this.state.phase = 'idle'; this.state.rows = []; this.state.message = refusal(error, statement, tracker);
      }
    } finally {
      if (!signal.aborted) { this.state.busy = false; this.render(this.state); }
    }
  }
  async retry(): Promise<void> { if (this.#retry) await this.#run(this.#retry, true, !!this.#receipt, this.#retryTracker); }
  get hardware(): boolean { return trackerAccess(this.state.authority); }

  // The roster and the vehicle picker have independent cursors. No assignment
  // is inferred from a name and no fleet details beyond the picker are kept.
  async loadTrackers(page: 'all' | 'trackers' | 'vehicles' = 'all'): Promise<void> {
    const { board, authority } = this.state;
    if (!this.hardware || !authority || this.locked || page === 'trackers' && !board?.cursor ||
      page === 'vehicles' && !board?.nextVehicles) return;
    const org = authority.organization.id;
    const current: Board = page === 'all' || !board ? { items: [], cursor: '', vehicles: [], nextVehicles: '' } : board;
    await this.#run(async (_, signal) => {
      const next = { ...current };
      if (page !== 'vehicles') {
        const raw = await this.api.privatePost('/v1/orgs/' + org + '/integrations/trackers/list',
          { limit: 50, ...(current.cursor && { cursor: current.cursor }) }, signal);
        check(Array.isArray(raw.trackers) && raw.trackers.length <= 50 && typeof raw.next_cursor === 'string' &&
          /^[0-9A-Za-z_-]{0,2048}$/.test(raw.next_cursor) && (!raw.next_cursor || raw.trackers.length && current.cursor !== raw.next_cursor));
        // A new registration is shown immediately. Its ID can also sort after
        // the active cursor, so the corresponding page must refresh it once.
        const received = uniqueTrackers(raw.trackers.map(v => trackerRow(v, parseConnection)));
        const indexed = new Map(current.items.map(t => [t.id, t]));
        for (const row of received) {
          const known = indexed.get(row.id);
          check(!known || row.revision >= known.revision && (!known.connection || sameBinding(known, row)));
          indexed.set(row.id, row);
        }
        next.items = uniqueTrackers([...indexed.values()]);
        next.cursor = raw.next_cursor;
      }
      if (page !== 'trackers') {
        check(!signal.aborted);
        const vehicles = await new FleetApi(this.api).assets(org, 'ACTIVE', current.nextVehicles, signal, 'VEHICLE');
        next.vehicles = [...current.vehicles, ...vehicles.items.map(({ id, name, fleet_number, plate }) => ({ id, name, fleet_number, plate }))];
        check(new Set(next.vehicles.map(v => v.id)).size === next.vehicles.length);
        next.nextVehicles = vehicles.nextCursor;
      }
      return { board: next, message: next.items.length ? 'Rastreadores consultados.' : 'Nenhum rastreador cadastrado.' };
    }, false, false, true);
  }

  clearQuality(): void {
    this.#comparison?.abort();
    this.#comparison = undefined;
    delete this.state.board?.quality;
  }

  async compareQuality(assetIds: string[], hours: number, end = Date.now()): Promise<void> {
    const { board, authority } = this.state;
    if (!board || !authority || !this.hardware || this.locked || ![1,8,24,168].includes(hours) ||
        !Number.isFinite(new Date(end).getTime()) || !assetIds.length || assetIds.length > 10 ||
        new Set(assetIds).size !== assetIds.length || assetIds.some(id => !board.items.some(t => t.asset_id === id))) return;
    const starts_at = new Date(end - hours * 3600000).toISOString(), ends_at = new Date(end).toISOString();
    this.clearQuality();
    this.#comparison = new AbortController();
    await this.#run(async (_, signal) => {
      const result = await this.api.privatePost('/v1/orgs/' + authority.organization.id + '/integrations/trackers/quality',
        { asset_ids: assetIds, starts_at, ends_at }, signal);
      const rows = signalRows(result.items, assetIds);
      return { board: { ...board, quality: { starts_at, ends_at, rows } }, message: 'Sinal consultado.' };
    }, false, false, true, this.#comparison.signal);
  }

  async confirmTracker(t: Tracker, operation: string): Promise<void> {
    if (!t.binding_token || t.connection?.current || !this.state.board?.items.includes(t)) return;
    const {asset_id, label, provider, device_code, expected_seconds} = t;
    await this.saveTracker({asset_id, label, provider, device_code, expected_seconds}, operation, t, false, true);
  }

  async saveTracker(draft: TrackerConfig, operation: string, editing?: Tracker, replace = false, confirm = false): Promise<void> {
    const { board, authority } = this.state;
    if (this.locked || !board || !authority || !this.hardware || !isUuid(operation)) return;
    const issue = trackerIssue(board, draft, editing, replace);
    if (issue) { this.state.message = issue; this.render(this.state); return; }
    const body = { schema_version: 1, operation_id: operation, ...draft,
      ...(editing && { tracker_id: editing.id, revision: editing.revision }),
      ...(confirm && { binding_token: editing?.binding_token }),
      ...(replace && { replace_connection_revision: editing?.connection?.revision }) };
    const path = '/v1/orgs/' + authority.organization.id + '/integrations/trackers/save';
    await this.#run(async (_, signal) => {
      const raw = await this.api.privatePost(path, body, signal);
      const saved = trackerRow(raw.tracker, parseConnection);
      const revision = replace || !editing ? 1 : editing.revision + 1;
      check(typeof raw.replayed === 'boolean' && saved.id === (replace || !editing ? operation : editing.id));
      if (raw.replayed && saved.revision > revision) {
        return { board: null, saved: operation, items: [], cursor: '',
          message: 'O pedido anterior foi confirmado e o cadastro já mudou. Consulte os rastreadores novamente.' };
      }
      check(saved.revision === revision && sameBinding(saved, body) &&
        saved.label === body.label && saved.expected_seconds === body.expected_seconds);
      if (replace) check(saved.connection && saved.connection.id === editing?.connection?.id &&
        (raw.replayed || saved.connection.state === 'DISABLED' && saved.last_received_at === null));
      if (confirm && !raw.replayed) check(saved.connection?.current);
      const items = uniqueTrackers([saved, ...board.items.filter(t => t !== editing)]);
      return { board: { ...board, items }, saved: operation, message: replace && saved.connection?.state === 'DISABLED' ?
        'Aparelho substituído. Confira o novo código antes de reativar a conexão.' : saved.connection?.current ?
        'Rastreador salvo. Confira a conexão e a recepção.' :
        'Cadastro salvo. Atualize a lista após a aprovação para confirmar o vínculo.' };
    }, true, false, true);
  }

  async probeTracker(row: Tracker): Promise<void> {
    const { board, authority } = this.state;
    if (!board?.items.includes(row) || !authority || this.locked || !this.hardware) return;
    await this.#run(async (_, signal) => {
      const raw = await this.api.privatePost('/v1/orgs/' + authority.organization.id + '/integrations/trackers/list',
        { asset_id: row.asset_id, limit: 1 }, signal);
      check(Array.isArray(raw.trackers) && raw.trackers.length === 1 && raw.next_cursor === '');
      const next = trackerRow(raw.trackers[0], parseConnection);
      check(next.id === row.id && next.asset_id === row.asset_id && next.revision >= row.revision);
      return { board: { ...board, items: uniqueTrackers(board.items.map(t => t === row ? next : t)) },
        message: 'Recepção consultada para ' + next.label + '.' };
    }, false, false, true);
  }

  async list(next = false): Promise<void> {
    const { cursor, items } = this.state;
    if (this.locked || next && !cursor) return;
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'list', { limit: 20, ...(next ? { cursor } : {}) }, signal);
      check(Array.isArray(raw.connections) && raw.connections.length <= 20 && typeof raw.next_cursor === 'string' &&
        /^[0-9A-Za-z_-]{0,2048}$/.test(raw.next_cursor));
      const all = [...(next ? items : []), ...raw.connections.map(parseConnection)];
      check(new Set(all.map(v => v.id)).size === all.length);
      return { items: all, cursor: raw.next_cursor, message: all.length ? 'Conexões atualizadas.' : 'Nenhuma conexão configurada.' };
    });
  }
  async configure(approval: string, revision: number, name: string, operation: string): Promise<void> {
    if (this.locked || !this.manage) return;
    if (!isUuid(operation) || !isUuid(approval) || !positive(revision) || !label(name)) {
      this.state.message = 'Informe o ID e a revisão da aprovação, além de um nome com até 100 bytes.'; this.render(this.state); return;
    }
    const body = { schema_version: 1, operation_id: operation, approval_id: approval, approval_revision: revision, label: name };
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + 'configure', body, signal);
      const saved = parseConnection(raw.connection);
      check(saved.id === operation && saved.label === name && typeof raw.replayed === 'boolean' &&
        (raw.replayed || saved.state === 'CONFIGURED' && saved.revision === 1));
      return { items: [saved], cursor: '', message: 'Configuração confirmada. Consulte a lista para ver as demais conexões.' };
    }, true);
  }
  async set(id: string, action: Action, operation: string): Promise<void> {
    const selected = this.state.items.find(c => c.id === id) ?? this.state.board?.items.find(t => t.connection?.id === id)?.connection;
    if (this.locked || !selected || !this.permits(selected, action) || !isUuid(operation)) return;
    const body = { schema_version: 1, operation_id: operation, revision: selected.revision };
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + id + '/' + action, body, signal);
      const saved = parseConnection(raw.connection);
      check(saved.id === id && saved.label === selected.label && saved.kind === selected.kind && saved.provider === selected.provider &&
        typeof raw.replayed === 'boolean' && saved.revision > selected.revision &&
        (raw.replayed || saved.revision === selected.revision + 1 && saved.state === (action === 'activate' ? 'ACTIVE' : 'DISABLED')));
      const items = this.state.items.map(c => c.id === id ? saved : c);
      const board = this.state.board;
      const linked = board && { ...board, items: board.items.map(t => t.connection?.id === id ? { ...t, connection: saved } : t) };
      return { items, board: linked, message: 'Situação confirmada pelo servidor.' };
    }, true);
  }
  async preview(id: string, source: string, file: Blob, operation: string): Promise<void> {
    if (this.locked || !this.importer || this.manage && !this.state.items.some(v => v.id === id && card(v))) return;
    await this.#run(async (base, signal) => {
      valid(isUuid(id) && isUuid(source) && isUuid(operation) && file && file.size > 0 && file.size <= MAX);
      let csv: string;
      try { csv = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer()); }
      catch { throw new ApiError('invalid'); }
      check(!signal.aborted);
      const expected = amounts(csv);
      const body = { schema_version: 1, operation_id: operation, source_account_id: source, csv };
      valid(size(JSON.stringify(body)) <= MAX);
      const path = base + id + '/fuel-card/';
      const raw = await this.api.privatePost(path + 'preview', body, signal);
      check(!signal.aborted && raw.replayed === false && typeof raw.preview_token === 'string' && /^[0-9a-zA-Z_-]{1,2048}$/.test(raw.preview_token));
      const rows = outcomes(raw.rows, expected);
      const confirmed = { ...body, preview_token: raw.preview_token };
      valid(size(JSON.stringify(confirmed)) <= MAX);
      this.#receipt = { path: path + 'confirm', body: confirmed };
      return { phase: 'preview', rows, message: 'Prévia pronta. Confira todos os valores antes de confirmar.' };
    }, false, true);
  }
  async confirm(): Promise<void> {
    const receipt = this.#receipt, { rows, phase } = this.state;
    if (this.retryable || phase !== 'preview' || !receipt) return;
    await this.#run(async (base, signal) => {
      check(receipt.path.startsWith(base));
      const raw = await this.api.privatePost(receipt.path, receipt.body, signal);
      const result = outcomes(raw.rows, rows.map(r => r.cents));
      check(typeof raw.replayed === 'boolean' && result.every((r, i) => r.status === rows[i].status));
      return { phase: 'confirmed', rows: result, message: raw.replayed ? 'Confirmação anterior recuperada.' : 'Extrato confirmado.' };
    }, true, true);
  }
}
