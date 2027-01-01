import { escapeHtml as esc } from './markdown.mjs';
import { breadcrumbNav, breadcrumbNode, documentHtml, headHtml, homeCrumb, publisherNode } from './layouts.mjs';
import { hub, flag, routeBar, calendar, down, next, pathIcon } from './market-country.mjs';

const catalog = '/mercado/modelos/';
const count = n => n.toLocaleString('pt-BR');
const share = (n, total) => n * 100 / total < 0.005 ? '&lt;0,01%' :
  (n * 100 / total).toLocaleString('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 }) + '%';
const heading = month => `<span class="period">${calendar} RENAVAM <i></i> ${esc(month[0].toUpperCase()+month.slice(1))}</span>`;
const photo = p => p.art ? `<img src="${p.art[320]}" width="320" height="200" alt="" loading="lazy">` : '';
const card = p => `<a class="vehicle-card" href="${p.route}" data-brand="${esc(p.maker)}" data-filter="${esc(p.name)}">${photo(p)}<div><span>${esc(p.maker)}</span><strong>${esc(p.title)}</strong><span>${count(p.total)} veículos</span></div></a>`;
export function modelLink(p) {
  return `<a class="model-link" data-model="${esc(p.name)}" href="${p.route}" aria-label="${esc(p.full)} · Frota no Brasil">
    ${photo(p)}<span>${esc(p.title)}<small>${esc(p.maker)}</small></span><i class="model-next" aria-hidden="true"></i></a>`;
}

function directory(market, list) {
  const options = [...new Set(list.map(p => p.maker))].sort((a,b) => a.localeCompare(b, 'pt-BR')).map(b => `<option>${esc(b)}</option>`);
  return `<article class="model-index"><header>${heading(market.month)}<h1>Modelos e versões</h1>
    <p>Consulte a frota registrada no Brasil para cada versão disponível nesta seleção.</p></header>
    <div class="catalog-controls" hidden><label>${pathIcon('M17 10.5A6.5 6.5 0 1 1 4 10.5a6.5 6.5 0 0 1 13 0ZM16 16l5 5')}<input type="search" id="model-find" autocomplete="off" aria-label="Buscar marca, modelo ou versão" placeholder="Buscar marca, modelo ou versão"></label>
    <label><select id="model-brand" aria-label="Filtrar por marca"><option value="">Todas as marcas</option>${options.join('')}</select>${down}</label></div>
    <div class="catalog-total"><span role="status" id="catalog-counter">${list.length} modelos e versões</span><a href="/mercado/#modelos">Ranking nacional ${next}</a></div>
    <div class="vehicle-grid">${list.map(card).join('')}</div><button type="button" class="more-models" hidden>Ver mais modelos ${down}</button></article>`;
}

function illustration(p) {
  if (!p.art) return '';
  const name = esc(p.full);
  return `<figure class="vehicle-frame"><a class="open-image" aria-label="Ampliar imagem de ${name}" href="${p.art[1280]}">
    <img src="${p.art[640]}" srcset="${p.art[640]} 640w, ${p.art[1280]} 1280w" sizes="(max-width:760px) 91vw, (max-width:1280px) 47vw, 594px" width="640" height="400" fetchpriority="high" alt="${name} em vista lateral"><span>${pathIcon('M4 9V4h5M15 4h5v5M4 15v5h5M15 20h5v-5')}</span></a>
    <figcaption>Imagem ilustrativa</figcaption></figure>
    <dialog class="lightbox" aria-label="Imagem de ${name}"><form method="dialog"><button aria-label="Fechar imagem">${pathIcon('M6 6 12 12M18 6 6 18')}</button></form><img width="1280" height="800" alt="${name} em vista lateral"><p>${name} · Imagem ilustrativa</p></dialog>`;
}

function geography(market, p) {
  const rows = (items, kind) => `<div class="geo-list ${kind}"><table><thead><tr><th scope="col">${kind === 'uf' ? 'Estado ou DF' : 'Cidade'}</th><th scope="col">Veículos</th><th scope="col">Participação</th></tr></thead><tbody>${items.map(([code, n]) => {
    const { name, uf } = market.places[code];
    return `<tr data-uf="${uf}" data-count="${n}"><th scope="row"><span>${uf}</span>${esc(name)}</th><td>${count(n)}</td><td><span class="share"><meter aria-hidden="true" value="${n}" min="0" max="${p.total}"></meter>${share(n,p.total)}</span></td></tr>`;
  }).join('')}</tbody></table></div>`;
  return `<section class="profile-section" id="distribuicao"><div class="profile-title"><div><h2>Distribuição da frota</h2><p>Participação de cada localidade no total de ${esc(p.full)} no Brasil.</p></div>
    <div class="geo-tabs" role="group" aria-label="Distribuição por localidade" hidden><button type="button" aria-pressed="true">Estados e DF</button><button type="button" aria-pressed="false">Cidades</button></div></div>
    <div class="distribution"><div class="geo-graphic" hidden><div class="geo-svg"></div><div class="geo-info" aria-live="polite"></div></div>
    <div class="geo-detail">${rows(Object.entries(p.states).sort((a,b) => b[1]-a[1]),'uf')}${rows(p.cities,'city')}
    <button type="button" class="geo-more" aria-expanded="false" hidden>Ver todos os estados ${down}</button></div></div></section>`;
}

function timeline(market, p) {
  const rows = Object.entries(p.years).filter(([y]) => y !== '?').sort(([a],[b]) => +b - +a);
  const top = rows.reduce((best,r) => r[1] > best[1] ? r : best, ['',0]);
  const statement = top[1] ? `O ano mais frequente é ${top[0]}, com ${count(top[1])} veículos.` : 'Ano de fabricação não informado.';
  const unknown = p.years['?'];
  if (unknown) rows.push(['Sem informação', unknown]);
  return `<section class="profile-section manufacturing"><div class="profile-title"><div><h2>Ano de fabricação</h2><p>${statement}</p></div>
    <div class="year-tabs" hidden role="group" aria-label="Exibição por ano"><button type="button" aria-pressed="true">Gráfico</button><button type="button" aria-pressed="false">Tabela</button></div></div>
    <div class="year-chart" hidden></div><div class="year-table"><table><thead><tr><th>Ano</th><th>Veículos registrados</th><th>Participação</th></tr></thead>
    <tbody>${rows.map(([y,n]) => `<tr><th scope="row">${y}</th><td>${count(n)}</td><td>${share(n,p.total)}</td></tr>`).join('')}</tbody></table></div>
    <p class="year-note">Os anos de fabricação são os informados no RENAVAM para a frota de ${market.month}.${unknown ? ' Os registros sem ano identificado aparecem apenas na tabela.' : ''}</p></section>`;
}

function details(market, p, list, marks) {
  const same = list.filter(q => q !== p && p.brand && q.brand === p.brand);
  const family = same.filter(q => q.title.split(' ')[0] === p.title.split(' ')[0]);
  const related = (family.length ? family : same.length ? same : list.filter(q => q !== p)).slice(0,4);
  const title = family.length ? 'Outras versões do modelo' : same.length ? 'Outros modelos da marca' : 'Conheça outros modelos';
  const source = market.modelSource;
  const key = p.maker.toLowerCase();
  const logo = marks.get(key);
  return `<article class="profile" data-model="${esc(p.name)}" data-month="${source.month}">
    <header class="vehicle-intro"><div class="identity">
      <div class="maker">${logo ? `<img alt="" width="38" height="28" src="/assets/market-brand-${key}.${logo}">` : ''}${esc(p.maker)}</div>
      <h1>${esc(p.title)}</h1><p>Nome no RENAVAM <strong>${esc(p.name)}</strong></p>
      <div class="profile-actions"><a class="dark-button" href="#distribuicao">Ver por estado ${next}</a><a class="soft-button" href="#relacionados">${family.length ? 'Outras versões' : 'Outros modelos'} ${down}</a></div>
    </div>${illustration(p)}</header>
    <div class="summary-title"><h2>${flag} Frota no Brasil</h2>${heading(market.month)}</div>
    <dl class="measurements"><div><dt>Veículos registrados</dt><dd>${count(p.total)}</dd></div>
    <div><dt>Participação nacional</dt><dd>${share(p.total,source.assigned)}</dd></div>
    <div><dt>Posição no ranking</dt><dd>${count(p.rank)}º <span>no Brasil</span></dd></div></dl>
    ${geography(market,p)}${timeline(market,p)}
    <section class="profile-section" id="relacionados"><div class="profile-title"><h2>${title}</h2><a class="catalog-nav" href="${catalog}">Ver todos os modelos ${next}</a></div><div class="vehicle-grid">${related.map(card).join('')}</div></section>
    <section class="profile-section model-source"><h2>Fonte e metodologia</h2><div><p>A Senatran registrou <strong>${count(p.total)} veículos</strong> com a descrição <strong>${esc(p.name)}</strong> na base do RENAVAM de ${market.month}. O ranking separa cada nome e versão conforme o cadastro.</p>
    <p>A participação nacional usa os ${count(source.assigned)} registros com localidade identificada. Os ${count(source.unassigned)} sem UF não entram na conta.${p.art ? ' A imagem é ilustrativa e pode variar conforme o ano, a cor e o acabamento.' : ''}</p></div>
    <div class="profile-links"><a href="${esc(source.url)}">Arquivo original do RENAVAM (ZIP) ${next}</a><a href="/mercado/#metodologia">Metodologia do Mercado ${next}</a></div></section></article>`;
}

export function renderModel(site, entry, origin, locale, marks) {
  const { market } = site;
  const { model, route, title, description } = entry;
  const url = origin + route;
  const crumbs = [homeCrumb(locale), {name:'Mercado',route:'/mercado/'}, {name:'Modelos e versões',route:catalog}];
  if (model) crumbs.push({name:model.title,route});
  const list = [...market.models.values()];
  const main = routeBar(breadcrumbNav(crumbs.slice(1),locale)) + (model ? details(market,model,list,marks) : directory(market,list));
  const graph = [{ '@type': model ? 'WebPage' : 'CollectionPage', '@id':url, url, name:title, description, inLanguage:locale.htmlLang,
    dateModified:entry.lastmod, publisher:publisherNode(origin,locale), citation:[market.modelSource.url] },breadcrumbNode(crumbs,origin,url)];
  return documentHtml({
    head:headHtml({origin,route,title,description,locale,imageAlt:'Abastevo Mercado · Frota de veículos no Brasil',
      jsonLd:{'@context':'https://schema.org','@graph':graph},scripts:['/assets/market-models.js'],
      styles:['/assets/roads.css','/assets/market-country.css','/assets/market-models.css']}),
    bodyClass:'market-review models-page landing-home learning-page road-page fleet-page', portalNav:hub, main, locale,
  });
}
