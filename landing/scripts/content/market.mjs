// The reviewed edition produces the public Portuguese fleet pages and their
// accessible tables. The browser only enhances navigation and inspection.
import { regionalPage } from './market-region.mjs';
import { hub, next, countryNav, routeBar, stateTable, countryPrices, countryOpening } from './market-country.mjs';
import { modelLink, renderModel } from './model-pages.mjs';
import { escapeHtml as esc } from './markdown.mjs';
import { breadcrumbNav, breadcrumbNode, documentHtml, formatDateLong, headHtml, homeCrumb, publisherNode } from './layouts.mjs';
import { SEARCH_ICON, section } from './roads.mjs';
import { inState, stateName } from './road-routes.mjs';
import { priceDestination } from './market-data.mjs';
import { fleetMonths, fleetWindows, plot, shortMonth } from './market-history.mjs';
export { historyChart } from './market-history.mjs';

const integer = new Intl.NumberFormat('pt-BR');
const decimal = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 2 });
const fixed = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const count = value => value == null ? '—' : integer.format(value);
const signed = value => (value > 0 ? '+' : value < 0 ? '−' : '') + count(Math.abs(value));
const monthText = (key, locale) => locale.messages.months[Number(key.slice(5)) - 1] + ' de ' + key.slice(0, 4);
const upper = text => text.charAt(0).toUpperCase() + text.slice(1);
const noComparison = 'Sem base de comparação';

export function percent(value, sign = false, format = decimal) {
  if (value == null) return '—';
  const prefix = value < 0 ? '−' : value > 0 && sign ? '+' : '';
  return prefix + (value && Math.abs(value) < 0.005 ? '&lt;0,01' : format.format(Math.abs(value))) + '%';
}

const rate = (n, sign = false) => percent(n, sign, fixed);
const icons = {
  car: 'M3 11l2-6h14l2 6v8h-3v-2H6v2H3zM3 11h18M6 14h2m8 0h2',
  bike: 'M3 13l3-4 5 2h5l3 4M6 14l4-3m-6-3h3m7-3h2l4 9M8 16a3 3 0 1 1-6 0 3 3 0 1 1 6 0m14 0a3 3 0 1 1-6 0 3 3 0 1 1 6 0',
  truck: 'M3 17H1V5h12v12H8m5-9h5l4 5v4h-2m-5 0h-2M8 17a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0m12 0a2.5 2.5 0 1 1-5 0 2.5 2.5 0 1 1 5 0',
  calendar: 'M3 5h18v16H3zM3 10h18M7 3v4m10-4v4M7 14h.1m5 0h.1m5 0h.1M7 17h.1m5 0h.1',
  trend: 'M2 18l7-7 4 4 9-10m-7 0h7v7',
  chart: 'M3 20v-3m6 3v-7m6 7v-6m6 6V9M2 13l7-7 5 3 7-7',
  table: 'M3 3h18v18H3zM3 9h18M10 21V9',
  info: 'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0M12 11v6m0-10v.4',
  check: 'M22 12a10 10 0 1 1-20 0 10 10 0 0 1 20 0m-14 0 3 3 5-6',
  book: 'M12 6C9 4 6 3 2 4v15q6-1 10 2 4-3 10-2V4q-6-1-10 2v15',
  pin: 'M12 22S4 14 4 10a8 8 0 0 1 16 0c0 4-8 12-8 12m3-12a3 3 0 1 1-6 0 3 3 0 0 1 6 0',
  down: 'M6 9l6 6 6-6',
  database: 'M3 6c0-5 18-5 18 0S3 11 3 6v12c0 5 18 5 18 0V6M3 12c0 5 18 5 18 0',
  ministry: 'M2 8l10-5 10 5H2m3 3v8m5-8v8m4-8v8m5-8v8M2 22h20',
  calculator: 'M4 2h16v20H4ZM8 6h8v3H8zM8 13h.1m4 0h.1m4 0h.1M8 17h.1m4 0h.1m4 0h.1',
  arrow: 'M3 12h18m-7-7 7 7-7 7',
  external: 'M5 19 19 5M6 5h13v13',
};
function icon(key) {
  return `<svg class="fleet-icon" viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${icons[key]}"/></svg>`;
}

function statistics(place, latest) {
  const cell = (key, label, value, note = '') => `<div><dt>${icon(key)}${label}</dt><dd>${value}${note}</dd></div>`;
  const change = (key, label, item) => {
    if (!item) return cell(key, label, '—', `<small>${noComparison}</small>`);
    const arrow = item.delta === 0 ? '→' : item.delta > 0 ? '↗' : '↘';
    const pct = item.percent == null ? '— · base zero' : rate(item.percent, true);
    return cell(key, label, signed(item.delta), `<small${item.delta < 0 ? ' class="loss"' : ''}><span aria-hidden="true">${arrow}</span> ${pct}</small>`);
  };
  return `<dl class="market-stats">
    ${cell('car', 'Veículos registrados', count(place.total))}
    ${change('calendar', 'No último mês', latest?.change)}
    ${change('trend', 'Em 12 meses', latest?.annual)}
  </dl>`;
}

function search(country = false) {
  return `<div class="road-search" data-market-search hidden>
    <label class="sr-only" for="localidade">Buscar cidade ou estado</label>
    <div class="road-search-box">${SEARCH_ICON}<input type="search" id="localidade" enterkeyhint="search" aria-controls="destinos" maxlength="100" autocomplete="off" placeholder="Buscar cidade ou estado">${country ? `<button class="submit-place" type="button" aria-label="Buscar localidade"><span>Buscar</span>${next}</button>` : ''}</div>
    <div class="market-results"><p class="road-search-status" role="status"></p><ul class="road-rows" id="destinos"></ul></div>
  </div>`;
}

function nav(place, hasDirectory) {
  const places = place.id === 'BR' ? 'Estados e DF' : place.id === 'DF' ? 'Brasília' : 'Municípios';
  return `<nav class="road-jump" aria-label="Nesta página">
    <a href="#evolucao" aria-current="location">Evolução</a><a href="#tipos">Tipos de veículo</a>
    <a href="#rankings">Marcas e modelos</a>${hasDirectory ? `<a href="#locais">${places}</a>` : ''}
    <a href="#precos">Combustíveis</a><a href="#metodologia">${icon('book')}Fonte e metodologia</a>
  </nav>`;
}

function evolution(place, rows, locale) {
  const date = key => monthText(key, locale);
  const absent = rows.filter(r => r.value == null);
  const limited = rows.length - absent.length < 2;
  const windows = fleetWindows(rows);
  const first = rows.length > 13 ? 13 : rows.length;
  const range = window => window.length ? [window[0], window.at(-1)].map(r => shortMonth(r.key)).join(' a ') : '';
  const option = (n, name, selected) => `<option value="${n}"${selected ? ' selected' : ''}>${name}</option>`;
  const periods = [3, 6, 12].filter(n => n < rows.length).map(n => option(n + 1, 'Últimos ' + n + ' meses', n === 12));
  periods.push(option('all', 'Histórico completo', rows.length < 13));
  const entries = rows.map(({ key, value, change }) => `<tr data-month="${key}"><th scope="row" data-short="${shortMonth(key)}"><span>${upper(date(key))}</span></th>
    <td>${value == null ? 'Sem dados' : count(value)}</td>
    <td>${change ? signed(change.delta) : '—'}</td><td>${change ? rate(change.percent, true) : '—'}</td></tr>`);
  return `<section class="road-section fleet-history" aria-labelledby="evolucao">
    <div class="fleet-head"><div><h2 id="evolucao">Evolução da frota</h2><p>Veículos com placa${place.total >= 1e6 ? ', em milhões' : ''}</p></div>
      <div class="fleet-controls" hidden>
        <div role="group" aria-label="Visualização"><button type="button" aria-pressed="true">${icon('chart')}Gráfico</button><button type="button" aria-pressed="false">${icon('table')}Tabela</button></div>
        <label>${icon('calendar')}<select aria-label="Período">${periods.join('')}</select>${icon('down')}</label>
      </div>
    </div>
    ${limited ? '<p>Há poucos meses disponíveis para mostrar a tendência.</p>' : ''}
    <div class="market-series">${plot(rows.slice(-first))}</div>
    ${windows.filter(w => w.length !== first).map(w => `<template data-window="${w.length}">${plot(w)}</template>`).join('')}
    ${absent.length ? `<p>Meses sem dados: ${absent.map(r => date(r.key)).join(', ')}.</p>` : ''}
    <details class="market-history"${limited ? ' open' : ''}><summary>Ver tabela mês a mês</summary>
      <table class="fleet-data"><caption class="sr-only">Evolução mensal da frota</caption><thead><tr><th>Mês</th><th>Veículos</th><th>No mês</th><th>Variação</th></tr></thead>
      <tbody>${entries.join('')}</tbody></table>
      <p>— indica que não há base de comparação ou que a base percentual é zero.</p>
    </details>
    <div class="fleet-caption"><span>${place.id === 'BR' ? 'Frota nacional' : 'Frota local'} · <span data-range>${range(rows.slice(-first))}</span></span>
      <a href="#metodologia">${icon('info')}Como calculamos</a></div>
  </section>`;
}

function invite() {
  return `<aside class="market-invite">
    <div><div class="fleet-brand"><svg class="fleet-icon" aria-hidden="true" viewBox="0 0 40 28"><path d="M4 24v-4m10 4v-9m10 9V10m10 14V4" fill="none" stroke="currentColor" stroke-width="6.6" stroke-linecap="round"/></svg>Abastevo Mercado <span>PRO</span></div>
      <h2>Em quais cidades a <br>frota <span>cresce mais?</span></h2><p>Compare até cinco cidades no mapa.</p>
      <div class="fleet-trial"><a href="/mercado/pro/">Testar Mercado Pro ${icon('arrow')}</a>
        <span>${icon('check')}<span>10 análises grátis<span class="fleet-full"> por mês<br></span><span class="fleet-short">/mês · </span>Sem cartão</span></span></div>
    </div>
    <img src="/assets/art/mercado-pro-speedometer-1344w.7907e753.webp" alt="" width="1344" height="896" loading="lazy" decoding="async">
  </aside>`;
}

function bar(share) {
  return share == null ? '' : `<meter aria-hidden="true" min="0" max="100" value="${share}"></meter>`;
}

export const vehicleIcons = new Map([
  ['Automóvel', 'car'],
  ['Motocicleta', 'motorcycle'],
  ['Camioneta', 'wagon'],
  ['Motoneta', 'scooter'],
  ['Caminhonete', 'pickup'],
  ['Caminhão', 'truck'],
  ['Reboque', 'trailer'],
  ['Utilitário', 'van'],
  ['Semi-reboque', 'semi-trailer'],
  ['Caminhão-trator', 'tractor-unit'],
  ['Ônibus', 'bus'],
  ['Ciclomotor', 'moped'],
  ['Micro-ônibus', 'minibus'],
  ['Outros', 'other'],
  ['Triciclo', 'tricycle'],
  ['Trator rodas', 'wheel-tractor'],
  ['Side-car', 'sidecar'],
  ['Trator esteira', 'crawler'],
  ['Quadriciclo', 'atv'],
  ['Chassi plataforma', 'chassis'],
  ['Bonde', 'tram'],
]);

function types(place, month) {
  const rows = place.types.map(({ name, count: n }) => {
    const key = /^(Motocicleta|Motoneta|Ciclomotor|Triciclo)/.test(name) ? 'bike' : /^Caminh|reboque/i.test(name) ? 'truck' : 'car';
    const share = place.total ? n / place.total * 100 : null;
    const file = vehicleIcons.get(name);
    const picture = file ? `<img class="type-art" src="/assets/fleet-${file}.svg" alt="" width="24" height="24">` : icon(key);
    return `<tr><th scope="row">${picture}${esc(name)}</th><td>${count(n)}</td><td><span>${bar(share)}${rate(share)}</span></td></tr>`;
  });
  const area = place.id === 'BR' ? 'no Brasil' : 'neste recorte';
  return `<section class="road-section fleet-types" aria-labelledby="tipos">
    <div class="fleet-head"><h2 id="tipos">Frota por tipo de veículo</h2>
      ${rows.length > 5 ? `<button type="button" hidden aria-expanded="false" aria-controls="lista-tipos"><span>Ver todos os tipos</span>${icon('down')}</button>` : ''}</div>
    <table id="lista-tipos" class="fleet-data"><caption class="sr-only">Tipos e participação na frota com placa</caption>
      <thead><tr><th>Tipo</th><th>Veículos ↓</th><th>Participação na frota</th></tr></thead><tbody>${rows.join('')}</tbody></table>
    <p>${icon('info')}Percentuais sobre os ${count(place.total)} veículos com placa ${area} em ${month}.</p>
  </section>`;
}

const brands = new Map([
  ['honda', 'svg'], ['volkswagen', 'png'], ['fiat', 'png'], ['gm', 'svg'], ['ford', 'svg'],
  ['chevrolet', 'png'], ['yamaha', 'png'], ['renault', 'svg'], ['toyota', 'svg'], ['hyundai', 'svg'],
]);

function badge(name) {
  const key = name.trim().toLowerCase();
  const mark = brands.get(key);
  const image = mark ? `<img src="/assets/market-brand-${key}.${mark}" width="44" height="28" alt="" loading="lazy">` : '';
  return `<span class="fleet-badge" aria-hidden="true"><span${mark ? ' hidden' : ''}>${esc(name.slice(0, 1))}</span>${image}</span>`;
}

export function ranking(title, data, total, brand, profiles) {
  const coverage = total && data ? 100 * (total - data.unknown) / total : null;
  const rows = (data?.top ?? []).map(({ name, count: n }, i) => `<tr>
    <th scope="row"><span class="market-rank">${i + 1}</span>${brand ? badge(name) : ''}${profiles?.has(name)
      ? `${modelLink(profiles.get(name))}<span class="sr-only">${esc(name)}</span>` : `<span>${esc(name)}</span>`}</th>
    <td${n === 1 ? ' class="one-vehicle"' : ''}>${count(n)}</td><td>${rate(total ? n / total * 100 : null)}</td></tr>`);
  const heading = profiles ? `<div class="model-head" id="modelos"><h3>${title}</h3><a href="/mercado/modelos/">Ver mais modelos ${next}</a></div>` : `<h3>${title}</h3>`;
  return `<div class="fleet-ranking${profiles ? ' profile-ranking' : ''}">${heading}
    ${rows.length ? `<table class="fleet-data"><caption class="sr-only">${title}</caption>
      <thead><tr><th><span class="market-rank">#</span>${brand ? 'Marca' : 'Modelo'}</th><th>Veículos ↓</th><th>Participação</th></tr></thead>
      <tbody>${rows.join('')}</tbody></table>` : '<p>Sem registros identificados.</p>'}
    <div class="fleet-coverage">Cobertura de identificação <strong>${rate(coverage)}</strong>${bar(coverage)}</div>
  </div>`;
}

function rankings(place, month, profiles) {
  const { brands, models, modelTotal: total } = place;
  const location = place.id === 'BR' ? 'Brasil' : place.id === place.uf ? place.name : place.name + ' (' + place.uf + ')';
  const breakdown = (title, data) => data ? `<p><strong>${title}</strong> · Outros ${count(data.other)} · Não identificados ${count(data.unknown)}</p>` : '';
  return `<section class="road-section fleet-ranks" aria-labelledby="rankings">
    <div class="fleet-head"><div><h2 id="rankings">Marcas e modelos mais registrados</h2>
      <p>RENAVAM · ${upper(month)} · ${total == null ? 'Sem base para esta localidade' : `<strong>${count(total)} veículos</strong> com localidade identificada`}</p></div>
      <button class="fleet-locate" hidden type="button" aria-controls="localidade" aria-label="Alterar localidade, ${esc(location)}">${icon('pin')}${esc(location)}${icon('down')}</button>
    </div>
    <div class="market-rankings">${ranking('Marcas', brands, total, true)}${ranking('Modelos e versões', models, total, false, profiles)}</div>
    <div class="fleet-note">${icon('info')}O ranking utiliza uma base diferente da contagem de veículos com placa.
      <a href="#metodologia">Entenda a diferença ${icon('arrow')}</a></div>
    <details class="fleet-details"><summary>Ver outros registros e critérios de identificação</summary>
      ${breakdown('Marcas', brands)}${breakdown('Modelos', models)}
      <p>O Abastevo identifica as marcas com uma lista de equivalências. GM e Chevrolet permanecem separadas porque o código GM também aparece em outras marcas. Os modelos mantêm as descrições oficiais. “Outros” reúne os identificados fora das dez primeiras posições.</p></details>
  </section>`;
}

function methodology(place, entry, month, modelMonth, market, locale) {
  const city = place.id !== place.uf;
  const country = place.id === 'BR';
  const comparable = place.modelTotal != null && place.total != null && month === modelMonth;
  const difference = comparable ? `As bases são independentes. A fonte não informa a causa da diferença de <strong>${count(Math.abs(place.total - place.modelTotal))} veículos</strong>.`
    : 'As duas bases não têm dados para o mesmo período e localidade. A diferença não está disponível.';
  const sources = (key, title, total, text, url, label) => `<div><h3>${icon(key)}${title}</h3>
    <strong>${count(total)}</strong><p>${text}</p><a href="${esc(url)}">${label}${icon('external')}</a></div>`;
  const stock = `A contagem por município e tipo ${place.unassigned ? `inclui <strong>${count(place.unassigned)} veículos</strong> sem município informado` : 'considera os veículos registrados com placa'}. Entradas, transferências e baixas podem alterar o total.`;
  const model = `${place.modelTotal == null ? 'Sem dados para esta localidade.' : 'O ranking usa os registros do RENAVAM com localidade atribuída.'}
    ${month === modelMonth ? '' : 'Competência de ' + modelMonth + '.'}
    ${place.modelUnassigned ? `<strong>${count(place.modelUnassigned)} registros</strong> sem UF identificada ficam fora do ranking.` : ''}`;
  return `<section class="road-source fleet-source" aria-labelledby="metodologia">
    <h2 id="metodologia">Fonte e metodologia</h2>
    <div class="fleet-dates"><span>${icon('ministry')}<span>Senatran · Ministério dos Transportes · <time datetime="${place.month}">${upper(month)}</time></span></span>
      <span>${icon('calendar')}Atualizado em ${formatDateLong(entry.lastmod, locale)}</span></div>
    <div class="fleet-bases">${sources('car', 'Frota com placa', place.total, stock, place.source, 'Consultar dados da Senatran')}
      ${sources('database', 'Marcas e modelos', place.modelTotal, model, place.modelSource, 'Consultar arquivo do RENAVAM')}</div>
    <p class="fleet-difference">${icon('info')}<span><strong>Por que os totais diferem?</strong> ${difference}</span></p>
    <div class="fleet-method"><div><h3>${icon('calculator')}Como calculamos as variações</h3>
      <p>O Abastevo compara o total do mês com o mês anterior ou com o mesmo mês do ano anterior. Quando o total de referência é zero, a variação percentual fica indisponível.</p></div>
      <div><h3>${icon('book')}Como interpretar os dados</h3>
      <p>A variação mostra a mudança na frota registrada. Ela não mede vendas, novos emplacamentos, circulação, demanda por peças, liquidez ou consumo.</p></div></div>
    <div class="fleet-end"><p>O Abastevo calcula as participações sobre o total da respectiva base.</p>
      ${city ? `<a href="${market.routes[place.uf]}">Frota ${inState(place.uf, locale)}</a>` : ''}
      ${country ? '' : '<a href="/mercado/">Frota no Brasil</a>'}
      <a href="#conteudo">Voltar ao início ↑</a></div>
  </section>`;
}

function directory(place, market) {
  const children = market.children.get(place.id);
  if (!children?.length) return '';
  const country = place.id === 'BR';
  const label = country ? 'Unidades da Federação' : place.id === 'DF' ? 'Localidade do Distrito Federal' : 'Municípios';
  // Compact rows keep even Minas Gerais within the HTML budget. All links
  // stay accessible to a reader with no script or a failed search request.
  const rows = children.map(({ id, name, annual, total, parentShare }) =>
    `<tr><th scope="row"><a href="${market.routes[id]}">${esc(name)}${country ? ` (${id})` : ''}</a></th><td>${count(total)}</td><td>${rate(parentShare)}</td><td>${annual ? rate(annual.percent, true) : "—"}</td></tr>`).join('');
  return section('locais', label, `<div class="road-scroll" role="region" tabindex="0" aria-label="${label}">
    <table class="road-table road-matrix market-list"><caption class="sr-only">Frota e variação por localidade</caption>
    <thead><tr><th scope="col">${country ? 'UF' : 'Localidade'}</th><th scope="col">Veículos</th>
    <th scope="col">${country ? 'Do Brasil' : 'Da UF'}</th><th scope="col">12 meses</th></tr></thead>
    <tbody>${rows}</tbody></table></div>`, { count: count(children.length) });
}

function priceLinks(place, market, locale) {
  const { scope, route } = priceDestination(place, market.prices);
  const label = { city: 'Ver preços de combustíveis em ' + place.name, state: 'Ver preços de combustíveis ' + inState(place.uf, locale),
    country: 'Ver preços de combustíveis no Brasil', search: 'Consultar postos e preços' }[scope];
  return section('precos', 'Preços de combustíveis', `
    <p>${place.id !== place.uf && scope === 'state' ? 'Não há pesquisa municipal neste catálogo de preços. ' : ''}A pesquisa da ANP tem datas e cobertura próprias.</p>
    <a class="road-button"${scope === 'search' ? ` data-prices="${place.id}" data-uf="${place.uf}" data-location="${esc(place.name)}"` : ''} href="${route}">${esc(label)}</a>
    <ul class="road-links"><li><a href="/consumo-de-carros/">Consumo de carros no Inmetro</a></li><li><a href="/revendas/">Simular gastos com um veículo</a></li></ul>`);
}

export function renderMarket(site, entry, origin, locale) {
  if (entry.kind === 'model') return renderModel(site, entry, origin, locale, brands);
  const { market } = site;
  const { place, route, title, headline, description } = entry;
  const country = place.id === 'BR';
  const city = place.id !== place.uf;
  const crumbs = [homeCrumb(locale), { name: 'Mercado', route: '/mercado/' }];
  if (!country) crumbs.push({ name: stateName(place.uf), route: market.routes[place.uf] });
  if (city) crumbs.push({ name: place.name, route });
  const url = origin + route;
  const graph = [
    { '@type': 'WebPage', '@id': url, url, name: headline, description, inLanguage: locale.htmlLang,
      dateModified: entry.lastmod, publisher: publisherNode(origin, locale), citation: [place.source, place.modelSource] },
    breadcrumbNode(crumbs, origin, url),
  ];
  const rows = fleetMonths(place.history);
  const modelMonth = monthText(place.modelMonth || place.month, locale);
  const share = city ? (place.uf === 'DF' ? 'do DF' : 'estadual') : 'nacional';
  const trail = breadcrumbNav(crumbs, locale);
  const regional = !country && market.regions?.has(place.uf)
    ? regionalPage(market, place, locale, headline, rate, search(true), statistics(place, rows.at(-1))) : null;
  const full = country || regional;
  const main = `${full ? routeBar(trail) : trail}
    <article class="road-doc market">
      ${regional ? regional.opening + countryNav(icon('book'), place.uf) : country ? countryOpening(upper(market.month),search(true),statistics(place,rows.at(-1))) + countryNav(icon('book')) : `<header class="road-head">
        <div><h1>${esc(headline)}</h1><p>${icon('calendar')}${upper(market.month)} · Senatran${country ? '' : ` · ${rate(place.parentShare)} da frota ${share}`}</p></div>
        ${search()}
      </header>
      ${nav(place, market.children.get(place.id)?.length)}
      ${statistics(place, rows.at(-1))}`}
      ${evolution(place, rows, locale)}
      ${invite()}
      ${types(place, market.month)}
      ${rankings(place, modelMonth, market.models)}
      ${country ? stateTable(market,rate) : regional?.directory ?? directory(place, market)}
      ${country ? countryPrices() : priceLinks(place, market, locale)}
      ${methodology(place, entry, market.month, modelMonth, market, locale)}
    </article>`;
  return documentHtml({
    head: headHtml({ origin, route, title, description, imageAlt: 'Abastevo Mercado · Frota de veículos no Brasil',
      jsonLd: { '@context': 'https://schema.org', '@graph': graph }, locale,
      scripts: ['/assets/market.js', ...(full ? ['/assets/market-country.js'] : []), ...(regional ? ['/assets/market-region.js'] : [])],
      styles: ['/assets/roads.css', '/assets/market.css', '/assets/market-tables.css',
        ...(full ? ['/assets/market-country.css'] : []), ...(regional ? ['/assets/market-region.css'] : []), ...(market.models ? ['/assets/market-models.css'] : [])] }),
    bodyClass: 'landing-home learning-page road-page fleet-page' + (full ? ' market-review' : '') + (regional ? ' region-page' : ''),
    portalNav: full ? hub : '', main, locale,
  });
}
