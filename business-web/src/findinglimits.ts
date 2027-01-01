import { type CompanyTransport } from './api.js';
import { isDataMode, isUuid, record } from './model.js';
import { CompanyPanel } from './privatepanel.js';
import { check, day } from './reviewqueue.js';

const ROOT = 'intelligence/settings/', MANAGE = 'org.settings.manage', RESOLVE = 'find.finding.resolve', LONGEST = 400 * 86400000;
const FIELDS = ['duplicate_window_minutes', 'max_speed_kmh', 'tank_tolerance_percent', 'outlier_threshold_percent', 'doc_quantity_tolerance_percent',
  'doc_date_tolerance_days', 'price_threshold_percent', 'price_min_diff_cents', 'late_entry_days', 'min_sample_intervals', 'missing_reading_days'] as const;
type Field = typeof FIELDS[number];
const TYPES = ['FT-001', 'FT-002', 'FT-003', 'FT-004', 'FT-005', 'FT-006'];
const SOURCES = ['OFFICIAL', 'COMMUNITY', 'ANNOUNCED', 'NEGOTIATED'];
// Only what a detector uses today is offered; the server keeps the rest.
export const LIMITS = {
  duplicate_window_minutes: 'Intervalo para dois abastecimentos iguais (minutos)',
  tank_tolerance_percent: 'Folga sobre a capacidade do tanque (%)',
  outlier_threshold_percent: 'Diferença de consumo sobre o costume do veículo (%)',
  min_sample_intervals: 'Menor número de intervalos de consumo para comparar e para não avisar “amostra pequena”',
  late_entry_days: 'Prazo para registrar um abastecimento sem alerta de atraso (dias)',
  missing_reading_days: 'Prazo sem leitura do medidor para avisar a manutenção (dias)',
} as const;
export type LimitName = keyof typeof LIMITS;
export const LIMIT_NAMES = Object.keys(LIMITS) as LimitName[];
export const CHECKED = ['FT-001', 'FT-002', 'FT-003', 'FT-004'];
interface Range { min: number; max: number }
const whole = (v: unknown): v is number => typeof v === 'number' && Number.isSafeInteger(v);

export function parseLimits(raw: unknown) {
  const body = record(raw);
  check(isDataMode(body.data_mode));
  const v = record(body.settings), limits = record(v.limits), enabled = v.enabled_types, source = v.reference_source;
  check(whole(v.revision) && v.revision >= 0 && typeof source === 'string' && SOURCES.includes(source) &&
    Array.isArray(enabled) && enabled.every(kind => TYPES.includes(kind)) && new Set(enabled).size === enabled.length);
  const values = {} as Record<Field, number>, ranges = {} as Record<Field, Range>;
  for (const field of FIELDS) {
    const value = v[field], { min, max } = record(limits[field]);
    check(whole(value) && whole(min) && whole(max) && min <= value && value <= max);
    values[field] = value; ranges[field] = { min, max };
  }
  return { revision: v.revision, source, enabled: enabled as string[], values, ranges };
}
export interface LimitInput { values: Record<LimitName, string>; types: string[] }
interface State { settings: ReturnType<typeof parseLimits> | null }

export class FindingLimits extends CompanyPanel<State> {
  constructor(api: CompanyTransport, render: (state: FindingLimits['state']) => void, lost: (message: string) => void) {
    super(api, render, lost, [MANAGE], () => ({ settings: null }));
  }
  get canRun() { return this.has(RESOLVE); }
  async #read(base: string, signal: AbortSignal) { return parseLimits(await this.api.privatePost(base + ROOT + 'read', {}, signal)); }
  async load() {
    if (this.locked) return;
    await this.run(async (base, signal) => {
      const settings = await this.#read(base, signal);
      return { settings, message: settings.revision ? 'Limites da empresa consultados.' : 'A empresa usa os limites iniciais.' };
    });
  }
  async save(input: LimitInput, operation: string) {
    const { settings } = this.state;
    if (this.locked || !this.active || !settings || !isUuid(operation)) return;
    const values = { ...settings.values };
    for (const name of LIMIT_NAMES) {
      const text = input.values[name].trim(), { min, max } = settings.ranges[name];
      if (!/^\d{1,5}$/.test(text) || Number(text) < min || Number(text) > max) {
        this.message(`Informe um número inteiro de ${min} a ${max} em “${LIMITS[name]}”.`); return;
      }
      values[name] = Number(text);
    }
    // A type without a detector keeps its stored choice. The server reads an
    // empty list as every type, so an empty choice is refused here.
    const types = TYPES.filter(kind => CHECKED.includes(kind) ? input.types.includes(kind) : settings.enabled.includes(kind));
    if (!types.length) { this.message('Escolha pelo menos uma conferência.'); return; }
    const { revision, source } = settings;
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + ROOT + 'save', { schema_version: 1, operation_id: operation, ...(revision && { revision }), ...values, reference_source: source, enabled_types: types }, signal);
      check(typeof ack.replayed === 'boolean');
      received(); check(!signal.aborted);
      const current = await this.#read(base, signal);
      check(current.revision > revision);
      return { settings: current, message: 'Limites salvos. Valem para os próximos registros e conferências.' };
    }, true);
  }
  // B-BR-EMP-664: the hourly rules over a period that a person asks for.
  async detect(from: string, to: string, operation: string) {
    const { settings } = this.state;
    if (this.locked || !this.active || !this.canRun || !isUuid(operation)) return;
    if (!day(from) || !day(to) || from > to || Date.parse(to) - Date.parse(from) >= LONGEST) {
      this.message('Escolha um período de até 400 dias, do primeiro ao último dia.'); return;
    }
    await this.run(async (base, signal, received) => {
      const ack = await this.api.privatePost(base + 'intelligence/findings/decide', { schema_version: 1, operation_id: operation, action: 'REPROCESS', period_start: from, period_end: to }, signal);
      const { raised_count: raised, superseded_count: withdrawn } = record(ack.result);
      check(typeof ack.replayed === 'boolean' && whole(raised) && raised >= 0 && whole(withdrawn) && withdrawn >= 0);
      received();
      return { settings, message: `Período conferido: ${raised} ${raised === 1 ? 'achado novo' : 'achados novos'} e ${withdrawn} ${withdrawn === 1 ? 'retirado' : 'retirados'}.` };
    }, true);
  }
}
