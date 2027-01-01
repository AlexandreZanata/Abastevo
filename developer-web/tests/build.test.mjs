import vm from 'node:vm';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync, spawnSync } from 'node:child_process';
import test from 'node:test';
import { fileURLToPath } from 'node:url';
import { ROAD_ENDPOINTS } from '../scripts/road-costs.mjs';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const DIST = path.join(ROOT, 'dist', 'developers');

test('developer-web builds cleanly with strict CSP hygiene and OpenAPI parity', () => {
  execFileSync('node', ['scripts/build.mjs'], { cwd: ROOT, stdio: 'inherit' });

  const required = [
    'index.html',
    'docs/index.html',
    'reference/index.html',
    'playground/index.html',
    'changelog/index.html',
    'status/index.html',
    'sla/index.html',
    'terms/index.html',
    'console/index.html',
    'openapi.yaml',
    'openapi.json',
    'llms.txt',
    'assets/developers.css',
    'assets/reference.js',
    'assets/playground.js',
    'assets/console.js',
    'assets/console-forms.js',
    'assets/freight-panel.js',
  ];
  for (const rel of required) {
    assert.ok(fs.existsSync(path.join(DIST, rel)), `missing built artifact: ${rel}`);
  }

  // Verify zero external CDN scripts/styles and zero inline <script> blocks (strict CSP).
  for (const rel of required.filter((r) => r.endsWith('.html'))) {
    const html = fs.readFileSync(path.join(DIST, rel), 'utf8');
    const trails = [...html.matchAll(/<nav class="site-crumb"[^>]*>(.*?)<\/nav>/g)];
    assert.equal(trails.length, 1, rel);
    const trail = trails[0][1];
    assert.ok(trail.startsWith('<a href="https://abastevo.com.br/">Início</a> / '), rel);
    assert.equal(trail.includes('<a href="/developers/">Abastevo API</a> / '), rel !== 'index.html', rel);
    assert.match(trail, /<strong aria-current="page">[^<]+<\/strong>$/, rel);
    assert.equal((html.match(/<h1\b/g) || []).length, 1, rel);
    assert.ok(html.indexOf(trails[0][0]) < html.indexOf('<h1'), rel);
    assert.doesNotMatch(html, /<script(?![^>]*src="\/developers\/assets\/)[^>]*>/i, `inline or external script in ${rel}`);
    assert.doesNotMatch(html, /https:\/\/(?:cdn|unpkg|fonts\.googleapis)/i, `external CDN reference in ${rel}`);
  }

  // Verify private console carries noindex.
  const consoleHtml = fs.readFileSync(path.join(DIST, 'console/index.html'), 'utf8');
  assert.match(consoleHtml, /noindex,\s*nofollow/);

  // Verify all four exact plan prices appear on the landing page.
  const landingHtml = fs.readFileSync(path.join(DIST, 'index.html'), 'utf8');
  for (const marker of ['1.000', '25.000', 'R$ 99,90', '150.000', 'R$ 299,90', '1.000.000', 'R$ 999,90', 'Fonte: ANP']) {
    assert.ok(landingHtml.includes(marker), `landing missing ${marker}`);
  }

  // Verify openapi.json contains every path of commercial-v1.yaml, and the
  // documented road endpoints once that contract declares them.
  const spec = JSON.parse(fs.readFileSync(path.join(DIST, 'openapi.json'), 'utf8'));
  const contract = fs.readFileSync(path.join(ROOT, '..', 'contracts', 'openapi', 'commercial-v1.yaml'), 'utf8');
  const paths = [...contract.matchAll(/^  (\/v1\/[^:\s]+):$/gm)].map(([, route]) => route);
  assert.ok(paths.length >= 16);
  assert.deepEqual(Object.keys(spec.paths), paths);
  if (paths.includes('/v1/data/tolls')) {
    for (const { path: route } of ROAD_ENDPOINTS) assert.ok(spec.paths[route]?.get, `${route} is in the contract`);
  }
});

// Reads the build of the test above; both stay in this file so they never race.
test('the built portal documents the road data and links stay inside it', () => {
  const read = (rel) => fs.readFileSync(path.join(DIST, rel), 'utf8');
  const pages = { '/developers/': read('index.html'), '/developers/docs/': read('docs/index.html'), '/developers/console/': read('console/index.html') };
  for (const [route, html] of Object.entries(pages)) {
    for (const [, target, anchor] of html.matchAll(/href="(\/developers\/(?:docs\/|console\/)?)?#([\w-]+)"/g)) {
      assert.ok(pages[target || route].includes(`id="${anchor}"`), `${route} links ${target || ''}#${anchor}`);
    }
    const ids = [...html.matchAll(/ id="([^"]+)"/g)].map(([, id]) => id);
    assert.equal(new Set(ids).size, ids.length, `${route} has unique ids`);
  }
  assert.match(pages['/developers/docs/'], /OpenStreetMap \(ODbL 1\.0\)/);
  assert.match(pages['/developers/docs/'], /<code>roads\.read<\/code><\/td>/);
  assert.match(pages['/developers/console/'], /name="scope" value="roads\.read" checked/);
  assert.match(read('llms.txt'), /GET \/v1\/data\/freight\/quote — 5 monthly calls/);
  assert.match(read('changelog/index.html'), /\[1\.1\.0\] — 2026-12-21/);
});

// B-BR-SEO-67: every portal page wears the header, theme and brand of the home.
test('every page carries the header of the home and one versioned light theme', () => {
  const home = fs.readFileSync(path.join(ROOT, '..', 'landing', 'static', 'index.html'), 'utf8');
  const labels = (html) => [...html.slice(html.indexOf('<nav class="topnav"')).split('</nav>')[0].matchAll(/<a\b[^>]*>([^<]+)<\/a>/g)].map((m) => m[1]);
  const pages = fs.globSync('**/index.html', { cwd: DIST });
  assert.equal(pages.length, 9);
  for (const page of pages) {
    const html = fs.readFileSync(path.join(DIST, page), 'utf8');
    assert.deepEqual(labels(html), labels(home), page);
    assert.match(html, /<body class="landing-home">/, page);
    assert.equal(html.match(/<h1\b/g)?.length, 1, page);
    assert.match(html, /src="\/developers\/assets\/brand\/abastevo-logo\.svg[^"]*"/, page);
    assert.doesNotMatch(html, /\sstyle="|<style\b/, page);
    for (const [, ref] of html.matchAll(/(?:src|href)="(\/developers\/assets\/[^"]+)"/g)) {
      const [file, version] = ref.replace('/developers/', '').split('?v=');
      assert.ok(fs.existsSync(path.join(DIST, file)), `${page}: ${ref}`);
      if (/\.(?:css|js)$/.test(file)) assert.match(version ?? '', /^[a-f0-9]{8,}$/, `${page}: ${ref}`);
    }
  }
  const css = ['site.css', 'developers.css'].map((name) => fs.readFileSync(path.join(DIST, 'assets', name), 'utf8')).join('\n');
  assert.doesNotMatch(css, /prefers-color-scheme:\s*dark/);
  for (const [, file] of css.matchAll(/url\("?(\/developers\/[^")]+)"?\)/g)) assert.ok(fs.existsSync(path.join(DIST, file.replace('/developers/', '').split('?')[0])), file);
});

// SCR-DEV-03. Exercise the shipped script with no network and compare what a
// reader sees with the complete downloadable contract, including local refs.
test('the interactive reference renders every operation without fetching the full download', () => {
  const read = (file) => fs.readFileSync(path.join(DIST, file), 'utf8');
  const spec = JSON.parse(read('openapi.json'));
  const script = read('assets/reference.js');
  const resolve = (entry) => entry.$ref ? entry.$ref.slice(2).split('/').reduce((o, key) => o[key], spec) : entry;
  const node = (tag) => ({
    tag, children: [], textContent: '', value: '',
    appendChild(child) { this.children.push(child); },
    addEventListener(type, fn) { this[type] = fn; },
    setAttribute(key, value) { this[key] = value; },
  });
  const list = node('div');
  const status = node('p');
  const document = { createElement: node, getElementById: id => id === 'ref-list' ? list : id === 'ref-status' ? status : node(id) };
  vm.runInNewContext(script, { document, fetch: () => assert.fail('A separate contract request delays the reference') });
  let index = 0;
  for (const [path, item] of Object.entries(spec.paths)) {
    for (const [method, op] of Object.entries(item)) {
      if (!op.operationId) continue;
      const detail = list.children[index++];
      assert.deepEqual(detail.children[0].children.map(n => n.textContent), [method.toUpperCase(), path, op.summary || op.operationId]);
      const paragraphs = detail.children.filter(n => n.tag === 'p');
      if (op.description) assert.equal(paragraphs[0].textContent, op.description);
      const auth = op.security?.length === 0 ? 'Pública (sandbox)' : 'Bearer abv_data_...';
      assert.equal(paragraphs.at(-1).textContent, `Tag: ${op.tags[0]} · Autenticação: ${auth} · Operation ID: ${op.operationId}`);
      const rows = detail.children.find(n => n.tag === 'table')?.children[1].children ?? [];
      assert.deepEqual(rows.map(tr => tr.children.map(td => td.textContent)),
        (op.parameters ?? []).map(resolve).map(p => [p.name, p.in, p.required ? 'Sim' : 'Não', p.description || '']));
      const responses = detail.children.find(n => n.tag === 'ul');
      assert.deepEqual(responses.children.map(li => li.textContent),
        Object.entries(op.responses).map(([code, response]) => `${code} — ${resolve(response).description}`));
    }
  }
  assert.equal(list.children.length, index);
  assert.equal(status.textContent, `${index} endpoint(s) exibido(s) · OpenAPI ${spec.openapi} · Versão ${spec.info.version}`);
  assert.match(read('reference/index.html'), /href="\/developers\/openapi\.json" download/);
  assert.equal(read('openapi.yaml'), fs.readFileSync(path.join(ROOT, '..', 'contracts/openapi/commercial-v1.yaml'), 'utf8'));
});

const readPage = (rel) => fs.readFileSync(path.join(DIST, rel), 'utf8');
const example = (id) => {
  const text = readPage('docs/index.html').split(`<code id="${id}">`)[1]?.split('</code>')[0];
  assert.ok(text, `missing first-call example: ${id}`);
  return text.replaceAll('&gt;', '>').replaceAll('&lt;', '<').replaceAll('&amp;', '&');
};

test('UC-API-01 takes a visitor from the anonymous sandbox to a station-only key', () => {
  for (const page of ['index.html', 'playground/index.html', 'console/index.html']) {
    assert.ok(readPage(page).includes('href="/developers/docs/#quickstart"'), page);
  }
  for (const page of ['docs/index.html', 'reference/index.html']) {
    assert.ok(readPage(page).includes('href="/developers/abastevo.postman_collection.json" download>Coleção Postman</a>'), page);
  }
  const intro = readPage('docs/index.html').split('id="quickstart"')[1].split('</section>')[0];
  for (const marker of ['stations.read', 'ABASTEVO_API_KEY', '/developers/playground/', '/developers/console/#chaves',
    'station_id', 'next_cursor', 'Abastevo-Call-Cost', 'Fonte: ANP', '#erros']) {
    assert.ok(intro.includes(marker), marker);
  }
  assert.doesNotMatch(intro, /abv_data_|<input|export ABASTEVO_API_KEY/);
  const pg = readPage('playground/index.html');
  assert.ok(pg.includes('id="pg-meta" role="status"'));
  assert.doesNotMatch(pg, /ABASTEVO_API_KEY|type="password"/);
});

test('the ETag guide and the contract say how long the free 304 lasts and which searches never get one', () => {
  const guide = readPage('docs/index.html').split('<section id="etag">')[1].split('</section>')[0];
  assert.match(guide, /cerca de dois minutos/);
  assert.match(guide, /usa a cota, mesmo que os dados da ANP não tenham mudado/);
  // The sentence that asks for the ETag of every station lookup names the one that has none.
  assert.match(guide, /<code>ETag<\/code> de cada consulta de postos, exceto <code>\/stations\/nearby<\/code>, que não fica em cache e sempre usa uma chamada\./);
  assert.match(guide, /<code>\/stations\/changes<\/code>, repita o mesmo <code>since<\/code>/);
  const spec = JSON.parse(readPage('openapi.json'));
  const tag = spec.components.headers.ETag.description;
  for (const fact of ['at most about two minutes', 'consumes quota, even when the ANP data did not change', 'without `since`']) {
    assert.ok(tag.includes(fact), fact);
  }
  const nearby = spec.paths['/v1/data/stations/nearby'].get.responses;
  assert.ok(!nearby['304'] && !nearby['200'].headers.ETag);
});

// Run the exact public examples. Both transports are replaced locally and
// neither example can read the environment of the person running the tests.
const stationURL = 'https://api.abastevo.com.br/v1/data/stations?state=SP&limit=5';
test('the Bash example passes a header to cURL on stdin and stops without a key', () => {
  const cmd = example('first-curl');
  const run = (env) => spawnSync('/bin/bash', ['-c', `
    curl() { printf '%s\\n' "$@"; while read -r line; do printf 'stdin=%s\\n' "$line"; done; }
    ${cmd}
  `], { env: { PATH: '', ...env }, encoding: 'utf8' });
  const missing = run({});
  assert.notEqual(missing.status, 0);
  assert.equal(missing.stdout, '');
  const sent = run({ ABASTEVO_API_KEY: 'offline' });
  assert.equal(sent.status, 0);
  const args = sent.stdout.trimEnd().split('\n');
  assert.equal(args.pop(), 'stdin=Authorization: Bearer offline');
  assert.ok(args.includes(stationURL) && args.includes('@-'));
  assert.ok(args.every(arg => !arg.includes('offline')));
});

test('the Node.js example requests stations once, handles refusal and logs only a count', async () => {
  const script = new vm.Script(`(async () => { ${example('first-node')} })()`);
  const calls = [], outputs = [];
  const run = (env, status) => script.runInNewContext({
    process: { env }, AbortSignal,
    fetch: async (url, options) => {
      calls.push({ url, ...options });
      return new Response(JSON.stringify({ items: [{}, {}], error: { message: 'private' } }), { status });
    },
    console: { log: (...values) => outputs.push(values) },
  });
  await assert.rejects(run({}, 200), /ABASTEVO_API_KEY/);
  assert.equal(calls.length, 0);
  await assert.rejects(run({ ABASTEVO_API_KEY: 'offline' }, 403), /^Error: HTTP 403$/);
  assert.equal(outputs.length, 0);
  await run({ ABASTEVO_API_KEY: 'offline' }, 200);
  assert.deepEqual(outputs, [[2]]);
  assert.equal(calls.length, 2);
  for (const call of calls) {
    assert.equal(call.url, stationURL);
    assert.equal(call.headers.Authorization, 'Bearer offline');
    assert.equal(call.redirect, 'error');
    assert.ok(call.signal instanceof AbortSignal);
  }
});

test('Postman and all five reference languages cover the same 23 requests without embedded keys', () => {
  const read = file => fs.readFileSync(path.join(DIST, file), 'utf8');
  const spec = JSON.parse(read('openapi.json'));
  const download = 'abastevo.postman_collection.json';
  const collection = JSON.parse(read(download));
  assert.equal(collection.item[0].name, 'Sandbox');
  assert.equal(collection.item[0].item.length, 3);
  assert.ok(read('llms.txt').includes('/developers/' + download));
  assert.doesNotMatch(read(download), /"event"|"script"|"variable"|abv_data_/);
  const requests = new Map(collection.item.flatMap(group => group.item.map(entry => [entry.name, entry])));
  assert.equal(requests.size, 23);
  const operations = Object.entries(spec.paths);
  assert.equal(operations.length, requests.size);
  for (const lang of ['curl', 'ts', 'py', 'go', 'cs']) {
    const node = tag => ({
      tag, children: [], value: '', appendChild(el) { this.children.push(el); },
      setAttribute() {}, addEventListener() {},
    });
    const list = node('div');
    const document = { createElement: node, getElementById: id =>
      id === 'ref-list' ? list : id === 'ref-lang' ? { ...node('select'), value: lang } : node('div') };
    vm.runInNewContext(read('assets/reference.js'), { document });
    for (const [i, [path, { get: op }]] of operations.entries()) {
      const { request, protocolProfileBehavior } = requests.get(op.operationId);
      assert.equal(protocolProfileBehavior.followRedirects, false);
      assert.equal(request.method, 'GET');
      const url = new URL(request.url);
      assert.equal(url.origin, 'https://api.abastevo.com.br');
      const fields = { ...op['x-abastevo-example'] };
      assert.equal(url.pathname, path.replace(/\{(\w+)\}/g, (_, key) => {
        const value = fields[key];
        delete fields[key];
        return encodeURIComponent(value);
      }));
      assert.deepEqual([...url.searchParams].sort(), Object.entries(fields).map(([k,v]) => [k, String(v)]).sort());
      const code = list.children[i].children.find(n => n.tag === 'pre').children[0].textContent;
      assert.ok(code.includes(request.url), lang + ' ' + path);
      const sandbox = path.startsWith('/v1/data/sandbox/');
      assert.equal(request.auth.type, sandbox ? 'noauth' : 'bearer');
      assert.equal(code.includes('ABASTEVO_API_KEY'), !sandbox);
      if (sandbox) assert.doesNotMatch(JSON.stringify(request) + code, /Bearer|Authorization|ABASTEVO_API_KEY/);
      else assert.equal(request.auth.bearer[0].value, '{{ABASTEVO_API_KEY}}');
      if (lang === 'ts') new vm.Script('(async () => {' + code + '})()');
      if (lang === 'curl' && !sandbox) assert.match(code, /\| curl -q .*--header @-/);
    }
  }
});
