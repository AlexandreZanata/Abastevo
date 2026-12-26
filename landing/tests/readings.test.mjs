import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { build } from '../scripts/build.mjs';
import { checkDist } from '../scripts/check.mjs';
import { publicationDay } from '../scripts/content/readings.mjs';
import { loadSite, renderSitemap } from '../scripts/content/site.mjs';

const root = path.resolve(import.meta.dirname, '..');
const origin = 'https://127.0.0.1';
const directory = path.join(root, 'content/leituras');

function fixture(t) {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), 'readings-'));
  t.after(() => fs.rmSync(base, { recursive: true, force: true }));
  const readingsDir = path.join(base, 'content');
  fs.cpSync(directory, readingsDir, { recursive: true });
  const read = (name) => JSON.parse(fs.readFileSync(path.join(readingsDir, name + '.json'), 'utf8'));
  const articles = read('artigos');
  const glossary = read('glossario');
  const save = () => {
    for (const [name, data] of [['artigos', articles], ['glossario', glossary]]) {
      fs.writeFileSync(path.join(readingsDir, name + '.json'), JSON.stringify(data));
    }
  };
  const options = { readingsDir, projectRoot: root, outDir: path.join(base, 'out'), origin };
  const publish = () => {
    for (const item of [...articles, ...glossary]) item.humanReviewedOn = item.datePublished;
    save();
  };
  return { articles, glossary, save, publish, options };
}

test('only human-reviewed articles due in São Paulo reach pages, previews and sitemap', (t) => {
  const { articles, glossary, publish, options } = fixture(t);
  assert.equal(articles.length, 24);
  assert.equal(glossary.length, 60);
  assert.equal(publicationDay(new Date('2026-12-29T02:59:59Z')), '2026-12-28');
  assert.equal(publicationDay(new Date('2026-12-29T03:00:00Z')), '2026-12-29');
  publish();
  options.today = articles[0].datePublished;
  build(options);
  const read = (rel) => fs.readFileSync(path.join(options.outDir, rel), 'utf8');
  const sitemap = read('sitemap.xml');
  const first = '/artigos/' + articles[0].slug + '/';
  const later = '/artigos/' + articles[1].slug + '/';
  assert.ok(sitemap.includes(origin + first) && !sitemap.includes(origin + later));
  assert.ok(read('guias/index.html').includes('href="/artigos/"'));
  const body = read(first + 'index.html');
  assert.match(body, /inteligência artificial/i);
  assert.match(body, /article:published_time/);
  assert.equal(new Set([...body.matchAll(/href="\/precos\/(\w{2})\/"/g)].map((m) => m[1])).size, 27);
  assert.ok(!fs.existsSync(path.join(options.outDir, later)));
  assert.ok(!fs.existsSync(path.join(options.outDir, 'assets/social/artigos-' + articles[1].slug + '.png')));
  const entry = '/glossario/' + glossary[0].slug + '/';
  assert.ok(sitemap.includes(origin + entry));
  assert.ok(read('glossario/index.html').includes(entry));
  assert.match(read(entry + 'index.html'), /Fontes/);
});

test('late builds cannot release a missing review or assume historical source rights', (t) => {
  const { articles, publish, save, options } = fixture(t);
  publish();
  options.today = '2099-01-01';
  const routes = () => renderSitemap(loadSite(root, options), origin);
  articles[23].rightsEvidence = null;
  save();
  assert.equal((routes().match(/\/artigos\/[^/]+\/<\/loc>/g) || []).length, 23);
  articles[0].humanReviewedOn = null;
  save();
  assert.ok(!routes().includes('/artigos/' + articles[0].slug + '/'));
  assert.ok(!routes().includes('/artigos/' + articles[23].slug + '/'));
  articles[23].rightsEvidence = 'https://www.gov.br/anp/review-fixture';
  save();
  assert.ok(routes().includes('/artigos/' + articles[23].slug + '/'));
});

test('a bad date, overloaded week, lost source or broken guide fails even for a future draft', (t) => {
  const { articles, glossary, save, options } = fixture(t);
  const validate = () => loadSite(root, options);
  const last = articles.at(-1);
  const date = last.datePublished;
  last.datePublished = '2027-02-29';
  save();
  assert.throws(validate, /datePublished/);
  last.datePublished = articles[1].datePublished;
  save();
  assert.throws(validate, /cadence/);
  last.datePublished = date;
  const sources = last.sources;
  last.sources = [sources[0]];
  save();
  assert.throws(validate, /sources/);
  last.sources = sources;
  glossary[0].guide = '/guias/sem-destino/';
  save();
  assert.throws(validate, /guide/);
});

test('a reviewed calendar renders every eligible article and term in a valid public bundle', (t) => {
  const { articles, glossary, publish, options } = fixture(t);
  articles[23].rightsEvidence = null;
  publish();
  options.today = '2099-01-01';
  build(options);
  const report = checkDist({ distDir: options.outDir, origin });
  const entries = Array.from(loadSite(root, options).registry.values());
  assert.equal(report.pages, entries.length);
  assert.equal(entries.filter((page) => page.kind === 'article').length, 23);
  assert.equal(entries.filter((page) => page.kind === 'term').length, glossary.length);
  for (const page of entries.filter((entry) => entry.kind === 'article')) {
    assert.ok(new Set(page.links.filter((link) => link.kind === 'internal').map((link) => link.url)).size >= 10);
    assert.ok(fs.existsSync(path.join(options.outDir, 'assets/social/artigos-' + page.slug + '.png')));
  }
  t.diagnostic('Local reviewed fixture: ' + JSON.stringify(report));
});
