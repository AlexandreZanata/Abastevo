// The report markup, shared by the preview and the PDF (B-BR-MREP-05 to 08).
import { align, changeFrom, position } from './analysis.mjs';
import { panels } from './charts.mjs';
import { html, raw, syllables } from './markup.mjs';
import { capital, count, dayText, list, monthName, monthShort, percent, signedCount } from './numbers.mjs';
import { stylesheet } from './style.mjs';
import { cards, place, UNLISTED_BRAND } from './wording.mjs';

/**
 * @typedef {import('./analysis.mjs').Analysis} Analysis
 * @typedef {import('./analysis.mjs').Studied} Studied
 * @typedef {{ fonts: { family: string, weight: string, data: string }[], notice: string, mark: string, word: string }} Brand
 * @typedef {{ sha256: string, reviewed: string }} Edition
 * @typedef {{ href: string, label: string }} Download
 */

const SVG_DATA = /^data:image\/svg\+xml;base64,[A-Za-z0-9+/]+={0,2}$/;
const PUBLISHER = 'Senatran / Ministério dos Transportes';

/** @param {string} title @param {unknown} table */
const scroll = (title, table) => html`<div class="scroll" role="region" tabindex="0" aria-label="${title}">${table}</div>`;
/** @param {unknown} title @param {string} [detail] */
const caption = (title, detail) => html`<caption><span>${title}${detail ? html`<small>${detail}</small>` : ''}<small class="hint">Deslize a tabela para ver todas as cidades.</small></span></caption>`;
/** A long name may continue on the next line after its slash. @param {string} name */
const slashed = (name) => name.split('/').map((part, i) => html`${i ? raw('/<wbr>') : ''}${part}`);
/** @param {string} text */
const none = (text) => html`<span class="none">${text}</span>`;
/** Bar for a share already printed beside it. @param {number} part @param {number} whole */
const bar = (part, whole) => html`<span class="bar" aria-hidden="true"><i style="width:${Math.min(100, Math.max(0, whole ? (part * 100) / whole : 0)).toFixed(2)}%"></i></span>`;
/** @param {number} part @param {number} whole */
const share = (part, whole) => (!whole ? none('base 0') : part === whole ? '100%' : percent({ part, whole }));

/**
 * Leading name and share. A tie is counted, so that the summary stays on one
 * sheet, and the names follow in the ranking. When all the listed rows tie and
 * others remain, the tie goes beyond the list.
 * @param {{ name: string, count: number }[]} rows @param {number} whole @param {string} tiedWord @param {number} [other]
 */
function leader(rows, whole, tiedWord, other = 0) {
  const best = Math.max(0, ...rows.map((row) => row.count));
  if (best === 0) return none('sem registros');
  const tied = rows.filter((row) => row.count === best).map((row) => row.name);
  if (tied.length === 1) return html`${slashed(tied[0])}, ${share(best, whole)}`;
  const beyond = tied.length === rows.length && other > 0 ? 'Mais de ' : '';
  return html`${beyond}${tied.length} ${tiedWord}, ${share(best, whole)}`;
}

/** @param {Analysis} analysis @param {unknown} jump */
function summary(analysis, jump) {
  const { cities, month, baseMonth, highlights } = analysis;
  const largest = Math.max(1, highlights.largest.value);
  const { digits } = highlights.growth;
  const rows = cities.map((city) => {
    const { base, delta, rate, status } = city.annual;
    return html`<tr><th scope="row">${syllables(city.name)}<small>${city.uf} · IBGE ${city.id}</small></th>
      <td data-label="Frota em ${monthShort(month)}">${count(city.total)}${bar(city.total, largest)}</td>
      <td data-label="Base em ${monthShort(baseMonth)}">${base === null ? none('sem dado') : count(base)}</td>
      <td data-label="Variação em veículos">${delta === null ? none('sem base') : signedCount(delta)}</td>
      <td data-label="Variação em %">${rate ? percent(rate, { signed: true, digits }) : none(status === 'base_zero' ? 'base zero' : 'sem base')}</td></tr>`;
  });
  return html`<section id="resumo">
    <h1>Comparação de frotas de veículos</h1>
    <p class="lead">${syllables(list(cities.map(place)))}</p>
    <p class="when">Veículos registrados com placa em ${monthName(month)}</p>
    ${jump}
    <div class="cards">${cards(analysis).map((card) => html`<div><p class="label">${card.label}</p>
      <p class="city">${syllables(card.cities)}</p>
      <p class="value">${card.value}${card.unit ? html`<small>${card.unit}</small>` : ''}</p>
      ${card.notes.map((note) => html`<p class="why">${note}</p>`)}</div>`)}</div>
    ${scroll('Frota e variação por município', html`<table class="cities-list summary">${caption('Frota e variação por município', `A variação compara ${monthName(month)} com ${monthName(baseMonth)}. As barras usam a maior frota como referência.`)}
      <thead><tr><th scope="col">Município</th><th scope="col">Frota em ${monthShort(month)}</th><th scope="col">Base em ${monthShort(baseMonth)}</th><th scope="col">Variação em veículos</th><th scope="col">Variação em&nbsp;%</th></tr></thead>
      <tbody>${rows}</tbody></table>`)}
    ${scroll('Perfil de cada cidade', html`<table class="cities-list profile">${caption('Perfil de cada cidade')}
      <thead><tr><th scope="col">Município</th><th scope="col">Tipo mais comum<small>% da frota com placa</small></th><th scope="col">Marca mais registrada<small>% da base do RENAVAM</small></th><th scope="col">Modelo mais registrado<small>% da base do RENAVAM</small></th></tr></thead>
      <tbody>${cities.map((city) => html`<tr><th scope="row">${syllables(place(city))}</th><td data-label="Tipo, % da frota">${leader(city.types, city.total, 'empatados')}</td><td data-label="Marca, % do RENAVAM">${leader(city.brands.top, city.modelTotal, 'empatadas', city.brands.other)}</td><td data-label="Modelo, % do RENAVAM">${leader(city.models.top, city.modelTotal, 'empatados', city.models.other)}</td></tr>`)}</tbody></table>`)}
    <div class="limits"><p><strong>Como ler estes números.</strong> A frota registrada muda com entradas, transferências e baixas. O estoque de veículos não permite estimar faturamento, vendas, demanda, circulação nem a viabilidade de uma filial.</p>
      <p>Marcas e modelos vêm do RENAVAM, contado à parte da frota com placa. A marca mais registrada considera as que o Abastevo identifica. Fonte: ${PUBLISHER}. Cálculos do Abastevo.</p></div>
  </section>`;
}

/** @param {Analysis} analysis */
function evolution({ cities, months, baseMonth, month }) {
  const n = cities.length;
  return html`<section id="evolucao" class="sheet"><h2>Evolução da frota</h2>
    <p>Cada painel mostra a variação em relação ao primeiro mês com dado da cidade. Todos usam a mesma escala em %, que não parte da frota zero. Os números nas pontas são veículos com placa.</p>
    <div class="panels">${panels(cities, months)}</div>
    ${scroll('Frota com placa mês a mês', html`<table class="wide series n${n}">${caption('Frota com placa mês a mês', `Quantidade de veículos de ${monthName(baseMonth)} a ${monthName(month)}`)}
      <thead><tr><th scope="col">Mês</th>${cities.map((city) => html`<th scope="col">${syllables(city.name)}<small>${city.uf}</small></th>`)}</tr></thead>
      <tbody>${months.map((key, i) => html`<tr><th scope="row">${capital(monthName(key))}</th>${cities.map(({ series }) => html`<td>${series[i] === null ? none('sem dado') : count(series[i] ?? 0)}</td>`)}</tr>`)}</tbody></table>`)}
  </section>`;
}

/** Two columns for each city. @param {Studied[]} cities @param {string} first @param {string} units @param {string} rates */
const paired = (cities, first, units, rates) => html`<colgroup><col></colgroup>${cities.map(() => html`<colgroup span="2"></colgroup>`)}<thead>
  <tr class="cities"><th scope="col" rowspan="2">${first}</th>${cities.map((city) => html`<th class="start" scope="colgroup" colspan="2"><span>${syllables(city.name)}<small>${city.uf}</small></span></th>`)}</tr>
  <tr class="units">${cities.map(() => html`<th class="start" scope="col">${units}</th><th scope="col">${rates}</th>`)}</tr></thead>`;

/** @param {Analysis} analysis */
function types({ cities, month, baseMonth }) {
  const n = cities.length;
  const rows = align(cities, (city) => city.types, (city) => city.total);
  const missing = html`<td class="start" colspan="2">${none('não informado')}</td>`;
  const top = Math.max(...cities.map((city) => Math.max(...city.types.map((row) => (city.total ? row.count / city.total : 0)))));
  const zero = rows.some(({ cells }) => cells.some((cell) => cell?.previous === 0));
  const absent = cities.filter((city) => city.types.every((row) => row.previous === null));
  return html`<section id="tipos" class="sheet"><h2>Tipos de veículo</h2>
    <p>A participação divide a quantidade de cada tipo pela frota com placa da própria cidade.</p>
    ${scroll('Participação de cada tipo na frota local', html`<table class="wide long n${n}">${caption('Participação de cada tipo na frota local', `${capital(monthName(month))}. As barras usam a maior participação da tabela como referência.`)}
      ${paired(cities, 'Tipo', 'Veículos', '% da frota')}
      <tbody>${rows.map(({ name, cells }) => html`<tr><th scope="row">${name}</th>${cells.map((cell, i) => (cell
    ? html`<td class="start">${count(cell.count)}</td><td>${share(cell.count, cities[i].total)}${bar(cell.count, top * cities[i].total)}</td>` : missing))}</tr>`)}</tbody>
      <tfoot><tr><th scope="row">Frota com placa</th>${cities.map((city) => html`<td class="start">${count(city.total)}</td><td>${share(city.total, city.total)}</td>`)}</tr></tfoot></table>`)}
  </section>
  <section id="variacao-tipos" class="sheet"><h2>Variação por tipo em doze meses</h2>
    <p>Compara ${monthName(month)} com ${monthName(baseMonth)}, na mesma cidade e no mesmo tipo.</p>
    ${scroll('Variação de cada tipo em doze meses', html`<table class="wide long n${n}">${caption('Variação de cada tipo em doze meses', 'Diferença em veículos e percentual sobre a base do próprio tipo')}
      ${paired(cities, 'Tipo', 'Veículos', 'Em %')}
      <tbody>${rows.map(({ name, cells }) => html`<tr><th scope="row">${name}</th>${cells.map((cell) => {
    if (!cell) return missing;
    const { delta, rate } = changeFrom(cell.count, cell.previous);
    return delta === null ? html`<td class="start" colspan="2">${none('sem base')}</td>`
      : html`<td class="start">${signedCount(delta)}</td><td>${rate ? percent(rate, { signed: true }) : none('base 0')}</td>`;
  })}</tr>`)}</tbody></table>`)}
    ${zero ? html`<p class="note"><b>Base 0:</b> não havia veículos do tipo em ${monthName(baseMonth)}. A diferença existe, mas o percentual é indefinido.</p>` : ''}
    ${absent.length ? html`<p class="note"><b>Sem base:</b> a edição não tem os tipos de ${monthName(baseMonth)} para ${list(absent.map(place))}.</p>` : ''}
  </section>`;
}

/** @param {Analysis} analysis */
function brands({ cities, month }) {
  const n = cities.length;
  const rows = align(cities, (city) => city.brands.top, (city) => city.modelTotal);
  const top = Math.max(...cities.map((city) => (city.modelTotal && city.brands.top.length ? city.brands.top[0].count / city.modelTotal : 0)));
  /** @param {string} name @param {(city: Studied) => number} read */
  const foot = (name, read) => html`<tr><th scope="row">${name}</th>${cities.map((city) => html`<td class="start">${count(read(city))}</td><td>${share(read(city), city.modelTotal)}</td>`)}</tr>`;
  return html`<section id="marcas" class="sheet"><h2>Marcas</h2>
    <p>As marcas usam o total da base do RENAVAM de cada cidade, que é contado separadamente da frota com placa. A tabela reúne as primeiras marcas de cada cidade, até dez.</p>
    ${rows.some(({ cells }) => cells.includes(null)) ? html`<p class="note"><b>Fora das 10:</b> a marca não está entre as dez primeiras da cidade. Seus veículos, se houver, estão em outras marcas.</p>` : ''}
    <p class="note"><b>Não identificadas:</b> ${UNLISTED_BRAND}.${rows.some(({ name }) => name === 'GM' || name === 'Chevrolet') ? ' GM e Chevrolet permanecem separadas porque o código GM também aparece em outras marcas.' : ''}</p>
    ${scroll('Marcas na base do RENAVAM', html`<table class="wide long n${n}${rows.length > 20 ? ' dense' : ''}">${caption('Marcas na base do RENAVAM', `${capital(monthName(month))}. As barras usam a maior participação da tabela como referência.`)}
      ${paired(cities, 'Marca', 'Veículos', '% da base')}
      <tbody>${rows.map(({ name, cells }) => html`<tr><th scope="row">${slashed(name)}</th>${cells.map((cell, i) => (cell
    ? html`<td class="start">${count(cell.count)}</td><td>${share(cell.count, cities[i].modelTotal)}${bar(cell.count, top * cities[i].modelTotal)}</td>`
    : html`<td class="start" colspan="2">${none('fora das 10')}</td>`))}</tr>`)}</tbody>
      <tfoot>${foot('Outras marcas', (city) => city.brands.other)}${foot('Não identificadas', (city) => city.brands.unknown)}${foot('Total no RENAVAM', (city) => city.modelTotal)}</tfoot></table>`)}
  </section>`;
}

/** @param {Analysis} analysis */
function models({ cities, month }) {
  return html`<section id="modelos" class="sheet"><h2>Modelos</h2>
    <p>As primeiras descrições de marca, modelo e versão de cada cidade em ${monthName(month)}, até dez. Percentuais sobre o total do RENAVAM da cidade.</p>
    <div class="ranks">${cities.map(({ models: { top, other, unknown }, modelTotal, ...city }) => {
    /** @param {string} name @param {number} value */
    const foot = (name, value) => html`<tr><th scope="row" colspan="2">${name}</th><td>${count(value)}</td><td>${share(value, modelTotal)}</td></tr>`;
    return html`<div><table>${caption(syllables(place(city)))}
      <thead><tr><th class="pos" scope="col"><abbr title="Posição">Nº</abbr></th><th scope="col">Modelo</th><th scope="col">Veículos</th><th scope="col">% da base</th></tr></thead>
      <tbody>${top.length ? top.map((row, i) => html`<tr><td class="pos">${position(top, i)}</td><th scope="row">${slashed(row.name)}</th><td>${count(row.count)}</td><td>${share(row.count, modelTotal)}</td></tr>`)
    : html`<tr><td colspan="4">${none('Sem modelos identificados')}</td></tr>`}</tbody>
      <tfoot>${foot('Outros modelos', other)}${foot('Não identificados', unknown)}${foot('Total no RENAVAM', modelTotal)}</tfoot></table></div>`;
  })}</div>
  </section>`;
}

/** @param {Analysis} analysis @param {Edition | undefined} edition */
function method({ cities, month, baseMonth }, edition) {
  /** @param {(city: Studied) => string} read */
  const links = (read) => [...new Set(cities.map(read))].map((url) => html`<a class="url" href="${url}" rel="noreferrer">${url}</a>`);
  return html`<section id="metodo" class="method"><h2>Fontes e método</h2>
    <h3>Frota com placa</h3>
    <p>Frota por município e tipo da ${PUBLISHER}, competência de ${monthName(month)}. ${links((city) => city.source)}</p>
    <h3>Marcas e modelos</h3>
    <p>Base de marca e modelo do RENAVAM na mesma competência. É uma contagem independente e a fonte não explica a diferença para a frota com placa. O Abastevo identifica as marcas com uma lista de equivalências. Os modelos mantêm a descrição da Senatran. ${links((city) => city.modelSource)}</p>
    <h3>Cálculos do Abastevo</h3>
    <ul><li>A variação subtrai a contagem de ${monthName(baseMonth)} da contagem de ${monthName(month)}. Nenhum outro mês substitui uma base ausente.</li>
      <li>O percentual divide a variação pela base. Com base zero, ele é indefinido.</li>
      <li>Zero é uma contagem informada pela fonte. Dado ausente aparece como sem dado, sem base ou não informado.</li>
      <li>Participações são arredondadas em duas casas e a soma pode diferir de 100%.</li>
      <li>Os rankings têm até dez posições por cidade e não são somados entre cidades.</li></ul>
    ${edition ? html`<p class="note">Edição de dados revisada em ${dayText(edition.reviewed)}. Identificação da edição: <span class="url">${edition.sha256}</span></p>` : ''}
  </section>`;
}

/** Pure YYYY-MM-DD calendar check without platform clocks. @param {unknown} value */
export function isCalendarDay(value) {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const [year, month, day] = value.split('-').map(Number);
  if (month < 1 || month > 12 || day < 1) return false;
  const leap = (year % 4 === 0 && year % 100 !== 0) || year % 400 === 0;
  return day <= [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][month - 1];
}

/** @param {Brand} brand */
export function checkBrand(brand) {
  if (!brand || typeof brand !== 'object' || typeof brand.notice !== 'string' || !SVG_DATA.test(brand.mark) || !SVG_DATA.test(brand.word)
    || brand.notice.includes('--') || /^(?:>|->)/.test(brand.notice) || /(?:-|<!-)$/.test(brand.notice)) {
    throw new TypeError('Invalid report brand');
  }
}

/** @param {Brand} brand @param {Edition | undefined} edition @param {Download[]} downloads */
function checkOptions(brand, edition, downloads) {
  checkBrand(brand);
  if (edition && (!/^[0-9a-f]{64}$/.test(edition.sha256) || !isCalendarDay(edition.reviewed))) throw new TypeError('Invalid edition reference');
  if (!downloads.every(({ href }) => /^(?:[a-z0-9-]+\/)*[a-z0-9-]+\.(?:pdf|csv)$/.test(href))) throw new TypeError('Invalid download name');
}

/** @param {Analysis} analysis @param {{ brand: Brand, edition?: Edition, downloads?: Download[] }} options */
export function renderDocument(analysis, { brand, edition, downloads = [] }) {
  checkOptions(brand, edition, downloads);
  const { cities, month } = analysis;
  const css = stylesheet({
    fonts: brand.fonts, header: `Abastevo Mercado · Comparação de frotas · ${monthName(month)}`,
    footer: `Fonte: ${PUBLISHER}. Dados de ${monthName(month)}.`,
  });
  const sections = [['evolucao', 'Evolução'], ['tipos', 'Tipos'], ['variacao-tipos', 'Variação por tipo'], ['marcas', 'Marcas'], ['modelos', 'Modelos'], ['metodo', 'Fontes e método']];
  const jump = html`<nav class="jump" aria-label="Neste relatório"><ul>${sections.map(([id, name]) => html`<li><a href="#${id}">${name}</a></li>`)}</ul></nav>`;
  return html`<!doctype html>
<html lang="pt-BR">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; font-src data:; img-src data:; base-uri 'none'; form-action 'none'">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="no-referrer">
<meta name="robots" content="noindex">
<title>Comparação de frotas: ${list(cities.map(place))}, ${monthName(month)}</title>
${raw(`<!-- ${brand.notice} -->`)}
<style>${raw(css)}</style>
</head>
<body>
<a class="skip" href="#resumo">Ir para o resumo</a>
<header class="band"><div class="wrap"><img class="mark" src="${brand.mark}" alt="" width="28" height="28"><img class="word" src="${brand.word}" alt="Abastevo" width="126" height="15"><span>Mercado</span></div></header>
<main class="wrap">
${summary(analysis, jump)}
${evolution(analysis)}
${types(analysis)}
${brands(analysis)}
${models(analysis)}
${method(analysis, edition)}
${downloads.length ? html`<nav class="files" aria-label="Arquivos do relatório"><h2>Arquivos</h2><ul>${downloads.map(({ href, label }) => html`<li><a href="${href}">${label}</a></li>`)}</ul></nav>` : ''}
</main>
</body>
</html>
`.text;
}
