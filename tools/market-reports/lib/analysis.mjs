// Twelve-month changes and the three highlights (B-BR-MREP-03, 04 and 05).
import { compareRates, distinctDigits } from './numbers.mjs';

/**
 * @typedef {import('./contract.mjs').City} City
 * @typedef {import('./numbers.mjs').Rate} Rate
 * @typedef {{ status: 'calculada' | 'base_zero' | 'base_ausente', base: number | null, delta: number | null, rate: Rate | null }} Change
 * @typedef {City & { annual: Change }} Studied
 * @typedef {'up' | 'flat' | 'down' | 'none'} State
 * @typedef {{
 *   state: State, winners: Studied[], falls: Studied[], worst: Studied[], excluded: Studied[],
 * }} Outcome
 * @typedef {{
 *   largest: { value: number, winners: Studied[], next: Studied | null },
 *   change: Outcome & { value: number | null, worstValue: number | null, fallIsLargest: boolean },
 *   growth: Outcome & { value: Rate | null, worstValue: Rate | null, digits: number, indistinct: boolean },
 * }} Highlights
 * @typedef {{ month: string, months: string[], baseMonth: string, cities: Studied[], highlights: Highlights }} Analysis
 */

/** @param {number} count @param {number | null} base @returns {Change} */
export function changeFrom(count, base) {
  if (base === null) return { status: 'base_ausente', base, delta: null, rate: null };
  const delta = count - base;
  return base === 0 ? { status: 'base_zero', base, delta, rate: null }
    : { status: 'calculada', base, delta, rate: { part: delta, whole: base } };
}

/**
 * Best and worst of the cities that have a value, with every tie.
 * @template T
 * @param {Studied[]} cities @param {(city: Studied) => T | null} read
 * @param {(a: T, b: T) => number} compare @param {(value: T) => number} sign
 * @returns {Outcome & { value: T | null, worstValue: T | null }}
 */
function rank(cities, read, compare, sign) {
  /** @type {{ city: Studied, value: T }[]} */
  const rows = [];
  /** @type {Studied[]} */
  const excluded = [];
  for (const city of cities) {
    const value = read(city);
    if (value === null) excluded.push(city);
    else rows.push({ city, value });
  }
  if (rows.length === 0) return { state: 'none', value: null, worstValue: null, winners: [], falls: [], worst: [], excluded };
  const ordered = rows.toSorted((a, b) => compare(b.value, a.value));
  const [value, worstValue] = [ordered[0].value, ordered[ordered.length - 1].value];
  /** @param {T} target */
  const equal = (target) => rows.filter((row) => compare(row.value, target) === 0).map((row) => row.city);
  const direction = sign(value);
  return {
    state: direction > 0 ? 'up' : direction < 0 ? 'down' : 'flat',
    value, worstValue, excluded, winners: equal(value), worst: equal(worstValue),
    falls: ordered.filter((row) => sign(row.value) < 0).map((row) => row.city),
  };
}

/** @param {Studied[]} cities @returns {Highlights['growth']} */
function growthOf(cities) {
  const outcome = rank(cities, (city) => city.annual.rate, compareRates, (rate) => rate.part);
  let digits = 2;
  let indistinct = false;
  // Two rates printed alike would look like a tie that is not there.
  const rates = cities.flatMap(({ annual: { rate } }) => rate ?? []);
  for (const [i, one] of rates.entries()) {
    for (const other of rates.slice(i + 1)) {
      if (compareRates(one, other) === 0) continue;
      const needed = distinctDigits(one, other);
      indistinct ||= needed === null;
      digits = Math.max(digits, needed ?? 6);
    }
  }
  return { ...outcome, digits, indistinct };
}

/** @param {import('./contract.mjs').Comparison} comparison @returns {Analysis} */
export function analyze({ month, months, cities }) {
  const studied = cities.map((city) => ({ ...city, annual: changeFrom(city.total, city.series[0]) }));
  const value = Math.max(...studied.map((city) => city.total));
  const behind = studied.filter((city) => city.total < value).toSorted((a, b) => b.total - a.total);
  const change = rank(studied, (city) => city.annual.delta, (a, b) => a - b, Math.sign);
  return {
    month, months, baseMonth: months[0], cities: studied,
    highlights: {
      largest: { value, winners: studied.filter((city) => city.total === value), next: behind[0] ?? null },
      change: { ...change, fallIsLargest: change.state === 'up' && -(change.worstValue ?? 0) > (change.value ?? 0) },
      growth: growthOf(studied),
    },
  };
}

/**
 * Rows by name across cities, ordered by the largest local share. A name that
 * a city does not list has a null entry. Truncated counts are never added.
 * @template {{ name: string, count: number }} R
 * @param {Studied[]} cities @param {(city: Studied) => R[]} read @param {(city: Studied) => number} whole
 * @returns {{ name: string, cells: (R | null)[] }[]}
 */
export function align(cities, read, whole) {
  /** @type {Map<string, (R | null)[]>} */
  const rows = new Map();
  for (const [i, city] of cities.entries()) {
    for (const row of read(city)) {
      const cells = rows.get(row.name) ?? cities.map(() => null);
      cells[i] = row;
      rows.set(row.name, cells);
    }
  }
  /** @param {(R | null)[]} cells @returns {Rate} */
  const top = (cells) => cells.reduce((best, cell, i) => {
    const rate = { part: cell?.count ?? 0, whole: Math.max(1, whole(cities[i])) };
    return compareRates(rate, best) > 0 ? rate : best;
  }, { part: 0, whole: 1 });
  return [...rows].map(([name, cells]) => ({ name, cells, best: top(cells) }))
    .sort((a, b) => compareRates(b.best, a.best) || a.name.localeCompare(b.name, 'pt-BR'))
    .map(({ name, cells }) => ({ name, cells }));
}

/** Position with ties, as in 1, 2, 2, 4. @param {{ count: number }[]} rows @param {number} index */
export const position = (rows, index) => rows.findIndex((row) => row.count === rows[index].count) + 1;
