import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { loadPageContract, openingErrors } from '../scripts/page-contract.mjs';

const root = path.resolve(import.meta.dirname, '..');
const contract = loadPageContract(root);
const crumb = '<nav class="breadcrumb-nav" aria-label="Breadcrumb"><ol><li><a href="/">Início</a></li><li><span aria-current="page">Nova</span></li></ol></nav>';
const page = (opening) => `<main id="conteudo" class="legal-page">\n    <div class="shell">\n      ${opening}\n    </div>\n  </main>`;

test('a new page opens with the shared breadcrumb', () => {
  assert.deepEqual(openingErrors(page(`${crumb}<article><h1>Nova</h1></article>`), '/nova/', contract), []);
});

test('a new page cannot skip, repeat or wrap the breadcrumb', () => {
  for (const [opening, reason] of [
    ['<h1>Nova</h1>', /has 0 breadcrumbs/],
    [`${crumb}<h1>Nova</h1>${crumb}`, /has 2 breadcrumbs/],
    [`<div class="nova-top">${crumb}</div><h1>Nova</h1>`, /does not open with the shared breadcrumb/],
    [`<p>Aviso</p>${crumb}<h1>Nova</h1>`, /does not open with the shared breadcrumb/],
  ]) assert.match(openingErrors(page(opening), '/nova/', contract).join(), reason);
  assert.match(openingErrors(page(`${crumb}<h1>Nova</h1>`).replace('class="shell"', 'class="container"'), '/nova/', contract).join(), /does not open/);
});

test('an exception is a page that exists', () => {
  for (const route of ['/chamados/', '/pauta/', '/revendas/', '/404.html', '/billing/checkout/cancel/', '/billing/checkout/return/']) {
    assert.ok([...contract.ownLayout, ...contract.withoutBreadcrumb].includes(route), route);
    assert.ok(fs.existsSync(path.join(root, 'static', route, route.endsWith('/') ? 'index.html' : '')), route);
  }
  assert.equal(contract.ownLayout.length + contract.withoutBreadcrumb.length, 9, 'a new exception needs the owner');
});

test('only the shared stylesheet sets the space around the breadcrumb', () => {
  const assets = path.join(root, 'static', 'assets');
  const setters = fs.readdirSync(assets).filter((name) => name.endsWith('.css')).flatMap((name) =>
    [...fs.readFileSync(path.join(assets, name), 'utf8').matchAll(/^[^\n{}]*\.breadcrumb-nav\s*\{[^}]*(?:margin|padding)[^}]*\}/gm)].map(([rule]) => `${name}: ${rule.split('{')[0].trim()}`));
  assert.deepEqual(setters, ['styles.css: .breadcrumb-nav', 'styles.css: :is(.learning-page, .legal-document) .breadcrumb-nav']);
  const shared = fs.readFileSync(path.join(assets, 'styles.css'), 'utf8');
  assert.ok(shared.includes('.legal-page > .shell > nav:first-child + *, .legal-page > .shell > nav:first-child + * > header:first-child { margin-top: 0; padding-top: 0; }'));
});
