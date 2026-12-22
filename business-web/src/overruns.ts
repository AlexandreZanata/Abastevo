import { isUuid, record } from './model.js';

export const DIMENSION = { ORGANIZATION: 'Toda a empresa', UNIT: 'Unidade', COST_CENTRE: 'Centro de custo', ASSET: 'Veículo ou equipamento', EMPLOYEE: 'Funcionário' };
export type Dimension = keyof typeof DIMENSION;
const WHO = ['AVAILABLE', 'ABOVE_MAXIMUM', 'OTHER_PERSON'] as const;
// Totals can be larger than what a number holds exactly, so they stay text.
export const integer = (v: unknown): v is string => typeof v === 'string' && /^(?:0|[1-9]\d{0,18})$/.test(v);
const day = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d\d-\d\d$/.test(v) && Number.isFinite(Date.parse(v)) && new Date(v).toISOString().slice(0, 10) === v;

export interface OverLine { id: string; start: string; end: string; dimension: Dimension; target: string; category: string; limit: string; over: string }
export interface Overrun { who: typeof WHO[number]; revision: number; maximum: string; lines: OverLine[] }

function line(raw: unknown): OverLine | null {
  const { line_id: id, period_start: start, period_end: end, dimension, target_id: target, category, limit_centavos: limit, over_centavos: over } = record(raw);
  return isUuid(id) && day(start) && day(end) && start < end && typeof dimension === 'string' && Object.hasOwn(DIMENSION, dimension) &&
    typeof target === 'string' && (dimension === 'ORGANIZATION' ? target === '' : isUuid(target)) && typeof category === 'string' && /^[A-Z_]{0,40}$/.test(category) &&
    integer(limit) && integer(over) && over !== '0' ? { id, start, end, dimension: dimension as Dimension, target, category, limit, over } : null;
}
// What a refused approval says about the budget (B-BR-EMP-795). Anything
// incomplete or contradictory reads as a refusal without details, which offers
// no exception.
export function parseOverrun(details: unknown): Overrun | null {
  if (!Array.isArray(details) || details.length !== 1) return null;
  const { field, code, budget } = record(details[0]), who = WHO.find(v => v === code);
  if (field !== 'budget_exception' || !who) return null;
  if (who === 'OTHER_PERSON') return budget === undefined ? { who, revision: 0, maximum: '0', lines: [] } : null;
  const { policy_revision: revision, maximum_centavos: maximum, lines: raw } = record(budget);
  if (typeof revision !== 'number' || !Number.isSafeInteger(revision) || revision < 1 || !integer(maximum) || !Array.isArray(raw) || !raw.length || raw.length > 100) return null;
  const lines = raw.map(line).filter(v => v !== null);
  const above = maximum !== '0' && lines.some(v => BigInt(v.over) > BigInt(maximum));
  return lines.length === raw.length && new Set(lines.map(v => v.id)).size === lines.length && above === (who === 'ABOVE_MAXIMUM') ? { who, revision, maximum, lines } : null;
}
