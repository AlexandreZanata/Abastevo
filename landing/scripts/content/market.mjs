// Portuguese-only fleet pages. The series, ranks and source controls are
// server-rendered. The optional client module only searches destinations.
import { escapeHtml as esc } from './markdown.mjs';
import { breadcrumbNav, breadcrumbNode, documentHtml, formatDateLong, headHtml, homeCrumb, publisherNode } from './layouts.mjs';
import { SEARCH_ICON, section, table } from './roads.mjs';
import { inState, stateName } from './road-routes.mjs';
import { priceDestination } from './market-data.mjs';

const integer = new Intl.NumberFormat('pt-BR');
const decimal = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 2 });
const count = (value) => integer.format(value);
const signed = (value) => (value > 0 ? '+' : value < 0 ? '−' : '') + count(Math.abs(value));
const monthText = (key, locale) => locale.messages.months[Number(key.slice(5)) - 1] + ' de ' + key.slice(0, 4);
const noComparison = 'Sem dados para comparação';

export function percent(value, sign = false) {
  if (value === null) return '—';
  const prefix = value < 0 ? '−' : value > 0 && sign ? '+' : '';
  return prefix + (value && Math.abs(value) < 0.005 ? '&lt;0,01' : decimal.format(Math.abs(value))) + '%';
}

function statistics(place, month) {
  const cell = (label, value, note = '') => `<div><dt>${label}</dt><dd>${value}${note ? `<small>${note}</small>` : ''}</dd></div>`;
  const change = (label, item) => cell(label, item ? signed(item.delta) : '—',
    !item ? noComparison : item.percent === null ? 'Base zero · sem percentual' : percent(item.percent, true));
  return `<dl class="road-stats market-stats">
    ${cell('veículos registrados', count(place.total), month)}
    ${change('no último mês', place.monthly)}
    ${change('em 12 meses', place.annual)}
    ${place.id === 'BR' ? '' : cell(place.id === place.uf ? 'da frota nacional' : place.uf === 'DF' ? 'da frota do DF' : 'da frota estadual', percent(place.parentShare), place.id === place.uf ? 'Brasil' : esc(stateName(place.uf)))}
  </dl>`;
}

function search() {
  return `<div class="road-search" data-market-search hidden>
    <label for="localidade">Buscar cidade ou estado</label>
    <div class="road-search-box">${SEARCH_ICON}<input type="search" id="localidade" enterkeyhint="search" aria-controls="destinos" maxlength="100" autocomplete="off" placeholder="Ex. Sorriso, MT ou São Paulo"></div>
    <p class="road-search-status" role="status"></p>
    <ul class="road-rows" id="destinos"></ul>
  </div>`;
}

export function historyChart(history) {
  const months = Object.keys(history).sort();
  const values = months.map(m => history[m]);
  const known = values.filter(n => n !== null);
  if (!known.length) return '';
  const label = (m) => 'jan fev mar abr mai jun jul ago set out nov dez'.split(' ')[Number(m.slice(-2)) - 1] + '/' + m.slice(2,4);
  const low = Math.min(...known);
  const high = Math.max(...known);
  const rough = Math.max(1, (high - low) / 4);
  const unit = Math.max(1, 10 ** (Math.floor(Math.log10(rough)) - 1));
  const base = Math.max(0, Math.floor(low / unit) * unit - (low === high ? 2 : 0) * unit);
  const step = Math.max(1, Math.ceil((high - base) / (4 * unit))) * unit;
  const segments = [[]];
  const choices = [];
  for (const [i, n] of values.entries()) {
    if (n === null) { segments.push([]); continue; }
    const x = Math.round(1000 * i / Math.max(1, values.length - 1));
    const y = 210 - Math.round(50 * (n - base) / step);
    segments.at(-1).push([x, y]);
    choices.push(`<option value="${x}"${i === values.length - 1 ? ' selected' : ''}>${label(months[i])} · ${count(n)} veículos</option>`);
  }
  const curve = segments.map(points => points.length > 1
    ? `<polygon points="${points[0][0]},210 ${points.join(' ')} ${points.at(-1)[0]},210" fill="currentColor" opacity=".09"/>
      <polyline points="${points.join(' ')}" fill="none" stroke="currentColor" stroke-width="3" stroke-linejoin="round" vector-effect="non-scaling-stroke"/>` : '').join('');
  const markers = segments.flat().map(([x, y]) => `<circle cx="${x}" cy="${y}" r="4"/>`).join('');
  const ticks = [4,3,2,1,0].map(n => `<span>${count(base + n * step)}</span>`).join('');
  const labels = Array.from(new Set([0, ...[.25,.5,.75].map(p => Math.round((months.length-1)*p)), months.length-1]));
  return `<div class="market-series" data-fleet-chart>
    <div class="market-readout"><strong>Veículos com placa</strong><select aria-label="Consultar mês no gráfico" hidden>${choices.join('')}</select></div>
    <div class="market-plot" aria-hidden="true"><div>${ticks}</div>
      <svg viewBox="0 0 1000 220" preserveAspectRatio="none" focusable="false">
        <path d="M0 10H1000 M0 60H1000 M0 110H1000 M0 160H1000 M0 210H1000" fill="none" stroke="var(--line)" vector-effect="non-scaling-stroke"/>
        ${curve}<line x1="1000" x2="1000" y1="10" y2="210" stroke="currentColor" stroke-dasharray="5 4"/>${markers}
      </svg>
      <div class="market-axis">${labels.map(i => `<span>${label(months[i])}</span>`).join('')}</div></div>
  </div>`;
}

function evolution({ history }, locale) {
  const months = Object.keys(history).sort();
  const date = (month) => monthText(month, locale);
  const absent = months.filter((key) => history[key] === null);
  const limited = months.length - absent.length < 2;
  const rows = months.map((key) => [date(key), history[key] === null ? 'Sem dados' : count(history[key])]);
  return section('evolucao', 'Evolução da frota', `
    ${limited ? '<p>Há poucos meses disponíveis para mostrar a tendência.</p>' : historyChart(history)}
    ${absent.length ? `<p>Meses sem dados: ${absent.map(date).join(', ')}.</p>` : ''}
    <details class="market-history"${limited ? ' open' : ''}><summary>Ver tabela mês a mês</summary>
      ${table({ caption: 'Evolução mensal da frota', columns: ['Mês', 'Veículos registrados'], rows })}
    </details>`);
}

function types({ types }) {
  return section('tipos', 'Frota por tipo de veículo', table({
    columns: ['Tipo', 'Veículos', 'Participação'], caption: 'Tipos e participação na frota com placa',
    rows: types.map(({ name, count: n, percent: share }) => [esc(name), count(n),
      `<span class="market-share">${percent(share)} <meter aria-hidden="true" min="0" max="100" value="${share ?? 0}"></meter></span>`]),
  }));
}

function ranking(title, data, total) {
  const coverage = total ? percent((total - data.unknown) / total * 100) : '—';
  const rows = data.top.map(({ name, count: n, percent: share }, i) => [
    `<span class="market-rank">${i + 1}.</span> ${esc(name)}`, count(n), percent(share),
  ]);
  return `<div><h3>${title}</h3>
    ${rows.length ? table({ caption: title, columns: ['Posição e nome', 'Veículos', 'Participação'], rows }) : '<p>Sem registros identificados.</p>'}
    <p class="road-fine">Cobertura de identificação: ${coverage}.<br>Outros: ${count(data.other)} · Não identificado: ${count(data.unknown)}.</p></div>`;
}

function rankings(place, month) {
  const delta = place.modelTotal - place.total;
  return section('rankings', 'Marcas e modelos mais registrados', `
    <p>Em ${month}, a base do RENAVAM tinha <strong>${count(place.modelTotal)} veículos</strong> com localidade atribuída neste recorte.
    ${delta ? `A diferença em relação à frota com placa é de ${signed(delta)} veículos. As duas tabelas usam o total do RENAVAM.` : 'Esse total é a base das duas tabelas.'}
    ${place.modelUnassigned ? `Ficam fora dos rankings ${count(place.modelUnassigned)} registros sem UF identificada.` : ''}</p>
    <div class="market-rankings">${ranking('Marcas', place.brands, place.modelTotal)}${ranking('Modelos e versões', place.models, place.modelTotal)}</div>
    <p class="road-fine">O Abastevo identifica parte das marcas com uma lista de equivalências. GM e Chevrolet permanecem separadas porque o código GM também aparece em outras marcas. Os modelos mantêm a descrição de marca e versão da Senatran. “Outros” reúne os identificados fora das dez primeiras posições.</p>`);
}

function directory(place, market) {
  const children = market.children.get(place.id);
  if (!children?.length) return '';
  const country = place.id === 'BR';
  const label = country ? 'Unidades da Federação' : place.id === 'DF' ? 'Localidade do Distrito Federal' : 'Municípios';
  // Compact rows keep even Minas Gerais within the HTML budget. All links
  // stay accessible to a reader with no script or a failed search request.
  const rows = children.map(({ id, name, annual, total, parentShare }) =>
    `<tr><th scope="row"><a href="${market.routes[id]}">${esc(name)}${country ? ` (${id})` : ''}</a></th><td>${count(total)}</td><td>${percent(parentShare)}</td><td>${annual ? percent(annual.percent, true) : noComparison}</td></tr>`).join('');
  return section('locais', label, `<div class="road-scroll" role="region" tabindex="0" aria-label="${label}">
    <table class="road-table road-matrix market-list"><caption class="sr-only">Frota e variação por localidade</caption>
    <thead><tr><th scope="col">${country ? 'UF' : 'Localidade'}</th><th scope="col">Veículos</th>
    <th scope="col">${country ? 'Do Brasil' : 'Da UF'}</th><th scope="col">Em 12 meses</th></tr></thead>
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
  const { market } = site;
  const { place, route, title, headline, description } = entry;
  const country = place.id === 'BR';
  const city = place.id !== place.uf;
  const crumbs = [homeCrumb(locale), { name: country ? 'Mercado' : 'Mercado · Brasil', route: '/mercado/' }];
  if (!country) crumbs.push({ name: stateName(place.uf), route: market.routes[place.uf] });
  if (city) crumbs.push({ name: place.name, route });
  const url = origin + route;
  const graph = [
    { '@type': 'WebPage', '@id': url, url, name: headline, description, inLanguage: locale.htmlLang,
      dateModified: entry.lastmod, publisher: publisherNode(origin, locale), citation: [place.source, place.modelSource] },
    breadcrumbNode(crumbs, origin, url),
  ];
  const summary = country ? 'Encontre sua cidade e veja os tipos, marcas e modelos mais registrados segundo a Senatran.'
    : `Acompanhe a frota registrada ${city ? 'em ' + esc(place.name) : inState(place.uf, locale)} e veja quais veículos são mais comuns.`;
  const main = `${breadcrumbNav(crumbs, locale)}
    <article class="road-doc market">
      <header class="road-head"><h1>${esc(headline)}</h1><p>${summary}</p></header>
      ${statistics(place, market.month)}${search()}
      <nav class="road-jump" aria-label="Nesta página"><ul>
        ${city ? '' : `<li><a href="#locais">${country ? 'Estados e DF' : place.uf === 'DF' ? 'Brasília' : 'Municípios'}</a></li>`}
        <li><a href="#evolucao">Evolução</a></li><li><a href="#tipos">Tipos</a></li>
        <li><a href="#rankings">Marcas e modelos</a></li><li><a href="#precos">Combustíveis</a></li></ul></nav>
      ${evolution(place, locale)}
      <aside class="market-invite"><div><strong>Em quais cidades a frota cresce mais?</strong><p>Explore o mapa e compare até cinco cidades. São 10 análises grátis por mês, sem cartão.</p></div>
        <a href="/mercado/pro/">Testar Mercado Pro <span aria-hidden="true">→</span></a></aside>
      ${types(place)}
      ${rankings(place, market.month)}
      ${priceLinks(place, market, locale)}
      ${directory(place, market)}
      <section class="road-source">
        <h2>Fonte e metodologia</h2>
        <p>Dados da Senatran / Ministério dos Transportes · ${market.month} · Atualização em ${formatDateLong(entry.lastmod, locale)}.</p>
        <p>A <a href="${esc(place.source)}">frota por município e tipo</a> conta veículos registrados com placa. Entradas, transferências e baixas podem alterar o total.
        ${place.unassigned ? `Inclui ${count(place.unassigned)} veículos sem município informado.` : ''}
        A variação não mede vendas, novos emplacamentos, circulação, demanda por peças, liquidez ou consumo.</p>
        <p>O <a href="${esc(place.modelSource)}">arquivo de marca e modelo do RENAVAM</a> é uma distribuição independente. A fonte não explica a diferença entre as duas contagens. Os percentuais e as variações são cálculos do Abastevo. Cada comparação usa o mês correspondente. Uma base zero não permite calcular a variação percentual.</p>
        <ul class="road-links">${city ? `<li><a href="${market.routes[place.uf]}">Frota ${inState(place.uf, locale)}</a></li>` : ''}
          ${country ? '' : '<li><a href="/mercado/">Frota no Brasil</a></li>'}</ul>
      </section>
    </article>`;
  return documentHtml({
    head: headHtml({ origin, route, title, description, imageAlt: 'Abastevo Mercado · Frota de veículos no Brasil',
      jsonLd: { '@context': 'https://schema.org', '@graph': graph }, locale,
      scripts: ['/assets/market.js'], styles: ['/assets/roads.css', '/assets/market.css'] }),
    bodyClass: 'landing-home learning-page road-page', main, locale,
  });
}
