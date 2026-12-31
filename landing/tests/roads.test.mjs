import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import { createHash } from 'node:crypto';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';
import { checkDist } from '../scripts/check.mjs';
import { brandName, carName, ethanolParity, loadRoadData, RoadDataError, searchIndexes, tollsCsv } from '../scripts/content/road-data.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const roadsDir = path.join(root, 'tests', 'fixtures', 'roads');
const ORIGIN = 'https://abastevo.com.br';
// Controls that src/road-tools.ts reads by name.
const FREIGHT_FIELDS = [
  'trajeto', 'origem', 'destino', 'distancia_km', 'pedagio_km', 'carga', 'eixos', 'so_cavalo', 'alto_desempenho', 'retorno_vazio',
  'diesel_preco', 'diesel_consumo',
];

const compiledDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-roads-js-'));
const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc', ['--project', path.join(root, 'tsconfig.json'), '--outDir', compiledDir], { cwd: root, stdio: 'pipe' });
const load = (name) => import(pathToFileURL(path.join(compiledDir, name)).href);
const rules = await load('road-tools.js');
const pages = await load('road-pages.js');
const lib = await load('road-lib.js');

const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-roads-dist-'));
build({ projectRoot: root, outDir, origin: ORIGIN, roadsDir });
test.after(() => {
  fs.rmSync(compiledDir, { recursive: true, force: true });
  fs.rmSync(outDir, { recursive: true, force: true });
});

const read = (rel) => fs.readFileSync(path.join(outDir, rel), 'utf8');
const page = (route) => read(path.join(route, 'index.html'));
const strings = (html) => JSON.parse(html.match(/<script type="application\/json" id="road-i18n">([\s\S]*?)<\/script>/)[1]);

/** Copies the fixture, changes one file and returns the directory. */
function changed(t, file, mutate) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-roads-data-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.cpSync(roadsDir, dir, { recursive: true });
  const target = path.join(dir, file);
  const data = JSON.parse(fs.readFileSync(target, 'utf8'));
  mutate(data);
  fs.writeFileSync(target, JSON.stringify(data));
  return dir;
}

test('the script of the search loads only on the pages that have a search', () => {
  const routes = fs.readdirSync(outDir, { recursive: true, encoding: 'utf8' }).filter((file) => file.endsWith('index.html')).map((file) => read(file))
    .filter((html) => html.includes('data-road-page'));
  const loads = (html) => /\/assets\/road-pages\.[a-f0-9]{8}\.js/.test(html);
  assert.ok(routes.some(loads) && routes.some((html) => !loads(html)));
  for (const html of routes) {
    const title = html.match(/<title>([^<]*)/)[1];
    assert.equal(loads(html), html.includes('data-road-search'), title);
    assert.equal(html.includes('id="road-i18n"'), loads(html), title);
  }
});

test('the snapshot loads by state and road, and a charge without a reference keeps its state', () => {
  const data = loadRoadData(roadsDir);
  assert.deepEqual(data.states.map(({ uf }) => uf), ['PR', 'SP']);
  assert.equal(data.states.flatMap(({ tolls }) => tolls).length, data.tolls.tolls.length);
  assert.equal(data.withoutState, 0);
  assert.equal(data.states[0].roads.at(-1).road, null, 'roads without a reference come last');
  assert.ok(data.roads.every(({ road, ufs }) => road && ufs.length > 0));
  assert.deepEqual(data.roads.find(({ road }) => road === 'BR-116').ufs, ['PR', 'SP']);
});

test('a toll without an identified state stays in the search and in the open data', (t) => {
  const dir = changed(t, 'tolls.json', (data) => { data.tolls[0].uf = null; });
  const data = loadRoadData(dir);
  assert.equal(data.withoutState, 1);
  assert.equal(data.states.flatMap(({ tolls }) => tolls).length, data.tolls.tolls.length - 1);
  assert.equal(searchIndexes(data)['road-tolls.json'].length, data.tolls.tolls.length);
  assert.equal(tollsCsv(data).trim().split('\n').length, data.tolls.tolls.length + 1);
});

test('brands in capitals are shown with the name the brand uses', () => {
  const shown = { BAIC: 'BAIC', 'CAOA CHANGAN': 'CAOA Changan', FIAT: 'Fiat', VW: 'Volkswagen', 'MERCEDES-BENZ': 'Mercedes-Benz', 'LAND ROVER': 'Land Rover', 'CAOA CHERY': 'CAOA Chery', BYD: 'BYD', CITROEN: 'Citroën', Aurora: 'Aurora' };
  for (const [printed, name] of Object.entries(shown)) assert.equal(brandName(printed), name);
});

test('a version that already names the model is not repeated', () => {
  assert.equal(carName({ model: 'GOLF', version: 'GOLF GTI' }), 'GOLF GTI');
  assert.equal(carName({ model: 'e-JS1', version: 'e-JS1 EXT' }), 'e-JS1 EXT');
  assert.equal(carName({ model: 'ONIX', version: 'LT' }), 'ONIX LT');
  assert.equal(carName({ model: 'TAOS', version: '' }), 'TAOS');
  const [row] = searchIndexes(loadRoadData(roadsDir))['road-vehicles.json'];
  const [first, ethanol] = [pages.vehicleCells(row, strings(page('consumo-de-carros'))), row[4]];
  assert.equal(first[0].text, `${row[0]} ${row[1]}`);
  assert.equal(first[0].href, '/consumo-de-carros/aurora/');
  assert.ok(ethanol === null || Number.isInteger(ethanol));
});

test('a broken snapshot stops the build and names the problem', (t) => {
  const cases = [
    ['tolls.json', (d) => { d.tolls[0].car = 18.4; }, /osm-1: car must be integer centavos/],
    ['tolls.json', (d) => { d.tolls[0].moto = -1; }, /osm-1: moto must be integer centavos/],
    ['tolls.json', (d) => { d.tolls[1].id = d.tolls[0].id; }, /duplicate id osm-1/],
    ['tolls.json', (d) => { d.tolls[0].price_source = null; }, /osm-1: an official price needs its source/],
    ['tolls.json', (d) => { d.tolls[0].uf = 'XX'; }, /osm-1: invalid uf/],
    ['tolls.json', (d) => { d.license = 'CC0-1.0'; }, /tolls\.license must be ODbL-1\.0/],
    ['tolls.json', (d) => { d.attribution = ''; }, /tolls\.attribution is required/],
    ['tolls.json', (d) => { d.format = 'other'; }, /format must be abastevo\.road-tolls-v1/],
    ['operators.json', (d) => { d.operators[0].payment_url = 'http://example.com/'; }, /payment_url must be an https URL/],
    ['operators.json', (d) => { d.operators[0].site = 'https://example.com/"onclick="x'; }, /site must be an https URL/],
    ['vehicles.json', (d) => { d.vehicles[0].ethanol_city = 9.3; }, /a-1: ethanol_city must be tenths/],
    ['vehicles.json', (d) => { d.vehicles[0].category = ''; }, /a-1: missing category/],
    ['energy.json', (d) => { d.distributors[0].kwh_e4 = 0; }, /d-1: needs a name and a tariff/],
    ['motor-oils.json', (d) => { d.brands[0].nonconforming = 99; }, /Óleo Zeta: invalid counts/],
    ['freight-floor.json', (d) => { d.tables.pop(); }, /freight\.tables must be A, B, C and D/],
    ['freight-floor.json', (d) => { d.tables[0].rows[0].axles[5].ccd_e4 = null; }, /GENERAL: invalid cell 5/],
  ];
  for (const [file, mutate, pattern] of cases) {
    const dir = changed(t, file, mutate);
    assert.throws(() => loadRoadData(dir), (err) => err instanceof RoadDataError && pattern.test(err.message), String(pattern));
  }
  assert.throws(() => loadRoadData(path.join(roadsDir, 'missing')), /tolls\.json: ENOENT/);
});

test('toll pages tell zero, unknown, unconfirmed and by-distance prices apart, and escape names', () => {
  const html = page('pedagios/sp') + page('pedagios/pr');
  const row = (name) => html.match(new RegExp(`<tr[^>]*>(?:(?!</tr>)[\\s\\S])*${name}[\\s\\S]*?</tr>`))?.[0];
  assert.match(row('Praça Norte'), /R\$ 18,40[\s\S]*R\$ 9,20[\s\S]*Tabela oficial \(ANTT\)/);
  assert.match(row('Praça Sul'), /R\$ 4,30[\s\S]*Não paga/, 'a published zero is free');
  assert.match(row('Praça do Litoral'), /R\$ 18,00/, 'the weekend price is shown apart');
  assert.match(row('Pórtico da Serra'), /R\$ 5,60[\s\S]*Não publicado[\s\S]*OpenStreetMap/, 'null is not published, never zero');
  assert.match(row('Pórtico por trecho'), /Cobrado pela distância percorrida/);
  assert.doesNotMatch(row('Pórtico por trecho'), /R\$/);
  assert.match(html, /Praça &lt;Oeste&gt; &amp; Cia/);
  assert.doesNotMatch(html, /<Oeste>/);
  assert.match(page('pedagios/pr'), /Outras vias/);
  assert.match(page('pedagios/pr'), /Pontos de cobrança: 3\. Rodovias: 2\./, 'a road without a reference is not counted as a road');
});

test('every data page names its source and date, and makes no promise', () => {
  const routes = ['pedagios', 'pedagios/sp', 'free-flow', 'telefones-das-rodovias', 'consumo-de-carros', 'consumo-de-carros/aurora', 'tarifa-de-energia', 'oleo-de-motor', 'piso-minimo-de-frete'];
  for (const route of routes) {
    const html = page(route);
    const source = html.match(/<section class="road-source">[\s\S]*?<\/section>/)?.[0];
    assert.ok(source, `${route} has its source block`);
    assert.match(source, /20\d\d/, `${route} dates its source`);
    assert.match(source, /não representa/, `${route} says it is independent`);
    assert.doesNotMatch(html, /preço de hoje|tempo real|menor preço garantido/i, `${route} makes no promise`);
    assert.doesNotMatch(html, /<script(?![^>]*(?:src=|application\/(?:ld\+)?json))[^>]*>/, `${route} has no inline script`);
  }
});

test('B-BR-LH12-06 values and details stay apart when the tags are removed, in every language', () => {
  const plain = (html) => html.replace(/<[^>]+>/g, '').replace(/\s+/g, ' ').trim();
  const cells = (route) => [...page(route).matchAll(/<t[hd]\b[^>]*>([\s\S]*?)<\/t[hd]>/g)].map((match) => plain(match[1]));
  for (const [route, freight, weekend] of [
    ['', '6,8284 R$ por km; carga e descarga: R$ 657,56', 'Fim de semana'],
    ['en/', '6.8284 R$ per km; loading and unloading: R$ 657.56', 'Weekend'],
    ['es/', '6,8284 R$ por km; carga y descarga: R$ 657,56', 'Fin de semana'],
  ]) {
    const routes = { '': ['piso-minimo-de-frete', 'pedagios'], 'en/': ['en/minimum-freight-rates', 'en/tolls'], 'es/': ['es/piso-minimo-de-flete', 'es/peajes'] }[route];
    assert.ok(cells(routes[0]).includes(freight), `${routes[0]} names both values of a cell`);
    const tolls = cells(`${routes[1]}/sp`);
    assert.ok(tolls.includes('Praça Norte · Exemplo Rodovias'), `${routes[1]} splits plaza and operator`);
    assert.ok(tolls.some((cell) => cell.includes(` · ${weekend}: R$ `)), `${routes[1]} splits the weekend price`);
    assert.ok(tolls.some((cell) => /\(ANTT\) · [\d/-]{10}$/.test(cell)), `${routes[1]} splits status and date`);
  }
  // Every detail line of every road page, so a new one cannot come back joined.
  let details = 0;
  for (const file of fs.readdirSync(outDir, { recursive: true }).filter((name) => name.endsWith('index.html'))) {
    const html = read(file).match(/<article class="road-doc"[\s\S]*?<\/article>/)?.[0];
    if (!html) continue;
    for (const match of html.matchAll(/([\s\S]{0,240})<small>([\s\S]*?)<\/small>/g)) {
      details += 1;
      assert.match(match[1].replace(/<[^>]+>/g, ''), /(?: ·|R\$) $/, `${file}: ${plain(match[0]).slice(-80)}`);
      assert.notEqual(plain(match[2]), '', `${file}: an empty detail leaves no separator behind`);
    }
  }
  assert.ok(details > 40);
  assert.match(fs.readFileSync(path.join(root, 'static/assets/roads.css'), 'utf8'), /\.road-scroll \{[^}]*position: relative/, 'the hidden text of a wide table never widens the page');
});

test('B-BR-LH12-07 a state page opens with the date and origin of its data and cites the sources of its parent', () => {
  const graph = (route) => JSON.parse(page(route).match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])['@graph'];
  for (const [hub, first] of [
    ['pedagios', 'Dados da ANTT e do OpenStreetMap, reunidos em 21 de dezembro de 2026.'],
    ['en/tolls', 'Data from ANTT and OpenStreetMap, gathered on December 21, 2026.'],
    ['es/peajes', 'Datos de la ANTT y de OpenStreetMap, reunidos el 21 de diciembre de 2026.'],
  ]) {
    const route = `${hub}/sp`;
    const html = page(route);
    assert.ok(html.match(/<header class="road-head">[\s\S]*?<\/header>/)[0].includes(first), `${route} dates its data before the tables`);
    assert.equal(html.match(/<section class="road-source">/g).length, 1, `${route} keeps one visible source block`);
    const own = graph(route).find((node) => node['@id'].endsWith('#webpage'));
    const parent = graph(hub).find((node) => node['@id'].endsWith('#webpage'));
    assert.equal(own.url, `${ORIGIN}/${route}/`);
    assert.deepEqual(own.citation.map((source) => source.url), ['https://dados.antt.gov.br/dataset/praca-de-pedagio', 'https://www.openstreetmap.org/copyright']);
    assert.deepEqual(own.citation, parent.citation);
    const dataset = graph(hub).find((node) => node['@type'] === 'Dataset');
    assert.deepEqual(dataset.variableMeasured.map(({ '@type': type, name, unitText }) => [type, name, unitText]), [
      ['PropertyValue', 'car', 'centavos de real'], ['PropertyValue', 'moto', 'centavos de real'], ['PropertyValue', 'axle', 'centavos de real'],
    ]);
    assert.match(dataset.license, /opendatacommons\.org\/licenses\/odbl/);
  }
});

test('B-BR-LH12-07 a state without data of ANTT credits only OpenStreetMap, in every language', (t) => {
  const dir = changed(t, 'tolls.json', (data) => {
    const [, , , mapped, , unpriced] = data.tolls;
    data.tolls.push(
      { ...mapped, id: 'osm-90', uf: 'BA', operator: 'Estadual Exemplo', operator_id: 'estadual-exemplo', price_status: 'UNCONFIRMED' },
      // No price, but the table of ANTT covers the concession: it is a source here.
      { ...unpriced, id: 'osm-91', uf: 'PA', car: null, moto: null, axle: null, price_source: null, price_date: null, price_status: 'UNKNOWN' },
      { ...unpriced, id: 'antt-exemplo-norte', uf: 'TO', operator: null, operator_id: null, price_source: null, price_date: null, price_status: 'UNKNOWN' },
      { ...mapped, id: 'osm-92', uf: 'PE', operator: null, operator_id: null },
    );
  });
  const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-roads-sources-'));
  t.after(() => fs.rmSync(out, { recursive: true, force: true }));
  build({ projectRoot: root, outDir: out, origin: ORIGIN, roadsDir: dir });
  for (const [hub, both, mapOnly] of [
    ['pedagios', 'Dados da ANTT e do OpenStreetMap, reunidos em 21 de dezembro de 2026.', 'Dados do OpenStreetMap, reunidos em 21 de dezembro de 2026.'],
    ['en/tolls', 'Data from ANTT and OpenStreetMap, gathered on December 21, 2026.', 'Data from OpenStreetMap, gathered on December 21, 2026.'],
    ['es/peajes', 'Datos de la ANTT y de OpenStreetMap, reunidos el 21 de diciembre de 2026.', 'Datos de OpenStreetMap, reunidos el 21 de diciembre de 2026.'],
  ]) {
    for (const [uf, antt] of [['sp', true], ['pa', true], ['to', true], ['ba', false], ['pe', false]]) {
      const route = `${hub}/${uf}`;
      const html = fs.readFileSync(path.join(out, route, 'index.html'), 'utf8');
      const head = html.match(/<header class="road-head">[\s\S]*?<\/header>/)[0];
      assert.ok(head.includes(antt ? both : mapOnly), `${route} opens with its own sources`);
      const [credit] = html.match(/<section class="road-source">[\s\S]*?<\/section>/)[0].match(/<p>[\s\S]*?<\/p>/);
      assert.equal(credit.includes('ANTT'), antt, `${route} source block`);
      assert.match(credit, /OpenStreetMap[\s\S]*2026|2026[\s\S]*OpenStreetMap/);
      const node = JSON.parse(html.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])['@graph'].find((entry) => entry['@id'].endsWith('#webpage'));
      assert.equal(node.citation.some(({ url }) => url.includes('antt.gov.br')), antt, `${route} citation`);
      assert.ok(node.citation.some(({ url }) => url === 'https://www.openstreetmap.org/copyright'), `${route} cites the map`);
    }
  }
});

test('B-BR-LH12-07 the date of a state page is the date of the tolls, not of the operators', (t) => {
  const dir = changed(t, 'operators.json', (data) => { data.generated_on = '2026-12-28'; });
  const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-roads-dates-'));
  t.after(() => fs.rmSync(out, { recursive: true, force: true }));
  build({ projectRoot: root, outDir: out, origin: ORIGIN, roadsDir: dir });
  const html = fs.readFileSync(path.join(out, 'pedagios/sp/index.html'), 'utf8');
  assert.match(html, /reunidos em 21 de dezembro de 2026/);
  assert.doesNotMatch(html, /28 de dezembro de 2026/);
});

test('free flow keeps the due date, the official channel and no payment form', () => {
  const html = page('free-flow');
  assert.match(html, /30 dias/);
  assert.match(html, /href="https:\/\/example\.com\/pagar"/);
  assert.doesNotMatch(html.match(/<main[\s\S]*<\/main>/)[0], /<form|placa do veículo/i);
});

test('motor oil rates need five samples and nothing is ranked', () => {
  const html = page('oleo-de-motor');
  assert.match(html, /Óleo Zeta[\s\S]*?5,0%/);
  assert.doesNotMatch(html.match(/<main[\s\S]*<\/main>/)[0], /Alfa Motor[\s\S]{0,400}25,0%/);
  assert.doesNotMatch(html, /melhor óleo|pior óleo|ranking/i);
});

test('the freight page prints the act and every cell of the tables', () => {
  const html = page('piso-minimo-de-frete');
  assert.match(html, /Portaria SUROC 22\/2026/);
  assert.match(html, /6,8284/);
  assert.match(html, /657,56/);
});

test('the toll base is downloadable under the ODbL with its attribution', () => {
  const raw = fs.readFileSync(path.join(roadsDir, 'tolls.json'), 'utf8');
  assert.equal(read('pedagios/dados/abastevo-pedagios.json'), raw, 'the reviewed file is published as it is');
  const csv = read('pedagios/dados/abastevo-pedagios.csv').trim().split('\n');
  assert.equal(csv.length, JSON.parse(raw).tolls.length + 1);
  assert.match(csv[0], /^id,name,kind,operator,road,uf,lat,lon,car,moto,axle,/);
  const licence = read('pedagios/dados/LICENCA.txt');
  assert.match(licence, /Open Database License \(ODbL\) 1\.0/);
  assert.ok(licence.includes(JSON.parse(raw).attribution));
  assert.match(licence, /https:\/\/www\.openstreetmap\.org\/copyright/);
  const html = page('pedagios');
  for (const file of ['abastevo-pedagios.json', 'abastevo-pedagios.csv', 'LICENCA.txt']) assert.ok(html.includes(`href="/pedagios/dados/${file}"`), file);
  assert.match(html, /"@type": ?"Dataset"/);
  assert.match(html, /opendatacommons\.org\/licenses\/odbl/);
  assert.match(tollsCsv({ tolls: { tolls: [{ id: 'x', name: 'A, "B"' }] } }), /\nx,"A, ""B""",/);
});

test('the fixture site passes every release check', () => {
  assert.doesNotThrow(() => checkDist({ projectRoot: root, distDir: outDir, origin: ORIGIN }));
});

const toll = (fields) => ({ name: 'T', kind: 'PLAZA', road: 'BR-116', uf: 'SP', car: 1000, moto: 500, axle: 900, price_status: 'OFFICIAL', by_distance: false, ...fields });

test('toll classes follow B-BR-ROAD-04', () => {
  const { tollCharge } = rules;
  assert.equal(tollCharge(toll(), 'MOTORCYCLE'), 500);
  assert.equal(tollCharge(toll(), 'CAR'), 1000);
  assert.equal(tollCharge(toll({ car: 430 }), 'CAR_TRAILER_3_AXLES'), 645);
  assert.equal(tollCharge(toll({ car: 435 }), 'CAR_TRAILER_3_AXLES'), 653, 'half a centavo rounds up');
  assert.equal(tollCharge(toll(), 'CAR_TRAILER_4_AXLES'), 2000);
  assert.equal(tollCharge(toll(), 'COMMERCIAL_2'), 1800);
  assert.equal(tollCharge(toll(), 'COMMERCIAL_9'), 8100);
  assert.equal(tollCharge(toll({ moto: 0 }), 'MOTORCYCLE'), 0);
  assert.equal(tollCharge(toll({ axle: null }), 'COMMERCIAL_5'), null);
  assert.equal(tollCharge(toll({ car_weekend: 1200 }), 'CAR', true), 1200);
  assert.equal(tollCharge(toll({ car_weekend: null }), 'CAR', true), 1000);
  for (const vehicle of ['COMMERCIAL_1', 'COMMERCIAL_10', 'BICYCLE', '']) assert.equal(tollCharge(toll(), vehicle), null, vehicle);
});

test('a sum never hides what is unknown, unconfirmed or charged by distance', () => {
  const summary = rules.summarizeTolls([
    toll({ car_weekend: 1200 }),
    toll({ car: 0 }),
    toll({ car: null }),
    toll({ price_status: 'UNCONFIRMED' }),
    toll({ kind: 'FREE_FLOW', by_distance: true, car: 700 }),
  ], 'CAR');
  assert.deepEqual(summary, { total: 2000, weekend: 2200, priced: 3, unknown: 1, unconfirmed: 1, byDistance: 1, freeFlow: 1 });
});

test('the freight floor matches the worked example of the contract', () => {
  const data = JSON.parse(read(path.join('assets', fs.readdirSync(path.join(outDir, 'assets')).find((name) => /^road-freight\.[a-f0-9]+\.json$/.test(name)))));
  const input = { distanceKm: 408, axles: 5, cargo: 'GENERAL', combination: true, highPerformance: false, emptyReturn: false };
  const { freightFloor } = rules;
  const quote = freightFloor(data, input);
  assert.deepEqual([quote.table, quote.displacement, quote.loading, quote.empty_return, quote.floor], ['A', 278599, 65756, 0, 344355]);
  const back = freightFloor(data, { ...input, emptyReturn: true });
  assert.equal(back.empty_return, 256311, '92% of the return, rounded half up');
  assert.equal(back.floor, 600666);
  assert.equal(freightFloor(data, { ...input, combination: false }).table, 'B');
  assert.equal(freightFloor(data, { ...input, highPerformance: true }).table, 'C');
  assert.equal(freightFloor(data, { ...input, combination: false, highPerformance: true }).table, 'D');
  assert.equal(freightFloor(data, { ...input, axles: 8 }).axles_used, 7, 'the next lower column');
  assert.equal(freightFloor(data, { ...input, axles: 2, cargo: 'PRESSURIZED_BULK' }).axles_used, 5, 'the next higher when there is none');
  assert.equal(freightFloor(data, { ...input, cargo: 'LIQUID_BULK' }), null, 'a missing row is never guessed');
});

test('the freight request carries the route and the cargo, never the diesel values', () => {
  const input = { from: '4106902', to: '3550308', axles: 6, cargo: 'GENERAL', combination: true, highPerformance: false, emptyReturn: true, dieselPriceMilli: 6190, dieselKmLTenths: 22 };
  assert.equal(rules.freightQuery(input), 'from=4106902&to=3550308&axles=6&cargo=GENERAL&combination=true&high_performance=false&empty_return=true');
  assert.equal(rules.freightQuery({ ...input, from: undefined, to: undefined, distanceKm: 408 }), 'distance_km=408&axles=6&cargo=GENERAL&combination=true&high_performance=false&empty_return=true');
  assert.equal(rules.dieselCost(408000, input), 114796, '408 km at 2.2 km/l and R$ 6,190');
  assert.equal(rules.dieselCost(408000, { ...input, dieselKmLTenths: undefined }), null);
});

test('a fractional distance is worked out from the published tables, not sent to the server', () => {
  const input = { distanceKm: 120.5, axles: 5, cargo: 'GENERAL', combination: true, highPerformance: false, emptyReturn: false };
  assert.equal(rules.serverReads(input), false);
  assert.equal(rules.serverReads({ ...input, distanceKm: 408 }), true);
  assert.equal(rules.serverReads({ ...input, distanceKm: undefined, from: '4106902', to: '3550308' }), true);
  const data = { act: 'A', effective_from: '2026-09-30', tables: { A: { GENERAL: { 5: [68284, 65756] } } } };
  assert.deepEqual([rules.freightFloor(data, input).distance_m, rules.freightFloor(data, input).displacement], [120500, 82282]);
  assert.equal(rules.freightFloor(data, { ...input, distanceKm: 0.0001 }).distance_m, 1, 'a price per kilometre always has a distance');
});

test('the toll of the empty return says how many tolls it leaves out', () => {
  const say = (key, vars) => `${key} ${vars.value ?? vars.count}`;
  const notes = (data) => rules.returnNotes(data, ',', say).map((note) => note.replace(/\s/g, ' '));
  assert.deepEqual(notes({ toll_return: 7200, toll_return_unknown: 0 }), ['returnTolls R$ 72,00']);
  assert.deepEqual(notes({ toll_return: 7200, toll_return_unknown: 1 }), ['returnTolls R$ 72,00', 'returnUnknownOne 1']);
  assert.deepEqual(notes({ toll_return: 0, toll_return_unknown: 2 }), ['returnUnknownMany 2']);
  assert.deepEqual(notes({ toll_return: null, toll_return_unknown: null }), []);
});

test('searches ignore accents and case, and cells keep unknown apart from zero', () => {
  const rows = [['Praça São João', 1, 'Exemplo', 'BR-116', 'SP', 0, null, 900, 1, 0], ['Sem estado', 0, '', 'BR-101', '', 500, 250, 500, 0, 0], ['Por trecho', 1, '', '', 'RJ', null, null, null, 3, 1]];
  const textOf = (row) => row.slice(0, 5).join(' ');
  assert.deepEqual(pages.searchRows(rows, 'SAO joao', textOf).map(([name]) => name), ['Praça São João']);
  assert.deepEqual(pages.searchRows(rows, '   ', textOf), []);
  assert.deepEqual(pages.searchRows(rows, 'br-116 rj', textOf), []);
  const words = strings(page('pedagios'));
  const [free, noState, distance] = rows.map((row) => pages.tollCells(row, words));
  assert.deepEqual(free.slice(1), ['Não paga', 'Não publicado', 'R$ 9,00', words.status.COMMUNITY]);
  assert.equal(noState[0].detail, 'BR-101');
  assert.deepEqual(distance.slice(1), ['—', '—', '—', words.status.BY_DISTANCE]);
  assert.equal(pages.oilCells(['X', 'Y', 4, 1, 2026], strings(page('oleo-de-motor')))[3], strings(page('oleo-de-motor')).fewSamples);
});

test('city suggestions put the exact name before longer ones', () => {
  const options = ['São Paulo das Missões', 'São Paulo', 'Campo de São Paulo'].map((label) => ({ label, text: lib.plain(label) }));
  assert.deepEqual(lib.matchOptions(options, 'sao pau').map(({ label }) => label), ['São Paulo', 'São Paulo das Missões', 'Campo de São Paulo']);
  assert.deepEqual(lib.matchOptions(options, ''), []);
});

test('consumption break-even uses the car itself and needs both fuels', () => {
  assert.ok(Math.abs(ethanolParity({ ethanol_city: 93, gasoline_city: 134 }, 'city') - 93 / 134) < 1e-12);
  assert.equal(ethanolParity({ ethanol_city: null, gasoline_city: 134 }, 'city'), null);
  const html = page('consumo-de-carros/aurora');
  assert.match(html, /9,3[\s\S]*13,4/);
  assert.match(html, /69,4%/);
});

test('the freight calculator works in three languages with the same controls', () => {
  for (const route of ['ferramentas/calculadora-de-frete', 'en/tools/freight-cost-calculator', 'es/herramientas/calculadora-de-flete']) {
    const html = page(route);
    const form = html.match(/<form[^>]*data-road-freight[\s\S]*?<\/form>/)?.[0];
    assert.ok(form, `${route} has the form`);
    for (const name of FREIGHT_FIELDS) assert.match(form, new RegExp(`name="${name}"`), `${route}: ${name}`);
    for (const [, id] of form.matchAll(/<(?:input|select)[^>]* id="([^"]+)"/g)) assert.match(html, new RegExp(`<label[^>]*for="${id}"`), `${route}: ${id} has a label`);
    assert.match(html, /data-tool-fallback>/, `${route} explains itself without JavaScript`);
    assert.match(html, /\/assets\/road-tools\.[a-f0-9]+\.js/);
  }
});

test('the site reads /v1/road-costs from its own origin and keeps nothing', () => {
  const source = ['road-lib.ts', 'road-pages.ts', 'road-tools.ts'].map((name) => fs.readFileSync(path.join(root, 'src', name), 'utf8')).join('\n');
  assert.doesNotMatch(source, /https?:\/\//);
  assert.doesNotMatch(source, /localStorage|sessionStorage|document\.cookie|innerHTML|geolocation/);
  assert.match(source, /\/v1\/road-costs\/trip/);
  assert.match(source, /\/v1\/road-costs\/freight/);
});

test('ANEEL changes only the flag month at midnight in Brasilia', (t) => {
  const dir = changed(t, 'energy.json', (energy) => {
    energy.flag = { month: '2026-12', name: 'Verde', surcharge_e4: 0 };
  });
  const next = { month: '2027-01', name: 'Verde', surcharge_e4: 0 };
  const body = JSON.stringify(next);
  const sha256 = createHash('sha256').update(body).digest('hex');
  fs.writeFileSync(path.join(dir, 'manifest.json'), JSON.stringify({ files: { 'energy-next.json': { sha256 } } }));
  fs.writeFileSync(path.join(dir, 'energy-next.json'), body);
  const dec = loadRoadData(dir, new Date('2027-01-01T02:59:59Z'));
  const jan = loadRoadData(dir, new Date('2027-01-01T03:00:00Z'));
  assert.equal(dec.energy.flag.month, '2026-12');
  assert.deepEqual(jan.energy.flag, next);
  assert.deepEqual(jan.energy.distributors, dec.energy.distributors);
  assert.deepEqual(JSON.parse(jan.raw.energy), jan.energy);
  fs.appendFileSync(path.join(dir, 'energy-next.json'), ' ');
  assert.throws(() => loadRoadData(dir), /digest mismatch/);
});

test('the checked-in energy snapshot covers the announced January flag or a later month', () => {
  const dir = path.join(root, '..', 'backend/internal/modules/roadcost/snapshot');
  const base = JSON.parse(fs.readFileSync(path.join(dir, 'energy.json'), 'utf8'));
  const before = loadRoadData(dir, new Date('2027-01-01T02:59:59Z'));
  assert.deepEqual(before.energy.flag, base.flag);
  if (base.flag.month === '2026-12') {
    assert.deepEqual(base.flag, { month: '2026-12', name: 'Verde', surcharge_e4: 0 });
  }
  const { energy } = loadRoadData(dir, new Date('2027-01-01T03:00:00Z'));
  assert.match(energy.flag.month, /^\d{4}-(0[1-9]|1[0-2])$/);
  assert.equal(energy.flag.month, base.flag.month > '2027-01' ? base.flag.month : '2027-01');
  if (energy.flag.month === '2027-01') {
    assert.deepEqual(energy.flag, { month: '2027-01', name: 'Verde', surcharge_e4: 0 });
  }
  assert.deepEqual(energy.distributors, base.distributors);
});

const settle = () => new Promise(resolve => setImmediate(resolve));

function roadElement() {
  return Object.assign(new EventTarget(), {
    children: [], append(...items) { this.children.push(...items); }, replaceChildren(...items) { this.children = items; },
    setAttribute() {}, removeAttribute() {},
  });
}

function mountCalculator(kind, fields, combos = []) {
  const doc = {
    getElementById: () => ({ textContent: JSON.stringify({ decimal: ',', data: {}, tools: { trip: { loading: 'Loading' } } }) }),
    createElement: roadElement,
    querySelectorAll: selector => selector === `form[data-road-${kind}]` ? [form] : [],
  };
  const result = roadElement(), button = roadElement();
  const target = { elements: { namedItem: name => fields[name] } };
  const panel = { querySelector: selector => selector === '[data-tool-result]' ? result : selector.startsWith('form') ? target : null };
  const form = Object.assign(roadElement(), target, {
    ownerDocument: doc, closest: () => panel,
    querySelector: selector => selector.startsWith('button') ? button : selector === '[data-road-result]' ? result : null,
    querySelectorAll: selector => selector === '[data-road-combo]' ? combos : [],
  });
  rules.setupRoadTools(doc);
  return { form, result, button };
}

test('B-BR-ROAD-06 freight only shares identical pending reads and uses the latest local toll', async t => {
  const calls = [];
  t.mock.method(globalThis, 'fetch', url => new Promise(reply => calls.push({ url, reply })));
  const fields = Object.fromEntries(Object.entries({
    trajeto: 'km', distancia_km: '408', pedagio_km: '10', carga: 'GENERAL', eixos: '5',
    diesel_preco: '6,19', diesel_consumo: '2,2', so_cavalo: '', alto_desempenho: '', retorno_vazio: '',
  }).map(([name, value]) => [name, { value, checked: false, selectedOptions: [] }]));
  const { form, result, button } = mountCalculator('freight', fields);
  const submit = () => form.dispatchEvent(new Event('submit'));
  submit();
  fields.pedagio_km.value = '20';
  form.dispatchEvent(new Event('input'));
  submit();
  assert.equal(calls.length, 1);
  assert.equal(calls[0].url, '/v1/road-costs/freight?distance_km=408&axles=5&cargo=GENERAL&combination=true&high_performance=false&empty_return=false');
  const quote = { floor: 344355, loading: 65756, displacement: 278599, distance_m: 408000, effective_from: '2026-09-30' };
  calls[0].reply(Response.json(quote));
  await settle();
  assert.equal(result.children[1].textContent, lib.moneyText(346355, ','));
  assert.equal(button.disabled, false);
  submit();
  fields.eixos.value = '6';
  form.dispatchEvent(new Event('change'));
  submit();
  assert.equal(calls.length, 3);
  assert.equal(calls[1].url, calls[0].url);
  assert.match(calls[2].url, /axles=6/);
  calls[2].reply(new Response(null, { status: 422 }));
  await settle();
  assert.equal(button.disabled, false);
  submit();
  assert.equal(calls.length, 4, 'retry after a refused request');
  calls[3].reply(Response.json({ ...quote, floor: 400000 }));
  await settle();
  calls[1].reply(Response.json(quote));
  await settle();
  assert.equal(result.children[1].textContent, lib.moneyText(402000, ','), 'late results are ignored');
});

test('B-BR-ROAD-11 search prepares public rows once and renders only the latest pending input', async t => {
  let attempts = 0, preparations = 0, paints = 0;
  const row = ['Óleo', 'Example', 20, 1, 2026];
  Object.defineProperty(row, 0, { get() { preparations++; return 'Óleo'; } });
  t.mock.method(globalThis, 'fetch', async () => ++attempts === 1
    ? new Response(null, { status: 503 })
    : { ok: true, json: () => [row] });
  const input = roadElement(), status = roadElement(), empty = roadElement();
  const elements = { input, '[data-road-status]': status, '[data-road-empty]': empty, '[data-road-results]': { replaceChildren() { paints++; } } };
  const root = { dataset: { roadSearch: 'oils' }, querySelector: selector => elements[selector] };
  pages.setupRoadPage({
    getElementById: () => ({ textContent: JSON.stringify({ decimal: ',', data: { oils: '/test-oils.json' }, search: { failed: 'Failed' } }) }),
    querySelector: () => ({ querySelectorAll: () => [root] }),
  });
  const type = value => { input.value = value; input.dispatchEvent(new Event('input')); };
  type('x');
  await settle();
  assert.equal(status.textContent, 'Failed');
  type('o');
  type('xyz');
  await settle();
  assert.equal(empty.hidden, false);
  assert.equal(paints, 2, 'one failure then only the current result');
  type('zz');
  await settle();
  type('');
  await settle();
  assert.equal(empty.hidden, true);
  assert.equal(preparations, 1, 'public label prepared only once across keystrokes');
  assert.equal(attempts, 2);
});

test('B-BR-ROAD-07 the car picker prepares only complete versions once and retries after failed focus', async t => {
  let attempts = 0, preparations = 0;
  const row = ['Ágil', 'Flex', '1.0', 'FLEX', 93, 110, 134, 150, 'agil'];
  const incomplete = [...row];
  incomplete[6] = null;
  Object.defineProperty(row, 4, { get() { preparations++; return 93; } });
  t.mock.method(globalThis, 'fetch', async () => ++attempts === 1
    ? new Response(null, { status: 503 })
    : { ok: true, json: () => [incomplete, row] });
  const input = roadElement(), list = roadElement();
  const ethanol = roadElement(), gasoline = roadElement(), range = roadElement(), split = roadElement();
  const form = Object.assign(roadElement(), {
    querySelector: selector => ({ '[name="consumo_etanol"]': ethanol, '[name="consumo_gasolina"]': gasoline })[selector],
  });
  const share = Object.assign(roadElement(), { querySelector: selector => ({ input: range, output: split })[selector] });
  const elements = {
    'input[role="combobox"]': input, '[role="listbox"]': list, select: roadElement(),
    '[data-road-result]': roadElement(), '[data-road-share]': share,
  };
  const picker = {
    closest: () => ({ querySelector: selector => selector.startsWith('form') ? form : null }),
    ownerDocument: { createElement: roadElement }, querySelector: selector => elements[selector],
  };
  rules.setupRoadTools({
    getElementById: () => ({ textContent: JSON.stringify({ decimal: ',', data: { vehicles: '/test-cars.json' } }) }),
    querySelectorAll: selector => selector === '[data-road-car]' ? [picker] : [],
  });
  input.dispatchEvent(new Event('focus'));
  await settle();
  for (const value of ['ag', 'agil', 'agil flex']) {
    input.value = value;
    input.dispatchEvent(new Event('input'));
    await settle();
    assert.deepEqual(list.children.map(option => option.textContent), ['Ágil Flex']);
  }
  assert.equal(attempts, 2);
  assert.equal(preparations, 1);

  // The cached choice still drives the mixed trip. Editing a field must detach it.
  elements.select.value = 'city';
  input.dispatchEvent(Object.assign(new Event('keydown'), { key: 'Enter' }));
  assert.deepEqual([ethanol.value, gasoline.value, share.hidden], ['9,3', '13,4', true]);
  elements.select.value = 'mixed';
  range.valueAsNumber = 50;
  elements.select.dispatchEvent(new Event('change'));
  assert.deepEqual([ethanol.value, gasoline.value, share.hidden], ['10,08', '14,15', false]);
  range.valueAsNumber = 0;
  range.dispatchEvent(new Event('input'));
  assert.deepEqual([ethanol.value, gasoline.value], ['11,00', '15,00']);
  ethanol.value = '8,7';
  ethanol.dispatchEvent(new Event('input'));
  assert.equal(input.value, '');
  assert.equal(share.hidden, true);
  assert.equal(ethanol.value, '8,7');
  assert.equal(attempts, 2);
});

test('B-BR-ROAD-03 city search prepares the list once and shares only the pending outbound leg', async t => {
  const calls = [];
  let catalogs = 0, preparations = 0;
  t.mock.method(globalThis, 'fetch', async url => {
    if (url !== '/v1/road-costs/cities') return new Promise(reply => calls.push({ url, reply }));
    if (++catalogs === 1) return new Response(null, { status: 503 });
    return { ok: true, json: () => ({ get cities() {
      preparations++;
      return [['4106902', 'Curitiba', 'PR'], ['3550308', 'São Paulo', 'SP']];
    } }) };
  });
  const combos = [roadElement(), roadElement()].map(input => {
    const list = roadElement();
    return { input, list, ownerDocument: { createElement: roadElement }, querySelector: selector => selector.startsWith('input') ? input : list };
  });
  const returning = roadElement();
  const fields = { veiculo: roadElement(), ida_e_volta: returning };
  const { form, button, result } = mountCalculator('trip', fields, combos);
  combos[0].input.dispatchEvent(new Event('focus'));
  await settle();
  for (const [index, name] of ['curitiba', 'sao paulo'].entries()) {
    const { input } = combos[index];
    for (let i = 1; i <= name.length; i++) {
      input.value = name.slice(0, i);
      input.dispatchEvent(new Event('input'));
      await settle();
    }
    input.dispatchEvent(Object.assign(new Event('keydown'), { key: 'Enter' }));
  }
  assert.equal(catalogs, 2, 'retry after failed prefetch');
  assert.equal(preparations, 1);
  form.dispatchEvent(new Event('submit'));
  returning.checked = true;
  returning.dispatchEvent(new Event('change'));
  assert.deepEqual(calls.map(one => one.url), [
    '/v1/road-costs/trip?from=4106902&to=3550308', '/v1/road-costs/trip?from=3550308&to=4106902',
  ]);
  for (const { reply } of calls) reply(new Response(null, { status: 404 }));
  await settle();
  assert.equal(button.disabled, false);

  await t.test('B-BR-ROAD-05 changing vehicle while a round trip loads cannot redraw the previous one-way trip', async t => {
    calls.length = 0;
    class Input extends EventTarget {}
    const original = globalThis.HTMLInputElement;
    globalThis.HTMLInputElement = Input;
    t.after(() => {
      if (original) globalThis.HTMLInputElement = original;
      else delete globalThis.HTMLInputElement;
    });
    fields.distancia = new Input();
    fields.pedagio = new Input();
    fields.veiculo.value = 'CAR';
    const oneWay = { distance_m: 408000, roads: [], tolls: [toll()] };
    returning.checked = false;
    returning.dispatchEvent(new Event('change'));
    calls[0].reply(Response.json(oneWay));
    await settle();
    assert.equal(fields.pedagio.value, '10,00');

    returning.checked = true;
    returning.dispatchEvent(new Event('change'));
    fields.pedagio.value = '12,50';
    fields.veiculo.value = 'MOTORCYCLE';
    fields.veiculo.dispatchEvent(new Event('change'));
    assert.equal(fields.pedagio.value, '12,50', 'no old toll overwrites the manual value');
    assert.equal(result.children[0].textContent, 'Loading');
    assert.equal(button.disabled, true);
    assert.equal(calls.length, 3, 'changing vehicle needs no extra fetch');
    calls[2].reply(Response.json({ ...oneWay, distance_m: 410000, tolls: [toll({ moto: 300 })] }));
    await settle();
    assert.equal(result.children[0].textContent, 'Loading');
    calls[1].reply(Response.json(oneWay));
    await settle();
    assert.equal(button.disabled, false);
    assert.equal(fields.distancia.value, '409');
    assert.equal(fields.pedagio.value, '8,00', 'both legs use the newly selected motorcycle');
    fields.veiculo.value = 'CAR';
    fields.veiculo.dispatchEvent(new Event('change'));
    assert.equal(fields.pedagio.value, '20,00', 'completed legs can still be repriced locally');
    assert.equal(calls.length, 3);
  });
});

test('mixed fuel economy adds litres over distance and preserves both endpoints', () => {
  assert.equal(rules.tripEconomy(8, 12, 100), 8);
  assert.equal(rules.tripEconomy(8, 12, 0), 12);
  assert.ok(Math.abs(rules.tripEconomy(8, 12, 50) - 9.6) < 1e-12);
  for (let share = 0; share <= 100; share++) {
    const litres = share / 8.9 + (100 - share) / 10.7;
    assert.ok(Math.abs(100 / rules.tripEconomy(8.9, 10.7, share) - litres) < 1e-12);
  }
});
