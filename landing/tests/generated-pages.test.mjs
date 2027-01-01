import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from '../scripts/build.mjs';
import { loadSite, htmlTitle } from '../scripts/content/site.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const ORIGIN = 'https://abastevo.com.br';
const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-generated-'));
build({ projectRoot: root, outDir, origin: ORIGIN });
const site = loadSite(root);
test.after(() => fs.rmSync(outDir, { recursive: true, force: true }));

const read = (route) => fs.readFileSync(path.join(outDir, route === '/' ? 'index.html' : `${route.slice(1)}index.html`), 'utf8');
const jsonLd = (html) => [...html.matchAll(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/g)].map((m) => JSON.parse(m[1]));
const nodes = (html) => jsonLd(html).flatMap((d) => d['@graph'] || [d]);
const visibleText = (html) => decode(html.replace(/<script[\s\S]*?<\/script>/g, " ").replace(/<[^>]+>/g, " ")).replace(/\s+/g, " ");
const decode = (s) => s.replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&amp;/g, '&');

const mdGuides = [...site.registry.values()].filter((e) => e.kind === 'guide' && !e.locale);

test('every Markdown guide renders the shared article layout', () => {
  assert.ok(mdGuides.length >= 10, 'editorial wave 1 ships ten Markdown guides');
  for (const guide of mdGuides) {
    const html = read(guide.route);
    const category = site.categories.find((c) => c.slug === guide.category);
    const url = `${ORIGIN}${guide.route}`;

    assert.ok(html.includes(`<title>${htmlTitle(guide.title)}</title>`), `${guide.route} title`);
    assert.ok(html.includes(`<link rel="canonical" href="${url}">`), `${guide.route} self canonical`);
    assert.ok(html.includes('<meta property="og:type" content="article">'), `${guide.route} og:type article`);
    assert.ok(html.includes(`<meta property="article:modified_time" content="${guide.dateModified}">`));
    assert.match(html, /<body class="landing-home learning-page article-page">/);

    // Breadcrumbs: Início › Guias › Categoria › Artigo, mirrored in JSON-LD.
    const crumbs = html.match(/<nav class="site-crumb"[\s\S]*?<\/nav>/)[0];
    assert.ok(crumbs.includes('<a href="/">Início</a>'));
    assert.ok(crumbs.includes('<a href="/guias/">Guias</a>'));
    assert.ok(crumbs.includes(`<a href="${category.route}">${category.name}</a>`));
    assert.ok(decode(crumbs).includes(`<strong aria-current="page">${guide.title}</strong>`));
    const breadcrumb = nodes(html).find((n) => n['@type'] === 'BreadcrumbList');
    assert.deepEqual(breadcrumb.itemListElement.map((i) => i.item), [`${ORIGIN}/`, `${ORIGIN}/guias/`, `${ORIGIN}${category.route}`, url]);
    assert.deepEqual(breadcrumb.itemListElement.map((i) => i.position), [1, 2, 3, 4]);

    // Article JSON-LD describes what is visible.
    const article = nodes(html).find((n) => n['@type'] === 'Article');
    assert.ok(article, `${guide.route} Article JSON-LD`);
    assert.equal(article.headline, guide.headline);
    assert.ok(decode(html).includes(`<h1>${guide.headline}</h1>`), 'headline matches the visible H1');
    assert.equal(article.description, guide.description);
    assert.equal(article.datePublished, guide.datePublished);
    assert.equal(article.dateModified, guide.dateModified);
    assert.equal(article.mainEntityOfPage, url);
    assert.equal(article.image, ORIGIN + '/assets/social/' + guide.route.slice(1, -1).replaceAll('/', '-') + '.png');
    assert.ok(html.includes('<meta property="og:image" content="' + article.image + '">'));
    for (const role of ['author', 'publisher']) {
      assert.equal(article[role]['@type'], 'Organization');
      assert.equal(article[role].name, 'Equipe abastevo');
      assert.equal(article[role].url, `${ORIGIN}/sobre/`);
    }
    assert.ok(!html.includes('aggregateRating') && !html.includes('"review"'), 'no fabricated ratings');

    // Visible dates and editorial line.
    assert.ok(html.includes(`<time datetime="${guide.datePublished}">`), 'visible publication date');
    assert.ok(html.includes(`<time datetime="${guide.dateModified}">`), 'visible update date');
    assert.ok(html.includes('Por <a href="/sobre/">Equipe abastevo</a>'), 'editorial byline');
    assert.ok(html.includes('<a href="/politica-editorial/">política editorial</a>'), 'editorial policy link');

    // "Continue explorando" mirrors the related routes; "Leia também" links other guides.
    const explore = html.match(/<h2 id="continue-explorando">[\s\S]*?<\/section>/)[0];
    assert.deepEqual([...explore.matchAll(/href="([^"]+)"/g)].map((m) => m[1]), guide.related);
    const readAlso = html.match(/<h2 id="leia-tambem">[\s\S]*?<\/section>/)[0];
    const readRoutes = [...readAlso.matchAll(/href="([^"]+)"/g)].map((m) => m[1]);
    assert.equal(readRoutes.length, 3);
    for (const route of readRoutes) {
      assert.notEqual(route, guide.route);
      assert.ok(site.guides.some((g) => g.route === route), `${route} is a guide`);
    }
  }
});

test('/guias/ is the articles hub with every category and guide', () => {
  const html = read('/guias/');
  for (const category of site.categories) assert.ok(html.includes(`href="${category.route}"`), `hub links ${category.route}`);
  for (const guide of site.guides) assert.ok(html.includes(`href="${guide.route}"`), `hub links ${guide.route}`);
  const page = nodes(html).find((n) => n['@type'] === 'CollectionPage');
  assert.equal(page.mainEntity['@type'], 'ItemList');
  assert.equal(page.mainEntity.itemListElement.length, site.guides.length);
  assert.ok(html.includes('href="/ferramentas/"'), 'hub links the tools hub');
});

test('category hubs list exactly their guides with a 3-level breadcrumb', () => {
  for (const category of site.categories) {
    const html = read(category.route);
    const members = site.guides.filter((g) => g.category === category.slug);
    const list = html.match(/<h2 id="artigos">[\s\S]*?<\/ul>/)[0];
    assert.deepEqual([...list.matchAll(/href="([^"]+)"/g)].map((m) => m[1]).sort(), members.map((g) => g.route).sort());
    const breadcrumb = nodes(html).find((n) => n['@type'] === 'BreadcrumbList');
    assert.equal(breadcrumb.itemListElement.length, 3);
    assert.equal(breadcrumb.itemListElement[2].item, `${ORIGIN}${category.route}`);
    for (const other of site.categories.filter((c) => c !== category)) assert.ok(html.includes(`href="${other.route}"`));
  }
});

test('/sobre/ states independence, sources, team, license and contact', () => {
  const html = read('/sobre/');
  const text = visibleText(html);
  assert.match(html, /<body class="landing-home legal-document">/);
  assert.match(text, /não é afiliado à ANP, à Petrobras, a nenhum governo/);
  assert.match(text, /Equipe abastevo/);
  assert.match(text, /licença de atribuição visível Abastevo/);
  assert.match(text, /Levantamento de Preços de Combustíveis da ANP/);
  assert.match(text, /Nenhum posto, marca ou anunciante paga/);
  assert.ok(html.includes('href="https://github.com/AlexandreZanata/abastevo/issues"'), 'contact via GitHub issues');
  assert.ok(html.includes('href="/politica-editorial/"'));
  const about = nodes(html).find((n) => n['@type'] === 'AboutPage');
  assert.equal(about.url, `${ORIGIN}/sobre/`);
  const team = nodes(html).find((n) => n['@id'] === `${ORIGIN}/sobre/#equipe`);
  assert.equal(team.name, 'Equipe abastevo');
  assert.equal(team.publishingPrinciples, `${ORIGIN}/politica-editorial/`);
});

test('/politica-editorial/ covers sources, dates, corrections, AI review, translations and paid placement', () => {
  const text = visibleText(read('/politica-editorial/'));
  assert.match(text, /Fonte primária primeiro/);
  assert.match(text, /Sem números inventados/);
  assert.match(text, /semana da coleta/);
  assert.match(text, /Não usamos "hoje" para dados semanais/);
  assert.match(text, /Correções/);
  assert.match(text, /Nenhum texto original em português é publicado sem revisão humana/);
  // ADR-027: translations are AI-reviewed, and the policy says so.
  assert.match(text, /feitas e revisadas com inteligência artificial, sem revisão humana prévia/);
  assert.match(text, /vale o texto em português/);
  assert.match(text, /Pagamento nunca compra posição, destaque ou confiança/);
  assert.match(text, /não é afiliado à ANP/);
});

test('E-E-A-T: home Organization links /sobre/ and /politica-editorial/; no personal names', () => {
  const org = nodes(read('/')).find((n) => n['@type'] === 'Organization');
  assert.equal(org.publishingPrinciples, `${ORIGIN}/politica-editorial/`);
  assert.equal(org.department.name, 'Equipe abastevo');
  assert.equal(org.department.url, `${ORIGIN}/sobre/`);
  for (const route of ['/sobre/', '/politica-editorial/', ...mdGuides.map((g) => g.route)]) {
    assert.doesNotMatch(visibleText(read(route)), /Alexandre|Zanata/, `${route} names no person (D-SEO-09)`);
  }
});

test('AI guide has local navigation, reviewed translations and the bounded chat contract', () => {
  const routes = ['/', '/en/', '/es/'];
  for (const [i, route] of ['/ia/', '/en/ai/', '/es/ia/'].entries()) {
    const home = read(routes[i]);
    for (const area of ['topnav', 'site-nav']) {
      const nav = home.match(new RegExp('<nav class="' + area + '"[\\s\\S]*?</nav>'))[0];
      assert.ok(nav.includes('href="' + route + '"'), area + route);
    }
    const html = read(route);
    const main = html.match(/<main[\s\S]*?<\/main>/)[0];
    for (const key of ['prices.read','budget.prepare','anp_weekly_price','prepare_fuel_budget','fuel_budget_status','2026-07-28','OpenAI Agents','Anthropic','Google Gen AI','S256',
      'ChatGPT','Gemini CLI','Claude Code','2025-11-25','/mcp','CSV','ANP','1000']) assert.ok(main.includes(key), route + key);
    // Hosted clients have different setup from their terminal counterparts.
    for (const source of ['developers.openai.com/plugins/build/auth',
      'support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp',
      'support.google.com/gemini/answer/17209137', 'developers.google.com/connected-apps/mcp/oauth',
      'code.claude.com/docs/en/mcp', 'geminicli.com/docs/tools/mcp-server/']) {
      assert.ok(main.includes('href="https://' + source + '"'), route + source);
    }
    for (const phrase of ['Gemini Apps', 'Your own OAuth client', 'Conectar um chat']) {
      assert.ok(main.includes(phrase), route + phrase);
    }
    assert.doesNotMatch(main, /conexões com contas reais ainda não foram verificadas|connections with real accounts have not been verified|conexiones con cuentas reales aún no se han verificado/i);
    // No connection was shown to work outside a test account, so the reader learns that before any step.
    const intro = main.slice(0, main.indexOf('id="ai-guide"'));
    const [status, limits] = [
      ['Em teste', /conexões estão em teste\. Só a consulta de preços da ANP no ChatGPT foi verificada, com uma conta de teste\. Gemini e Claude ainda não estão abertos ao público/],
      ['In testing', /connections are in testing\. Only the ANP price lookup in ChatGPT was verified, with a test account\. Gemini and Claude are not open to the public yet/],
      ['En prueba', /Conexiones en prueba\. Solo se verificó la consulta de precios de la ANP en ChatGPT, con una cuenta de prueba\. Gemini y Claude aún no están abiertos al público/],
    ][i];
    assert.ok(intro.includes(`<span class="ai-status">${status}</span>`), route + status);
    assert.match(intro, limits, route);
    assert.match(main, [/orçamentos pelo ChatGPT ainda não foi verificado/, /budgets through ChatGPT has not been verified yet/, /presupuestos desde ChatGPT aún no se ha verificado/][i], route);
    for (const label of ['Plugins', 'Connect', 'Reconnect', 'Google', 'Gerenciar conta', 'prepare_fleet_budget', 'DIESEL_S10']) {
      assert.ok(main.includes(label), route + label);
    }
    for (const provider of ['chatgpt', 'claude', 'gemini']) {
      const group = main.match(new RegExp(`<details[^>]*id="ai-${provider}"[^>]*>([\\s\\S]*?)</details>`))?.[1];
      assert.ok(group, route + provider);
      const captures = [...group.matchAll(/<img src="(\/assets\/ia\/[a-z]+\/\d+\.[0-9a-f]{8}\.webp)"[^>]*>/g)];
      assert.ok(captures.some(([, file]) => file.startsWith('/assets/ia/' + provider + '/')));
      const sequence = {
        chatgpt: ['chatgpt/01', 'abastevo/01', 'abastevo/02', 'chatgpt/02', 'abastevo/03'],
        gemini: ['gemini/01', 'gemini/03', 'gemini/02'],
        claude: ['claude/02', 'claude/01'],
      };
      assert.deepEqual(captures.map(([, file]) => file.split('.')[0].slice('/assets/ia/'.length)),
        sequence[provider], route + provider);
      const items = [...group.matchAll(/<li>([\s\S]*?)<\/li>/g)].map(m => m[1]);
      if (provider === 'chatgpt') {
        assert.match(items[2], /10/);
        assert.match(items[2], /Autorizar/);
        assert.match(items[2], /Recusar/);
        assert.match(items[3], /Try in chat/);
        assert.match(items[4], /Conexões/);
        assert.match(items[4], /Revogar acesso/);
      } else if (provider === 'gemini') {
        assert.match(items[1], /Configurações avançadas/);
        assert.match(items[2], /OAuth/);
      } else {
        assert.match(items[0], /Plugins/);
        assert.match(items[1], /Add custom connector/);
      }
      for (const [tag, file] of captures) {
        assert.ok(file.startsWith('/assets/ia/' + provider + '/') || file.startsWith('/assets/ia/abastevo/'));
        assert.ok(fs.existsSync(path.join(outDir, file)));
        assert.match(tag, /alt="[^"]+"/);
        assert.match(tag, /width="\d+" height="\d+"/);
        assert.match(tag, /loading="lazy"/);
      }
      assert.equal((group.match(/class="tutorial-overlay"/g) || []).length, captures.length);
    }
    const panel = 'https://www.abastevo.com.br/conectar/';
    const destinations = [...main.matchAll(/href="((?:https?:\/\/(?:[\w-]+\.)*abastevo\.com\.br)?\/(?:conectar|mcp|authorize)(?:[?#/][^"]*)?)"/gi)];
    assert.deepEqual(destinations.map(([, href]) => href), [panel]);
    assert.ok(main.includes(`href="${panel}" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer"`));
    assert.equal(main.match(/type="radio"/g).length, 3);
    assert.doesNotMatch(main, /type="password"|access_token|client_secret|<form/);
    const toc = main.match(/<nav class="ai-index"[\s\S]*?<\/nav>/)[0];
    const anchors = [...toc.matchAll(/href="#([^"]+)"/g)];
    assert.ok(anchors.length >= 5);
    for (const [,id] of anchors) assert.ok(main.includes('id="' + id + '"'));
    assert.equal(site.hreflangMembers(route).length, 3);
    if (i) assert.equal(site.registry.get(route).stale, false);
  }
});

test('AI sample pairs each monthly total with its local calculation and ships only the decorative WebP', () => {
  for (const [route, badge, privacy, decimal] of [
    ['/ia/', 'Dados fictícios', 'Esta simulação não envia dados ao chat.', ','],
    ['/en/ai/', 'Fictional data', 'This simulation sends no data to your chat.', '.'],
    ['/es/ia/', 'Datos ficticios', 'Esta simulación no envía datos al chat.', ','],
  ]) {
    const card = read(route).match(/<figure class="ai-sample">[\s\S]*?<\/figure>/)[0];
    assert.ok(card.includes(badge) && card.includes(privacy), route);
    assert.doesNotMatch(card, /Preço de exemplo|Example price|Precio de ejemplo/);
    assert.equal(card.match(/<output\b/g).length, 1);
    assert.match(card, /<output aria-live="polite"/);
    assert.deepEqual([...card.matchAll(/name="litres" value="(\d+)"( checked)?/g)].map(m => [m[1], !!m[2]]),
      [['40', false], ['80', true], ['120', false]]);
    const pairs = [...card.matchAll(/data-litres="(\d+)">([\s\S]*?)<\/span>/g)];
    assert.deepEqual(pairs.map(([, n, pair]) => [n, visibleText(pair).trim()]),
      [['40', '251.60'], ['80', '503.20'], ['120', '754.80']].map(([n, value]) =>
        [n, `R$ ${value.replace('.', decimal)} ${n} L × R$ 6${decimal}29/L`]), route);
    const pump = card.match(/<img src="(\/assets\/art\/ai-pump-384w\.[0-9a-f]{8}\.webp)" width="384" height="384" alt="" decoding="async"/);
    assert.ok(pump && fs.existsSync(path.join(outDir, pump[1])), route);
    assert.ok(!fs.existsSync(path.join(outDir, 'assets/art/ai-pump.png')));
  }
});

test('the chat notice carries the day of its last change in every policy locale', () => {
  for (const [route, day] of [['/privacidade/', '1 de janeiro de 2027'], ['/en/privacy/', 'January 1, 2027'], ['/es/privacidad/', '1 de enero de 2027']]) {
    const notice = read(route).match(/<aside id="conexao-chat"[\s\S]*?<\/aside>/)[0];
    assert.ok(notice.includes(`<p class="article-meta">${day} · `), route);
  }
});
