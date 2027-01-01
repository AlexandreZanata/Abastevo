import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';
import { listHtmlPages, routeForHtml } from '../scripts/check.mjs';
import { currentMark } from '../scripts/content/layouts.mjs';
import { crumbErrors, headerErrors, loadHeaderContract, rulesFor } from '../scripts/site-contract.mjs';

const root = path.resolve(import.meta.dirname, '..');
const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-contract-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
build({ projectRoot: root, outDir: out });
const contract = loadHeaderContract();
const read = (rel) => fs.readFileSync(path.join(out, rel), 'utf8');
const localeOf = (route) => (route.startsWith('/en/') ? 'en' : route.startsWith('/es/') ? 'es' : 'pt-BR');
const pages = listHtmlPages(out);

test('every page lists the whole header and marks the current entry (B-BR-SEO-76)', () => {
  assert.ok(pages.length > 300);
  const errors = pages.flatMap((rel) => {
    const route = routeForHtml(rel);
    return headerErrors(read(rel), route, contract[localeOf(route)]).map((error) => `${rel}: ${error}`);
  });
  assert.deepEqual(errors, []);
});

test('each destination of the site lights up its own header entry', () => {
  for (const [locale, entries] of Object.entries(contract)) {
    for (const { id, href, label } of entries) {
      // The portal and the developer site are built elsewhere; the app is a section of the home.
      if (['prices', 'app', 'api'].includes(id) || (id === 'dealers' && locale !== 'pt-BR')) continue;
      const bar = read(`${href.slice(1)}index.html`).match(/<nav class="topnav"[\s\S]*?<\/nav>/)[0];
      assert.ok(bar.includes(`href="${href}" aria-current="page"`), `${locale} ${label}`);
      assert.equal(bar.match(/aria-current/g).length, 1, `${locale} ${label}`);
    }
  }
  assert.match(read('guias/pesquisa-anp/index.html'), /href="\/guias\/" aria-current="true"/);
  assert.doesNotMatch(read('index.html').match(/<nav class="topnav"[\s\S]*?<\/nav>/)[0], /aria-current/);
});

test('every breadcrumb is the one of the dealer page (B-BR-SEO-77)', () => {
  const errors = pages.flatMap((rel) => crumbErrors(read(rel)).map((error) => `${rel}: ${error}`));
  assert.deepEqual(errors, []);
  for (const rel of ['revendas', 'pauta', 'chamados', 'ia', 'guias', 'ferramentas', 'como-usar', 'privacidade', 'pedagios']) {
    assert.match(read(`${rel}/index.html`), /<nav class="site-crumb"/, rel);
  }
});

test('the price portal draws the breadcrumb and the current mark with the same rules', () => {
  const site = fs.readFileSync(path.join(root, 'static/assets/styles.css'), 'utf8');
  const portal = fs.readFileSync(path.join(root, '../backend/internal/modules/enterpriseexport/portalgen/assets/portal.css'), 'utf8');
  const crumb = rulesFor(site, '.site-crumb').filter((rule) => !rule.includes('.legal-page'));
  assert.ok(crumb.length >= 4, 'breadcrumb rules');
  assert.deepEqual(rulesFor(portal, '.site-crumb'), crumb);
  const mark = (css) => rulesFor(css, 'nav a[aria-current]').filter((rule) => !rule.includes('portal-nav')).map((rule) => rule.replaceAll('.landing-home ', '').replace('.nav-toggle ', ''));
  assert.ok(mark(site).length >= 3, 'current entry rules');
  assert.deepEqual(mark(portal), mark(site));
  // Both bars keep the same reserve font for a first view without Manrope.
  const reserve = (css) => css.split('@font-face').filter((block) => block.includes("font-family: 'Topbar reserve'")).map((block) => block.slice(0, block.indexOf('}')));
  assert.equal(reserve(site).length, 1, 'reserve font of the top bar');
  assert.deepEqual(reserve(portal), reserve(site));
  for (const css of [site, portal]) assert.match(css, /\.topbar \{ --(?:font-)?display: 'Manrope', 'Topbar reserve',/);
  // No page keeps a private copy of the breadcrumb.
  for (const file of ['revendas.css', 'pauta.css', 'chamados.css', 'roads.css', 'fiscal.css']) {
    const css = fs.readFileSync(path.join(root, 'static/assets', file), 'utf8');
    assert.deepEqual(rulesFor(css, 'crumb').filter((rule) => !rule.includes('body:has(.road-facts)')), [], file);
  }
});

test('the contract refuses the defects it was written for', () => {
  const page = read('ia/index.html');
  const entries = contract['pt-BR'];
  const wrong = (html, route = '/ia/') => headerErrors(html, route, entries).join('\n');
  assert.equal(wrong(page), '');
  assert.match(wrong(page.replace(/<a href="https:\/\/developers[^>]*>API<\/a>/, '')), /must list .*API/);
  assert.match(wrong(page.replaceAll(/<a href="\/ia\/"[^>]*>IA<\/a>/g, '')), /menu lost IA/);
  assert.match(wrong(page.replaceAll(' aria-current="page"', '')), /IA has aria-current ""/);
  assert.match(wrong(page, '/revendas/'), /Revendas has aria-current ""/);
  assert.match(wrong('<main></main>'), /no site header/);
  assert.deepEqual(crumbErrors(page), []);
  assert.match(crumbErrors(page.replace('class="site-crumb"', 'class="ia-breadcrumb"')).join(), /its own breadcrumb/);
  assert.match(crumbErrors(page.replace(/<nav class="site-crumb"[\s\S]*?<\/nav>/, '')).join(), /does not show it/);
  assert.match(crumbErrors(page.replace('</a> / <strong', '</a> · <strong')).join(), /not the shared one/);
  assert.equal(currentMark('/en/', '/en/ai/'), '');
  assert.equal(currentMark('/ia/', '/ia/'), 'page');
  assert.equal(currentMark('/guias/', '/guias/dados/'), 'true');
});
