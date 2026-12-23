import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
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
