import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';
import { buildSite } from '../scripts/build.mjs';
import { ethanolParity } from '../scripts/content/road-data.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');

const GUIDES = [
  { rel: 'guias/index.html', canonicalPath: '/guias/', h1: 'Guias sobre combustíveis' },
  { rel: 'guias/pesquisa-anp/index.html', canonicalPath: '/guias/pesquisa-anp/', h1: 'Como funciona a pesquisa semanal' },
  { rel: 'guias/etanol-ou-gasolina/index.html', canonicalPath: '/guias/etanol-ou-gasolina/', h1: 'Etanol ou gasolina' },
  { rel: 'guias/como-ler-precos/index.html', canonicalPath: '/guias/como-ler-precos/', h1: 'Como interpretar preços de combustíveis' },
];

const FORBIDDEN_CLAIMS = ['menor preço garantido', 'economia mágica', 'posto mais barato perto de você'];

test('guides content: pages exist with bounded titles, descriptions, breadcrumbs and truthful copy', () => {
  const tmpOut = path.join(root, '.test-guides-dist-' + Math.random().toString(36).slice(2, 8));
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });

    for (const guide of GUIDES) {
      const htmlPath = path.join(tmpOut, guide.rel);
      assert.ok(fs.existsSync(htmlPath), `Guide page must exist: ${guide.rel}`);
      const html = fs.readFileSync(htmlPath, 'utf8');

      const titleMatch = html.match(/<title>([^<]+)<\/title>/);
      assert.ok(titleMatch, `${guide.rel} must have <title>`);
      const titleLen = titleMatch[1].trim().length;
      assert.ok(titleLen >= 30 && titleLen <= 65, `${guide.rel} title length (${titleLen}) must be within [30, 65]`);

      const descMatch = html.match(/<meta\s+name="description"\s+content="([^"]+)"/);
      assert.ok(descMatch, `${guide.rel} must have meta description`);
      const descLen = descMatch[1].trim().length;
      assert.ok(descLen >= 110 && descLen <= 165, `${guide.rel} description length (${descLen}) must be within [110, 165]`);

      assert.ok(
        html.includes(`<link rel="canonical" href="https://abastevo.com.br${guide.canonicalPath}">`),
        `${guide.rel} must declare exact canonical URL`
      );

      assert.ok(html.includes('<nav class="site-crumb"'), `${guide.rel} must have breadcrumb nav`);
      assert.ok(/<nav class="site-crumb" aria-label="Caminho da página">/.test(html), `${guide.rel} breadcrumb nav must carry an accessible label`);
      assert.ok(html.includes('<a href="/">Início</a>'), `${guide.rel} breadcrumb must link Início`);
      assert.ok(html.includes('<main'), `${guide.rel} must use semantic <main>`);
      assert.ok(html.includes('<article'), `${guide.rel} must use semantic <article>`);
      assert.ok(html.includes(guide.h1), `${guide.rel} must contain expected H1 text`);
      assert.ok(html.includes('/guias/'), `${guide.rel} must reference guides hub`);

      for (const claim of FORBIDDEN_CLAIMS) {
        assert.ok(!html.toLowerCase().includes(claim), `${guide.rel} must not contain forbidden claim: ${claim}`);
      }
      assert.ok(!html.includes('document.cookie'), `${guide.rel} must not read cookies`);
    }

    const hub = fs.readFileSync(path.join(tmpOut, 'guias/index.html'), 'utf8');
    assert.ok(hub.includes('/guias/pesquisa-anp/'), 'hub must link pesquisa-anp guide');
    assert.ok(hub.includes('/guias/etanol-ou-gasolina/'), 'hub must link etanol-ou-gasolina guide');
    assert.ok(hub.includes('/guias/como-ler-precos/'), 'hub must link como-ler-precos guide');

    const etanol = fs.readFileSync(path.join(tmpOut, 'guias/etanol-ou-gasolina/index.html'), 'utf8');
    assert.ok(etanol.includes('<table'), 'etanol guide must include parity table');
    assert.ok(etanol.includes('<caption>'), 'parity table must have <caption>');
    assert.ok(etanol.includes('<th scope="col">'), 'parity table must use scoped column headers');

    const index = fs.readFileSync(path.join(tmpOut, 'index.html'), 'utf8');
    assert.ok(index.includes('href="/guias/"'), 'landing index must link guides hub');
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('fuel price and survey guides keep their primary citations in every locale', () => {
  const tmpOut = path.join(root, '.test-guides-citations-' + Math.random().toString(36).slice(2, 8));
  const guides = [
    {
      routes: ['/guias/como-ler-precos/', '/en/guides/how-to-read-fuel-prices/', '/es/guias/como-leer-los-precios/'],
      citations: [
        'https://www.planalto.gov.br/ccivil_03/_ato2019-2022/2021/decreto/d10634.htm',
        'https://www.in.gov.br/web/dou/-/resolucao-anp-n-948-de-5-de-outubro-de-2023-515293933',
      ],
      obsolete: /858\/2021/,
    },
    {
      routes: ['/guias/pesquisa-anp/', '/en/guides/anp-weekly-price-survey/', '/es/guias/encuesta-semanal-anp/'],
      citations: [
        'https://www.gov.br/anp/pt-br/acesso-a-informacao/transparencia/rg/relatorio-gestao-2025.pdf',
        'https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/precos-revenda-e-de-distribuicao-combustiveis/arquivos-metodologia/metodologia-coleta.pdf',
      ],
      obsolete: /amostragem probabilística estratificada|stratified probability sampling|muestreo probabilístico estratificado/,
    },
  ];
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    const sitemap = fs.readFileSync(path.join(tmpOut, 'sitemap.xml'), 'utf8');
    for (const { routes, citations, obsolete } of guides) {
      for (const route of routes) {
        const html = fs.readFileSync(path.join(tmpOut, route.slice(1), 'index.html'), 'utf8');
        const article = html.match(/<article\b[\s\S]*?<\/article>/)?.[0] || '';
        for (const url of citations) {
          assert.ok(article.includes(`href="${url}"`), `${route} must cite ${url} in the article`);
        }
        assert.doesNotMatch(article, obsolete, `${route} must omit the superseded claim`);
        assert.ok(sitemap.includes(`<loc>https://abastevo.com.br${route}</loc>`), `${route} remains indexable`);
      }
    }
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

// The three authored HTML guides follow the generated ones: byline and dates,
// then the answer, then the text, then the sources (guides.md, section 2).
test('authored guides open with dates and the answer, and end with their official sources', () => {
  const tmpOut = path.join(root, '.test-guides-answer-' + Math.random().toString(36).slice(2, 8));
  const manifest = JSON.parse(fs.readFileSync(path.join(root, 'content', 'manifest.json'), 'utf8'));
  const authored = manifest.staticPages.filter((page) => page.guide);
  assert.deepEqual(authored.map((page) => page.route).sort(), ['/guias/como-ler-precos/', '/guias/etanol-ou-gasolina/', '/guias/pesquisa-anp/']);
  const read = (route) => fs.readFileSync(path.join(tmpOut, route.slice(1), 'index.html'), 'utf8');
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    for (const { route, lastmod } of authored) {
      const html = read(route);
      const opening = html.match(/<h1>[^<]+<\/h1>\s*<p class="article-meta">Por <a href="\/sobre\/">Equipe abastevo<\/a> · Publicado em <time datetime="([^"]+)">[^<]+<\/time> · Atualizado em <time datetime="([^"]+)">[^<]+<\/time><\/p>\s*<div class="guide-callout callout-resumo"><p><strong>Resposta rápida:<\/strong>/);
      assert.ok(opening, `${route} opens with the byline, the dates and the answer`);
      const node = JSON.parse(html.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])['@graph'].find((entry) => entry['@type'] === 'TechArticle');
      assert.deepEqual(opening.slice(1, 3), [node.datePublished, node.dateModified], `${route} shows the dates of its data`);
      assert.equal(node.dateModified, lastmod, `${route} follows the manifest date`);
      for (const role of ['author', 'publisher']) assert.equal(node[role].name, 'Equipe abastevo', `${route} ${role}`);
      const list = html.match(/<h2 id="fontes">Fontes<\/h2>\s*<ul>([\s\S]*?)<\/ul>/)?.[1] || '';
      const sources = [...list.matchAll(/<li><a href="(https:\/\/[^"]+)" rel="noopener">([^<]+)<\/a>/g)].map(([, url, name]) => ({ '@type': 'CreativeWork', name, url }));
      assert.ok(sources.length >= 2 && sources.every(({ name }) => name.length > 20), `${route} names its sources`);
      assert.deepEqual(node.citation, sources, `${route} cites what it shows`);
    }
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('translated guides describe the captures of the Portuguese page with the same dates', () => {
  const tmpOut = path.join(root, '.test-guides-captures-' + Math.random().toString(36).slice(2, 8));
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    const read = (route) => fs.readFileSync(path.join(tmpOut, route, 'index.html'), 'utf8').replace(/\s+/g, ' ');
    const [, from, to] = read('guias/pesquisa-anp').match(/alt="[^"]*semana (\d+)–(\d+) dez\. 2026 marcada como atual/);
    assert.match(read('en/guides/anp-weekly-price-survey'), new RegExp(`week of December ${from} to ${to}, 2026 marked as current`));
    assert.match(read('es/guias/encuesta-semanal-anp'), new RegExp(`semana del ${from} al ${to} de diciembre de 2026 marcada como actual`));
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('the ethanol guide states only sourced figures, equal in every language', () => {
  const tmpOut = path.join(root, '.test-guides-ethanol-' + Math.random().toString(36).slice(2, 8));
  const { vehicles, edition } = JSON.parse(fs.readFileSync(path.join(root, '../backend/internal/modules/roadcost/snapshot/vehicles.json'), 'utf8'));
  const ratios = vehicles.map((car) => ethanolParity(car, 'city')).filter(Boolean).map((ratio) => Math.round(ratio * 100));
  const usual = ratios.filter((ratio) => ratio >= 68 && ratio <= 73).length / ratios.length;
  assert.ok(usual > 0.9, 'the usual range still covers more than nine in ten cars');
  const figures = [edition, ratios.length, Math.min(...ratios), Math.max(...ratios), 68, 73].map(String);
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    const read = (route) => fs.readFileSync(path.join(tmpOut, route.slice(1), 'index.html'), 'utf8');
    for (const route of ['/guias/etanol-ou-gasolina/', '/en/guides/ethanol-or-gasoline/', '/es/guias/etanol-o-gasolina/']) {
      const html = read(route);
      // The editorial policy asks for a note when a correction changes the meaning.
      const note = html.match(/<p><strong>(?:Correção|Correction|Corrección) [^<]*2026:<\/strong>[^<]*<\/p>/)?.[0];
      assert.match(note, /72 ?%[\s\S]*75 ?%[\s\S]*66 ?%[\s\S]*68 ?%/, `${route} says which figures it replaced`);
      const text = html.replace(note, '').match(/<article\b[\s\S]*?<\/article>/)[0].replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ');
      for (const figure of figures) assert.match(text, new RegExp(`(?<![\\d,.])${figure}(?!\\d)`), `${route} states ${figure}`);
      // ANP made this calculation for the blend of 2024, and the share changed later.
      assert.match(text, /2024[^.]*27 ?%[^.]*0[.,]7191/, `${route} states the energy factor of ANP with its year and blend`);
      assert.doesNotMatch(text, /MJ|RON|75 ?%|66 ?%/, `${route} keeps no figure without a source`);
      for (const source of ['https://www.gov.br/anp/', 'https://www.gov.br/inmetro/', 'https://www.gov.br/mme/pt-br/assuntos/conselhos-e-comites/cnpe/']) assert.ok(html.includes(`href="${source}`), `${route} links ${source}`);
      assert.doesNotMatch(html, /boletins-anp\/boletins\//, `${route} uses the address of the bulletin that answers every client`);
      if (route !== '/guias/etanol-ou-gasolina/') assert.ok(!html.includes('href="/guias/como-calcular-consumo-medio/"'), `${route} links the translated consumption guide`);
      assert.match(html, /<meta name="robots" content="index,follow/, `${route} stays indexable`);
    }
    for (const route of ['/guias/etanol-ou-gasolina/', '/ferramentas/etanol-ou-gasolina/']) {
      assert.ok(read(route).match(/<main[\s\S]*?<\/main>/)[0].includes('href="/precos/etanol-ou-gasolina/"'), `${route} links the ratio by state and city`);
    }
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('guides schemas and discovery: JSON-LD graphs, sitemap and llms.txt', () => {
  const tmpOut = path.join(root, '.test-guides-schema-' + Math.random().toString(36).slice(2, 8));
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });

    for (const guide of GUIDES) {
      const html = fs.readFileSync(path.join(tmpOut, guide.rel), 'utf8');
      const blocks = Array.from(html.matchAll(/<script\s+type="application\/ld\+json">([\s\S]*?)<\/script>/g));
      assert.ok(blocks.length >= 1, `${guide.rel} must embed JSON-LD`);
      const ids = new Set();
      let hasArticle = false;
      let hasBreadcrumbs = false;
      for (const block of blocks) {
        const parsed = JSON.parse(block[1].trim());
        assert.ok(parsed['@context'], `${guide.rel} JSON-LD must declare @context`);
        const nodes = parsed['@graph'] && Array.isArray(parsed['@graph']) ? parsed['@graph'] : [parsed];
        for (const node of nodes) {
          if (node['@id']) {
            assert.ok(!ids.has(node['@id']), `${guide.rel} JSON-LD duplicate @id: ${node['@id']}`);
            ids.add(node['@id']);
          }
          if (node['@type'] === 'Article' || node['@type'] === 'TechArticle' || node['@type'] === 'CollectionPage') hasArticle = true;
          if (node['@type'] === 'BreadcrumbList') hasBreadcrumbs = true;
        }
      }
      assert.ok(hasArticle, `${guide.rel} JSON-LD must include Article/TechArticle/CollectionPage`);
      assert.ok(hasBreadcrumbs, `${guide.rel} JSON-LD must include BreadcrumbList`);
      assert.ok(!html.includes('aggregateRating'), `${guide.rel} must not fabricate ratings`);
      assert.ok(!html.includes('"review"'), `${guide.rel} must not fabricate reviews`);
      assert.ok(html.includes('<meta name="twitter:card" content="summary_large_image">'), `${guide.rel} must use Twitter large card`);
    }

    const sitemap = fs.readFileSync(path.join(tmpOut, 'sitemap.xml'), 'utf8');
    for (const guide of GUIDES) {
      assert.ok(sitemap.includes(`<loc>https://abastevo.com.br${guide.canonicalPath}</loc>`), `sitemap must list ${guide.canonicalPath}`);
    }
    for (const guide of GUIDES) {
      assert.match(
        sitemap,
        new RegExp(`<loc>https://abastevo\\.com\\.br${guide.canonicalPath}</loc>\\s*<lastmod>\\d{4}-\\d{2}-\\d{2}</lastmod>`),
        `sitemap must date ${guide.canonicalPath} with its content lastmod`
      );
    }
    assert.ok(!sitemap.includes('404.html'), 'sitemap must not list 404 page');

    const llms = fs.readFileSync(path.join(tmpOut, 'llms.txt'), 'utf8');
    assert.ok(llms.includes('/guias/'), 'llms.txt must reference guides hub');

    // SEO-21: "Fontes" links become Article citation entries.
    const articleNode = (rel) => {
      const html = fs.readFileSync(path.join(tmpOut, rel), 'utf8');
      for (const block of html.matchAll(/<script\s+type="application\/ld\+json">([\s\S]*?)<\/script>/g)) {
        const parsed = JSON.parse(block[1].trim());
        const nodes = parsed['@graph'] && Array.isArray(parsed['@graph']) ? parsed['@graph'] : [parsed];
        const article = nodes.find((node) => node['@type'] === 'Article' || node['@type'] === 'TechArticle');
        if (article) return article;
      }
      return null;
    };
    const icmsArticle = articleNode('guias/icms-sobre-combustiveis/index.html');
    assert.ok(Array.isArray(icmsArticle?.citation), 'guide with Fontes must carry citation');
    assert.ok(icmsArticle.citation.every((source) => source['@type'] === 'CreativeWork' && source.name && source.url.startsWith('https://')), 'citation entries must be named https CreativeWork');
    assert.ok(icmsArticle.citation.some((source) => source.url.includes('planalto.gov.br')), 'ICMS citation must include Planalto');
    const authoredArticle = articleNode('guias/etanol-ou-gasolina/index.html');
    assert.ok(authoredArticle, 'authored guide must still emit Article');
    assert.ok(authoredArticle.citation.some((source) => source.url.startsWith('https://www.gov.br/inmetro/')), 'authored guide must carry its Fontes');
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('guides budgets: CSS/JS within limits and each guide page transfer under 500 KiB', () => {
  const tmpOut = path.join(root, '.test-guides-budget-' + Math.random().toString(36).slice(2, 8));
  try {
    buildSite({ projectRoot: root, outDir: tmpOut, canonicalOrigin: 'https://abastevo.com.br', storeState: 'prelaunch' });
    const assetsDir = path.join(tmpOut, 'assets');
    const assetFiles = fs.readdirSync(assetsDir);
    const cssFile = assetFiles.find((f) => /^styles\.[a-f0-9]{8}\.css$/.test(f));
    const jsFile = assetFiles.find((f) => /^main\.[a-f0-9]{8}\.js$/.test(f));
    assert.ok(cssFile, 'fingerprinted CSS must exist');
    assert.ok(jsFile, 'fingerprinted JS must exist');
    assert.ok(zlib.gzipSync(fs.readFileSync(path.join(assetsDir, cssFile))).length <= 25 * 1024, 'CSS gzipped must stay within 25 KiB');
    assert.ok(zlib.gzipSync(fs.readFileSync(path.join(assetsDir, jsFile))).length <= 10 * 1024, 'JS gzipped must stay within 10 KiB');

    for (const guide of GUIDES) {
      const size = fs.statSync(path.join(tmpOut, guide.rel)).size;
      assert.ok(size <= 500 * 1024, `${guide.rel} transfer (${size} bytes) must stay under 500 KiB`);
    }
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});
