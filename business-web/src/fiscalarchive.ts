import { ApiError, type CompanyTransport } from './api.js';
import { integer, keyCount, monthPattern, tally } from './fiscalvalues.js';
import { type Authority, isUuid, record } from './model.js';
import { CompanyPanel, type PanelState } from './privatepanel.js';
import { check, day, known, positive } from './reviewqueue.js';

export const MODELS = { '55': 'NF-e', '65': 'NFC-e', NFSE: 'NFS-e' };
export const REASONS = { TAX_AUDIT: 'Fiscalização', LITIGATION: 'Processo', INTERNAL_REVIEW: 'Conferência interna' };
// No state says that a document may go: nothing here removes one (B-BR-FIS-252).
export const RETENTION = { NO_TERM: 'Sem prazo definido', KEPT: 'Em prazo de guarda', TERM_ENDED: 'Prazo de guarda encerrado', HELD: 'Retido' };
const PAGE = 50, TOTAL = 5000;
const hash = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{64}$/.test(v);

function document(raw: unknown, month: string, term: number) {
  const r = record(raw), state = r.retention_state, until = r.retention_until;
  check(keyCount(r,9,'retention_until') && isUuid(r.document_id) && known(MODELS,r.model) && integer(r.series,99999) >= 0 &&
    positive(r.number) && day(r.starts_on) && r.starts_on.startsWith(month + '-') && hash(r.sha256) &&
    positive(r.bytes) && r.bytes <= 1 << 20 && known(RETENTION,state));
  const revision = tally(r.hold_revision), held = revision % 2 === 1;
  // The hold wins over the term, and a term always names its last day.
  check((state === 'HELD') === held && (until === undefined) === !term && (term || held || state === 'NO_TERM') &&
    (!term || day(until) && until >= r.starts_on && state !== 'NO_TERM'));
  return { id: r.document_id, model: r.model, series: tally(r.series), number: r.number, day: r.starts_on, sha: r.sha256,
    bytes: r.bytes, revision, held, state, until: day(until) ? until : '' };
}
export type StoredDocument = ReturnType<typeof document>;

export function parseArchive(raw: unknown, month: string) {
  const r = record(raw), term = tally(r.retention_months), cursor = r.next_cursor;
  check(Object.keys(r).length === 5 && r.month === month && term <= 1200 && Array.isArray(r.items) && r.items.length <= PAGE &&
    typeof r.more === 'boolean' && typeof cursor === 'string' && cursor.length <= 2048 &&
    (r.more ? cursor.trim() !== '' && r.items.length === PAGE : cursor === ''));
  const items = r.items.map(v => document(v,month,term));
  check(new Set(items.map(i => i.id)).size === items.length);
  return { term, items, cursor };
}

async function file(raw: unknown, item: StoredDocument) {
  const r = record(raw), name = r.file_name;
  check(Object.keys(r).length === 4 && r.document_id === item.id && r.sha256 === item.sha && typeof r.xml === 'string' &&
    typeof name === 'string' && /^(?:55|65|nfse)-\d{3,5}-\d{9,16}-[0-9a-f-]{36}\.xml$/.test(name) && name.endsWith('-' + item.id + '.xml'));
  const bytes = new TextEncoder().encode(r.xml);
  const sum = new Uint8Array(await globalThis.crypto.subtle.digest('SHA-256',bytes));
  check(bytes.length === item.bytes && Array.from(sum, b => b.toString(16).padStart(2,'0')).join('') === item.sha);
  return { name, blob: new Blob([bytes], { type: 'application/xml' }) };
}

interface Shown { month: string; term: number; items: StoredDocument[]; cursor: string }
const initial = (): Shown => ({ month: '', term: 0, items: [], cursor: '' });

// B-BR-FIS-251 to 253 and 255. Stored documents of one month, read again after each change.
export class FiscalArchive extends CompanyPanel<Shown> {
  constructor(api: CompanyTransport, render: (state: PanelState<Shown>) => void, lost: (message: string) => void,
    private readonly save: (file: Blob, name: string) => void) {
    super(api, render, lost, ['fiscal.document.read'], initial);
  }
  // Only for the whole company, and only where the server announces Fiscal.
  override select(authority?: Authority): void {
    super.select(authority?.features?.includes('fiscal') && authority.permissions?.includes('fiscal.document.read') ? authority : undefined);
  }
  get paged(): boolean { return !!this.state.cursor || this.state.items.length >= PAGE; }
  get canHold(): boolean { return this.whole('fiscal.document.approve'); }
  protected override refused(error: ApiError): string {
    if (error.kind === 'conflict') return 'A retenção deste documento mudou. Consulte o mês novamente.';
    if (error.kind === 'unavailable') return 'O arquivo está indisponível ou não confere com o registro. Tente novamente.';
    return super.refused(error);
  }
  // A failed download leaves the list that was read.
  protected override kept(error: ApiError): Partial<Shown> {
    const { month, term, items, cursor } = this.state;
    return error.kind === 'unavailable' || error.kind === 'limited' ? { month, term, items, cursor } : {};
  }
  async #page(base: string, signal: AbortSignal, month: string, cursor = '') {
    return parseArchive(await this.api.privatePost(base + 'fiscal/archive/list', { month, ...(cursor && { cursor }) }, signal), month);
  }
  async list(month: string): Promise<void> {
    if (this.locked) return;
    if (!monthPattern.test(month)) { this.message('Informe um mês entre 01/2000 e 12/2099.'); return; }
    await this.run(async (base, signal) => {
      const page = await this.#page(base, signal, month);
      return { month, ...page, message: page.items.length ? '' : 'Nenhum documento guardado neste mês.' };
    });
  }
  async next(): Promise<void> {
    const { month, items, cursor } = this.state;
    if (this.locked || !cursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#page(base, signal, month, cursor);
      const all = [...items, ...page.items];
      check(page.cursor !== cursor && all.length <= TOTAL && new Set(all.map(v => v.id)).size === all.length);
      return { ...page, items: all, message: '' };
    });
  }
  #current(item: StoredDocument): boolean { return !this.locked && this.state.items.includes(item); }
  async open(item: StoredDocument): Promise<void> {
    if (!this.#current(item)) return;
    await this.run(async (base, signal) => {
      const { name, blob } = await file(await this.api.privatePost(base + 'fiscal/archive/open', { document_id: item.id }, signal), item);
      if (!signal.aborted) this.save(blob, name);
      return { message: 'XML conferido e baixado. Documento de teste, sem valor fiscal.' };
    });
  }
  async hold(item: StoredDocument, reason: string, operation: string): Promise<void> {
    if (!this.#current(item) || !this.canHold || !known(REASONS,reason) || !isUuid(operation)) return;
    const { month } = this.state;
    const body = { schema_version: 1, operation_id: operation, document_id: item.id, action: item.held ? 'RELEASE' : 'PLACE', reason,
      expected_hold_revision: item.revision };
    await this.run(async (base, signal, received) => {
      const r = record(await this.api.privatePost(base + 'fiscal/archive/hold', body, signal));
      check(Object.keys(r).length === 2 && r.operation_id === operation && typeof r.replayed === 'boolean');
      received();
      return { month, ...await this.#page(base, signal, month), message: item.held ? 'Retenção liberada.' : 'Documento retido.' };
    }, true);
  }
}
