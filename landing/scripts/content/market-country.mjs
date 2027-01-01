import { escapeHtml as esc } from './markdown.mjs';

const links = [['consultar', 'Consultar'], ['precos', 'Preços'], ['mercado', 'Mercado'], ['fiscalizacao', 'Fiscalização'],
  ['curiosidades', 'Curiosidades'], ['forum', 'Fórum'], ['metodologia', 'Metodologia']]
  .map(([key,title]) => `<a href="/${key}/"${key === 'mercado' ? ' aria-current="page"' : ''}>${title}</a>`).join('');
export const hub = `<div class="hub-line"><nav aria-label="Navegação do portal" class="shell">${links}</nav></div>`;
export const flag = `<svg aria-hidden="true" class="flag" width="28" height="20" viewBox="0 0 28 20"><rect fill="#00994d" height="20" rx="4" width="28"/><path d="m2 10 12-8 12 8-12 8Z" fill="#ffe400"/><circle cx="14" cy="10" fill="#153885" r="5.05"/><path d="M9.3 8.45q5.3-.4 9.3 3.1" fill="none" stroke="white" stroke-width="1.2"/></svg>`;
export const pathIcon = d => `<svg aria-hidden="true" width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><path d="${d}"/></svg>`;
export const down = pathIcon('M6 9l6 6 6-6');
export const next = pathIcon('M3 12h18m-7-7 7 7-7 7');
export const calendar = pathIcon('M3 5h18v16H3zM3 10h18M7 3v4m10-4v4M7 14h.1m4 0h.1m5 0h.1M7 17h.1m4 0h.1');
export const routeBar = crumbs => `${crumbs}<details class="section-list"><summary>Seções ${down}</summary><nav aria-label="Seções do portal">${links}</nav></details>`;

export function countryOpening(month, search, stats) {
  return `<header class="road-head country-opening"><div class="intro">
    <span class="period">${calendar} Senatran <i></i> ${esc(month)}</span>
    <h1>Frota de veículos <span>no Brasil</span></h1>
    <p>Veja como a frota evoluiu e quais marcas e modelos têm mais registros na sua cidade.</p>
    ${search}</div>
    <div class="snapshot"><div class="snapshot-head">${flag} Frota nacional<a aria-label="Fonte e metodologia" href="#metodologia">${pathIcon('M21 12a9 9 0 1 1-18 0 9 9 0 1 1 18 0Zm-9-1v5m0-8v.1')}</a></div>
    ${stats}<a class="map-link" href="#locais"><span>Ver por estado ${next}</span><img src="/assets/market-country.svg" width="230" height="185" alt=""></a>
    </div></header>`;
}

export function countryNav(book, uf) {
  const items = [['evolucao','Evolução','Evolução'],['tipos','Tipos de veículo','Tipos'],['rankings','Marcas e modelos','Marcas'],
    ['locais',!uf ? 'Estados e DF' : uf === 'DF' ? 'Brasília' : 'Municípios',!uf ? 'Estados' : uf === 'DF' ? 'Brasília' : 'Cidades'],['precos','Combustíveis','Preços'],['metodologia','Fonte e metodologia','Fontes']];
  return `<div class="anchor-bar"><nav class="road-jump" aria-label="Nesta página">${items.map(([id,label,short],i) =>
    `<a href="#${id}"${!i ? ' aria-current="location"' : ''}>${id === 'metodologia' ? book : ''}<span class="full-tab">${label}</span><span class="short-tab">${short}</span></a>`).join('')}</nav>
    <details class="index-menu"><summary aria-label="Todas as seções de Mercado">${down}</summary><nav aria-label="Índice de Mercado">${items.map(([id,label]) => `<a href="#${id}">${label}</a>`).join('')}</nav></details></div>`;
}

const regions = { Norte:'AC AP AM PA RO RR TO', Nordeste:'AL BA CE MA PB PE PI RN SE', 'Centro-Oeste':'DF GO MT MS', Sudeste:'ES MG RJ SP', Sul:'PR RS SC' };
const region = new Map(Object.entries(regions).flatMap(([area, states]) => states.split(' ').map(uf => [uf,area])));
const select = (id,label,options) => `<label class="state-choice"><span class="sr-only">${label}</span><select id="${id}">${options.map(([v,t]) => `<option value="${v}">${t}</option>`).join('')}</select>${down}</label>`;

export const orderMenu = (id, label) => select(id, label, [['size','Maior frota'],['change','Maior crescimento'],['alpha','Ordem alfabética'],['low','Menor frota'],['slow','Menor crescimento']]);

export function stateTable(market, rate) {
  const areas = select('state-area','Região',[['','Todas as regiões'], ...Object.keys(regions).map(r => [r,r])]);
  const orders = orderMenu('state-order', 'Ordenar estados');
  const rows = market.children.get('BR').map(({id,name,total,annual,parentShare}) =>
    `<tr data-area="${region.get(id)}" data-uf="${id}" data-name="${esc(name)}" data-total="${total}" data-change="${annual?.percent ?? ''}"><th scope="row"><a href="${market.routes[id]}"><span>${id}</span>${esc(name)}${pathIcon('m9 6 6 6-6 6')}</a></th>
    <td data-label="Veículos">${total.toLocaleString('pt-BR')}</td><td data-label="Participação">${rate(parentShare)}</td><td data-label="Em 12 meses">${rate(annual?.percent,true)}</td></tr>`);
  return `<section class="road-section state-compare" aria-labelledby="locais">
    <div class="fleet-head"><div><h2 id="locais">Frota por estado</h2><p>Compare os estados e o Distrito Federal. Selecione uma UF para ver as cidades.</p></div>
      <div class="state-tools" hidden>${areas}${orders}</div></div>
    <span class="sr-only" role="status" id="state-status"></span>
    <div class="state-frame"><table class="market-list" id="state-list"><caption class="sr-only">Frota registrada, participação no Brasil e variação em 12 meses</caption>
    <thead><tr><th scope="col">Estado ou DF</th><th scope="col">Veículos</th><th scope="col">Participação no Brasil</th><th scope="col">Variação em 12 meses</th></tr></thead>
    <tbody>${rows.join('')}</tbody></table></div>
    <button class="more-states" type="button" hidden aria-expanded="false" aria-controls="state-list"><span>Ver todas as UFs</span>${down}</button></section>`;
}

export function countryPrices() {
  const destinations = [['/precos/','Comparar preços'],['/consultar/','Consultar postos'],['/consumo-de-carros/','Consumo de carros no Inmetro'],['/revendas/','Simular gastos com um veículo']];
  return `<section class="road-section reference-links" aria-labelledby="precos"><div><h2 id="precos">Preços de combustíveis</h2><p>A pesquisa da ANP tem datas e cobertura próprias.</p></div><ul>${destinations.map(([route,label]) => `<li><a href="${route}">${label}${next}</a></li>`).join('')}</ul></section>`;
}
