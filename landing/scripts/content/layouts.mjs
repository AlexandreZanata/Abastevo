import { calculatorShell, calculatorResult, calculatorActions, symbol, fuelIcon } from './workshop.mjs';
import { nationalPump } from './national-pump.mjs';
import { marketFeature } from './market-feature.mjs';
// HTML layouts for generated landing pages (guides, hubs, tools, E-E-A-T
// pages), the shared footer columns and the home integration sections.
// Every interpolated value is escaped; JSON-LD is serialized with <, > and &
// escaped so authored text can never close the script element.

import { escapeHtml as esc } from './markdown.mjs';
import { htmlTitle, relatedGuides } from './site.mjs';
import { STATES, STATE_REGIONS, GITHUB_URL, DEVELOPERS_URL, TOOL_FORMS, TOOL_NAV_LABELS } from './data.mjs';
import { localeRoute } from './i18n.mjs';
import {
  TOOL_ICONS, icon, bottomSheet, browseHead, collapsible, collapsibleSections, guideGroup, sheetButton, sideList,
} from './browse.mjs';
import { renderTutorialContent } from './tutorials.mjs';
import { chatGuide } from './ai-guide.mjs';
import { carPicker, freightForm, FREIGHT_TOOL, toolStrings, tripSearch } from './road-tools.mjs';

const NATIVE_NAMES = { 'pt-BR': 'Português', en: 'English', es: 'Español' };

/** Looks up a message string and replaces `{placeholders}`. */
export function t(locale, key, vars = {}) {
  const value = key.split('.').reduce((node, part) => (node == null ? undefined : node[part]), locale.messages);
  if (typeof value !== 'string') throw new Error(`missing i18n string "${key}" for ${locale.code}`);
  return value.replace(/\{(\w+)\}/g, (_, name) => (Object.hasOwn(vars, name) ? String(vars[name]) : `{${name}}`));
}

export function formatDateLong(iso, locale) {
  const [y, m, d] = iso.split('-').map(Number);
  return t(locale, 'dateFormat', { day: d, month: locale.messages.months[m - 1], year: y });
}

/** JSON for a data `<script>`: authored text can never close the element. */
export function jsonLdText(data, indent) {
  return JSON.stringify(data, null, indent)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026');
}

export function jsonLdScript(data) {
  return `<script type="application/ld+json">\n${jsonLdText(data, 2)}\n  </script>`;
}

function teamNode(origin, locale) {
  return { '@type': 'Organization', name: t(locale, 'chrome.team'), url: `${origin}/sobre/` };
}

export function publisherNode(origin, locale) {
  return {
    ...teamNode(origin, locale),
    logo: { '@type': 'ImageObject', url: `${origin}/assets/brand/icon-512.png` },
  };
}

export function breadcrumbNode(items, origin, pageUrl) {
  return {
    '@type': 'BreadcrumbList',
    '@id': `${pageUrl}#breadcrumbs`,
    itemListElement: items.map((item, index) => ({
      '@type': 'ListItem',
      position: index + 1,
      name: item.name,
      item: `${origin}${item.route}`,
    })),
  };
}

/** The breadcrumb of every page, drawn like the dealer page (B-BR-SEO-77). */
export function breadcrumbNav(items, locale) {
  const links = items.slice(0, -1).map((item) => `<a href="${esc(item.route)}"${item.hreflang ? ` hreflang="${esc(item.hreflang)}"` : ''}>${esc(item.name)}</a> / `);
  return `<nav class="site-crumb" aria-label="${esc(t(locale, 'chrome.breadcrumb'))}">${links.join('')}<strong aria-current="page">${esc(items.at(-1).name)}</strong></nav>`;
}

export function headHtml({ origin, route, title, description, ogType = 'website', imageAlt, extraMeta = [], jsonLd, scripts = [], styles = [], feed = false, locale, robots, canonical = true, dataScript }) {
  const url = `${origin}${route}`;
  const pageTitle = esc(htmlTitle(title));
  const desc = esc(description);
  const alt = esc(`abastevo — ${imageAlt || title}`);
  const image = `${origin}/assets/brand/og-image-v1.png`;
  const robotsMeta = robots ? `\n  <meta name="robots" content="${robots}">` : '';
  return `<head>
  <meta charset="UTF-8">
  <meta name="viewport" content="width=device-width, initial-scale=1.0">${robotsMeta}
  <title>${pageTitle}</title>
  <meta name="description" content="${desc}">
${canonical ? `  <link rel="canonical" href="${esc(url)}">\n` : ''}
  <meta property="og:type" content="${ogType}">
  <meta property="og:site_name" content="abastevo">
  <meta property="og:locale" content="${esc(locale.ogLocale)}">
  <meta property="og:url" content="${esc(url)}">
  <meta property="og:title" content="${pageTitle}">
  <meta property="og:description" content="${desc}">
  <meta property="og:image" content="${image}">
  <meta property="og:image:width" content="1200">
  <meta property="og:image:height" content="630">
  <meta property="og:image:alt" content="${alt}">
${extraMeta.map((line) => `  ${line}\n`).join('')}
  <meta name="twitter:card" content="summary_large_image">
  <meta name="twitter:title" content="${pageTitle}">
  <meta name="twitter:description" content="${desc}">
  <meta name="twitter:image" content="${image}">
  <meta name="twitter:image:alt" content="${alt}">

  <!-- TAB_ICONS -->
  <link rel="apple-touch-icon" sizes="180x180" href="/assets/brand/apple-touch-icon.png">
  <link rel="manifest" href="/site.webmanifest">
  <meta name="theme-color" content="#ffffff">

  ${jsonLdScript(jsonLd)}
${dataScript ? `\n  ${dataScript}\n` : ''}
  <link rel="stylesheet" href="/assets/styles.css">
${styles.map((href) => `  <link rel="stylesheet" href="${href}">\n`).join('')}  <script type="module" src="/assets/main.js"></script>
${scripts.map((src) => `  <script type="module" src="${src}"></script>\n`).join('')}${feed ? '  <link rel="alternate" type="application/atom+xml" title="Guias do abastevo" href="/guias/feed.xml">\n' : ''}</head>`;
}

export function documentHtml({ head, bodyClass, main, locale, portalNav = '' }) {
  return `<!DOCTYPE html>
<html lang="${esc(locale.htmlLang)}">
${head}
<body class="${bodyClass}">
  <a href="#conteudo" class="skip-link">${esc(t(locale, 'chrome.skip'))}</a>

  <!-- LEARNING_HEADER -->${portalNav}

  <main id="conteudo" class="legal-page">
    <div class="shell">
      ${main}
    </div>
  </main>

  <!-- LEARNING_FOOTER -->
</body>
</html>
`;
}

const CARD_ARROW = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>';

function card(entry, kicker) {
  const label = kicker ? `<span class="topic-kicker">${esc(kicker)}</span>` : '';
  return `<li><a class="topic-card" href="${esc(entry.route)}">${label}<strong>${esc(entry.title)}</strong><span class="topic-summary">${esc(entry.summary || entry.description || '')}</span><span class="topic-arrow" aria-hidden="true">${CARD_ARROW}</span></a></li>`;
}

// With `site`, each guide card names its category above the title: use it
// where the list mixes categories, not inside a category's own block.
function cardList(entries, site, locale) {
  const kickerFor = (entry) => (entry.category && locale ? t(locale, `categories.${entry.category}.name`) : undefined);
  return `<ul class="topic-cards">\n        ${entries.map((entry) => card(entry, kickerFor(entry))).join('\n        ')}\n      </ul>`;
}

export function linkList(site, routes, locale = site.defaultLocale) {
  const items = routes.map((route) => {
    const label = site.routeLabel(site.localizedRoute(route, locale.code));
    return `<li>${localizedNavigationLink(site, locale, route, label)}</li>`;
  });
  return `<ul class="link-list">\n        ${items.join('\n        ')}\n      </ul>`;
}

/**
 * Link from a page of `locale` to a pt-BR route: the same-locale translation
 * when the locale has one, otherwise the Portuguese page, declared as such.
 * pt-BR pages keep a plain link.
 */
function localeLink(site, locale, route, label) {
  const target = site.localizedRoute(route, locale.code);
  const portuguese = Boolean(locale.prefix) && target === route;
  return `<a href="${esc(target)}"${portuguese ? ' hreflang="pt-BR"' : ''}>${label}</a>`;
}

export function localizedNavigationLink(site, locale, route, label, { className } = {}) {
  const target = site.localizedRoute(route, locale.code);
  const portuguese = Boolean(locale.prefix) && target === route;
  const text = portuguese ? t(locale, 'chrome.linkInPortuguese', { label }) : label;
  return `<a${className ? ` class="${esc(className)}"` : ''} href="${esc(target)}"${portuguese ? ' hreflang="pt-BR"' : ''}>${esc(text)}</a>`;
}

export function datesLine(site, entry, locale, { published = true } = {}) {
  const parts = [`${t(locale, 'chrome.by')} ${localeLink(site, locale, '/sobre/', esc(t(locale, 'chrome.team')))}`];
  if (published) parts.push(`${t(locale, 'chrome.published')} <time datetime="${entry.datePublished}">${formatDateLong(entry.datePublished, locale)}</time>`);
  parts.push(`${t(locale, 'chrome.updated')} <time datetime="${entry.dateModified}">${formatDateLong(entry.dateModified, locale)}</time>`);
  return `<p class="article-meta">${parts.join(' · ')}</p>`;
}

export function staleBanner(entry, locale) {
  return entry.stale
    ? `<p class="article-stale" role="note">${esc(t(locale, 'chrome.staleNote', { date: formatDateLong(entry.sourceDate, locale) }))}</p>`
    : '';
}

function itemListNode(entries, origin) {
  return {
    '@type': 'ItemList',
    itemListElement: entries.map((entry, index) => ({
      '@type': 'ListItem',
      position: index + 1,
      url: `${origin}${entry.route}`,
      name: entry.title,
    })),
  };
}

// ---------------------------------------------------------------------------
// Guide article.

function localeHubRoute(locale, kind) {
  return `${locale.prefix}/${locale.segments[kind]}/`;
}

export function homeCrumb(locale) {
  return { name: t(locale, 'chrome.home'), route: `${locale.prefix}/` };
}

export function renderGuide(site, guide, origin, locale) {
  const isLocale = Boolean(guide.locale);
  const categoryName = t(locale, `categories.${guide.category}.name`);
  const category = site.categories.find((c) => c.slug === guide.category);
  const categoryRoute = site.localizedRoute(category.route, locale.code);
  const categoryInPortuguese = isLocale && categoryRoute === category.route;
  const url = `${origin}${guide.route}`;
  const crumbs = [
    homeCrumb(locale),
    { name: t(locale, 'chrome.guides'), route: localeHubRoute(locale, 'guias') },
    categoryInPortuguese
      ? { name: t(locale, 'chrome.linkInPortuguese', { label: categoryName }), route: categoryRoute, hreflang: 'pt-BR' }
      : { name: categoryName, route: categoryRoute },
    { name: guide.title, route: guide.route },
  ];
  const sections = guide.headings.filter((h) => h.level === 2);
  const toc = sections.length >= 3
    ? `<nav class="article-toc" aria-label="${esc(t(locale, 'chrome.toc'))}">\n        <p class="article-toc-title">${esc(t(locale, 'chrome.toc'))}</p>\n        <ol>${sections.map((h) => `<li><a href="#${h.id}">${h.html}</a></li>`).join('')}</ol>\n      </nav>`
    : '';
  const pool = isLocale ? site.translations.filter((entry) => entry.locale === guide.locale && entry.kind === 'guide') : site.guides;
  const readAlso = relatedGuides(site, guide, 3, pool);
  const team = esc(t(locale, 'chrome.team'));
  const policy = localeLink(site, locale, '/politica-editorial/', esc(t(locale, 'chrome.policy')));
  const staleNote = staleBanner(guide, locale);
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'Article',
        '@id': `${url}#article`,
        headline: guide.headline,
        description: guide.description,
        url,
        mainEntityOfPage: url,
        inLanguage: locale.htmlLang,
        datePublished: guide.datePublished,
        dateModified: guide.dateModified,
        articleSection: categoryName,
        keywords: guide.tags.join(', '),
        image: `${origin}/assets/brand/og-image-v1.png`,
        author: teamNode(origin, locale),
        publisher: publisherNode(origin, locale),
        ...(guide.sources?.length > 0 ? {
          citation: guide.sources.map((source) => ({ '@type': 'CreativeWork', name: source.name, url: source.url })),
        } : {}),
        isPartOf: { '@id': `${origin}/#website` },
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const main = `${breadcrumbNav(crumbs, locale)}

      <article class="legal-article guide-article">
        <p class="article-kicker">${localizedNavigationLink(site, locale, category.route, categoryName)}</p>
        <h1>${esc(guide.headline)}</h1>
        <p class="article-lead">${esc(guide.description)}</p>
        ${datesLine(site, guide, locale)}
        ${staleNote ? `${staleNote}\n        ` : ''}<p class="article-editorial">${t(locale, 'chrome.editorial', { team, policy })}</p>
        ${toc}
${guide.html}
        <section class="article-section" aria-labelledby="continue-explorando">
          <h2 id="continue-explorando">${esc(t(locale, 'chrome.continue'))}</h2>
          ${linkList(site, guide.related)}
        </section>
        <section class="article-section" aria-labelledby="leia-tambem">
          <h2 id="leia-tambem">${esc(t(locale, 'chrome.readAlso'))}</h2>
          ${cardList(readAlso, site, locale)}
        </section>
      </article>`;
  return documentHtml({
    head: headHtml({
      origin,
      route: guide.route,
      title: guide.title,
      description: guide.description,
      ogType: 'article',
      imageAlt: guide.headline,
      extraMeta: [
        `<meta property="article:published_time" content="${guide.datePublished}">`,
        `<meta property="article:modified_time" content="${guide.dateModified}">`,
        `<meta property="article:section" content="${esc(categoryName)}">`,
      ],
      jsonLd,
      feed: !isLocale,
      locale,
      robots: guide.stale ? 'noindex,follow' : undefined,
      canonical: !guide.stale,
    }),
    bodyClass: 'landing-home learning-page article-page',
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// Hubs.

/** A side-list entry that declares when the target is only in Portuguese. */
function navItem(site, locale, source, label, extra) {
  const href = site.localizedRoute(source, locale.code);
  const portuguese = Boolean(locale.prefix) && href === source;
  return {
    href,
    label: portuguese ? t(locale, 'chrome.linkInPortuguese', { label }) : label,
    hreflang: portuguese ? 'pt-BR' : undefined,
    ...extra,
  };
}

/**
 * The subjects beside a guide list. `current` is a category slug, or '' for
 * the hub, which scripts filter in place.
 */
function guideSubjects(site, locale, pool, current) {
  const mark = (slug) => (slug === current ? (slug === '' ? 'true' : 'page') : undefined);
  const items = [
    { href: localeHubRoute(locale, 'guias'), label: t(locale, 'chrome.allGuides'), key: 'category', value: '', current: mark('') },
    ...site.categories
      .filter((category) => pool.some((guide) => guide.category === category.slug))
      .map((category) => navItem(site, locale, category.route, t(locale, `categories.${category.slug}.name`), { key: 'category', value: category.slug, current: mark(category.slug) })),
  ];
  const selected = items.find((item) => item.value === current);
  return {
    side: `<div class="browse-side">
            <p class="side-title">${esc(t(locale, 'chrome.subjects'))}</p>
            ${sheetButton('sheet-guias', selected.label)}
            <nav class="category-nav" aria-label="${esc(t(locale, 'chrome.categoriesNav'))}">
              ${sideList(items)}
            </nav>
          </div>`,
    sheet: bottomSheet('sheet-guias', t(locale, 'chrome.chooseSubject'), t(locale, 'chrome.close'), items),
  };
}

function guideSearch(locale) {
  return { label: t(locale, 'chrome.guideSearch'), clear: t(locale, 'chrome.guideSearchClear') };
}

/** Empty state and the announced result count of the guide search. */
function guideSearchStatus(locale, searchAll) {
  const action = searchAll
    ? `<a href="${searchAll}" data-search-all>${esc(t(locale, 'chrome.guideSearchAll'))}</a>`
    : `<button type="button" data-search-clear>${esc(t(locale, 'chrome.guideSearchClear'))}</button>`;
  return `<div class="guide-empty" hidden>
              <p>${esc(t(locale, 'chrome.guideEmpty'))}</p>
              ${action}
            </div>
            <p class="sr-only" role="status" data-guide-count="${esc(t(locale, 'chrome.guideCount'))}"></p>`;
}

export function renderGuidesHub(site, origin, locale) {
  const isLocale = Boolean(locale.prefix);
  const hub = site.registry.get('/guias/');
  const route = localeHubRoute(locale, 'guias');
  const url = `${origin}${route}`;
  const title = isLocale ? t(locale, 'chrome.guidesHubTitle') : hub.title;
  const description = isLocale ? t(locale, 'chrome.guidesHubIntro') : hub.description;
  const entries = isLocale ? site.translations.filter((entry) => entry.locale === locale.code && entry.kind === 'guide') : site.guides;
  const crumbs = [homeCrumb(locale), { name: t(locale, 'chrome.guides'), route }];
  const groups = site.categories.map((category) => ({
    category,
    members: entries.filter((guide) => guide.category === category.slug),
  })).filter(({ members }) => members.length > 0);
  const subjects = guideSubjects(site, locale, entries, '');
  const toolsHub = localeHubRoute(locale, 'ferramentas');
  const tools = isLocale ? site.translations.filter((entry) => entry.locale === locale.code && entry.kind === 'tool') : site.tools;
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'CollectionPage',
        '@id': `${url}#webpage`,
        url,
        name: htmlTitle(title),
        description,
        inLanguage: locale.htmlLang,
        isPartOf: { '@id': `${origin}/#website` },
        mainEntity: itemListNode(entries, origin),
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const toolLink = `<a href="${toolsHub}">${esc(t(locale, 'chrome.toolsLabel'))}</a>`;
  const teamLink = localeLink(site, locale, '/sobre/', esc(t(locale, 'chrome.team')));
  const pricesLink = `<a href="${localeRoute(locale, 'prices')}">${esc(t(locale, 'chrome.pricesLabel'))}</a>`;
  const policyLink = localeLink(site, locale, '/politica-editorial/', esc(t(locale, 'chrome.policy')));
  const main = `${breadcrumbNav(crumbs, locale)}
      <article class="legal-article browse" data-guide-browser="hub">
        ${browseHead({ title: t(locale, 'chrome.guidesHeading'), lead: t(locale, 'chrome.guidesLead'), search: guideSearch(locale) })}
        <div class="browse-body">
          ${subjects.side}
          <div class="browse-main">
            ${groups.map(({ category, members }) => guideGroup(category.slug, t(locale, `categories.${category.slug}.name`), members)).join('\n            ')}
            ${guideSearchStatus(locale)}
          </div>
        </div>
        ${subjects.sheet}
        <div class="browse-more">
        ${tools.length > 0 ? `<section><h2 id="ferramentas">${esc(t(locale, 'chrome.calculators'))}</h2>
        <p>${t(locale, 'chrome.guidesExplain', { tools: toolLink })}</p>
        ${linkList(site, tools.map((entry) => entry.route))}</section>` : ''}
        ${!isLocale && site.registry.has('/artigos/') ? '<section><h2>Artigos</h2><p><a href="/artigos/">Leituras rápidas sobre combustíveis e custos na estrada</a></p></section>' : ''}
        ${!isLocale && site.registry.has('/glossario/') ? '<section><h2>Glossário</h2><p><a href="/glossario/">Termos da pesquisa, da bomba e das contas de consumo</a></p></section>' : ''}
        <section><h2 id="sobre-os-guias">${esc(t(locale, 'chrome.howGuides'))}</h2>
        <p>${t(locale, 'chrome.howGuidesBody', { team: teamLink, prices: pricesLink, policy: policyLink })}</p></section>
        </div>
      </article>`;
  return documentHtml({
    head: headHtml({ origin, route, title, description, imageAlt: title, jsonLd, feed: !isLocale, locale }),
    bodyClass: 'landing-home learning-page learning-hub',
    main,
    locale,
  });
}

export function renderCategory(site, entry, origin, locale) {
  const guides = localeHubRoute(locale, 'guias');
  const url = `${origin}${entry.route}`;
  const guidePool = entry.locale ? site.translations.filter((guide) => guide.locale === entry.locale && guide.kind === 'guide') : site.guides;
  const members = guidePool.filter((guide) => guide.category === entry.slug);
  const crumbs = [
    homeCrumb(locale),
    { name: t(locale, 'chrome.guides'), route: guides },
    { name: entry.name, route: entry.route },
  ];
  const subjects = guideSubjects(site, locale, guidePool, entry.slug);
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'CollectionPage',
        '@id': `${url}#webpage`,
        url,
        name: htmlTitle(entry.title),
        description: entry.description,
        inLanguage: locale.htmlLang,
        isPartOf: { '@id': `${origin}/#website` },
        mainEntity: itemListNode(members, origin),
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const guidesLink = localizedNavigationLink(site, locale, '/guias/', t(locale, 'chrome.guidesLabel'));
  const toolsLink = localizedNavigationLink(site, locale, '/ferramentas/', t(locale, 'chrome.calculatorsShort'));
  const pricesLink = `<a href="${localeRoute(locale, 'prices')}">${esc(t(locale, 'chrome.pricesLabel'))}</a>`;
  const main = `${breadcrumbNav(crumbs, locale)}
      <article class="legal-article browse" data-guide-browser="category">
        ${browseHead({ title: entry.title, lead: entry.intro, search: guideSearch(locale) })}
        <div class="browse-body">
          ${subjects.side}
          <div class="browse-main">
            ${guideGroup(entry.slug, entry.name, members, 'artigos')}
            ${guideSearchStatus(locale, guides)}
          </div>
        </div>
        ${subjects.sheet}
        <div class="browse-more">
          <p>${t(locale, 'chrome.categoryFooter', { guides: guidesLink, tools: toolsLink, prices: pricesLink })}</p>
        </div>
      </article>`;
  return documentHtml({
    head: headHtml({ origin, route: entry.route, title: entry.title, description: entry.description, imageAlt: entry.title, jsonLd, locale }),
    bodyClass: 'landing-home learning-page learning-hub',
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// Calculators: the hub and each calculator page share one layout, so
// scripts can move between them without a new interface.

const calcSlug = (entry) => entry.formSlug || entry.slug;
const TOOL_SCRIPTS = ['/assets/tools.js', '/assets/road-tools.js', '/assets/workshop.js'];
const TOOL_STYLES = ['/assets/roads.css', '/assets/workshop.css'];
const ROAD_SEARCH = { 'custo-de-viagem': tripSearch };
// These two ask the server for a route: their note says exactly what is sent.
const ROAD_PRIVACY = { 'custo-de-viagem': 'chrome.toolPrivacyTrip', [FREIGHT_TOOL]: 'chrome.toolPrivacyFreight' };

function calculator(site, locale, tool, entries, { headingTag, current, actions = '' }) {
  const sourceSlug = calcSlug(tool);
  const name = t(locale, `chrome.calcNames.${sourceSlug}`);
  const items = entries.map((entry) => ({
    href: entry.route,
    label: t(locale, `chrome.calcNames.${calcSlug(entry)}`),
    icon: TOOL_ICONS[calcSlug(entry)],
    key: 'calc',
    value: calcSlug(entry),
    current: calcSlug(entry) === sourceSlug ? current : undefined,
  }));
  const station = sourceSlug === 'etanol-ou-gasolina'
    ? `\n                <p class="tool-sample" data-tool-station hidden>${esc(t(locale, 'chrome.sampleStation'))} <time></time>. ${esc(t(locale, 'chrome.sampleEdit'))}</p>`
    : '';
  const sample = ['etanol-ou-gasolina', 'encher-o-tanque'].includes(sourceSlug)
    ? `\n                <p class="tool-sample" data-tool-sample hidden>${esc(t(locale, sourceSlug === 'encher-o-tanque' ? 'chrome.sampleDetour' : 'chrome.samplePrices'))} <time></time>. ${esc(t(locale, 'chrome.sampleEdit'))}</p>`
    : '';
  return {
    side: `<div class="browse-side">
            <p class="side-title">${esc(t(locale, 'chrome.calculatorsNav'))}</p>
            ${sheetButton('sheet-calc', name, TOOL_ICONS[sourceSlug])}
            <nav class="calc-nav" aria-label="${esc(t(locale, 'chrome.calculatorsNav'))}">
              ${sideList(items)}
            </nav>
          </div>`,
    // Every calculator page carries the road strings, so moving between them
    // in place needs no new script or data.
    panel: `<div class="tool-panel" data-tool-panel>
              <div class="calc-form">
                <div class="calc-form-head">
                  <${headingTag} id="calculadora">${esc(name)}</${headingTag}>
                  <button type="button" class="calc-clear" data-tool-clear hidden>${symbol('reset', 17)} ${esc(t(locale, 'chrome.clear'))}</button>
                </div>
                <p class="tool-lead">${esc(t(locale, `chrome.workbench.${sourceSlug}.lead`))}</p>
                <p class="sample-notice" hidden>${esc(t(locale, 'chrome.workbench.note'))}</p>
                <p class="tool-fallback" data-tool-fallback>${esc(t(locale, 'chrome.toolFallback'))}</p>${sample}${station}
                ${ROAD_SEARCH[sourceSlug]?.(locale) ?? ''}${sourceSlug === FREIGHT_TOOL ? freightForm(locale) : `<form class="tool-form" data-tool="${esc(sourceSlug)}" novalidate hidden inert>
                  ${TOOL_FORMS[sourceSlug].map(field => {
                    const picker = sourceSlug === 'etanol-ou-gasolina' && field.name === 'consumo_gasolina'
                      ? `<div class="field-heading"><strong>${esc(t(locale, 'chrome.workbench.economy'))}</strong><span>${esc(t(locale, 'chrome.optional'))}</span></div>${carPicker(locale)}`
                      : '';
                    return picker + toolField(field, locale, sourceSlug);
                  }).join('\n                  ')}
                  ${calculatorActions(locale, sourceSlug)}
                </form>`}
              </div>
              <div class="calc-result">
                ${calculatorResult(locale, sourceSlug, t(locale, ROAD_PRIVACY[sourceSlug] || 'chrome.toolPrivacy'))}${actions}
              </div>
              <script type="application/json" id="road-i18n">${jsonLdText(toolStrings(locale, site.roads))}</script>
            </div>`,
    sheet: bottomSheet('sheet-calc', t(locale, 'chrome.chooseOne'), t(locale, 'chrome.close'), items),
  };
}

export function renderToolsHub(site, origin, locale) {
  const isLocale = Boolean(locale.prefix);
  const hub = site.registry.get('/ferramentas/');
  const route = isLocale ? localeHubRoute(locale, 'ferramentas') : '/ferramentas/';
  const url = `${origin}${route}`;
  const title = isLocale ? t(locale, 'chrome.toolsHubTitle') : hub.title;
  const description = isLocale ? t(locale, 'chrome.toolsHubIntro') : hub.description;
  const entries = isLocale ? site.translations.filter((entry) => entry.locale === locale.code && entry.kind === 'tool') : site.tools;
  const first = entries.find((entry) => calcSlug(entry) === 'etanol-ou-gasolina') || entries[0];
  const workbench = first
    ? calculator(site, locale, first, entries, { headingTag: 'h2', current: 'true', actions: '\n                <!-- AFTER_CALCULATOR -->' })
    : null;
  const crumbs = [homeCrumb(locale), { name: t(locale, 'chrome.tools'), route }];
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'CollectionPage',
        '@id': `${url}#webpage`,
        url,
        name: htmlTitle(title),
        description,
        inLanguage: locale.htmlLang,
        isPartOf: { '@id': `${origin}/#website` },
        mainEntity: itemListNode(entries, origin),
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const guideRoutes = ['/guias/etanol-ou-gasolina/', '/guias/como-calcular-consumo-medio/', '/guias/como-economizar-combustivel/']
    .filter((entryRoute) => site.registry.has(entryRoute));
  const pricesLink = `<a href="${localeRoute(locale, 'prices')}">${esc(t(locale, 'chrome.pricesAnpLabel'))}</a>`;
  const methodologyLink = `<a href="${localeRoute(locale, 'methodology')}">${esc(t(locale, 'chrome.methodology'))}</a>`;
  const sections = [
    collapsible(`<h2 id="como-funcionam">${esc(t(locale, 'chrome.howCalculators'))}</h2>`,
      `<p>${esc(t(locale, 'chrome.howCalculatorsBody'))}</p>\n<p>${esc(t(locale, 'chrome.estimates'))}</p>`),
    collapsible(`<h2 id="precos-de-referencia">${esc(t(locale, 'chrome.wherePrices'))}</h2>`,
      `<p>${t(locale, 'chrome.wherePricesBody', { prices: pricesLink, methodology: methodologyLink })}</p>`),
    site.roadPages.length > 0
      ? collapsible(`<h2 id="dados-da-estrada">${esc(t(locale, 'roads.nav.hubTitle'))}</h2>`, linkList(site, site.roadPages.map((entry) => entry.route), locale))
      : '',
    guideRoutes.length > 0
      ? collapsible(`<h2 id="guias-relacionados">${esc(t(locale, 'chrome.relatedGuides'))}</h2>`, linkList(site, guideRoutes, locale))
      : '',
  ];
  const shell = calculatorShell(site, locale, breadcrumbNav(crumbs, locale), 'h1');
  const main = `${shell.bar}
      <article class="legal-article browse calc" data-calc-page data-current="${first ? esc(calcSlug(first)) : ''}">
        ${shell.heading}
        ${workbench ? `<div class="browse-body">
          ${workbench.side}
          <div class="browse-main">
            <div class="calc-grid">
              ${workbench.panel}
              <div class="calc-sections">
              ${sections.join('\n              ')}
              </div>
            </div>
          </div>
        </div>
        ${workbench.sheet}` : ''}
      </article>`;
  return documentHtml({
    head: headHtml({
      origin, route, title, description, imageAlt: title, jsonLd, locale,
      scripts: TOOL_SCRIPTS,
      styles: TOOL_STYLES,
      dataScript: isLocale && first ? toolI18nScript(locale, calcSlug(first)) : undefined,
    }),
    bodyClass: 'landing-home learning-page learning-hub tool-page workshop',
    portalNav: shell.hub,
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// Calculator page.

function toolField(field, locale, sourceSlug) {
  const messages = locale.messages.tools[sourceSlug]?.fields?.[field.name] ?? {};
  if (locale.prefix) {
    field = {
      ...field,
      label: messages.label ?? field.label,
      hint: messages.hint ?? field.hint,
      options: field.options ? field.options.map(([value, label]) => [value, messages.options?.[value] ?? label]) : undefined,
    };
  }
  const id = `campo-${field.name.replace(/_/g, '-')}`;
  const errorId = `${id}-erro`;
  const error = `<p class="tool-error" id="${errorId}" data-error-for="${field.name}" hidden></p>`;
  if (field.kind === 'checkbox') {
    return `<div class="tool-field tool-check">
                    <input id="${id}" name="${field.name}" type="checkbox" value="on">
                    <label for="${id}">${esc(field.label)}</label>
                  </div>`;
  }
  const hintId = `${id}-dica`;
  const unitId = `${id}-unidade`;
  const described = [field.unit && unitId, field.hint && hintId, errorId].filter(Boolean).join(' ');
  const hint = field.hint && !(sourceSlug === 'etanol-ou-gasolina' && field.name === 'consumo_gasolina') ? `\n                    <p class="tool-hint${field.showHint ? '' : ' sr-only'}" id="${hintId}">${esc(field.hint)}</p>` : '';
  const required = field.required ? ' required' : '';
  const example = messages.example
    ? t(locale, 'chrome.exampleShort', { example: messages.example })
    : '';
  const placeholder = field.required || field.value ? example : t(locale, 'chrome.optional');
  const money = field.money ? '<span class="tool-affix" aria-hidden="true">R$</span>' : '';
  const unit = field.unit ? `<span class="tool-affix tool-unit" id="${unitId}">${esc(field.unit)}</span>` : '';
  const step = (delta, sign, key) => `<button type="button" class="tool-step" data-step="${delta}" data-step-for="${id}" aria-label="${esc(t(locale, key))}">${sign}</button>`;
  let control;
  if (field.kind === 'select') {
    control = `<select id="${id}" name="${field.name}"${required} aria-describedby="${described}">${field.options.map(([value, label]) => `<option value="${esc(value)}">${esc(label)}</option>`).join('')}</select>${symbol('down', 17)}`;
  } else {
    const value = field.value ? ` value="${esc(field.value)}"` : '';
    control = `<input id="${id}" name="${field.name}" type="text" inputmode="${field.inputmode || 'decimal'}" autocomplete="off" spellcheck="false"${value}${placeholder ? ` placeholder="${esc(placeholder)}"` : ''}${required} aria-describedby="${described}">`;
  }
  const box = field.stepper
    ? `<div class="tool-input tool-stepper">${step(-1, '−', 'chrome.decrease')}${control}${step(1, '+', 'chrome.increase')}</div>`
    : `<div class="tool-input">${money}${control}${unit}</div>`;
  const fuel = sourceSlug === 'etanol-ou-gasolina' ? { gasolina: 'gasoline_regular', etanol: 'ethanol' }[field.name] : '';
  return `<div class="tool-field">
                    <label for="${id}">${fuel ? fuelIcon(fuel) : ''}${esc(field.label)}</label>
                    ${box}${hint}
                    ${error}
                  </div>`;
}

function toolI18nScript(locale, sourceSlug) {
  const toolMessages = locale.messages.tools[sourceSlug];
  if (!toolMessages) throw new Error(`i18n ${locale.code}: no calculator strings for ${sourceSlug}`);
  const fields = Object.fromEntries(Object.entries(toolMessages.fields).map(([name, field]) => [name, {
    label: field.label,
    ...(field.unit ? { unit: field.unit } : {}),
    ...(field.example ? { example: field.example } : {}),
  }]));
  const common = locale.messages.tools.common;
  const data = {
    decimal: locale.decimal,
    fields,
    messages: toolMessages.messages,
    validation: {
      ...common.validation,
      review: common.review,
      unknown: common.unknown,
      empty: common.empty,
      missing: common.missing,
    },
  };
  const json = JSON.stringify(data)
    .replace(/</g, '\\u003c')
    .replace(/>/g, '\\u003e')
    .replace(/&/g, '\\u0026');
  return `<script type="application/json" id="tool-i18n">${json}</script>`;
}

export function renderTool(site, tool, origin, locale) {
  const isLocale = Boolean(locale.prefix);
  const sourceSlug = calcSlug(tool);
  const toolsHub = localeHubRoute(locale, 'ferramentas');
  const url = `${origin}${tool.route}`;
  const crumbs = [
    homeCrumb(locale),
    { name: t(locale, 'chrome.tools'), route: toolsHub },
    { name: tool.title, route: tool.route },
  ];
  const entries = isLocale
    ? site.translations.filter((entry) => entry.locale === locale.code && entry.kind === 'tool')
    : site.tools;
  const workbench = calculator(site, locale, tool, entries, {
    headingTag: 'h1', current: 'page', actions: '\n                <!-- AFTER_CALCULATOR -->',
  });
  const relatedGuidesList = tool.related.filter((route) => site.registry.get(route)?.kind?.endsWith('guide'));
  const relatedOther = tool.related.filter((route) => !relatedGuidesList.includes(route));
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'WebApplication',
        '@id': `${url}#app`,
        name: tool.headline,
        url,
        description: tool.description,
        applicationCategory: 'UtilitiesApplication',
        operatingSystem: t(locale, 'chrome.browserOs'),
        browserRequirements: t(locale, 'chrome.browserRequirements'),
        inLanguage: locale.htmlLang,
        isAccessibleForFree: true,
        offers: { '@type': 'Offer', price: '0', priceCurrency: 'BRL' },
        datePublished: tool.datePublished,
        dateModified: tool.dateModified,
        publisher: publisherNode(origin, locale),
        isPartOf: { '@id': `${origin}/#website` },
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const pricesLink = `<a href="${localeRoute(locale, 'prices')}">${esc(t(locale, 'chrome.pricesAnpLabel'))}</a>`;
  const shell = calculatorShell(site, locale, breadcrumbNav(crumbs, locale), 'p');
  const main = `${shell.bar}
      <article class="legal-article browse calc" data-calc-page data-current="${esc(sourceSlug)}">
        ${shell.heading}
        <div class="browse-body">
          ${workbench.side}
          <div class="browse-main">
            <div class="calc-grid">
              ${workbench.panel}
              <div class="calc-sections">
              ${collapsibleSections(tool.html)}
              ${collapsible(`<h2 id="precos-de-referencia">${esc(t(locale, 'chrome.toolPrices'))}</h2>`, `<p>${t(locale, 'chrome.toolPricesBody', { prices: pricesLink })}</p>`)}
              ${collapsible(`<h2 id="guias-relacionados">${esc(t(locale, 'chrome.relatedGuides'))}</h2>`, `${linkList(site, relatedGuidesList, locale)}${relatedOther.length > 0 ? linkList(site, relatedOther, locale) : ''}`)}
              <p class="calc-summary">${esc(tool.description)}</p>
              ${datesLine(site, tool, locale, { published: false })}${tool.stale ? `\n              ${staleBanner(tool, locale)}` : ''}
              </div>
            </div>
          </div>
        </div>
        ${workbench.sheet}
      </article>`;
  return documentHtml({
    head: headHtml({
      origin,
      route: tool.route,
      title: tool.title,
      description: tool.description,
      imageAlt: tool.headline,
      jsonLd,
      scripts: TOOL_SCRIPTS,
      styles: TOOL_STYLES,
      locale,
      robots: tool.stale ? 'noindex,follow' : undefined,
      canonical: !tool.stale,
      dataScript: isLocale && sourceSlug !== FREIGHT_TOOL ? toolI18nScript(locale, sourceSlug) : undefined,
    }),
    bodyClass: 'landing-home learning-page tool-page workshop',
    portalNav: shell.hub,
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// Translated app tutorials.

export function renderTutorial(site, entry, origin, locale) {
  const hub = entry.kind === 'tutorial-hub';
  const url = `${origin}${entry.route}`;
  const title = hub ? entry.title : `${entry.title} | ${entry.tutorial.common.metaLabel}`;
  const crumbs = [homeCrumb(locale)];
  if (!hub) {
    const hubEntry = site.registry.get(entry.tutorial.hubRoute);
    crumbs.push({ name: hubEntry.title, route: hubEntry.route });
  }
  crumbs.push({ name: entry.title, route: entry.route });
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': hub ? 'CollectionPage' : 'Article',
        '@id': `${url}#webpage`,
        url,
        name: htmlTitle(title),
        description: entry.description,
        dateModified: entry.lastmod,
        inLanguage: locale.htmlLang,
        isPartOf: { '@id': `${origin}/#website` },
        publisher: publisherNode(origin, locale),
      },
      breadcrumbNode(crumbs, origin, url),
    ],
  };
  const navigation = (route, label) => localizedNavigationLink(site, locale, route, label);
  const main = `${breadcrumbNav(crumbs, locale)}
      ${renderTutorialContent(entry, navigation)}`;
  return documentHtml({
    head: headHtml({
      origin, route: entry.route, title, description: entry.description,
      ogType: hub ? 'website' : 'article', jsonLd, locale,
    }),
    bodyClass: `landing-home learning-page${hub ? ' learning-hub' : ''}`,
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// E-E-A-T pages (/sobre/, /politica-editorial/).

export function renderPage(site, page, origin, locale, chatGuides) {
  const url = `${origin}${page.route}`;
  const contributors = page.translationOf === '/contribuidores/';
  const ai = (page.translationOf || page.route) === '/ia/';
  const crumbs = [homeCrumb(locale), { name: page.title, route: page.route }];
  const graph = [
    {
      '@type': page.schemaType,
      '@id': `${url}#webpage`,
      url,
      name: htmlTitle(page.title),
      description: page.description,
      inLanguage: locale.htmlLang,
      dateModified: page.dateModified,
      isPartOf: { '@id': `${origin}/#website` },
      about: { '@id': `${origin}/#organization` },
      publisher: publisherNode(origin, locale),
    },
    breadcrumbNode(crumbs, origin, url),
  ];
  if ((page.translationOf || page.route) === '/sobre/') {
    graph.push({
      '@type': 'Organization',
      '@id': `${url}#equipe`,
      name: t(locale, 'chrome.team'),
      url,
      parentOrganization: { '@id': `${origin}/#organization` },
      publishingPrinciples: `${origin}${site.localizedRoute('/politica-editorial/', locale.code)}`,
      sameAs: [GITHUB_URL],
    });
  }
  const updated = `<time datetime="${page.dateModified}">${formatDateLong(page.dateModified, locale)}</time>`;
  const legalNotice = page.legal
    ? `<p class="callout">${esc(t(locale, 'chrome.legalTranslation'))} <a href="${esc(page.translationOf)}" hreflang="pt-BR" lang="pt-BR">Português</a></p>`
    : '';
  const main = ai ? renderAI(site, page, locale, crumbs, updated, chatGuides) : `${breadcrumbNav(crumbs, locale)}
      <article class="legal-article">
        <h1>${esc(page.headline)}</h1>
        <p class="article-lead">${esc(page.description)}</p>
        <p class="article-meta">${t(locale, 'chrome.pageUpdated', { date: updated, team: esc(t(locale, 'chrome.team')) })}</p>${page.stale ? `\n        ${staleBanner(page, locale)}` : ''}
${legalNotice}
${page.html}
${contributors ? `        <div id="contributors-list" data-language="${esc(locale.code)}" aria-live="polite">
          <p>The list is currently unavailable.</p>
        </div>
        <noscript><p>The live list requires JavaScript. The text above explains who qualifies as a contributor.</p></noscript>` : ''}
      </article>`;
  return documentHtml({
    head: headHtml({
      origin,
      route: page.route,
      title: page.title,
      description: page.description,
      imageAlt: page.headline,
      jsonLd: { '@context': 'https://schema.org', '@graph': graph },
      locale,
      extraMeta: contributors ? ['<meta name="abastevo-api" content="{{ABASTEVO_API_ORIGIN}}">'] : [],
      scripts: contributors ? ['/assets/contributors.js'] : [],
      robots: page.legal || page.stale ? 'noindex,follow' : undefined,
      canonical: !page.legal && !page.stale,
    }),
    bodyClass: 'landing-home legal-document',
    main,
    locale,
  });
}

// ---------------------------------------------------------------------------
// Shared footer columns and home sections.

export function renderFooterColumns(site, locale) {
  const localized = Boolean(locale.prefix);
  const chrome = (key) => t(locale, `chrome.${key}`);
  const link = (source, key) => localizedNavigationLink(site, locale, source, chrome(key));
  const portal = (kind, key) => `<a href="${localeRoute(locale, kind)}">${esc(chrome(key))}</a>`;
  const states = STATES.map((state) => `<li><a href="${localeRoute(locale, 'prices', '', state.uf)}">${esc(state.name)}</a></li>`).join('');
  const categories = site.categories.map((category) =>
    localizedNavigationLink(site, locale, category.route, t(locale, `categories.${category.slug}.name`)),
  ).join('');
  const tools = site.tools.map((tool) => {
    const target = site.localizedRoute(tool.route, locale.code);
    const label = target === tool.route ? TOOL_NAV_LABELS[tool.slug] || tool.title : site.routeLabel(target);
    return localizedNavigationLink(site, locale, tool.route, label);
  }).join('');
  const appHref = localized ? `${locale.prefix}/#aplicativo` : '#aplicativo';
  return `<div class="footer-cols footer-cols-hubs">
        <nav aria-label="${esc(chrome('prices'))}" class="footer-col-precos">
          <h2>${esc(chrome('prices'))}</h2>
          ${portal('prices', 'footerPrices')}
          ${link('/consultar/', 'footerConsult')}
          ${link('/fiscalizacao/', 'footerEnforcement')}
          ${portal('methodology', 'footerMethodology')}
          ${localized ? portal('data', 'footerData') : ''}
          <ul class="footer-states">${states}</ul>
        </nav>
        <nav aria-label="${esc(chrome('guides'))}">
          <h2>${esc(chrome('guides'))}</h2>
          ${link('/guias/', 'footerAllGuides')}
          ${categories}
          ${link('/como-usar/', 'footerHowTo')}
          <a href="${appHref}">${esc(chrome('footerApp'))}</a>
        </nav>
        <nav aria-label="${esc(chrome('tools'))}">
          <h2>${esc(chrome('tools'))}</h2>
          ${link('/ferramentas/', 'footerAllTools')}
          ${link('/revendas/', 'footerRevendas')}
          ${site.market ? localizedNavigationLink(site, locale, '/mercado/', 'Abastevo Mercado') : ''}
          ${link('/ia/', 'footerAI')}
          ${link('/pesquisa-com-ia/', 'footerAISearch')}
          <a href="/empresas/">${esc(chrome('footerEmpresas'))}</a>
          ${site.registry.has('/fiscal/') ? localizedNavigationLink(site, locale, '/fiscal/', 'Abastevo Fiscal (beta)') : ''}
          <a href="${DEVELOPERS_URL}">${esc(chrome('footerApi'))}</a>
          ${tools}
        </nav>
        <nav aria-label="${esc(t(locale, 'roads.nav.title'))}">
          <h2>${esc(t(locale, 'roads.nav.title'))}</h2>
          ${site.roadPages.map((entry) => localizedNavigationLink(site, locale, entry.route, t(locale, `roads.nav.${entry.dataset}`))).join('')}
        </nav>
        <nav aria-label="${esc(chrome('project'))}">
          <h2>${esc(chrome('project'))}</h2>
          ${link('/sobre/', 'footerAbout')}
          ${link('/pauta/', 'footerPauta')}
          ${link('/politica-editorial/', 'footerEditorial')}
          ${link('/contribuidores/', 'footerContributors')}
          ${link('/forum/', 'footerForum')}
          <a href="${GITHUB_URL}">${esc(chrome('github'))}</a>
          <a href="${GITHUB_URL}/issues">${esc(chrome('footerContact'))}</a>
          <a href="${GITHUB_URL}/blob/main/TRADEMARKS.md">${esc(chrome('footerTrademarks'))}</a>
          ${localized ? `<a href="/" lang="pt-BR" hreflang="pt-BR">${NATIVE_NAMES['pt-BR']}</a>` : ''}
        </nav>
        <nav aria-label="${esc(chrome('privacy'))}">
          <h2>${esc(chrome('privacy'))}</h2>
          ${link('/privacidade/', 'footerPrivacy')}
          ${link('/excluir-conta/', 'footerDelete')}
          ${link('/termos/', 'footerTerms')}
        </nav>
      </div>`;
}

// The list is complete without JavaScript; main.js reveals the search and the
// region filter and turns the regions into an accordion on phones.
export function renderHomeStates(locale) {
  const copy = (key) => esc(t(locale, `home.states.${key}`));
  const regionOf = new Map(Object.entries(STATE_REGIONS).flatMap(([region, ufs]) => ufs.map((uf) => [uf, region])));
  const items = STATES.map((s) => `<li data-region="${regionOf.get(s.uf)}"><a href="${localeRoute(locale, 'prices', '', s.uf)}"><span class="state-uf" aria-hidden="true">${s.uf.toUpperCase()}</span><span class="state-name">${esc(s.name)}</span></a></li>`);
  const filter = (region, label) => `<button type="button" data-region="${region}" aria-pressed="${region === ''}">${label}</button>`;
  const filters = [filter('', copy('all')), ...Object.keys(STATE_REGIONS).map((region) => filter(region, copy(`regions.${region}`)))];
  return `<section id="precos-por-estado" class="block home-states">
      <div class="shell" data-state-browser>
        <div class="state-head">
          <h2 class="h2">${esc(t(locale, 'chrome.homeStatesTitle'))}</h2>
          <label class="state-search" hidden><span class="sr-only">${copy('search')}</span><input type="search" name="estado" placeholder="${copy('search')}" autocomplete="off" enterkeyhint="search"></label>
        </div>
        <div class="state-filters" role="group" aria-label="${copy('regionsLabel')}" hidden>
          ${filters.join('\n          ')}
        </div>
        <ul class="state-list">
          ${items.join('\n          ')}
        </ul>
        <p class="state-empty" role="status" hidden>${copy('empty')}</p>
        <div class="state-foot">
          <a class="state-all" href="${localeRoute(locale, 'prices')}"><span>${esc(t(locale, 'chrome.homeSeePrices'))}</span> ${homeArrow}</a>
          <a class="home-more" href="${localeRoute(locale, 'methodology')}">${esc(t(locale, 'chrome.homeHowCollected'))}</a>
        </div>
      </div>
    </section>`;
}

export function renderHomeHero(locale) {
  return `<h1 class="lp-title">${esc(t(locale, 'home.hero.title'))}</h1>
          <p class="lp-lead">${esc(t(locale, 'home.hero.lead'))}</p>`;
}

const homeArrow = '<svg class="home-arrow" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 12h16m-7-7 7 7-7 7"/></svg>';

// Responsive artwork is registered in static/assets/art/provenance.json.
const GUIDE_PHOTO = { small: 'guide-road-600w.a778f968.webp', large: 'guide-road-1144w.702aa975.webp' };
const guideIcons = {
  'como-e-formado-o-preco-da-gasolina': '<path d="m3 13 10-10h6l2 2v6L11 21Z"/><circle cx="16.5" cy="7.5" r=".65"/>',
  'como-economizar-combustivel': '<path d="M4 16C2 7 9 4 21 3c0 11-7 17-15 14M3 21q2-7 11-12"/>',
  'combustivel-adulterado': '<path d="M12 2c-2 3-7 8-7 13a7 7 0 0 0 14 0c0-5-5-10-7-13Z"/>',
};
const toolShortcuts = ['custo-de-viagem', 'calculadora-de-frete', 'consumo-medio'];

const routeSlug = (route) => route.split('/').filter(Boolean).pop();

function homeHead(locale, title, href, fullKey) {
  return `<div class="home-head">
          <h2 class="h2">${esc(title)}</h2>
          <a href="${href}" aria-label="${esc(t(locale, fullKey))}">${esc(t(locale, fullKey + 'Short'))} ${homeArrow}</a>
        </div>`;
}

function homeRows(entries, locale, family, icons) {
  return `<ul class="home-rows">${entries.map(({ slug, entry }) =>
    `<li><a href="${entry.route}">${icon(icons[slug], 'home-icon')}<strong>${esc(t(locale, `home.${family}.cards.${slug}.title`))}</strong>${homeArrow}</a></li>`,
  ).join('')}</ul>`;
}

// Localized twins keep the pt-BR order, so the slug that selects the short
// home copy always comes from the source route.
function homeEntries(site, sources, locale) {
  return sources
    .map((source) => ({
      slug: routeSlug(source.route),
      entry: site.registry.get(site.localizedRoute(source.route, locale.code)),
    }))
    .filter(({ entry }) => !locale.prefix || entry.locale === locale.code);
}

export function renderHomeGuides(site, locale) {
  const entries = homeEntries(site, site.popularGuides, locale);
  if (!entries.length) return '';
  const featured = entries.find(({ slug }) => slug === 'etanol-ou-gasolina');
  const rest = entries.filter(({ slug }) => Object.hasOwn(guideIcons, slug));
  const allRoute = locale.prefix ? localeHubRoute(locale, 'guias') : '/guias/';
  return `<section id="guias-populares" class="home-guides">
        ${homeHead(locale, t(locale, 'chrome.homeGuides'), allRoute, 'chrome.homeAllGuides')}
        ${featured ? `<a class="guide-feature" href="${featured.entry.route}">
          <img src="/assets/art/${GUIDE_PHOTO.large}" srcset="/assets/art/${GUIDE_PHOTO.small} 600w, /assets/art/${GUIDE_PHOTO.large} 1144w" sizes="(min-width: 80rem) 34rem, (min-width: 60rem) 43vw, 88vw" width="1144" height="521" alt="" loading="lazy" decoding="async">
          <h3>${esc(t(locale, 'home.guides.cards.etanol-ou-gasolina.title'))}</h3>
          <span class="home-more">${esc(t(locale, 'home.guides.read'))} ${homeArrow}</span>
        </a>` : ''}
        ${homeRows(rest, locale, 'guides', guideIcons)}
      </section>`;
}

function renderQuickCompare(locale, entry) {
  const copy = (key) => esc(t(locale, `home.tools.compare.${key}`));
  const percent = locale.decimal === '.' ? '66.6%' : '66,6%';
  // Read-only until main.js enables them, so the printed result never goes stale.
  const field = (name, label, example) => `<label>${copy(label)}<input type="text" name="${name}" value="${copy(example)}" inputmode="decimal" autocomplete="off" maxlength="12" aria-describedby="quick-description" readonly></label>`;
  return `<div class="quick-compare" data-quick-compare data-decimal="${esc(locale.decimal)}" data-ethanol="${copy('ethanolWins')}" data-gasoline="${copy('gasolineWins')}" data-tie="${copy('tie')}" data-ratio="${copy('ratio')}" data-invalid="${copy('invalid')}">
          <h3><a href="${entry.route}">${copy('title')}<span class="sr-only"> · ${copy('more')}</span></a></h3>
          <p class="sr-only" id="quick-description">${copy('intro')}</p>
          <div class="quick-fields">
            ${field('etanol', 'ethanol', 'exampleEthanol')}
            ${field('gasolina', 'gasoline', 'exampleGasoline')}
          </div>
          <div class="quick-result" role="status" aria-atomic="true">
            <svg aria-hidden="true" width="26" height="26" viewBox="0 0 24 24"><circle cx="12" cy="12" r="11" fill="currentColor"/><path d="m6.5 12 3.6 3.7 7.5-8" fill="none" stroke="#001f17" stroke-width="2.3"/></svg>
            <strong data-quick-verdict>${copy('ethanolWins')}</strong>
            <span data-quick-ratio>${percent}</span>
          </div>
          <div class="quick-meter" aria-hidden="true"><span></span><b>70%</b></div>
        </div>`;
}

export function renderHomeTools(site, locale) {
  const entries = homeEntries(site, site.tools, locale);
  if (!entries.length) return '';
  const allRoute = locale.prefix ? localeHubRoute(locale, 'ferramentas') : '/ferramentas/';
  const compare = entries.find(({ slug }) => slug === 'etanol-ou-gasolina');
  const items = entries.filter(({ slug }) => toolShortcuts.includes(slug));
  return `<section id="ferramentas" class="home-tools">
        ${homeHead(locale, t(locale, 'chrome.homeTools'), allRoute, 'chrome.homeAllTools')}
        ${compare ? renderQuickCompare(locale, compare.entry) : ''}
        ${homeRows(items, locale, 'tools', TOOL_ICONS)}
      </section>`;
}

/** Render the same home modules for every language from the canonical home template. */
export function renderHomeMain(template, site, locale, storeState) {
  const copy = (key) => esc(t(locale, 'home.' + key));
  const route = (source, fragment = '') => {
    const kind = { '/precos/': 'prices', '/metodologia/': 'methodology' }[source];
    const href = kind ? localeRoute(locale, kind) : site.localizedRoute(source, locale.code);
    return `href="${esc(href + fragment)}"${locale.prefix && href === source ? ' hreflang="pt-BR"' : ''}`;
  };
  let main = template
    .replace('{{HOME_SEARCH_ACTION}}', () => esc(localeRoute(locale, 'search')))
    .replace(/<!-- HOME_FISCAL -->([\s\S]*?)<!-- \/HOME_FISCAL -->/, (_, link) => site.registry.has('/fiscal/') ? link : '')
    .replace('<!-- HOME_MARKET -->', () => {
      if (!site.market || locale.prefix) return '';
      return marketFeature(site.market, CARD_ARROW, locale);
    })
    .replace('<!-- HOME_ANDROID_STATUS -->', () => storeState === 'published'
      ? `<span class="channel-ready">${copy('app.play.available')}</span>` : '')
    .replace('<!-- HOME_HERO -->', () => renderHomeHero(locale))
    .replace('<!-- HOME_PUMP -->', () => nationalPump(key => copy('hero.' + key)))
    .replace('<!-- HOME_PRELAUNCH -->', () => storeState === 'published' ? '' : `<p class="fine">${copy('hero.status.prelaunch')}</p>`)
    .replace('<!-- HOME_ACCOUNT -->', () => storeState === 'published' ? `<p>${copy('hero.status.published')}</p>` : '')
    .replace('<!-- HOME_STATES -->', () => renderHomeStates(locale))
    .replace('<!-- HOME_GUIDES -->', () => renderHomeGuides(site, locale))
    .replace('<!-- HOME_TOOLS -->', () => renderHomeTools(site, locale))
    .replaceAll(/\{\{HOME_TEXT:([a-zA-Z.]+)\}\}/g, (_, key) => copy(key))
    .replaceAll(/\{\{HOME_STORE_TEXT:([a-zA-Z.]+)\}\}/g, (_, key) => copy(key + '.' + storeState))
    .replaceAll(/\{\{HOME_LINK:(\/[a-z/-]+\/?)(#[a-z-]+)?\}\}/g, (_, source, fragment) => route(source, fragment));
  if (locale.prefix) {
    const features = ['weekly', 'community', 'navigation', 'fill', 'offline', 'forum'];
    const descriptions = features.map((key) =>
      `<figure class="app-shot" role="listitem"><figcaption><strong>${copy(`app.features.${key}.title`)}</strong> ${copy(`app.features.${key}.body`)}</figcaption></figure>`
    );
    const gallery = `<div class="app-gallery" role="list" aria-label="${copy('app.featuresLabel')}" tabindex="0">
          ${descriptions.join('\n          ')}
        </div>`;
    main = main
      .replace(/<!-- HOME_CAPTURES -->[\s\S]*?<!-- \/HOME_CAPTURES -->/, () => gallery)
      .replace('<!-- HOME_CAPTURE_LINK -->', () => `<a class="text-link" href="/#aplicativo" hreflang="pt-BR">${copy('app.portugueseCaptures')}</a>`);
  }
  if (/\{\{HOME_/.test(main)) throw new Error('Unrendered home template marker for ' + locale.code);
  return main;
}

export function renderLocaleHome(origin, locale, main, appSchema) {
  const route = `${locale.prefix}/`;
  const url = `${origin}${route}`;
  const title = t(locale, 'home.title');
  const description = t(locale, 'home.description');
  const jsonLd = {
    '@context': 'https://schema.org',
    '@graph': [
      {
        '@type': 'WebPage',
        '@id': `${url}#webpage`,
        url,
        name: htmlTitle(title),
        description,
        inLanguage: locale.htmlLang,
        isPartOf: { '@id': `${origin}/#website` },
        about: { '@id': `${origin}/#organization` },
        publisher: publisherNode(origin, locale),
      },
      ...(appSchema ? [appSchema] : []),
    ],
  };
  const head = headHtml({ origin, route, title, description, imageAlt: title, jsonLd, locale });
  return `<!DOCTYPE html>
<html lang="${esc(locale.htmlLang)}">
${head}
<body class="landing-home">
  <a href="#conteudo" class="skip-link">${esc(t(locale, 'chrome.skip'))}</a>

  <!-- LEARNING_HEADER -->

  ${main}

  <!-- LEARNING_FOOTER -->
</body>
</html>
`;
}

// ---------------------------------------------------------------------------
// Localized chrome and the language switcher.

function localizedPortalLinks(locale) {
  return [['prices', 'footerPrices'], ['methodology', 'footerMethodology'], ['data', 'footerData']]
    .map(([kind, label]) => `<a href="${localeRoute(locale, kind)}">${esc(t(locale, `chrome.${label}`))}</a>`);
}

// Each language's home, which no header entry stands for.
const HOMES = new Set(['/', '/en/', '/es/']);

/** `page` on the entry's own page, `true` below it, empty anywhere else. */
export function currentMark(href, route) {
  if (!href.startsWith('/') || href.includes('#') || HOMES.has(href)) return '';
  if (href === route) return 'page';
  return route.startsWith(href) ? 'true' : '';
}

/** Marks where the reader is in the bar and in the menu (B-BR-SEO-76). */
export function markCurrent(header, route) {
  return header.replace(/<nav class="(?:topnav|site-nav)"[\s\S]*?<\/nav>/g, (nav) => nav.replace(/<a href="([^"]*)"/g, (link, href) => {
    const mark = currentMark(href, route);
    return mark ? `${link} aria-current="${mark}"` : link;
  }));
}

export function renderLocalizedHeader(site, locale, languagePicker) {
  const homeHref = `${locale.prefix}/`;
  const chrome = (key) => t(locale, `chrome.${key}`);
  const link = (source, key, options) => localizedNavigationLink(site, locale, source, chrome(key), options);
  const sectionLink = (section, label) => `<a href="${homeHref}#${section}">${esc(label)}</a>`;
  const appLink = sectionLink('aplicativo', chrome('footerApp'));
  const hubs = [link('/como-usar/', 'footerHowTo'), link('/guias/', 'guides'), link('/ferramentas/', 'tools'), link('/revendas/', 'revendas')];
  const portal = localizedPortalLinks(locale);
  // B-BR-SEO-66: short labels keep every destination on one line.
  const portugueseNote = t(locale, 'chrome.linkInPortuguese', { label: '' }).trim();
  const nav = [
    `<a href="${localeRoute(locale, 'prices')}">${esc(chrome('navPrices'))}</a>`,
    appLink,
    link('/como-usar/', 'navHowTo'),
    ...hubs.slice(1, 3),
    `<a href="/revendas/" hreflang="pt-BR">${esc(chrome('revendas'))} <small>${esc(portugueseNote)}</small></a>`,
    link('/ia/', 'ai'),
    `<a href="${DEVELOPERS_URL}" hreflang="pt-BR">API <small>${esc(portugueseNote)}</small></a>`,
  ].join('\n        ');
  const menu = [
    sectionLink('explorar', chrome('navExplore')),
    appLink,
    sectionLink('perguntas', chrome('navQuestions')),
    link('/consultar/', 'navConsultData'),
    localizedNavigationLink(site, locale, '/pedagios/', t(locale, 'roads.nav.menu')),
    ...hubs,
    link('/ia/', 'ai'),
    `<a href="${DEVELOPERS_URL}" hreflang="pt-BR">${esc(t(locale, 'chrome.linkInPortuguese', { label: 'API' }))}</a>`,
    ...portal,
    link('/sobre/', 'footerAbout'),
    link('/politica-editorial/', 'footerEditorial'),
    link('/privacidade/', 'footerPrivacy'),
  ].join('\n            ');
  return `<header class="topbar">
    <div class="shell topbar-inner">
      <a href="${homeHref}" class="brand" aria-label="${esc(t(locale, 'chrome.brandHome'))}">
        <img src="/assets/brand/abastevo-logo.svg" alt="" width="28" height="28">
        <img src="/assets/brand/abastevo-wordmark.svg" alt="abastevo" class="brand-word" width="96" height="12">
      </a>
      <nav class="topnav" aria-label="${esc(t(locale, 'chrome.mainNav'))}">
        ${nav}
      </nav>
      <div class="topbar-actions">
        <a class="topbar-link" href="${GITHUB_URL}" target="_blank" rel="noopener" aria-label="${esc(t(locale, 'chrome.githubLabel'))}"><img class="topbar-github-mark" src="/assets/brand/github-mark.svg" width="18" height="18" alt=""><span class="hide-sm">${esc(t(locale, 'chrome.github'))}</span></a>
        ${languagePicker}
        ${link('/consultar/', 'navConsultData', { className: 'pill-light hide-sm' })}
        <details class="nav-toggle" name="landing-header">
          <summary class="nav-button" aria-label="${esc(t(locale, 'chrome.openMenu'))}"><span aria-hidden="true"></span></summary>
          <nav class="site-nav" aria-label="${esc(t(locale, 'chrome.mainNav'))}">
            ${menu}
          </nav>
        </details>
      </div>
    </div>
  </header>`;
}

export function renderLocalizedFooter(site, locale) {
  return `<footer class="footer">
    <div class="shell">
      <div class="footer-top">
        <a href="${locale.prefix}/" class="brand" aria-label="${esc(t(locale, 'chrome.brandHome'))}">
          <img src="/assets/brand/abastevo-logo.svg" alt="" width="28" height="28">
          <img src="/assets/brand/abastevo-wordmark.svg" alt="abastevo" class="brand-word" width="96" height="12">
        </a>
        <p class="footer-tagline">${esc(t(locale, 'chrome.footerTagline'))}</p>
      </div>
      ${renderFooterColumns(site, locale)}
      <div class="footer-legal">
        <p>${esc(t(locale, 'chrome.footerLegal'))}</p>
      </div>
    </div>
  </footer>`;
}

function renderLanguageLink(member) {
  return `<a href="${esc(member.route)}" lang="${esc(member.htmlLang)}" hreflang="${esc(member.hreflang)}">${esc(member.languageName)}</a>`;
}

export function renderHeaderLanguagePicker(members, locale) {
  const label = t(locale, 'chrome.languages');
  const options = members.map((member) => member.code === locale.code
    ? `<li><span lang="${esc(member.htmlLang)}" aria-current="true">${esc(member.languageName)}</span></li>`
    : `<li>${renderLanguageLink(member)}</li>`);
  return `<details class="language-picker" name="landing-header">
          <summary aria-label="${esc(label)} · ${esc(locale.messages.languageName)}">
            <span class="language-picker-globe" aria-hidden="true"></span>
            <span class="language-picker-code" aria-hidden="true">${esc(locale.code)}</span>
          </summary>
          <ul class="language-picker-options">
            ${options.join('\n            ')}
          </ul>
        </details>`;
}

// A self-contained example. Only the signed portal can create a real file.
function renderAI(site, page, locale, crumbs, updated, chatGuides) {
  const label = (key, vars) => esc(t(locale, 'ai.' + key, vars));
  const headings = page.headings.filter(h => h.level === 2);
  const volumes = [40, 80, 120];
  const centsPerLitre = 629;
  const brl = cents => 'R$ ' + (cents / 100).toFixed(2).replace('.', locale.code === 'en' ? '.' : ',');
  const choices = volumes.map(n => `<label><input type="radio" name="litres" value="${n}"${n === 80 ? ' checked' : ''}><span>${n} L</span></label>`).join('');
  const amounts = volumes.map(n =>
    `<span data-litres="${n}"><strong>${brl(n * centsPerLitre)}</strong> ${n} L × ${brl(centsPerLitre)}/L</span>`
  ).join('');
  return `${breadcrumbNav(crumbs, locale)}
    <div class="ai-intro">
      <div>
        <span class="ai-status">${label('status')}</span>
        <h1>${esc(page.headline)}</h1>
        <p>${esc(page.description)}</p>
        <a href="#ai-guide" class="btn-dark">${label('cta')}</a>
      </div>
      <figure class="ai-sample">
        <figcaption>
          <span><img src="/assets/brand/abastevo-logo.svg" width="40" height="40" alt="">Abastevo</span>
          <span>${label('example')}</span>
        </figcaption>
        <p>${label('question')}</p>
        <fieldset>
          <legend>${label('litres')}</legend>
          <div class="ai-volumes">${choices}</div>
          <output aria-live="polite" aria-atomic="true">
            <span>${label('estimate')}${amounts}</span>
            <img src="/assets/art/ai-pump-384w.5bfb52fc.webp" width="384" height="384" alt="" decoding="async">
          </output>
        </fieldset>
        <small>
          <svg aria-hidden="true" width="18" height="18" viewBox="3 3 18 18" fill="none" stroke="currentColor" stroke-width="1.4" stroke-linejoin="round"><path d="M6 11h12v9H6zM8.5 11V8a3.5 3.5 0 0 1 7 0v3M12 14v3"/></svg>
          ${label('pending')}
        </small>
      </figure>
    </div>
    ${chatGuide(chatGuides, locale.code, label, headings)}
    <div class="ai-body">
      <nav class="ai-index" aria-label="${esc(t(locale, 'chrome.toc'))}">
        <strong>${esc(t(locale, 'chrome.toc'))}</strong>
        <a href="#ai-guide">${label('guide')}</a>
        ${headings.map(h => `<a href="#${h.id}">${h.html}</a>`).join('')}
      </nav>
      <article class="legal-article">
        <p class="article-meta">${t(locale, 'chrome.pageUpdated', { date: updated, team: esc(t(locale, 'chrome.team')) })}</p>
        ${locale.prefix ? `<p class="article-editorial">${label('disclosure')} <a href="/ia/" hreflang="pt-BR" lang="pt-BR">Português</a></p>` : ''}
        ${page.stale ? staleBanner(page, locale) : ''}
        <p>${label('search')} ${localizedNavigationLink(site, locale, '/pesquisa-com-ia/', t(locale, 'chrome.footerAISearch'))}.</p>
        ${page.html}
      </article>
    </div>`;
}
