/** What the built pages must have for the rules of the site that no function decides alone. */
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';
import { ROAD_DATASETS } from '../scripts/content/road-routes.mjs';
import { loadSite } from '../scripts/content/site.mjs';

const root = path.resolve(import.meta.dirname, '..');
const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-lean-pages-'));
const roadsDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-lean-roads-'));
test.after(() => [out, roadsDir].forEach((dir) => fs.rmSync(dir, { recursive: true, force: true })));

// The tolls of the fixture that charge by distance get a price, so that the pages have something to hide.
fs.cpSync(path.join(root, 'tests/fixtures/roads'), roadsDir, { recursive: true });
const base = JSON.parse(fs.readFileSync(path.join(roadsDir, 'tolls.json'), 'utf8'));
const byDistance = base.tolls.filter((toll) => toll.by_distance);
for (const toll of byDistance) Object.assign(toll, { car: 1234, moto: 1234, axle: 1234, car_weekend: 1234 });
fs.writeFileSync(path.join(roadsDir, 'tolls.json'), JSON.stringify(base));
build({ projectRoot: root, outDir: out, roadsDir });
const read = (route) => fs.readFileSync(path.join(out, route, 'index.html'), 'utf8');

// B-BR-LH12-02.
test('a toll that charges by distance shows no price on the built pages, even when the base has one', () => {
  assert.ok(byDistance.length > 0);
  for (const { name, uf, kind } of byDistance) {
    for (const route of [`pedagios/${uf.toLowerCase()}`, ...(kind === 'FREE_FLOW' ? ['free-flow'] : [])]) {
      const row = read(route).split('</tr>').find((part) => part.includes(name))?.split('<tr').at(-1) ?? '';
      assert.match(row, />—</, route);
      assert.match(row, /Cobrado pela distância percorrida/, route);
      assert.doesNotMatch(row, /R\$|12,34|Não publicado|Não paga/, route);
    }
  }
});

// B-BR-LH12-01 and B-BR-LH12-05.
test('the road pages exist in three languages, name their source and load only the files they use', () => {
  const roads = [...loadSite(root, { roadsDir }).registry.values()]
    .filter(({ kind }) => kind === 'road' || kind === 'road-area');
  const independent = { pt: /não representa/, en: /does not represent/, es: /no representa/ };
  for (const [language, sentence] of Object.entries(independent)) {
    const own = roads.filter(({ locale }) => (locale ?? 'pt').slice(0, 2) === language);
    assert.deepEqual([...new Set(own.filter(({ kind }) => kind === 'road').map(({ dataset }) => dataset))].sort(),
      [...ROAD_DATASETS].sort(), language);
    assert.ok(own.some(({ dataset }) => dataset === 'state'), `${language}: a page for each state`);
    assert.equal(own.some(({ dataset }) => dataset === 'brand'), language === 'pt',
      `${language}: brands only in Portuguese`);
    for (const { route } of own) {
      const block = read(route).match(/<section class="road-source">[\s\S]*?<\/section>/)?.[0] ?? '';
      assert.match(block, sentence, route);
      assert.match(block, /20\d\d/, route);
    }
  }
  // The styles belong to these pages and to the calculators; each script belongs to the pages that have its controls.
  const pages = fs.readdirSync(out, { recursive: true }).filter((file) => file.endsWith('index.html'));
  const used = { styles: 0, pages: 0, tools: 0 };
  for (const file of pages) {
    const html = fs.readFileSync(path.join(out, file), 'utf8');
    const loads = (name) => new RegExp(`(?:src|href)="/assets/${name}\\.[a-f0-9]+\\.(?:js|css)"`).test(html);
    const [styles, page, tools] = [loads('roads'), loads('road-pages'), loads('road-tools')];
    assert.equal(styles, /data-road-page|class="tool-form"|class="calc-|data-road-freight/.test(html),
      `${file}: styles`);
    assert.equal(page, /data-road-search/.test(html), `${file}: search`);
    assert.equal(tools, /class="tool-form"|data-road-freight/.test(html), `${file}: calculators`);
    used.styles += styles; used.pages += page; used.tools += tools;
  }
  assert.ok(used.pages > 0 && used.tools > 0 && used.styles < pages.length, JSON.stringify(used));
});

// B-BR-LH12-05: white page, hairlines, one green accent, no fills in cards and no new art.
const foreign = (styles) => [
  ...[...styles.matchAll(/#([0-9a-f]{3,8})\b/gi)]
    .map(([colour, hex]) => [colour, hex.length < 6 ? [...hex] : hex.match(/../g)])
    .filter(([, [red, green, blue]]) => red !== green || green !== blue).map(([colour]) => colour),
  ...[...styles.matchAll(/(?:rgb|hsl|oklch|color)\w*\([^)]*\)|url\([^)]*\)|\w*-gradient\([^)]*\)/gi)]
    .map(([value]) => value).filter((value) => !/^rgb\(0 0 0 /.test(value)),
  ...[...styles.matchAll(/([^{}]*)\{([^}]*)\}/g)].filter(([, selector, body]) => /border-radius: 12px/.test(body) &&
    /background: (?!transparent|var\(--page\))/.test(body)).map(([, selector]) => `fill in ${selector.trim()}`),
];
test('the styles of the road pages bring no colour, picture or filled card of their own', () => {
  const styles = fs.readFileSync(path.join(root, 'static/assets/roads.css'), 'utf8');
  assert.match(styles, /var\(--accent\)/);
  assert.deepEqual(foreign(styles), []);
  for (const own of ['a { color: #0a0; }', 'a { color: #00aa01; }', 'a { background: url(/new.svg); }',
    'a { background: rgb(0 128 0); }', '.card { border-radius: 12px; background: #eee; }']) {
    assert.equal(foreign(styles + own).length, 1, own);
  }
});
