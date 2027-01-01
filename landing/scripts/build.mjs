import { addRegions } from './content/market-region.mjs';
import { addProAssets, renderMarketPro } from './content/market-pro.mjs';
import fs from 'node:fs';
import qrcode from 'qrcode-generator';
import { writeSocialImages } from './social-images.mjs';
import path from 'node:path';
import crypto from 'node:crypto';
import zlib from 'node:zlib';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { validateAssetLinks } from './assetlinks.mjs';
import { readIndexNowKey } from './indexnow.mjs';
import { escapeHtml } from './content/markdown.mjs';
import { htmlTitle, loadSite, renderSitemap, renderLlmsLinks, renderGuidesFeed } from './content/site.mjs';
import {
  renderGuide,
  renderGuidesHub,
  renderCategory,
  renderToolsHub,
  renderTool,
  renderPage,
  renderTutorial,
  renderHomeMain,
  formatDateLong,
  t,
  renderLocaleHome,
  markCurrent,
  renderLocalizedHeader,
  renderLocalizedFooter,
  renderHeaderLanguagePicker,
} from './content/layouts.mjs';
import { renderPortugueseHub } from './content/tutorials.mjs';
import { copyChatCaptures } from './content/ai-guide.mjs';
import { renderPortugueseLesson } from './content/reader.mjs';
import { searchIndexes, tollsCsv } from './content/road-data.mjs';
import { OPEN_DATA_DIR } from './content/road-routes.mjs';
import { renderMarket, vehicleIcons } from './content/market.mjs';
import { openDataLicense, renderRoad } from './content/roads.mjs';
import { renderAppHighlights } from './app-highlights.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const DEFAULT_ROOT = path.resolve(__dirname, '..');

export function computeHash(content) {
  return crypto.createHash('sha256').update(content).digest('hex').slice(0, 8);
}

// SEO-21: every indexable page declares the rich preview directive; gated
// pages keep their own noindex.
export const ROBOTS_INDEXABLE = 'index,follow,max-image-preview:large,max-snippet:-1';
const ROBOTS_META_RE = /<meta\s+name="robots"\s+content="[^"]*"\s*\/?>/;

export function validateOrigin(origin) {
  if (!origin || typeof origin !== 'string') {
    throw new Error('Public origin is required and must be a string');
  }
  let url;
  try {
    url = new URL(origin);
  } catch (err) {
    throw new Error(`Invalid public origin URL: ${origin}`);
  }
  if (url.protocol !== 'https:') {
    throw new Error(`Insecure public origin: ${origin} (must use https:)`);
  }
  if (url.pathname !== '/' && url.pathname !== '') {
    throw new Error(`Public origin must not have path segments: ${origin}`);
  }
  if (url.search || url.hash) {
    throw new Error(`Public origin must not have query or hash: ${origin}`);
  }
  // Remove any trailing slash for consistent substitution
  return origin.replace(/\/$/, '');
}

export function validateStoreState(storeState, storeUrl) {
  if (storeState !== 'prelaunch' && storeState !== 'published') {
    throw new Error(`Invalid storeState: must be 'prelaunch' or 'published', got '${storeState}'`);
  }
  if (storeState === 'published') {
    if (!storeUrl || typeof storeUrl !== 'string') {
      throw new Error('storeUrl is required when storeState is "published"');
    }
    const storeRegex = /^https:\/\/play\.google\.com\/store\/apps\/details\?id=com\.abastevo(&[a-zA-Z0-9_=-]+)*$/;
    if (!storeRegex.test(storeUrl)) {
      throw new Error(`Invalid store URL for published state: expected verified Google Play URL with package com.abastevo, got '${storeUrl}'`);
    }
  }
}

// Only coarse, fixed campaign names go to Play. Never include the current
// route, a user's city, a search term or values from a calculator.
function playUrl(storeUrl, campaign) {
  const link = new URL(storeUrl);
  link.searchParams.set('referrer', `utm_source=abastevo_site&utm_medium=web&utm_campaign=${campaign}`);
  return link.href;
}

/** The tutorial hub offers the app under its subject list, not in a box. */
function renderHubPlayLink(locale, storeUrl) {
  return `<a href="${escapeHtml(playUrl(storeUrl, 'tutorial'))}" class="hub-play" target="_blank" rel="noopener" referrerpolicy="no-referrer"><svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="7" y="3" width="10" height="18" rx="2"/><path d="M11 18h2"/></svg><span>${escapeHtml(t(locale, 'appInvite.hubLink'))}</span><svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M7 17 17 7M9 7h8v8"/></svg></a>`;
}

const playIcon = `<svg aria-hidden="true" viewBox="0 0 24 24" width="24" height="24">
  <path fill="#4285f4" d="M2 1.1Q1 1.6 1 3v18q0 1.4 1 1.9L13 12Z"/>
  <path fill="#34a853" d="M2 1.1Q3 .6 4 1.2L17.1 8.6 12.6 13Z"/>
  <path fill="#ea4335" d="M2 22.9Q3 23.4 4 22.8L17.1 15.4 12.6 11Z"/>
  <path fill="#fbbc04" d="M12 12 16.3 8.1 22 11.1Q23.6 12 22 12.9L16.3 15.9Z"/>
</svg>`;
const externalArrow = `<svg aria-hidden="true" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M6 18 18 6M7 6h11v11"/></svg>`;

function renderPlayButton(locale, storeUrl, campaign) {
  if (campaign === 'home_hero') {
    return `<a href="${escapeHtml(playUrl(storeUrl, campaign))}" class="store-btn store-pill" target="_blank" rel="noopener" referrerpolicy="no-referrer">${playIcon}<span class="store-btn-text"><strong>${escapeHtml(t(locale, 'home.app.play.publishedTitle'))}</strong><small>${escapeHtml(t(locale, 'home.app.play.publishedDetail'))}</small></span></a>`;
  }
  if (campaign === 'home_app') {
    return `<a href="${escapeHtml(playUrl(storeUrl, campaign))}" class="store-btn store-pill" target="_blank" rel="noopener" referrerpolicy="no-referrer">${playIcon}<strong>${escapeHtml(t(locale, 'home.app.play.download'))}</strong>${externalArrow}</a>`;
  }
  throw new Error(`Unknown home store campaign: ${campaign}`);
}

// The optional connector has its own operating notice. Keep the versioned
// article identical to the policy the apps display and ask people to accept.
function addChatNotice(html, locale) {
  const end = '</article>';
  if (!html.includes(end)) throw new Error('Missing privacy policy article');
  const label = key => escapeHtml(t(locale, 'chatPrivacy.' + key));
  const date = escapeHtml(formatDateLong('2027-01-01', locale));
  const paragraphs = ['choice', 'prices', 'budget', 'access', 'revoke']
    .map(key => `        <p>${label(key)}</p>`).join('\n');
  return html.replace(end, () => `${end}
      <aside id="conexao-chat" class="legal-article policy-summary" aria-labelledby="conexao-chat-titulo">
        <h2 id="conexao-chat-titulo">${label('title')}</h2>
        <p class="article-meta">${date} · ${escapeHtml(t(locale, 'ai.disclosure'))}</p>
${paragraphs}
      </aside>`);
}

// Product information accompanies the signed policy and terms without
// changing the text or the version accepted in the apps.
function addMarketNotice(html, locale, privacy) {
  if (!html.includes('</article>')) throw new Error('Missing legal article');
  const section = privacy ? 'marketPrivacy' : 'marketPlan';
  const label = key => escapeHtml(t(locale, section + '.' + key));
  return html.replace('</article>', () => `</article>
      <aside id="mercado-pro" class="legal-article policy-summary" aria-labelledby="mercado-pro-title">
        <h2 id="mercado-pro-title">${label('title')}</h2>
        <p class="article-meta">${escapeHtml(formatDateLong('2026-12-30', locale))} · ${escapeHtml(t(locale, 'ai.disclosure'))}</p>
        <p>${label('free')}</p>
        <p>${label('paid')}</p>
        <p>${label('manage')} <a href="/mercado/pro/#conta" hreflang="pt-BR">${label('account')}</a></p>
      </aside>`);
}

function renderShareActions(entry, locale, origin) {
  const url = origin + entry.route;
  const label = (key) => escapeHtml(t(locale, `share.${key}`));
  const tool = entry.kind === 'tool';
  const title = label(tool ? 'tool' : 'guide');
  return `<div class="page-share" role="group" aria-label="${title}" data-page-share
          data-copied="${label('copied')}" data-manual="${label('manual')}" data-unavailable="${label('unavailable')}">
          <button type="button" data-share-native hidden>${title}</button>
          <a data-share-fallback href="https://wa.me/?text=${encodeURIComponent(url)}" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">${label('whatsapp')}</a>
          <button type="button" data-share-copy hidden>${label('copy')}</button>
          ${tool ? `<small>${label('privacy')}</small>` : ''}
          <span data-share-status role="status"></span>
          <input type="text" data-share-url aria-label="${label('copy')}" value="${escapeHtml(url)}" readonly hidden>
        </div>`;
}

// The SVG and the button use the very same unescaped URL. Nothing is encoded in the browser.
function writeCalculatorPlay(storeUrl, outDir) {
  const url = playUrl(storeUrl, 'calculator');
  const code = qrcode(0, 'M');
  code.addData(url);
  code.make();
  const svg = code.createSvgTag(2);
  const file = `play-calculator.${computeHash(svg)}.svg`;
  fs.writeFileSync(path.join(outDir, 'assets', file), svg);
  return { url, qr: `/assets/${file}` };
}

// portalgen embeds these same two sources. Keep substitutions text-only, with
// one local, fixed QR fragment in calculator results.
const sharedAssets = path.resolve(DEFAULT_ROOT, '../backend/internal/modules/enterpriseexport/portalgen/assets');
const inviteTemplate = fs.readFileSync(path.join(sharedAssets, 'app-invite.html'), 'utf8')
  .match(/<aside\b[\s\S]*?<\/aside>/)[0];
function renderAppInvite(locale, family, storeUrl, calculatorPlay) {
  const label = key => t(locale, `appInvite.${family}.${key}`);
  const calculator = family === 'calculator';
  const fields = {
    Title: label('title'), ShortTitle: label('shortTitle'),
    Body: label('body'), ShortBody: label('shortBody'),
    Href: calculator ? calculatorPlay.url : playUrl(storeUrl, family),
    Action: calculator ? label('download') : t(locale, 'home.app.play.publishedTitle'),
    Detail: t(locale, 'home.app.play.publishedDetail'),
    Benefit: t(locale, 'appInvite.benefit'),
  };
  const qr = calculator ? `<div class="invite-qr"><span>${escapeHtml(label('scan'))}<span class="qr-direction"> →</span></span>
    <img src="${calculatorPlay.qr}" width="114" height="114" loading="lazy" alt=""></div>` : '';
  return inviteTemplate.replace('<!-- CALCULATOR_QR -->', () => qr)
    .replaceAll(/\{\{\.(\w+)\}\}/g, (_, key) => {
      if (!Object.hasOwn(fields, key)) throw new Error('Unknown app invite field ' + key);
      return escapeHtml(fields[key]);
    });
}

function addPageActions(html, entry, locale, storeUrl, shareOrigin, calculatorPlay) {
  if (!entry.indexable || entry.stale) return html;
  if (entry.kind === 'tutorial-hub' || entry.route === '/como-usar/') {
    if (storeUrl && !html.includes('<!-- HUB_PLAY -->')) throw new Error(`Missing action placement for ${entry.route}`);
    return html.replace('<!-- HUB_PLAY -->', () => (storeUrl ? renderHubPlayLink(locale, storeUrl) : ''));
  }
  let family;
  let before = '</article>';
  if (['guide', 'article', 'html-guide', 'guides-hub', 'category'].includes(entry.kind)) {
    family = 'guide';
    if (entry.kind === 'guide' || entry.kind === 'article') before = '<section class="article-section" aria-labelledby="continue-explorando">';
  } else if (['tool', 'tools-hub'].includes(entry.kind)) {
    family = 'calculator';
    // The hub holds a calculator too; keep the actions next to its result.
    if (entry.kind === 'tool' || html.includes('<!-- AFTER_CALCULATOR -->')) before = '<!-- AFTER_CALCULATOR -->';
  } else if (['tutorial', 'tutorial-hub'].includes(entry.kind) || entry.route.startsWith('/como-usar/')) {
    family = 'tutorial';
    if (html.includes('<nav class="lesson-nav"')) before = '<nav class="lesson-nav"';
  } else {
    return html;
  }
  const share = shareOrigin && ['guide', 'article', 'html-guide', 'tool'].includes(entry.kind)
    ? renderShareActions(entry, locale, shareOrigin) : '';
  if (!storeUrl && !share) return html;
  if (!html.includes(before)) throw new Error(`Missing action placement for ${entry.route}`);
  const invite = storeUrl ? renderAppInvite(locale, family, storeUrl, calculatorPlay) : '';
  return html.replace(before, () => [share, invite, before].filter(Boolean).join('\n        '));
}

// The edge caches images for a year, so a retaken capture needs a new URL while
// its file name keeps the capture stem.
function versionAppImages(html, staticAppDir) {
  const { outputs } = JSON.parse(fs.readFileSync(path.join(staticAppDir, 'provenance.json'), 'utf8'));
  const versions = new Map(outputs.map((output) => [output.file, output.sha256.slice(0, 8)]));
  return html.replaceAll(/\/assets\/app\/([a-z0-9-]+\.webp)/g,
    (url, file) => (versions.has(file) ? `${url}?v=${versions.get(file)}` : url));
}

export function copyAppAssets(staticAppDir, outAppDir) {
  const provenancePath = path.join(staticAppDir, 'provenance.json');
  if (!fs.existsSync(provenancePath)) {
    throw new Error(`App asset provenance missing: ${provenancePath}`);
  }
  const provenance = JSON.parse(fs.readFileSync(provenancePath, 'utf8'));
  // Masters (lossless PNG) must never ship: only derived WebP + provenance land in dist.
  for (const item of fs.readdirSync(staticAppDir)) {
    if (item.endsWith('.png')) {
      throw new Error(`App master must not ship in web assets: ${item}`);
    }
  }
  if (!Array.isArray(provenance.outputs) || provenance.outputs.length === 0) {
    throw new Error('App asset provenance declares no outputs');
  }
  fs.mkdirSync(outAppDir, { recursive: true });
  let copied = 0;
  for (const output of provenance.outputs) {
    if (!/^[a-z0-9-]+\.webp$/.test(output.file)) {
      throw new Error(`Invalid app derivative filename (possible traversal): ${output.file}`);
    }
    const src = path.join(staticAppDir, output.file);
    if (!fs.existsSync(src)) {
      throw new Error(`App derivative missing: ${output.file}`);
    }
    const content = fs.readFileSync(src);
    const sha256 = crypto.createHash('sha256').update(content).digest('hex');
    if (sha256 !== output.sha256) {
      throw new Error(`App derivative hash mismatch: ${output.file}`);
    }
    fs.writeFileSync(path.join(outAppDir, output.file), content);
    copied += 1;
  }
  fs.copyFileSync(provenancePath, path.join(outAppDir, 'provenance.json'));
  return copied;
}

export function validateApiOrigin(raw) {
  const origin = (raw || '').trim();
  if (origin === '') {
    return '';
  }
  return validateOrigin(origin);
}

export function build(options = {}) {
  const root = options.projectRoot || DEFAULT_ROOT;
  const origin = validateOrigin(options.origin || options.canonicalOrigin || 'https://abastevo.com.br');
  const apiOrigin = validateApiOrigin(
    options.apiOrigin || process.env.ABASTEVO_API_ORIGIN || '',
  );
  const apiConnectExtra = apiOrigin === '' ? '' : ` ${apiOrigin}`;
  const storeState = options.storeState || 'prelaunch';
  const storeUrl = options.storeUrl || null;
  validateStoreState(storeState, storeUrl);
  const appSchema = storeState === 'published' ? {
    '@type': 'MobileApplication',
    '@id': `${origin}/#mobileapp`,
    name: 'abastevo',
    operatingSystem: 'Android',
    applicationCategory: 'UtilitiesApplication',
    installUrl: storeUrl,
    offers: { '@type': 'Offer', price: '0', priceCurrency: 'BRL' },
  } : null;

  const outDir = options.outDir || path.join(root, 'dist');
  const staticDir = path.join(root, 'static');
  const indexNowKey = readIndexNowKey(staticDir);

  // Validate the content manifest and Markdown sources before touching outDir.
  const fiscal = options.fiscal ?? process.env.ABASTEVO_FISCAL === '1';
  const site = loadSite(root, {
    fiscal,
    enableLocales: options.enableLocales,
    readingsDir: options.readingsDir,
    today: options.today,
    translationsDir: options.translationsDir,
    messagesDir: options.messagesDir,
    enforceReviewGates: options.enforceReviewGates,
    roadsDir: options.roadsDir,
    marketDir: options.marketDir,
    pricesFile: options.pricesFile,
  });
  const defaultLocale = site.defaultLocale;

  // 1. Compile TypeScript to temp directory
  const tmpDir = path.join(root, '.build-tmp-' + crypto.randomBytes(4).toString('hex'));
  fs.mkdirSync(tmpDir, { recursive: true });

  try {
    const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
    const tscBin = fs.existsSync(localTsc) ? localTsc : 'tsc';
    execFileSync(tscBin, ['--project', path.join(root, 'tsconfig.json'), '--outDir', tmpDir], {
      cwd: root,
      stdio: 'pipe',
    });

    const compiledJsPath = path.join(tmpDir, 'main.js');
    if (!fs.existsSync(compiledJsPath)) {
      throw new Error('TypeScript compilation failed: compiled main.js not found');
    }
    const pickerScript = fs.readFileSync(path.join(staticDir, 'assets', 'language-picker.js'));
    const navigationScript = fs.readFileSync(path.join(staticDir, 'assets', 'navigation.js'));
    const jsContent = Buffer.concat([fs.readFileSync(compiledJsPath), Buffer.from('\n{\n'), pickerScript, Buffer.from('\n}\n'), navigationScript]);
    const jsHash = computeHash(jsContent);
    const fingerprintedJsName = `main.${jsHash}.js`;

    const contributorsSourcePath = path.join(tmpDir, 'contributors.js');
    let contributorsContent = null;
    let fingerprintedContributorsName = null;
    if (fs.existsSync(contributorsSourcePath)) {
      contributorsContent = fs.readFileSync(contributorsSourcePath);
      fingerprintedContributorsName = `contributors.${computeHash(contributorsContent)}.js`;
    }

    // Calculators (SEO-10): a separate module loaded only by tool pages.
    const toolsSourcePath = path.join(tmpDir, 'tools.js');
    if (!fs.existsSync(toolsSourcePath)) {
      throw new Error('TypeScript compilation failed: compiled tools.js not found');
    }
    const toolsContent = fs.readFileSync(toolsSourcePath);
    const fingerprintedToolsName = `tools.${computeHash(toolsContent)}.js`;

    // The Fiscal simulator runs locally on /fiscal/ only.
    const fiscalAssets = ['fiscal.js', 'fiscal.css'].map(source => {
      const dir = source.endsWith('.js') ? tmpDir : path.join(staticDir, 'assets');
      const content = fs.readFileSync(path.join(dir, source), 'utf8');
      return { source, name: source.replace('.', '.' + computeHash(content) + '.'), content };
    });

    // Revendas is loaded only by its own page. Hash dependencies first.
    const storeAssets = new Map();
    for (const name of ['account-forms.js', 'revendas-model.js', 'revendas-file.js', 'revendas.js', 'revendas.css']) {
      const dir = name.endsWith('.js') ? tmpDir : path.join(staticDir, 'assets');
      let content = fs.readFileSync(path.join(dir, name), 'utf8');
      for (const [dep, asset] of storeAssets) content = content.replaceAll('./' + dep, './' + asset.name);
      storeAssets.set(name, { name: name.replace('.', '.' + computeHash(content) + '.'), content });
    }

    // Road-cost pages and calculators: the lists they load on demand, then
    // the modules in dependency order (road-tools also imports tools.js).
    const roadAssets = new Map();
    const addRoadAsset = (name, source) => {
      let content = source;
      for (const [dep, asset] of roadAssets) content = content.replaceAll('./' + dep, './' + asset.name);
      content = content.replaceAll('./tools.js', './' + fingerprintedToolsName);
      roadAssets.set(name, { name: name.replace('.', '.' + computeHash(content) + '.'), content });
    };
    for (const [name, list] of Object.entries(searchIndexes(site.roads))) addRoadAsset(name, JSON.stringify(list));
    for (const name of ['road-lib.js', 'road-pages.js', 'road-tools.js']) addRoadAsset(name, fs.readFileSync(path.join(tmpDir, name), 'utf8'));
    addRoadAsset('national-pump.js', fs.readFileSync(path.join(tmpDir, 'national-pump.js'), 'utf8'));
    addRoadAsset('home-pair.css', fs.readFileSync(path.join(staticDir, 'assets', 'home-pair.css'), 'utf8'));
    addRoadAsset('national-pump.css', fs.readFileSync(path.join(staticDir, 'assets', 'national-pump.css'), 'utf8'));
    addRoadAsset('workshop.js', fs.readFileSync(path.join(tmpDir, 'workshop.js'), 'utf8'));
    addRoadAsset('workshop.css', fs.readFileSync(path.join(staticDir, 'assets', 'workshop.css'), 'utf8'));
    for (const fuel of ['ethanol', 'gasoline_regular', 'diesel_s10']) {
      const name = 'ic_fuel_' + fuel + '.svg';
      addRoadAsset(name, fs.readFileSync(path.join(DEFAULT_ROOT, '..', 'docs/assets/fuel-icons', name), 'utf8'));
    }
    addRoadAsset('roads.css', fs.readFileSync(path.join(staticDir, 'assets', 'roads.css'), 'utf8'));

    if (site.market) {
      addProAssets(site.market, uf => fs.readFileSync(path.join(root, 'content/market-geometry', uf + '.json'), 'utf8'), (name, content) => {
        addRoadAsset(name, content);
        return './' + roadAssets.get(name).name;
      });
      for (const file of ['market-mt.svg', 'market-arrow.svg', 'market-explorer.css']) {
        addRoadAsset(file, fs.readFileSync(path.join(staticDir, 'assets', file), 'utf8'));
      }
      for (const name of ['market-account.js', 'market-pro.js', 'market-pro.css', 'market-account.css', 'market-feature.css', 'market-feature.js']) {
        const dir = name.endsWith('.js') ? tmpDir : name === 'market-feature.css' ? sharedAssets : path.join(staticDir, 'assets');
        const content = fs.readFileSync(path.join(dir, name), 'utf8').replaceAll('./account-forms.js', './' + storeAssets.get('account-forms.js').name);
        addRoadAsset(name, content);
      }
      addRegions(site.market, file => fs.readFileSync(path.join(root, 'content/market-locators', file), 'utf8'), addRoadAsset);
      for (const sheet of ['market-country', 'market-models', 'market-region']) {
        addRoadAsset(sheet + '.css', fs.readFileSync(path.join(staticDir, 'assets', sheet + '.css'), 'utf8'));
        addRoadAsset(sheet + '.js', fs.readFileSync(path.join(tmpDir, sheet + '.js'), 'utf8'));
      }
      for (const name of ['market-country', ...Array.from(vehicleIcons.values(), key => 'fleet-' + key)]) {
        addRoadAsset(name + '.svg', fs.readFileSync(path.join(staticDir, 'assets', name + '.svg'), 'utf8'));
      }
      addRoadAsset('market-places.json', JSON.stringify(site.market.search));
      addRoadAsset('market-chart.js', fs.readFileSync(path.join(tmpDir, 'market-chart.js'), 'utf8'));
      addRoadAsset('market-tables.css', fs.readFileSync(path.join(staticDir, 'assets', 'market-tables.css'), 'utf8'));
      addRoadAsset('market.js', fs.readFileSync(path.join(tmpDir, 'market.js'), 'utf8'));
      addRoadAsset('market.css', fs.readFileSync(path.join(staticDir, 'assets', 'market.css'), 'utf8'));
    }

    // The editor is loaded only on /pauta/. Fingerprint dependencies
    // before their importers so even a QR-only change invalidates the entry.
    const editorAssets = new Map();
    for (const name of ['account-forms.js', 'pauta-model.js', 'pauta-card.js', 'pauta.js', 'pauta.css']) {
      const dir = name.endsWith('.css') ? path.join(staticDir, 'assets') : tmpDir;
      let content = fs.readFileSync(path.join(dir, name), 'utf8');
      for (const [dep, asset] of editorAssets) content = content.replaceAll('./' + dep, './' + asset.name);
      editorAssets.set(name, { name: name.replace('.', '.' + computeHash(content) + '.'), content });
    }

    // The problem reports page, /chamados/, in dependency order.
    const helpAssets = new Map();
    for (const name of ['account-forms.js', 'chamados-model.js', 'chamados-files.js', 'chamados-thumbs.js', 'chamados.js', 'chamados.css']) {
      const dir = name.endsWith('.css') ? path.join(staticDir, 'assets') : tmpDir;
      let content = fs.readFileSync(path.join(dir, name), 'utf8');
      for (const [dep, asset] of helpAssets) content = content.replaceAll('./' + dep, './' + asset.name);
      helpAssets.set(name, { name: name.replace('.', '.' + computeHash(content) + '.'), content });
    }

    // 2. Read and fingerprint CSS
    const cssPath = path.join(staticDir, 'assets', 'styles.css');
    if (!fs.existsSync(cssPath)) {
      throw new Error('static/assets/styles.css not found');
    }
    const searchSourcePath = path.join(tmpDir, 'search.js');
    let searchContent = null;
    let searchHash = null;
    let fingerprintedSearchName = null;
    if (fs.existsSync(searchSourcePath)) {
      searchContent = fs.readFileSync(searchSourcePath);
      // The portal consumes a single fingerprinted ES module. Use the
      // same compiled interaction and mesh as this specific home release.
      const overview = fs.readFileSync(path.join(staticDir, 'assets', 'price-overview.js'), 'utf8');
      const feature = roadAssets.get('market-feature.js')?.content.replace(/export\s*\{\s*\};?\s*$/, '') || '';
      const mesh = roadAssets.get('market-geo-BR.json')?.name;
      const init = mesh ? `if (document.querySelector('.prices-market')) {
        document.querySelector('.prices-market .market-feature').dataset.mesh = '/assets/${mesh}';
        ${feature}
      }` : '';
      searchContent = Buffer.concat([searchContent, Buffer.from('\n' + overview + '\n' + init)]);
      searchHash = computeHash(searchContent);
      fingerprintedSearchName = `search.${searchHash}.js`;
    }

    const pickerStyles = fs.readFileSync(path.join(staticDir, 'assets', 'language-picker.css'));
    const navigationStyles = fs.readFileSync(path.join(staticDir, 'assets', 'navigation.css'));
    const cssContent = Buffer.concat([fs.readFileSync(cssPath), fs.readFileSync(path.join(sharedAssets, 'app-invite.css')),
      fs.readFileSync(path.join(sharedAssets, 'site-footer.css')), Buffer.from('\n'), pickerStyles, Buffer.from('\n'), navigationStyles]);
    const cssHash = computeHash(cssContent);
    const fingerprintedCssName = `styles.${cssHash}.css`;

    // 3. Clean and prepare outDir
    if (fs.existsSync(outDir)) {
      fs.rmSync(outDir, { recursive: true, force: true });
    }
    fs.mkdirSync(path.join(outDir, 'assets', 'brand'), { recursive: true });

    const calculatorPlay = storeState === 'published' ? writeCalculatorPlay(storeUrl, outDir) : null;

    // 4. Write fingerprinted JS and CSS
    if (fiscal) for (const asset of fiscalAssets) fs.writeFileSync(path.join(outDir, 'assets', asset.name), asset.content);
    for (const asset of editorAssets.values()) fs.writeFileSync(path.join(outDir, 'assets', asset.name), asset.content);
    fs.writeFileSync(path.join(outDir, 'assets', fingerprintedJsName), jsContent);
    if (searchContent && fingerprintedSearchName) {
      fs.writeFileSync(path.join(outDir, 'assets', fingerprintedSearchName), searchContent);
      // Stable filesystem input for the portal worker. Its generated browser
      // asset is fingerprinted independently; both follow the signed release.
      fs.writeFileSync(path.join(outDir, 'portal-search.js'), searchContent);
    }
    if (contributorsContent && fingerprintedContributorsName) {
      fs.writeFileSync(path.join(outDir, 'assets', fingerprintedContributorsName), contributorsContent);
    }
    fs.writeFileSync(path.join(outDir, 'assets', fingerprintedToolsName), toolsContent);
    fs.writeFileSync(path.join(outDir, 'assets', fingerprintedCssName), cssContent);
    if (site.market) {
      const marks = path.join(staticDir, 'assets', 'market-brands');
      for (const file of fs.readdirSync(marks)) {
        if (!/^[A-Za-z]+\.(svg|png)$/.test(file)) throw new Error('Invalid market mark filename');
        const content = fs.readFileSync(path.join(marks, file));
        if (content.length > 32 * 1024 || (file.endsWith('.svg') &&
          /<(?:script|image|foreignObject)\b|\bon\w+\s*=|\bhref\s*=/i.test(content.toString()))) throw new Error('Invalid market mark');
        const key = 'market-brand-' + file.toLowerCase();
        roadAssets.set(key, { name: key.replace('.', '.' + computeHash(content) + '.'), content });
      }
      // Use only the exact public model directory and already validated site assets.
      const icons = Object.fromEntries([...vehicleIcons].map(([type,key]) =>
        [type, '/assets/' + roadAssets.get('fleet-' + key + '.svg').name]));
      const brands = Object.fromEntries([...roadAssets].filter(([key]) => key.startsWith('market-brand-'))
        .map(([key,file]) => [key.slice('market-brand-'.length).split('.')[0], '/assets/' + file.name]));
      const models = Object.fromEntries([...(site.market.models || [])].map(([name,p]) =>
        [name, { route:p.route, title:p.full, image:p.art?.[320] }]));
      addRoadAsset('market-visuals.json', JSON.stringify({month:site.market.meta.month,icons,brands,models}));
    }

    for (const [name, bytes] of site.market?.images || []) fs.writeFileSync(path.join(outDir, 'assets', name), bytes);
    for (const asset of [...storeAssets.values(), ...helpAssets.values(), ...roadAssets.values()]) fs.writeFileSync(path.join(outDir, 'assets', asset.name), asset.content);

    // The toll base is open data (ODbL): the reviewed file as it is, the same
    // rows as a table, and the licence with the attribution to keep.
    const openDataOut = path.join(outDir, OPEN_DATA_DIR);
    fs.mkdirSync(openDataOut, { recursive: true });
    fs.writeFileSync(path.join(openDataOut, 'abastevo-pedagios.json'), site.roads.raw.tolls);
    fs.writeFileSync(path.join(openDataOut, 'abastevo-pedagios.csv'), tollsCsv(site.roads));
    fs.writeFileSync(path.join(openDataOut, 'LICENCA.txt'), openDataLicense(site.roads, origin));

    // Stable shared header assets are also used by the separately built portal.
    fs.writeFileSync(path.join(outDir, 'assets', `language-picker.${computeHash(pickerStyles)}.css`), pickerStyles);
    fs.writeFileSync(path.join(outDir, 'assets', `language-picker.${computeHash(pickerScript)}.js`), pickerScript);
    fs.writeFileSync(path.join(outDir, 'assets', `navigation.${computeHash(navigationStyles)}.css`), navigationStyles);
    fs.writeFileSync(path.join(outDir, 'assets', `navigation.${computeHash(navigationScript)}.js`), navigationScript);

    // 5. Copy brand assets
    const brandStaticDir = path.join(staticDir, 'assets', 'brand');
    if (fs.existsSync(brandStaticDir)) {
      for (const item of fs.readdirSync(brandStaticDir)) {
        const src = path.join(brandStaticDir, item);
        const dest = path.join(outDir, 'assets', 'brand', item);
        fs.copyFileSync(src, dest);
      }
    }

    // Self-hosted fonts use versioned content-hash names for immutable caching.
    // Copy only declared public font assets and their required license notices.
    const fontsStaticDir = path.join(staticDir, 'assets', 'fonts');
    const fontsOutDir = path.join(outDir, 'assets', 'fonts');
    const fontManifest = JSON.parse(fs.readFileSync(path.join(fontsStaticDir, 'provenance.json'), 'utf8'));
    fs.mkdirSync(fontsOutDir, { recursive: true });
    for (const font of fontManifest.fonts) {
      if (!/^[a-z0-9-]+\.[a-f0-9]{8}\.woff2$/.test(font.file)) {
        throw new Error(`Invalid public font filename: ${font.file}`);
      }
      const content = fs.readFileSync(path.join(fontsStaticDir, font.file));
      const sha256 = crypto.createHash('sha256').update(content).digest('hex');
      if (sha256 !== font.sha256 || !font.file.includes(`.${sha256.slice(0, 8)}.`)) {
        throw new Error(`Font provenance/hash mismatch: ${font.file}`);
      }
      fs.writeFileSync(path.join(fontsOutDir, font.file), content);
    }
    for (const license of ['OFL-Manrope.txt', 'OFL-Source-Sans-3.txt']) {
      fs.copyFileSync(path.join(fontsStaticDir, license), path.join(fontsOutDir, license));
    }

    // Public app derivatives (LR08) gated by their provenance manifest (LR09):
    // hash-verified WebP only; masters and undeclared files never ship.
    const appAssetsCopied = copyAppAssets(
      path.join(staticDir, 'assets', 'app'),
      path.join(outDir, 'assets', 'app'),
    );
    const chatGuides = copyChatCaptures(root, outDir);

    // LH01 generated decoration: declared, immutable WebP and traced SVG derivatives only.
    const artDir = path.join(staticDir, 'assets', 'art');
    const artManifest = JSON.parse(fs.readFileSync(path.join(artDir, 'provenance.json'), 'utf8'));
    const artOut = path.join(outDir, 'assets', 'art');
    fs.mkdirSync(artOut, { recursive: true });
    for (const output of artManifest.outputs) {
      if (!/^[a-z0-9-]+\.[a-f0-9]{8}\.(webp|svg)$/.test(output.file)) throw new Error('Invalid decorative art filename');
      const bytes = fs.readFileSync(path.join(artDir, output.file));
      const digest = crypto.createHash('sha256').update(bytes).digest('hex');
      if (digest !== output.sha256 || !output.file.includes(`.${digest.slice(0, 8)}.`)) throw new Error('Decorative art hash mismatch');
      const limit = output.file.endsWith('.svg') ? 1024 * 1024 : 120 * 1024;
      if (bytes.length > limit) throw new Error('Decorative art exceeds its transfer budget');
      if (output.file.endsWith('.svg') && zlib.gzipSync(bytes).length > 80 * 1024) throw new Error('Decorative SVG exceeds 80 KiB gzip budget');
      if (output.file.endsWith('.svg') && /<(?:script|image|foreignObject)\b|\bon\w+\s*=|\bhref\s*=/i.test(bytes.toString('utf8'))) throw new Error('Decorative SVG must contain only local vector geometry');
      fs.writeFileSync(path.join(artOut, output.file), bytes);
    }
    fs.copyFileSync(path.join(artDir, 'provenance.json'), path.join(artOut, 'provenance.json'));

    // 6. Copy and substitute static configuration files
    const configFiles = ['robots.txt', 'site.webmanifest', '_headers', '_redirects', 'llms.txt'];
    for (const file of configFiles) {
      const src = path.join(staticDir, file);
      if (fs.existsSync(src)) {
        let text = fs.readFileSync(src, 'utf8');
        if (file === 'llms.txt') {
          if (!text.includes('{{LLMS_CONTENT_LINKS}}')) throw new Error('llms.txt: missing {{LLMS_CONTENT_LINKS}} marker');
          text = text.replace('{{LLMS_CONTENT_LINKS}}', renderLlmsLinks(site, origin));
        }
        text = text.replaceAll('{{CANONICAL_ORIGIN}}', origin);
        text = text.replaceAll('{{API_CONNECT_EXTRA}}', apiConnectExtra);
        fs.writeFileSync(path.join(outDir, file), text, 'utf8');
      }
    }
    fs.writeFileSync(path.join(outDir, indexNowKey.name), indexNowKey.content);
    // What the Android update notice announces (B-BR-UPDATE-01).
    fs.writeFileSync(path.join(outDir, 'app-novidades.json'),
      renderAppHighlights(fs.readFileSync(path.join(root, 'content', 'app-highlights.json'), 'utf8')), 'utf8');

    // The sitemap is generated from the content manifest: indexable pages only,
    // each with the date its content last changed (never the build time).
    fs.writeFileSync(path.join(outDir, 'sitemap.xml'), renderSitemap(site, origin), 'utf8');
    // SEO-22: guide feed, dated from content so it is reproducible.
    fs.mkdirSync(path.join(outDir, 'guias'), { recursive: true });
    fs.writeFileSync(path.join(outDir, 'guias', 'feed.xml'), renderGuidesFeed(site, origin), 'utf8');

    // Copy root favicon.ico if present
    const rootFavicon = path.join(staticDir, 'favicon.ico');
    if (fs.existsSync(rootFavicon)) {
      fs.copyFileSync(rootFavicon, path.join(outDir, 'favicon.ico'));
    }

    // Process .well-known directory
    const wellKnownStatic = path.join(staticDir, '.well-known');
    if (fs.existsSync(wellKnownStatic)) {
      const wellKnownOut = path.join(outDir, '.well-known');
      fs.mkdirSync(wellKnownOut, { recursive: true });
      for (const item of fs.readdirSync(wellKnownStatic)) {
        const itemSrc = path.join(wellKnownStatic, item);
        let text = fs.readFileSync(itemSrc, 'utf8');
        text = text.replaceAll('{{CANONICAL_ORIGIN}}', origin);
        if (item === 'assetlinks.json') validateAssetLinks(text);
        fs.writeFileSync(path.join(wellKnownOut, item), text, 'utf8');
      }
    }

    // 7. Process HTML files. The content manifest (content/manifest.json) lists
    // every authored page; guides, hubs, tools and E-E-A-T pages are generated.
    const readStatic = (rel) => {
      const srcPath = path.join(staticDir, rel);
      if (!fs.existsSync(srcPath)) {
        throw new Error(`Required HTML file missing: ${rel}`);
      }
      return fs.readFileSync(srcPath, 'utf8');
    };

    // The home owns the navigation and footer for every landing page. Its
    // footer columns and hub sections are generated from the manifest.
    const homeTemplate = readStatic('index.html');
    const mainTemplate = homeTemplate.match(/<main\b[\s\S]*?<\/main>/)?.[0];
    if (!mainTemplate) throw new Error('Canonical home main missing');
    const footerMarker = '<!-- SITE_FOOTER -->';
    if (!homeTemplate.includes(footerMarker)) throw new Error('index.html: missing ' + footerMarker);
    const homeMeta = {
      title: htmlTitle(t(defaultLocale, 'home.title')),
      description: t(defaultLocale, 'home.description'),
    };
    if (site.market) {
      fs.mkdirSync(path.join(outDir, 'mercado'), { recursive: true });
      fs.writeFileSync(path.join(outDir, 'mercado/routes.json'), JSON.stringify({ version: 1, routes: site.market.routes }));
    }
    const homeHtml = homeTemplate
      .replace('<!-- MARKET_MENU -->', site.market ? '<a href="/mercado/">Mercado</a>' : '')
      .replaceAll(/\{\{HOME_META:(title|description)\}\}/g, (_, key) => escapeHtml(homeMeta[key]))
      .replaceAll(/\{\{HOME_JSON:(title|description)\}\}/g, (_, key) => JSON.stringify(homeMeta[key]).replaceAll('<', '\\u003c'))
      .replace(mainTemplate, () => renderHomeMain(mainTemplate, site, defaultLocale, storeState))
      .replace(footerMarker, () => renderLocalizedFooter(site, defaultLocale));
    // Qualify home-section links for nested URLs.
    const sharedChrome = (tag) => {
      const block = homeHtml.match(new RegExp(`<${tag}\\b[\\s\\S]*?</${tag}>`))?.[0];
      if (!block) throw new Error(`Canonical home ${tag} missing`);
      return block.replaceAll('href="#', 'href="/#');
    };
    const languagePickerSlot = '<!-- HOME_LANGUAGE_PICKER -->';
    if (!homeHtml.includes(languagePickerSlot)) throw new Error(`index.html: missing ${languagePickerSlot}`);
    const sharedHeader = sharedChrome('header');
    const sharedFooter = sharedChrome('footer');
    const isPreview = process.env.PREVIEW === '1';
    const shareOrigin = !isPreview && origin === 'https://abastevo.com.br' ? origin : null;

    // Write each rendered page immediately. Keeping the full national set of
    // HTML in memory would crowd out the compiler on smaller build machines.
    let pageCount = 0;
    const fontHints = fontManifest.fonts
      .filter(({ file }) => file.includes('-latin-wght.'))
      .map(({ file }) => '  <link rel="preload" as="font" type="font/woff2" href="/assets/fonts/' + file + '" crossorigin>')
      .join('\n');
    const socialImages = writeSocialImages(root, outDir, site);
    for (const entry of site.registry.values()) {
      const locale = entry.locale ? site.localeByCode.get(entry.locale) : defaultLocale;
      let html;
      if (entry.kind === 'static' || entry.kind === 'html-guide') {
        html = entry.chrome === 'home' ? homeHtml : readStatic(entry.source);
        if (entry.route === '/como-usar/') html = html.replace('<!-- TUTORIAL_HUB -->', () => renderPortugueseHub(root));
        const lesson = entry.route.match(/^\/como-usar\/([a-z0-9-]+)\/$/)?.[1];
        if (lesson && html.includes('<ol class="lesson-steps">')) html = renderPortugueseLesson(root, lesson, html);
      } else if (entry.kind === 'locale-home') {
        html = renderLocaleHome(origin, locale, renderHomeMain(mainTemplate, site, locale, storeState), appSchema);
      } else if (entry.kind === 'guide' || entry.kind === 'article') {
        html = renderGuide(site, entry, origin, locale);
      } else if (entry.kind === 'category') {
        html = renderCategory(site, entry, origin, locale);
      } else if (entry.kind === 'guides-hub') {
        html = renderGuidesHub(site, origin, locale);
      } else if (entry.kind === 'tools-hub') {
        html = renderToolsHub(site, origin, locale);
      } else if (entry.kind === 'tool') {
        html = renderTool(site, entry, origin, locale);
      } else if (['page', 'term', 'reading-hub'].includes(entry.kind)) {
        html = renderPage(site, entry, origin, locale, chatGuides);
      } else if (entry.kind === 'market-pro') {
        html = renderMarketPro(site, entry, origin, locale);
      } else if (entry.kind === 'market' || entry.kind === 'model') {
        html = renderMarket(site, entry, origin, locale);
      } else if (entry.kind === 'road' || entry.kind === 'road-area') {
        html = renderRoad(site, entry, origin, locale);
      } else if (entry.kind === 'tutorial' || entry.kind === 'tutorial-hub') {
        html = renderTutorial(site, entry, origin, locale);
      } else {
        throw new Error(`Unknown page kind for ${entry.route}: ${entry.kind}`);
      }
      const original = entry.translationOf || entry.route;
      if (original === '/privacidade/') html = addChatNotice(html, locale);
      if (site.market && (original === '/privacidade/' || original === '/termos/')) {
        html = addMarketNotice(html, locale, original === '/privacidade/');
      }
      const preview = socialImages.get(entry.route);
      if (preview) html = html.replaceAll('/assets/brand/og-image-v1.png', preview);
      html = addPageActions(html, entry, locale, storeState === 'published' ? storeUrl : null, shareOrigin, calculatorPlay);
      // Shared chrome markers: generated pages and "shared" pages take both,
      // locale pages take the localized chrome.
      const chrome = entry.chrome || 'shared';
      const members = site.hreflangMembers(entry.route);
      const switchList = site.switcherMembers(entry.route);
      if (chrome === 'home') {
        html = html.replace(languagePickerSlot, renderHeaderLanguagePicker(switchList, locale));
      } else {
        const header = ['<!-- SITE_HEADER -->', '<!-- LEARNING_HEADER -->'].find((m) => html.includes(m));
        const footer = ['<!-- SITE_FOOTER -->', '<!-- LEARNING_FOOTER -->'].find((m) => html.includes(m));
        if ((chrome === 'shared' || chrome === 'locale') && !header) throw new Error(`${entry.outputRel}: missing shared header marker`);
        if (!footer) throw new Error(`${entry.outputRel}: missing shared footer marker`);
        if (header) {
          const picker = renderHeaderLanguagePicker(switchList, locale);
          const bar = chrome === 'locale'
            ? renderLocalizedHeader(site, locale, picker)
            : sharedHeader.replace(languagePickerSlot, picker);
          html = html.replace(header, () => markCurrent(bar, entry.route));
        }
        html = html.replace(footer, chrome === 'locale' ? renderLocalizedFooter(site, locale) : sharedFooter);
      }
      // SEO-26: reciprocal hreflang for indexable members of this group.
      if (members.length >= 2) {
        const lines = members.map((member) => `  <link rel="alternate" hreflang="${member.hreflang}" href="${origin}${member.route}">`);
        lines.push(`  <link rel="alternate" hreflang="x-default" href="${origin}${members[0].route}">`);
        for (const member of members) {
          if (member.route !== entry.route) lines.push(`  <meta property="og:locale:alternate" content="${member.ogLocale}">`);
        }
        html = html.replace('</head>', `${lines.join('\n')}\n</head>`);
      }
      const srcRel = entry.source || entry.outputRel;
      const destRel = entry.outputRel;
      pageCount++;

      html = html.replace('<!-- TAB_ICONS -->', [
        '<link rel="icon" type="image/png" sizes="192x192" href="/assets/brand/icon-192.png">',
        '<link rel="icon" href="/favicon.ico?v=2">',
        '<link rel="icon" type="image/svg+xml" sizes="any" href="/assets/brand/favicon-dark.svg?v=2" media="(prefers-color-scheme: dark)">',
        '<link rel="icon" type="image/svg+xml" sizes="any" href="/assets/brand/favicon.svg?v=2" media="(prefers-color-scheme: light)">',
      ].join('\n  '));

      if (entry.chrome === 'home' || entry.kind === 'locale-home') {
        html = html.replace('</head>', `  <link rel="stylesheet" href="/assets/national-pump.css">
  <link rel="stylesheet" href="/assets/home-pair.css">
  <script type="module" src="/assets/national-pump.js"></script>
</head>`);
      }
      // The Portuguese feature uses only the public national mesh, never the Pro client.
      if (destRel === 'index.html' && site.market) {
        html = html.replace('</head>', `  <link rel="stylesheet" href="/assets/market-feature.css">
  <script type="module" src="/assets/market-feature.js"></script>
</head>`);
      }
      // Asset reference rewrites
      if (html.includes('/assets/styles.css')) html = html.replace('</title>', '</title>\n' + fontHints);
      if (destRel === 'fiscal/index.html') {
        for (const { source, name } of fiscalAssets) html = html.replaceAll('/assets/' + source, '/assets/' + name);
      }
      if (destRel === 'pauta/index.html') {
        for (const [name, asset] of editorAssets) html = html.replaceAll('/assets/' + name, '/assets/' + asset.name);
      }
      html = html.replaceAll('/assets/styles.css', `/assets/${fingerprintedCssName}`);
      html = html.replaceAll('/assets/main.js', `/assets/${fingerprintedJsName}`);
      if (destRel === 'revendas/index.html') {
        for (const [name, asset] of storeAssets) html = html.replaceAll('/assets/' + name, '/assets/' + asset.name);
      }
      if (destRel === 'chamados/index.html') {
        for (const [name, asset] of helpAssets) html = html.replaceAll('/assets/' + name, '/assets/' + asset.name);
      }
      if (fingerprintedContributorsName) {
        html = html.replaceAll('/assets/contributors.js', `/assets/${fingerprintedContributorsName}`);
      }
      html = html.replaceAll('/assets/tools.js', `/assets/${fingerprintedToolsName}`);
      for (const [name, asset] of roadAssets) html = html.replaceAll('/assets/' + name, '/assets/' + asset.name);
      html = html.replaceAll('{{CANONICAL_ORIGIN}}', origin);
      html = html.replaceAll('{{ABASTEVO_API_ORIGIN}}', apiOrigin);

      // The hero and Android card share the verified listing. Prelaunch
      // leaves the hero with just the gallery link and the card's notice.
      if (storeState === 'published') {
        html = html.replaceAll(/<!-- STORE_STATE_SLOT (hero|app) -->[\s\S]*?<!-- \/STORE_STATE_SLOT -->/g,
          (_, slot) => renderPlayButton(locale, storeUrl, `home_${slot}`));
      }
      if (srcRel === 'index.html') {
        if (appSchema) {
          html = html.replaceAll('{{STORE_SAME_AS_EXTRA}}', `,\n          "${storeUrl}"`);
          const appNode = JSON.stringify(appSchema, null, 2).replace(/^/gm, '      ');
          html = html.replaceAll('{{STORE_APP_SCHEMA_NODE}}', `,\n${appNode}`);
        } else {
          html = html.replaceAll('{{STORE_SAME_AS_EXTRA}}', '');
          html = html.replaceAll('{{STORE_APP_SCHEMA_NODE}}', '');
        }
      }

      // Indexable pages without their own robots meta (authored and generated)
      // get the rich directive right after the viewport declaration.
      if (entry.indexable && !ROBOTS_META_RE.test(html)) {
        const viewport = html.match(/<meta name="viewport"[^>]*>/);
        if (!viewport) throw new Error(`${destRel}: missing viewport meta`);
        html = html.replace(viewport[0], `${viewport[0]}\n  <meta name="robots" content="${ROBOTS_INDEXABLE}">`);
      }

      // Preview mode indexing guard: hide every page, including the ones that
      // now carry the rich directive.
      if (isPreview) {
        if (ROBOTS_META_RE.test(html)) {
          html = html.replace(new RegExp(ROBOTS_META_RE.source, 'g'), '<meta name="robots" content="noindex, nofollow">');
        } else {
          html = html.replace('<head>', '<head>\n  <meta name="robots" content="noindex, nofollow">');
        }
      }

      html = versionAppImages(html, path.join(staticDir, 'assets', 'app'));

      const destPath = path.join(outDir, destRel);
      fs.mkdirSync(path.dirname(destPath), { recursive: true });
      fs.writeFileSync(destPath, html, 'utf8');
    }

    // 8. Sanity check: Ensure no forbidden files leaked into outDir
    const leaked = [];
    function scanLeaks(dir) {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          scanLeaks(full);
        } else {
          if (entry.name.endsWith('.ts') || entry.name.endsWith('.map') || entry.name.startsWith('.env') || entry.name === 'package.json') {
            leaked.push(full);
          }
        }
      }
    }
    scanLeaks(outDir);
    if (leaked.length > 0) {
      throw new Error(`Leaked files detected in dist: ${leaked.join(', ')}`);
    }

    return {
      outDir,
      origin,
      apiOrigin,
      storeState,
      storeUrl,
      fingerprintedCss: fingerprintedCssName,
      fingerprintedJs: fingerprintedJsName,
      fingerprintedSearch: fingerprintedSearchName,
      fingerprintedTools: fingerprintedToolsName,
      pages: pageCount,
      sitemapUrls: [...site.registry.values()].filter((entry) => entry.indexable).length,
      cssHash,
      jsHash,
      searchHash,
      appAssets: appAssetsCopied,
    };
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

// CLI execution
if (process.argv[1] === __filename) {
  const args = process.argv.slice(2);
  const options = {
    marketDir: path.resolve(DEFAULT_ROOT, '../backend/internal/modules/market/snapshot/data'),
    pricesFile: process.env.MARKET_PRICE_ROUTES,
  };
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '--without-market') {
      options.marketDir = null;
    } else if (args[i] === '--origin' && args[i + 1]) {
      options.origin = args[++i];
    } else if (args[i] === '--store-state' && args[i + 1]) {
      options.storeState = args[++i];
    } else if (args[i] === '--store-url' && args[i + 1]) {
      options.storeUrl = args[++i];
    } else if (args[i] === '--api-origin' && args[i + 1]) {
      options.apiOrigin = args[++i];
    } else if (args[i] === '--fiscal') {
      options.fiscal = true;
    } else if (args[i] === '--out-dir' && args[i + 1]) {
      options.outDir = path.resolve(args[++i]);
    }
  }
  const result = build(options);
  console.log(`Build complete: dist created at ${result.outDir}`);
  console.log(`  CSS: /assets/${result.fingerprintedCss} (hash ${result.cssHash})`);
  console.log(`  JS:  /assets/${result.fingerprintedJs} (hash ${result.jsHash})`);
  if (result.fingerprintedSearch) {
    console.log(`  Portal search JS: /assets/${result.fingerprintedSearch} (hash ${result.searchHash})`);
  }
  console.log(`  Tools JS: /assets/${result.fingerprintedTools}`);
  console.log(`  Pages: ${result.pages} HTML files, ${result.sitemapUrls} sitemap URLs`);
  console.log(`  Store state: ${result.storeState}`);
}

export const buildSite = build;
