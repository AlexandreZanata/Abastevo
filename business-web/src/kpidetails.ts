import { type KpiValueItem } from './intelligence.js';
import { ApiError } from './api.js';
import { FINDING_TYPES, SEVERITY } from './findings.js';
import { REASON } from './consumption.js';
import { count, counted, dateTime, exactMoney, kpiValue, product } from './format.js';
import { isUuid, record } from './model.js';

// The parts of an indicator. Each one is optional: an older server sends none,
// and a part of another shape is refused with the whole answer.
export interface ProductLine { product: string; status: string; reason: string; display: string; unit: string; approved: number; pending: number; excluded: number; excludedBy: [string, number][]; sampleSmall: boolean }
export interface GroupLine { kind: string; severity: string; returned: boolean; count: number; oldest: number; total?: string; missing?: number }
export interface LeftOut { id: string; name: string; identifier: string; reason: string }
export interface Change { indicatorId: string; product: string; status: string; reason: string; percent: string; current: string; previous: string; unit: string; sampleSmall: boolean }
export interface KpiParts { products: ProductLine[]; groups: GroupLine[]; oldest?: number; leftOut: LeftOut[]; leftOutCount: number; changes: Change[] }
export interface Basis { start: string; end: string; zone: string; computedAt: string; previousStart: string; previousEnd: string }
export interface Period { start: string; end: string; compare: boolean }

export const INSUFFICIENCY: Record<string, string> = {
  NO_CLOSED_INTERVAL: 'ainda não há intervalo fechado entre abastecimentos', METHOD_UNSUPPORTED: 'método de cálculo não disponível para este recorte',
  METER_GAP: 'faltam leituras na troca de medidor',
  NO_DISTANCE_BASIS: 'faltam leituras de hodômetro válidas', NO_HOUR_BASIS: 'faltam leituras de horímetro válidas', ZERO_DENOMINATOR: 'a base do cálculo é zero',
  NO_AVAILABILITY_HISTORY: 'sem histórico de disponibilidade', MIXED_DRIVERS: 'intervalos com motoristas diferentes', ZERO_BASELINE: 'o período de comparação é zero',
  METHOD_MISMATCH: 'métodos de cálculo diferentes entre períodos', NO_REFERENCE: 'sem preço de referência', PLACE_UNKNOWN: 'local do abastecimento não identificado',
  REFERENCE_STALE: 'preço de referência desatualizado', LOW_COVERAGE: 'amostra de referência insuficiente', CONDITION_MISMATCH: 'condições de compra diferentes da referência',
  CONDITION_UNKNOWN: 'condição de compra não informada',
};
const GROUPS: Record<string, string> = {
  TRIP: 'Viagens', FUELING: 'Abastecimentos', EXPENSE: 'Despesas', WORK_ORDER: 'Ordens de serviço',
  UNALLOCATED: 'Sem lançamento ligado', PARTIALLY_ALLOCATED: 'Ligados em parte a lançamentos', OVER_ALLOCATED: 'Ligados acima do valor do documento',
  ORPHAN_REFERENCE: 'O registro citado no envio não foi encontrado', ACCESS_ENDED_BEFORE_RECEIPT: 'O acesso terminou antes do recebimento', PERMISSION_CHANGED: 'O acesso de quem enviou mudou',
  ASSET_UNAVAILABLE: 'O veículo não estava disponível', ASSET_BUSY: 'O veículo já estava em uso', TRIP_ALREADY_CLOSED: 'A viagem já estava encerrada', PERIOD_LOCKED: 'O período financeiro estava fechado',
  STALE_REVISION: 'O registro mudou antes do envio', ORG_SUSPENDED_GRACE: 'A empresa estava suspensa', PLAN_CHANGED: 'O plano da empresa mudou',
};
const DAY = /^\d{4}-\d{2}-\d{2}$/;
const invalid = (): never => { throw new ApiError('unavailable'); };
const text = (v: unknown): string => v === undefined ? '' : typeof v === 'string' ? v : invalid();
const number = (v: unknown): number => v === undefined ? 0 : typeof v === 'number' && Number.isSafeInteger(v) && v >= 0 ? v : invalid();
const flag = (v: unknown): boolean => v === undefined ? false : typeof v === 'boolean' ? v : invalid();
const list = <T>(v: unknown, one: (row: Record<string, unknown>) => T): T[] => v === undefined ? [] : Array.isArray(v) ? v.map(item => one(record(item))) : invalid();
const figure = (status: unknown, value: string, reason: string): string => {
  if (status !== 'COMPUTED' && status !== 'INSUFFICIENT_DATA') return invalid();
  if (status === 'COMPUTED' ? !/^-?\d{1,19}(?:\.\d+)?$/.test(value) : !reason) return invalid();
  return status;
};

export function parseParts(r: Record<string, unknown>): KpiParts {
  return {
    products: list(r.products, p => {
      const reason = text(p.insufficiency_reason), display = text(p.display_value);
      return { product: text(p.product), status: figure(p.status, display, reason), reason, display, unit: text(p.unit), approved: number(p.approved_count), pending: number(p.pending_count),
        excluded: number(p.excluded_count), excludedBy: Object.entries(p.excluded_by === undefined ? {} : record(p.excluded_by)).map(([code, n]) => [code, number(n)]), sampleSmall: flag(p.sample_small) };
    }),
    groups: list(r.groups, g => {
      const row = { kind: text(g.kind), severity: text(g.severity), returned: flag(g.returned), count: number(g.count), oldest: number(g.oldest_seconds) };
      if (g.total_centavos === undefined && g.missing_totals === undefined) return row;
      const total = text(g.total_centavos), missing = number(g.missing_totals);
      if (!/^(0|[1-9][0-9]{0,31})$/.test(total) || missing > row.count || (missing === row.count && total !== '0')) return invalid();
      return { ...row, total, missing };
    }),
    oldest: r.oldest_seconds === undefined ? undefined : number(r.oldest_seconds),
    leftOut: list(r.left_out, a => ({ id: isUuid(a.asset_id) ? a.asset_id : invalid(), name: text(a.name), identifier: text(a.identifier), reason: text(a.reason) })),
    leftOutCount: number(r.left_out_count),
    changes: list(r.changes, c => {
      const reason = text(c.insufficiency_reason), percent = text(c.percent);
      return { indicatorId: text(c.indicator_id), product: text(c.product), status: figure(c.status, percent, reason), reason, percent, current: text(c.current_value), previous: text(c.previous_value), unit: text(c.unit), sampleSmall: flag(c.sample_small) };
    }),
  };
}
export function parseBasis(raw: unknown): Basis | undefined {
  if (raw === undefined) return undefined;
  const b = record(raw), day = (v: unknown): string => { const d = text(v); return d === '' || DAY.test(d) ? d : invalid(); };
  const computedAt = text(b.computed_at), zone = text(b.time_zone);
  if (!zone || !Number.isFinite(new Date(computedAt).getTime())) return invalid();
  return { start: day(b.period_start), end: day(b.period_end), zone, computedAt, previousStart: day(b.previous_start), previousEnd: day(b.previous_end) };
}

const day = (d: string): string => d.split('-').reverse().join('/');
const period = (start: string, end: string): string => start && end ? `de ${day(start)} a ${day(end)}` : start ? `desde ${day(start)}` : end ? `até ${day(end)}` : 'todo o período';
// What the figures cover, and when they were computed (BR-KPI-007).
export const basisLine = (b: Basis): string => [
  `Registros ${period(b.start, b.end).replace(/^todo/, 'de todo')}`, `dias no horário de ${b.zone.split('/').pop()?.replaceAll('_', ' ') ?? ''}`, `calculado em ${dateTime(b.computedAt)}`,
].join(' · ');
export const waitingSince = (seconds: number): string => seconds < 86400 ? 'há menos de 1 dia' : `há ${counted(Math.floor(seconds / 86400), 'dia', 'dias')}`;

const small = (yes: boolean): string => yes ? ' (amostra pequena)' : '';
const excludedLine = (p: ProductLine): string => {
  const reasons = p.excludedBy.map(([code, n]) => Object.hasOwn(REASON, code) ? `${REASON[code as keyof typeof REASON]} (${count(n)})` : '').filter(Boolean);
  return p.excluded > 0 ? counted(p.excluded, 'excluído', 'excluídos') + (reasons.length ? `: ${reasons.join('; ')}` : '') : '';
};
// The products that need a line of their own: two or more, or the only product of
// the volume when the value of the figure is not its volume, as with gas,
// electricity or the additive alone (BR-KPI-006).
function productLines(k: KpiValueItem): ProductLine[] {
  const lines = k.parts?.products ?? [], [only] = lines;
  const said = k.indicatorId !== 'IND-002' || k.status === 'COMPUTED' && k.displayValue === only?.display;
  return lines.length === 1 && said ? [] : lines;
}
export function detailLines(k: KpiValueItem, names: ReadonlyMap<string, string>): string[] {
  const parts = k.parts;
  if (!parts) return [];
  const intervals = k.indicatorId !== 'IND-002';
  const products = productLines(k).map(p => [
    `${product(p.product)}: ${p.status === 'COMPUTED' ? kpiValue(p.display, p.unit) + small(p.sampleSmall) : `sem dados suficientes — ${INSUFFICIENCY[p.reason] ?? 'dados insuficientes no período'}`}`,
    p.approved > 0 ? counted(p.approved, ...(intervals ? ['intervalo fechado', 'intervalos fechados'] : ['aprovado', 'aprovados']) as [string, string]) : '',
    p.pending > 0 ? counted(p.pending, 'pendente', 'pendentes') : '', excludedLine(p),
  ].filter(Boolean).join(' · '));
  const groups = parts.groups.map(g => {
    const name = k.indicatorId === 'IND-019' ? [FINDING_TYPES[g.kind] ?? 'Achado para conferência', SEVERITY[g.severity]?.toLowerCase() ?? ''].filter(Boolean).join(', ') : GROUPS[g.kind] ?? 'Outro motivo';
    const details = [`${name}${g.returned ? ', aguardando correção' : ''}: ${count(g.count)}`];
    if (k.indicatorId === 'IND-014' && g.total !== undefined && g.missing !== undefined) {
      if (g.missing < g.count) details.push(`${exactMoney(BigInt(g.total))} em valores informados`);
      if (g.missing > 0) details.push(`${count(g.missing)} sem valor informado`);
    }
    return [...details, `mais antigo ${waitingSince(g.oldest)}`].join(' · ');
  });
  const changes = parts.changes.map(c => {
    const name = [names.get(c.indicatorId) ?? 'Indicador', c.product && product(c.product)].filter(Boolean).join(', ');
    if (c.status !== 'COMPUTED') return `${name}: sem comparação — ${INSUFFICIENCY[c.reason] ?? 'dados insuficientes no período'}`;
    const sign = Number(c.percent) > 0 ? '+' : '';
    return `${name}: ${sign}${kpiValue(c.percent, '%')}${small(c.sampleSmall)} · ${kpiValue(c.previous, c.unit)} antes, ${kpiValue(c.current, c.unit)} agora`;
  });
  return [...products, ...groups, ...changes];
}
// The vehicles that the operating cost per km or per hour does not cover.
export function leftOutLines(k: KpiValueItem): { title: string; lines: string[] } | null {
  const parts = k.parts;
  if (!parts || parts.leftOutCount === 0) return null;
  const lines = parts.leftOut.map(a => `${[a.name, a.identifier].filter(Boolean).join(' · ')} — ${INSUFFICIENCY[a.reason] ?? 'sem leituras no período'}`);
  const more = parts.leftOutCount - lines.length;
  return { title: `${counted(parts.leftOutCount, 'veículo ou máquina fora desta conta', 'veículos ou máquinas fora desta conta')}`, lines: more > 0 ? [...lines, `e mais ${count(more)}`] : lines };
}
// A figure that is divided has no single number: its line is only a title, and
// null says that the figure is whole.
export function divided(k: KpiValueItem): string | null {
  if (productLines(k).length > 0) return k.indicatorId === 'IND-002' ? '' : ' por produto';
  return k.parts && k.parts.changes.length > 0 ? ' contra o período anterior' : null;
}
