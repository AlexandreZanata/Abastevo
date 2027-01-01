import { escapeHtml as esc } from './markdown.mjs';
import { inState } from './road-routes.mjs';
import { calendar, next, pathIcon, orderMenu } from './market-country.mjs';

const back = pathIcon('M15 6l-6 6 6 6');

export function orderCities(market, uf, points) {
  let rank = 0;
  const cities = [...market.children.get(uf)].sort((a,b) => b.total - a.total);
  if (cities.length !== Object.keys(points).length) throw new Error('Incomplete locator for ' + uf);
  return cities.map(({ id, name, total, annual, parentShare }, i) => {
    const pin = points[id];
    if (pin?.length !== 2 || !pin.every(Number.isSafeInteger)) throw new Error('Invalid locator for ' + id);
    if (!i || cities[i-1].total !== total) rank = i + 1;
    return { id, name, total, rank, pin, route:market.routes[id], share:parentShare, change:annual?.percent ?? null };
  });
}

export function addRegions(market, read, add) {
  const points = JSON.parse(read('centres.json'));
  market.regions = new Map();
  add('market-pin.svg', read('pin.svg'));
  for (const uf of market.children.keys()) {
    if (uf === 'BR') continue;
    const cities = orderCities(market, uf, points[uf]);
    market.regions.set(uf, { cities, byId:new Map(cities.map(c => [c.id,c])) });
    add('market-map-' + uf + '.svg', read(uf+'.svg'));
    add('market-list-' + uf + '.json', JSON.stringify({ uf, month:market.meta.month, cities }));
  }
}

function locator(uf, [x,y]) {
  const left = Math.min(0,x-260), top = Math.min(0,y-632);
  const width = Math.max(1920,x+260)-left, height = Math.max(1660,y+140)-top;
  return `<svg class="locator" aria-hidden="true" viewBox="${left} ${top} ${width} ${height}" width="230" height="185">
    <image width="1920" height="1660" href="/assets/market-map-${uf}.svg"/>
    <image x="${x-260}" y="${y-632}" width="520" height="772" href="/assets/market-pin.svg"/></svg>`;
}

export function regionalPage(market, place, locale, headline, rate, search, stats) {
  const { uf } = place;
  const state = market.places[uf], loc = inState(uf,locale), df = uf === 'DF';
  const { cities, byId } = market.regions.get(uf);
  const city = place.id !== uf;
  const selected = city ? byId.get(place.id) : cities[0];
  const n = cities.length;
  const area = headline.slice('Frota de veículos '.length);
  const scale = area.length >= 24 ? 'wide-name' : area.length > 16 ? 'mid-name' : 'short-name';
  const share = rate(place.parentShare).replace('&lt;', 'menos de ');
  const intro = city ? (df ? `Brasília representa ${share} da frota do Distrito Federal nesta base da Senatran.` :
    `A cidade concentra <strong>${share}</strong> da frota estadual e ocupa o <strong>${selected.rank}º lugar</strong> entre ${n} municípios.`)
    : df ? `O Distrito Federal reúne <strong>${share}</strong> dos veículos registrados no Brasil.` :
      `Os ${n} municípios ${esc(loc.replace(/^n([oa]) /, 'd$1 ').replace(/^em /, 'de '))} reúnem <strong>${share}</strong> da frota nacional.`;
  const level = city ? df ? 'Frota em Brasília' : 'Frota municipal' : df ? 'Frota do DF' : 'Frota estadual';
  const opening = `<header class="road-head country-opening ${scale}"><div class="intro">
    <span class="period">${calendar} Senatran <i></i> ${market.month[0].toUpperCase() + market.month.slice(1)}</span>
    <h1>Frota de veículos <span>${esc(area)}</span></h1><p>${intro}</p>${search}</div>
    <div class="snapshot"><div class="snapshot-head"><span class="uf-tag">${uf}</span>${level}
    <a aria-label="Fonte e metodologia" href="#metodologia">${pathIcon('M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0Zm-9-1v5m0-10v.4')}</a></div>
    ${stats}<a class="map-link" href="#locais"><span>${city ? 'Ver no mapa' : df ? 'Ver Brasília' : 'Ver municípios'} ${next}</span>${locator(uf,selected.pin)}</a></div></header>`;
  const title = df ? 'Frota em Brasília' : city ? 'Comparar municípios' : 'Frota por município';
  const subtitle = df ? 'Brasília é a única localidade do Distrito Federal nesta base.' : city ?
    `Compare ${esc(place.name)} com outros municípios ${esc(loc)}.` : 'Selecione uma cidade no mapa ou na lista para consultar a frota.';
  const stateLink = city ? `<a class="state-link" href="${market.routes[uf]}">Ver frota ${esc(loc)} ${next}</a>` : '';
  // All links are present without scripting on the state page. Cities
  // enhance their own row from a shared list instead of repeating all rows.
  const rows = (city ? [selected] : cities).map(c =>
    `<tr><th scope="row"><a href="${c.route}">${esc(c.name)}</a></th><td>${c.total.toLocaleString('pt-BR')}</td><td>${rate(c.share)}</td><td>${rate(c.change,true)}</td></tr>`).join('');
  const directory = `<section class="road-section state-compare town-area" aria-labelledby="locais"
      data-uf="${uf}" data-month="${market.meta.month}" data-selected="${selected.id}" data-mesh="/assets/market-geo-${uf}.json" data-list="/assets/market-list-${uf}.json">
    <div class="fleet-head"><div><h2 id="locais">${title}</h2><p>${subtitle}</p></div>${stateLink}</div>
    <div class="town-layout">
      <div class="town-map" hidden><div class="map-title"><strong>${esc(state.name)}</strong><span>${n} ${df ? 'localidade' : 'municípios'}</span></div>
        <div class="mesh"></div><div class="map-legend">Menor frota <i></i> Maior frota</div>
        <div class="map-info"><div><b id="map-town"></b><span id="map-amount"></span></div><a class="open-town" href="${selected.route}">Ver cidade ${next}</a></div>
      </div>
      <div class="city-list"><div class="town-tools" hidden>
        <label class="town-query">${pathIcon('M17 10.5A6.5 6.5 0 1 1 4 10.5a6.5 6.5 0 1 1 13 0ZM16 16l5 5')}<input aria-label="Buscar município" placeholder="Buscar município" type="search" autocomplete="off" id="town-find"></label>
        ${orderMenu('town-order','Ordenar municípios')}</div>
        <div class="state-frame city-frame"><table class="market-list"><caption class="sr-only">Posição, frota, participação e variação</caption>
          <thead><tr><th scope="col">${df?'Localidade':'Município'}</th><th scope="col">Veículos</th><th scope="col">Da UF</th><th scope="col">12 meses</th></tr></thead>
          <tbody>${rows}</tbody></table>
          <p class="no-hit" hidden>Nenhum município encontrado. <button type="button">Limpar busca</button></p>
        </div>
        <div class="pager" hidden><span role="status"></span><div><button aria-label="Página anterior">${back}</button><button aria-label="Próxima página">${next}</button></div></div>
      </div>
    </div><p class="data-note">Posição pelo total de veículos registrados na UF. Limites municipais do IBGE.</p></section>`;
  return { opening, directory };
}
