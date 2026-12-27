import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { build } from '../scripts/build.mjs';
import { checkDist } from '../scripts/check.mjs';
import { publicationDay } from '../scripts/content/readings.mjs';
import { loadSite, renderSitemap } from '../scripts/content/site.mjs';
import { readingFixture } from './fixtures/readings.mjs';

const root = path.resolve(import.meta.dirname, '..');
const origin = 'https://127.0.0.1';

function fixture(t) {
  const { readingsDir, outDir, ...data } = readingFixture(t);
  return { ...data, options: { readingsDir, projectRoot: root, outDir, origin } };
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

for (const approved of [false, true]) {
  test(`a bad date, overloaded week, lost source or broken guide fails in ${approved ? 'an approved calendar' : 'a future draft'}`, (t) => {
    const { articles, glossary, save, publish, options } = fixture(t);
    if (approved) publish();
    const validate = () => loadSite(root, options);
    const last = articles.at(-1);
    last.humanReviewedOn = null;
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
}

test('a correction dates its page, structured data, sitemap entry and index', (t) => {
  const { articles, glossary, publish, save, options } = fixture(t);
  publish();
  const [article, untouched] = articles;
  const [term] = glossary;
  options.today = '2027-02-01';
  article.correctedOn = '2027-01-20';
  term.correctedOn = '2027-02-01';
  save();
  build(options);
  const read = (rel) => fs.readFileSync(path.join(options.outDir, rel), 'utf8');
  const lastmod = (route) => read('sitemap.xml').split(`<loc>${origin}${route}</loc>`)[1].match(/<lastmod>([^<]+)/)[1];
  const page = (list, item) => read(`${list}/${item.slug}/index.html`);
  const newest = articles.map((item) => item.datePublished).filter((date) => date <= options.today).sort().at(-1);

  const html = page('artigos', article);
  assert.ok(html.includes(`<meta property="article:published_time" content="${article.datePublished}">`));
  assert.ok(html.includes('<meta property="article:modified_time" content="2027-01-20">'));
  assert.ok(html.includes('"dateModified":"2027-01-20"') || html.includes('"dateModified": "2027-01-20"'));
  assert.match(html, /<time datetime="2027-01-20">20 de janeiro de 2027<\/time>/);
  assert.match(page('glossario', term), /<time datetime="2027-02-01">/);
  assert.ok(page('artigos', untouched).includes(`<meta property="article:modified_time" content="${untouched.datePublished}">`));

  assert.equal(lastmod(`/artigos/${article.slug}/`), '2027-01-20');
  assert.equal(lastmod(`/artigos/${untouched.slug}/`), untouched.datePublished);
  assert.equal(lastmod(`/glossario/${term.slug}/`), '2027-02-01');
  assert.equal(lastmod('/glossario/'), '2027-02-01');
  assert.equal(lastmod('/artigos/'), ['2027-01-20', newest].sort().at(-1));
  article.correctedOn = '2027-02-01';
  save();
  assert.equal(loadSite(root, options).registry.get('/artigos/').lastmod, '2027-02-01');
});

test('a correction or a later source check needs a published, reviewed text and a past date', (t) => {
  const { articles, publish, save, options } = fixture(t);
  publish([articles[0], articles[1]]);
  const [article, , draft] = articles;
  const { datePublished } = article;
  const before = new Date(Date.parse(datePublished) - 864e5).toISOString().slice(0, 10);
  options.today = '2027-02-01';
  const load = (item, fields) => {
    const original = { ...item };
    Object.assign(item, fields);
    save();
    try {
      return loadSite(root, options).registry.get(`/artigos/${item.slug}/`);
    } finally {
      for (const key of Object.keys(fields)) delete item[key];
      Object.assign(item, original);
    }
  };

  const rechecked = load(article, { checkedOn: '2027-01-20' });
  assert.equal(rechecked.dateModified, datePublished);
  assert.match(rechecked.body, /Fontes consultadas em 20\/01\/2027/);
  assert.equal(load(article, { checkedOn: '2027-01-20', correctedOn: '2027-01-21' }).dateModified, '2027-01-21');
  assert.equal(load(article, { correctedOn: datePublished }).dateModified, datePublished);
  assert.equal(load(article, { correctedOn: options.today }).lastmod, options.today);
  assert.equal(load(article, { correctedOn: null }).lastmod, datePublished);

  for (const correctedOn of ['2027-02-02', before, '2027-02-30', 'ontem', '']) {
    assert.throws(() => load(article, { correctedOn }), /correction date/, String(correctedOn));
  }
  assert.throws(() => load(article, { checkedOn: '2027-02-02' }), /source date/);
  assert.ok(draft.datePublished < options.today && draft.humanReviewedOn === null);
  assert.throws(() => load(draft, { checkedOn: '2027-01-20' }), /source date/);
  assert.throws(() => load(draft, { correctedOn: '2027-01-20' }), /correction date/);
  // A text approved late still has to move its publication date first.
  assert.throws(() => load(draft, { humanReviewedOn: '2027-01-20' }), /review/);
  assert.throws(() => load(draft, { checkedOn: '2027-01-20', humanReviewedOn: '2027-01-20' }), /review/);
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
