import { consumptionRate, count, dateTime, distance, duration, money, pricePerUnit, product, quantity } from './format.js';

export const FINDING_TYPES: Record<string, string> = {
  'FT-001': 'Possível abastecimento duplicado', 'FT-002': 'Leitura de medidor incoerente', 'FT-003': 'Volume acima da capacidade do tanque',
  'FT-004': 'Consumo fora do padrão', 'FT-005': 'Documento divergente', 'FT-006': 'Preço acima da referência',
};
export const SEVERITY: Record<string, string> = { LOW: 'Prioridade baixa', MEDIUM: 'Prioridade média', HIGH: 'Prioridade alta' };
// Fixed pt-BR copy of the evidence each detector stores (BR-FIND-002). A value
// that is missing or of another shape is left out, never echoed.
const FLAGS: Record<string, string> = { READING_BELOW_PREVIOUS: 'menor que a anterior', IMPLAUSIBLE_RATE: 'uso acima do plausível no intervalo' };
const INVALIDATES: Record<string, string> = { CONSUMPTION_INTERVAL: 'um intervalo de consumo ficou sem resultado', TRIP_DISTANCE: 'uma viagem aprovada usa esta leitura' };
type Evidence = Record<string, unknown>;
const number = (v: unknown): number | null => typeof v === 'number' && Number.isSafeInteger(v) ? v : null;
const written = (v: unknown): string => typeof v === 'string' ? v : '';

const consumption = (usage: number | null, milli: number | null, hours: boolean, per100: boolean): string => usage && milli ? consumptionRate(usage, milli, hours, per100) : '';
export function evidenceLine(type: string, e: Evidence, per100 = false): string {
  const parts: string[] = [];
  if (type === 'FT-001') {
    const minutes = number(e.minutes_between);
    const values = (quantityMilli: unknown, paid: unknown): string => `${quantity(quantityMilli, 'L')} e ${money(paid)}`;
    if (Array.isArray(e.document_ids) && e.document_ids.length > 0) parts.push('o mesmo comprovante nos dois registros');
    if (number(e.first_quantity_milli) !== null && number(e.first_paid_centavos) !== null && number(e.quantity_milli) !== null && number(e.paid_centavos) !== null)
      parts.push(`um com ${values(e.first_quantity_milli, e.first_paid_centavos)}, outro com ${values(e.quantity_milli, e.paid_centavos)}`);
    else if (number(e.quantity_milli) !== null && number(e.paid_centavos) !== null)
      parts.push(`dois registros de ${product(written(e.product))} com ${values(e.quantity_milli, e.paid_centavos)}`);
    if (minutes !== null) parts.push(`${count(minutes)} min entre eles` + (number(e.window_minutes) !== null && !e.document_ids ? `, com limite de ${count(e.window_minutes)} min` : ''));
  } else if (type === 'FT-002') {
    const show = e.meter_kind === 'HOUR_METER' ? duration : distance;
    if (number(e.value) !== null) parts.push(`leitura de ${show(e.value)}`);
    if (number(e.previous_value) !== null) parts.push(`anterior de ${show(e.previous_value)}`);
    if (number(e.next_value) !== null) parts.push(`seguinte de ${show(e.next_value)}`);
    const flags = Array.isArray(e.flags) ? e.flags.map(String).filter(flag => Object.hasOwn(FLAGS, flag)) : [];
    for (const flag of flags) parts.push(FLAGS[flag] ?? '');
    if (flags.includes('IMPLAUSIBLE_RATE') && number(e.limit_per_hour) !== null)
      parts.push(e.meter_kind === 'HOUR_METER' ? 'limite de 1 hora de uso por hora' : `limite de ${distance(e.limit_per_hour)} por hora`);
    if (Array.isArray(e.invalidates)) for (const lost of e.invalidates) if (Object.hasOwn(INVALIDATES, String(lost))) parts.push(INVALIDATES[String(lost)] ?? '');
  } else if (type === 'FT-003') {
    if (number(e.quantity_milli) !== null) parts.push(`${quantity(e.quantity_milli, 'L')} de ${product(written(e.product))}`);
    if (e.product_accepted === false) parts.push('os tanques cadastrados não aceitam este produto');
    else if (number(e.capacity_milli) !== null) parts.push(`tanques cadastrados comportam ${quantity(e.capacity_milli, 'L')}` + (number(e.limit_milli) ? `, com folga até ${quantity(e.limit_milli, 'L')}` : ''));
  } else if (type === 'FT-004') {
    const hours = e.usage_unit === 'SECOND';
    const seen = consumption(number(e.usage), number(e.quantity_milli), hours, per100);
    const usual = consumption(number(e.baseline_usage), number(e.baseline_quantity_milli), hours, per100);
    if (seen) parts.push(`${seen} neste intervalo`);
    if (usual) parts.push(`${usual} nos ${count(e.baseline_spans)} intervalos anteriores`);
    if (seen && usual && number(e.threshold_percent) !== null) parts.push(`limite de ${count(e.threshold_percent)}% de diferença`);
  } else if (type === 'FT-006') {
    const source = written(e.reference_source);
    const labels: Record<string, string> = { OFFICIAL: 'oficial', COMMUNITY: 'comunitária', ANNOUNCED: 'anunciada', NEGOTIATED: 'negociada' };
    const unit = written(e.unit), paid = number(e.effective_unit_milli), reference = number(e.reference_unit_milli);
    const difference = number(e.difference_centavos), threshold = number(e.price_threshold_percent), minimum = number(e.price_min_diff_cents);
    if (Object.hasOwn(labels, source) && ['L', 'M3', 'KG_13'].includes(unit) && paid && reference && reference > 0 &&
        paid > reference && difference !== null && difference >= 0 && threshold !== null && minimum !== null) {
      const percent = ((paid - reference) / reference).toLocaleString('pt-BR', { style: 'percent', minimumFractionDigits: 2, maximumFractionDigits: 2 });
      parts.push(`Pago ${pricePerUnit(paid, unit)}`, `referência ${labels[source]} de ${pricePerUnit(reference, unit)}`,
        `${percent} acima da referência`, `diferença de ${money(difference)}`, `limites de ${count(threshold)}% e ${money(minimum)}`);
    }
  }
  const at = dateTime(written(e.occurred_at), '');
  if (at) parts.push(at);
  return parts.join(' · ');
}
export const undecided = (state: string): boolean => state === 'OPEN' || state === 'IN_REVIEW';
export const DECISIONS = { EXPLAIN: 'Justificar: há uma explicação', CONFIRM: 'Confirmar a divergência', FALSE_POSITIVE: 'Descartar: não há divergência',
  DISMISS: 'Encerrar sem analisar' } as const;
export type FindingDecision = keyof typeof DECISIONS;
export const isDecision = (value: string): value is FindingDecision => Object.hasOwn(DECISIONS, value);

// What happens next with the record of a confirmed difference (BR-FIND-006).
// The choice changes nothing by itself: the record keeps its own screen.
export interface Followup { action: 'AMEND' | 'VOID' | 'NONE'; subject: string; label: string }
export function followups(type: string, e: Evidence): Followup[] {
  const ids = Array.isArray(e.fueling_ids) ? e.fueling_ids.map(written).filter(Boolean) : [], reading = written(e.reading_id);
  const records = [...reading ? [['reading:' + reading, 'a leitura']] : [], ...ids.map((id, i) => {
    const at = type === 'FT-001' ? dateTime(written(i ? e.occurred_at : e.first_at), '') : '';
    return ['fueling:' + id, 'o abastecimento' + (at ? ` de ${at}` : ids.length > 1 ? ` ${i + 1}` : '')];
  })] as [string, string][];
  return [...records.flatMap(([subject, name]): Followup[] => [{ action: 'AMEND', subject, label: `Corrigir ${name}` }, { action: 'VOID', subject, label: `Anular ${name}` }]),
    { action: 'NONE', subject: '', label: 'Manter os registros como estão' }];
}
export function decisionLine(type: string, e: Evidence, decided: { action: string; subject: string; unsupported: boolean }): string {
  const next = decided.action ? followups(type, e).find(f => f.action === decided.action && f.subject === decided.subject) : undefined;
  return [next ? `próximo passo: ${next.label.charAt(0).toLowerCase()}${next.label.slice(1)}` : '', decided.unsupported ? 'uma análise posterior não apontou mais esta diferença' : ''].filter(Boolean).join(' · ');
}
