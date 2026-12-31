// Reads an authorized comparison reply (B-BR-MREP-01 and 02). Copies only the
// fields a report shows and refuses a document whose parts disagree.

/**
 * @typedef {{ name: string, count: number, previous: number | null }} Kind
 * @typedef {{ name: string, count: number }} Ranked
 * @typedef {{ top: Ranked[], other: number, unknown: number }} Ranking
 * @typedef {{
 *   id: string, name: string, uf: string, total: number,
 *   series: (number | null)[], types: Kind[],
 *   modelTotal: number, brands: Ranking, models: Ranking,
 *   source: string, modelSource: string,
 * }} City
 * @typedef {{ month: string, months: string[], cities: City[] }} Comparison
 */

export const MIN_CITIES = 2;
export const MAX_CITIES = 5;

const STATES = {
  RO: 11, AC: 12, AM: 13, RR: 14, PA: 15, AP: 16, TO: 17, MA: 21, PI: 22, CE: 23, RN: 24, PB: 25,
  PE: 26, AL: 27, SE: 28, BA: 29, MG: 31, ES: 32, RJ: 33, SP: 35, PR: 41, SC: 42, RS: 43, MS: 50,
  MT: 51, GO: 52, DF: 53,
};
const MONTH = /^(?:19|20)\d{2}-(?:0[1-9]|1[0-2])$/;
// The edition rounds percentages to eight decimals.
const ROUNDING = 1e-7;

export class ReportError extends Error {
  /** @param {string} code @param {string} message */
  constructor(code, message) {
    super(message);
    this.name = 'ReportError';
    this.code = code;
  }
}

/** @type {(ok: unknown, code: string, message: string) => asserts ok} */
function need(ok, code, message) {
  if (!ok) throw new ReportError(code, message);
}

/** @param {unknown} value @returns {value is Record<string, any>} */
const isRecord = (value) => typeof value === 'object' && value !== null && !Array.isArray(value);
/** @param {unknown} value @returns {value is number} */
const isCount = (value) => Number.isSafeInteger(value) && /** @type {number} */ (value) >= 0 && !Object.is(value, -0);
/** @param {unknown} value @returns {value is string} */
const isText = (value) => typeof value === 'string' && value.length <= 120 && value.trim() === value
  && value !== '' && value.isWellFormed() && !/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(value);

/** @param {string} month @param {number} back */
export function monthsBefore(month, back) {
  const index = Number(month.slice(0, 4)) * 12 + Number(month.slice(5)) - 1 - back;
  return `${Math.floor(index / 12)}-${String((index % 12) + 1).padStart(2, '0')}`;
}

/** @param {unknown} value @param {number} part @param {number} whole */
function matchesRate(value, part, whole) {
  if (value === undefined) return true;
  if (whole === 0) return value === null;
  return typeof value === 'number' && Math.abs(value - (part * 100) / whole) <= ROUNDING;
}

/** @param {unknown} value @param {string} prefix */
function isSource(value, prefix) {
  if (!isText(value) || !value.startsWith(prefix) || !URL.canParse(value)) return false;
  const url = new URL(value);
  return url.href === value && url.username === '' && url.port === '';
}

/** @param {any[]} rows */
const sum = (rows) => rows.reduce((total, row) => total + row.count, 0);

/** @param {unknown} rows @param {number} total @param {number | null} base @param {string} label @returns {Kind[]} */
function readTypes(rows, total, base, label) {
  need(Array.isArray(rows) && rows.length > 0 && rows.length <= 60 && rows.every((row) => isRecord(row) && isText(row.name) && isCount(row.count)),
    'types.invalid', `Os tipos de veículo de ${label} estão incompletos.`);
  need(new Set(rows.map((row) => row.name)).size === rows.length, 'types.duplicate', `Há um tipo de veículo repetido em ${label}.`);
  need(sum(rows) === total && rows.every((row) => matchesRate(row.percent, row.count, total)),
    'types.total', `Os tipos de veículo de ${label} não somam a frota com placa.`);
  const prior = rows.filter((row) => row.previous !== undefined && row.previous !== null);
  need(prior.length === 0 || (prior.length === rows.length && prior.every((row) => isCount(row.previous))
    && base !== null && prior.reduce((n, row) => n + row.previous, 0) === base),
  'types.base', `Os tipos de veículo de ${label} não fecham com a base de doze meses.`);
  return rows.map((row) => ({ name: row.name, count: row.count, previous: row.previous ?? null }));
}

/** @param {unknown} data @param {number} total @param {string} label @returns {Ranking} */
function readRanking(data, total, label) {
  need(isRecord(data) && Array.isArray(data.top) && data.top.length <= 10 && isCount(data.other) && isCount(data.unknown)
    && data.top.every((/** @type {any} */ row) => isRecord(row) && isText(row.name) && isCount(row.count) && row.count > 0),
  'ranking.invalid', `As marcas ou os modelos de ${label} estão incompletos.`);
  /** @type {any[]} */
  const top = data.top;
  need(new Set(top.map((row) => row.name)).size === top.length && top.every((row, i) => i === 0 || row.count <= top[i - 1].count),
    'ranking.order', `A ordem das marcas ou dos modelos de ${label} é inconsistente.`);
  need(sum(top) + data.other + data.unknown === total && (top.length === 10 || data.other === 0)
    && top.every((row) => matchesRate(row.percent, row.count, total)),
  'ranking.total', `As marcas ou os modelos de ${label} não somam a base do RENAVAM.`);
  return { top: top.map((row) => ({ name: row.name, count: row.count })), other: data.other, unknown: data.unknown };
}

/** @param {unknown} row @param {string} month @param {string[]} months @returns {City} */
function readCity(row, month, months) {
  need(isRecord(row) && typeof row.id === 'string' && /^\d{7}$/.test(row.id), 'city.code', 'Um dos códigos do IBGE é inválido.');
  const { id, name, uf, total, history, annual } = row;
  need(typeof uf === 'string' && Object.hasOwn(STATES, uf) && id.startsWith(String(STATES[/** @type {keyof typeof STATES} */ (uf)])),
    'city.state', `O código ${id} não pertence à UF informada.`);
  need(isText(name), 'city.name', `O nome do município ${id} é inválido.`);
  const label = `${name} (${uf})`;
  need(row.month === month, 'month.mixed', `${label} usa outra competência. Compare cidades do mesmo mês.`);
  need(isCount(total), 'city.total', `O total de veículos de ${label} é inválido.`);
  need(isRecord(history) && Object.entries(history).every(([key, value]) => MONTH.test(key) && key <= month && (value === null || isCount(value))),
    'history.invalid', `O histórico de ${label} tem um mês ou um valor inválido.`);
  need(history[month] === total, 'history.total', `O histórico de ${label} não termina no total informado.`);
  const series = months.map((key) => (Object.hasOwn(history, key) ? history[key] : null));
  const base = series[0];
  need(annual === undefined || (annual === null ? base === null
    : isRecord(annual) && base !== null && annual.delta === total - base && matchesRate(annual.percent, total - base, base)),
  'history.change', `A variação publicada de ${label} não corresponde ao histórico.`);
  need(isCount(row.modelTotal), 'ranking.base', `A base do RENAVAM de ${label} é inválida.`);
  need(isSource(row.source, 'https://www.gov.br/transportes/') && isSource(row.modelSource, 'https://dados.transportes.gov.br/dataset/'),
    'source.invalid', `A fonte dos dados de ${label} não é a oficial.`);
  return {
    id, name, uf, total, series,
    types: readTypes(row.types, total, base, label),
    modelTotal: row.modelTotal,
    brands: readRanking(row.brands, row.modelTotal, label),
    models: readRanking(row.models, row.modelTotal, label),
    source: row.source, modelSource: row.modelSource,
  };
}

/** @param {unknown} reply @returns {Comparison} */
export function readComparison(reply) {
  need(isRecord(reply) && typeof reply.month === 'string' && MONTH.test(reply.month) && Array.isArray(reply.rows),
    'reply.invalid', 'O resultado da comparação está incompleto.');
  const { month, rows } = reply;
  need(rows.length >= MIN_CITIES && rows.length <= MAX_CITIES, 'cities.count', 'Escolha de duas a cinco cidades.');
  const months = Array.from({ length: 13 }, (_, i) => monthsBefore(month, 12 - i));
  const cities = rows.map((/** @type {unknown} */ row) => readCity(row, month, months));
  need(new Set(cities.map((city) => city.id)).size === cities.length, 'cities.duplicate', 'A mesma cidade aparece mais de uma vez.');
  return { month, months, cities };
}
