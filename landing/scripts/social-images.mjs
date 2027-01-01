import fs from 'node:fs';
import path from 'node:path';
import { Resvg } from '@resvg/resvg-js';
import { STATES } from './content/data.mjs';
import { escapeHtml } from './content/markdown.mjs';

// Keep these stable names in sync with portalgen's fuelVocabulary.
const fuels = {
  'gasolina-comum': 'Gasolina comum', 'gasolina-aditivada': 'Gasolina aditivada',
  'gasolina-premium': 'Gasolina premium', etanol: 'Etanol hidratado',
  'diesel-s10': 'Diesel S10', 'diesel-s500': 'Diesel S500', glp: 'GLP', gnv: 'GNV',
};
const families = new Set(['guide', 'html-guide', 'guides-hub', 'tools-hub', 'category', 'article', 'reading-hub']);
const memo = new Map();

function lines(title) {
  const rows = [''];
  for (const word of title.split(/\s+/)) {
    if (rows.at(-1) && rows.at(-1).length + word.length > 21) rows.push('');
    rows[rows.length - 1] = (rows.at(-1) + ' ' + word).trim();
  }
  return rows;
}

export function writeSocialImages(root, outDir, site) {
  const assets = path.join(outDir, 'assets/social');
  fs.mkdirSync(assets, { recursive: true });
  const template = fs.readFileSync(path.join(root, 'static/assets/brand/og-image-v1.svg'), 'utf8');
  const [mark, copy] = template.split('<!-- Left: Content -->');
  if (!copy) throw new Error('Social image template needs a content slot');
  const font = path.resolve(import.meta.dirname, '../../app/src/main/res/font/manrope_bold.ttf');
  const options = { font: { loadSystemFonts: false, fontFiles: [font], defaultFontFamily: 'Manrope ExtraLight' } };
  const urls = new Map();
  function write(route, title) {
    const name = route.slice(1, -1).replaceAll('/', '-') + '.png';
    const rows = lines(title);
    const size = Math.min(54, Math.floor(248 / rows.length));
    const captions = rows.map((row, i) => '<text x="104" y="' + (239 + i * size * 1.2) +
      '" font-size="' + size + '" fill="#102245">' + escapeHtml(row) + '</text>').join('');
    const svg = mark + '<g font-family="Manrope ExtraLight" font-weight="700">' +
      '<text x="104" y="141" font-size="49" fill="#004ed2">abastevo</text>' +
      captions + '<path d="M104 505h144" stroke="#00a579" stroke-width="9"/></g></svg>';
    if (!memo.has(svg)) {
      const png = new Resvg(svg, options).render().asPng();
      if (png.length > 300 * 1024) throw new Error('Oversize social image ' + name);
      memo.set(svg, png);
    }
    fs.writeFileSync(path.join(assets, name), memo.get(svg));
    urls.set(route, '/assets/social/' + name);
  }
  for (const { uf, name } of STATES) write('/precos/' + uf + '/', 'Preços de combustíveis em ' + name);
  for (const [slug, name] of Object.entries(fuels)) write('/precos/' + slug + '/', name + ' por estado');
  if (site.market) {
    fs.writeFileSync(path.join(assets, 'mercado.png'), marketImage(root, site.market, options));
    for (const entry of site.registry.values()) if (entry.kind === 'model') urls.set(entry.route, '/assets/social/mercado.png');
    urls.set('/mercado/pro/', '/assets/social/mercado.png');
    for (const route of Object.values(site.market.routes)) urls.set(route, '/assets/social/mercado.png');
  }
  for (const entry of site.registry.values()) {
    if (families.has(entry.kind) && entry.indexable) write(entry.route, entry.title);
  }
  return urls;
}

// One national sharing image for the section. The number is explicitly
// national even when someone shares a city, so it never replaces a local count.
function marketImage(root, market, options) {
  const artwork = (file) => fs.readFileSync(path.join(root, 'static/assets/brand', file), 'utf8')
    .replace(/^[\s\S]*?<svg[^>]*>/, '').replace(/<\/svg>\s*$/, '');
  const mark = artwork('abastevo-logo.svg');
  const letters = artwork('abastevo-wordmark.svg').replaceAll('#0b1849', '#fff');
  const brazil = market.places.BR;
  const values = Object.values(brazil.history);
  const known = values.filter((n) => n !== null);
  const low = Math.min(...known);
  const range = Math.max(...known) - low;
  const points = values.map((n, i) => n === null ? '' :
    `${i && values[i - 1] !== null ? 'L' : 'M'}${Math.round(700 + i * 420 / Math.max(values.length - 1, 1))} ${Math.round(395 - (n - low) * 175 / (range || 1))}`);
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630" viewBox="0 0 1200 630">
    <rect width="1200" height="630" fill="#fff"/>
    <rect width="1200" height="125" fill="#000"/>
    <g transform="translate(72,32) scale(.048)">${mark}</g>
    <g transform="translate(150,48) scale(.55)">${letters}</g>
    <g font-family="Manrope ExtraLight" font-weight="700">
      <text x="406" y="74" font-size="33" fill="#fff">Mercado</text>
      <text x="1124" y="74" text-anchor="end" font-size="26" fill="#fff">${escapeHtml(market.month)}</text>
      <text x="72" y="250" font-size="38">Frota de veículos no Brasil</text>
      <text x="67" y="365" font-size="96">${new Intl.NumberFormat('pt-BR').format(brazil.total)}</text>
      <text x="72" y="427" font-size="24" fill="#4b4b4b">Veículos registrados com placa · Senatran</text>
      <path d="M700 220H1120 M700 307H1120 M700 395H1120 M72 485H1128" stroke="#d0d0d0" fill="none"/>
      <path d="${points.join(' ')}" stroke="#000" stroke-width="5" fill="none" stroke-linejoin="round" stroke-linecap="round"/>
      <text x="72" y="562" font-size="33">Quais modelos lideram na sua cidade?</text>
      <text x="1124" y="562" text-anchor="end" font-size="26">abastevo.com.br/mercado</text>
    </g></svg>`;
  const png = new Resvg(svg, options).render().asPng();
  if (png.length > 300 * 1024) throw new Error('Oversize market social image');
  return png;
}
