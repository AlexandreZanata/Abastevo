import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import zlib from 'node:zlib';
import { execFileSync } from 'node:child_process';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';
import { TOOL_FORMS } from '../scripts/content/data.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const ORIGIN = 'https://abastevo.com.br';

const compiledDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-tools-js-'));
const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc', ['--project', path.join(root, 'tsconfig.json'), '--outDir', compiledDir], { cwd: root, stdio: 'pipe' });
const tools = await import(pathToFileURL(path.join(compiledDir, 'tools.js')).href);

const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-tools-dist-'));
build({ projectRoot: root, outDir, origin: ORIGIN });
test.after(() => {
  fs.rmSync(compiledDir, { recursive: true, force: true });
  fs.rmSync(outDir, { recursive: true, force: true });
});

const SLUGS = ['etanol-ou-gasolina', 'custo-de-viagem', 'consumo-medio', 'custo-por-km', 'encher-o-tanque'];
const page = (slug) => fs.readFileSync(path.join(outDir, 'ferramentas', slug, 'index.html'), 'utf8');

test('parseDecimalBR reads pt-BR numbers and rejects garbage', () => {
  const { parseDecimalBR } = tools;
  const cases = [
    ['6,29', 6.29], ['6,299', 6.299], [' R$ 6,29 ', 6.29], ['R$6,29', 6.29], ['0,95', 0.95], [',5', 0.5],
    ['1.234,56', 1234.56], ['1.200', 1200], ['12.500', 12500], ['1.234.567', 1234567],
    ['6.29', 6.29], ['0.500', 0.5], ['1,234.56', 1234.56], ['430', 430], ['-5', -5], ['+3', 3],
  ];
  for (const [raw, expected] of cases) assert.equal(parseDecimalBR(raw), expected, raw);
  // Price fields read a lone dot as decimal so "6.299" is a pump price, not 6299.
  assert.equal(parseDecimalBR('6.299', true), 6.299);
  assert.equal(parseDecimalBR('6.299'), 6299);
  for (const raw of ['', '   ', 'abc', '6,2,9', '1.23,4', '6.29.1', '1,23.4', '--5', '5-', '1e3', 'NaN', 'Infinity', '.', ',', '6,']) {
    assert.equal(parseDecimalBR(raw), null, `rejects ${JSON.stringify(raw)}`);
  }
});

test('pt-BR formatting is deterministic', () => {
  assert.equal(tools.formatNumberBR(1234567.891, 2), '1.234.567,89');
  assert.equal(tools.formatNumberBR(0.5, 0), '1');
  assert.equal(tools.formatNumberBR(-0.0001, 2), '0,00');
  assert.equal(tools.formatBRL(6.29), 'R$ 6,29');
  assert.equal(tools.formatBRL(4.403, 3), 'R$ 4,403');
  assert.equal(tools.formatPercent(0.6661), '66,6%');
});

test('locale numbers: en dots and grouped commas; comma locales match pt-BR', () => {
  const enCases = [
    ['6.29', 6.29], ['6.299', 6.299], ['0.500', 0.5], ['1,200', 1200], ['12,500', 12500],
    ['1,234,567', 1234567], ['1,234.56', 1234.56], ['1,200.50', 1200.5], ['430', 430], ['-5', -5], ['R$ 6.29', 6.29],
  ];
  for (const [raw, expected] of enCases) assert.equal(tools.parseDecimal(raw, '.'), expected, raw);
  for (const raw of ['6,29', '1.234,56', '1,23', '1,2000', '0,500', '0,500.25', '-0,500', '1.2.3', '1,23.4', '', 'abc', '.', ',']) {
    assert.equal(tools.parseDecimal(raw, '.'), null, `en rejects ${JSON.stringify(raw)}`);
  }

  const commaCases = ['6,29', '6,299', ' R$ 6,29 ', '1.234,56', '1.200', '12.500', '1.234.567', '6.29', '0.500', '1,234.56', '430', '-5', '+3'];
  for (const raw of commaCases) assert.equal(tools.parseDecimal(raw, ','), tools.parseDecimalBR(raw), raw);
  assert.equal(tools.parseDecimal('6.299', ','), 6299);
  assert.equal(tools.parseDecimal('6.299', ',', true), 6.299);

  assert.equal(tools.formatNumber(1234567.891, 2, '.'), '1,234,567.89');
  assert.equal(tools.formatNumber(0.5, 0, '.'), '1');
  assert.equal(tools.formatNumber(-0.0001, 2, '.'), '0.00');
  assert.equal(tools.formatBRL(6.29, 2, '.'), 'R$ 6.29');
  assert.equal(tools.formatBRL(4.403, 3, '.'), 'R$ 4.403');
  assert.equal(tools.formatPercent(0.6661, '.'), '66.6%');
  for (const value of [0, 6.29, 1234567.891, -4.403]) {
    assert.equal(tools.formatNumber(value, 2, ','), tools.formatNumberBR(value, 2));
  }
});

test('localized results: en messages and validation stay in English', () => {
  const data = JSON.parse(fs.readFileSync(path.join(root, 'content', 'i18n', 'en.json'), 'utf8'));
  const locale = {
    decimal: '.',
    fields: data.tools['etanol-ou-gasolina'].fields,
    messages: data.tools['etanol-ou-gasolina'].messages,
    validation: data.tools.common.validation,
  };
  const outcome = tools.runTool('etanol-ou-gasolina', { gasolina: '6.29', etanol: '4.19' }, locale);
  assert.ok(outcome.ok);
  const lines = outcome.lines.join(' ');
  assert.match(lines, /ethanol tends to cost less per kilometer/);
  assert.match(lines, /66\.6%/);
  assert.doesNotMatch(lines, /etanol tende|Resultado: o etanol/);
  const invalid = tools.runTool('etanol-ou-gasolina', { gasolina: '', etanol: '4.19' }, locale);
  assert.equal(invalid.ok, false);
  assert.equal(invalid.errors.gasolina, 'Gasoline price: required field.');
  assert.match(tools.runTool('etanol-ou-gasolina', { gasolina: '6,29', etanol: '4.19' }, locale).errors.gasolina, /enter a number/);
});

test('validation: required, zero, negative, absurd, integer, choice and flag', () => {
  const price = { name: 'p', label: 'Preço da gasolina', kind: 'price', required: true, max: 30, unit: 'reais por litro', example: '6,29' };
  assert.deepEqual(tools.validateField(price, '6,29'), { ok: true, value: 6.29 });
  assert.equal(tools.validateField(price, '').error, 'Preço da gasolina: campo obrigatório.');
  assert.equal(tools.validateField(price, 'seis').error, 'Preço da gasolina: digite um número, por exemplo 6,29.');
  assert.equal(tools.validateField(price, '0').error, 'Preço da gasolina: o valor precisa ser maior que zero.');
  assert.equal(tools.validateField(price, '-1').error, 'Preço da gasolina: o valor não pode ser negativo.');
  assert.match(tools.validateField(price, '62,9').error, /valor alto demais \(máximo 30 reais por litro\)/);
  assert.deepEqual(tools.validateField({ ...price, required: false }, ''), { ok: true, value: null });
  assert.deepEqual(tools.validateField({ ...price, allowZero: true }, '0'), { ok: true, value: 0 });
  const people = { name: 'n', label: 'Pessoas', kind: 'integer', required: false, max: 50 };
  assert.equal(tools.validateField(people, '2,5').error, 'Pessoas: use um número inteiro.');
  const level = { name: 'l', label: 'Nível', kind: 'choice', required: true, choices: ['0', '25'] };
  assert.deepEqual(tools.validateField(level, '25'), { ok: true, value: 25 });
  assert.equal(tools.validateField(level, '30').error, 'Nível: escolha uma das opções.');
  const flag = { name: 'f', label: 'Ida e volta', kind: 'flag', required: false };
  assert.equal(tools.validateField(flag, 'on').value, true);
  assert.equal(tools.validateField(flag, '').value, false);
});

test('etanol ou gasolina: 70% rule, own consumption, tie and gasoline cases', () => {
  const rule = tools.compareEthanolGasoline({ gasoline: 6.29, ethanol: 4.19 });
  assert.equal(rule.choice, 'etanol');
  assert.equal(rule.threshold, 0.7);
  assert.ok(Math.abs(rule.ratio - 0.66614) < 1e-4);
  assert.ok(Math.abs(rule.maxEthanolPrice - 4.403) < 1e-9);
  const own = tools.compareEthanolGasoline({ gasoline: 6.29, ethanol: 4.19, kmPerLiterGasoline: 12.5, kmPerLiterEthanol: 8.7 });
  assert.equal(own.thresholdSource, 'consumo');
  assert.ok(Math.abs(own.threshold - 0.696) < 1e-9);
  assert.equal(tools.formatBRL(own.costPerKmEthanol, 3), 'R$ 0,482');
  assert.equal(tools.formatBRL(own.costPerKmGasoline, 3), 'R$ 0,503');
  assert.equal(tools.compareEthanolGasoline({ gasoline: 6, ethanol: 4.2 }).choice, 'empate');
  assert.equal(tools.compareEthanolGasoline({ gasoline: 6, ethanol: 4.5 }).choice, 'gasolina');
});

test('trip, consumption, cost per km and tank formulas', () => {
  const trip = tools.tripCost({ distanceKm: 430, kmPerLiter: 12, pricePerLiter: 6.29, roundTrip: true, tolls: 45.8, people: 2 });
  assert.equal(trip.totalKm, 860);
  assert.equal(tools.formatNumberBR(trip.liters, 1), '71,7');
  assert.equal(tools.formatBRL(trip.fuelCost), 'R$ 450,78');
  assert.equal(tools.formatBRL(trip.total), 'R$ 496,58');
  assert.equal(tools.formatBRL(trip.perPerson), 'R$ 248,29');
  assert.equal(tools.tripCost({ distanceKm: 100, kmPerLiter: 10, pricePerLiter: 5 }).people, 1);

  const avg = tools.averageConsumption({ distanceKm: 412, liters: 35.6, pricePerLiter: 6.29 });
  assert.equal(tools.formatNumberBR(avg.kmPerLiter, 1), '11,6');
  assert.equal(tools.formatNumberBR(avg.litersPer100Km, 1), '8,6');
  assert.equal(tools.formatBRL(avg.costPerKm, 3), 'R$ 0,544');
  assert.equal(tools.formatBRL(avg.spent), 'R$ 223,92');
  assert.equal(tools.averageConsumption({ distanceKm: 100, liters: 10 }).costPerKm, null);

  const km = tools.costPerKm({ fuelPrice: 6.29, kmPerLiter: 12, kwhPrice: 0.95, kmPerKwh: 6.5, monthlyKm: 1200 });
  assert.equal(km.cheaper, 'eletrico');
  assert.equal(tools.formatBRL(km.combustion, 3), 'R$ 0,524');
  assert.equal(tools.formatBRL(km.electric, 3), 'R$ 0,146');
  assert.equal(tools.formatBRL(km.difference, 3), 'R$ 0,378');
  assert.equal(tools.formatBRL(km.monthlyCombustion), 'R$ 629,00');
  assert.equal(tools.formatBRL(km.monthlyElectric), 'R$ 175,38');

  const tank = tools.fillTank({ capacityLiters: 48, currentPercent: 25, pricePerLiter: 6.29, kmPerLiter: 12 });
  assert.equal(tank.liters, 36);
  assert.equal(tools.formatBRL(tank.cost), 'R$ 226,44');
  assert.equal(tools.formatBRL(tank.fullTankCost), 'R$ 301,92');
  assert.equal(tank.rangeKm, 576);
});

// Each page's worked example must match what the calculator actually outputs.
const WORKED_EXAMPLES = {
  'etanol-ou-gasolina': [{ gasolina: '6,29', etanol: '4,19', consumo_gasolina: '12,5', consumo_etanol: '8,7' }, ['R$ 0,482', 'R$ 0,503', '69,6%']],
  'custo-de-viagem': [{ distancia: '430', consumo: '12', preco: '6,29', ida_e_volta: 'on', pedagio: '45,80', pessoas: '2' }, ['R$ 496,58', 'R$ 248,29', 'R$ 450,78']],
  'consumo-medio': [{ distancia: '412', litros: '35,6', preco: '6,29' }, ['11,6 km/l', 'R$ 0,544', 'R$ 223,92']],
  'custo-por-km': [{ preco_combustivel: '6,29', consumo: '12', tarifa_kwh: '0,95', consumo_eletrico: '6,5', km_mes: '1.200' }, ['R$ 0,524', 'R$ 0,146', 'R$ 0,378', 'R$ 629,00', 'R$ 175,38']],
  'encher-o-tanque': [{ capacidade: '48', nivel: '25', preco: '6,29', consumo: '12' }, ['R$ 226,44', 'R$ 301,92', '576 km']],
};

test('runTool reproduces the worked example printed on each tool page', () => {
  for (const slug of SLUGS) {
    const [input, figures] = WORKED_EXAMPLES[slug];
    const outcome = tools.runTool(slug, input);
    assert.ok(outcome.ok, `${slug} computes: ${JSON.stringify(outcome)}`);
    const text = outcome.lines.join(' ');
    const html = page(slug);
    for (const figure of figures) {
      assert.ok(text.includes(figure), `${slug} result shows ${figure}: ${text}`);
      assert.ok(html.includes(figure), `${slug} page explains ${figure} without JavaScript`);
    }
  }
});

test('runTool reports field errors instead of computing', () => {
  const missing = tools.runTool('custo-de-viagem', { distancia: '', consumo: '0', preco: '99' });
  assert.equal(missing.ok, false);
  assert.deepEqual(Object.keys(missing.errors).sort(), ['consumo', 'distancia', 'preco']);
  const half = tools.runTool('etanol-ou-gasolina', { gasolina: '6,29', etanol: '4,19', consumo_gasolina: '12' });
  assert.equal(half.ok, false);
  assert.match(half.errors.consumo_etanol, /preencha os dois consumos/);
  assert.equal(tools.runTool('nao-existe', {}).ok, false);
});

test('query prefill reads only known fields with bounded length', () => {
  const spec = tools.TOOL_SPECS['etanol-ou-gasolina'];
  assert.deepEqual(tools.readPrefill('?gasolina=6,29&etanol=4,19&x=<script>', spec), { gasolina: '6,29', etanol: '4,19' });
  assert.deepEqual(tools.readPrefill(`?gasolina=${'9'.repeat(40)}`, spec), {});
  assert.deepEqual(tools.readPrefill('', spec), {});
});

test('HTML forms and TypeScript specs declare the same fields in the same order', () => {
  assert.deepEqual(Object.keys(TOOL_FORMS).sort(), Object.keys(tools.TOOL_SPECS).sort());
  for (const slug of SLUGS) {
    assert.deepEqual(TOOL_FORMS[slug].map((f) => f.name), tools.TOOL_SPECS[slug].fields.map((f) => f.name), slug);
    for (const field of TOOL_FORMS[slug]) {
      const rule = tools.TOOL_SPECS[slug].fields.find((f) => f.name === field.name);
      assert.equal(Boolean(field.required), rule.required, `${slug}.${field.name} required flag`);
    }
  }
});

function fakeDom(slug) {
  const names = tools.TOOL_SPECS[slug].fields.map((f) => f.name);
  const el = (extra = {}) => ({
    hidden: false, attrs: {}, textContent: '', children: [],
    setAttribute(n, v) { this.attrs[n] = v; if (n === 'hidden') this.hidden = true; },
    removeAttribute(n) { delete this.attrs[n]; },
    replaceChildren(...c) { this.children = c; },
    append(...c) { this.children.push(...c); },
    ...extra,
  });
  const doc = { focused: null, createElement: (tag) => el({ tag }) };
  const fields = Object.fromEntries(names.map((n) => [n, el({ name: n, value: '', type: 'text', focus() { doc.focused = n; } })]));
  const errors = Object.fromEntries(names.map((n) => [n, el({ hidden: true })]));
  const result = el();
  const fallback = el();
  const preview = el();
  const sampleDate = el();
  const sample = el({ hidden: true, querySelector: (s) => s === 'time' ? sampleDate : null });
  const station = el({ hidden: true, querySelector: (s) => s === 'time' ? sampleDate : null });
  const clearListeners = {};
  const clear = el({ hidden: true, addEventListener: (type, fn) => { clearListeners[type] = fn; } });
  const panel = el({ querySelector: (s) => ({
    '[data-tool-result]': result, '[data-tool-fallback]': fallback, '[data-tool-sample]': sample, '[data-tool-station]': station, '[data-drive-preview]': preview, '[data-tool-clear]': clear,
  })[s] ?? null });
  const listeners = {};
  const form = el({
    hidden: true, inert: true,
    dataset: { tool: slug },
    elements: { namedItem: (n) => fields[n] || null },
    querySelector: (s) => errors[/data-error-for="([^"]+)"/.exec(s)?.[1]] || null,
    closest: () => panel,
    addEventListener: (type, fn) => {
      const previous = listeners[type];
      listeners[type] = (event) => { previous?.(event); fn(event); };
    },
    reset() { for (const field of Object.values(fields)) field.value = ''; },
    ownerDocument: doc,
  });
  doc.querySelectorAll = () => [form];
  return { doc, form, fields, errors, result, fallback, listeners, sample, station, preview, sampleDate, clear, clearListeners };
}

const nodeText = (node) => [node.textContent, ...node.children.map(nodeText)].filter(Boolean).join(' ');
/** Everything the result panel currently says. */
const shown = (dom) => dom.result.children.map(nodeText).join(' | ');

test('survey links prefill editable prices and show the date without sending edits', () => {
  const dom = fakeDom('etanol-ou-gasolina');
  tools.setupTools(dom.doc, '', '#medias=4250,6250,2026-10-17');
  assert.equal(dom.fields.etanol.value, '4,250');
  assert.equal(dom.fields.gasolina.value, '6,250');
  assert.equal(dom.sample.hidden, false);
  assert.equal(dom.sampleDate.dateTime, '2026-10-17');
  assert.equal(dom.sampleDate.textContent, '17/10/2026');
  assert.match(shown(dom), /etanol tende a sair mais barato/);
  dom.listeners.input({ target: dom.fields.consumo_etanol });
  assert.equal(dom.sample.hidden, false);
  dom.fields.etanol.value = '5,22';
  dom.listeners.input({ target: dom.fields.etanol });
  assert.equal(dom.sample.hidden, true);
  assert.match(shown(dom), /gasolina tende a sair mais barata/, 'the verdict follows the edited price');
  assert.doesNotMatch(shown(dom), /etanol tende a sair/);
  dom.fields.gasolina.value = '';
  dom.listeners.input({ target: dom.fields.gasolina });
  assert.doesNotMatch(shown(dom), /tende|R\$/, 'no old answer stays beside an emptied field');
  assert.match(page('etanol-ou-gasolina'), /data-tool-sample hidden>[^<]+<time><\/time>/);
  assert.doesNotMatch(page('consumo-medio'), /data-tool-sample/);
});

test('malformed and conflicting fragments never manufacture a survey result', () => {
  for (const value of ['0,6200', '4000,30001', '4120', '-2,4222', '2e3,6200', '<img>,6000', '4000,6000,2026-02-30', '4000,6000,2026-11-30&city=x']) {
    const dom = fakeDom('etanol-ou-gasolina');
    tools.setupTools(dom.doc, '', '#medias=' + value + (value.includes('2026') ? '' : ',2026-10-17'));
    assert.equal(dom.fields.etanol.value, '', value);
    assert.equal(dom.sample.hidden, true);
    assert.equal(shown(dom), 'Preencha os campos para ver o resultado.');
  }
  const dom = fakeDom('etanol-ou-gasolina');
  tools.setupTools(dom.doc, '?gasolina=5,28', '#medias=4250,6250,2026-10-17');
  assert.equal(dom.fields.gasolina.value, '5,28');
  assert.equal(dom.fields.etanol.value, '');
  assert.equal(dom.sample.hidden, true);
});

test('enhancement: reveals the form, applies prefill, renders text-only results and errors', () => {
  const dom = fakeDom('etanol-ou-gasolina');
  tools.setupTools(dom.doc, '?gasolina=6,29&etanol=4,19');
  assert.equal(dom.form.hidden, false, 'form revealed');
  assert.equal(dom.form.inert, false, 'form enabled after setup');
  assert.equal(dom.fallback.hidden, true, 'no-JS fallback hidden');
  assert.equal(dom.fields.gasolina.value, '6,29');
  assert.match(shown(dom), /etanol tende a sair mais barato/);
  const nodes = dom.result.children.flatMap((p) => [p, ...p.children]);
  assert.ok(dom.result.children.every((p) => p.tag === 'p') && nodes.every((node) => !('innerHTML' in node)), 'results use textContent only');

  dom.fields.gasolina.value = '0';
  let prevented = false;
  dom.listeners.submit({ preventDefault: () => { prevented = true; } });
  assert.ok(prevented, 'submit never navigates');
  assert.equal(dom.fields.gasolina.attrs['aria-invalid'], 'true');
  assert.equal(dom.errors.gasolina.hidden, false);
  assert.match(dom.errors.gasolina.textContent, /maior que zero/);
  assert.equal(dom.doc.focused, 'gasolina', 'focus moves to the first invalid field');
  assert.equal(shown(dom), 'Revise os campos destacados para calcular.');
});

test('results say what is missing or wrong while the visitor types', () => {
  const dom = fakeDom('custo-de-viagem');
  tools.setupTools(dom.doc, '');
  const type = (name, value) => {
    dom.fields[name].value = value;
    dom.listeners.input({ target: dom.fields[name] });
  };
  assert.equal(shown(dom), 'Preencha os campos para ver o resultado.');
  type('distancia', '360');
  assert.match(shown(dom), /^Falta informar: Consumo do veículo, Preço do combustível\.$/);
  assert.equal(dom.errors.consumo.hidden, true, 'untouched fields are not scolded');
  type('consumo', '12');
  type('preco', '6,');
  assert.equal(dom.errors.preco.hidden, true, 'a half typed number is not an error yet');
  assert.doesNotMatch(shown(dom), /R\$|NaN|Infinity/);
  type('preco', '0');
  assert.match(dom.errors.preco.textContent, /maior que zero/);
  assert.doesNotMatch(shown(dom), /R\$|NaN|Infinity/);
  type('preco', '6,00');
  dom.fields.pedagio.value = '24';
  type('pessoas', '3');
  assert.equal(shown(dom), [
    'Total da viagem', 'R$ 204,00', 'Combustível (30 L) R$ 180,00', 'Pedágios R$ 24,00', 'Por pessoa R$ 68,00',
  ].join(' | '));
});

test('leaving a price formats it; the stepper and Clear work', () => {
  const dom = fakeDom('custo-de-viagem');
  tools.setupTools(dom.doc, '');
  dom.fields.preco.value = '6';
  dom.listeners.focusout({ target: dom.fields.preco });
  assert.equal(dom.fields.preco.value, '6,00');
  dom.fields.preco.value = '6,299';
  dom.listeners.focusout({ target: dom.fields.preco });
  assert.equal(dom.fields.preco.value, '6,299', 'pump prices keep the third decimal');
  dom.listeners.focusout({ target: dom.fields.distancia });
  assert.match(dom.errors.distancia.textContent, /campo obrigatório/);
  const step = (delta) => dom.listeners.click({ target: { closest: () => ({ dataset: { step: String(delta), stepFor: 'campo-pessoas' } }) } });
  step(1);
  assert.equal(dom.fields.pessoas.value, '2');
  step(-1);
  step(-1);
  assert.equal(dom.fields.pessoas.value, '1', 'never fewer than one person');
  assert.equal(dom.clear.hidden, false);
  dom.clearListeners.click();
  assert.equal(dom.fields.preco.value, '');
  assert.equal(dom.errors.distancia.hidden, true);
  assert.equal(shown(dom), 'Preencha os campos para ver o resultado.');
});

test('every calculator summarizes its result without NaN or Infinity', () => {
  const inputs = {
    'etanol-ou-gasolina': [{ gasolina: '6,29', etanol: '4,19' }, ['Etanol', 'R$ 4,403']],
    'custo-de-viagem': [{ distancia: '360', consumo: '12', preco: '6', pedagio: '24', pessoas: '3' }, ['R$ 204,00', 'R$ 68,00']],
    'consumo-medio': [{ distancia: '412', litros: '35,6', preco: '6,29' }, ['11,6 km/l', 'R$ 0,544']],
    'custo-por-km': [{ preco_combustivel: '6,29', consumo: '12', tarifa_kwh: '0,95', consumo_eletrico: '6,5' }, ['Elétrico', 'R$ 0,378']],
    'encher-o-tanque': [{ capacidade: '50', nivel: '50', preco: '6' }, ['R$ 150,00', '25,0 L']],
  };
  for (const slug of SLUGS) {
    const [raw, figures] = inputs[slug];
    const outcome = tools.runTool(slug, raw);
    assert.ok(outcome.ok, `${slug}: ${JSON.stringify(outcome)}`);
    const text = JSON.stringify(outcome.view);
    for (const figure of figures) assert.ok(text.includes(figure), `${slug} shows ${figure}: ${text}`);
    assert.doesNotMatch(text, /NaN|Infinity|undefined|"view[A-Z]|""/, slug);
    const en = JSON.parse(fs.readFileSync(path.join(root, 'content', 'i18n', 'en.json'), 'utf8')).tools;
    const es = JSON.parse(fs.readFileSync(path.join(root, 'content', 'i18n', 'es.json'), 'utf8')).tools;
    const pt = JSON.parse(fs.readFileSync(path.join(root, 'content', 'i18n', 'pt-BR.json'), 'utf8')).tools;
    const ptView = tools.runTool(slug, raw, { decimal: ',', messages: pt[slug].messages }).view;
    assert.deepEqual(ptView, outcome.view, `${slug}: the pt-BR dictionary and the built-in strings agree`);
    for (const dictionary of [en, es]) assert.ok(tools.runTool(slug, raw, { decimal: ',', messages: dictionary[slug].messages }).view.caption, slug);
  }
});

test('built tool pages: no-JS explanation, accessible form, JSON-LD, links and CSP-safe module', () => {
  const hub = fs.readFileSync(path.join(outDir, 'ferramentas', 'index.html'), 'utf8');
  const scriptNames = new Set();
  for (const slug of SLUGS) {
    const html = page(slug);
    const route = `/ferramentas/${slug}/`;
    assert.ok(hub.includes(`href="${route}"`), `hub links ${route}`);
    assert.ok(html.includes(`<link rel="canonical" href="${ORIGIN}${route}">`), `${slug} canonical is the clean URL`);
    assert.match(html, new RegExp(`<form class="tool-form" data-tool="${slug}" novalidate hidden inert>`), 'form non-interactive before enhancement and hidden without scripting');
    assert.match(html, /data-tool-fallback>A calculadora interativa precisa de JavaScript/);
    assert.match(html, /<h2 id="como-o-calculo-funciona">/, 'formula explained in HTML');
    assert.match(html, /<h2 id="exemplo-resolvido">/, 'worked example in HTML');
    assert.match(html, /<div class="tool-result" data-tool-result role="status" aria-live="polite"><\/div>/);

    // Every control has a label and valid aria-describedby targets.
    for (const control of html.matchAll(/<(input|select) id="([^"]+)"[^>]*>/g)) {
      assert.ok(html.includes(`<label for="${control[2]}">`), `${slug} label for ${control[2]}`);
      const described = control[0].match(/aria-describedby="([^"]+)"/);
      if (described) for (const id of described[1].split(' ')) assert.ok(html.includes(`id="${id}"`), `${slug} describedby ${id}`);
    }
    for (const field of TOOL_FORMS[slug]) assert.ok(html.includes(`name="${field.name}"`), `${slug} field ${field.name}`);
    assert.match(html, /inputmode="decimal"/, 'decimal keyboard on mobile');

    const app = [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)]
      .flatMap((m) => JSON.parse(m[1])['@graph'])
      .find((n) => n['@type'] === 'WebApplication');
    assert.ok(app, `${slug} WebApplication JSON-LD`);
    assert.equal(app.url, `${ORIGIN}${route}`);
    assert.equal(app.offers.price, '0');
    assert.equal(app.isAccessibleForFree, true);

    const sections = html.slice(html.indexOf('<div class="calc-sections">'), html.indexOf('</article>'));
    assert.equal(sections.match(/<h2 /g).length, sections.match(/<summary><h2 /g).length, `${slug} keeps every explanation collapsible`);
    const others = html.match(/<nav class="calc-nav"[\s\S]*?<\/nav>/)[0];
    for (const other of SLUGS) assert.ok(others.includes(`href="/ferramentas/${other}/"`), `${slug} links ${other}`);
    assert.ok(others.includes(`href="${route}" data-calc="${slug}" aria-current="page"`), `${slug} marks itself`);
    assert.ok(html.includes('href="/precos/"'), `${slug} links /precos/`);
    assert.match(html.match(/<h2 id="guias-relacionados">[\s\S]*?<\/section>/)[0], /href="\/guias\//, `${slug} related guides`);

    const scripts = [...html.matchAll(/<script type="module" src="\/assets\/([^"]+)"><\/script>/g)].map((m) => m[1]);
    const toolsScript = scripts.find((s) => s.startsWith('tools.'));
    assert.match(toolsScript, /^tools\.[a-f0-9]{8}\.js$/, 'fingerprinted calculators module');
    scriptNames.add(toolsScript);
    assert.doesNotMatch(html, /<script(?![^>]*(?:type="application\/ld\+json"|type="application\/json"|src="))[^>]*>/, 'no inline executable script');
    assert.doesNotMatch(html, /\sstyle="/, 'no inline styles (CSP style-src self)');
  }
  assert.equal(scriptNames.size, 1, 'one shared calculators module');
  const [toolsFile] = scriptNames;
  const bytes = fs.readFileSync(path.join(outDir, 'assets', toolsFile));
  assert.ok(zlib.gzipSync(bytes).length <= 10 * 1024, 'calculators JS within 10 KiB gzip');
  assert.ok(!fs.readFileSync(path.join(outDir, 'index.html'), 'utf8').includes(toolsFile), 'home does not load the calculators');
});

test('localized tool page: strings travel as JSON data and inputs never leave the browser', () => {
  const i18nOut = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-tools-i18n-'));
  try {
    build({
      projectRoot: root,
      outDir: i18nOut,
      origin: ORIGIN,
      enableLocales: ['en', 'es'],
      translationsDir: path.join(root, 'tests', 'fixtures', 'i18n'),
    });
    const html = fs.readFileSync(path.join(i18nOut, 'en', 'tools', 'ethanol-or-gasoline-calculator', 'index.html'), 'utf8');
    const block = html.match(/<script type="application\/json" id="tool-i18n">([\s\S]*?)<\/script>/);
    assert.ok(block, 'locale tool page carries the tool-i18n JSON block');
    const data = JSON.parse(block[1]);
    assert.equal(data.decimal, '.');
    assert.equal(data.fields.gasolina.label, 'Gasoline price');
    assert.equal(data.fields.gasolina.unit, 'BRL per liter');
    assert.equal(data.fields.gasolina.example, '6.29');
    assert.match(data.messages.ethanolCheaper, /ethanol tends to cost less/);
    assert.match(data.validation.required, /required field/);
    assert.equal(data.validation.review, 'Review the highlighted fields to calculate.');
    assert.equal(data.validation.unknown, 'Unknown tool: {id}');
    const dom = fakeDom('etanol-ou-gasolina');
    dom.doc.getElementById = (id) => (id === 'tool-i18n' ? { textContent: block[1] } : null);
    tools.setupTools(dom.doc, '');
    dom.listeners.submit({ preventDefault() {} });
    assert.equal(dom.result.children[0].textContent, 'Review the highlighted fields to calculate.');
    const sample = fakeDom('etanol-ou-gasolina');
    sample.doc.getElementById = dom.doc.getElementById;
    tools.setupTools(sample.doc, '', '#medias=4250,6250,2026-10-17');
    assert.equal(sample.fields.etanol.value, '4.250');
    assert.equal(sample.fields.gasolina.value, '6.250');
    assert.equal(sample.sampleDate.textContent, '2026-10-17');
    assert.match(shown(sample), /ethanol tends to cost less/);
    assert.equal(tools.runTool('no-such-tool', {}, tools.readToolI18n(dom.doc)).errors._, 'Unknown tool: no-such-tool');
    assert.equal(tools.readToolI18n({ getElementById: (id) => (id === 'tool-i18n' ? { textContent: block[1] } : null) }).decimal, '.');
    assert.ok(html.includes('data-tool="etanol-ou-gasolina"'), 'form keeps the shared calculator id');
    assert.ok(!html.includes('action='), 'calculator form never posts');
    assert.ok(!page('etanol-ou-gasolina').includes('id="tool-i18n"'), 'pt-BR pages keep using the built-in strings');

    const src = html.match(/src="\/assets\/(tools\.[a-f0-9]{8}\.js)"/)[1];
    const js = fs.readFileSync(path.join(i18nOut, 'assets', src), 'utf8');
    for (const forbidden of ['fetch(', 'XMLHttpRequest', 'sendBeacon', 'navigator.sendBeacon']) {
      assert.ok(!js.includes(forbidden), `compiled calculators never use ${forbidden}`);
    }
  } finally {
    fs.rmSync(i18nOut, { recursive: true, force: true });
  }
});

test('detour uses the filled volume, includes the return, and fails closed on partial input', () => {
  const base = { capacidade: '50', nivel: '0', preco: '6,77', consumo: '10', alternativo: '6,59', desvio: '8' };
  const compare = patch => tools.runTool('encher-o-tanque', { ...base, ...patch });
  assert.match(compare({}).lines.join(' '), /economia.*3,73/i);
  assert.match(compare({ capacidade: '20' }).lines.join(' '), /1,67.*mais caro/);
  assert.match(compare({ alternativo: '6,77', desvio: '0' }).lines.join(' '), /mesmo custo/i);
  for (const patch of [{ desvio: '' }, { consumo: '' }, { alternativo: '' }, { consumo: '0' }, { desvio: '-1' }, { consumo: '0,0001' }, { alternativo: '6,0004' }]) {
    assert.equal(compare(patch).ok, false);
  }
});

test('detour link uses dated editable survey prices, never assumes route or consumption', () => {
  const dom = fakeDom('encher-o-tanque');
  tools.setupTools(dom.doc, '', '#desvio=6770,6590,2026-12-19');
  assert.equal(dom.fields.preco.value, '6,770');
  assert.equal(dom.fields.alternativo.value, '6,590');
  assert.equal(dom.fields.consumo.value, '');
  assert.equal(dom.fields.desvio.value, '');
  assert.equal(dom.sampleDate.dateTime, '2026-12-19');
  assert.equal(dom.sample.hidden, false);
  dom.listeners.input({ target: dom.fields.alternativo });
  assert.equal(dom.sample.hidden, true);
  for (const fragment of ['#desvio=6770,6590,2026-02-30', '#desvio=6700,7000,2026-12-19', '#desvio=6000,0,2026-12-19']) {
    const invalid = fakeDom('encher-o-tanque');
    tools.setupTools(invalid.doc, '', fragment);
    assert.equal(invalid.fields.preco.value, '');
  }
});

test('single-station values are dated separately from means and never override manual inputs', () => {
  const hash = '#posto=4690,6590,2026-12-14';
  const dom = fakeDom('etanol-ou-gasolina');
  tools.setupTools(dom.doc, '', hash);
  assert.equal(dom.sample.hidden, true);
  assert.equal(dom.station.hidden, false);
  assert.equal(dom.sampleDate.textContent, '14/12/2026');
  assert.equal(dom.fields.etanol.value, '4,690');
  assert.equal(dom.fields.gasolina.value, '6,590');
  assert.match(shown(dom), /gasolina tende a sair/);
  dom.fields.etanol.value = '4,00';
  dom.listeners.input({ target: dom.fields.etanol });
  assert.equal(dom.station.hidden, true);
  assert.match(shown(dom), /etanol tende a sair/);
  for (const [slug, query, link] of [
    ['etanol-ou-gasolina', '?gasolina=5,90', hash],
    ['etanol-ou-gasolina', '', '#posto=4690,6590,2026-02-29'],
    ['etanol-ou-gasolina', '', hash + '&posto=1'],
    ['encher-o-tanque', '', '#posto=6590,4690,2026-12-14'],
  ]) {
    const rejected = fakeDom(slug);
    tools.setupTools(rejected.doc, query, link);
    assert.equal(rejected.station.hidden, true);
    assert.equal((rejected.fields.etanol ?? rejected.fields.preco).value, '');
  }
  assert.match(page('etanol-ou-gasolina'), /data-tool-station hidden>[^<]+<time><\/time>/);
  assert.doesNotMatch(page('encher-o-tanque'), /data-tool-station/);
});

test('a mixed drive compares unrounded costs per 100 km and keeps a strict tie band', () => {
  const dom = fakeDom('etanol-ou-gasolina');
  tools.setupTools(dom.doc, '?etanol=4,69&gasolina=6,59');
  tools.setVehicleEconomy(dom.fields.consumo_etanol, 100 / (50 / 8.9 + 50 / 10.7), 2, ',');
  tools.setVehicleEconomy(dom.fields.consumo_gasolina, 100 / (50 / 12.6 + 50 / 14.6), 2, ',');
  dom.listeners.input({ target: dom.form });
  assert.match(shown(dom), /etanol tende a sair/);
  assert.match(shown(dom), /71,8%/);
  assert.match(dom.preview.textContent, /Etanol.*0,46.*100 km/);
  assert.match(shown(dom), /1% no rendimento do etanol/);
  assert.match(shown(dom), /R\$ 48,26.*R\$ 48,72.*R\$ 0,46/);
  dom.fields.consumo_etanol.value = '7,0';
  dom.listeners.input({ target: dom.fields.consumo_etanol });
  assert.match(shown(dom), /gasolina tende a sair/);
  dom.clearListeners.click();
  assert.doesNotMatch(shown(dom), /100 km/);
  assert.equal(dom.preview.textContent, '');
  for (const [ethanol, expected] of [[4.17, 'etanol'], [4.171, 'empate'], [4.23, 'gasolina']]) {
    assert.equal(tools.compareEthanolGasoline({ gasoline: 6, ethanol }).choice, expected);
  }
});

test('the one-percent example flags a possible cost reversal on either side, never a tie or a clear gap', () => {
  const outcome = (etanol) => tools.runTool('etanol-ou-gasolina', {
    etanol, gasolina: '10', consumo_gasolina: '10', consumo_etanol: '7',
  }).view;
  for (const price of ['6,94', '7,06']) assert.match(outcome(price).note, /1% no rendimento/);
  for (const price of ['6,75', '6,93', '6,98', '7,02', '7,07', '7,25']) assert.doesNotMatch(outcome(price).note, /1% no rendimento/);
});

test('UC-TOOLS-07: the workbench has one responsive illustration and a hidden, opt-in example on every route', () => {
  for (const slug of ['', ...SLUGS, 'calculadora-de-frete']) {
    const html = page(slug);
    assert.equal((html.match(/class="hero-art"/g) ?? []).length, 1, slug || 'hub');
    for (const size of [350, 560, 1050, 1659]) {
      assert.match(html, new RegExp(`ferramentas-${size}w\\.[a-f0-9]{8}\\.webp ${size}w`));
    }
    assert.equal((html.match(/<h1\b/g) ?? []).length, 1);
    assert.match(html, /class="sample" hidden>Usar exemplo/);
    assert.match(html, /class="sample-notice" hidden/);
    assert.match(html, /aria-labelledby="titulo-resultado"/);
    assert.match(html, /class="section-list"/);
    assert.match(html, /src="\/assets\/workshop\.[a-f0-9]{8}\.js"/);
    assert.ok(html.includes('data-road-freight') || html.includes('class="tool-actions"'));
    if (!slug || slug === 'etanol-ou-gasolina') {
      assert.ok(html.indexOf('id="campo-etanol"') < html.indexOf('data-road-car'));
      assert.ok(html.indexOf('data-road-car') < html.indexOf('id="campo-consumo-gasolina"'));
    }
  }
});
