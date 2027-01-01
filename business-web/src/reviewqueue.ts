import { dateTime, money } from './format.js';
import { ApiError, type CompanyTransport, type ContentTransport } from './api.js';
import { CheckPanelApi, type ContentFile } from './checks.js';
import { isDataMode, type Authority, isUuid, record, may, validOrganization } from './model.js';
import { type OverLine, type Overrun } from './overruns.js';

export const REVIEW = { DRAFT: 'Rascunho', SUBMITTED: 'Aguardando análise', IN_REVIEW: 'Em análise', APPROVED: 'Aprovada', REJECTED: 'Rejeitada', RETURNED: 'Devolvida para correção' };
export const RESULT = { OPEN: 'IN_REVIEW', APPROVE: 'APPROVED', REJECT: 'REJECTED', RETURN: 'RETURNED' } as const;
export const STEP = { SUBMIT: 'Enviado', OPEN: 'Análise iniciada', RESUBMIT: 'Reenviado', AMEND: 'Correção proposta', APPROVE: 'Aprovação', REJECT: 'Rejeição', RETURN: 'Devolução para correção' };
export type Decision = Exclude<keyof typeof RESULT, 'OPEN'>;
export type Review = keyof typeof REVIEW | 'CANCELLED' | 'VOIDED';
export const pending = (state: Review): boolean => state === 'SUBMITTED' || state === 'IN_REVIEW';
export function validReason(v: unknown, required = true): v is string {
  return typeof v === 'string' && (!required && v === '' || v.trim() !== '') && !/[\p{Cc}\p{Cs}]/u.test(v) && [...v].length <= 280;
}
export function instant(v: unknown): v is string {
  return typeof v === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?Z$/.test(v) && Number.isFinite(Date.parse(v));
}
export function day(v: unknown): v is string {
  return typeof v === 'string' && /^\d{4}-\d\d-\d\d$/.test(v) && Number.isFinite(Date.parse(v)) && new Date(v).toISOString().slice(0, 10) === v;
}
export function positive(v: unknown): v is number { return typeof v === 'number' && Number.isSafeInteger(v) && v > 0; }
export function check(condition: unknown): asserts condition { if (!condition) throw new ApiError('unavailable'); }
export function known<T extends object>(options: T, v: unknown): v is Extract<keyof T, string> {
  return typeof v === 'string' && Object.hasOwn(options, v);
}
export interface RecordRef { id: string; asset: string; driver?: string; revision: number; review: Review }
export interface QueueState<Item, Detail> {
  phase: 'closed' | 'idle' | 'loading' | 'ready' | 'failed' | 'denied';
  authority: Authority | null; items: Item[]; cursor: string; history: boolean; listedAt: string;
  detail: Detail | null; message: string; vehicle: string; driver: string;
  overrun: Overrun & { names: Record<string, string> } | null;
}
type Work = (org: string, signal: AbortSignal) => Promise<void>;
type Json = Record<string, unknown>;
type Render<I, D> = (state: QueueState<I, D>) => void;
function initial<I, D>(): QueueState<I, D> {
  return { phase: 'closed', authority: null, items: [], cursor: '', history: false, listedAt: '', detail: null, message: '', vehicle: '', driver: '', overrun: null };
}

// A name is optional help. A failed lookup falls back to the record's
// reference; never expand the review permission to profile or vehicle access.
export async function labels(api: CompanyTransport, authority: Authority | null, at: { asset: string; driver?: string }, signal: AbortSignal) {
  const lookup = async (id: string, route: string) => {
    try {
      const view = await api.privatePost('/v1/orgs/' + authority!.organization.id + '/' + route + '/' + id + '/read', {}, signal);
      check(view.id === id);
      const fields = route === 'employees' ? [view.display_name] : [view.name, view.fleet_number];
      return fields.filter(v => typeof v === 'string' && v.length <= 200 && v).join(' · ');
    } catch (error) {
      if (error instanceof ApiError && ['fresh', 'unauthenticated', 'denied'].includes(error.kind)) throw error;
      return '';
    }
  };
  const [vehicle, driver] = await Promise.all([
    at.asset && may(authority, 'fleet.asset.read') ? lookup(at.asset, 'fleet/assets') : '',
    at.driver && authority?.permissions?.includes('idn.employee.read') ? lookup(at.driver, 'employees') : '',
  ]);
  return { vehicle, driver };
}

// The names of what each budget line limits. The same optional help: without a
// name, or without the right to read it, the line shows a reference.
async function limited(api: CompanyTransport, authority: Authority | null, lines: OverLine[], signal: AbortSignal): Promise<Record<string, string>> {
  const names: Record<string, string> = {}, root = '/v1/orgs/' + authority!.organization.id + '/';
  const read = async (permission: string, path: string, body: Json, rows: (view: Json) => unknown[]) => {
    if (!may(authority, permission)) return;
    try {
      for (const row of rows(await api.privatePost(root + path, body, signal))) {
        const v = record(row), name = [v.display_name ?? v.name, v.fleet_number ?? v.code].filter(x => typeof x === 'string' && x.length <= 200 && x).join(' · ');
        if (name && lines.some(line => line.target === v.id)) names[String(v.id)] = name;
      }
    } catch (error) {
      if (error instanceof ApiError && ['fresh', 'unauthenticated'].includes(error.kind)) throw error;
    }
  };
  const targets = (dimension: OverLine['dimension']) => [...new Set(lines.filter(line => line.dimension === dimension).map(line => line.target))].slice(0, 5);
  await Promise.all([
    ...(['UNIT', 'COST_CENTRE'] as const).filter(kind => targets(kind).length).map(kind => read('org.settings.read', 'settings/places/list', { limit: 100, kind }, view => Array.isArray(view.items) ? view.items : [])),
    ...targets('ASSET').map(id => read('fleet.asset.read', 'fleet/assets/' + id + '/read', {}, view => [view])),
    ...targets('EMPLOYEE').map(id => read('idn.employee.read', 'employees/' + id + '/read', {}, view => [view])),
  ]);
  return names;
}
const OVERRUN = {
  AVAILABLE: 'Este gasto passa do orçamento. Confira os limites e, se for o caso, aprove como exceção.',
  ABOVE_MAXIMUM: 'Este gasto passa do orçamento mais do que o máximo permitido pela empresa.',
  OTHER_PERSON: 'Este gasto passa do orçamento. A decisão é de outra pessoa.',
};

// One operation at a time per panel. Only losing the scope cancels an in-flight
// command. Once an acknowledgement or conflict arrives, retry only the read.
export abstract class ReviewQueue<Item extends RecordRef, Detail extends RecordRef> {
  state = initial<Item, Detail>();
  #scope = new AbortController();
  #retry: Work | null = null;
  #writing = false;
  #again: ((exception: Json) => Promise<void>) | null = null;
  protected abstract readonly resource: 'trips' | 'fuelings' | 'expenses';
  protected get audience(): 'review' | 'mine' { return 'review'; }
  protected relevant(record: RecordRef): boolean { return pending(record.review); }
  // An optional filter of the history, sent with each page.
  protected get narrowed(): { state?: Review } { return {}; }
  // What a detail asks for by name, because the installed apps do not know it.
  protected get asked(): Json { return {}; }
  protected refresh(item: Item, detail: Detail): Item { return { ...item, review: detail.review, revision: detail.revision }; }
  protected abstract readonly permission: string;
  protected abstract parseRow(raw: unknown): Item;
  protected abstract parseDetail(raw: unknown, id: string): Detail;
  constructor(protected readonly api: CompanyTransport, private readonly render: Render<Item, Detail>, private readonly sessionLost: (message: string) => void) {}
  get retryable(): boolean { return this.#retry !== null; }
  get locked(): boolean { return !this.state.authority || this.state.phase === 'loading' || this.#writing; }
  protected show(patch: Partial<QueueState<Item, Detail>>): void {
    this.state = { ...this.state, ...patch };
    this.render(this.state);
  }
  clear(): void {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null; this.#writing = false; this.#again = null;
    this.state = initial(); this.render(this.state);
  }
  select(authority?: Authority): void {
    this.clear();
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization) && may(authority, this.permission)) {
      this.show({ authority, phase: 'idle' });
    }
  }
  async retry(): Promise<void> {
    if (this.state.phase === 'failed' && this.#retry) await this.run(this.#retry, this.#writing);
  }
  protected finishBalance(message: string): void {
    this.#writing = false;
    this.show({ phase: 'ready', message });
  }
  protected async run(work: Work, writing = false): Promise<void> {
    const { authority } = this.state;
    if (!authority || this.state.phase === 'loading') return;
    const signal = this.#scope.signal;
    this.#retry = null; this.#writing = writing;
    this.show({ phase: 'loading', message: '' });
    try {
      await work(authority.organization.id, signal);
    } catch (error) {
      if (signal.aborted) return;
      if (error instanceof ApiError) {
        if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
          this.clear(); this.sessionLost('Sua confirmação de acesso expirou. Entre novamente.'); return;
        }
        if (error.kind === 'denied') {
          this.clear(); this.show({ phase: 'denied', message: 'Não foi possível confirmar seu acesso. Selecione a empresa novamente.' }); return;
        }
        if (error.kind === 'invalid' || error.code === 'SELF_APPROVAL' || error.code === 'PERIOD_LOCKED' || error.code === 'BUDGET_EXCEEDED') {
          this.#writing = false;
          const message = error.code === 'SELF_APPROVAL' ? 'Esta análise precisa ser feita por outra pessoa da empresa.' :
            error.code === 'BUDGET_EXCEEDED' ? 'Saldo insuficiente no orçamento para aprovar este gasto. Consulte os limites do período com o responsável financeiro.' :
            error.code === 'PERIOD_LOCKED' ? 'O período está fechado. Consulte o responsável financeiro.' :
            'A empresa recusou os dados. Confira os campos antes de continuar.';
          this.show({ phase: 'failed', message }); return;
        }
      }
      this.#retry = work;
      this.show({ phase: 'failed', message: writing ? 'Sem confirmação do servidor. Tente novamente com a mesma operação.' :
        'Não foi possível consultar o servidor. Verifique a conexão e tente novamente.' });
    }
  }
  async list(next = false, history = this.state.history): Promise<void> {
    if (this.locked || next && !this.state.cursor) return;
    const cursor = next ? this.state.cursor : '';
    await this.run(async (org, signal) => {
      const raw = await this.api.privatePost('/v1/orgs/' + org + '/' + this.resource + '/' + this.audience + '/list',
        { limit: 20, ...(cursor && { cursor }), ...(history && { history, ...this.narrowed }) }, signal);
      if (signal.aborted) return;
      check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 &&
        typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor));
      const items = raw.items.map(item => this.parseRow(item));
      check(new Set(items.map(i => i.id)).size === items.length && items.every(i => history ? !this.narrowed.state || i.review === this.narrowed.state : this.relevant(i)));
      this.show({ phase: 'ready', items, history, cursor: raw.next_cursor, listedAt: new Date().toISOString(), detail: null, overrun: null });
    });
  }
  async open(id: string, message = ''): Promise<void> {
    if (this.locked) return;
    if (!isUuid(id)) { this.show({ message: 'Confira o código do registro.' }); return; }
    this.show({ detail: null, vehicle: '', driver: '', overrun: null });
    await this.run(async (org, signal) => {
      const raw = await this.api.privatePost('/v1/orgs/' + org + '/' + this.resource + '/' + id + '/' + this.audience + '/read', this.asked, signal);
      if (signal.aborted) return;
      const detail = this.parseDetail(raw, id);
      // Never present a decision as still pending from an older queue snapshot.
      const items = this.state.items
        .filter(i => i.id !== id || this.state.history || this.relevant(detail))
        .map(i => i.id !== id ? i : this.refresh(i, detail));
      const { vehicle, driver } = await labels(this.api, this.state.authority, detail, signal);
      if (!signal.aborted) this.show({ phase: 'ready', items, detail, vehicle, driver, message });
    });
  }
  protected async send(tail: 'review/decide' | 'review/keep-both' | 'void' | 'amendments/propose' | 'amendments/decide' | 'amendments/withdraw' | 'mine/resubmit' | 'place/link', fields: Json, validAck: (raw: Json) => boolean, success: string | ((raw: Json) => string), exception?: Json): Promise<void> {
    const { detail } = this.state;
    if (this.locked || !detail) return;
    this.state = { ...this.state, overrun: null };
    // The link of a place has its own revision, apart from the review sequence.
    const body = Object.freeze({ schema_version: 1, operation_id: crypto.randomUUID(), ...(tail !== 'place/link' && { revision: detail.revision }), ...fields, ...(exception && { budget_exception: exception }) });
    await this.run(async (org, signal) => {
      let message: string;
      try {
        const reply = await this.api.privatePost('/v1/orgs/' + org + '/' + this.resource + '/' + detail.id + '/' + tail, body, signal);
        check(typeof reply.replayed === 'boolean' && validAck(reply));
        message = exception ? 'Aprovação acima do orçamento registrada como exceção.' : typeof success === 'string' ? success : success(reply);
      } catch (error) {
        if (error instanceof ApiError && error.code === 'BUDGET_EXCEEDED' && error.overrun) {
          const { overrun } = error, names = await limited(this.api, this.state.authority, overrun.lines, signal);
          if (signal.aborted) return;
          this.#writing = false;
          this.#again = next => this.send(tail, fields, validAck, success, next);
          this.show({ phase: 'failed', overrun: { ...overrun, names }, message: (exception ? 'O orçamento ou a regra mudou, e a exceção não foi registrada. ' : '') + OVERRUN[overrun.who] });
          return;
        }
        if (!(error instanceof ApiError) || error.kind !== 'conflict' || error.code === 'SELF_APPROVAL' || error.code === 'PERIOD_LOCKED' || error.code === 'BUDGET_EXCEEDED') throw error;
        message = (exception ? 'A exceção não foi registrada. ' : '') + 'O registro mudou ou a ação está indisponível. Confira a situação atual antes de continuar.';
      }
      if (signal.aborted) return;
      this.#writing = false;
      this.state = { ...this.state, detail: null, phase: 'ready' };
      await this.open(detail.id, message);
      if (!signal.aborted && this.state.phase === 'failed' && this.#retry) {
        this.show({ message: message + ' Falha ao consultar o histórico. Tente novamente para atualizar.' });
      }
    }, true);
  }
  // The refused approval again, for exactly the lines on screen (B-BR-EMP-791).
  async except(reason: string): Promise<void> {
    const { overrun } = this.state;
    if (this.locked || overrun?.who !== 'AVAILABLE' || !this.#again) return;
    if (!validReason(reason)) { this.show({ message: 'Informe o motivo da exceção em uma linha de até 280 caracteres.' }); return; }
    await this.#again({ policy_revision: overrun.revision, reason, lines: overrun.lines.map(line => ({ line_id: line.id, over_centavos: line.over })) });
  }
  // Another choice in the form is another decision.
  dismiss(): void { if (!this.locked && this.state.overrun) this.show({ overrun: null, message: '' }); }
}

// The company amount of an approval that accepted less than the share that was
// sent, or '' for all of it (B-BR-EMP-754).
export function lowered(v: unknown): string {
  if (v === undefined) return '';
  check(typeof v === 'string' && /^[1-9]\d{0,11}$/.test(v));
  return v;
}

// The approvals of a cost that needs more than one person (B-BR-EMP-747..748).
// Servers before this field, and costs that one person decides, send nothing.
export function parseApprovals(raw: unknown, review: Review, warnings: object = {}) {
  if (raw === undefined) return null;
  const v = record(raw), open = v.open_to_you, required = v.required ?? 0;
  check(Array.isArray(v.given) && v.given.length <= 2 && typeof open === 'boolean' && (pending(review)
    ? (required === 2 || required === 3) && v.given.length < required : required === 0 && !open && v.given.length > 0));
  const given = v.given.map(value => {
    const step = record(value), notes = Object.entries(record(step.warning_notes)), approved = lowered(step.approved_company_centavos);
    check(instant(step.recorded_at) && validReason(step.reason, approved !== '') && notes.every(([code, text]) => known(warnings, code) && validReason(text)));
    return { at: step.recorded_at, reason: step.reason, approved, notes: notes as [string, string][] };
  });
  return { required: required as number, given, open };
}
export type Approvals = ReturnType<typeof parseApprovals>;
export function approvalsHelp(at: Approvals): string {
  if (!at?.required) return '';
  const { required, given, open } = at;
  return 'Este valor precisa da aprovação de ' + required + ' pessoas; ' + (given.length ? given.length + (given.length > 1 ? ' já aprovaram' : ' já aprovou') : 'ninguém aprovou ainda') + '. ' + (!open
    ? 'A próxima aprovação é de outra pessoa que analise todos os registros da empresa.'
    : required - given.length > 1 ? 'Depois da sua, ainda faltará outra pessoa.' : 'A sua aprovação é a última.');
}
// An approval that still needs another person keeps the review open.
export const partialAck = (ack: Json, sequence: number): boolean => ack.sequence === sequence && ack.state === 'IN_REVIEW' && (ack.approval_step === 1 || ack.approval_step === 2);
export const decided = (ack: Json): string => ack.approval_step ? 'Sua aprovação foi registrada. O valor só conta depois da aprovação de outra pessoa.' : 'Decisão registrada no servidor.';

export const STORAGE = { UPLOADING: 'Envio em andamento', RECEIVED: 'Em verificação', STORED: 'Armazenado', QUARANTINED: 'Retido para verificação',
  FAILED: 'Falha no envio', REPLACED: 'Substituído', DELETED: 'Excluído' };

export function parseReceipts(raw: unknown) {
  check(Array.isArray(raw));
  const attachments = raw.map(value => {
    const a = record(value);
    check(isUuid(a.document_id) && known(STORAGE, a.storage_state));
    return { id: a.document_id, storage: a.storage_state };
  });
  check(new Set(attachments.map(a => a.id)).size === attachments.length);
  return attachments;
}
// The other costs with the same receipt (B-BR-EMP-843). An older server says nothing.
export type ReceiptMatch = { kind: 'FUELING' | 'EXPENSE'; id: string; day: string; review: keyof typeof REVIEW; paid: string; same: boolean };
const COST = { FUELING: 'Abastecimento', EXPENSE: 'Despesa' };
export function parseMatches(raw: unknown, self: string): ReceiptMatch[] {
  if (raw === undefined) return [];
  check(Array.isArray(raw) && raw.length > 0 && raw.length <= 20);
  const matches = raw.map(value => {
    const m = record(value);
    check(known(COST, m.kind) && isUuid(m.cost_id) && m.cost_id !== self && (m.reporting_day === '' || day(m.reporting_day)) &&
      known(REVIEW, m.state) && typeof m.paid_centavos === 'string' && /^(0|[1-9]\d{0,18})$/.test(m.paid_centavos) && typeof m.same_document === 'boolean');
    return { kind: m.kind, id: m.cost_id, day: m.reporting_day as string, review: m.state, paid: m.paid_centavos, same: m.same_document };
  });
  check(new Set(matches.map(m => m.id)).size === matches.length);
  return matches;
}
export type OpenCost = (kind: ReceiptMatch['kind'], id: string) => void;
// Enough to read a receipt, and bounded for the memory of a phone.
const LARGEST_SIDE = 3000;
const recordOf = (detail: WithReceipts | null): string => detail ? [detail.id, ...detail.attachments.map(a => a.id)].join(':') : '';
type WithReceipts = RecordRef & { attachments: ReturnType<typeof parseReceipts>; matches?: ReceiptMatch[] };

type DocumentBalance = { revision: number; total: string; allocated: string; remaining: string };
const parseBalance = (raw: unknown): DocumentBalance => {
  const b = record(raw);
  const amount = (v: unknown): v is string => typeof v === 'string' && /^(0|[1-9]\d{0,11}|1000000000000)$/.test(v);
  check(positive(b.revision) && b.revision <= 1001 && amount(b.total_centavos) && amount(b.allocated_centavos) && amount(b.remaining_centavos));
  const total = b.total_centavos, allocated = b.allocated_centavos, remaining = b.remaining_centavos;
  check(BigInt(total) === BigInt(allocated) + BigInt(remaining) && (b.revision === 1) === (allocated === '0'));
  check(b.state === (allocated === '0' ? 'UNALLOCATED' : remaining === '0' ? 'RECONCILED' : 'PARTIALLY_ALLOCATED'));
  return { revision: b.revision, total, allocated, remaining };
};
function receiptCents(value: string): string | null {
  const match = /^(0|[1-9]\d{0,10})(?:[,.](\d{1,2}))?$/.exec(value.trim());
  if (!match) return null;
  const cents = BigInt(match[1]) * 100n + BigInt((match[2] ?? '').padEnd(2, '0'));
  return cents <= 1000000000000n ? String(cents) : null;
}
export abstract class ReceiptQueue<Item extends RecordRef, Detail extends WithReceipts> extends ReviewQueue<Item, Detail> {
  private readonly documents: CheckPanelApi;
  constructor(api: CompanyTransport & ContentTransport, render: (state: QueueState<Item, Detail>) => void, sessionLost: (message: string) => void) {
    super(api, render, sessionLost);
    this.documents = new CheckPanelApi(api);
  }
  #loaded?: { detail: Detail; id: string; balance: DocumentBalance | null };
  override clear(): void { this.#loaded = undefined; super.clear(); }
  canConfer(id: string): boolean {
    return this.audience === 'review' && this.state.authority?.permissions?.includes('doc.document.confer') === true &&
      this.state.detail?.attachments.some(a => a.id === id && a.storage === 'STORED') === true;
  }
  balance(id: string): DocumentBalance | null | undefined {
    const prior = this.#loaded;
    return prior && prior.id === id && prior.detail === this.state.detail && this.canConfer(id) ? prior.balance : undefined;
  }
  async readBalance(id: string): Promise<void> {
    const detail = this.state.detail;
    if (this.locked || !detail || !this.canConfer(id)) return;
    this.#loaded = undefined;
    await this.run(async (org, signal) => {
      const reply = await this.api.privatePost('/v1/orgs/' + org + '/documents/' + id + '/balance/read', {}, signal);
      if (signal.aborted || this.state.detail !== detail || !this.canConfer(id)) return;
      this.#loaded = { id, detail, balance: reply.balance === null ? null : parseBalance(reply.balance) };
      this.show({ phase: 'ready', message: reply.balance === null ? 'O total deste comprovante ainda não foi informado.' : 'Saldo do comprovante atualizado.' });
    });
  }
  async recordTotal(id: string, value: string, allocate = false): Promise<void> {
    const detail = this.state.detail, before = this.balance(id);
    if (this.locked || !detail || before === undefined || (before !== null) !== allocate) return;
    if (allocate && !this.state.authority?.permissions?.includes('doc.document.allocate')) return;
    const cents = receiptCents(value);
    if (cents === null || (before && (cents === '0' || BigInt(cents) > BigInt(before.remaining)))) {
      this.show({ message: 'Confira o valor em reais e use até duas casas decimais.' }); return;
    }
    const tail = before ? 'allocations/create' : 'amount/record';
    const body = Object.freeze({ schema_version: 1, operation_id: crypto.randomUUID(), total_centavos: before?.total ?? cents,
      ...(before && { revision: before.revision, line_centavos: cents, target: { kind: this.resource === 'fuelings' ? 'FUELING' : 'EXPENSE', id: detail.id } }) });
    await this.run(async (org, signal) => {
      try {
        const reply = await this.api.privatePost('/v1/orgs/' + org + '/documents/' + id + '/' + tail, body, signal);
        if (signal.aborted) return;
        const balance = parseBalance(reply);
        check(typeof reply.replayed === 'boolean' && balance.total === body.total_centavos && balance.revision === (before?.revision ?? 0) + 1);
        check(BigInt(balance.allocated) === (before ? BigInt(before.allocated) + BigInt(cents) : 0n));
        this.#loaded = { id, detail, balance };
        this.finishBalance(before ? 'Valor distribuído no lançamento.' : 'Total do comprovante registrado. Nenhuma despesa foi criada.');
      } catch (error) {
        if (signal.aborted) return;
        if (!(error instanceof ApiError) || error.kind !== 'conflict') throw error;
        this.#loaded = undefined;
        this.finishBalance('O comprovante mudou. Consulte o saldo atualizado antes de continuar.');
      }
    }, true);
  }
  canDownload(id: string): boolean {
    return this.state.authority?.permissions?.includes('doc.document.view_content') === true &&
      this.state.detail?.attachments.some(a => a.id === id && a.storage === 'STORED') === true;
  }
  async content(id: string): Promise<ContentFile | null> {
    if (this.locked || !this.canDownload(id)) return null;
    let file: ContentFile | null = null;
    await this.run(async (org, signal) => {
      try {
        const result = await this.documents.content(org, id, signal);
        if (signal.aborted || !this.canDownload(id)) return;
        file = result;
        this.show({ phase: 'ready', message: 'Acesso ao comprovante registrado no servidor.' });
      } catch (error) {
        if (signal.aborted) return;
        if (error instanceof ApiError && ['denied', 'fresh', 'unauthenticated'].includes(error.kind)) throw error;
        // Content is never queued for retry. Each new access needs a fresh action.
        this.show({ phase: 'failed', message: 'Não foi possível abrir o comprovante. Solicite novamente.' });
      }
    });
    return file;
  }
}

// Review queues use the same keyboard and retry behaviour. Private fields and
// entered reasons are removed from the DOM on a scope change, including logout.
export function reviewElements(doc: Document, prefix: string) {
  function el<T extends HTMLElement = HTMLElement>(id: string): T {
    const element = doc.getElementById(prefix + '-' + id);
    if (!element) throw new Error('Review panel is incomplete');
    return element as T;
  }
  function node<K extends keyof HTMLElementTagNameMap>(tag: K, value: string): HTMLElementTagNameMap[K] {
    const item = doc.createElement(tag);
    item.textContent = value;
    return item;
  }
  const input = (id: string) => el<HTMLInputElement>(id);
  const select = (id: string) => el<HTMLSelectElement>(id);
  const panel = el('panel');
  let shown = '';
  function render<I extends RecordRef, D extends RecordRef>(controller: ReviewQueue<I, D>, line: (item: I) => string, empty: string) {
    const { phase, authority, items, detail, listedAt, cursor, message } = controller.state;
    const busy = phase === 'loading';
    panel.hidden = phase === 'closed';
    panel.setAttribute('aria-busy', String(busy));
    el('company').textContent = authority?.organization.name ?? '';
    el('status').textContent = busy ? 'Aguardando confirmação do servidor…' : message;
    el('retry').hidden = !controller.retryable;
    el('next').hidden = !cursor;
    el('stamp').textContent = listedAt ? 'Consulta em ' + dateTime(listedAt) + '. Horários no fuso do navegador (' + Intl.DateTimeFormat().resolvedOptions().timeZone + ').' : '';
    const list = el('list');
    list.replaceChildren();
    if (listedAt && items.length === 0) list.append(node('li', empty));
    for (const item of items) {
      const li = node('li', ''), label = line(item);
      if (item.id === detail?.id) li.setAttribute('aria-current', 'true');
      const open = node('button', 'Ver detalhes');
      open.type = 'button'; open.className = 'button-quiet';
      open.setAttribute('aria-label', 'Ver detalhes de ' + label);
      open.addEventListener('click', () => { void controller.open(item.id); });
      li.append(node('p', label), open); list.append(li);
    }
    el('detail').hidden = !detail;
    el('fields').replaceChildren(); el('history').replaceChildren();
    const key = detail ? detail.id + ':' + detail.revision + ':' + detail.review : '';
    const changed = shown !== key;
    if (changed || !authority) {
      for (const form of panel.querySelectorAll('form')) form.reset();
      for (const details of panel.querySelectorAll('details')) details.open = false;
      el('heading').textContent = '';
      shown = key;
    }
    for (const element of panel.querySelectorAll<HTMLInputElement | HTMLButtonElement | HTMLSelectElement>('input, select, button')) {
      element.disabled = element !== el('retry') && controller.locked;
    }
    if (phase === 'denied') el('title').focus();
    else if (phase === 'failed' && controller.retryable) el('retry').focus();
    return changed;
  }
  // The receipt beside the values it proves (B-BR-EMP-842). It is drawn, never given a
  // URL, and leaves the page with the record, the company or the permission.
  const viewer = node('section', ''), viewerTitle = node('h4', ''), viewerNote = node('p', ''), frame = node('div', ''), picture = doc.createElement('canvas'),
    enlarge = node('button', 'Ampliar'), hide = node('button', 'Fechar comprovante');
  viewer.id = prefix + '-receipt'; viewer.className = 'receipt-view'; viewer.hidden = true; viewer.setAttribute('aria-labelledby', viewerTitle.id = prefix + '-receipt-title');
  viewerTitle.tabIndex = -1; viewerNote.className = 'field-help'; viewerNote.setAttribute('role', 'status');
  frame.className = 'receipt-frame'; frame.tabIndex = 0; frame.setAttribute('role', 'group'); picture.setAttribute('role', 'img');
  for (const control of [enlarge, hide]) { control.type = 'button'; control.className = 'button-quiet'; }
  const viewerActions = node('div', ''); viewerActions.className = 'state-actions'; viewerActions.append(enlarge, hide);
  frame.append(picture); viewer.append(viewerTitle, viewerNote, frame, viewerActions);
  // Trips have no receipts.
  doc.getElementById(prefix + '-content-help')?.after(viewer);
  const same = node('section', ''), sameTitle = node('h4', 'Mesmo comprovante em outro lançamento'), sameHelp = node('p', 'Confira se a compra não foi registrada duas vezes. O aviso não impede a decisão.'), sameList = node('ul', '');
  same.id = prefix + '-receipt-matches'; same.hidden = true; same.setAttribute('aria-labelledby', sameTitle.id = same.id + '-title'); sameHelp.className = 'field-help'; sameList.className = 'record-list'; sameList.setAttribute('aria-labelledby', sameTitle.id); same.append(sameTitle, sameHelp, sameList); viewer.after(same);
  let viewed: { id: string; record: string } | null = null;
  function clearReceipt(): void {
    viewed = null; viewer.hidden = true; picture.width = picture.height = 0; viewerNote.textContent = '';
    viewer.classList.remove('is-full'); enlarge.textContent = 'Ampliar'; enlarge.setAttribute('aria-pressed', 'false');
  }
  clearReceipt();
  hide.addEventListener('click', () => { clearReceipt(); el('heading').focus(); });
  enlarge.addEventListener('click', () => {
    const full = viewer.classList.toggle('is-full');
    enlarge.textContent = full ? 'Ajustar à largura' : 'Ampliar'; enlarge.setAttribute('aria-pressed', String(full));
  });
  function matched<I extends RecordRef, D extends WithReceipts>(controller: ReceiptQueue<I, D>, open?: OpenCost): void {
    const matches = controller.state.detail?.matches ?? [], permissions = controller.state.authority?.permissions;
    same.hidden = matches.length === 0;
    sameList.replaceChildren(...matches.map(m => {
      const li = node('li', [COST[m.kind], m.day.split('-').reverse().join('/') || 'Data contábil pendente', money(m.paid), m.kind === 'FUELING' ? REVIEW[m.review].replace(/^(Aprovad|Devolvid)a/, '$1o') : REVIEW[m.review],
        m.same ? 'Mesmo arquivo ligado aos dois' : 'Arquivo idêntico enviado de novo'].join(' · '));
      if (open && permissions?.includes(m.kind === 'FUELING' ? 'fuel.fueling.review' : 'exp.expense.review')) {
        const button = node('button', m.kind === 'FUELING' ? 'Abrir abastecimento' : 'Abrir despesa'), action = node('p', '');
        button.type = 'button'; button.className = 'button-quiet'; button.disabled = controller.locked;
        button.addEventListener('click', () => { open(m.kind, m.id); });
        action.append(button); li.append(action);
      }
      return li;
    }));
  }
  function attachments<I extends RecordRef, D extends WithReceipts>(controller: ReceiptQueue<I, D>, browser: Window, open?: OpenCost) {
    matched(controller, open);
    el('attachments').replaceChildren(); el('content-help').textContent = '';
    const receipts = controller.state.detail?.attachments, record = recordOf(controller.state.detail);
    if (viewed && (viewed.record !== record || !controller.canDownload(viewed.id))) clearReceipt();
    if (!receipts) return;
    async function view(id: string, number: number): Promise<void> {
      clearReceipt();
      const file = await controller.content(id), current = controller.state.detail;
      if (!file || !controller.canDownload(id) || recordOf(current) !== record) return;
      const mine = viewed = { id, record };
      let image: ImageBitmap | null = null;
      try { image = await createImageBitmap(new Blob([file.bytes], { type: file.mediaType })); } catch { /* the note below says it */ }
      if (viewed !== mine) { image?.close(); return; }
      viewerTitle.textContent = 'Comprovante ' + number;
      const scale = image ? Math.min(1, LARGEST_SIDE / Math.max(image.width, image.height)) : 0;
      picture.width = Math.round((image?.width ?? 0) * scale); picture.height = Math.round((image?.height ?? 0) * scale);
      if (image) picture.getContext('2d')?.drawImage(image, 0, 0, picture.width, picture.height);
      image?.close();
      frame.hidden = enlarge.hidden = !image;
      frame.setAttribute('aria-label', 'Imagem do comprovante ' + number); picture.setAttribute('aria-label', 'Foto do comprovante ' + number);
      viewerNote.textContent = image ? 'Confira a foto com os valores informados.' : 'Não foi possível mostrar esta imagem. Baixe o comprovante para abri-lo.';
      viewer.hidden = false; viewerTitle.focus();
    }
    async function download(id: string, number: number): Promise<void> {
      const file = await controller.content(id);
      if (!file || !controller.canDownload(id)) return;
      const url = URL.createObjectURL(new Blob([file.bytes], { type: file.mediaType }));
      const link = doc.createElement('a');
      link.href = url; link.download = 'comprovante-' + number + '.jpg'; link.hidden = true;
      doc.body.append(link); link.click(); link.remove();
      browser.setTimeout(() => URL.revokeObjectURL(url), 10_000);
    }
    for (const [i, attachment] of receipts.entries()) {
      const li = node('li', 'Comprovante ' + (i + 1) + ' · ' + STORAGE[attachment.storage]);
      if (controller.canDownload(attachment.id)) {
        const button = node('button', 'Baixar comprovante ' + (i + 1));
        button.type = 'button'; button.className = 'button-quiet'; button.disabled = controller.locked;
        button.addEventListener('click', () => { void download(attachment.id, i + 1); });
        const see = node('button', 'Ver comprovante ' + (i + 1));
        see.type = 'button'; see.className = 'button-quiet'; see.disabled = controller.locked;
        see.addEventListener('click', () => { void view(attachment.id, i + 1); });
        const action = node('p', ''); action.className = 'state-actions'; action.append(see, button); li.append(action);
      }
      if (controller.canConfer(attachment.id)) {
        const id = attachment.id, balance = controller.balance(id);
        const actions = node('div', ''); actions.className = 'state-actions';
        const refresh = node('button', balance === undefined ? 'Consultar conciliação' : 'Atualizar saldo');
        refresh.className = 'button-quiet'; refresh.type = 'button'; refresh.disabled = controller.locked;
        refresh.setAttribute('aria-label', refresh.textContent + ' do comprovante ' + (i + 1));
        refresh.addEventListener('click', () => { void controller.readBalance(id); });
        actions.append(refresh); li.append(actions);
        if (balance) li.append(node('p', 'Total ' + money(balance.total) + ' · Distribuído ' + money(balance.allocated) + ' · Saldo ' + money(balance.remaining)));
        const allocate = !!balance && balance.remaining !== '0' && controller.state.authority?.permissions?.includes('doc.document.allocate') === true;
        if (balance === null || allocate) {
          const box = node('div', ''); box.className = 'inline-form state-actions';
          const label = node('label', allocate ? 'Valor para este lançamento (R$)' : 'Total do comprovante (R$)');
          const amount = node('input', ''); amount.inputMode = 'decimal'; amount.maxLength = 14;
          amount.disabled = controller.locked; amount.autocomplete = 'off'; amount.placeholder = '0,00';
          label.append(amount);
          const accept = node('button', 'Conferir valor'); accept.type = 'button'; accept.className = 'button-primary'; accept.disabled = controller.locked;
          const help = node('p', allocate ? 'A distribuição não cria outra despesa.' : 'Confira o total da compra. Depois de salvo, ele não pode ser alterado aqui.');
          help.className = 'field-help'; help.setAttribute('role', 'status');
          let checked: string | null = null;
          amount.addEventListener('input', () => { checked = null; accept.textContent = 'Conferir valor'; amount.removeAttribute('aria-invalid'); });
          accept.addEventListener('click', () => {
            if (controller.balance(id) !== balance || controller.locked) return;
            const cents = receiptCents(amount.value);
            if (cents === null || (balance && (cents === '0' || BigInt(cents) > BigInt(balance.remaining)))) {
              amount.setAttribute('aria-invalid', 'true'); help.textContent = balance ? 'Informe um valor positivo dentro do saldo.' : 'Informe o total com até duas casas decimais.'; amount.focus(); return;
            }
            if (checked !== cents) {
              checked = cents; accept.textContent = (allocate ? 'Distribuir ' : 'Registrar ') + money(cents);
              help.textContent = 'Confira o valor e confirme para salvar.'; return;
            }
            void controller.recordTotal(id, amount.value, allocate);
          });
          box.append(label, accept); li.append(box, help);
        }
      }
      el('attachments').append(li);
    }
    if (receipts.length === 0) el('attachments').append(node('li', 'Nenhum comprovante vinculado.'));
    else el('content-help').textContent = controller.state.authority?.permissions?.includes('doc.document.view_content') ?
      'Cada acesso a um comprovante armazenado fica registrado.' : 'Para ver ou baixar, é necessária a permissão de conteúdo de documentos.';
  }
  function bind<I extends RecordRef, D extends RecordRef>(controller: ReviewQueue<I, D>, load = () => { void controller.list(false, false); }): void {
    el('load').addEventListener('click', load);
    el('next').addEventListener('click', () => { void controller.list(true); });
    el('retry').addEventListener('click', () => { void controller.retry(); });
    el('reload').addEventListener('click', () => { if (controller.state.detail) void controller.open(controller.state.detail.id); });
  }
  function fields(rows: [string, string][]): void {
    for (const [label, value] of rows) el('fields').append(node('dt', label), node('dd', value));
  }
  // Who still has to approve, above the decision, and the approvals already
  // given, in the history before the decision that closed the review.
  const help = node('p', '');
  help.id = prefix + '-approvals-help'; help.className = 'field-help'; help.hidden = true;
  el('decision').querySelector('legend')!.after(help);
  function approvals(at: Approvals, entries: { at: string }[], labels: Record<string, string> = {}): void {
    const { required = 0, given = [], open = true } = at ?? {};
    help.hidden = !required;
    help.textContent = approvalsHelp(at);
    el<HTMLOptionElement>('approve').disabled = !open;
    if (required) fields([['Aprovações', given.length + ' de ' + required]]);
    const list = el('history'), lines = [...list.children];
    for (const [i, step] of given.entries()) {
      const li = node('li', [dateTime(step.at), (i + 1) + 'ª aprovação', step.approved && 'Aprovou ' + money(step.approved) + ' para a empresa', step.reason].filter(Boolean).join(' · '));
      for (const [code, text] of step.notes) li.append(node('p', labels[code] + ' — ' + text));
      list.insertBefore(li, lines[entries.findIndex(e => Date.parse(e.at) > Date.parse(step.at))] ?? null);
    }
  }
  return { el, node, input, select, render, bind, fields, attachments, approvals };
}
