import fs from 'node:fs';
import { escapeHtml as esc } from './markdown.mjs';
import { inState } from './road-routes.mjs';
import { percent } from './market.mjs';

const count = new Intl.NumberFormat('pt-BR');

export function fleetSummary({ id, total, annual }, locale) {
  const title = 'Frota registrada ' + (id === 'BR' ? 'no Brasil' : inState(id, locale));
  const change = !annual ? 'Sem dados para comparação'
    : annual.percent == null ? 'Base zero · sem percentual' : percent(annual.percent, true);
  const direction = annual?.percent == null ? 'none'
    : annual.delta > 0 ? 'up' : annual.delta < 0 ? 'down' : 'flat';
  return { title, total: count.format(total), change, direction };
}

// Shared with the price generator. Only escaped values and the trusted
// local SVG and option elements are interpolated.
export function marketFeature({ places, month, meta, children }, arrow, locale) {
  // Header-only consumers such as the offline chat portal have no backend templates.
  const feature = fs.readFileSync(new URL('../../../backend/internal/modules/enterpriseexport/portalgen/assets/market-feature.html', import.meta.url), 'utf8').trim();
  const country = fleetSummary(places.BR, locale);
  const options = [places.BR, ...children.get('BR')].map(place => {
    const { title, total, change, direction } = fleetSummary(place, locale);
    const name = place.id === 'BR' ? 'Brasil' : `${place.name} (${place.id})`;
    return `<option value="${place.id}" data-count="${place.total}" data-title="${esc(title)}" data-total="${total}" data-change="${change}" data-direction="${direction}">${esc(name)}</option>`;
  });
  const fields = {
    Title: esc(country.title), Total: country.total, Change: country.change, Direction: country.direction,
    Href: '/mercado/', Edition: esc(meta.month), Month: esc(month), Arrow: arrow, Options: options.join(''),
    Mesh: '/assets/market-geo-BR.json',
  };
  return feature.replace(/\{\{\.(\w+)\}\}/g, (_, name) => {
    if (!Object.hasOwn(fields, name)) throw new Error('Unknown Mercado field ' + name);
    return fields[name];
  });
}
