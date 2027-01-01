// Read only verified aggregates and explicitly released, exact-match illustrations.
import fs from 'node:fs';
import path from 'node:path';
import { createHash } from 'node:crypto';
import { slugify } from './markdown.mjs';

const digest = bytes => createHash('sha256').update(bytes).digest('hex');
const labelKey = name => 'ren-' + digest(name.normalize('NFC').trim().toUpperCase()).slice(0, 24);
const catalogue = '/mercado/modelos/';
const titleWords = new Set(('gol fan biz start titan bros fusca pop wind kombi special mille way fire flex power fiesta sedan civic luxo classic today strada chevette uno corcel chevrolet corsa economy factor corolla focus palio ka electronic advantage montana sport fazer sandero caravan astra onix argo drive working track polo celta fox vivace hilux bandeirante life phoenix mais zig trail vectra yes combi lander twister del rey ghia').split(' '));
function titleFor(name) {
  if (!name.includes('/') || /^(R|SR|REB)\//.test(name)) return name;
  const parts = name.slice(name.indexOf('/') + 1).split(' ');
  if (/^(I|IMP)\//.test(name) && parts.length > 1) parts.shift();
  const special = new Map([['BRASILIA', 'Brasília'], ['POP100', 'Pop 100'], ['110I', '110i']]);
  return parts.map(w => special.get(w) || (titleWords.has(w.toLowerCase()) ? w[0] + w.slice(1).toLowerCase() : w)).join(' ').replace(/^NXR(\d)/, 'NXR $1');
}

export function resolveArt(name, entries) {
  const item = entries.get(name);
  if (!item) return null;
  if (item.id !== labelKey(name)) throw new Error('Model artwork identity mismatch');
  return item;
}

export function profileIndex(data, source, places, art) {
  const index = new Map();
  if (!source || source.month !== data.month || source.sha256 !== data.source) return index;
  if (data.version !== 1 || source.assigned !== places.BR.modelTotal) throw new Error('Invalid model source');
  const positive = n => Number.isSafeInteger(n) && n > 0;
  const sum = object => Object.values(object).reduce((s, n) => s + (positive(n) ? n : NaN), 0);
  const ranks = new Set(), slugs = new Set();
  for (const [name, p] of Object.entries(data.profiles).sort((a, b) => a[1].rank - b[1].rank)) {
    if (!positive(p.total) || p.total > source.assigned || p.total !== sum(p.states) || p.total !== sum(p.years)
      || !positive(p.rank) || ranks.has(p.rank)) throw new Error('Invalid profile totals or rank');
    if (Object.keys(p.states).some(uf => !/^[A-Z]{2}$/.test(uf) || !places[uf] || uf === 'BR')
        || Object.keys(p.years).some(y => y !== '?' && (!/^\d{4}$/.test(y) || +y < 1886 || +y > Number(data.month.slice(0,4)) + 1))
        || !p.cities.length || p.cities.length > 10 || new Set(p.cities.map(([id]) => id)).size !== p.cities.length
        || p.cities.some(([id,n],i) => !/^\d{7}$/.test(id) || !positive(n) || !(n <= p.states[places[id]?.uf])
          || (i && n > p.cities[i-1][1]))) throw new Error('Invalid model geography or year');
    ranks.add(p.rank);
    const title = titleFor(name);
    const maker = p.brand || ({ R: 'Reboque', REB: 'Reboque', SR: 'Semirreboque' })[name.split('/')[0]] || 'RENAVAM';
    const imported = /^(I|IMP)\//.test(name);
    const full = (p.brand ? maker + ' ' + title : name) + (imported ? ' (' + name.split('/')[0] + ')' : '');
    let slug = slugify(full);
    // Punctuation and import markers can distinguish two otherwise identical variants.
    if (slugs.has(slug)) slug += '-' + labelKey(name).slice(-10);
    if (!slug || slugs.has(slug)) throw new Error('Ambiguous model URL');
    slugs.add(slug);
    index.set(name, { ...p, name, maker, title, full, art: resolveArt(name, art), route: catalogue + slug + '/' });
  }
  return index;
}

export function addProfiles(market, root, add) {
  const folder = path.join(root, 'content', 'market-models');
  const stats = path.join(folder, 'profiles.json');
  if (!fs.existsSync(stats)) return;
  const source = market.meta.sources.find(s => s.kind === 'models');
  const read = file => JSON.parse(fs.readFileSync(file, 'utf8'));
  const release = path.join(folder, 'images.json');
  const entries = fs.existsSync(release) ? Object.entries(read(release)) : [];
  const all = profileIndex(read(stats), source, market.places, new Map(entries));
  const ranked = new Set();
  for (const place of Object.values(market.places)) {
    for (const row of place.models.top) {
      ranked.add(row.name);
      const item = all.get(row.name);
      if (all.size && (!item || (place.id === 'BR' ? item.total : place.id === place.uf ? item.states[place.id] : item.states[place.uf]) < row.count)) {
        throw new Error('Model does not match edition');
      }
    }
  }
  if (!all.size) return;
  if (all.size !== ranked.size) throw new Error('Unmatched model records');
  market.models = all;
  market.modelSource = source;
  market.images = new Map();
  const lastmod = market.meta.reviewed;
  for (const p of all.values()) {
    if (p.art) {
      for (const w of [320, 640, 1280]) {
        const bytes = fs.readFileSync(path.join(folder, p.art.id, w + '.webp'));
        const hash = digest(bytes);
        if (hash !== p.art.checks[w] || bytes.toString('ascii', 8, 12) !== 'WEBP') throw new Error('Damaged vehicle illustration');
        const asset = p.art.id + '-' + w + '.' + hash.slice(0,8) + '.webp';
        market.images.set(asset, bytes);
        p.art[w] = '/assets/' + asset;
      }
    }
    add({ kind:'model', route:p.route, model:p, lastmod,
      title: p.full + ' | Frota no Brasil por estado',
      description: 'Consulte a frota de ' + p.full + ' no Brasil em ' + market.month + ', por estado, município e ano de fabricação, com dados do RENAVAM.' });
  }
  add({ kind:'model', route:catalogue, lastmod, title:'Modelos e versões de veículos no Brasil',
    description:'Encontre a frota nacional por marca, modelo e versão. Compare a distribuição por estado e cidade e os anos de fabricação com dados do RENAVAM.' });
}
