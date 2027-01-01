// Exact decimal rounding for counts and rates. A rate stays a fraction until
// it is printed, so ties and half-way cases never depend on binary floats.

/** @typedef {{ part: number, whole: number }} Rate  `whole` is above zero. */

const MINUS = '\u2212';
const integer = new Intl.NumberFormat('pt-BR');

/** @param {Rate} a @param {Rate} b @returns {number} negative, zero or positive */
export function compareRates(a, b) {
  const left = BigInt(a.part) * BigInt(b.whole);
  const right = BigInt(b.part) * BigInt(a.whole);
  return left < right ? -1 : left > right ? 1 : 0;
}

/** Percentage scaled by 10^digits, rounded half away from zero. @param {Rate} rate @param {number} digits */
function scaled({ part, whole }, digits) {
  const size = BigInt(Math.abs(part)) * 100n * 10n ** BigInt(digits);
  const value = (2n * size + BigInt(whole)) / (2n * BigInt(whole));
  return part < 0 ? -value : value;
}

/** Plain decimal text, `-1.25`, with fixed digits. @param {Rate} rate @param {number} digits */
export function percentDigits(rate, digits) {
  const value = scaled(rate, digits);
  const text = String(value < 0n ? -value : value).padStart(digits + 1, '0');
  return (value < 0n ? '-' : '') + text.slice(0, text.length - digits) + (digits ? '.' + text.slice(-digits) : '');
}

/** @param {number} value */
export const count = (value) => integer.format(value);

/** @param {number} value */
export const vehicles = (value) => (Math.abs(value) === 1 ? 'veículo' : 'veículos');

/** @param {number} value */
export const signedCount = (value) => (value > 0 ? '+' : value < 0 ? MINUS : '') + integer.format(Math.abs(value));

/**
 * Percentage for a reader. Only an exact zero prints as `0%`. A smaller value
 * than the digits can show prints as `<0,01%`. @param {Rate} rate @param {{ digits?: number, signed?: boolean }} [options]
 */
export function percent(rate, { digits = 2, signed = false } = {}) {
  if (rate.part === 0) return '0%';
  const sign = rate.part < 0 ? MINUS : signed && rate.part > 0 ? '+' : '';
  const size = scaled({ part: Math.abs(rate.part), whole: rate.whole }, digits);
  if (size === 0n) return `${sign}<${decimal(1n, digits)}%`;
  return `${sign}${decimal(size, digits)}%`;
}

/** @param {bigint} value @param {number} digits */
function decimal(value, digits) {
  const unit = 10n ** BigInt(digits);
  return integer.format(value / unit) + (digits ? ',' + String(value % unit).padStart(digits, '0') : '');
}

/** Digits that print two different rates differently, or null beyond six. @param {Rate} a @param {Rate} b */
export function distinctDigits(a, b) {
  for (let digits = 2; digits <= 6; digits++) if (scaled(a, digits) !== scaled(b, digits)) return digits;
  return null;
}

const MONTH_NAMES = 'janeiro fevereiro março abril maio junho julho agosto setembro outubro novembro dezembro'.split(' ');

/** @param {string} month */
export const monthName = (month) => `${MONTH_NAMES[Number(month.slice(5)) - 1]} de ${month.slice(0, 4)}`;
/** @param {string} text */
export const capital = (text) => text.charAt(0).toUpperCase() + text.slice(1);
/** @param {string} month */
export const monthShort = (month) => `${MONTH_NAMES[Number(month.slice(5)) - 1].slice(0, 3)}/${month.slice(2, 4)}`;
/** @param {string} day */
export const dayText = (day) => `${day.slice(8)}/${day.slice(5, 7)}/${day.slice(0, 4)}`;

/** @param {string[]} items */
export const list = (items) => (items.length < 2 ? items.join('') : `${items.slice(0, -1).join(', ')} e ${items.at(-1)}`);
