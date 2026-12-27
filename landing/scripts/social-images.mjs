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
  for (const entry of site.registry.values()) {
    if (families.has(entry.kind) && entry.indexable) write(entry.route, entry.title);
  }
  return urls;
}
