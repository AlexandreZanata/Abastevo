import fs from 'node:fs';
import { createHash } from 'node:crypto';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';
import { validateAssetLinks } from './assetlinks.mjs';
import { readIndexNowKey } from './indexnow.mjs';
import { isPortalRoute } from './content/data.mjs';
import { loadLocales } from './content/i18n.mjs';
import { crumbErrors, headerErrors, loadHeaderContract } from './site-contract.mjs';
import { loadPageContract, openingErrors } from './page-contract.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

// Portal data routes, feeds and sitemaps that llms.txt must name, one line each.
export const LLMS_DATA_ROUTES = ['/precos/', '/consultar/', '/metodologia/', '/fiscalizacao/', '/dados/', '/curiosidades/',
  '/forum/', '/guias/feed.xml', '/forum/feed.xml', '/sitemap.xml', '/sitemap-portal.xml'];
// Real size plus about 25%: a generated list must not bury the citation and the data.
const LLMS_MAX_BYTES = 21_500;
const DEFAULT_ROOT = path.resolve(__dirname, '..');
const HTML_PAGE_BUDGET = 200 * 1024;
// Bundles copied into dist by the release workflow after this check runs.
const FOREIGN_BUNDLES = new Set(['admin', 'empresas']);

export function listHtmlPages(distDir) {
  const pages = [];
  const walk = (rel) => {
    const entries = fs.readdirSync(path.join(distDir, rel), { withFileTypes: true })
      .sort((a, b) => a.name.localeCompare(b.name));
    for (const entry of entries) {
      const child = rel === '' ? entry.name : `${rel}/${entry.name}`;
      if (entry.isDirectory()) {
        if (rel === '' && (FOREIGN_BUNDLES.has(entry.name) || entry.name === 'assets')) continue;
        walk(child);
      } else if (entry.name.endsWith('.html')) {
        pages.push(child);
      }
    }
  };
  walk('');
  return pages;
}

export function routeForHtml(rel) {
  if (rel === 'index.html') return '/';
  if (rel.endsWith('/index.html')) return `/${rel.slice(0, -'index.html'.length)}`;
  return `/${rel}`;
}

function directorySize(dir) {
  let total = 0;
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    total += entry.isDirectory() ? directorySize(full) : fs.statSync(full).size;
  }
  return total;
}

export function checkDist(options = {}) {
  const root = options.projectRoot || DEFAULT_ROOT;
  const distDir = options.distDir || path.join(root, 'dist');
  const origin = (options.origin || 'https://abastevo.com.br').replace(/\/$/, '');
  const localeRegistry = loadLocales(root);
  const defaultLanguage = localeRegistry.locales.find((locale) => locale.code === localeRegistry.default).hreflang;
  const localePrefixes = localeRegistry.locales
    .filter((locale) => locale.prefix !== '')
    .map((locale) => ({ prefix: locale.prefix, htmlLang: locale.htmlLang }));
  // A reduced test site has fewer translations and says which entries change.
  const headerContract = options.headerContract || loadHeaderContract();
  const pageContract = loadPageContract(root);
  const errors = [];

  if (!fs.existsSync(distDir)) {
    throw new Error(`dist directory does not exist at ${distDir}. Run build first.`);
  }

  // 1. Required files inventory
  const requiredFiles = [
    'index.html',
    'privacidade/index.html',
    'excluir-conta/index.html',
    'termos/index.html',
    'regulamento-abastevo-coins/index.html',
    'como-usar/index.html',
    'como-usar/escolher-cidade/index.html',
    'como-usar/precos-do-posto/index.html',
    'como-usar/comunidade/index.html',
    'como-usar/conta-e-privacidade/index.html',
    'como-usar/fotografar-preco/index.html',
    'como-usar/denunciar-abuso/index.html',
    'como-usar/veiculos/index.html',
    'como-usar/offline-e-recuperacao/index.html',
    'como-usar/ajuda-e-regras/index.html',
    'como-usar/precos-anp/index.html',
    'como-usar/semanas-anp/index.html',
    'como-usar/historico/index.html',
    'como-usar/postos/index.html',
    'como-usar/minhas-contribuicoes/index.html',
    'como-usar/perfil-do-posto/index.html',
    'como-usar/configuracoes/index.html',
    'contribuidores/index.html',
    'chamados/index.html',
    '404.html',
    'robots.txt',
    'sitemap.xml',
    'guias/feed.xml',
    'site.webmanifest',
    '_headers',
    '_redirects',
    'llms.txt',
    '.well-known/security.txt',
    '.well-known/assetlinks.json',
    'favicon.ico',
    'assets/brand/favicon.svg',
    'assets/brand/apple-touch-icon.png',
    'assets/brand/icon-192.png',
    'assets/brand/icon-512.png',
    'assets/brand/og-image-v1.png',
  ];

  for (const file of requiredFiles) {
    const full = path.join(distDir, file);
    if (!fs.existsSync(full)) {
      errors.push(`Missing required file in dist: ${file}`);
    }
  }

  // B-BR-SHARE-04: App Links statements stay well formed.
  const assetLinksPath = path.join(distDir, '.well-known', 'assetlinks.json');
  if (fs.existsSync(assetLinksPath)) {
    try {
      validateAssetLinks(fs.readFileSync(assetLinksPath, 'utf8'));
    } catch (err) {
      errors.push(err.message);
    }
  }

  // Check OG image budget (<= 300 KiB)
  const ogImgPath = path.join(distDir, 'assets', 'brand', 'og-image-v1.png');
  if (fs.existsSync(ogImgPath)) {
    const stat = fs.statSync(ogImgPath);
    if (stat.size > 300 * 1024) {
      errors.push(`og-image-v1.png (${stat.size} bytes) exceeds 300 KiB budget`);
    }
  }

  // 2. Locate fingerprinted CSS and JS
  const assetsDir = path.join(distDir, 'assets');
  let cssFile = null;
  let jsFile = null;

  if (fs.existsSync(assetsDir)) {
    const assetFiles = fs.readdirSync(assetsDir);
    cssFile = assetFiles.find((f) => /^styles\.[a-f0-9]{8}\.css$/.test(f));
    jsFile = assetFiles.find((f) => /^main\.[a-f0-9]{8}\.js$/.test(f));
  }

  if (!cssFile) {
    errors.push('Missing fingerprinted CSS (expected styles.[hash].css in dist/assets/)');
  }
  if (!jsFile) {
    errors.push('Missing fingerprinted JS (expected main.[hash].js in dist/assets/)');
  }

  // 3. Inspect every emitted landing page: metadata bounds, unique titles and
  // descriptions, self-canonical on the configured origin, JSON-LD validity,
  // asset references and internal links. Portal routes are owned by the
  // separately generated portal artifact (backend portalgen) and merged at the
  // static edge, so links into them are allowlisted as external to the landing.
  const htmlPages = listHtmlPages(distDir);
  const seenTitles = new Map();
  const seenDescriptions = new Map();
  const indexableRoutes = new Set();
  const emittedRoutes = new Set();
  const hreflangsByRoute = new Map();
  const homePages = new Map();
  for (const { prefix } of localeRegistry.locales) {
    const homeFile = path.join(distDir, prefix, 'index.html');
    if (fs.existsSync(homeFile)) homePages.set(`${prefix}/`, fs.readFileSync(homeFile, 'utf8'));
  }
  let toolsFile = null;

  for (const rel of htmlPages) {
    const full = path.join(distDir, rel);
    const content = fs.readFileSync(full, 'utf8');
    const route = routeForHtml(rel);
    const isIndexable = !/<meta\s+name="robots"\s+content="[^"]*noindex/i.test(content);
    if (isIndexable) indexableRoutes.add(route);
    emittedRoutes.add(route);

    // SEO-26: a locale page declares the language of its prefix.
    for (const { prefix, htmlLang } of localePrefixes) {
      if (route === `${prefix}/` || route.startsWith(`${prefix}/`)) {
        const lang = content.match(/<html\s+lang="([^"]*)"/)?.[1];
        if (lang !== htmlLang) errors.push(`${rel} html lang ${lang ?? '(missing)'} does not match ${prefix} (${htmlLang})`);
      }
    }

    const hreflangs = [...content.matchAll(/<link\s+rel="alternate"\s+hreflang="([^"]+)"\s+href="([^"]+)">/g)]
      .map((match) => ({ hreflang: match[1], href: match[2] }));
    if (hreflangs.length > 0) {
      if (!isIndexable) errors.push(`${rel} is noindex and must not declare hreflang`);
      hreflangsByRoute.set(route, hreflangs);
    }

    // B-BR-SEO-76 and B-BR-SEO-77: whole header, current entry, one breadcrumb.
    const pageLocale = localeRegistry.locales.find(({ prefix }) => prefix && route.startsWith(`${prefix}/`))?.code ?? localeRegistry.default;
    for (const error of [...headerErrors(content, route, headerContract[pageLocale]), ...crumbErrors(content)]) errors.push(`${rel} ${error}`);
    for (const error of openingErrors(content, route, pageContract)) errors.push(`${rel} ${error}`);

    if (content.length > HTML_PAGE_BUDGET) {
      errors.push(`${rel} (${content.length} bytes) exceeds the ${HTML_PAGE_BUDGET}-byte HTML page budget`);
    }

    if (route === '/mercado/pro/') {
      if (!content.includes('id="mapa"') || !content.includes('id="comparacao"') || !content.includes('id="conta"') ||
          !content.includes('Sem cartão') || !/src="\/assets\/market-pro\.[a-f0-9]{8}\.js"/.test(content)) {
        errors.push('Mercado Pro tools or trial missing');
      }
    } else if (route.startsWith('/mercado/modelos/')) {
      const marker = route === '/mercado/modelos/' ? 'id="model-find"' : 'id="distribuicao"';
      if (!content.includes(marker) || (content.match(/<h1\b/g) || []).length !== 1 ||
          !content.includes('"BreadcrumbList"') || !content.includes('/assets/social/mercado.png') ||
          !/src="\/assets\/market-models\.[a-f0-9]{8}\.js"/.test(content)) {
        errors.push(`${rel} lacks model data or navigation`);
      }
    } else if (route.startsWith('/mercado/')) {
      if ((content.match(/<h1\b/g) || []).length !== 1 || !content.includes('"BreadcrumbList"') ||
          !content.includes('data-market-search') || !content.includes('class="market-history"') ||
          !content.includes('/assets/social/mercado.png') || !/src="\/assets\/market\.[a-f0-9]{8}\.js"/.test(content)) {
        errors.push(`${rel} lacks the required market content`);
      }
    }

    // Title length check (25 - 65 chars)
    const titleMatch = content.match(/<title>([^<]+)<\/title>/);
    if (!titleMatch) {
      errors.push(`${rel} is missing <title> tag`);
    } else {
      const title = titleMatch[1].trim();
      if (title.length < 25 || title.length > 65) {
        errors.push(`${rel} <title> length (${title.length}) outside target bounds [25, 65]`);
      }
      if (isIndexable) {
        if (seenTitles.has(title)) errors.push(`${rel} duplicates the <title> of ${seenTitles.get(title)}: "${title}"`);
        seenTitles.set(title, rel);
      }
    }

    if (isIndexable) {
      // Description length check (110 - 165 chars for indexable pages)
      const descMatch = content.match(/<meta\s+name="description"\s+content="([^"]+)"/);
      if (!descMatch) {
        errors.push(`${rel} is missing meta description`);
      } else {
        // Bounds apply to the text, not to its escaping: an apostrophe is one
        // character although the page carries it as `&#39;`.
        const desc = descMatch[1].trim()
          .replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&');
        if (desc.length < 110 || desc.length > 165) {
          errors.push(`${rel} meta description length (${desc.length}) outside target bounds [110, 165]`);
        }
        if (seenDescriptions.has(desc)) errors.push(`${rel} duplicates the meta description of ${seenDescriptions.get(desc)}`);
        seenDescriptions.set(desc, rel);
      }

      // Self-canonical on the configured origin, mirrored by og:url.
      const canonicals = [...content.matchAll(/<link\s+rel="canonical"\s+href="([^"]+)"/g)].map((m) => m[1]);
      const expected = `${origin}${route}`;
      if (canonicals.length !== 1) {
        errors.push(`${rel} must declare exactly one canonical link (found ${canonicals.length})`);
      } else if (canonicals[0] !== expected) {
        errors.push(`${rel} canonical ${canonicals[0]} is not the self URL ${expected}`);
      }
      const ogUrl = content.match(/<meta\s+property="og:url"\s+content="([^"]+)"/);
      if (ogUrl && ogUrl[1] !== expected) {
        errors.push(`${rel} og:url ${ogUrl[1]} does not match ${expected}`);
      }
    } else if (/rel="canonical"/.test(content)) {
      errors.push(`${rel} is noindex and must not declare a canonical URL`);
    }

    // Check JSON-LD validity
    const jsonLdMatches = Array.from(content.matchAll(/<script\s+type="application\/ld\+json">([\s\S]*?)<\/script>/g));
    for (const jsonLdMatch of jsonLdMatches) {
      const rawJson = jsonLdMatch[1].trim();
      try {
        const parsed = JSON.parse(rawJson);
        if (!parsed['@context']) {
          errors.push(`${rel} JSON-LD missing @context`);
        }
        // Graph ID uniqueness
        if (parsed['@graph'] && Array.isArray(parsed['@graph'])) {
          const ids = new Set();
          for (const node of parsed['@graph']) {
            if (!node['@type']) errors.push(`${rel} JSON-LD graph node without @type`);
            if (node['@id']) {
              if (ids.has(node['@id'])) {
                errors.push(`${rel} JSON-LD contains duplicate @id: ${node['@id']}`);
              }
              ids.add(node['@id']);
            }
          }
        } else if (!parsed['@type']) {
          errors.push(`${rel} JSON-LD without @type`);
        }
      } catch (err) {
        errors.push(`${rel} has malformed JSON-LD: ${err.message}`);
      }
    }

    // No inline executable scripts (CSP script-src 'self'); JSON-LD and the
    // calculator data block are data, not code.
    for (const script of content.matchAll(/<script\b([^>]*)>([\s\S]*?)<\/script>/g)) {
      const attrs = script[1];
      if (/type="application\/ld\+json"/.test(attrs)) continue;
      if (/type="application\/json"/.test(attrs)) {
        const id = attrs.match(/\bid="(tool-i18n|road-i18n)"/)?.[1];
        if (!id) {
          errors.push(`${rel} has an unexpected inline JSON block`);
        } else {
          try {
            JSON.parse(script[2]);
          } catch (err) {
            errors.push(`${rel} has malformed ${id} JSON: ${err.message}`);
          }
          // Lists the page scripts load by name must be published with it.
          for (const [list] of script[2].matchAll(/\/assets\/[a-z0-9.-]+\.json/g)) {
            if (!fs.existsSync(path.join(distDir, list))) errors.push(`${rel} names a missing data list: ${list}`);
          }
        }
        continue;
      }
      if (!/\bsrc="\/assets\/[a-z-]+\.[a-f0-9]{8}\.js"/.test(attrs) || script[2].trim() !== '') {
        errors.push(`${rel} has an inline or non-fingerprinted script`);
      }
    }
    if (/\son[a-z]+\s*=\s*"/i.test(content)) {
      errors.push(`${rel} has an inline event handler attribute`);
    }

    // Check CSS and JS references if applicable
    if (rel !== '404.html') {
      if (cssFile && !content.includes(`/assets/${cssFile}`)) {
        errors.push(`${rel} does not reference fingerprinted CSS (/assets/${cssFile})`);
      }
      if (jsFile && !content.includes(`/assets/${jsFile}`)) {
        errors.push(`${rel} does not reference fingerprinted JS (/assets/${jsFile})`);
      }
    }
    const toolsRef = content.match(/\/assets\/(tools\.[a-f0-9]{8}\.js)/);
    if (toolsRef) toolsFile = toolsRef[1];
    if (/data-tool="/.test(content) && !toolsRef) {
      errors.push(`${rel} has a calculator form but does not load the fingerprinted tools module`);
    }

    if (/data-road-(?:trip|freight|car|search)/.test(content) && !/src="\/assets\/road-(?:tools|pages)\.[a-f0-9]{8}\.js"/.test(content)) {
      errors.push(`${rel} has a road-cost form but does not load its module`);
    }

    // In-page anchors resolve.
    for (const anchor of content.matchAll(/href="#([^"]+)"/g)) {
      if (!content.includes(`id="${anchor[1]}"`)) errors.push(`${rel} has a dead in-page anchor #${anchor[1]}`);
    }

    // Internal links and resources resolve to emitted files or portal routes.
    const srcMatches = Array.from(content.matchAll(/(?:src|href)="(\/(?!\/)[^"]*)"/g));
    for (const match of srcMatches) {
      const [pathAndQuery, hash] = match[1].split('#');
      const resourcePath = pathAndQuery.split('?')[0];
      if (hash && homePages.has(resourcePath) && !homePages.get(resourcePath).includes(`id="${hash}"`)) {
        errors.push(`${rel} links to a missing home anchor ${resourcePath}#${hash}`);
      }
      if (isPortalRoute(resourcePath, localeRegistry.locales)) continue;
      // The release stages business-web after this check. Only its public entry
      // point and pilot request are linked. Keep checking assets and every
      // deeper route.
      if (match[0] === 'href="/empresas/"' || match[0] === 'href="/empresas/criar/"') continue;
      let diskTarget;
      if (resourcePath === '/') {
        diskTarget = path.join(distDir, 'index.html');
      } else if (resourcePath.endsWith('/')) {
        diskTarget = path.join(distDir, resourcePath, 'index.html');
      } else {
        diskTarget = path.join(distDir, resourcePath);
      }
      if (!fs.existsSync(diskTarget)) {
        errors.push(`${rel} references nonexistent local resource: ${resourcePath}`);
      }
    }
  }

  if (!toolsFile) {
    errors.push('Missing fingerprinted calculators module (expected tools.[hash].js referenced by tool pages)');
  }

  // 4. Sitemap and Robots validation
  const sitemapPath = path.join(distDir, 'sitemap.xml');
  let sitemapUrls = 0;
  const listed = new Set();
  if (fs.existsSync(sitemapPath)) {
    const sitemapContent = fs.readFileSync(sitemapPath, 'utf8');
    if (!sitemapContent.startsWith('<?xml') || !sitemapContent.includes('<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">')) {
      errors.push('sitemap.xml is not a valid urlset');
    }
    if (sitemapContent.includes('404.html')) {
      errors.push('sitemap.xml must not include 404 page');
    }
    if (/<(priority|changefreq)>/.test(sitemapContent)) {
      errors.push('sitemap.xml must not declare priority or changefreq');
    }
    const entries = [...sitemapContent.matchAll(/<url>\s*<loc>([^<]+)<\/loc>\s*(?:<lastmod>([^<]+)<\/lastmod>\s*)?<\/url>/g)];
    const blocks = (sitemapContent.match(/<url>/g) || []).length;
    if (entries.length !== blocks) errors.push('sitemap.xml has malformed <url> entries');
    sitemapUrls = entries.length;
    for (const [, loc, lastmod] of entries) {
      if (!loc.startsWith(`${origin}/`)) {
        errors.push(`sitemap.xml loc ${loc} is not on the configured origin ${origin}`);
        continue;
      }
      const route = loc.slice(origin.length);
      if (listed.has(route)) errors.push(`sitemap.xml lists ${route} twice`);
      listed.add(route);
      if (!indexableRoutes.has(route)) errors.push(`sitemap.xml lists ${route}, which is not an emitted indexable landing page`);
      if (!lastmod || !/^\d{4}-\d{2}-\d{2}$/.test(lastmod) || Number.isNaN(Date.parse(`${lastmod}T00:00:00Z`))) {
        errors.push(`sitemap.xml entry ${route} needs a YYYY-MM-DD lastmod`);
      }
    }
    for (const route of indexableRoutes) {
      if (!listed.has(route)) errors.push(`indexable page ${route} is missing from sitemap.xml`);
    }
  }

  // SEO-26: hreflang must be reciprocal, carry one x-default and point only to
  // emitted, indexable pages in the same sitemap.
  for (const [route, links] of hreflangsByRoute) {
    const self = links.filter((link) => link.hreflang !== 'x-default' && link.href === `${origin}${route}`);
    if (self.length !== 1) errors.push(`${route} must list itself exactly once in hreflang`);
    const xDefaults = links.filter((link) => link.hreflang === 'x-default');
    if (xDefaults.length !== 1) {
      errors.push(`${route} needs exactly one x-default hreflang`);
    } else {
      const xd = xDefaults[0].href;
      if (!links.some((link) => link.hreflang !== 'x-default' && link.href === xd)) {
        errors.push(`${route} hreflang x-default (${xd}) must match a group link`);
      }
      const xdRoute = xd.startsWith(`${origin}/`) ? xd.slice(origin.length) : xd;
      // Two-letter slugs such as /ia/ are pages unless registered as locale prefixes.
      if (localePrefixes.some(({ prefix }) => xdRoute === prefix || xdRoute.startsWith(`${prefix}/`))
          || !links.some((link) => link.hreflang === defaultLanguage && link.href === xd)) {
        errors.push(`${route} hreflang x-default (${xd}) must point to the unprefixed default locale`);
      }
    }
    for (const link of links) {
      if (!link.href.startsWith(`${origin}/`)) {
        errors.push(`${route} hreflang ${link.hreflang} is not on the configured origin: ${link.href}`);
        continue;
      }
      const target = link.href.slice(origin.length);
      if (!emittedRoutes.has(target)) {
        errors.push(`${route} hreflang ${link.hreflang} points to missing page ${target}`);
      } else if (!indexableRoutes.has(target)) {
        errors.push(`${route} hreflang ${link.hreflang} points to noindex page ${target}`);
      } else if (!listed.has(target)) {
        errors.push(`${route} hreflang ${link.hreflang} points to ${target}, which is not in the sitemap`);
      }
      if (link.hreflang !== 'x-default' && self.length === 1) {
        const back = (hreflangsByRoute.get(target) || [])
          .some((other) => other.hreflang === self[0].hreflang && other.href === `${origin}${route}`);
        if (!back) errors.push(`${route} hreflang ${link.hreflang} -> ${target} is not reciprocal`);
      }
    }
  }

  // SEO-22: Atom feed. A simple well-formedness check plus required Atom
  // elements; every entry must be a sitemap URL so the feed cannot advertise
  // a noindex or missing page.
  const feedPath = path.join(distDir, 'guias', 'feed.xml');
  if (!fs.existsSync(feedPath)) {
    errors.push('guias/feed.xml is missing');
  } else {
    const feed = fs.readFileSync(feedPath, 'utf8');
    if (!feed.startsWith('<?xml') || !feed.includes('<feed xmlns="http://www.w3.org/2005/Atom">') || !feed.trimEnd().endsWith('</feed>')) {
      errors.push('guias/feed.xml is not a balanced Atom root');
    }
    if ((feed.match(/<entry>/g) || []).length !== (feed.match(/<\/entry>/g) || []).length) {
      errors.push('guias/feed.xml has unbalanced <entry> elements');
    }
    if (!feed.includes('<title>Guias do abastevo</title>') || !feed.includes('<name>Equipe abastevo</name>') || !/<feed[\s\S]*<updated>\d{4}-\d{2}-\d{2}T00:00:00Z<\/updated>/.test(feed)) {
      errors.push('guias/feed.xml is missing the title, author or feed updated date');
    }
    const feedEntries = [...feed.matchAll(/<entry>([\s\S]*?)<\/entry>/g)].map((match) => match[1]);
    if (feedEntries.length === 0 || feedEntries.length > 20) {
      errors.push(`guias/feed.xml must carry 1 to 20 entries (found ${feedEntries.length})`);
    }
    const field = (body, re) => body.match(re)?.[1];
    let previousUpdated = null;
    for (const body of feedEntries) {
      const id = field(body, /<id>([^<]+)<\/id>/);
      const link = field(body, /<link rel="alternate" type="text\/html" href="([^"]+)"\/>/);
      const title = field(body, /<title>([^<]+)<\/title>/);
      const summary = field(body, /<summary>([^<]*)<\/summary>/);
      const updated = field(body, /<updated>([^<]+)<\/updated>/);
      if (!id || !link || !title || summary === undefined || !updated) {
        errors.push('guias/feed.xml has an entry missing id, link, title, summary or updated');
        continue;
      }
      if (id !== link) errors.push(`guias/feed.xml entry ${id} must use the same URL as id and link`);
      if (!/^\d{4}-\d{2}-\d{2}T00:00:00Z$/.test(updated)) errors.push(`guias/feed.xml entry ${id} has an invalid updated date`);
      if (previousUpdated !== null && updated > previousUpdated) errors.push('guias/feed.xml entries are not newest first');
      previousUpdated = updated;
      if (!link.startsWith(`${origin}/`)) {
        errors.push(`guias/feed.xml entry ${link} is not on the configured origin ${origin}`);
      } else if (!listed.has(link.slice(origin.length))) {
        errors.push(`guias/feed.xml entry ${link} is not a sitemap URL`);
      }
    }
    const newest = feedEntries[0]?.match(/<updated>([^<]+)<\/updated>/)?.[1];
    if (newest && !feed.split('<entry>')[0].includes(`<updated>${newest}</updated>`)) {
      errors.push('guias/feed.xml feed updated is not the newest entry date');
    }
  }

  const robotsPath = path.join(distDir, 'robots.txt');
  if (fs.existsSync(robotsPath)) {
    const robotsContent = fs.readFileSync(robotsPath, 'utf8');
    const robotsLines = robotsContent.split('\n');
    for (const sitemap of ['sitemap.xml', 'sitemap-portal.xml']) {
      if (!robotsLines.includes('Sitemap: ' + origin + '/' + sitemap)) {
        errors.push('robots.txt missing Sitemap directive for ' + origin + '/' + sitemap);
      }
    }
    if (!robotsContent.includes('User-agent:')) {
      errors.push('robots.txt missing User-agent directive');
    }
  }

  try {
    readIndexNowKey(distDir);
  } catch (error) {
    errors.push(error.message);
  }

  // llms.txt lists the content hubs and every generated page.
  const llmsPath = path.join(distDir, 'llms.txt');
  if (fs.existsSync(llmsPath)) {
    const llms = fs.readFileSync(llmsPath, 'utf8');
    for (const route of ['/guias/', '/ferramentas/', '/sobre/', '/politica-editorial/']) {
      if (!llms.includes(`${origin}${route}`)) errors.push(`llms.txt does not list ${route}`);
    }
    // The data surface of the same-origin portal, the feeds and both sitemaps:
    // one labelled line each, so a longer URL never stands in for a shorter one.
    const llmsLines = llms.split('\n');
    for (const route of ['/ia/', '/pesquisa-com-ia/', ...LLMS_DATA_ROUTES]) {
      if (!llmsLines.some((line) => line.endsWith(`: ${origin}${route}`))) errors.push(`llms.txt does not list ${route}`);
    }
    if (llms.includes('{{')) errors.push('llms.txt has unresolved placeholders');
    const llmsBytes = Buffer.byteLength(llms);
    if (llmsBytes > LLMS_MAX_BYTES) errors.push(`llms.txt has ${llmsBytes} bytes and exceeds ${LLMS_MAX_BYTES}`);
  }

  // 4. Check essential content in index.html (works without JS)
  const indexHtmlPath = path.join(distDir, 'index.html');
  if (fs.existsSync(indexHtmlPath)) {
    const indexContent = fs.readFileSync(indexHtmlPath, 'utf8');
    if (!indexContent.includes('<h1 class="lp-title">Mais informação para quem vive na estrada.</h1>')) {
      errors.push('index.html is missing main H1 text');
    }
    if (!indexContent.includes('class="store-btn btn-github"') || !indexContent.includes('Código com atribuição visível')) {
      errors.push('index.html is missing primary GitHub action');
    }
    if (!indexContent.includes('https://github.com/AlexandreZanata/abastevo')) {
      errors.push('index.html is missing repository link');
    }
    if (!indexContent.includes('/privacidade/')) {
      errors.push('index.html is missing /privacidade/ link');
    }
    if (!indexContent.includes('/excluir-conta/')) {
      errors.push('index.html is missing /excluir-conta/ link');
    }
    if (!indexContent.includes('/termos/')) {
      errors.push('index.html is missing /termos/ link');
    }
  }

  // 5. Header baseline checks
  const headersPath = path.join(distDir, '_headers');
  if (fs.existsSync(headersPath)) {
    const headersContent = fs.readFileSync(headersPath, 'utf8');
    const requiredHeaderDirectives = [
      'X-Content-Type-Options: nosniff',
      'Referrer-Policy: strict-origin-when-cross-origin',
      'Permissions-Policy: camera=(), microphone=(), geolocation=()',
      'Content-Security-Policy:',
      'Strict-Transport-Security:',
      'Cache-Control: public, max-age=31536000, immutable',
    ];
    for (const directive of requiredHeaderDirectives) {
      if (!headersContent.includes(directive)) {
        errors.push(`_headers is missing required directive: ${directive}`);
      }
    }
  }

  // 6. Performance budget checks
  if (cssFile) {
    const cssContent = fs.readFileSync(path.join(assetsDir, cssFile));
    const gzippedCss = zlib.gzipSync(cssContent);
    const cssBudget = 25 * 1024; // 25 KiB
    if (gzippedCss.length > cssBudget) {
      errors.push(`CSS gzipped size (${gzippedCss.length} bytes) exceeds budget of ${cssBudget} bytes`);
    }
  }

  if (jsFile) {
    const jsContent = fs.readFileSync(path.join(assetsDir, jsFile));
    const gzippedJs = zlib.gzipSync(jsContent);
    const jsBudget = 10 * 1024; // 10 KiB
    if (gzippedJs.length > jsBudget) {
      errors.push(`JS gzipped size (${gzippedJs.length} bytes) exceeds budget of ${jsBudget} bytes`);
    }
  }

  if (toolsFile && fs.existsSync(path.join(assetsDir, toolsFile))) {
    const gzippedTools = zlib.gzipSync(fs.readFileSync(path.join(assetsDir, toolsFile)));
    const toolsBudget = 10 * 1024; // 10 KiB, loaded only by calculator pages
    if (gzippedTools.length > toolsBudget) {
      errors.push(`Calculators JS gzipped size (${gzippedTools.length} bytes) exceeds budget of ${toolsBudget} bytes`);
    }
  }

  // Road-cost pages: their own stylesheet, modules and on-demand lists.
  const roadBudgets = [
    [/^workshop\.[a-f0-9]{8}\.css$/, 8], [/^workshop\.[a-f0-9]{8}\.js$/, 3],
    [/^home-pair\.[a-f0-9]{8}\.css$/, 3],
    [/^national-pump\.[a-f0-9]{8}\.css$/, 3], [/^national-pump\.[a-f0-9]{8}\.js$/, 3],
    [/^roads\.[a-f0-9]{8}\.css$/, 6], [/^road-lib\.[a-f0-9]{8}\.js$/, 4], [/^road-pages\.[a-f0-9]{8}\.js$/, 4],
    [/^road-tools\.[a-f0-9]{8}\.js$/, 8], [/^road-(?:tolls|vehicles|oils|freight)\.[a-f0-9]{8}\.json$/, 120],
  ];
  const assetNames = fs.existsSync(assetsDir) ? fs.readdirSync(assetsDir) : [];
  for (const [pattern, kib] of roadBudgets) {
    const names = assetNames.filter((name) => pattern.test(name));
    if (names.length === 0) errors.push(`Missing road-cost asset ${pattern}`);
    for (const name of names) {
      const size = zlib.gzipSync(fs.readFileSync(path.join(assetsDir, name))).length;
      if (size > kib * 1024) errors.push(`${name} gzipped size (${size} bytes) exceeds budget of ${kib * 1024} bytes`);
    }
  }
  if (emittedRoutes.has('/mercado/')) {
    try {
      const index = JSON.parse(fs.readFileSync(path.join(distDir, 'mercado/routes.json'), 'utf8'));
      const expected = new Set([...emittedRoutes].filter((route) => route.startsWith('/mercado/') && route !== '/mercado/pro/' && !route.startsWith('/mercado/modelos/')));
      if (index.version !== 1 || index.routes.BR !== '/mercado/' ||
          Object.values(index.routes).some((route) => !expected.delete(route)) || expected.size) {
        errors.push('Mercado route index differs from emitted pages');
      }
      for (const [prefix, ext, kib] of [['market-country', 'css', 6], ['market-region', 'css', 4], ['market-region', 'js', 4], ['market-models', 'css', 6], ['market-country', 'js', 3], ['market-models', 'js', 4], ['market', 'css', 4], ['market', 'js', 4], ['market-chart', 'js', 4], ['market-tables', 'css', 4], ['market-places', 'json', 90], ['market-feature', 'css', 4], ['market-feature', 'js', 4], ['market-pro', 'css', 6], ['market-explorer', 'css', 7], ['market-pro', 'js', 12], ['market-account', 'js', 10], ['market-account', 'css', 6]]) {
        const name = assetNames.find((file) => file.startsWith(prefix + '.') && file.endsWith('.' + ext));
        const bytes = fs.readFileSync(path.join(assetsDir, name));
        const hash = createHash('sha256').update(bytes).digest('hex').slice(0, 8);
        if (name !== `${prefix}.${hash}.${ext}` || zlib.gzipSync(bytes).length > kib * 1024) errors.push('Invalid market asset ' + name);
        if (ext === 'json') {
          const paths = new Set(Object.values(index.routes));
          paths.delete('/mercado/');
          if (JSON.parse(bytes).some(([, , route]) => !paths.delete(route)) || paths.size) errors.push('Incomplete market search');
        }
      }
      if (fs.statSync(path.join(assetsDir, 'social/mercado.png')).size > 300 * 1024) errors.push('Oversize market image');
    } catch (error) {
      errors.push('Invalid market artifact: ' + error.message);
    }
  }
  // The open toll base ships with its licence and attribution.
  const tollLicense = path.join(distDir, 'pedagios', 'dados', 'LICENCA.txt');
  if (!fs.existsSync(tollLicense) || !/ODbL/.test(fs.readFileSync(tollLicense, 'utf8')) || !/OpenStreetMap contributors/.test(fs.readFileSync(tollLicense, 'utf8'))) {
    errors.push('pedagios/dados/LICENCA.txt must carry the ODbL licence and the attribution');
  }

  // Self-hosted font payload (LR29: measured 128,916 bytes on 2026-10-11).
  const fontsDir = path.join(assetsDir, 'fonts');
  if (fs.existsSync(fontsDir)) {
    let fontBytes = 0;
    for (const item of fs.readdirSync(fontsDir)) {
      if (item.endsWith('.woff2')) {
        fontBytes += fs.statSync(path.join(fontsDir, item)).size;
      }
    }
    const fontBudget = 150 * 1024; // 150 KiB
    if (fontBytes > fontBudget) {
      errors.push(`Font payload (${fontBytes} bytes) exceeds budget of ${fontBudget} bytes`);
    }
  }

  // Real media derivatives only: downscaled WebP, never masters (LR29).
  const appDir = path.join(assetsDir, 'app');
  if (fs.existsSync(appDir)) {
    const derivativeBudget = 120 * 1024; // 120 KiB per file; largest measured 97,168 bytes
    for (const item of fs.readdirSync(appDir)) {
      const full = path.join(appDir, item);
      if (item.endsWith('.png')) {
        errors.push(`App master must not ship: ${item}`);
      }
      if (item.endsWith('.webp') && fs.statSync(full).size > derivativeBudget) {
        errors.push(`App derivative ${item} exceeds budget of ${derivativeBudget} bytes`);
      }
    }
  }

  // 7. No source leaks (.ts, .map)
  function assertNoLeaks(dir) {
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const full = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        assertNoLeaks(full);
      } else {
        if (entry.name.endsWith('.ts') || entry.name.endsWith('.map')) {
          errors.push(`Forbidden leaked file in dist: ${full}`);
        }
      }
    }
  }
  assertNoLeaks(distDir);

  if (errors.length > 0) {
    throw new Error(`Landing check failed with ${errors.length} error(s):\n  - ${errors.join('\n  - ')}`);
  }

  return { ok: true, cssFile, jsFile, toolsFile, pages: htmlPages.length, sitemapUrls, totalBytes: directorySize(distDir) };
}

// CLI execution
if (process.argv[1] === __filename) {
  const args = process.argv.slice(2);
  const options = {};
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '--origin' && args[i + 1]) options.origin = args[++i];
    else if (args[i] === '--dist-dir' && args[i + 1]) options.distDir = path.resolve(args[++i]);
  }
  const result = checkDist(options);
  console.log(`Landing check PASSED: dist is valid (CSS: ${result.cssFile}, JS: ${result.jsFile}, tools: ${result.toolsFile})`);
  console.log(`  ${result.pages} HTML pages, ${result.sitemapUrls} sitemap URLs, ${result.totalBytes} bytes in dist`);
}
