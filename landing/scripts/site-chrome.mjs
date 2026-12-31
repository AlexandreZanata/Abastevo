// The home header, its styles and the shared fonts, for the static sites that
// are built apart from the landing (B-BR-SEO-67). They are read from the home
// itself, so a header change reaches every site and none keeps its own copy.
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { DEVELOPERS_URL } from './content/data.mjs';
import { loadLocales } from './content/i18n.mjs';
import { renderHeaderLanguagePicker } from './content/layouts.mjs';
import { loadMessages } from './content/site.mjs';

const LANDING = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const ASSETS = path.join(LANDING, 'static', 'assets');
const read = (...parts) => fs.readFileSync(path.join(...parts), 'utf8');

export const SITE_ORIGIN = 'https://abastevo.com.br';
export const PORTAL_URL = DEVELOPERS_URL;
/** Brand files the header and the browser tab need. */
export const BRAND_FILES = ['abastevo-logo.svg', 'abastevo-wordmark.svg', 'favicon-mono.svg', 'favicon-dark.svg'];

function languagePicker() {
  const registry = loadLocales(LANDING);
  const locales = registry.locales
    .filter((locale) => locale.enabled || locale.code === registry.default)
    .map((locale) => ({ ...locale, messages: loadMessages(LANDING, locale.code) }));
  const current = locales.find((locale) => locale.code === registry.default);
  return renderHeaderLanguagePicker(locales.map((locale) => ({
    code: locale.code,
    htmlLang: locale.htmlLang,
    hreflang: locale.hreflang,
    languageName: locale.messages.languageName,
    route: `${locale.prefix}/`,
  })), current);
}

/**
 * The home header. `origin` prefixes the site links, `brand` is where the
 * caller serves BRAND_FILES and `actions` goes last in the action group.
 */
export function siteHeader({ origin = '', brand, actions = '' }) {
  const header = read(LANDING, 'static', 'index.html').match(/<header\b[\s\S]*?<\/header>/)?.[0];
  if (!header) throw new Error('Canonical home header missing');
  const slot = '<!-- HOME_LANGUAGE_PICKER -->';
  const menu = '<details class="nav-toggle"';
  if (!header.includes(slot) || !header.includes(menu)) throw new Error('Canonical home header changed shape');
  for (const [, file] of header.matchAll(/(?:src|href)="\/assets\/([^"]+)"/g)) {
    if (!BRAND_FILES.includes(file.replace(/^brand\//, ''))) throw new Error(`Undeclared header asset: ${file}`);
  }
  return header
    .replace('<!-- MARKET_MENU -->', '')
    .replace(slot, languagePicker())
    .replace(menu, () => actions + menu)
    .replaceAll('href="#', 'href="/#')
    .replaceAll('href="/', `href="${origin}/`)
    .replaceAll('src="/assets/brand/', `src="${brand}/`);
}

/**
 * Tokens, fonts and the marked blocks of the landing stylesheet: `header` is
 * the bar alone, `page` adds title, buttons, questions and footer.
 */
export function siteStyles({ fonts, blocks = ['header'] }) {
  const css = read(ASSETS, 'styles.css');
  const end = css.indexOf('\n*, *::before');
  if (end < 0 || !css.slice(0, end).includes(':root {')) throw new Error('Landing token boundary missing');
  const marked = [...css.matchAll(/\/\* chrome:(\w+) \*\/\n([\s\S]*?)\n\/\* \/chrome:\1 \*\//g)];
  for (const name of blocks) if (!marked.some((block) => block[1] === name)) throw new Error(`Landing style block missing: ${name}`);
  return [
    css.slice(0, end).replaceAll('/assets/fonts/', `${fonts}/`),
    ...marked.filter(([, name]) => blocks.includes(name)).map(([, , body]) => body),
    read(ASSETS, 'language-picker.css'),
  ].join('\n');
}

/** The fonts are optional on first paint, so the page asks for them early. */
export function fontHints(fonts) {
  return JSON.parse(read(ASSETS, 'fonts', 'provenance.json')).fonts
    .filter(({ file }) => file.includes('-latin-wght.'))
    .map(({ file }) => `<link rel="preload" as="font" type="font/woff2" href="${fonts}/${file}" crossorigin>`);
}

/** Declared font files, checked against their provenance, plus the licences. */
export function siteFonts() {
  const { fonts } = JSON.parse(read(ASSETS, 'fonts', 'provenance.json'));
  return [
    ...fonts.map(({ file, sha256 }) => {
      if (!/^[a-z0-9-]+\.[a-f0-9]{8}\.woff2$/.test(file)) throw new Error('Invalid font filename');
      const bytes = fs.readFileSync(path.join(ASSETS, 'fonts', file));
      if (crypto.createHash('sha256').update(bytes).digest('hex') !== sha256) throw new Error('Font provenance mismatch');
      return { file, bytes };
    }),
    ...['OFL-Manrope.txt', 'OFL-Source-Sans-3.txt'].map((file) => ({ file, bytes: fs.readFileSync(path.join(ASSETS, 'fonts', file)) })),
  ];
}

export function brandFile(name) {
  if (!BRAND_FILES.includes(name)) throw new Error(`Undeclared brand file: ${name}`);
  return fs.readFileSync(path.join(ASSETS, 'brand', name));
}
