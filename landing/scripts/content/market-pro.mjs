import { escapeHtml as esc } from './markdown.mjs';
import { breadcrumbNav, breadcrumbNode, documentHtml, headHtml, homeCrumb, publisherNode } from './layouts.mjs';
import { hub, routeBar, next, pathIcon, down, calendar } from './market-country.mjs';
import { inState } from './road-routes.mjs';

const examples = ['5107925','5107909','5105259'];

function exampleTag(city) {
  const change = city.annual?.percent;
  const value = change == null ? '—' : change.toLocaleString('pt-BR', {
    minimumFractionDigits:2, maximumFractionDigits:2, signDisplay:'exceptZero',
  }) + '%';
  const icon = !change ? '' : pathIcon(change > 0 ? 'M5 19 19 5M5 5h14v14' : 'M5 5 19 19M5 19h14V5');
  const name = esc(city.name);
  return `<a class="town-tag" data-example="${city.id}" href="#mapa" aria-label="Ver ${name} no mapa, variação de ${value} em 12 meses"><span>${name}</span><b${change < 0 ? ' class="fall"' : ''}>${icon}${value}</b></a>`;
}

export function addProAssets(market, load, add) {
  const { children, places } = market;
  const files = {};
  for (const [uf, areas] of children) {
    const source = load(uf);
    const { box, paths } = JSON.parse(source);
    if (box.length !== 4 || !box.every(Number.isSafeInteger) || box[2] <= 0 || box[3] <= 0 ||
        areas.length !== Object.keys(paths).length || areas.some(p => !/^M[0-9,MZ ]+Z$/.test(paths[p.id] || ''))) {
      throw new Error('Invalid thematic mesh for ' + uf);
    }
    // Geometry and public totals change together. Never bake segmented analyses
    // into the download or fetch thousands of individual place pages.
    const rows = areas.map(({id,name,total,annual}) => ({
      id, name, count:total, total, previous:annual ? total - annual.delta : null,
    }));
    files[uf] = add('market-geo-' + uf + '.json', JSON.stringify({
      uf, month:market.meta.month, box, paths, rows, regionTotal:places[uf].total,
      routes:Object.fromEntries(areas.map(p => [p.id,market.routes[p.id]])),
    }));
  }
  add('market-cities.json', JSON.stringify(Object.values(places).filter(p => p.id !== p.uf).map(p => [p.id,p.name,p.uf])));
  const sample = {
    month: market.meta.month, files,
    cities: examples.map(id => places[id]),
  };
  add('market-example.json', JSON.stringify(sample));
}

export function renderMarketPro({market}, entry, origin, locale) {
  const { route, title, description } = entry;
  const crumbs = [homeCrumb(locale), { name: 'Mercado', route: '/mercado/' }, { name: 'Mercado Pro', route }];
  const url = origin + route;
  const graph = [
    { '@type': 'WebPage', '@id': url, url, name: title, description, inLanguage: locale.htmlLang,
      dateModified: entry.lastmod, publisher: publisherNode(origin, locale) },
    breadcrumbNode(crumbs, origin, url),
  ];
  const states = market.children.get('BR').map(({id,name}) => `<option value="${id}" data-area="${esc(inState(id,locale))}"${id === 'MT' ? ' selected' : ''}>${esc(name)} (${id})</option>`).join('');
  const types = market.places.BR.types.map(t => `<option>${esc(t.name)}</option>`).join('');
  const period = market.month[0].toUpperCase() + market.month.slice(1);
  const [sorriso, sinop, lucas] = examples.map(id => market.places[id]);
  const tags = [sinop, sorriso, lucas].map(exampleTag).join('');
  const main = `${routeBar(breadcrumbNav(crumbs, locale))}
    <article class="road-doc mpro">
    <header class="mp-hero">
     <div class="mp-intro">
      <div class="mp-brand"><svg viewBox="0 0 24 24" width="24" height="24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="3.6" stroke-linecap="round"><path d="M3 20v-2m6 2v-7m6 7V9m6 11V3"/></svg> Abastevo Mercado <b>PRO</b></div>
      <h1>Onde a frota <span>mais cresce?</span></h1>
      <p>Explore o mapa e compare a frota de até cinco cidades por tipo de veículo, marca e modelo.</p>
      <div class="mp-start">
       <a class="mp-action" href="#conta">Testar grátis <svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h17m-7-7 7 7-7 7"/></svg></a>
       <span><svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12A10 10 0 1 1 2 12a10 10 0 1 1 20 0ZM7.5 12l3.2 3.2 6-6.4"/></svg><span class="terms">10 análises por mês<span class="divider"> · </span><span class="no-card">Sem cartão</span></span></span>
      </div>
     </div>
     <figure class="mp-example">
      <div class="sample-scene"><img src="/assets/market-mt.svg" alt="Mapa de Mato Grosso" width="580" height="334" fetchpriority="high">${tags}</div>
      <figcaption>Crescimento em 12 meses · Mato Grosso</figcaption>
     </figure>
    </header>
    <noscript><p>Ative o JavaScript para explorar o mapa ou <a href="/mercado/">consulte a frota pública</a>.</p></noscript>
    <section class="mp-tool" data-visuals="/assets/market-visuals.json" aria-label="Análises de frota" hidden>
     <div class="tabs-line">
      <div class="mp-tabs">
       <button type="button" aria-pressed="true" aria-controls="mapa" aria-label="Mapa de oportunidades"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="m3 5 6-2 6 2 6-2v16l-6 2-6-2-6 2zM9 3v16m6-14v16"/></svg><span>Mapa<span class="long"> de oportunidades</span></span></button>
       <button type="button" aria-pressed="false" aria-controls="comparacao"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M4 19v-6m5 6V5m6 14V9m5 10V3M2 22h20"/></svg>Comparar cidades</button>
      </div>
      <a href="#metodologia" class="help" aria-label="Fonte e metodologia"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M2 4c4-1 7-.6 10 1.5C15 3.4 18 3 22 4v16c-4-1-7-.6-10 1.5C9 19.4 6 19 2 20ZM12 5.5v16"/></svg> <span>Fonte e metodologia</span></a>
     </div>
     <div class="mp-caption"><span data-scope aria-live="polite">Mapa gratuito · Mato Grosso (MT)</span></div>
     <section id="mapa">
      <form class="mp-filters">
       <label>Região<span class="choice"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M20 10c0 5.3-8 12-8 12S4 15.3 4 10a8 8 0 1 1 16 0ZM15 10a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z"/></svg><select name="uf"><option value="BR" data-area="no Brasil">Brasil por UF</option>${states}</select><svg width="17" height="17" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg></span></label>
       <label>Tipo de veículo<span class="choice"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M3 11l2-6h14l2 6v8h-3v-2H6v2H3v-8Zm0 0h18M6.5 14h1m9 0h1"/></svg><select name="type"><option value="">Todos os veículos</option>${types}</select><svg width="17" height="17" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg></span></label>
       <label>Ordenar por<span class="choice"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M7 20V4L3 8m4-4 4 4m6-4v16l-4-4m4 4 4-4"/></svg><select id="metric"><option value="count">Volume da frota</option><option value="delta">Variação em 12 meses</option>
    <option value="growth">Crescimento em %</option><option value="share">Participação no total local</option></select><svg width="17" height="17" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg></span></label>
       <button class="mp-action" type="submit">Ver ranking</button>
      </form>
      <p class="segment-note" hidden></p>
      <div class="mp-map-head"><h2 data-title>Frota em Mato Grosso</h2><span class="count"></span><span class="period">${calendar} Senatran <i></i> ${period}</span></div>
      <div class="mp-grid">
       <div class="mp-atlas">
        <div class="mp-geo">
         <svg aria-label="Mapa de frota por região. Os mesmos dados estão na lista ao lado." id="regions" role="img"></svg>
         <div class="mp-zoom"><button type="button" aria-label="Ampliar mapa"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M4 12h16M12 4v16"/></svg></button><button type="button" aria-label="Reduzir mapa"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M4 12h16"/></svg></button><button type="button" aria-label="Repor mapa"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M3 9a9 9 0 1 1 .1 6M3 3v6h6"/></svg></button></div>
         <div class="geo-label" hidden></div>
         <div class="mp-scale"></div>
        </div>
        <div class="mp-detail" aria-live="polite"></div>
       </div>
       <div class="mp-side">
        <label class="search-field"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M17 10A7 7 0 1 1 3 10a7 7 0 1 1 14 0ZM15 15l6 6"/></svg><input type="search" maxlength="100" placeholder="Buscar município" aria-label="Filtrar lista" autocomplete="off"></label>
        <div class="mp-table">
         <div class="rank-head" aria-hidden="true"><span>#</span><span>Município</span><span>Veículos</span></div>
         <div class="mp-list" role="group" aria-label="Localidades ordenadas"></div>
        </div>
       </div>
      </div>
     </section>
     <section id="comparacao" hidden>
      <div class="compare-header"><h2>Compare de duas a cinco cidades</h2><span class="period">${calendar} Senatran <i></i> ${period}</span></div>
      <form>
       <div class="town-field"><label class="search-field"><svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M17 10A7 7 0 1 1 3 10a7 7 0 1 1 14 0ZM15 15l6 6"/></svg><input aria-label="Buscar cidade ou UF" type="search" autocomplete="off" maxlength="100" placeholder="Buscar cidade ou UF"></label>
        <div class="mp-matches" role="group" aria-label="Cidades encontradas"></div></div>
       <div class="mp-chips"></div>
       <button type="submit" class="mp-action">Comparar cidades</button>
      </form>
      <p class="compare-note" role="status"></p><div class="mp-comparison"></div>
     </section>
     <p class="mp-feedback" role="status"></p>
     <div class="mp-explanation"><svg width="18" height="18" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M22 12A10 10 0 1 1 2 12a10 10 0 1 1 20 0ZM12 11v5m0-9v.25"/></svg><p>O mapa da frota total e o exemplo com três cidades são gratuitos. Com uma conta grátis, cada análise por tipo de veículo ou comparação personalizada usa uma das 10 análises do mês. Repetir a mesma consulta no mês é grátis.</p></div>
    </section>
    <div id="conta"></div>
    <section class="road-source" id="metodologia">
     <h2>Fonte e metodologia</h2>
     <p class="origin">Senatran / Ministério dos Transportes · ${period}</p>
     <div class="method-grid">
      <div><h3>Como ler os dados</h3>
       <p>A frota inclui veículos registrados com placa. A variação compara o mesmo mês em dois anos. Transferências e baixas podem alterar o total, que não mede vendas nem circulação.</p>
       <p>Os rankings de marcas e modelos usam a base do RENAVAM, com contagem própria. <a href="/mercado/#metodologia">Ver metodologia do Mercado <svg width="20" height="20" viewBox="0 0 24 24" fill="none" aria-hidden="true" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round"><path d="M3 12h17m-7-7 7 7-7 7"/></svg></a></p></div>
      <div><h3>Como ler o mapa</h3>
       <p>A participação indica a parcela do tipo de veículo na frota local. As cores mostram até cinco faixas, da menor à maior medida. O cinza indica falta de base comparável.</p>
       <p>Malha Municipal Digital 2025 do <a href="https://biblioteca.ibge.gov.br/visualizacao/livros/liv102268.pdf">IBGE</a>, simplificada pelo Abastevo para visualização (<a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>).</p></div>
     </div>
    </section></article>`;
  return documentHtml({
    head: headHtml({ origin, route, title, description, imageAlt: 'Abastevo Mercado · Frota de veículos no Brasil',
      jsonLd: { '@context': 'https://schema.org', '@graph': graph }, locale,
      scripts: ['/assets/market-pro.js', '/assets/market-country.js'], styles: ['/assets/roads.css', '/assets/market.css', '/assets/market-pro.css', '/assets/market-account.css',
        '/assets/market-country.css', '/assets/market-explorer.css'] }),
    bodyClass: 'landing-home learning-page road-page market-review pro-page', portalNav: hub, main, locale,
  });
}
