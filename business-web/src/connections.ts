import { ApiError, type CompanyTransport } from './api.js';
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
function label(value: unknown): value is string {
  return typeof value === 'string' && value !== '' && value.trim() === value && size(value) <= 100 && !/[\p{Cc}\p{Cs}]/u.test(value);
}
function parseConnection(raw: unknown) {
  const v = record(raw);
  check(Object.keys(v).length === 8 && isUuid(v.id) && label(v.label) && known(KINDS, v.kind) && known(STATES, v.state) &&
    typeof v.provider === 'string' && v.provider.length <= 64 && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(v.provider) &&
    positive(v.revision) && instant(v.changed_at) && typeof v.approval_current === 'boolean');
  return { id: v.id, label: v.label, kind: v.kind, provider: v.provider, state: v.state, revision: v.revision,
    changed: v.changed_at, current: v.approval_current };
}
type Connection = ReturnType<typeof parseConnection>;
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
  authority: Authority | null; busy: boolean; message: string; items: Connection[]; cursor: string;
  phase: 'idle' | 'preview' | 'confirmed'; rows: ReturnType<typeof outcomes>;
}
type Work = (base: string, signal: AbortSignal) => Promise<Partial<State>>;
function initial(): State {
  return { authority: null, busy: false, message: '', items: [], cursor: '', phase: 'idle', rows: [] };
}
function refusal(error: ApiError, statement: boolean): string {
  if (error.code === 'ENTITLEMENT_REQUIRED') return 'A empresa não tem acesso ativo a esta integração.';
  if (error.kind === 'denied') return 'Acesso negado. Verifique a empresa, a aprovação, a conta de origem e suas permissões.';
  if (error.kind === 'limited') return 'Muitas solicitações. Tente novamente em instantes.';
  if (error.kind === 'conflict') return statement ? 'Os dados mudaram ou há transações conflitantes. Confira o extrato e gere outra prévia.' :
    'Confira a revisão e a liberação do provedor. Consulte as conexões novamente.';
  if (error.kind === 'invalid') return statement ? 'Confira o CSV, a conta de origem e o limite da conexão. Gere outra prévia antes de confirmar.' :
    'Confira o nome, o ID da aprovação e a revisão.';
  return 'Não foi possível verificar os dados no servidor. Tente novamente.';
}

export class Connections {
  state = initial();
  #scope = new AbortController();
  #retry: Work | null = null;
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
  async #run(work: Work, command = false, statement = false): Promise<void> {
    const { authority, busy } = this.state;
    if (!authority || busy || this.#retry && this.#retry !== work || !(statement ? this.importer : this.manage)) return;
    const signal = this.#scope.signal;
    this.state.busy = true; this.render(this.state);
    try {
      const patch = await work('/v1/orgs/' + authority.organization.id + '/integrations/connections/', signal);
      if (signal.aborted) return;
      this.#retry = null;
      if (patch.phase !== 'preview') this.#receipt = null;
      Object.assign(this.state, { rows: [], phase: 'idle' }, patch);
    } catch (e) {
      if (signal.aborted) return;
      const error = e instanceof ApiError ? e : new ApiError('unavailable');
      if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
        this.clear(); this.lost('Entre novamente para confirmar sua identidade.'); return;
      }
      this.#retry = command && error.kind === 'unavailable' ? work : null;
      if (this.#retry) this.state.message = 'Sem confirmação do servidor. Tente novamente com o mesmo pedido.';
      else {
        this.#receipt = null;
        if (error.kind === 'denied' || error.kind === 'conflict') { this.state.items = []; this.state.cursor = ''; }
        this.state.phase = 'idle'; this.state.rows = []; this.state.message = refusal(error, statement);
      }
    } finally {
      if (!signal.aborted) { this.state.busy = false; this.render(this.state); }
    }
  }
  async retry(): Promise<void> { if (this.#retry) await this.#run(this.#retry, true, !!this.#receipt); }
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
    const selected = this.state.items.find(c => c.id === id);
    if (this.locked || !selected || !this.permits(selected, action) || !isUuid(operation)) return;
    const body = { schema_version: 1, operation_id: operation, revision: selected.revision };
    await this.#run(async (base, signal) => {
      const raw = await this.api.privatePost(base + id + '/' + action, body, signal);
      const saved = parseConnection(raw.connection);
      check(saved.id === id && saved.label === selected.label && saved.kind === selected.kind && saved.provider === selected.provider &&
        typeof raw.replayed === 'boolean' && saved.revision > selected.revision &&
        (raw.replayed || saved.revision === selected.revision + 1 && saved.state === (action === 'activate' ? 'ACTIVE' : 'DISABLED')));
      return { items: this.state.items.map(c => c.id === id ? saved : c), message: 'Situação confirmada pelo servidor.' };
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
