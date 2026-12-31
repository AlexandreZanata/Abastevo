// Both generators use the IBGE code as join key. A plausible slug alone
// never proves that the independent price edition contains the destination.
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { gunzipSync } from 'node:zlib';
import { isDeepStrictEqual } from 'node:util';
import { slugify } from './markdown.mjs';
import { inState } from './road-routes.mjs';

const byName = new Intl.Collator('pt-BR');

function suffix(place) {
  if (place.id === 'BR') return '';
  const state = place.uf.toLowerCase() + '/';
  return place.id === place.uf ? state : state + slugify(place.name) + '/';
}

export function priceRoutes(index, { places }) {
  if (index.version !== 1 || !index.routes || typeof index.routes !== 'object' || Array.isArray(index.routes)) throw new Error('Invalid price index');
  const routes = new Map();
  for (const [id, route] of Object.entries(index.routes)) {
    const place = places[id];
    if (!Object.hasOwn(places, id) || route !== '/precos/' + suffix(place)) throw new Error('Invalid price route for ' + id);
    routes.set(id, route);
  }
  return routes;
}

export function priceDestination({ id, uf }, routes) {
  if (routes.has(id)) return { scope: id === 'BR' ? 'country' : id === uf ? 'state' : 'city', route: routes.get(id) };
  if (routes.has(uf)) return { scope: 'state', route: routes.get(uf) };
  return { scope: 'search', route: '/consultar/' };
}

export function addMarketPages({ dir, add, locale, pricesFile }) {
  if (!dir || !fs.existsSync(path.join(dir, 'manifest.json'))) return null;
  const { sha256, ...meta } = JSON.parse(fs.readFileSync(path.join(dir, 'manifest.json'), 'utf8'));
  if (meta.version !== 1 || !/^[a-f0-9]{64}$/.test(sha256)) throw new Error('Invalid market edition');
  const bytes = fs.readFileSync(path.join(dir, sha256 + '.json.gz'));
  if (createHash('sha256').update(bytes).digest('hex') !== sha256) throw new Error('Damaged market edition');
  const { metadata, places } = JSON.parse(gunzipSync(bytes, { maxOutputLength: 32 << 20 }));
  if (!isDeepStrictEqual(metadata, meta) || meta.areas !== Object.keys(places).length || meta.total !== places.BR?.total
      || !/^\d{4}-\d{2}-\d{2}$/.test(meta.reviewed)) throw new Error('Invalid market metadata');
  const routes = {};
  const children = new Map([['BR', []]]);
  const search = [];
  const prices = pricesFile ? priceRoutes(JSON.parse(fs.readFileSync(pricesFile, 'utf8')), { places }) : new Map();
  const month = locale.messages.months[Number(meta.month.slice(5)) - 1] + ' de ' + meta.month.slice(0, 4);
  for (const [id, place] of Object.entries(places)) {
    const { name, uf } = place;
    const city = id !== uf;
    const country = id === 'BR';
    if (city && (!/^\d{7}$/.test(id) || uf === 'BR') || !city && !/^[A-Z]{2}$/.test(id)
        || place.id !== id || !/^(?:[A-Z]{2}|\d{7})$/.test(id) || !/^[A-Z]{2}$/.test(uf)
        || !name || !places[uf] || place.month !== meta.month || !Number.isSafeInteger(place.total) || place.total < 0
        || place.history[meta.month] !== place.total || place.types.reduce((sum, row) => sum + row.count, 0) !== place.total
        || !place.source.startsWith('https://www.gov.br/transportes/') || !place.modelSource.startsWith('https://dados.transportes.gov.br/dataset/')) {
      throw new Error('Invalid fleet place ' + id);
    }
    for (const ranking of [place.brands, place.models]) {
      const complete = ranking.top.reduce((sum, row) => sum + row.count, ranking.other + ranking.unknown);
      if (ranking.top.length > 10 || complete !== place.modelTotal) throw new Error('Inconsistent rankings for ' + id);
    }
    const route = '/mercado/' + suffix(place);
    routes[id] = route;
    if (!country) {
      const parent = city ? uf : 'BR';
      if (!children.has(parent)) children.set(parent, []);
      children.get(parent).push(place);
      search.push([name, uf, route]);
    }
    const area = country ? 'no Brasil' : city ? `em ${name} (${uf})` : inState(uf, locale);
    const headline = `Frota de veículos ${area}`;
    const title = country ? 'Frota de veículos no Brasil por estado e cidade' : city ? headline : `${headline} por município`;
    const description = `Confira a frota de veículos ${area} em ${month}. Veja a evolução, os tipos, as marcas e os modelos segundo a Senatran.`;
    add({ route, kind: 'market', title, headline, description, lastmod: meta.reviewed, place });
  }
  for (const list of children.values()) list.sort((a, b) => byName.compare(a.name, b.name));
  search.sort((a, b) => byName.compare(a[0], b[0]) || a[1].localeCompare(b[1]));
  return { meta, month, places, children, routes, search, prices };
}
