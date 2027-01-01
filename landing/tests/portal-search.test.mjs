import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');

const compiled = (() => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-search-'));
  execFileSync('tsc', ['--project', path.join(root, 'tsconfig.json'), '--outDir', tmpDir], {
    cwd: root,
    stdio: 'pipe',
  });
  const modPath = path.join(tmpDir, 'search.js');
  assert.ok(fs.existsSync(modPath), 'search.js must compile');
  return { tmpDir, modPath };
})();

test.after(() => {
  fs.rmSync(compiled.tmpDir, { recursive: true, force: true });
});

async function searchModule() {
  return import(pathToFileURL(compiled.modPath).href);
}

function station(overrides = {}) {
  return {
    i: '00000000-0000-4000-8000-000000000001',
    n: 'Posto Alfa',
    s: 'posto alfa',
    c: '04218406000104',
    m: '3550308',
    mn: 'São Paulo',
    u: 'SP',
    st: 'active',
    sl: 'Ativo (informado pela fonte)',
    p: { GASOLINE_REGULAR: 6199 },
    ...overrides,
  };
}

function shard(stations, overrides = {}) {
  return {
    schema: 'abastevo-search-v1',
    release: 'rel',
    uf: 'SP',
    count: stations.length,
    stations,
    ...overrides,
  };
}

test('normalizes accents, numeric and alphanumeric CNPJ', async () => {
  const { normalizeSearchText, normalizeCNPJQuery, formatCNPJ, isCNPJQuery } = await searchModule();
  assert.equal(normalizeSearchText('  São   Paulo  '), 'sao paulo');
  assert.equal(normalizeSearchText('Épsilon'), 'epsilon');
  assert.equal(normalizeCNPJQuery('04.218.406/0001-04'), '04218406000104');
  assert.equal(normalizeCNPJQuery('12.ABC.345/01DE-35'), '12ABC34501DE35');
  assert.equal(formatCNPJ('04218406000104'), '04.218.406/0001-04');
  assert.equal(isCNPJQuery('04.218.406/0001-04'), true);
  assert.equal(isCNPJQuery('12.ABC.345/01DE-35'), true);
  assert.equal(isCNPJQuery('Posto Alfa'), false);
});

test('findMatches handles duplicate names, accents, CNPJ, abuse and bounds', async () => {
  const { findMatches } = await searchModule();
  const rows = [
    station(),
    station({ i: '00000000-0000-4000-8000-000000000002', c: '11222333000181' }),
    station({ i: '00000000-0000-4000-8000-000000000003', n: 'Posto Épsilon', s: 'posto epsilon', c: '11444777000161', m: '3106200' }),
    station({ i: '00000000-0000-4000-8000-000000000004', n: 'Posto Alfa', s: 'posto alfa', c: '12ABC34501DE35' }),
  ];
  const data = shard(rows);
  assert.equal(findMatches(data, 'alfa').length, 3);
  assert.equal(findMatches(data, 'epsilon').length, 1);
  assert.equal(findMatches(data, '042184').length, 1);
  assert.equal(findMatches(data, '12.ABC.345/01DE-35').length, 1);
  assert.equal(findMatches(data, 'alfa', '3106200').length, 0);
  assert.equal(findMatches(data, 'alfa', '', 1).length, 1);
  assert.doesNotThrow(() => findMatches(data, '<script>alert(1)</script>'));
  assert.equal(findMatches(data, '<script>alert(1)</script>').length, 0);
  assert.doesNotThrow(() => findMatches(data, 'a'.repeat(500)));
  assert.ok(findMatches(data, 'a'.repeat(500)).length <= 50);
  assert.equal(findMatches(data, 'a').length, 0);
});

test('shard validation and loading are version-bound and regional-only', async () => {
  const { validateShard, loadShard } = await searchModule();
  const data = shard([station()]);
  assert.equal(validateShard(data, 'rel').release, 'rel');
  assert.throws(() => validateShard(data, 'other'), /shard-version/);
  assert.throws(() => validateShard({ ...data, schema: 'other' }, 'rel'), /shard-version/);
  const calls = [];
  const fetcher = async (url) => { calls.push(String(url)); return { ok: true, json: async () => data }; };
  const loaded = await loadShard('SP', 'rel', '/dados/busca/', fetcher);
  assert.equal(loaded.uf, 'SP');
  assert.deepEqual(calls, ['/dados/busca/rel/SP.json']);
  await assert.rejects(loadShard('BR', 'rel', '/dados/busca/', fetcher), /shard-uf/);
  await assert.rejects(loadShard('SP', 'other', '/dados/busca/', fetcher), /shard-version/);
  await assert.rejects(loadShard('SP', 'rel', '/dados/busca/', async () => ({ ok: false })), /shard-missing/);
});

const INDEX = {
  schema: 'abastevo-search-index-v1',
  release: 'rel',
  prefix_length: 3,
  stopwords: ['posto', 'auto', 'ltda', 'de'],
  fiscal: true,
  fuels: [{ code: 'GASOLINE_REGULAR', label: 'Gasolina comum', unit: 'L', count: 2 }],
  municipalities: [
    { m: '5107925', n: 'Sorriso', s: 'sorriso', u: 'MT', k: 26 },
    { m: '3550308', n: 'São Paulo', s: 'sao paulo', u: 'SP', k: 1525 },
    { m: '3549904', n: 'São José dos Campos', s: 'sao jose dos campos', u: 'SP', k: 120 },
  ],
};

test('prefix key selection skips stopwords and handles CNPJ', async () => {
  const { prefixKeyFor } = await searchModule();
  assert.equal(prefixKeyFor('Auto Posto Shell', INDEX), 'n-she');
  assert.equal(prefixKeyFor('AUTOPOSTOSHELL', INDEX), 'n-aut');
  assert.equal(prefixKeyFor('12ABC34501DE35', INDEX), 'c-12a');
  assert.equal(prefixKeyFor('posto ipiranga sao', INDEX), 'n-ipi');
  assert.equal(prefixKeyFor('posto de', INDEX), null);
  assert.equal(prefixKeyFor('sh', INDEX), null);
  assert.equal(prefixKeyFor('04.218.406/0001-04', INDEX), 'c-042');
  assert.equal(prefixKeyFor('042', INDEX), 'c-042');
  assert.equal(prefixKeyFor('Pôsto Ítalo', INDEX), 'n-ita');
});

test('place suggestions rank states and cities and respect a state scope', async () => {
  const { placeSuggestions } = await searchModule();
  const sao = placeSuggestions('são', INDEX.municipalities, null);
  assert.equal(sao[0].label, 'São Paulo (SP)');
  assert.equal(sao[0].scope.kind, 'uf');
  assert.deepEqual(sao.filter((s) => s.scope.kind === 'city').map((s) => s.label), ['São Paulo/SP', 'São José dos Campos/SP']);
  assert.equal(placeSuggestions('mt', INDEX.municipalities, null)[0].scope.uf, 'MT');
  const inMT = placeSuggestions('s', INDEX.municipalities, { kind: 'uf', uf: 'MT', label: 'Mato Grosso (MT)' });
  assert.deepEqual(inMT, []);
  const sorriso = placeSuggestions('sorr', INDEX.municipalities, { kind: 'uf', uf: 'MT', label: 'Mato Grosso (MT)' });
  assert.deepEqual(sorriso.map((s) => s.label), ['Sorriso/MT']);
});

test('initial price list skips text search and sorts a copy with deterministic ties', async () => {
  const { filterPrices } = await searchModule();
  const rows = [
    { i: 'c', n: 'Zeta', v: 5500, get ln() { throw new Error('unexpected search'); } },
    { i: 'b', n: 'Água', v: 5500 },
    { i: 'a', n: 'Água', v: 5500 },
  ];
  assert.deepEqual(filterPrices(rows, '', null, 'asc').map((r) => r.i), ['a', 'b', 'c']);
  assert.deepEqual(rows.map((r) => r.i), ['c', 'b', 'a']);
});

test('price filters sort cheapest or most expensive within a place', async () => {
  const { filterPrices, formatMilliBRL, formatDateBR } = await searchModule();
  const rows = [
    { i: 'a', n: 'Posto A', c: '04218406000104', m: '5107925', mn: 'Sorriso', u: 'MT', v: 6390, d: '2026-10-20' },
    { i: 'b', n: 'Posto B', m: '5107925', u: 'MT', v: 5990 },
    { i: 'c', n: 'Posto C', m: '3550308', u: 'SP', v: 5490 },
  ];
  assert.deepEqual(filterPrices(rows, '', null, 'asc').map((r) => r.i), ['c', 'b', 'a']);
  assert.deepEqual(filterPrices(rows, '', { kind: 'uf', uf: 'MT', label: '' }, 'desc').map((r) => r.i), ['a', 'b']);
  assert.deepEqual(filterPrices(rows, '042184', null, 'asc').map((r) => r.i), ['a']);
  assert.equal(formatMilliBRL(6390), 'R$ 6,390');
  assert.equal(formatMilliBRL(104990), 'R$ 104,990');
  assert.equal(formatMilliBRL(1234567), 'R$ 1.234,567');
  assert.equal(formatDateBR('2026-10-20'), '20/10/2026');
});

test('fiscal filter matches CNPJ, linked station name and place', async () => {
  const { filterFiscal } = await searchModule();
  const rows = [
    { r: '1'.repeat(24), c: '04218406000104', st: 'Pago', n: 'Posto Alfa', m: '5103403', u: 'MT' },
    { r: '2'.repeat(24), c: '11222333000181', st: 'Aguardando' },
  ];
  assert.deepEqual(filterFiscal(rows, '11.222', null).map((r) => r.st), ['Aguardando']);
  assert.deepEqual(filterFiscal(rows, 'alfa', null).map((r) => r.st), ['Pago']);
  assert.deepEqual(filterFiscal(rows, '', { kind: 'city', code: '5103403', uf: 'MT', label: '' }).length, 1);
});

test('search store validates paths, caches files and never builds a national URL', async () => {
  const { SearchStore } = await searchModule();
  const urls = [];
  const store = new SearchStore('/dados/busca/', 'rel', async (url) => {
    urls.push(String(url));
    if (String(url).endsWith('/indice.json')) return { ok: true, json: async () => INDEX };
    if (String(url).includes('/p/')) return { ok: false };
    return { ok: true, json: async () => ({ schema: 'abastevo-search-v1', release: 'rel', uf: 'MT', municipio: '5107925', count: 0, stations: [] }) };
  });
  await store.index();
  await store.index();
  assert.equal(urls.filter((u) => u.endsWith('indice.json')).length, 1);
  assert.equal((await store.prefix('n-zzz')).stations.length, 0);
  await assert.rejects(store.prefix('../x'), /shard-key/);
  await assert.rejects(store.city('12'), /shard-city/);
  await assert.rejects(store.prices('../all'), /shard-fuel/);
  assert.equal((await store.city('5107925')).municipio, '5107925');
  assert.throws(() => new SearchStore('/dados/busca/', '../x', async () => ({ ok: false })), /shard-release/);
  assert.ok(urls.every((u) => /^\/dados\/busca\/rel\/(indice\.json|p\/n-zzz\.json|m\/5107925\.json)$/.test(u)));
});

class FakeElement {
  constructor(tagName) {
    this.tagName = tagName;
    this.textContent = '';
    this.className = '';
    this.href = '';
    this.value = '';
    this.type = '';
    this.hidden = false;
    this.disabled = false;
    this.dataset = {};
    this.attributes = {};
    this.children = [];
    this.handlers = {};
    this.selectors = {};
  }
  append(...nodes) { this.children.push(...nodes); }
  replaceChildren(...nodes) { this.children = nodes; }
  setAttribute(name, value) { this.attributes[name] = String(value); }
  querySelector(selector) { return this.selectors[selector] || null; }
  addEventListener(type, handler) { (this.handlers[type] ||= []).push(handler); }
  focus() {}
  dispatch(type, event = {}) {
    for (const handler of this.handlers[type] || []) handler({ preventDefault() {}, ...event });
  }
}

function fakePage(rootSelector, parts) {
  const root = new FakeElement('section');
  root.dataset = { shardBase: '/dados/busca/', release: 'rel' };
  const elements = {};
  for (const [selector, tag] of Object.entries(parts)) {
    elements[selector] = new FakeElement(tag);
    root.selectors[selector] = elements[selector];
  }
  const doc = {
    querySelector: (selector) => (selector === rootSelector ? root : null),
    createElement: (tag) => new FakeElement(tag),
    addEventListener: () => {},
  };
  return { root, doc, el: elements };
}

const FINDER = {
  '[data-finder-input]': 'input',
  '[data-finder-suggestions]': 'ul',
  '[data-finder-scope]': 'div',
};

const wait = (ms = 30) => new Promise((resolve) => setTimeout(resolve, ms));

test('fiscal state and city selectors narrow the entire edition and clear incompatible cities', async () => {
  const { setupPortalSearch } = await searchModule();
  const { doc, el } = fakePage('[data-portal-fiscal]', {
    ...FINDER, '[data-fiscal-state]':'select', '[data-fiscal-city]':'select',
    '[data-fiscal-status]':'p', '[data-fiscal-results]':'ul', '[data-fiscal-clear]':'button',
  });
  const records = [
    {r:'1'.repeat(24),c:'04218406000104',st:'Pago',n:'Posto Alfa',ln:'Comercial Exemplo LTDA',m:'5107925',mn:'Sorriso',u:'MT'},
    {r:'2'.repeat(24),c:'11222333000181',st:'Pago',n:'Posto Beta',m:'3550308',mn:'São Paulo',u:'SP'},
    {r:'3'.repeat(24),c:'11444777000161',st:'Pago'},
  ];
  setupPortalSearch({document:doc,search:'',fetch:jsonFetch({
    '/dados/busca/rel/indice.json':INDEX,
    '/dados/busca/rel/fiscalizacao.json':{schema:'abastevo-search-fiscal-v1',release:'rel',count:3,records},
  },[])});
  await wait();
  el['[data-fiscal-state]'].value='MT';el['[data-fiscal-state]'].dispatch('change');await wait();
  el['[data-fiscal-city]'].value='5107925';el['[data-fiscal-city]'].dispatch('change');await wait();
  assert.equal(el['[data-fiscal-results]'].children.length,1);
  assert.match(el['[data-fiscal-status]'].textContent,/1 registro.*Sorriso/);
  el['[data-finder-input]'].value='comercial';el['[data-finder-input]'].dispatch('keydown',{key:'Enter'});await wait();
  assert.match(el['[data-fiscal-status]'].textContent,/1 registro/);
  el['[data-fiscal-state]'].value='SP';el['[data-fiscal-state]'].dispatch('change');await wait();
  assert.equal(el['[data-fiscal-city]'].value,'');
  assert.match(el['[data-fiscal-status]'].textContent,/0 registros/);
  el['[data-fiscal-clear]'].dispatch('click');await wait();
  assert.equal(el['[data-fiscal-state]'].value,'');
  assert.equal(el['[data-finder-input]'].value,'');
  assert.equal(el['[data-fiscal-results]'].children.length,3);
});

test('late fiscal response keeps the latest state and static URLs', async () => {
  const {setupPortalSearch}=await searchModule();
  const {doc,el}=fakePage('[data-portal-fiscal]',{...FINDER,'[data-fiscal-state]':'select','[data-fiscal-city]':'select','[data-fiscal-status]':'p','[data-fiscal-results]':'ul'});
  let release;
  const pending=new Promise(resolve=>{release=resolve;});
  const urls=[];
  setupPortalSearch({document:doc,search:'',fetch:async url=>{
    urls.push(String(url));
    if(String(url).endsWith('indice.json'))return {ok:true,json:async()=>INDEX};
    return {ok:true,json:async()=>pending};
  }});
  await wait();
  el['[data-fiscal-state]'].value='MT';el['[data-fiscal-state]'].dispatch('change');
  el['[data-fiscal-state]'].value='SP';el['[data-fiscal-state]'].dispatch('change');
  release({schema:'abastevo-search-fiscal-v1',release:'rel',count:2,records:[
    {r:'1'.repeat(24),c:'04218406000104',st:'Pago',n:'Posto MT',u:'MT'},
    {r:'2'.repeat(24),c:'11222333000181',st:'Pago',n:'Posto SP',u:'SP'},
  ]});
  await wait();
  assert.match(el['[data-fiscal-status]'].textContent,/1 registro.*São Paulo/);
  assert.equal(el['[data-fiscal-results]'].children[0].children[0].textContent,'Posto SP');
  assert.ok(urls.every(url=>/^\/dados\/busca\/rel\/(indice|fiscalizacao)\.json$/.test(url)));
});

function jsonFetch(map, urls) {
  return async (url) => {
    urls.push(String(url));
    const body = map[String(url)];
    return body ? { ok: true, json: async () => body } : { ok: false };
  };
}

test('consultar searches nationally by name without choosing a state', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-finder]', { ...FINDER, '[data-finder-status]': 'p', '[data-finder-results]': 'ul' });
  const urls = [];
  setupPortalSearch({
    document: page.doc,
    search: '',
    fetch: jsonFetch({
      '/dados/busca/rel/indice.json': INDEX,
      '/dados/busca/rel/p/n-she.json': { schema: 'abastevo-search-prefix-v1', release: 'rel', key: 'n-she', count: 2, stations: [
        station({ n: 'Auto Posto Shell Centro', s: 'auto posto shell centro', a: 'Rua Exemplo, 10 – Sorriso/MT', mn: 'Sorriso', u: 'MT' }),
        station({ i: '00000000-0000-4000-8000-000000000002', n: 'Shell Avenida', s: 'shell avenida', mn: 'Curitiba', u: 'PR' }),
      ] },
    }, urls),
  });
  page.el['[data-finder-input]'].value = 'shell cent';
  page.root.dispatch('submit');
  await wait();
  assert.deepEqual(urls, ['/dados/busca/rel/indice.json', '/dados/busca/rel/p/n-she.json']);
  const results = page.el['[data-finder-results]'].children;
  assert.equal(results.length, 1);
  assert.equal(results[0].children[0].textContent, 'Auto Posto Shell Centro');
  assert.match(results[0].children[1].textContent, /Rua Exemplo, 10 – Sorriso\/MT/);
  assert.match(page.el['[data-finder-status]'].textContent, /1 posto encontrado no Brasil/);
});

test('consultar applies the landing hand-off as a state scope', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-finder]', { ...FINDER, '[data-finder-status]': 'p', '[data-finder-results]': 'ul' });
  const urls = [];
  setupPortalSearch({
    document: page.doc,
    search: '?uf=SP&q=alfa',
    fetch: jsonFetch({ '/dados/busca/rel/SP.json': shard([station(), station({ i: '00000000-0000-4000-8000-000000000003', n: 'Posto Beta', s: 'posto beta' })]) }, urls),
  });
  await wait();
  assert.deepEqual(urls, ['/dados/busca/rel/SP.json']);
  assert.equal(page.el['[data-finder-input]'].value, 'alfa');
  assert.match(page.el['[data-finder-scope]'].children[0].textContent, /Estado: São Paulo \(SP\)/);
  assert.equal(page.el['[data-finder-results]'].children.length, 1);
  assert.match(page.el['[data-finder-results]'].children[0].children[1].textContent, /São Paulo, SP/);
});

test('prices explorer ranks one fuel and links each price to its station', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-prices]', {
    ...FINDER,
    '[data-prices-fuel]': 'select',
    '[data-prices-order]': 'select',
    '[data-prices-status]': 'p',
    '[data-prices-table]': 'table',
    '[data-prices-body]': 'tbody',
  });
  page.el['[data-prices-fuel]'].value = 'GASOLINE_REGULAR';
  page.el['[data-prices-order]'].value = 'desc';
  const urls = [];
  setupPortalSearch({
    document: page.doc,
    fetch: jsonFetch({ '/dados/busca/rel/precos/GASOLINE_REGULAR.json': {
      schema: 'abastevo-search-prices-v1', release: 'rel', fuel: 'GASOLINE_REGULAR', label: 'Gasolina comum', unit: 'L', count: 2,
      rows: [
        { i: '00000000-0000-4000-8000-000000000001', n: 'Barato', u: 'SP', mn: 'São Paulo', v: 5490, d: '2026-10-20' },
        { i: '00000000-0000-4000-8000-000000000002', n: 'Caro', u: 'MT', mn: 'Sorriso', v: 6990, d: '2026-10-21' },
      ],
    } }, urls),
  });
  await wait();
  const rows = page.el['[data-prices-body]'].children;
  assert.equal(rows.length, 2);
  assert.equal(rows[0].children[0].children[0].textContent, 'Caro');
  assert.equal(rows[0].children[0].children[0].href, '/postos/00000000-0000-4000-8000-000000000002/');
  assert.equal(rows[0].children[2].textContent, 'R$ 6,990');
  assert.equal(page.el['[data-prices-table]'].hidden, false);
  assert.match(page.el['[data-prices-status]'].textContent, /maior preço primeiro/);
});

test('localized explorers use published survey data with translated price controls and result states', async () => {
  const { setupPortalSearch } = await searchModule();
  for (const fixture of [
    { locale: 'en', label: 'Regular gasoline', status: /per liter in Brazil: 2 stations, highest price first/, price: 'R$ 6.99', date: 'Oct 21, 2026', state: 'State', remove: 'Remove filter', empty: /No prices/ },
    { locale: 'es', label: 'Gasolina regular', status: /por litro en Brasil: 2 estaciones, mayor precio primero/, price: 'R$ 6,99', date: '21/10/2026', state: 'Estado', remove: 'Quitar filtro', empty: /No se encontraron precios/ },
  ]) {
    const page = fakePage('[data-portal-prices]', {
      ...FINDER,
      '[data-prices-fuel]': 'select',
      '[data-prices-order]': 'select',
      '[data-prices-status]': 'p',
      '[data-prices-table]': 'table',
      '[data-prices-results]': 'div',
      '[data-prices-body]': 'tbody',
    });
    const messages = JSON.parse(fs.readFileSync(path.join(root, '../backend/internal/modules/enterpriseexport/portalgen/assets/messages', fixture.locale + '.json'), 'utf8')).messages;
    page.root.dataset.locale = fixture.locale;
    page.root.dataset.portalCopy = JSON.stringify(Object.fromEntries(Object.entries(messages)
      .filter(([key]) => key.startsWith('explorer.'))
      .map(([key, value]) => [key.split('.')[1], value])));
    page.el['[data-prices-fuel]'].value = 'GASOLINE_REGULAR';
    page.el['[data-prices-fuel]'].selectedOptions = { item: () => ({ dataset: { fuelLabel: fixture.label, fuelUnit: messages['unit.L'] } }) };
    page.el['[data-prices-order]'].value = 'desc';
    const urls = [];
    setupPortalSearch({
      document: page.doc,
      fetch: jsonFetch({
        '/dados/busca/rel/indice.json': INDEX,
        '/dados/busca/rel/precos/GASOLINE_REGULAR.json': {
          schema: 'abastevo-search-prices-v1', release: 'rel', fuel: 'GASOLINE_REGULAR', label: 'Gasolina comum', unit: 'L', count: 2,
          rows: [
            { i: '00000000-0000-4000-8000-000000000001', n: 'Posto Alfa', u: 'SP', mn: 'São Paulo', v: 5490, d: '2026-10-20' },
            { i: '00000000-0000-4000-8000-000000000002', n: 'Posto Beta', u: 'MT', mn: 'Sorriso', v: 6990, d: '2026-10-21', lowWeeks: 0 },
          ],
        },
      }, urls),
    });
    const status = page.el['[data-prices-status]'];
    assert.equal(status.textContent, messages['explorer.loading']);
    assert.equal(page.root.dataset.pricesState, 'loading');
    await wait();
    assert.match(status.textContent, fixture.status);
    assert.equal(page.root.dataset.pricesState, 'ready');
    assert.equal(page.el['[data-prices-results]'].tabIndex, 0);
    assert.ok(status.textContent.startsWith(fixture.label));
    assert.doesNotMatch(status.textContent, /Gasolina comum/);
    const firstRow = page.el['[data-prices-body]'].children[0];
    assert.equal(firstRow.children[0].children[0].href, '/postos/00000000-0000-4000-8000-000000000002/');
    const history = firstRow.children[0].children[1].children[0];
    assert.equal(history.href, '/postos/00000000-0000-4000-8000-000000000002/#anp-history');
    assert.equal(history.textContent, messages['explorer.frequency'].replace('{count}', '0'));
    assert.equal(firstRow.children[2].textContent, fixture.price);
    assert.equal(firstRow.children[3].textContent, fixture.date);

    const finder = page.el['[data-finder-input]'];
    finder.value = 'MT';
    finder.dispatch('input');
    await wait(150);
    const suggestions = page.el['[data-finder-suggestions]'];
    assert.ok(suggestions.children[0].children[1].textContent.includes(fixture.state));
    suggestions.children[0].dispatch('mousedown');
    await wait();
    assert.match(status.textContent, /Mato Grosso/);
    assert.equal(page.el['[data-finder-scope]'].children[1].textContent, fixture.remove);
    finder.value = 'Unmatched';
    finder.dispatch('keydown', { key: 'Enter' });
    await wait();
    assert.match(status.textContent, fixture.empty);
    assert.equal(page.el['[data-prices-table]'].hidden, true);
    assert.equal(page.root.dataset.pricesState, 'empty');
    assert.equal(page.el['[data-prices-results]'].tabIndex, -1);
    assert.ok(urls.every((url) => url.startsWith('/dados/busca/rel/')));
  }
});

test('failed price requests release the placeholder and leave the static summary accessible', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-prices]', {
    ...FINDER,
    '[data-prices-fuel]': 'select',
    '[data-prices-order]': 'select',
    '[data-prices-status]': 'p',
    '[data-prices-table]': 'table',
    '[data-prices-results]': 'div',
    '[data-prices-body]': 'tbody',
  });
  page.el['[data-prices-fuel]'].value = 'GASOLINE_REGULAR';
  setupPortalSearch({ document: page.doc, fetch: async () => { throw new Error('offline'); } });
  await wait();
  assert.equal(page.root.dataset.pricesState, 'empty');
  assert.equal(page.el['[data-prices-table]'].hidden, true);
  assert.equal(page.el['[data-prices-results]'].tabIndex, -1);
  assert.match(page.el['[data-prices-status]'].textContent, /indisponíveis/);
});

test('search asset is fingerprintable and contains no unsafe HTML injection', async () => {
  const result = build({ projectRoot: root, outDir: path.join(root, '.test-search-dist-' + Date.now()) });
  try {
    assert.match(result.fingerprintedSearch, /^search\.[a-f0-9]{8}\.js$/);
    const asset = fs.readFileSync(path.join(result.outDir, 'assets', result.fingerprintedSearch), 'utf8');
    const stable = fs.readFileSync(path.join(result.outDir, 'portal-search.js'), 'utf8');
    assert.equal(stable, asset, 'portal input must follow the signed landing release');
    assert.match(fs.readFileSync(path.join(result.outDir, '_headers'), 'utf8'), /\/portal-search\.js\n  Cache-Control: no-cache/);
    assert.match(asset, /textContent/);
    assert.doesNotMatch(asset, /innerHTML/);
    assert.doesNotMatch(asset, /\/v1\//);
    assert.doesNotMatch(asset, /eval\s*\(|new Function/);
  } finally {
    fs.rmSync(result.outDir, { recursive: true, force: true });
  }
});

test('compiled search never requests a national locator', async () => {
  const raw = fs.readFileSync(compiled.modPath, 'utf8');
  assert.match(raw, /dados\/busca/);
  assert.doesNotMatch(raw, /all\.json|nacional/i);
  assert.doesNotMatch(raw, /anp\.gov\.br\/api|api\.abastevo|\/v1\//);
});

test('multipart search reconstructs every family and rejects incomplete, foreign or corrupt files', async () => {
  const { createHash, webcrypto } = await import('node:crypto');
  if (!globalThis.crypto) globalThis.crypto = webcrypto;
  const { SearchStore, loadShard } = await searchModule();
  const cases = [
    ['SP.json', shard([station()]), 'stations', store => store.uf('SP')],
    ['m/3550308.json', shard([station()], { municipio:'3550308' }), 'stations', store => store.city('3550308')],
    ['p/n-alf.json', {schema:'abastevo-search-prefix-v1',release:'rel',key:'n-alf',count:1,stations:[station()]}, 'stations', store=>store.prefix('n-alf')],
    ['precos/GASOLINE_REGULAR.json', {schema:'abastevo-search-prices-v1',release:'rel',fuel:'GASOLINE_REGULAR',count:1,rows:[{i:'one',n:'Alfa',v:6199}]}, 'rows', store=>store.prices('GASOLINE_REGULAR')],
    ['fiscalizacao.json', {schema:'abastevo-search-fiscal-v1',release:'rel',count:1,records:[{r:'fine',c:'04218406000104',st:'official'}]}, 'records', store=>store.fiscal()],
    ['indice.json', {schema:'abastevo-search-index-v1',release:'rel',municipalities:[{m:'3550308',n:'São Paulo',s:'sao paulo',u:'SP',k:1}],fuels:[],stopwords:[],prefix_length:3,fiscal:true}, 'municipalities', store=>store.index()],
  ];
  for (const [file, original, array, load] of cases) {
    const header = {...original}; delete header[array];
    const body = JSON.stringify(original[array])+'\n';
    const descriptor={file:'parts/0123456789abcdef-000000.json',sha256:createHash('sha256').update(body).digest('hex'),rows:1};
    const envelope={schema:'abastevo-search-parts-v1',release:'rel',array,count:1,header,parts:[descriptor]};
    const seen=[];
    const fetcher=async(url,opts)=>{ seen.push(url);assert.equal(opts.credentials,'omit');return url.endsWith(file)?{ok:true,json:async()=>envelope}:{ok:true,text:async()=>body}; };
    assert.deepEqual(await load(new SearchStore('/dados/busca/','rel',fetcher)),original);
    assert.equal(seen[1], '/dados/busca/rel/'+file.slice(0,file.lastIndexOf('/')+1)+descriptor.file);
    for (const failure of ['missing','hash','count','duplicate','traversal','release','metadata','oversize']) {
      const changed=structuredClone(envelope);
      if(failure==='count') changed.parts[0].rows=2;
      if(failure==='duplicate') changed.parts.push({...descriptor});
      if(failure==='traversal') changed.parts[0].file='../SP.json';
      if(failure==='release') changed.release='foreign';
      if(failure==='metadata') changed.header.count=99;
      const failed=async url=>url.endsWith(file)?{ok:true,json:async()=>changed}:{ok:failure!=='missing',text:async()=>failure==='hash'?'[]':failure==='oversize'?' '.repeat(384*1024+1):body};
      await assert.rejects(load(new SearchStore('/dados/busca/','rel',failed)),/shard-parts|shard-part-missing/);
    }
    let broken=true;
    const retry=async url=>url.endsWith(file)?{ok:true,json:async()=>envelope}:{ok:!broken,text:async()=>body};
    const store=new SearchStore('/dados/busca/','rel',retry);
    await assert.rejects(load(store),/shard-part-missing/);broken=false;
    assert.deepEqual(await load(store),original,'failed downloads must not poison the cache');
    if(file==='SP.json') assert.deepEqual(await loadShard('SP','rel','/dados/busca/',fetcher),original);
  }
});

function localizedCopy(locale, prefix) {
  const { messages } = JSON.parse(fs.readFileSync(path.join(root, '../backend/internal/modules/enterpriseexport/portalgen/assets/messages', locale + '.json'), 'utf8'));
  return Object.fromEntries(Object.entries(messages).flatMap(([key, value]) => {
    if (key.startsWith(prefix + '.')) return [[key.slice(prefix.length + 1), value]];
    if (/^explorer\.(area|country|state|city|remove|station|stations)$/.test(key)) return [[key.split('.')[1], value]];
    return [];
  }));
}

test('localized station finder retains the signed search shard and links its language counterpart', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-finder]', {
    ...FINDER, '[data-finder-status]': 'p', '[data-finder-results]': 'ul',
  });
  Object.assign(page.root.dataset, {
    locale: 'en', portalCopy: JSON.stringify(localizedCopy('en', 'search.runtime')), stationPrefix: '/en/stations/',
  });
  const urls = [];
  const result = station();
  setupPortalSearch({ document: page.doc, search: '?uf=SP&q=alfa',
    fetch: jsonFetch({ '/dados/busca/rel/SP.json': shard([result]) }, urls),
  });
  await wait();
  assert.deepEqual(urls, ['/dados/busca/rel/SP.json']);
  assert.equal(page.el['[data-finder-scope]'].children[0].textContent, 'State: São Paulo (SP)');
  assert.equal(page.el['[data-finder-status]'].textContent, '1 station found in São Paulo (SP).');
  const first = page.el['[data-finder-results]'].children[0];
  assert.equal(first.children[0].href, '/en/stations/' + result.i + '/');
  // Without a price file the row still says how much the station has.
  assert.match(first.children[1].textContent, /1 fuel with a price/);
});

test('localized enforcement filters and results preserve published IDs and source status', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-fiscal]', {
    ...FINDER, '[data-fiscal-state]': 'select', '[data-fiscal-city]': 'select',
    '[data-fiscal-status]': 'p', '[data-fiscal-results]': 'ul',
  });
  Object.assign(page.root.dataset, {
    locale: 'es', portalCopy: JSON.stringify(localizedCopy('es', 'fiscal.runtime')), recordPrefix: '/es/fiscalizacion/registro/',
  });
  const record = { r: '1'.repeat(24), c: '04218406000104', st: 'Multa aplicada', n: 'Posto Alfa', m: '5107925', mn: 'Sorriso', u: 'MT' };
  const urls = [];
  setupPortalSearch({ document: page.doc,
    fetch: jsonFetch({
      '/dados/busca/rel/indice.json': INDEX,
      '/dados/busca/rel/fiscalizacao.json': { schema: 'abastevo-search-fiscal-v1', release: 'rel', count: 1, records: [record] },
    }, urls),
  });
  await wait();
  assert.equal(page.el['[data-fiscal-state]'].children[0].textContent, 'Todos los estados');
  assert.equal(page.el['[data-fiscal-city]'].children[0].textContent, 'Elige primero un estado');
  const first = page.el['[data-fiscal-results]'].children[0];
  assert.equal(first.children[0].href, '/es/fiscalizacion/registro/' + record.r + '/');
  assert.match(first.children[1].textContent, /Multa impuesta.*Multa aplicada/);
  page.el['[data-fiscal-state]'].value = 'SP';
  page.el['[data-fiscal-state]'].dispatch('change');
  await wait();
  assert.match(page.el['[data-fiscal-status]'].textContent, /^0 registros encontrados en São Paulo.*vínculos verificados/);
  assert.match(page.el['[data-fiscal-results]'].children[0].textContent, /No se encontraron registros/);
  assert.deepEqual(urls, ['/dados/busca/rel/indice.json', '/dados/busca/rel/fiscalizacao.json']);
});

test('consultar shows each price with its collection day, by price, five at a time', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-finder]', {
    ...FINDER, '[data-finder-status]': 'p', '[data-finder-results]': 'ul', '[data-finder-head]': 'div',
    '[data-finder-title]': 'span', '[data-finder-count]': 'span', '[data-finder-fuel]': 'select',
    '[data-finder-order]': 'select', '[data-finder-all]': 'button', '[data-finder-clear]': 'button',
  });
  page.el['[data-finder-fuel]'].value = 'GASOLINE_REGULAR';
  page.el['[data-finder-order]'].value = 'asc';
  const id = (n) => `00000000-0000-4000-8000-00000000000${n}`;
  const stations = [1, 2, 3, 4, 5, 6, 7].map((n) => station({ i: id(n), n: `Posto ${n}`, s: `posto ${n}` }));
  // Station 7 has no price for this fuel.
  const rows = [6290, 6190, 6390, 5990, 6490, 6249].map((v, i) => ({ i: id(i + 1), n: `Posto ${i + 1}`, v, d: '2026-12-14' }));
  rows[3].lowWeeks = 4;
  setupPortalSearch({ document: page.doc, search: '?uf=SP&q=posto', fetch: jsonFetch({
    '/dados/busca/rel/SP.json': shard(stations),
    '/dados/busca/rel/precos/GASOLINE_REGULAR.json': { schema: 'abastevo-search-prices-v1', release: 'rel', fuel: 'GASOLINE_REGULAR', label: 'Gasolina comum', unit: 'L', count: 6, rows },
  }, []) });
  await wait();
  const list = () => page.el['[data-finder-results]'].children;
  const names = () => list().map((row) => row.children[0].textContent);
  assert.deepEqual(names(), ['Posto 4', 'Posto 2', 'Posto 6', 'Posto 1', 'Posto 3']);
  assert.equal(list()[0].children[1].textContent, 'São Paulo, SP · Coleta em 14 dez. 2026');
  const history = list()[0].children[1].children[0].children[0];
  assert.equal(history.href, '/postos/' + id(4) + '/#anp-history');
  assert.match(history.textContent, /1% abaixo da mediana em 4 de 5 semanas/);
  assert.equal(list()[1].children[1].children.length, 0);
  assert.equal(list()[0].children[2].textContent, 'R$ 5,99');
  assert.equal(list()[0].children[2].children[0].textContent, '/L');
  assert.equal(list()[2].children[2].textContent, 'R$ 6,249');
  assert.equal(page.el['[data-finder-title]'].textContent, 'Postos em São Paulo (SP)');
  assert.equal(page.el['[data-finder-count]'].textContent, '6 na amostra');
  assert.equal(page.el['[data-finder-all]'].textContent, 'Ver os 7 postos');
  page.el['[data-finder-all]'].dispatch('click');
  assert.equal(list().length, 7);
  assert.equal(names().at(-1), 'Posto 7');
  assert.equal(list().at(-1).children[2].textContent, 'sem preço nesta pesquisa');
  assert.equal(page.el['[data-finder-all]'].hidden, true);
  page.el['[data-finder-order]'].value = 'desc';
  page.el['[data-finder-order]'].dispatch('change');
  assert.equal(names()[0], 'Posto 5');
  assert.equal(page.el['[data-finder-clear]'].hidden, false);
  page.el['[data-finder-clear]'].dispatch('click');
  assert.equal(list().length, 0);
  assert.equal(page.el['[data-finder-head]'].hidden, true);
  assert.equal(page.el['[data-finder-input]'].value, '');
});

test('forum search ignores case and accents and needs every word', async () => {
  const { matchForum } = await searchModule();
  const entries = [
    { title: 'Como calibrar os pneus', href: '/forum/a/', meta: '', text: 'como calibrar os pneus veiculos e tecnologia' },
    { title: 'Radar móvel', href: '/forum/b/', meta: '', text: 'radar movel regras de transito' },
  ];
  assert.deepEqual(matchForum(entries, 'MÓVEL radar').map((e) => e.href), ['/forum/b/']);
  assert.deepEqual(matchForum(entries, 'veículos').map((e) => e.href), ['/forum/a/']);
  assert.deepEqual(matchForum(entries, 'pneus trânsito'), []);
});

test('shelf prices keep the third decimal only when the source has it', async () => {
  const { formatShelfPrice } = await searchModule();
  assert.equal(formatShelfPrice(6250), 'R$ 6,25');
  assert.equal(formatShelfPrice(6349), 'R$ 6,349');
  assert.equal(formatShelfPrice(130000), 'R$ 130,00');
});

function shareButton(dataset) {
  const listeners = {};
  const button = { hidden: true, dataset, addEventListener: (type, fn) => { listeners[type] = fn; } };
  const status = { textContent: '' };
  const document = {
    defaultView: { location: { origin: 'https://preview.example', pathname: '/forum/a/b/' } },
    querySelector: (selector) => (selector === '[data-post-share]' ? button : selector === '[data-post-share-status]' ? status : null),
    querySelectorAll: () => [],
    addEventListener: () => {},
  };
  return { document, button, status, click: () => listeners.click() };
}

const shared = { url: 'https://abastevo.com.br/forum/x/y-1234abcd/', title: 'Título', text: 'Resumo', copied: 'Link copiado.', failed: 'Falhou.' };

test('the share button stays hidden when the browser can neither share nor copy', async () => {
  const { setupPortalChrome } = await searchModule();
  const page = shareButton({ ...shared });
  setupPortalChrome({ document: page.document, share: {} });
  assert.equal(page.button.hidden, true);
});

test('sharing uses the native sheet with the public address and stays quiet', async () => {
  const { setupPortalChrome } = await searchModule();
  const page = shareButton({ ...shared });
  const calls = [];
  setupPortalChrome({ document: page.document, share: {
    share: async (data) => { calls.push(data); },
    clipboard: { writeText: async () => { throw new Error('must not copy'); } },
  } });
  assert.equal(page.button.hidden, false);
  await page.click();
  assert.deepEqual(calls, [{ title: 'Título', text: 'Resumo', url: shared.url }]);
  assert.equal(page.status.textContent, '');
});

test('a cancelled share copies nothing; a failed one falls back to copying', async () => {
  const { setupPortalChrome } = await searchModule();
  for (const [name, expected, copies] of [['AbortError', '', 0], ['NotAllowedError', shared.copied, 1]]) {
    const page = shareButton({ ...shared });
    const copied = [];
    setupPortalChrome({ document: page.document, share: {
      share: async () => { throw Object.assign(new Error('x'), { name }); },
      clipboard: { writeText: async (value) => { copied.push(value); } },
    } });
    await page.click();
    assert.equal(copied.length, copies, name);
    assert.equal(page.status.textContent, expected, name);
  }
});

test('copying says so only after it works, and falls back to the page address', async () => {
  const { setupPortalChrome } = await searchModule();
  const refused = shareButton({ ...shared });
  setupPortalChrome({ document: refused.document, share: { clipboard: { writeText: async () => { throw new Error('denied'); } } } });
  await refused.click();
  assert.equal(refused.status.textContent, shared.failed);

  const preview = shareButton({ ...shared, url: '', text: '' });
  const copied = [];
  setupPortalChrome({ document: preview.document, share: { clipboard: { writeText: async (value) => { copied.push(value); } } } });
  await preview.click();
  assert.deepEqual(copied, ['https://preview.example/forum/a/b/']);
  assert.equal(preview.status.textContent, shared.copied);
});

test('address terms handle Brazilian abbreviations and keep street numbers and routes whole', async () => {
  const { matchAddresses } = await searchModule();
  const a = station({ a: 'Avenida São João, 012 · Jardim das Flores · 11012-045 · São Paulo/SP' });
  const b = station({ a: 'Av. São João, 120 · Centro · São Paulo/SP' });
  const c = station({ a: 'Rodovia BR-040, km 102 · Zona Rural · 5671234 · São Paulo/SP' });
  const rows = [a, b, c, station(), station({ a: 'São Paulo/SP' })];
  for (const query of ['av sao joao 12', 'JD. FLORES', 'são joão 012']) {
    assert.deepEqual(matchAddresses(rows, query).matches, [a]);
  }
  assert.deepEqual(matchAddresses(rows, 'rod br040 km 102').matches, [c]);
  for (const query of ['br 04', 'km 10', 'sao joao 121', 'sao paulo', '11012', '5671234', 'de', '!!!']) {
    assert.deepEqual(matchAddresses(rows, query), { matches: [], suggestion: '' }, query);
  }
  assert.deepEqual(matchAddresses(rows, '').matches, rows);
});

test('a spelling suggestion needs one unambiguous edit, never changes digits or replaces an exact result', async () => {
  const { matchAddresses } = await searchModule();
  const avenue = station({ a: 'Avenida Paulista, 18 · Bela Vista' });
  for (const word of ['paulsta', 'paullista', 'paulistae', 'paulsita', 'paulxsta']) {
    assert.deepEqual(matchAddresses([avenue], 'av ' + word + ' 018'), { matches: [], suggestion: 'av paulista 018' });
  }
  const exact = station({ a: 'Rua Paulsta, 18' });
  assert.deepEqual(matchAddresses([avenue, exact], 'paulsta'), { matches: [exact], suggestion: '' });
  const ambiguous = [station({ a: 'Rua Palmeiras' }), station({ a: 'Rua Palmeiros' })];
  assert.equal(matchAddresses(ambiguous, 'palmeires').suggestion, '');
  for (const bad of ['paulsta 81', 'paulsta 180', 'paulsa', 'avx', 'paulsta blla']) {
    assert.deepEqual(matchAddresses([avenue], bad), { matches: [], suggestion: '' });
  }
});

test('the local address filter runs before city result caps and clears with city scope', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-finder]', {
    ...FINDER, '[data-finder-status]': 'p', '[data-finder-results]': 'ul', '[data-finder-head]': 'div',
    '[data-finder-order]': 'select', '[data-finder-clear]': 'button', '[data-finder-all]': 'button',
    '[data-address-controls]': 'div', '[data-address-input]': 'input', '[data-address-suggest]': 'button',
  });
  const el = (name) => page.el['[data-' + name + ']'];
  const addresses = Array.from({ length: 205 }, (_, i) => station({
    i: '00000000-0000-4000-8000-' + String(i).padStart(12, '0'),
    n: 'Posto ' + String(i).padStart(3, '0'), a: 'Rua Paulista, ' + i + ' · Centro · São Paulo/SP',
  }));
  const urls = [];
  el('address-controls').hidden = true;
  setupPortalSearch({ document: page.doc, search: '?m=3550308', fetch: jsonFetch({
    '/dados/busca/rel/indice.json': INDEX,
    '/dados/busca/rel/m/3550308.json': shard(addresses, { municipio: '3550308' }),
  }, urls) });
  await wait();
  assert.equal(el('address-controls').hidden, false);
  const change = value => { el('address-input').value = value; el('address-input').dispatch('input'); };
  change('paulsita 204');
  assert.equal(el('address-suggest').hidden, false);
  assert.match(el('address-suggest').textContent, /paulista 204/);
  assert.equal(el('finder-head').hidden, true);
  el('address-suggest').dispatch('click');
  assert.equal(el('address-input').value, 'paulista 204');
  assert.equal(el('address-suggest').hidden, true);
  assert.equal(el('finder-results').children.length, 1);
  assert.match(el('finder-results').children[0].children[1].textContent, /Rua Paulista, 204/);
  assert.doesNotMatch(el('finder-results').children[0].children[1].textContent, /São Paulo.*São Paulo/);
  change('Centro');
  el('finder-all').dispatch('click');
  assert.equal(el('finder-results').children.length, 100);
  change('paulista');
  assert.equal(el('finder-results').children.length, 5);
  change('paulsita 42');
  el('finder-scope').children[1].dispatch('click');
  assert.equal(el('address-input').value, '');
  assert.equal(el('address-suggest').hidden, true);
  assert.equal(el('address-controls').hidden, true);
  assert.deepEqual(urls, ['/dados/busca/rel/indice.json', '/dados/busca/rel/m/3550308.json']);
});

test('a gasoline comparison cannot be attributed to another fuel, unit or invalid week count', async () => {
  const { SearchStore } = await searchModule();
  for (const [fuel, unit, lowWeeks] of [
    ['ETHANOL', 'L', 0], ['GASOLINE_REGULAR', 'M3', 2], ['GASOLINE_REGULAR', 'L', -1],
    ['GASOLINE_REGULAR', 'L', 6], ['GASOLINE_REGULAR', 'L', 3.5], ['GASOLINE_REGULAR', 'L', '3'],
  ]) {
    const payload = { schema: 'abastevo-search-prices-v1', release: 'rel', fuel, unit, count: 1,
      rows: [{ i: '00000000-0000-4000-8000-000000000001', n: 'Posto', v: 5990, lowWeeks }] };
    const store = new SearchStore('/dados/busca/', 'rel', async () => ({ ok: true, json: async () => payload }));
    await assert.rejects(store.prices(fuel), /shard-frequency/);
  }
});

test('city fuel budgets keep integer price boundaries and discard ambiguous inputs', async () => {
  const { budgetCents, budgetForLitres } = await searchModule();
  assert.equal(budgetCents('250,50'), 25050);
  assert.equal(budgetCents('250.5'), 25050);
  assert.equal(budgetCents(' 250 '), 25000);
  for (const bad of ['', '0', '-1', '1e3', '2,001', '2.001', '1.000,00', '1,', 'Infinity', '9999999999999999999']) {
    assert.equal(budgetCents(bad), null, bad);
  }
  // A 3-litre purchase at R$6.333/L costs R$18.999. R$18.99 does not cover it.
  const prices = [6000, 6200, 6333, 6333, 6333, 6333, 6333, 6333, 6333, 6334];
  assert.deepEqual(budgetForLitres(prices, 3, 1899), { limit: 6330, count: 2 });
  assert.deepEqual(budgetForLitres(prices, 3, 1900), { limit: 6333, count: 9 });
  assert.deepEqual(budgetForLitres(prices, 3, 1901), { limit: 6336, count: 10 });
});

test('city budgets update locally, clear stale values and leave static HTML intact on malformed data', async () => {
  const { setupPortalChrome } = await searchModule();
  const selectors = {
    '[data-budget-controls]': 'div', '[data-litres]': 'input', '[data-amount]': 'input',
    '[data-budget-examples]': 'div', '[data-budget-check]': 'p', '[data-budget-error]': 'p',
    '[data-mean-cost]': 'strong', '[data-limit-cost]': 'strong', '[data-mean-count]': 'span',
    '[data-limit-count]': 'span', '[data-volume]': 'span',
  };
  const wire = (prices) => {
    const { doc, root, el } = fakePage('[data-fuel-budget]', selectors);
    const guide = new FakeElement('p');
    const lookup = doc.querySelector;
    doc.querySelector = (key) => key === '[data-budget-guide]' ? guide : lookup(key);
    el['[data-budget-guide]'] = guide;
    root.dataset.fuelBudget = prices;
    doc.querySelectorAll = () => [];
    el['[data-budget-controls]'].hidden = true;
    el['[data-litres]'].value = '40';
    setupPortalChrome({ document: doc, fetch: () => assert.fail('unexpected fetch') });
    return (key) => el['[data-' + key + ']'];
  };
  for (const prices of ['1,2', '1,2,3,4,5,6,7,8,9,0', '1,2,3,4,5,6,7,8,9,x', '1,2,3,4,5,6,7,8,9,8']) {
    assert.equal(wire(prices)('budget-controls').hidden, true);
  }
  const rounded = wire('6000,6000,6000,6000,6000,6000,6000,6000,6001,6002');
  assert.equal(rounded('limit-cost').textContent, 'R$ 240,04');
  assert.equal(rounded('limit-count').textContent, '9 de 10 postos');
  rounded('litres').value = '1';
  rounded('litres').dispatch('input');
  assert.equal(rounded('mean-cost').textContent, 'R$ 6,00');
  assert.equal(rounded('mean-count').textContent, '8 de 10 postos');
  assert.equal(rounded('limit-cost').textContent, 'R$ 6,01');
  assert.equal(rounded('limit-count').textContent, '10 de 10 postos');
  const get = wire('6000,6000,6200,6200,6250,6250,6300,6400,6600,6900');
  assert.equal(get('budget-controls').hidden, false);
  assert.equal(get('limit-cost').textContent, 'R$ 264,00');
  assert.equal(get('limit-count').textContent, '9 de 10 postos');
  const change = (field, value) => { get(field).value = value; get(field).dispatch('input'); };
  change('amount', '250');
  assert.match(get('budget-check').textContent, /6 de 10 postos/);
  assert.match(get('budget-check').textContent, /6,250/);
  assert.equal(get('budget-guide').hidden, false);
  assert.match(get('budget-guide').textContent, /R\$ 6,250\/L/);
  change('litres', '50');
  assert.match(get('budget-guide').textContent, /Nenhum/);
  assert.match(get('budget-check').textContent, /0 de 10 postos/);
  assert.equal(get('limit-cost').textContent, 'R$ 330,00');
  for (const wrong of ['0', '40,1', '1001', '', '2e1']) {
    change('litres', wrong);
    assert.equal(get('budget-examples').hidden, true);
    assert.equal(get('budget-guide').hidden, true);
    assert.equal(get('budget-check').textContent, '');
    assert.equal(get('budget-error').hidden, false);
  }
  change('litres', '1');
  assert.equal(get('budget-examples').hidden, false);
  assert.equal(get('mean-cost').textContent, 'R$ 6,31');
  assert.match(get('budget-check').textContent, /10 de 10 postos/);
  change('amount', '1,234');
  assert.equal(get('budget-guide').hidden, true);
  assert.equal(get('budget-check').textContent, '');
  assert.equal(get('budget-error').hidden, false);
  change('amount', '');
  assert.equal(get('budget-error').hidden, true);
  assert.equal(get('budget-check').hidden, true);
});

test('state price search never leaves its UF after selecting or clearing a city', async () => {
  const { setupPortalSearch } = await searchModule();
  const page = fakePage('[data-portal-prices]', {
    ...FINDER,
    '[data-prices-fuel]': 'select',
    '[data-prices-order]': 'select',
    '[data-prices-status]': 'p',
    '[data-prices-table]': 'table',
    '[data-prices-body]': 'tbody',
  });
  page.el['[data-prices-fuel]'].value = 'GASOLINE_REGULAR';
  page.el['[data-prices-order]'].value = 'desc';
  page.root.dataset.uf = 'MT';
  const urls = [];
  setupPortalSearch({
    document: page.doc,
    fetch: jsonFetch({ '/dados/busca/rel/precos/GASOLINE_REGULAR.json': {
      schema: 'abastevo-search-prices-v1', release: 'rel', fuel: 'GASOLINE_REGULAR', label: 'Gasolina comum', unit: 'L', count: 2,
      rows: [
        { i: '00000000-0000-4000-8000-000000000001', n: 'Barato', u: 'SP', mn: 'São Paulo', v: 5490, d: '2026-10-20' },
        { i: '00000000-0000-4000-8000-000000000002', n: 'Caro', u: 'MT', m: '5107925', mn: 'Sorriso', v: 6990, d: '2026-10-21' },
      ],
    } }, urls),
  });
  await wait();

  const names = () => page.el['[data-prices-body]'].children.map(row => row.children[0].children[0].textContent);
  assert.deepEqual(names(), ['Caro']);
  page.root.dispatch('pick-city', { detail: { kind: 'city', uf: 'SP', code: '3550308', label: 'São Paulo/SP' } });
  await wait();
  assert.deepEqual(names(), ['Caro']);
  page.root.dispatch('pick-city', { detail: { kind: 'city', uf: 'MT', code: '5103403', label: 'Cuiabá/MT' } });
  await wait();
  assert.deepEqual(names(), []);
  page.el['[data-finder-scope]'].children[1].dispatch('click');
  await wait();
  assert.deepEqual(names(), ['Caro']);
});
