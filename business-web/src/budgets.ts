import { type CompanyTransport } from './api.js';
import { EmployeeAccessApi } from './employees.js';
import { CATEGORIES, cents } from './expensereviews.js';
import { FleetApi } from './fleet.js';
import { MissionBoardApi } from './missions.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day, known } from './reviewqueue.js';

const ROOT = 'budgets/lines/', MANAGE = 'budg.budget.manage';
export const CATEGORY = { '': 'Todas as categorias', FUEL: 'Combustível', ...CATEGORIES };
export const DIMENSION = { ORGANIZATION: 'Toda a empresa', UNIT: 'Unidade', COST_CENTRE: 'Centro de custo', ASSET: 'Veículo ou equipamento', EMPLOYEE: 'Funcionário' };
type Dimension = keyof typeof DIMENSION;
const hints = { ORGANIZATION: MANAGE, UNIT: 'org.settings.read', COST_CENTRE: 'org.settings.read', ASSET: 'fleet.asset.read', EMPLOYEE: 'idn.employee.read' };
export interface Choice { id: string; name: string }
interface Input { start: string; end: string; target?: string; category: string; limit: string }
const integer = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(v);
const period = (start: unknown, end: unknown) => day(start) && day(end) && !start.startsWith('0000') && end > start;

function readLine(raw: unknown) {
  const v = record(raw), category = v.category ?? '';
  check(isUuid(v.line_id) && known(DIMENSION, v.dimension) && known(CATEGORY, category) &&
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
    available: v.available_centavos, over: v.over_committed };
}
interface State {
  created: string; lines: ReturnType<typeof readLine>[]; cursor: string; dimension: Dimension; choices: Choice[]; more: string;
}
const initial = (): State => ({ created: '', lines: [], cursor: '', dimension: 'ORGANIZATION', choices: [], more: '' });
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
      return { ...page, message: page.lines.length ? 'Saldos consultados.' : 'Ainda não há limites cadastrados.' };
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
}
