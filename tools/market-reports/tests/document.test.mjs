import assert from 'node:assert/strict';
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import { loadBrand } from '../dev/brand.mjs';
import { scale } from '../lib/charts.mjs';
import { createReport, ReportError } from '../report.mjs';
import { city, pair, ranking, reply } from './fixture.mjs';

const brand = loadBrand();
const options = { brand, folder: 'planilhas', pdf: 'relatorio.pdf' };
const page = (...rows) => createReport(reply(...rows), options).html;
const beta = (rest) => city({ id: '1300002', name: 'Beta', uf: 'AM', ...rest });
/** Visible text of the page. */
const words = (html) => html.replace(/<style>[\s\S]*?<\/style>/, '').replace(/<[^>]*>/g, ' ').replace(/\s+/g, ' ');

test('escapes names everywhere and carries no session field', () => {
  const name = '<img src=x onerror=alert(1)>"\'&';
  const document = reply(city({ name, brands: ranking(990, [[name, 990]]), models: ranking(990, [['</style><script>', 990]]) }), beta());
  document.rows[0].types[0].name = '<svg/onload=1>';
  document.token = 'SENTINEL';
  document.rows[0].email = 'SENTINEL';
  const { html, files } = createReport(document, options);
  assert.ok(!/<script|<img src=x|<svg\/|<\/style><script/i.test(html));
  assert.equal(html.match(/<\/style>/g).length, 1);
  assert.ok(html.includes('&lt;img src=x onerror=alert(1)&gt;&quot;&#39;&amp;'));
  assert.ok(![html, ...files.map((file) => file.content)].join('').includes('SENTINEL'));
});

test('is self-contained and refers only to the official sources and its own files', () => {
  const { html, files } = createReport(pair(), options);
  const used = [...html.matchAll(/(?:href|src)="([^"]*)"|url\(([^)]*)\)/g)].map((match) => match[1] ?? match[2]);
  const outside = new Set(used.filter((url) => !/^(?:#|data:)/.test(url)));
  assert.deepEqual([...outside].sort(), [
    'https://dados.transportes.gov.br/dataset/registro-nacional-de-veiculos-automotores-renavam',
    'https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-2026',
    ...files.map((file) => `planilhas/${file.name}`), 'relatorio.pdf'].sort());
  for (const url of used.filter((value) => value.startsWith('#'))) assert.ok(html.includes(`id="${url.slice(1)}"`), url);
  assert.ok(html.includes("default-src 'none'") && !/<(?:script|link|iframe|form)\b/.test(html));
  assert.ok(!/file:|localhost|\/home\//.test(html));
});

test('answers on the first section and avoids commercial claims', () => {
  const html = page(...pair().rows);
  const first = words(html.slice(html.indexOf('id="resumo"'), html.indexOf('id="evolucao"')));
  for (const text of ['Maior frota Beta (AM) 5.000', 'Maior variação em veículos Beta (AM) +200', 'Maior crescimento percentual Alfa (MT) +11,11%',
    'IBGE 5100001', 'IBGE 1300002', 'Base em out/25', 'Senatran / Ministério dos Transportes', 'não permite estimar faturamento']) assert.ok(first.includes(text), text);
  assert.ok(!/oportunidade|potencial|lucr|recomend|ideal|melhor cidade|investi/i.test(words(html)));
});

test('separates zero, missing, outside the ranking and undefined rates', () => {
  const partial = beta({ total: 1000, base: 900, brands: ranking(990, [['Fiat', 890]], 100) });
  partial.types = partial.types.filter((row) => row.name !== 'Bonde');
  const html = page(city(), partial);
  const cells = (name, section) => words(html.slice(html.indexOf(`id="${section}"`)).match(new RegExp(`<tr><th scope="row">${name}</th>(.*?)</tr>`, 's'))[1]).trim();
  assert.equal(cells('Bonde', 'tipos'), '0 0% não informado');
  assert.equal(cells('Bonde', 'variacao-tipos'), '0 base 0 não informado');
  assert.equal(cells('Honda', 'marcas'), '990 100% fora das 10');
  assert.ok(html.includes('<b>Fora das 10:</b>'));
  assert.equal(cells('Não identificadas', 'marcas'), '0 0% 100 10,10%');
  assert.equal(cells('Total no RENAVAM', 'marcas'), '990 100% 990 100%');
  const gap = page(city({ total: 7, base: 0 }), beta({ base: null }));
  const summary = words(gap.slice(gap.indexOf('class="cities-list summary"'), gap.indexOf('class="cities-list profile"')));
  assert.match(summary, /7 0 \+7 base zero/);
  assert.match(summary, /1\.000 sem dado sem base sem base/);
});

test('states how brands are identified and only the notes that apply', () => {
  const plain = words(page(...pair().rows));
  assert.ok(plain.includes('Não identificadas: registros sem descrição ou de marcas fora da lista de equivalências do Abastevo.'));
  assert.ok(plain.includes('até dez posições por cidade'));
  assert.ok(!plain.includes('GM e Chevrolet') && !plain.includes('Fora das 10'));
  const general = words(page(city({ brands: ranking(990, [['GM', 990]]) }), beta()));
  assert.ok(general.includes('GM e Chevrolet permanecem separadas porque o código GM também aparece em outras marcas.'));
});

test('says so when a tie for first goes beyond the ten rows', () => {
  const tied = 'abcdefghij'.split('').map((name) => [`Modelo ${name}`, 1]);
  const small = { total: 24, base: 24 };
  const first = (models) => words(page(city({ ...small, models }), beta(small))).match(/Alfa \(MT\) Automóvel, 58,33% Honda, 100% (.*?) Beta/)[1].trim();
  assert.equal(first(ranking(14, tied)), 'Mais de 10 empatados, 7,14%');
  assert.equal(first(ranking(10 + 4, tied.slice(0, 7).map(([name]) => [name, 2]))), '7 empatados, 14,29%');
  assert.equal(first(ranking(14, [['A', 7], ['B', 7]])), '2 empatados, 50,00%');
});

test('agrees one vehicle in the chart text', () => {
  const html = page(city({ total: 1, base: 1 }), beta());
  assert.ok(html.includes('Frota de Alfa (MT): 1 veículo em out/25 e 1 em out/26.') && !/\b1 veículos/.test(html));
});

test('breaks the line at a missing month and lists it', () => {
  const gap = city();
  gap.history['2026-03'] = null;
  delete gap.history['2026-04'];
  const html = page(gap, beta());
  const [first, second] = [...html.matchAll(/<path class="line" d="([^"]*)"/g)].map((match) => match[1]);
  assert.equal(first.match(/M/g).length, 2);
  assert.equal(first.match(/[ML]/g).length, 11);
  assert.equal(second.match(/M/g).length, 1);
  assert.ok(html.includes('Sem dado: mar/26, abr/26.'));
  assert.equal(words(html).match(/Março de 2026 sem dado/g).length, 1);
});

test('plots every month where its axis says', () => {
  const gap = beta({ total: 4000, base: 5000 });
  gap.history['2026-03'] = null;
  const rows = [city({ total: 1300, base: 1000 }), gap];
  const drawn = [...page(...rows).matchAll(/<svg viewBox[\s\S]*?<\/svg>/g)].map(([svg]) => {
    const axis = [...svg.matchAll(/<path class="(?:grid|zero)" d="M44 ([\d.]+)H312"\/><text[^>]*>([^<]*)%<\/text>/g)]
      .map(([, y, text]) => [Number(y), Number(text.replace('\u2212', '-').replace(',', '.'))]);
    const [[y1, v1], [y2, v2]] = [axis[0], axis.at(-1)];
    const points = [...svg.matchAll(/<circle class="(?:dot|tip)" cx="([\d.]+)" cy="([\d.]+)" r="\d"><title>(\S+): ([\d.]+) /g)]
      .map(([, x, y, month, n]) => ({ x: Number(x), y: Number(y), month, count: Number(n.replaceAll('.', '')), value: v1 + ((Number(y) - y1) * (v2 - v1)) / (y2 - y1) }));
    const line = [...svg.match(/class="line" d="([^"]*)"/)[1].matchAll(/([ML])([\d.]+) ([\d.]+)/g)].map(([, , x, y]) => [Number(x), Number(y)]);
    return { points, line, unit: Math.abs((v2 - v1) / (y2 - y1)) };
  });
  assert.equal(drawn.length, 2);
  for (const [i, { points, line, unit }] of drawn.entries()) {
    const known = Object.entries(rows[i].history).filter(([, n]) => n !== null);
    assert.deepEqual(points.map((point) => point.count), known.map(([, n]) => n));
    assert.deepEqual(line, points.map(({ x, y }) => [x, y]));
    for (const [j, { value, count }] of points.entries()) assert.ok(Math.abs(value - (count / known[0][1] - 1) * 100) <= 0.11 * unit, `${i} ${known[j][0]} ${value}`);
    const step = (points[1].x - points[0].x);
    assert.ok(points.every((point, j) => Math.abs(point.x - points[0].x - step * Object.keys(rows[i].history).indexOf(known[j][0])) <= 0.7));
  }
  const [up, down] = drawn.map(({ points }) => points.at(-1).y - points[0].y);
  assert.ok(up < 0 && down > 0, 'growth goes up and a fall goes down');
});

test('does not draw a trend without a usable scale', () => {
  const lone = city({ base: null });
  for (const month of Object.keys(lone.history)) if (month !== '2026-10') lone.history[month] = null;
  const html = page(lone, beta({ total: 40, base: 0 }));
  assert.ok(!html.includes('class="line"') && !/NaN|Infinity|undefined/.test(words(html)));
  assert.ok(html.includes('Há menos de dois meses com dado.') && html.includes('frota zero e não permite escala'));
  assert.ok(!/NaN|Infinity/.test(page(city({ total: 0, base: 0 }), beta({ total: 0, base: 0 }))));
});

test('anchors a late-entry start label to the left so it stays inside the chart', () => {
  const late = city({ total: 9999999, base: null });
  for (const month of Object.keys(late.history)) if (month < '2026-09') late.history[month] = null;
  late.history['2026-09'] = 9000000;
  const html = page(late, beta());
  const firstSvg = html.match(/<svg viewBox[\s\S]*?<\/svg>/)[0];
  const startLabel = firstSvg.match(/class="end" x="([\d.]+)" y="[\d.]+" text-anchor="([^"]+)">9\.000\.000/);
  assert.ok(startLabel, 'start label present');
  assert.equal(startLabel[2], 'end');
  assert.ok(Number(startLabel[1]) <= 312);
});

test('uses clean ticks that contain the data and zero', () => {
  for (const [low, high] of [[0, 5.9], [-1.5, 12.4], [-0.02, 0], [0, 0], [-60, -3], [0, 4000], [0.001, 0.004]]) {
    const ticks = scale(Math.min(0, low), Math.max(0, high));
    assert.ok(ticks[0] <= Math.min(0, low) && ticks.at(-1) >= high && ticks.includes(0), `${low} ${high}: ${ticks}`);
    assert.ok(ticks.length >= 2 && ticks.length <= 6, String(ticks));
  }
});

test('tightens a long brand table so that it stays on one sheet', () => {
  const many = (prefix) => ranking(990, Array.from({ length: 10 }, (_, i) => [`${prefix}${i}`, 99]));
  const rows = [['MT', 51], ['AM', 13], ['PR', 41]].map(([uf, code], i) => city({ id: `${code}0000${i}`, name: `Cidade ${i}`, uf, brands: many(uf) }));
  assert.ok(page(...rows).includes('class="wide long n3 dense"'));
  assert.ok(!page(...pair().rows).includes(' dense"'));
});

test('runs anywhere: the library works without a platform, network or clock', () => {
  const input = { reply: pair(), options: { ...options, edition: { sha256: 'a'.repeat(64), reviewed: '2026-12-30' } } };
  const run = spawnSync(process.execPath, ['--no-warnings', '--experimental-vm-modules', path.join(import.meta.dirname, 'sandbox.mjs')], { input: JSON.stringify(input), encoding: 'utf8', maxBuffer: 1 << 26 });
  assert.equal(run.stderr, '');
  assert.deepEqual(JSON.parse(run.stdout), JSON.parse(JSON.stringify(createReport(input.reply, input.options))));
  // A capability test that never reaches these names is not enough on its own.
  const root = path.resolve(import.meta.dirname, '../lib');
  for (const name of fs.readdirSync(root)) {
    const source = fs.readFileSync(path.join(root, name), 'utf8').replace(/\/\*[\s\S]*?\*\/|\/\/.*$/gm, '');
    assert.ok(!/\b(?:globalThis|window|document|navigator|process|fetch|XMLHttpRequest|WebSocket|EventSource|sendBeacon|indexedDB|localStorage|sessionStorage|cookie|Date|random|eval|Function)\b(?!\s*:)|\bimport\s*\(/.test(source), name);
  }
});

test('refuses unsafe presentation options and inconsistent replies', () => {
  assert.throws(() => createReport(pair(), { ...options, folder: '../x' }), TypeError);
  assert.throws(() => createReport(pair(), { ...options, edition: { sha256: 'x', reviewed: '2026-12-30' } }), TypeError);
  assert.throws(() => createReport(pair(), { ...options, edition: { sha256: 'a'.repeat(64), reviewed: '2026-02-31' } }), TypeError);
  assert.throws(() => createReport(pair(), { brand: { ...brand, notice: '->bad' } }), TypeError);
  assert.throws(() => createReport(pair(), { brand: { ...brand, notice: 'bad-' } }), TypeError);
  assert.throws(() => createReport(pair(), { brand: { ...brand, notice: 'x --> y' } }), TypeError);
  assert.throws(() => createReport(pair(), { brand: { ...brand, mark: 'https://x.test/a.svg' } }), TypeError);
  assert.throws(() => createReport(pair(), { brand: { ...brand, fonts: [{ family: 'A', weight: '400 700', data: 'https://x.test/a.woff2' }] } }), TypeError);
  assert.throws(() => createReport({ ...pair(), rows: [] }, options), ReportError);
});

test('lets a very long city name continue between two syllables', () => {
  const html = page(city({ name: 'Pindamonhangaba' }), beta({ name: 'Independência' }));
  const heads = [...html.matchAll(/<th[^>]*scope="col(?:group)?"[^>]*>(?:<span>)?([^<]*(?:<wbr>[^<]*)+)<small>/g)].map((match) => match[1]);
  assert.deepEqual([...new Set(heads)], ['Pinda<wbr>monhangaba', 'Inde<wbr>pendência']);
  // The name itself is unchanged, and shorter words have no such place.
  assert.ok(html.replace(/<wbr>/g, '').includes('Pindamonhangaba<small>'));
  assert.ok(page(city({ name: 'Cuiabá' }), beta()).includes('>Cuiabá<small>'));
});

test('keeps the side margins in a browser that does not know round()', () => {
  const { html } = createReport(pair(), options);
  const wrap = html.match(/\.wrap\s*\{([^}]*)\}/)[1];
  assert.match(wrap, /padding-inline:clamp\([^;]*;\s*padding-inline:round\(/);
});
