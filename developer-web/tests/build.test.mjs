import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import test from 'node:test';
import { fileURLToPath } from 'node:url';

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

  // Verify openapi.json contains all 16 paths from commercial-v1.yaml.
  const spec = JSON.parse(fs.readFileSync(path.join(DIST, 'openapi.json'), 'utf8'));
  assert.equal(Object.keys(spec.paths).length, 16);
});
