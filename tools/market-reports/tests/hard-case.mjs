// Renders synthetic stress cases for the layout tests: node hard-case.mjs DIR
import fs from 'node:fs';
import path from 'node:path';
import { loadBrand } from '../dev/brand.mjs';
import { createReport } from '../report.mjs';
import { city, ranking, reply } from './fixture.mjs';

const [directory] = process.argv.slice(2);
const brand = loadBrand();
const places = [['5100001', 'MT'], ['2200002', 'PI'], ['2500003', 'PB'], ['3100004', 'MG'], ['3300005', 'RJ']];
const wide = (total) => ranking(total - 10, Array.from({ length: 10 }, (_, i) => [`SR/METALESP SILOCAR SR${i}`, 1000 - i]), 5);

const cases = {
  // Longest name of the edition, seven-digit counts and a tie in everything.
  empate: places.map(([id, uf]) => city({ id, uf, name: 'Vila Bela da Santíssima Trindade', total: 9999999, base: 9999990, brands: wide(9999999), models: wide(9999999) })),
  // Every city fell. One lacks the base, one has a base of zero, one has gaps.
  lacunas: places.map(([id, uf], i) => {
    const row = city({ id, uf, name: `São Raimundo do Doca Bezerra ${i + 1}`, total: 900 - i, base: [1000, 1000, 1000, null, 0][i], models: wide(900 - i > 100 ? 11000 : 1) });
    row.modelTotal = 10990;
    row.brands = ranking(10990, Array.from({ length: 10 }, (_, j) => [`Marca ${uf} ${j}`, 1000 - j]));
    if (i === 0) for (const month of ['2026-01', '2026-02', '2026-07']) row.history[month] = null;
    if (i === 3) for (const month of Object.keys(row.history)) if (month < '2026-09') row.history[month] = null;
    return row;
  }),
  // The fullest first page: four falls, the largest one above the increase,
  // names on two lines and two tied models with long descriptions.
  quedas: places.map(([id, uf], i) => city({
    id, uf, name: ['São Geraldo do Baixio', 'Santa Rita do Itueto', 'São José da Tapera', 'Santana do Deserto', 'Vila Bela da Santíssima Trindade'][i],
    total: [1023, 7023, 7051, 1793, 8167][i], base: [1026, 7537, 7084, 1795, 7798][i],
    ...(i ? {} : { models: ranking(1013, [['HONDA/NXR160 BROS ESD', 43], ['HONDA/NXR160 BROS ESDD', 43], ...'abcdefgh'.split('').map((name) => [name, 9])]) }),
  })),
  // Notes and ties together, with the longest descriptions of the edition.
  notas: places.map(([id, uf], i) => city({
    id, uf, name: ['Vila Bela da Santíssima Trindade', 'São Francisco de Assis do Piauí', 'São Sebastião de Lagoa de Roça', 'São Sebastião da Vargem Alegre', 'São José do Vale do Rio Preto'][i],
    total: 1010 + i, base: [1020, 1021, 1022, null, 0][i],
    models: ranking(1000 + i, [['TOYOTA/COROLLA XEI20FLEX', 43], ['SR/USICAMP SRCP E2 10000', 43], ...'abcdefgh'.split('').map((name) => [name, 9])]),
    brands: ranking(1000 + i, [['Mercedes-Benz', 43], ['Harley-Davidson', 43], ...'abcdefgh'.split('').map((name) => [`Marca ${name}`, 9])]),
  })),
  ...Object.fromEntries([[3, 24], [4, 25], [5, 23], [5, 28], [5, 50]].map(([n, names]) => [`marcas-${n}-${names}`, places.slice(0, n).map(([id, uf], i) => city({
    id, uf, name: `São Sebastião do Teste ${i + 1}`, total: 1010 + i, base: 1000,
    brands: ranking(1000 + i, Array.from({ length: 10 }, (_, j) => [`Marca ${String(Math.round((i * (names - 10)) / (n - 1)) + j).padStart(2, '0')}`, 60 - j])),
  }))])),
  // The names of the edition with the widest single words.
  longos: places.map(([id, uf], i) => city({ id, uf, name: ['Pindamonhangaba', 'Independência', 'Itaquaquecetuba', 'Florianópolis', 'Quissamã'][i], total: 187654 + i, base: 180000 })),
  // Eight digits, which one real city has, beside the longest seven and a
  // name wider than 99% of the real ones.
  milhoes: places.map(([id, uf], i) => {
    const total = i ? 9999999 : 12345678;
    return city({ id, uf, name: i ? 'Rondonópolis' : 'São Paulo', total, base: total - 1234567, brands: wide(total), models: wide(total) });
  }),
  // The smallest valid report, without any vehicle.
  vazio: places.slice(0, 2).map(([id, uf]) => city({ id, uf, name: 'Alfa', total: 0, base: 0 })),
};
for (const [name, rows] of Object.entries(cases)) {
  fs.writeFileSync(path.join(directory, `${name}.html`), createReport(reply(...rows), { brand }).html, { flag: 'wx' });
}
