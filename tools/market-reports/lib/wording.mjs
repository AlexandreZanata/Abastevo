// The three highlights in Portuguese (B-BR-MREP-04 and 07). Plain text only.
import { count, list, monthName, percent, signedCount, vehicles } from './numbers.mjs';

/**
 * @typedef {import('./analysis.mjs').Analysis} Analysis
 * @typedef {import('./analysis.mjs').Studied} Studied
 * @typedef {{ label: string, cities: string, value: string, unit: string, notes: string[] }} Card
 */

/** What the unidentified group of the brand ranking holds. */
export const UNLISTED_BRAND = 'registros sem descrição ou de marcas fora da lista de equivalências do Abastevo';

/** @param {{ name: string, uf: string }} city */
export const place = (city) => `${city.name} (${city.uf})`;
/** @param {Studied[]} cities */
const places = (cities) => list(cities.map(place));
/** @param {Studied[]} winners @param {Studied[]} all */
const holders = (winners, all) => (all.length > 2 && winners.length === all.length ? 'Todas as cidades' : places(winners));
/** @param {Studied[]} winners */
const tie = (winners) => (winners.length < 2 ? [] : [`Empate entre ${winners.length} cidades.`]);
/** Falls beside another city's increase. @param {Studied[]} falls @param {number} all @param {(city: Studied) => string} value */
const drops = (falls, all, value) => (!falls.length ? []
  : falls.length > 2 ? [`Queda em ${falls.length} das ${all} cidades, com valores na tabela.`]
    : [`Queda em ${list(falls.map((city) => `${place(city)}, ${value(city)}`))}.`]);

/** @param {Analysis} analysis @returns {Card} */
function largestCard({ cities, highlights: { largest } }) {
  const { winners, value, next } = largest;
  return {
    label: 'Maior frota', cities: holders(winners, cities), value: count(value), unit: vehicles(value),
    notes: winners.length > 1 ? tie(winners)
      : next ? [`${count(value - next.total)} a mais que ${place(next)}.`] : [],
  };
}

/** @param {Analysis} analysis @returns {Card} */
function changeCard({ cities, baseMonth, highlights: { change } }) {
  const { state, winners, worst, falls, excluded, value, worstValue } = change;
  const left = excluded.length ? [`Sem base em ${monthName(baseMonth)}: ${places(excluded)}.`] : [];
  if (state === 'none' || value === null || worstValue === null) {
    return { label: 'Maior variação em veículos', cities: 'Sem comparação possível', value: '—', unit: '', notes: left };
  }
  const shared = { cities: holders(winners, cities), value: signedCount(value), unit: vehicles(value) };
  if (state === 'down') {
    return { ...shared, label: 'Todas as cidades comparadas tiveram queda. Menor queda em veículos',
      notes: [...tie(winners), ...(value === worstValue ? [] : [`Maior queda: ${places(worst)}, ${signedCount(worstValue)}.`]), ...left] };
  }
  const fell = drops(falls, cities.length, (city) => signedCount(city.annual.delta ?? 0));
  if (state === 'flat') {
    return { ...shared, label: `Nenhuma cidade ${excluded.length ? 'comparada ' : ''}teve aumento. Maior variação em veículos`, notes: [...tie(winners), ...fell, ...left] };
  }
  const only = winners.length === 1 ? [`De ${count(winners[0].annual.base ?? 0)} para ${count(winners[0].total)}.`] : [];
  const warning = change.fallIsLargest ? [`A maior mudança em número de veículos foi a queda de ${places(worst)}.`] : [];
  return { ...shared, label: 'Maior variação em veículos', notes: [...tie(winners), ...only, ...fell, ...warning, ...left] };
}

/** @param {Analysis} analysis @returns {Card} */
function growthCard({ cities, baseMonth, highlights: { growth } }) {
  const { state, winners, worst, falls, excluded, value, worstValue, digits, indistinct } = growth;
  /** @param {import('./numbers.mjs').Rate} rate */
  const text = (rate) => percent(rate, { signed: true, digits });
  const zero = excluded.filter((city) => city.annual.status === 'base_zero');
  const missing = excluded.filter((city) => city.annual.status === 'base_ausente');
  const left = [
    ...(zero.length ? [`Base zero, sem percentual: ${places(zero)}.`] : []),
    ...(missing.length ? [`Sem base em ${monthName(baseMonth)}: ${places(missing)}.`] : []),
  ];
  if (state === 'none' || value === null || worstValue === null) {
    return { label: 'Maior variação percentual', cities: 'Sem comparação possível', value: '—', unit: '', notes: left };
  }
  const compared = cities.length - excluded.length;
  const close = indistinct ? ['Há cidades com diferença menor que a precisão exibida.'] : [];
  const shared = { cities: holders(winners, cities), value: text(value), unit: 'em doze meses' };
  if (state === 'down') {
    return { ...shared, label: 'Todas as cidades comparadas tiveram queda. Menor queda percentual',
      notes: [...tie(winners), ...(winners.length === compared ? [] : [`Maior queda: ${places(worst)}, ${text(worstValue)}.`]), ...close, ...left] };
  }
  const fell = drops(falls, cities.length, (city) => (city.annual.rate ? text(city.annual.rate) : ''));
  if (state === 'flat') {
    return { ...shared, label: `Nenhuma cidade ${excluded.length ? 'com base válida ' : ''}cresceu. Maior variação percentual`, notes: [...tie(winners), ...fell, ...close, ...left] };
  }
  const base = winners.length === 1 ? [`Base de ${count(winners[0].annual.base ?? 0)} ${vehicles(winners[0].annual.base ?? 0)} em ${monthName(baseMonth)}.`] : [];
  return { ...shared, label: 'Maior crescimento percentual', notes: [...tie(winners), ...base, ...fell, ...close, ...left] };
}

/** @param {Analysis} analysis @returns {Card[]} */
export const cards = (analysis) => [largestCard(analysis), changeCard(analysis), growthCard(analysis)];
