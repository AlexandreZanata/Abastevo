import { type CompanyTransport } from './api.js';
import { EmployeeAccessApi } from './employees.js';
import { CATEGORIES, cents } from './expensereviews.js';
import { FleetApi } from './fleet.js';
import { MissionBoardApi } from './missions.js';
import { isDataMode, isUuid, record } from './model.js';
import { type Dimension, DIMENSION, integer } from './overruns.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, instant, known, positive, validReason } from './reviewqueue.js';

export { DIMENSION };
const ROOT = 'budgets/lines/', RULE = 'budgets/overrun/', MANAGE = 'budg.budget.manage';
export const CATEGORY = { '': 'Todas as categorias', FUEL: 'Combustível', ...CATEGORIES };
export const KIND = { EXPENSE: 'Despesa', FUELING: 'Abastecimento' };
const hints = { ORGANIZATION: MANAGE, UNIT: 'org.settings.read', COST_CENTRE: 'org.settings.read', ASSET: 'fleet.asset.read', EMPLOYEE: 'idn.employee.read' };
export interface Choice { id: string; name: string }
interface Input { start: string; end: string; target?: string; category: string; limit: string }
const period = (start: unknown, end: unknown) => day(start) && day(end) && !start.startsWith('0000') && end > start;

function readLine(raw: unknown) {
  const v = record(raw), category = v.category ?? '', exceptions = v.exception_count ?? 0;
  check((exceptions === 0 || positive(exceptions)) && isUuid(v.line_id) && known(DIMENSION, v.dimension) && known(CATEGORY, category) &&
    (v.dimension === 'ORGANIZATION' ? v.target_id === undefined : isUuid(v.target_id)) &&
    day(v.period_start) && day(v.period_end) && period(v.period_start, v.period_end) &&
    integer(v.limit_centavos) && BigInt(v.limit_centavos) <= 1000000000000n &&
    integer(v.consumed_centavos) && integer(v.pending_centavos) && integer(v.held_centavos));
  // Pending submissions have no effect on capacity. Verify the server's
  // reconciliation before presenting a balance as available to managers.
  const available = BigInt(v.limit_centavos) - BigInt(v.consumed_centavos) - BigInt(v.held_centavos);
  check(v.available_centavos === String(available) && v.over_committed === (available < 0n));
  return { id: v.line_id, start: v.period_start, end: v.period_end, dimension: v.dimension, target: v.target_id,
    category, limit: v.limit_centavos, consumed: v.consumed_centavos, pending: v.pending_centavos, held: v.held_centavos,
    available: v.available_centavos, over: v.over_committed, exceptions };
}
// B-BR-EMP-790. A maximum of 0 is none, and a rule that allows nothing has none.
function readRule(v: Record<string, unknown>) {
  const { policy_revision: revision, allowed, maximum_centavos: maximum, changed_at: at } = v;
  check((revision === 0 || positive(revision)) && typeof allowed === 'boolean' && integer(maximum) && BigInt(maximum) <= 1000000000000n && (allowed || maximum === '0') &&
    (revision ? instant(at) : at === undefined && !allowed));
  return { revision, allowed, maximum, at: (at ?? '') as string };
}
function readPassed(raw: unknown) {
  const v = record(raw);
  check(isUuid(v.operation_id) && known(KIND, v.record_kind) && isUuid(v.record_id) && positive(v.sequence) && integer(v.over_centavos) && v.over_centavos !== '0' && validReason(v.reason) && instant(v.recorded_at));
  return { operation: v.operation_id, kind: v.record_kind, record: v.record_id, over: v.over_centavos, reason: v.reason, at: v.recorded_at };
}
interface State {
  created: string; lines: ReturnType<typeof readLine>[]; cursor: string; dimension: Dimension; choices: Choice[]; more: string;
  rule: ReturnType<typeof readRule> | null; passed: { line: string; items: ReturnType<typeof readPassed>[]; cursor: string } | null;
}
const initial = (): State => ({ created: '', lines: [], cursor: '', dimension: 'ORGANIZATION', choices: [], more: '', rule: null, passed: null });
// One page of the places that may receive a limit or a part of a cost.
export async function destinations(api: CompanyTransport, org: string, d: Dimension, cursor: string, signal: AbortSignal): Promise<{ items: Choice[]; next: string }> {
  if (d === 'EMPLOYEE') {
    const page = await new EmployeeAccessApi(api).employees(org, 'ACTIVE', cursor, signal);
    check(page.items.every(value => value.state === 'ACTIVE'));
    return { next: page.nextCursor, items: page.items.map(value => ({ id: value.id, name: [value.displayName, value.registrationNumber].filter(Boolean).join(' · ') })) };
  }
  if (d === 'ASSET') {
    const page = await new FleetApi(api).assets(org, 'ACTIVE', cursor, signal);
    return { next: page.nextCursor, items: page.items.map(value => ({ id: value.id, name: [value.name, value.fleet_number, value.plate || value.serial_number].filter(Boolean).join(' · ') })) };
  }
  if (d === 'ORGANIZATION') return { items: [], next: '' };
  const page = d === 'COST_CENTRE' ? await new MissionBoardApi(api).costCentres(org, cursor, signal) : await new FleetApi(api).units(org, cursor, signal);
  return { next: page.nextCursor, items: page.items.map(value => ({ id: value.id, name: [value.name, value.code].filter(Boolean).join(' · ') })) };
}
export class Budgets extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: Budgets['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], initial);
  }
  get dimensions() { return (Object.keys(DIMENSION) as Dimension[]).filter(d => this.has(hints[d])); }
  async #read(base: string, signal: AbortSignal, cursor = '') {
    const raw = await this.api.privatePost(base + ROOT + 'list', { limit: 20, ...(cursor && { cursor }) }, signal);
    check(isDataMode(raw.data_mode) && Array.isArray(raw.lines) && raw.lines.length <= 20 &&
      typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 && (!raw.next_cursor || raw.next_cursor !== cursor && raw.lines.length > 0));
    const lines = [...(cursor ? this.state.lines : []), ...raw.lines.map(readLine)];
    check(new Set(lines.map(item => item.id)).size === lines.length);
    return { lines, cursor: raw.next_cursor };
  }
  async list(append = false) {
    const { cursor } = this.state;
    if (this.locked || append && !cursor) return;
    await this.run(async (base, signal) => {
      const page = await this.#read(base, signal, append ? cursor : '');
      return { ...page, passed: null, message: page.lines.length ? 'Saldos consultados.' : 'Ainda não há limites cadastrados.' };
    });
  }
  async choose(d: Dimension, append = false) {
    const { authority, choices, more, dimension } = this.state;
    if (!authority || this.locked || !this.dimensions.includes(d) || append && (!more || d !== dimension)) return;
    const org = authority.organization.id, cursor = append ? more : '';
    await this.run(async (_, signal) => {
      const { items: page, next } = await destinations(this.api, org, d, cursor, signal);
      const items = append ? [...choices, ...page] : page;
      check(new Set(items.map(item => item.id)).size === items.length && (!next || next !== cursor));
      return { dimension: d, choices: items, more: next,
        message: d === 'ORGANIZATION' ? '' : items.length ? 'Selecione o destino do limite.' : 'Nenhum destino ativo disponível para este alcance.' };
    });
  }
  async create(v: Input, operation: string) {
    const { dimension, choices } = this.state;
    if (this.locked || !this.active || !this.dimensions.includes(dimension) || !isUuid(operation)) return;
    const limit = cents(v.limit);
    if (!period(v.start, v.end) || !known(CATEGORY, v.category) || limit === null ||
        (dimension === 'ORGANIZATION' ? !!v.target : !choices.some(x => x.id === v.target))) {
      this.message('Confira o destino, o período e o limite em reais, com até duas casas decimais.'); return;
    }
    const body = { schema_version: 1, operation_id: operation, period_start: v.start, period_end: v.end, dimension,
      ...(v.target && { target_id: v.target }), ...(v.category && { category: v.category }), limit_centavos: limit };
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + 'create', body, signal);
      check(isDataMode(ack.data_mode) && ack.line_id === operation && typeof ack.replayed === 'boolean');
      received(); check(!signal.aborted);
      const page = await this.#read(base, signal);
      const present = page.lines.some(item => item.id === operation);
      return { ...page, created: operation, message: present ? 'Limite cadastrado. Saldos atualizados.' : 'Limite cadastrado. Consulte as demais páginas para localizar o registro.' };
    }, true);
  }
  // The approvals that passed one line on screen (B-BR-EMP-793).
  async exceptions(line: string, append = false) {
    const { lines, passed } = this.state, prior = append && passed?.line === line ? passed : null;
    if (this.locked || !lines.some(item => item.id === line) || append && !prior?.cursor) return;
    await this.run(async (base, signal) => {
      const raw = await this.api.privatePost(base + ROOT + line + '/exceptions/list', { limit: 20, ...(prior && { cursor: prior.cursor }) }, signal);
      check(isDataMode(raw.data_mode) && Array.isArray(raw.items) && raw.items.length <= 20 && typeof raw.next_cursor === 'string' && raw.next_cursor.length <= 8192 &&
        (!raw.next_cursor || raw.next_cursor !== prior?.cursor && raw.items.length > 0));
      const items = [...prior?.items ?? [], ...raw.items.map(readPassed)];
      check(new Set(items.map(item => item.operation)).size === items.length);
      return { passed: { line, items, cursor: raw.next_cursor }, message: 'Aprovações acima do limite consultadas.' };
    });
  }
  async #rule(base: string, signal: AbortSignal) { return readRule(await this.api.privatePost(base + RULE + 'read', {}, signal)); }
  async loadRule() {
    if (this.locked) return;
    await this.run(async (base, signal) => ({ rule: await this.#rule(base, signal), message: 'Regra consultada.' }));
  }
  async saveRule(allowed: boolean, text: string, operation: string) {
    const { rule } = this.state;
    if (this.locked || !this.active || !rule || !isUuid(operation)) return;
    const maximum = !allowed || text.trim() === '' ? '0' : cents(text);
    if (maximum === null || maximum === '0' && allowed && text.trim() !== '') { this.message('Informe o máximo em reais, maior que zero e sem separador de milhar, ou deixe em branco.'); return; }
    if (allowed === rule.allowed && maximum === rule.maximum) { this.message('Essa regra já está em uso.'); return; }
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + RULE + 'save', { schema_version: 1, operation_id: operation, policy_revision: rule.revision, allowed, maximum_centavos: maximum }, signal);
      check(typeof ack.replayed === 'boolean' && ack.policy_revision === rule.revision + 1);
      received(); check(!signal.aborted);
      const current = await this.#rule(base, signal);
      check(current.revision > rule.revision);
      return { rule: current, message: allowed ? 'Regra salva. Vale já para a próxima aprovação.' : 'Regra salva. Nenhuma aprovação passa dos limites.' };
    }, true);
  }
}
