import { escapeHtml as esc } from './markdown.mjs';
import { breadcrumbNav, breadcrumbNode, documentHtml, headHtml, homeCrumb, publisherNode } from './layouts.mjs';
import { inState } from './road-routes.mjs';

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
    files[uf] = add('market-geo-' + uf + '.json', JSON.stringify({uf,month:market.meta.month,box,paths,rows}));
  }
  add('market-cities.json', JSON.stringify(Object.values(places).filter(p => p.id !== p.uf).map(p => [p.id,p.name,p.uf])));
  const sample = {
    month: market.meta.month, files,
    cities: ['5107925','5107909','5105259'].map(id => places[id]),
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
  const main = `${breadcrumbNav(crumbs, locale)}
    <article class="road-doc mpro">
      <header class="mp-hero"><div>
        <span class="mp-brand">Abastevo Mercado <b>Pro</b></span>
        <h1>Onde a frota mais cresce?</h1>
        <p>Veja o tamanho e o crescimento da frota por região. Compare o perfil dos veículos em até cinco cidades.</p>
        <div class="mp-start"><a href="#conta" class="mp-action">Testar grátis <span aria-hidden="true">↓</span></a>
          <span>10 análises por mês<br>Sem cartão</span></div>
      </div></header>
      <noscript>Ative o JavaScript para usar o mapa e a comparação. <a href="/mercado/">Consulte a frota pública.</a></noscript>
      <section class="mp-tool" aria-label="Análises de frota" hidden>
        <div class="mp-tabs">
          <button type="button" aria-pressed="true" aria-controls="mapa">Mapa de oportunidades</button>
          <button type="button" aria-pressed="false" aria-controls="comparacao">Comparar cidades</button>
        </div>
        <div class="mp-caption"><span data-scope aria-live="polite">Mapa gratuito · Mato Grosso</span><span>Senatran · ${market.month}</span></div>
        <section id="mapa">
          <form class="mp-filters">
            <label>Região<select name="uf"><option value="BR" data-area="no Brasil">Brasil por UF</option>${states}</select></label>
            <label>Tipo de veículo<select name="type"><option value="">Todos os veículos</option>${types}</select></label>
            <button type="submit" class="mp-action">Ver ranking</button>
          </form>
          <div class="mp-controls"><h2 data-title>Frota em Mato Grosso</h2>
            <label>Ordenar por<select id="metric"><option value="count">Volume da frota</option><option value="delta">Variação em 12 meses</option>
              <option value="growth">Crescimento em %</option><option value="share">Participação no total local</option></select></label>
          </div>
          <div class="mp-grid">
            <div>
              <div class="mp-geo">
                <svg id="regions" role="img" aria-label="Mapa de frota por região. Os mesmos dados estão na lista ao lado."></svg>
                <div class="mp-zoom"><button type="button" aria-label="Ampliar mapa">+</button><button type="button" aria-label="Reduzir mapa">−</button><button type="button">Repor</button></div>
              </div>
              <div class="mp-scale"></div>
              <div class="mp-detail" aria-live="polite"></div>
            </div>
            <div class="mp-side">
              <label>Filtrar lista<input type="search" maxlength="100" placeholder="Digite uma localidade" autocomplete="off"></label>
              <div class="mp-list" role="group" aria-label="Localidades ordenadas"></div>
            </div>
          </div>
          <p class="mp-note">As cores dividem as localidades em até cinco faixas, da menor à maior medida. Cinza indica ausência de base comparável. Malha Municipal Digital 2025 do <a href="https://biblioteca.ibge.gov.br/visualizacao/livros/liv102268.pdf">IBGE</a>, simplificada pelo Abastevo para visualização (<a href="https://creativecommons.org/licenses/by/4.0/">CC BY 4.0</a>).</p>
        </section>
        <section id="comparacao" hidden>
          <form><label>Escolha de duas a cinco cidades<input type="search" autocomplete="off" maxlength="100" placeholder="Buscar cidade ou UF"></label>
            <div class="mp-matches"></div><div class="mp-chips"></div>
            <button type="submit" class="mp-action">Comparar cidades</button>
          </form>
          <div class="mp-comparison"></div>
        </section>
        <p class="mp-feedback" role="status"></p>
        <p class="mp-note">Explore a frota total de qualquer região gratuitamente. No plano grátis, cada análise por tipo de veículo ou comparação personalizada usa uma das 10 consultas do mês. Repetir a consulta é grátis.</p>
      </section>
      <div id="conta"></div>
      <section class="road-source"><h2>Como ler os dados</h2>
        <p>O mapa considera veículos registrados com placa. A participação mostra a parcela do tipo escolhido na frota de cada localidade. A variação compara o mesmo mês em dois anos. A frota pode mudar por transferências e baixas e não mede vendas ou circulação.</p>
        <p>Os rankings de marcas e modelos usam a base de marca e modelo do RENAVAM, com contagem própria. <a href="/mercado/">Ver fontes, metodologia e frota por cidade</a>.</p>
      </section>
    </article>`;
  return documentHtml({
    head: headHtml({ origin, route, title, description, imageAlt: 'Abastevo Mercado · Frota de veículos no Brasil',
      jsonLd: { '@context': 'https://schema.org', '@graph': graph }, locale,
      scripts: ['/assets/market-pro.js'], styles: ['/assets/roads.css', '/assets/market.css', '/assets/market-pro.css', '/assets/market-account.css'] }),
    bodyClass: 'landing-home learning-page road-page', main, locale,
  });
}
