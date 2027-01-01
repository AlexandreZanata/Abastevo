// Synthetic replies with the shape of POST /v1/market/pro/compare. No count
// here comes from a real city.
export const MONTH = '2026-10';
export const MONTHS = Array.from({ length: 13 }, (_, i) =>
  new Date(Date.UTC(2025, 9 + i, 1)).toISOString().slice(0, 7));

const rate = (part, whole) => (whole ? Number(((part * 100) / whole).toFixed(8)) : null);
const share = (rows, whole) => rows.map((row) => ({ ...row, percent: rate(row.count, whole) }));

export function ranking(total, rows, unknown = 0) {
  const top = rows.map(([name, count]) => ({ name, count }));
  const other = total - unknown - top.reduce((sum, row) => sum + row.count, 0);
  return { top: share(top, total), other, unknown };
}

/** One coherent city. Pass `base: null` for a missing previous year. */
export function city({ id = '5100001', name = 'Alfa', uf = 'MT', total = 1000, base = 900, ...rest } = {}) {
  const history = Object.fromEntries(MONTHS.map((month, i) => [month,
    i === 0 ? base : i === 12 ? total : Math.round((base ?? total) + ((total - (base ?? total)) * i) / 12)]));
  const cars = Math.floor(total * 0.6);
  const carsBefore = Math.floor((base ?? 0) * 0.6);
  const prior = (n) => (base === null ? {} : { previous: n });
  const modelTotal = Math.max(0, total - 10);
  return {
    id, name, uf, month: MONTH, total, history,
    annual: base === null ? null : { delta: total - base, percent: rate(total - base, base) },
    monthly: { delta: total - history[MONTHS[11]], percent: rate(total - history[MONTHS[11]], history[MONTHS[11]]) },
    parentShare: 1, unassigned: 0, modelUnassigned: 0,
    types: share([
      { name: 'Automóvel', count: cars, ...prior(carsBefore) },
      { name: 'Motocicleta', count: total - cars, ...prior((base ?? 0) - carsBefore) },
      { name: 'Bonde', count: 0, ...prior(0) },
    ], total),
    modelTotal,
    brands: ranking(modelTotal, modelTotal ? [['Honda', modelTotal]] : []),
    models: ranking(modelTotal, modelTotal ? [['HONDA/BIZ 125', modelTotal]] : []),
    source: 'https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026',
    modelSource: 'https://dados.transportes.gov.br/dataset/registro-nacional-de-veiculos-automotores-renavam',
    ...rest,
  };
}

export const reply = (...rows) => ({ month: MONTH, rows });

export const pair = () => reply(
  city({ id: '5100001', name: 'Alfa', total: 1000, base: 900 }),
  city({ id: '1300002', name: 'Beta', uf: 'AM', total: 5000, base: 4800 }),
);
