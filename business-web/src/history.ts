import { ApiError, type CompanyTransport } from './api.js';
import { cents } from './expensereviews.js';
import { thousandths } from './fleet.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known, validReason } from './reviewqueue.js';
import { amount, decode, type Field, type Mapping, match, MAX_BYTES, MAX_CELL, parseSheet, plain, PRODUCTS, type Sheet } from './sheet.js';

// EMP-IMPORT-004 (B-BR-EMP-830..839). The sheet is read here. Only the chosen
// columns of the lines that make sense travel, with the SHA-256 of the sheet.
const ID = 'import.batch.run', ROOT = 'fueling-imports/', LIMIT = 20, LINES = 25, MAX_BODY = 512 * 1024;
export const COLUMNS: Field[] = [
  { key: 'vehicle', title: 'Placa ou número de frota', names: ['placa', 'frota', 'numero de frota', 'prefixo', 'veiculo', 'placa ou frota'], required: true },
  { key: 'day', title: 'Data', names: ['data do abastecimento', 'dia', 'data e hora'], required: true },
  { key: 'time', title: 'Hora', names: ['horario', 'hora do abastecimento'] },
  { key: 'product', title: 'Combustível', names: ['produto', 'tipo de combustivel'], required: true },
  { key: 'quantity', title: 'Litros', names: ['quantidade', 'volume', 'qtd', 'litragem', 'quantidade em litros'], required: true },
  { key: 'paid', title: 'Total pago', names: ['valor total', 'total', 'valor pago', 'valor', 'total pago (r$)', 'valor (r$)'], required: true },
  { key: 'full', title: 'Completou o tanque', names: ['tanque cheio', 'completou', 'encheu o tanque', 'completou o tanque (sim ou nao)'] },
  { key: 'reading', title: 'Hodômetro ou horímetro', names: ['hodometro', 'horimetro', 'km', 'quilometragem', 'leitura', 'medidor'] },
  { key: 'supplier', title: 'Posto ou fornecedor', names: ['posto', 'fornecedor', 'nome do posto', 'estabelecimento'] },
  { key: 'note', title: 'Observação', names: ['observacoes', 'obs', 'nota'] },
];
export const columnsOf = (pilot: boolean): Field[] => pilot
  ? COLUMNS.map(f => f.key === 'vehicle' ? { ...f, title: 'Número de frota', names: f.names.filter(v => !v.includes('placa')) } : f) : COLUMNS;

// Fixed copy for each code of the server (B-BR-EMP-832..835).
export const PROBLEM = {
  VEHICLE_UNKNOWN: 'não há veículo desta empresa com esta placa ou este número de frota',
  VEHICLE_AMBIGUOUS: 'mais de um veículo usou esta placa ou este número neste dia',
  VEHICLE_DRAFT: 'o veículo ainda é um rascunho. Ative o cadastro antes',
  VEHICLE_IMPLEMENT: 'um implemento não recebe abastecimento',
  VEHICLE_NOT_IN_COMPANY: 'neste dia o veículo não estava na empresa',
  IN_THE_FUTURE: 'a data ainda não chegou',
  TOO_OLD: 'a data é anterior ao ano 2000',
  PERIOD_LOCKED: 'o mês está fechado no financeiro',
  PRODUCT_UNKNOWN: 'este combustível não é vendido em litros ou não é conhecido',
  PRODUCT_NOT_ACCEPTED: 'nenhum tanque deste veículo aceita este combustível',
  QUANTITY_INVALID: 'a quantidade de litros não é possível',
  OVER_CAPACITY: 'são mais litros do que os tanques do veículo comportam',
  PAID_INVALID: 'o total pago não é possível',
  READING_INVALID: 'a leitura do medidor não foi entendida',
  PERSONAL_NUMBER: 'o fornecedor ou a observação tem um número com o formato de CPF. Retire o número',
  REPEATED_LINE: 'repete outra linha da planilha',
  ALREADY_IMPORTED: 'este abastecimento já foi importado',
  ALREADY_RECORDED: 'um motorista já registrou este abastecimento',
  ALREADY_DISPENSED: 'este abastecimento já está nas saídas do tanque próprio',
  READING_IN_DOUBT: 'a leitura contradiz outras leituras deste veículo. O abastecimento entra, mas esta leitura não é usada',
};
type Code = keyof typeof PROBLEM;
const FULL: Record<string, string> = { '': 'UNKNOWN', sim: 'FULL', s: 'FULL', x: 'FULL', cheio: 'FULL', completo: 'FULL', nao: 'PARTIAL', n: 'PARTIAL', parcial: 'PARTIAL' };
// The shape the server refuses (B-BR-017, B-BR-EMP-831). Here it does not even leave.
const CPF = /(?:^|[^0-9A-Za-z])(?:\d{9}-?\d{2}|\d{3}\.\d{3}\.\d{3}-\d{2})(?![0-9A-Za-z])/;
const LIQUIDS: Record<string, string> = { ...PRODUCTS, 'arla 32': 'ARLA_32', arla32: 'ARLA_32', arla: 'ARLA_32' };

export interface Entry { line: number; title: string; facts: string[]; problems: string[]; doubt: boolean; body: Record<string, unknown> | null }

// A date of the sheet with four digits in the year, and the hour when the same
// cell has it. Anything else is a problem, never a guess.
function moment(date: string, hour: string): { day: string; time: string } | null {
  const [first = '', second = '', more] = date.split(/[\sT]+/), br = /^(\d{1,2})[/.-](\d{1,2})[/.-](\d{4})$/.exec(first), clock = hour || second;
  const value = br ? `${br[3]}-${br[2].padStart(2, '0')}-${br[1].padStart(2, '0')}` : first;
  const time = /^(\d{1,2}):(\d{2})(?::\d{2})?$/.exec(clock);
  if (more !== undefined || !day(value) || clock && (!time || Number(time[1]) > 23 || Number(time[2]) > 59)) return null;
  return { day: value, time: time ? time[1].padStart(2, '0') + ':' + time[2] : '' };
}
export const shown = (date: string): string => date.split('-').reverse().join('/');

export function interpret(sheet: Sheet, mapping: Mapping, pilot: boolean): Entry[] {
  return sheet.rows.map(({ line, cells }) => {
    const at = (key: string) => mapping[key] >= 0 ? cells[mapping[key]] ?? '' : '', problems: string[] = [];
    for (const f of columnsOf(pilot)) {
      const value = at(f.key), most = f.key === 'note' ? 280 : f.key === 'supplier' ? 120 : f.key === 'vehicle' ? 64 : MAX_CELL;
      if (f.required && !value) problems.push('falta ' + f.title.toLowerCase());
      if (/[\p{Cc}\p{Cs}]/u.test(value)) problems.push(f.title.toLowerCase() + ' tem texto que não pode ser usado');
      else if ((f.key === 'supplier' || f.key === 'note') && CPF.test(value)) problems.push(f.title.toLowerCase() + ' tem um número com o formato de CPF. Retire o número');
      else if ([...value].length > most) problems.push(f.title.toLowerCase() + ' tem texto longo demais');
    }
    const read = <T>(key: string, convert: (value: string) => T | null, wrong: string): T | null => {
      if (!at(key)) return null;
      let value: T | null = null;
      try { value = convert(at(key)); } catch { /* The problem below says it. */ }
      if (value === null) problems.push(wrong + ' “' + at(key).slice(0, 40) + '”');
      return value;
    };
    const when = read('day', v => moment(v, at('time')), at('time') ? 'use a data como 31/12/2025 e a hora como 07:30, e não' : 'use a data como 31/12/2025, e não');
    const product = read('product', v => LIQUIDS[plain(v)] ?? null, 'combustível não reconhecido:');
    const quantity = read('quantity', v => thousandths(amount(v.replace(/\s*(?:l|litros?)$/i, ''))), 'litros não reconhecidos:');
    const paid = read('paid', v => cents(amount(v.replace(/^R\$\s*/i, ''))), 'total pago não reconhecido:');
    const fill = at('full') ? read('full', v => FULL[plain(v)] ?? null, 'em completou o tanque, use sim ou não, e não') : 'UNKNOWN';
    const reading = at('reading') ? read('reading', v => {
      const text = amount(v.replace(/\s*(?:km|h)$/i, '')).replace(',', '.');
      return /^\d{1,10}(?:\.\d{1,3}|:[0-5]\d)?$/.test(text) ? text : null;
    }, 'leitura do medidor não reconhecida:') : '';
    const facts = [when ? shown(when.day) + (when.time && ' às ' + when.time) : at('day'), at('product'), at('quantity') && at('quantity').replace(/\s*(?:l|litros?)$/i, '') + ' L',
      at('paid') && 'R$ ' + at('paid').replace(/^R\$\s*/i, ''), at('reading') && 'medidor ' + at('reading'), at('supplier')].filter(Boolean);
    return { line, title: at('vehicle'), facts, problems, doubt: false, body: problems.length || !when ? null : { line, vehicle: at('vehicle'), day: when.day, ...(when.time && { time: when.time }), product,
      quantity_milli: quantity, paid_centavos: paid, fill, ...(reading && { reading }), ...(at('supplier') && { supplier_name: at('supplier') }), ...(at('note') && { note: at('note') }) } };
  });
}
export const model = (pilot: boolean): string => {
  const example: Record<string, string> = { vehicle: pilot ? 'F-01' : 'ABC1D23', day: '31/12/2025', time: '07:30', product: 'Diesel S10', quantity: '150,5', paid: '903,00', full: 'Sim', reading: '125300', supplier: 'Posto Exemplo', note: '' };
  return '\uFEFF' + columnsOf(pilot).map(f => f.title).join(';') + '\r\n' + columnsOf(pilot).map(f => example[f.key]).join(';') + '\r\n';
};

const digits = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(v);
const count = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v) && v >= 0;
const text = (v: unknown, most: number): v is string => typeof v === 'string' && [...v].length <= most;

function parseBatch(raw: unknown) {
  const v = record(raw), undone = v.undone === undefined ? null : record(v.undone);
  check(isUuid(v.import_id) && (v.source === 'FILE' || v.source === 'PASTED') && instant(v.imported_at) && text(v.imported_by, 200) && count(v.lines) && v.lines > 0 && count(v.vehicles) &&
    count(v.doubts) && v.doubts <= v.lines && day(v.first_day) && day(v.last_day) && v.first_day <= v.last_day && digits(v.quantity_milli) && digits(v.paid_centavos) &&
    (!undone || validReason(undone.reason) && instant(undone.undone_at) && text(undone.undone_by, 200)));
  return { id: v.import_id, file: v.source === 'FILE', at: v.imported_at, by: v.imported_by, lines: v.lines, vehicles: v.vehicles, doubts: v.doubts, first: v.first_day, last: v.last_day,
    quantity: v.quantity_milli, paid: v.paid_centavos, undone: undone ? { reason: undone.reason as string, at: undone.undone_at as string, by: undone.undone_by as string } : null };
}
function parseLine(raw: unknown) {
  const v = record(raw);
  check(count(v.line) && v.line > 0 && text(v.vehicle, 200) && text(v.identifier, 64) && day(v.day) && (v.time === undefined || text(v.time, 5)) && typeof v.product === 'string' &&
    count(v.quantity_milli) && count(v.paid_centavos) && (v.fill === 'FULL' || v.fill === 'PARTIAL' || v.fill === 'UNKNOWN') && typeof v.reading_in_doubt === 'boolean' &&
    (v.meter_kind === undefined && v.reading === undefined || (v.meter_kind === 'ODOMETER' || v.meter_kind === 'HOUR_METER') && count(v.reading)) &&
    (v.supplier_name === undefined || text(v.supplier_name, 120)) && (v.note === undefined || text(v.note, 280)));
  return { line: v.line, vehicle: [v.vehicle, v.identifier].filter(Boolean).join(' · '), day: v.day, time: v.time ?? '', product: v.product, quantity: v.quantity_milli, paid: v.paid_centavos,
    fill: v.fill as 'FULL' | 'PARTIAL' | 'UNKNOWN', hours: v.meter_kind === 'HOUR_METER', reading: v.reading as number | undefined, doubt: v.reading_in_doubt, supplier: v.supplier_name ?? '', note: v.note ?? '' };
}
export type Batch = ReturnType<typeof parseBatch>;
interface Preview { accepted: number; doubts: number; quantity: string; paid: string; token: string }
interface State {
  sheet: Sheet | null; source: string; digest: string; mapping: Mapping; rows: Entry[]; preview: Preview | null; stored: Batch | null;
  batches: Batch[]; cursor: string; listed: boolean; opened: Batch | null; lines: ReturnType<typeof parseLine>[]; next: string;
}
const nothing = () => ({ sheet: null, source: '', digest: '', mapping: {}, rows: [], preview: null, stored: null });
const initial = (): State => ({ ...nothing(), batches: [], cursor: '', listed: false, opened: null, lines: [], next: '' });
const plural = (n: number, one: string, many: string) => n === 1 ? '1 ' + one : n + ' ' + many;

export class FuelHistory extends CompanyPanel<State> {
  #operation = '';
  constructor(api: CompanyTransport, render: (state: FuelHistory['state']) => void, lost: (message: string) => void, private readonly identity: () => string = () => crypto.randomUUID()) {
    super(api, render, lost, [ID], initial);
  }
  get pilot(): boolean { return this.state.authority?.organization.dataMode === 'PILOT'; }
  // A right over a part of the company imports nothing (B-BR-EMP-831).
  get allowed(): boolean { return this.whole(ID); }
  get mapped(): boolean { return COLUMNS.every(f => !f.required || this.state.mapping[f.key] >= 0); }
  get sendable(): number { return this.state.rows.filter(v => v.body).length; }

  async open(content: Uint8Array | string): Promise<void> {
    if (this.locked || !this.active || !this.allowed) return;
    if (content.length > MAX_BYTES) { this.message('A planilha passa de 1 MB. Divida em partes menores.'); return; }
    let sheet: Sheet;
    try { sheet = parseSheet(typeof content === 'string' ? content : decode(content)); }
    catch (e) { this.message(e instanceof Error && e.message ? e.message : 'Não foi possível ler a planilha.'); return; }
    const { state } = this, pasted = typeof content === 'string', raw = pasted ? new TextEncoder().encode(content) : new Uint8Array(content);
    const digest = [...new Uint8Array(await crypto.subtle.digest('SHA-256', raw))].map(b => b.toString(16).padStart(2, '0')).join('');
    if (this.state !== state || this.locked) return;
    Object.assign(state, nothing(), { sheet, source: pasted ? 'PASTED' : 'FILE', digest, mapping: match(columnsOf(this.pilot), sheet.header), opened: null, lines: [], next: '' });
    this.#local();
    if (this.mapped && this.sendable) await this.preview();
  }
  choose(field: string, column: number): void {
    const { state } = this;
    if (this.locked || !state.sheet || state.stored || !COLUMNS.some(f => f.key === field) || !Number.isInteger(column) || column >= state.sheet.header.length) return;
    state.mapping = { ...state.mapping, [field]: column };
    this.#local();
  }
  #local(): void {
    const { state } = this;
    state.preview = null;
    state.rows = state.sheet && this.mapped ? interpret(state.sheet, state.mapping, this.pilot) : [];
    this.message(!this.mapped ? 'Escolha as colunas obrigatórias para conferir as linhas.' : this.sendable ? 'Confira as linhas no servidor antes de importar.' : 'Nenhuma linha pode ser importada. Veja os problemas abaixo.');
  }
  reset(): void { if (!this.state.busy && !this.retryable) { Object.assign(this.state, nothing()); this.message(''); } }

  #body(operation: string): Record<string, unknown> {
    const { state } = this;
    return { schema_version: 1, operation_id: operation, source: state.source, content_sha256: state.digest, lines: state.rows.filter(v => v.body).map(v => v.body) };
  }
  async preview(): Promise<void> {
    const { state } = this;
    if (this.locked || !this.active || !this.allowed || !state.sheet || state.stored || !this.mapped || !this.sendable) return;
    const body = this.#body(this.identity());
    if (new TextEncoder().encode(JSON.stringify(body)).length > MAX_BODY - 2048) { this.message('A planilha tem texto demais. Divida em partes menores.'); return; }
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + ROOT + 'preview', body, signal), v = record(raw.preview);
      const sent = new Map(state.rows.filter(r => r.body).map(r => [r.line, r]));
      check(isDataMode(raw.data_mode) && typeof raw.preview_token === 'string' && raw.preview_token && count(v.accepted) && count(v.refused) && count(v.doubts) && digits(v.quantity_milli) && digits(v.paid_centavos) && Array.isArray(v.problems));
      const found = new Map<number, { code: Code; other: number }[]>();
      for (const value of v.problems) {
        const p = record(value);
        check(count(p.line) && sent.has(p.line) && known(PROBLEM, p.code) && (p.other_line === undefined || count(p.other_line)));
        found.set(p.line, [...found.get(p.line) ?? [], { code: p.code, other: p.other_line as number ?? 0 }]);
      }
      const rows = state.rows.map(r => {
        const codes = r.body && found.get(r.line) || [], doubt = codes.some(c => c.code === 'READING_IN_DOUBT');
        return { ...r, doubt, problems: !r.body ? r.problems : codes.filter(c => c.code !== 'READING_IN_DOUBT').map(c => c.other ? 'repete a linha ' + c.other + ' da planilha' : PROBLEM[c.code]) };
      });
      const accepted = rows.filter(r => !r.problems.length), refused = rows.length - accepted.length;
      // Nothing is confirmed on an answer that does not add up.
      check(accepted.length === v.accepted && v.accepted + v.refused === sent.size && accepted.filter(r => r.doubt).length === v.doubts);
      return { rows, preview: { accepted: v.accepted, doubts: v.doubts, quantity: v.quantity_milli, paid: v.paid_centavos, token: raw.preview_token },
        message: (v.accepted ? plural(v.accepted, 'abastecimento pode', 'abastecimentos podem') + ' ser importado' + (v.accepted === 1 ? '' : 's') : 'Nenhuma linha pode ser importada') +
          (refused ? '. ' + plural(refused, 'linha não entra', 'linhas não entram') : '') + '. Nada foi gravado ainda.' };
    });
  }
  async confirm(): Promise<void> {
    const { state } = this, { preview } = state;
    if (this.locked || !this.active || !this.allowed || !preview?.accepted || state.stored) return;
    const operation = this.identity(), body = { ...this.#body(operation), preview_token: preview.token };
    this.#operation = operation;
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + ROOT + 'confirm', body, signal), stored = parseBatch(raw.import);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && stored.id === operation && !stored.undone && stored.lines === preview.accepted && stored.quantity === preview.quantity && stored.paid === preview.paid);
      received();
      return { stored, preview: null, batches: [stored, ...state.batches.filter(b => b.id !== stored.id)], message: plural(stored.lines, 'abastecimento importado', 'abastecimentos importados') + '.' };
    }, true);
  }
  async list(append = false): Promise<void> {
    const { batches, cursor } = this.state;
    if (this.locked || !this.allowed || append && !cursor) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + ROOT + 'list', { limit: LIMIT, ...(append && { cursor }) }, signal);
      check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= LIMIT && typeof raw.next_cursor === 'string');
      const all = [...(append ? batches : []), ...raw.items.map(parseBatch)];
      check(new Set(all.map(b => b.id)).size === all.length);
      return { batches: all, cursor: raw.next_cursor, listed: true, opened: null, lines: [], next: '', message: all.length ? 'Lotes consultados.' : 'Nenhum lote foi importado.' };
    });
  }
  async read(id: string, append = false): Promise<void> {
    const { opened, lines, next } = this.state;
    if (this.locked || !this.allowed || !this.state.batches.some(b => b.id === id) || append && (!next || opened?.id !== id)) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + ROOT + id + '/read', { limit: LINES, ...(append && { cursor: next }) }, signal), batch = parseBatch(raw.import);
      check(isDataMode(raw.data_mode) && batch.id === id && Array.isArray(raw.lines) && raw.lines.length <= LINES && typeof raw.next_cursor === 'string');
      const all = [...(append ? lines : []), ...raw.lines.map(parseLine)];
      check(all.every((v, i) => !i || v.line > all[i - 1].line) && (raw.next_cursor ? all.length < batch.lines : all.length === batch.lines));
      return { ...this.#replace(batch), opened: batch, lines: all, next: raw.next_cursor, message: 'Lote consultado.' };
    });
  }
  async undo(reason: string): Promise<void> {
    const { opened } = this.state;
    if (this.locked || !this.active || !this.allowed || !opened || opened.undone) return;
    if (!validReason(reason)) { this.message('Escreva o motivo em uma linha, com até 280 letras.'); return; }
    const operation = this.identity();
    this.#operation = '';
    await this.run(async (base, signal, received) => {
      const raw = await this.api.privatePost(base + ROOT + opened.id + '/reverse', { schema_version: 1, operation_id: operation, reason }, signal), batch = parseBatch(raw.import);
      check(isDataMode(raw.data_mode) && typeof raw.replayed === 'boolean' && batch.id === opened.id && batch.undone?.reason === reason);
      received();
      const { stored } = this.state;
      return { ...this.#replace(batch), opened: batch, ...(stored?.id === batch.id ? nothing() : {}), message: 'Lote desfeito. As linhas podem ser importadas de novo.' };
    }, true);
  }
  #replace(batch: Batch) { return { batches: this.state.batches.map(b => b.id === batch.id ? batch : b) }; }

  protected override refused(error: ApiError): string {
    if (error.code === 'PERIOD_LOCKED') return 'Este lote tem abastecimento de um mês fechado. Reabra o mês em Fechamento financeiro antes de desfazer.';
    if (error.kind === 'conflict') return this.#operation ? 'Algo mudou desde a conferência, ou ela venceu. Nada foi gravado. Confira as linhas de novo.' : 'Este lote já foi desfeito. Consulte os lotes de novo.';
    return super.refused(error);
  }
  // The sheet stays on screen after a refusal, without its proof.
  protected override kept(): Partial<State> {
    const { sheet, source, digest, mapping, rows, stored, batches, cursor, listed } = this.state;
    return { sheet, source, digest, mapping, rows: rows.map(r => ({ ...r, doubt: false, problems: r.body ? [] : r.problems })), stored, batches, cursor, listed };
  }
  // Line, situation and reason only: the member's own file keeps the data.
  get report(): string {
    const cell = (v: string) => '"' + v.replaceAll('"', '""') + '"';
    return '\uFEFFLinha;Situação;Motivo\r\n' + this.state.rows.filter(v => v.problems.length || v.doubt)
      .map(v => [String(v.line), v.problems.length ? 'Não importada' : 'Leitura não usada', v.problems.join('; ') || PROBLEM.READING_IN_DOUBT].map(cell).join(';') + '\r\n').join('');
  }
}
