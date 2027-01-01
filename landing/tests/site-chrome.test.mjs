import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';
import { BRAND_FILES, brandFile, fontHints, siteFonts, siteHeader, siteStyles } from '../scripts/site-chrome.mjs';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-chrome-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
build({ projectRoot: path.resolve(import.meta.dirname, '..'), outDir: out });
const builtHeader = (page) => fs.readFileSync(path.join(out, page), 'utf8').match(/<header class="topbar">[\s\S]*?<\/header>/)[0];

test('the shared header is the one the dealer page serves (B-BR-SEO-67)', () => {
  assert.equal(siteHeader({ brand: '/assets/brand' }), builtHeader('revendas/index.html').replaceAll(' aria-current="page"', ''));
});

test('another site gets absolute links, its own brand files and its own action', () => {
  const html = siteHeader({ origin: 'https://abastevo.com.br', brand: '/developers/assets/brand', actions: '<button id="mine"></button>' });
  assert.doesNotMatch(html, /href="\/|href="#|src="\/assets/);
  assert.match(html, /href="https:\/\/abastevo\.com\.br\/#aplicativo"/);
  assert.match(html, /src="\/developers\/assets\/brand\/abastevo-logo\.svg"/);
  assert.match(html, /<button id="mine"><\/button><details class="nav-toggle"/);
  for (const [, name] of html.matchAll(/brand\/([\w-]+\.svg)"/g)) assert.ok(BRAND_FILES.includes(name), name);
});

test('the styles carry the marked blocks only, with fonts served by the caller', () => {
  const header = siteStyles({ fonts: '/x/fonts' });
  assert.match(header, /\.landing-home \.topbar \{/);
  assert.match(header, /\.topbar \.language-picker \{/);
  assert.match(header, /url\(\/x\/fonts\/manrope-latin-wght/);
  assert.doesNotMatch(header, /url\(\/assets|\.landing-home \.footer \{|\.landing-home main/);
  const page = siteStyles({ fonts: '/x/fonts', blocks: ['header', 'page'] });
  assert.match(page, /\.landing-home \.footer \{/);
  assert.match(page, /\.landing-home \.btn-dark \{/);
  assert.throws(() => siteStyles({ fonts: '/x', blocks: ['missing'] }), /missing/);
  const source = fs.readFileSync(path.resolve(import.meta.dirname, '../static/assets/styles.css'), 'utf8');
  assert.equal(source.match(/\/\* chrome:/g).length, source.match(/\/\* \/chrome:/g).length, 'every block is closed');
  const files = siteFonts().map(({ file }) => `/x/fonts/${file}`);
  assert.equal(fontHints('/x/fonts').length, 2);
  for (const hint of fontHints('/x/fonts')) assert.ok(files.includes(hint.match(/href="([^"]+)"/)[1]), hint);
  // Every rule for the bar is inside a marked block, so the copies cannot drift.
  const outside = source.replace(/\/\* chrome:(\w+) \*\/[\s\S]*?\/\* \/chrome:\1 \*\//g, '');
  assert.doesNotMatch(outside, /\.landing-home \.(?:topbar|topnav|nav-toggle|nav-button|brand-word)\b/);
});

test('the black mark for light tabs is a neutral copy of the approved shape', () => {
  const mono = brandFile('favicon-mono.svg').toString();
  const dark = brandFile('favicon-dark.svg').toString();
  const paths = (svg) => [...svg.matchAll(/ d="([^"]+)"/g)].map((match) => match[1]).join('|');
  assert.equal(paths(mono), paths(dark));
  for (const colour of mono.match(/#[0-9a-f]{6}/gi)) {
    const [r, g, b] = [1, 3, 5].map((i) => parseInt(colour.slice(i, i + 2), 16));
    assert.ok(r === g && g === b && r <= 0x66, colour);
  }
  assert.throws(() => brandFile('../styles.css'));
});
