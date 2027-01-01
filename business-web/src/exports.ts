import { ApiError, type CompanyTransport, type ExportTransport } from './api.js';
import { isDataMode, type Authority, isUuid, record, validOrganization } from './model.js';
import { check, day, instant, known, positive } from './reviewqueue.js';
import { PRODUCTS } from './format.js';
import { monthPattern, monthSpan } from './fiscalvalues.js';
import { KINDS, STATES } from './fleet.js';

const zip = 'application/zip', pdf = 'application/pdf';
export const FORMATS = {
  'fleet.asset_list.csv': ['Cadastro da frota', 'fleet.asset.read', zip, 'frota.zip'],
  'fleet.meter_reading_list.csv': ['Leituras de medidores', 'fleet.asset.read', zip, 'leituras.zip'],
  'idn.employee_list.csv': ['Cadastro de colaboradores', 'idn.employee.read', zip, 'colaboradores.zip'],
  'fin.accounting_competence.csv': ['Contabilidade por competência', 'exp.expense.read', 'text/csv', 'competencia.csv'],
  'fin.accounting_cash.csv': ['Contabilidade por caixa', 'exp.expense.read', 'text/csv', 'caixa.csv'],
  'rpt.period_summary.pdf': ['Resumo do período', 'kpi.dashboard.read', pdf, 'resumo.pdf'],
  'rpt.trip_logbook.pdf': ['Diário de viagens', 'trip.trip.read', pdf, 'viagens.pdf'],
  'rpt.fueling_statement.pdf': ['Extrato de abastecimentos', 'fuel.fueling.read', pdf, 'abastecimentos.pdf'],
  'data.market_comparison.json': ['Comparação de mercado', 'data.usage.read', 'application/json', 'mercado.json'],
  'fiscal.entries.csv': ['Lançamentos do Fiscal', 'fiscal.ledger.read', zip, 'lancamentos-empresa-inteira.zip'],
  'fiscal.income_statement.csv': ['Resultado do Fiscal por mês', 'fiscal.ledger.read', zip, 'resultado-empresa-inteira.zip'],
  'fiscal.open_balance.csv': ['Saldos em aberto do Fiscal', 'fiscal.ledger.read', zip, 'saldos-em-aberto-empresa-inteira.zip'],
  'fiscal.cash.csv': ['Caixa do Fiscal', 'fiscal.ledger.read', zip, 'caixa-fiscal-empresa-inteira.zip'],
  'fiscal.archive_month.zip': ['Notas guardadas do mês (teste)', 'fiscal.document.read', zip, 'notas-guardadas.zip'],
  'org.full_export.zip': ['Pacote da empresa', 'audit.event.read', zip, 'empresa.zip'],
} as const;
export type Format = keyof typeof FORMATS;
// B-BR-EMP-867: the complete export takes the administration of the company too.
// B-BR-FIS-256: a file that shows cash takes the finance right too.
const SECOND: Partial<Record<Format, string>> = { 'org.full_export.zip': 'org.settings.manage', 'fiscal.archive_month.zip': 'fiscal.document.export',
  'fiscal.open_balance.csv': 'fin.payment.record', 'fiscal.cash.csv': 'fin.payment.record' };
export const JOBS = { QUEUED: 'Na fila', RUNNING: 'Em preparação', READY: 'Disponível', FAILED: 'Falhou', EXPIRED: 'Expirou' };
export const FAILURES = {
  EXPORT_TOO_LARGE: 'O arquivo excedeu o limite. Reduza o período ou use filtros.',
  EXPORT_RIGHTS_LOST: 'O acesso necessário foi removido durante o preparo.',
  EXPORT_FORMAT_UNAVAILABLE: 'Esse formato está indisponível.',
  EXPORT_ATTEMPTS_EXHAUSTED: 'O servidor esgotou as tentativas de geração.',
};
// These formats take no parameter, so their limit cannot be avoided with one.
const UNFILTERED: Format[] = ['fiscal.open_balance.csv', 'org.full_export.zip'];
function failure(kind: Format, code: unknown): string {
  if (code === 'EXPORT_TOO_LARGE' && UNFILTERED.includes(kind)) return 'O arquivo excedeu o limite. Este formato não aceita período nem filtros.';
  return known(FAILURES, code) ? FAILURES[code] : '';
}
export const EMPLOYEES = { ACTIVE: 'Ativo', INACTIVE: 'Inativo', TERMINATED: 'Desligado' };
export const READINGS = { VALID: 'Válida', SUSPECT: 'Suspeita', VOIDED: 'Anulada' };
export const METERS = { ODOMETER: 'Hodômetro', HOUR_METER: 'Horímetro' };
export const CATEGORIES = { AUDIT: 'Operação', SENSITIVE_ACCESS: 'Acesso sensível' };
// Who acted when the entry has no name to show (B-BR-EMP-868/869).
export const AUTHORS = { PERSON: 'Nome indisponível', AUTOMATIC: 'Sistema, sem ação de uma pessoa', PLATFORM: 'Equipe do Abastevo' };
export const FUELS = { ...Object.fromEntries(['ETHANOL','GASOLINE_REGULAR','GASOLINE_ADDITIVED','GASOLINE_PREMIUM_GRADE','DIESEL_S500','DIESEL_S10','CNG'].map(k => [k, PRODUCTS[k]])), LPG_P13: 'GLP de 13 kg' };
type Fields = Record<string, string>;
type Json = Record<string, unknown>;
function valid(value: unknown): asserts value { if (!value) throw new ApiError('invalid'); }
function exact(fields: Fields, keys: string[]): void {
  valid(Object.keys(fields).every(k => keys.includes(k) && typeof fields[k] === 'string' && fields[k] !== ''));
}
function interval(from?: string, before?: string): void {
  valid((!from || instant(from)) && (!before || instant(before)) && (!from || !before || Date.parse(from) < Date.parse(before)));
}
function dataset(dataset: string, value: string) {
  valid(typeof dataset === 'string' && dataset.length <= 64 && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/.test(dataset) && /^[1-9][0-9]*$/.test(value) && positive(Number(value)));
  return { dataset, revision: Number(value) };
}
export function parameters(kind: Format, fields: Fields): Json {
  valid(known(FORMATS, kind));
  const { state, period_start: start, period_end: end } = fields;
  switch (kind) {
    case 'rpt.trip_logbook.pdf':
    case 'rpt.fueling_statement.pdf':
      if (fields.index_id) {
        exact(fields, ['index_id','volume']);
        valid(isUuid(fields.index_id) && /^[1-9][0-9]{0,2}$/.test(fields.volume) && Number(fields.volume) <= 200);
        return {index_id:fields.index_id, volume:Number(fields.volume)};
      }
      exact(fields, ['period_start','period_end','asset_id']);
      valid(!Object.keys(fields).length || day(start) && day(end) && start <= end && !start.startsWith('0000') &&
        (!fields.asset_id || isUuid(fields.asset_id)));
      break;
    case 'fleet.asset_list.csv':
      exact(fields, ['state','kind']);
      valid((!state || known(STATES, state)) && (!fields.kind || known(KINDS, fields.kind)));
      break;
    case 'fleet.meter_reading_list.csv':
      exact(fields, ['state','asset_id','meter_kind','occurred_from','occurred_to']);
      valid((!state || known(READINGS, state)) && (!fields.asset_id || isUuid(fields.asset_id)) && (!fields.meter_kind || known(METERS, fields.meter_kind)));
      interval(fields.occurred_from, fields.occurred_to);
      break;
    case 'idn.employee_list.csv':
      exact(fields, ['state']);
      valid(!state || known(EMPLOYEES, state));
      break;
    case 'fin.accounting_competence.csv':
    case 'fin.accounting_cash.csv':
    case 'rpt.period_summary.pdf': {
      const summary = kind === 'rpt.period_summary.pdf';
      exact(fields, summary ? ['period_start','period_end','include_pending'] : ['period_start','period_end']);
      valid((!start && !end && summary || day(start) && day(end) && start <= end && !start.startsWith('0000')) &&
        (!fields.include_pending || fields.include_pending === 'yes'));
      const period = start ? { period_start: start, period_end: end } : {};
      if (summary) return fields.include_pending ? { ...period, include_pending: true } : period;
      return { ...period, basis: kind === 'fin.accounting_cash.csv' ? 'CASH' : 'COMPETENCE', layout_version: 1 };
    }
    case 'fiscal.entries.csv':
    case 'fiscal.income_statement.csv':
    case 'fiscal.cash.csv':
      exact(fields, ['from','to']);
      valid(fields.from && fields.to && monthSpan(fields.from, fields.to));
      break;
    case 'fiscal.archive_month.zip':
      exact(fields, ['month','day']);
      valid(monthPattern.test(fields.month) && (!fields.day || day(fields.day) && fields.day.startsWith(fields.month + '-')));
      break;
    case 'data.market_comparison.json': {
      exact(fields, ['baseline','baseline_revision','reference','reference_revision','fuel']);
      const baseline = dataset(fields.baseline, fields.baseline_revision);
      const reference = dataset(fields.reference, fields.reference_revision);
      valid(known(FUELS, fields.fuel) && (baseline.dataset !== reference.dataset || baseline.revision !== reference.revision));
      return { baseline, reference, fuel: fields.fuel };
    }
    default: exact(fields, []);
  }
  return { ...fields };
}

function code(value: unknown): value is string {
  return typeof value === 'string' && /^[a-zA-Z][a-zA-Z0-9_.-]{0,127}$/.test(value);
}
function auditFilters(fields: Fields): Json {
  exact(fields, ['category','actor_id','action','target_type','target_id','recorded_from','recorded_before','limit']);
  valid((!fields.category || known(CATEGORIES, fields.category)) && (!fields.actor_id || isUuid(fields.actor_id)) &&
    (!fields.target_id || isUuid(fields.target_id)) && (!fields.target_type || code(fields.target_type)) &&
    (!fields.action || code(fields.action)) && ['25','50','100'].includes(fields.limit));
  interval(fields.recorded_from, fields.recorded_before);
  return { ...fields, limit: Number(fields.limit) };
}
function event(raw: unknown, fields: Fields) {
  const e = record(raw);
  check(isUuid(e.id) && isUuid(e.actor_id) && isUuid(e.target_id) && code(e.action) && code(e.target_type) &&
    known(CATEGORIES, e.category) && instant(e.occurred_at) && (!e.reason || code(e.reason)));
  for (const key of ['actor_id','action','target_type','target_id','category']) check(!fields[key] || fields[key] === e[key]);
  const time = Date.parse(e.occurred_at);
  check((!fields.recorded_from || time >= Date.parse(fields.recorded_from)) && (!fields.recorded_before || time < Date.parse(fields.recorded_before)));
  // An earlier API tells no kind and a later one may tell another: both leave
  // only the identifier.
  const kind = known(AUTHORS, e.actor_kind) ? e.actor_kind : '';
  const name = kind === 'PERSON' ? e.actor_name : undefined;
  check(name === undefined || typeof name === 'string' && [...name].length <= 200 && /[^ ]/.test(name));
  // The register takes a name of invisible characters only: it reads as none.
  const who = kind && (name && /[\p{L}\p{N}\p{P}\p{S}]/u.test(name) ? name : AUTHORS[kind]);
  return { id: e.id, kind, who, actor: e.actor_id, target: e.target_id, action: e.action, type: e.target_type, category: e.category, at: e.occurred_at, reason: code(e.reason) ? e.reason : '' };
}

const hash = (v: unknown): v is string => typeof v === 'string' && /^[a-f0-9]{64}$/.test(v);
async function sha256(bytes: Uint8Array<ArrayBuffer>): Promise<string> {
  const sum = await crypto.subtle.digest('SHA-256', bytes);
  return Array.from(new Uint8Array(sum), b => b.toString(16).padStart(2, '0')).join('');
}
// The registered formats use only ASCII codes, dates, integer revisions and
// booleans. Mirror orgexport.ParametersDigest to reject a different tenant's
// job even if its view is otherwise well formed.
function canonical(params: Json): string {
  const text = JSON.stringify(params, (_, v) => v && typeof v === 'object' ?
    Object.fromEntries(Object.keys(v).sort().map(k => [k, v[k]])) : v);
  check(text.length <= 4096 && !/[<>&\u0080-\uffff]/.test(text));
  return text;
}
// BR-RPT-007: a file that is one bare table states its basis beside it. The
// manifest must describe this very file. An earlier server sends none.
function manifest(v: Json, org: string, params: string) {
  if (v.manifest === undefined) return null;
  const m = record(v.manifest), about = record(Array.isArray(m.files) ? m.files[0] : null);
  check(v.media_type === 'text/csv' && m.schema === 'orgexport.accounting.v1' && m.kind === v.kind && m.export_id === v.export_id && m.organization_id === org &&
    about.sha256 === v.sha256 && about.bytes === v.byte_count && m.row_count === v.row_count && canonical(record(m.filters)) === params &&
    instant(m.generated_at) && instant(m.as_of) && Date.parse(m.as_of) === Date.parse(String(v.as_of)) &&
    [m.review_basis_label, m.organization_time_zone].every(t => typeof t === 'string' && t.length > 0 && t.length <= 200));
  return { basis: String(m.review_basis_label), zone: String(m.organization_time_zone), generated: m.generated_at, text: JSON.stringify(m, null, 2) + '\n' };
}
async function job(raw: unknown, org: string) {
  const v = record(raw);
  check(isUuid(v.export_id) && known(FORMATS, v.kind) && known(JOBS, v.state) && isDataMode(v.data_mode) &&
    instant(v.requested_at) && v.as_of === v.requested_at && positive(v.max_attempts) && (v.attempts === 0 || positive(v.attempts)) &&
    v.attempts <= v.max_attempts && hash(v.parameters_digest) && record(v.parameters) === v.parameters &&
    !['url','href','capability','download_url','org_id','organization_id','content_base64'].some(k => Object.hasOwn(v, k)));
  const params = canonical(record(v.parameters));
  const binding = JSON.stringify(['orgexport.parameters.v1', org, v.kind, params]);
  check(await sha256(new TextEncoder().encode(binding)) === v.parameters_digest);
  const hasFile = v.state === 'READY' || v.state === 'EXPIRED';
  check(v.state === 'FAILED' ? known(FAILURES, v.failure_code) && instant(v.failed_at) : v.failure_code === null && v.failed_at === null);
  check(v.state === 'EXPIRED' ? instant(v.expired_at) : v.expired_at === null);
  check((!hasFile && v.state !== 'RUNNING') || v.attempts > 0);
  let file = null;
  if (hasFile) {
    check(instant(v.ready_at) && instant(v.expires_at) && Date.parse(v.ready_at) >= Date.parse(v.requested_at) && Date.parse(v.expires_at) > Date.parse(v.ready_at) &&
      hash(v.sha256) && v.media_type === FORMATS[v.kind][2] && positive(v.byte_count) && v.byte_count <= 16 * 1024 * 1024 &&
      (v.row_count === 0 || positive(v.row_count)) && v.row_count <= 500000);
    file = { media: FORMATS[v.kind][2], sha: v.sha256, size: v.byte_count, rows: v.row_count, ready: v.ready_at, expires: v.expires_at };
  } else {
    check(v.manifest === undefined && ['sha256','row_count','byte_count','media_type','ready_at','expires_at'].every(key => v[key] === null));
  }
  const serial = v.report_serial;
  check(serial === undefined || hasFile && v.media_type === pdf && typeof serial === 'string' && /^[0-9a-f]{32}$/.test(serial));
  return { id: v.export_id, serial: serial ?? '', kind: v.kind, state: v.state, requested: v.requested_at, attempts: v.attempts, max: v.max_attempts,
    failure: failure(v.kind, v.failure_code), params, file, manifest: manifest(v, org, params) };
}
type Job = Awaited<ReturnType<typeof job>>;
async function verifyFile(job: Job, raw: Json): Promise<Blob> {
  const { file } = job, value = raw.content_base64;
  check(file && raw.export_id === job.id && raw.sha256 === file.sha && raw.media_type === file.media &&
    raw.row_count === file.rows && raw.byte_count === file.size && typeof value === 'string' && value.length === 4 * Math.ceil(file.size / 3));
  const binary = atob(value);
  check(binary.length === file.size && btoa(binary) === value);
  const bytes = new Uint8Array(file.size);
  for (let i = 0; i < file.size; i++) bytes[i] = binary.charCodeAt(i);
  check(await sha256(bytes) === file.sha);
  return new Blob([bytes], { type: file.media });
}

interface State {
  authority: Authority | null; busy: 'exports' | 'audit' | ''; message: string; auditMessage: string;
  jobs: Job[]; cursor: string; filter: string; job: Job | null; events: ReturnType<typeof event>[];
}
function initial(): State {
  return { authority: null, busy: '', message: '', auditMessage: '', jobs: [], cursor: '', filter: '', job: null, events: [] };
}
function message(error: ApiError): string {
  if (error.code === 'EXPORT_QUEUE_FULL') return 'A fila está cheia. Aguarde a conclusão de um pedido e tente novamente.';
  if (error.code === 'EXPORT_EXPIRED') return 'O arquivo expirou. Solicite uma nova exportação.';
  if (error.code === 'EXPORT_NOT_READY') return 'O arquivo ainda não está disponível. Atualize o pedido.';
  if (known(FAILURES, error.code)) return FAILURES[error.code];
  if (error.kind === 'denied') return 'Acesso negado. Confira suas permissões e o alcance do seu acesso nesta empresa.';
  if (error.kind === 'invalid') return 'Confira os filtros, os identificadores e a ordem das datas.';
  if (error.kind === 'limited') return 'Muitas solicitações. Tente novamente em instantes.';
  if (error.kind === 'conflict') return 'O pedido mudou. Consulte novamente as exportações.';
  return 'Não foi possível confirmar os dados. Tente novamente.';
}

type Request = { schema_version: 1; operation_id: string; kind: Format; parameters: Json };
type Operation = (org: string, signal: AbortSignal) => Promise<Partial<State>>;
const root = (org: string) => '/v1/orgs/' + org + '/reports/exports/';
export class Reports {
  state = initial();
  #scope = new AbortController();
  #retry: Request | null = null;
  constructor(private readonly api: CompanyTransport & ExportTransport, private readonly render: (state: State) => void,
    private readonly lost: (message: string) => void, private readonly save: (file: Blob, name: string) => void) {}
  get retryable(): boolean { return !!this.#retry; }
  get exports(): boolean { return !!this.state.authority?.permissions?.includes('rpt.export.run'); }
  get audits(): boolean { return !!this.state.authority?.permissions?.includes('audit.event.read'); }
  allowed(kind: unknown): kind is Format {
    const { authority } = this.state;
    const held = authority?.permissions;
    if (!this.exports || !known(FORMATS, kind) || !held?.includes(FORMATS[kind][1])) return false;
    if (kind.startsWith('fiscal.') && !authority?.features?.includes('fiscal')) return false;
    return !SECOND[kind] || held.includes(SECOND[kind]);
  }
  get downloadable(): boolean {
    const { job } = this.state;
    return !!job?.file && job.state === 'READY' && this.allowed(job.kind) && Date.parse(job.file.expires) > Date.now();
  }
  clear(): void {
    this.#scope.abort(); this.#scope = new AbortController(); this.#retry = null;
    this.state = initial(); this.render(this.state);
  }
  select(authority?: Authority): void {
    this.clear();
    if (authority && isUuid(authority.accountId) && validOrganization(authority.organization)) {
      this.state.authority = authority; this.render(this.state);
    }
  }
  async #run(area: 'audit' | 'exports', work: Operation, request?: Request): Promise<void> {
    const { authority, busy } = this.state;
    if (!authority || busy || !(area === 'audit' ? this.audits : this.exports)) return;
    const signal = this.#scope.signal;
    this.state.busy = area; this.render(this.state);
    try {
      const patch = await work(authority.organization.id, signal);
      if (signal.aborted) return;
      if (request) this.#retry = null;
      Object.assign(this.state, patch);
    } catch (e) {
      if (signal.aborted) return;
      const error = e instanceof ApiError ? e : new ApiError('unavailable');
      if (error.kind === 'fresh' || error.kind === 'unauthenticated') {
        this.clear(); this.lost('Entre novamente para confirmar sua identidade e continuar.'); return;
      }
      if (area === 'audit') {
        this.state.events = []; this.state.auditMessage = message(error);
      } else {
        if (request) this.#retry = error.kind === 'unavailable' ? request : null;
        if (error.kind === 'denied') this.#retry = null;
        this.state.job = null; this.state.jobs = []; this.state.cursor = '';
        this.state.message = message(error);
      }
    } finally {
      if (!signal.aborted) { this.state.busy = ''; this.render(this.state); }
    }
  }
  async list(filter = '', append = false): Promise<void> {
    const { cursor, jobs } = this.state;
    if (append && !cursor || filter && !known(JOBS, filter)) return;
    await this.#run('exports', async (org, signal) => {
      const body = { limit: 10, ...(filter ? { state: filter } : {}), ...(append ? { cursor } : {}) };
      const res = await this.api.privatePost(root(org) + 'list', body, signal);
      check(Array.isArray(res.items) && res.items.length <= 10 && typeof res.next_cursor === 'string' && /^[A-Za-z0-9_-]{0,2048}$/.test(res.next_cursor));
      const rows = await Promise.all(res.items.map(v => job(v, org)));
      const all = append ? [...jobs, ...rows] : rows;
      check(new Set(all.map(v => v.id)).size === all.length && rows.every(v => !filter || v.state === filter));
      return { jobs: all, cursor: res.next_cursor, filter, job: null, message: all.length ? 'Pedidos consultados.' : 'Nenhum pedido encontrado.' };
    });
  }
  async next(): Promise<void> { await this.list(this.state.filter, true); }
  async read(id: string): Promise<void> {
    const knownJob = this.state.job?.id === id ? this.state.job : this.state.jobs.find(j => j.id === id);
    const part = this.state.job;
    if (!knownJob && (!part || !isUuid(id) || JSON.parse(part.params).index_id !== id)) return;
    await this.#run('exports', async (org, signal) => {
      const detail = await job(await this.api.privatePost(root(org) + id + '/read', {}, signal), org);
      check(detail.id === id);
      if (knownJob) check(detail.kind === knownJob.kind && detail.params === knownJob.params && detail.requested === knownJob.requested);
      else check(detail.kind === part?.kind && day(JSON.parse(detail.params).period_start) && day(JSON.parse(detail.params).period_end));
      return { job: detail, jobs: this.state.jobs.map(j => j.id === id ? detail : j), message: 'Pedido atualizado.' };
    });
  }
  async request(kind: string, fields: Fields, operation: string): Promise<void> {
    if (this.state.busy || this.retryable || !this.allowed(kind) || !isUuid(operation)) return;
    try {
      await this.#submit({ schema_version: 1, operation_id: operation, kind, parameters: parameters(kind, fields) });
    } catch {
      this.state.message = message(new ApiError('invalid')); this.render(this.state);
    }
  }
  async retry(): Promise<void> { if (this.#retry && this.allowed(this.#retry.kind)) await this.#submit(this.#retry); }
  async #submit(body: Request): Promise<void> {
    await this.#run('exports', async (org, signal) => {
      const res = await this.api.privatePost(root(org) + 'request', body, signal);
      const detail = await job(res.export, org);
      const inline = detail.state === 'READY' && detail.file?.media === 'text/csv' && detail.manifest !== null;
      check(detail.kind === body.kind && detail.params === canonical(body.parameters) && typeof res.replayed === 'boolean' &&
        (res.replayed || detail.state === 'QUEUED' || inline));
      const confirmation = res.replayed ? 'Pedido anterior confirmado.' : inline ?
        'Arquivo pronto. Confira o resumo e baixe o CSV.' : 'Pedido recebido. Atualize para acompanhar o preparo.';
      return { job: detail, jobs: [], cursor: '', message: confirmation };
    }, body);
  }
  /** The file is on its way: on a slow connection this takes up to two minutes. */
  downloading = false;
  async download(): Promise<void> {
    const selected = this.state.job;
    if (!selected || !this.downloadable) return;
    this.downloading = true;
    await this.#run('exports', async (org, signal) => {
      const data = await this.api.privateExport(org, selected.id, signal);
      check(!signal.aborted);
      const blob = await verifyFile(selected, data);
      check(!signal.aborted && this.api.authenticated && this.state.job === selected && this.downloadable);
      const params = JSON.parse(selected.params);
      const edition = selected.serial && ['rpt.trip_logbook.pdf','rpt.fueling_statement.pdf'].includes(selected.kind) ?
        Number.isSafeInteger(params.volume) ? 'volume-' + params.volume + '-' : params.period_start ? 'indice-' : '' : '';
      this.save(blob, 'abastevo-' + selected.requested.slice(0, 10) + '-' + edition + FORMATS[selected.kind][3]);
      return { message: 'Arquivo verificado e enviado para download.' };
    });
    this.downloading = false;
  }
  /** The manifest came with the job, so saving it asks the server nothing. */
  saveManifest(): void {
    const { job } = this.state;
    if (!job?.manifest || !this.downloadable) return;
    this.save(new Blob([job.manifest.text], { type: 'application/json' }),
      'abastevo-' + job.requested.slice(0, 10) + '-' + FORMATS[job.kind][3].replace(/\.csv$/, '-manifesto.json'));
  }
  async audit(input: Fields): Promise<void> {
    const fields = { ...input };
    await this.#run('audit', async (org, signal) => {
      const res = await this.api.privatePost('/v1/orgs/' + org + '/audit/events/list', auditFilters(fields), signal);
      check(isDataMode(res.data_mode) && Array.isArray(res.events) && res.events.length <= Number(fields.limit));
      const events = res.events.map(raw => event(raw, fields));
      check(new Set(events.map(v => v.id)).size === events.length);
      return { events, auditMessage: events.length ? 'Eventos encontrados nesta consulta — ' + events.length + '.' : 'Nenhum evento encontrado.' };
    });
  }
}
