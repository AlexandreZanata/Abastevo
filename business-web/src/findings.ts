import { consumptionRate, count, dateTime, distance, duration, money, product, quantity } from './format.js';

export const FINDING_TYPES: Record<string, string> = {
  'FT-001': 'Possível abastecimento duplicado', 'FT-002': 'Leitura de medidor incoerente', 'FT-003': 'Volume acima da capacidade do tanque',
  'FT-004': 'Consumo fora do padrão', 'FT-005': 'Documento divergente', 'FT-006': 'Preço acima da referência',
};
export const SEVERITY: Record<string, string> = { LOW: 'Prioridade baixa', MEDIUM: 'Prioridade média', HIGH: 'Prioridade alta' };
// Fixed pt-BR copy of the evidence each detector stores (BR-FIND-002). A value
// that is missing or of another shape is left out, never echoed.
const FLAGS: Record<string, string> = { READING_BELOW_PREVIOUS: 'menor que a anterior', IMPLAUSIBLE_RATE: 'uso acima do plausível no intervalo' };
type Evidence = Record<string, unknown>;
const number = (v: unknown): number | null => typeof v === 'number' && Number.isSafeInteger(v) ? v : null;
const written = (v: unknown): string => typeof v === 'string' ? v : '';

const consumption = (usage: number | null, milli: number | null, hours: boolean): string => usage && milli ? consumptionRate(usage, milli, hours) : '';
export function evidenceLine(type: string, e: Evidence): string {
  const parts: string[] = [];
  if (type === 'FT-001') {
    const minutes = number(e.minutes_between);
    if (number(e.quantity_milli) !== null && number(e.paid_centavos) !== null)
      parts.push(`dois registros de ${product(written(e.product))} com ${quantity(e.quantity_milli, 'L')} e ${money(e.paid_centavos)}`);
    if (minutes !== null) parts.push(`${count(minutes)} min entre eles`);
  } else if (type === 'FT-002') {
    const show = e.meter_kind === 'HOUR_METER' ? duration : distance;
    if (number(e.value) !== null) parts.push(`leitura de ${show(e.value)}`);
    if (number(e.previous_value) !== null) parts.push(`anterior de ${show(e.previous_value)}`);
    if (Array.isArray(e.flags)) for (const flag of e.flags) if (Object.hasOwn(FLAGS, String(flag))) parts.push(FLAGS[String(flag)] ?? '');
  } else if (type === 'FT-003') {
    if (number(e.quantity_milli) !== null) parts.push(`${quantity(e.quantity_milli, 'L')} de ${product(written(e.product))}`);
    if (e.product_accepted === false) parts.push('os tanques cadastrados não aceitam este produto');
    else if (number(e.capacity_milli) !== null) parts.push(`tanques cadastrados comportam ${quantity(e.capacity_milli, 'L')}`);
  } else if (type === 'FT-004') {
    const hours = e.usage_unit === 'SECOND';
    const seen = consumption(number(e.usage), number(e.quantity_milli), hours);
    const usual = consumption(number(e.baseline_usage), number(e.baseline_quantity_milli), hours);
    if (seen) parts.push(`${seen} neste intervalo`);
    if (usual) parts.push(`${usual} nos ${count(e.baseline_spans)} intervalos anteriores`);
  }
  const at = dateTime(written(e.occurred_at), '');
  if (at) parts.push(at);
  return parts.join(' · ');
}
export const undecided = (state: string): boolean => state === 'OPEN' || state === 'IN_REVIEW';
export const DECISIONS = { EXPLAIN: 'Justificar: há uma explicação', CONFIRM: 'Confirmar a divergência', FALSE_POSITIVE: 'Descartar: não há divergência' } as const;
export type FindingDecision = keyof typeof DECISIONS;
export const isDecision = (value: string): value is FindingDecision => Object.hasOwn(DECISIONS, value);
