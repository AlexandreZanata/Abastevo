// Road-cost data pages (docs/product/road-costs.md): tolls by state and
// highway, free flow, roadside help, official fuel economy, energy tariffs,
// motor oil quality and the freight floor. The prose comes from
// content/estradas; every number comes from the reviewed snapshot, with its
// source and date beside it. A value nobody published is written as such.

import { escapeHtml as esc } from './markdown.mjs';
import { CARGO_TYPES, carName, ethanolParity } from './road-data.mjs';
import { OPEN_DATA_DIR, stateName } from './road-routes.mjs';
import {
  t, formatDateLong, jsonLdText, breadcrumbNav, breadcrumbNode, datesLine, documentHtml, headHtml, homeCrumb, linkList,
  localizedNavigationLink, publisherNode, staleBanner,
} from './layouts.mjs';

export const ODBL_URL = 'https://opendatacommons.org/licenses/odbl/1-0/';
const MIN_SAMPLES_FOR_RATE = 5;

// ---------------------------------------------------------------------------
// Values.

export function formatDecimal(value, digits, locale) {
  const [whole, fraction] = Math.abs(value).toFixed(digits).split('.');
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, locale.decimal === ',' ? '.' : ',');
  return `${value < 0 ? '-' : ''}${grouped}${fraction ? locale.decimal + fraction : ''}`;
}

const money = (cents, locale) => `R$ ${formatDecimal(cents / 100, 2, locale)}`;
const count = (value, locale) => formatDecimal(value, 0, locale);
const tenths = (value, locale) => (value === null || value === undefined ? null : formatDecimal(value / 10, 1, locale));

/** Day/month/year for the Portuguese and Spanish pages, ISO for English. */
function shortDate(iso, locale) {
  const text = locale.code === 'en' ? iso : iso.split('-').reverse().join('/');
  return `<time datetime="${esc(iso)}">${esc(text)}</time>`;
}

const strings = (locale) => (key, vars) => t(locale, `roads.${key}`, vars);
const text = (locale) => (key, vars) => esc(t(locale, `roads.${key}`, vars));

/**
 * Second line of a cell. The line break is only visual, so hidden text keeps
 * the two values apart for whoever reads the page without its styles.
 */
const detail = (html, between = ' · ') => (html ? `<span class="sr-only">${between}</span><small>${html}</small>` : '');

function price(value, weekend, locale) {
  const s = text(locale);
  const main = value === null || value === undefined
    ? `<span class="road-none">${s('price.none')}</span>`
    : value === 0 ? s('price.free') : money(value, locale);
  return weekend === null || weekend === undefined || weekend === value
    ? main
    : `${main}${detail(s('price.weekend', { price: money(weekend, locale) }))}`;
}

// ---------------------------------------------------------------------------
// Blocks.

/** `cells` are trusted HTML; the first one names the row. */
export function table({ caption, columns, rows, className = '' }) {
  const head = columns.map((column) => `<th scope="col">${esc(column)}</th>`).join('');
  const body = rows.map((cells) => `<tr data-row>${cells.map((cell, index) => (index === 0
    ? `<th scope="row">${cell}</th>`
    : `<td data-label="${esc(columns[index])}">${cell}</td>`)).join('')}</tr>`).join('\n');
  return `<table class="road-table${className ? ` ${className}` : ''}"><caption class="sr-only">${esc(caption)}</caption><thead><tr>${head}</tr></thead><tbody>
${body}
</tbody></table>`;
}

function stats(items) {
  return `<dl class="road-stats">${items.map(([value, label]) => `<div><dt>${esc(label)}</dt><dd>${esc(value)}</dd></div>`).join('')}</dl>`;
}

export function section(id, title, body, { count: total, group = false } = {}) {
  return `<section class="road-section"${group ? ' data-road-group' : ''} aria-labelledby="${id}">
          <h2 id="${id}">${esc(title)}${total ? ` <span class="road-count">${esc(total)}</span>` : ''}</h2>
          ${body}
        </section>`;
}

export const SEARCH_ICON = '<svg class="search-icon" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/></svg>';

/**
 * One text search. `mode` is "rows" to filter the rows already in the page,
 * or the name of an index loaded on demand. Hidden until scripts enable it:
 * the full lists are in the HTML.
 */
function search(locale, mode, label, placeholder) {
  const s = text(locale);
  return `<div class="road-search" data-road-search="${mode}" hidden>
          <label for="busca-dados">${esc(label)}</label>
          <div class="road-search-box">${SEARCH_ICON}<input id="busca-dados" type="search" autocomplete="off" enterkeyhint="search" placeholder="${esc(placeholder)}"></div>
          <p class="road-search-status" role="status" data-road-status></p>
          ${mode === 'rows' ? '' : '<div data-road-results></div>'}
          <p class="road-search-empty" data-road-empty hidden>${s('search.empty')}</p>
        </div>`;
}

function rowsList(items) {
  return `<ul class="road-rows">${items.map(({ href, label, meta, hreflang }) => `<li><a href="${esc(href)}"${hreflang ? ` hreflang="${hreflang}"` : ''}>${esc(label)}</a><span>${esc(meta)}</span></li>`).join('\n')}</ul>`;
}

const external = (url, label) => `<a href="${esc(url)}" rel="noopener">${label}</a>`;

/** Strings and asset names the page scripts need, as data (CSP: no inline code). */
export function roadDataScript(data) {
  return `<script type="application/json" id="road-i18n">${jsonLdText(data)}</script>`;
}

// ---------------------------------------------------------------------------
// Tolls.

function tollStatus(toll, locale) {
  const s = text(locale);
  if (toll.by_distance) return `<span class="road-status">${s('status.BY_DISTANCE')}</span>`;
  const date = toll.price_date && toll.price_status !== 'UNKNOWN' ? detail(shortDate(toll.price_date, locale)) : '';
  const label = toll.price_status === 'OFFICIAL' && toll.price_source !== 'OSM'
    ? s('status.TABLE', { source: toll.price_source })
    : s(`status.${toll.price_status}`);
  return `<span class="road-status" data-status="${toll.price_status}">${label}</span>${date}`;
}

const tollName = (toll, locale) => `${esc(toll.name)}${detail([
  toll.kind === 'FREE_FLOW' ? text(locale)('kind.FREE_FLOW') : '', toll.operator ? esc(toll.operator) : '',
].filter(Boolean).join(' · '))}`;

function tollTable(caption, tolls, locale) {
  const s = strings(locale);
  return table({
    caption,
    columns: [s('tolls.colName'), s('tolls.colCar'), s('tolls.colMoto'), s('tolls.colAxle'), s('tolls.colStatus')],
    rows: tolls.map((toll) => [
      tollName(toll, locale),
      ...(toll.by_distance ? ['—', '—', '—'] : ['car', 'moto', 'axle'].map((base) => price(toll[base], toll[`${base}_weekend`], locale))),
      tollStatus(toll, locale),
    ]),
  });
}

/** Name of a road; a charge on a road without a reference says so. */
const roadName = (road, locale) => road ?? t(locale, 'roads.tolls.otherRoads');

function tollStats(tolls, roads, locale) {
  const s = strings(locale);
  return stats([
    [count(tolls.length, locale), s('tolls.statTolls')],
    [count(tolls.filter((toll) => toll.kind === 'FREE_FLOW').length, locale), s('tolls.statGantries')],
    [count(roads, locale), s('tolls.statRoads')],
    [count(tolls.filter((toll) => toll.price_status === 'OFFICIAL').length, locale), s('tolls.statOfficial')],
  ]);
}

function openData(data, locale) {
  const s = text(locale);
  return section('dados-abertos', t(locale, 'roads.openData.title'), `<p>${s('openData.body')}</p>
          <ul class="road-files">
            <li><a href="/${OPEN_DATA_DIR}/abastevo-pedagios.json" download>${s('openData.json')}</a></li>
            <li><a href="/${OPEN_DATA_DIR}/abastevo-pedagios.csv" download>${s('openData.csv')}</a></li>
            <li><a href="/${OPEN_DATA_DIR}/LICENCA.txt">${s('openData.license')}</a></li>
          </ul>
          <p class="road-fine">${s('openData.credit')} <span lang="en">${esc(data.tolls.attribution)}</span></p>`);
}

function tollPage({ data, entry, locale, stateRoute }) {
  const s = strings(locale);
  const { tolls } = data.tolls;
  const total = (n) => s(n === 1 ? 'tolls.countOne' : 'tolls.countMany', { count: count(n, locale) });
  return {
    stats: tollStats(tolls, data.roads.length, locale),
    body: [
      search(locale, 'tolls', s('tolls.search'), s('tolls.searchExample')),
      section('por-estado', s('tolls.byState'), rowsList(data.states.map((state) => ({
        href: stateRoute(state.uf), label: stateName(state.uf), meta: total(state.tolls.length),
      }))) + (data.withoutState > 0 ? `
          <p class="road-fine">${esc(s('tolls.withoutState', { count: total(data.withoutState) }))}</p>` : '')),
      section('por-rodovia', s('tolls.byRoad'), `<ul class="road-links">${data.roads.map((road) => (road.ufs.length === 1
        ? `<li><a href="${esc(stateRoute(road.ufs[0]))}#${road.slug}">${esc(road.road)}</a></li>`
        : `<li><strong>${esc(road.road)}</strong> ${road.ufs.map((uf) => `<a href="${esc(stateRoute(uf))}#${road.slug}" aria-label="${esc(`${road.road}, ${stateName(uf)}`)}">${uf}</a>`).join(' ')}</li>`)).join('\n')}</ul>`),
      entry.html,
      openData(data, locale),
    ],
    scripts: true,
  };
}

const stateOf = (data, uf) => data.states.find((state) => state.uf === uf);

function statePage({ site, data, entry, locale, stateRoute }) {
  const s = strings(locale);
  const state = stateOf(data, entry.area);
  const tools = ['/ferramentas/custo-de-viagem/', '/telefones-das-rodovias/', '/free-flow/', '/pedagios/'];
  return {
    stats: tollStats(state.tolls, state.roads.filter(({ road }) => road !== null).length, locale),
    body: [
      state.tolls.length > 8 ? search(locale, 'rows', s('tolls.search'), s('tolls.searchExample')) : '',
      state.roads.length > 1 ? `<nav class="road-jump" aria-label="${esc(s('tolls.byRoad'))}"><ul>${state.roads.map((road) => `<li><a href="#${road.slug}">${esc(roadName(road.road, locale))}</a></li>`).join('')}</ul></nav>` : '',
      ...state.roads.map((road) => section(road.slug, roadName(road.road, locale), tollTable(s('tolls.caption', { road: roadName(road.road, locale), state: stateName(state.uf) }), road.tolls, locale), { count: count(road.tolls.length, locale), group: true })),
      section('como-ler', s('tolls.howToRead'), `<ul class="road-notes"><li>${text(locale)('tolls.noteAxle')}</li><li>${text(locale)('tolls.noteStatus')}</li><li>${text(locale)('tolls.noteDirection')}</li></ul>`),
      section('outros-estados', s('tolls.otherStates'), `<ul class="road-links">${data.states.filter(({ uf }) => uf !== state.uf).map(({ uf }) => `<li><a href="${esc(stateRoute(uf))}">${esc(stateName(uf))}</a></li>`).join('')}</ul>`),
      section('veja-tambem', s('more'), linkList(site, tools, locale)),
    ],
    scripts: true,
  };
}

// ---------------------------------------------------------------------------
// Free flow and roadside help.

/** Road codes that never break at the hyphen. */
const roadCodes = (roads) => roads.map((road) => `<span class="road-code">${esc(road)}</span>`).join(', ') || '—';

/** ANEEL writes its acts in capitals; long capitals are hard to read. */
const sentenceCase = (value) => (value === value.toUpperCase() ? value.charAt(0) + value.slice(1).toLowerCase() : value);

const phoneLink = (number) => `<a class="road-phone" href="tel:${esc(number.replace(/[^\d+]/g, ''))}">${esc(number)}</a>`;

function freeFlowPage({ data, entry, locale, stateRoute }) {
  const s = strings(locale);
  const gantries = data.states.flatMap((state) => state.roads.flatMap((road) => road.tolls.filter((toll) => toll.kind === 'FREE_FLOW').map((toll) => ({ toll, road }))));
  const operators = data.operators.operators.filter((operator) => operator.free_flow).sort((a, b) => a.name.localeCompare(b.name, 'pt-BR'));
  return {
    stats: stats([
      [count(gantries.length, locale), s('freeFlow.statGantries')],
      [count(new Set(gantries.map(({ road }) => road.road).filter(Boolean)).size, locale), s('freeFlow.statRoads')],
      [s('freeFlow.days', { days: data.operators.free_flow_due_days }), s('freeFlow.statDue')],
    ]),
    body: [
      section('onde-pagar', s('freeFlow.payTitle'), `<p>${text(locale)('freeFlow.payBody')}</p>${table({
        caption: s('freeFlow.payTitle'),
        columns: [s('phones.colOperator'), s('phones.colRoads'), s('freeFlow.colPay'), s('phones.colPhone')],
        rows: operators.map((operator) => [
          esc(operator.name),
          roadCodes(operator.roads),
          operator.payment_url ? external(operator.payment_url, esc(new URL(operator.payment_url).hostname.replace(/^www\./, ''))) : `<span class="road-none">${text(locale)(operator.phone ? 'freeFlow.noChannel' : 'phones.none')}</span>`,
          operator.phone ? phoneLink(operator.phone) : `<span class="road-none">${text(locale)('phones.none')}</span>`,
        ]),
      })}`),
      entry.html,
      section('onde-tem', s('freeFlow.whereTitle'), `${search(locale, 'rows', s('tolls.search'), s('tolls.searchExample'))}${table({
        caption: s('freeFlow.whereTitle'),
        columns: [s('freeFlow.colGantry'), s('phones.colRoads'), s('tolls.colCar'), s('tolls.colStatus')],
        rows: gantries.map(({ toll, road }) => [
          tollName({ ...toll, kind: 'PLAZA' }, locale),
          `<a href="${esc(stateRoute(toll.uf))}#${road.slug}">${esc(roadName(road.road, locale))} (${esc(toll.uf)})</a>`,
          toll.by_distance ? '—' : price(toll.car, toll.car_weekend, locale),
          tollStatus(toll, locale),
        ]),
      })}`),
    ],
    scripts: true,
  };
}

function phonesPage({ data, entry, locale }) {
  const s = strings(locale);
  const { operators, bases, emergency } = data.operators;
  const byRoad = new Map();
  for (const base of bases) {
    const key = `${base.road}|${base.operator}`;
    if (!byRoad.has(key)) byRoad.set(key, []);
    byRoad.get(key).push(base);
  }
  const groups = [...byRoad.values()].sort((a, b) => a[0].road.localeCompare(b[0].road, 'pt-BR', { numeric: true }) || a[0].operator.localeCompare(b[0].operator, 'pt-BR'));
  return {
    stats: stats([
      [count(operators.filter((operator) => operator.phone).length, locale), s('phones.statOperators')],
      [count(bases.length, locale), s('phones.statBases')],
    ]),
    body: [
      section('emergencia', s('phones.emergency'), `<ul class="road-emergency">${emergency.map((item) => `<li><a href="tel:${esc(item.number)}"><strong>${esc(item.number)}</strong> <span>${esc(item.name)}</span></a></li>`).join('')}</ul>`),
      search(locale, 'rows', s('phones.search'), s('phones.searchExample')),
      section('concessionarias', s('phones.operators'), table({
        caption: s('phones.operators'),
        columns: [s('phones.colOperator'), s('phones.colRoads'), s('phones.colPhone'), s('phones.colChecked')],
        rows: [...operators].sort((a, b) => a.name.localeCompare(b.name, 'pt-BR')).map((operator) => [
          `${operator.site ? external(operator.site, esc(operator.name)) : esc(operator.name)}${detail(esc(operator.ufs.join(', ')))}`,
          roadCodes(operator.roads),
          `${operator.phone ? phoneLink(operator.phone) : `<span class="road-none">${text(locale)('phones.none')}</span>`}${operator.whatsapp ? detail(`WhatsApp ${esc(operator.whatsapp)}`) : ''}`,
          operator.checked_on ? (operator.source_url ? external(operator.source_url, shortDate(operator.checked_on, locale)) : shortDate(operator.checked_on, locale)) : '—',
        ]),
      }), { group: true }),
      groups.length > 0 ? section('bases', s('phones.bases'), `<p>${text(locale)('phones.basesBody')}</p>${table({
        caption: s('phones.bases'),
        columns: [s('phones.colRoads'), s('phones.colOperator'), s('phones.colKm')],
        rows: groups.map((items) => [
          esc(items[0].road), esc(items[0].operator),
          esc([...items].sort((a, b) => Number(a.km) - Number(b.km)).map((base) => `${locale.decimal === ',' ? String(base.km).replace('.', ',') : base.km} (${base.uf})`).join(' · ')),
        ]),
      })}`, { group: true }) : '',
      entry.html,
    ],
    scripts: true,
  };
}

// ---------------------------------------------------------------------------
// Fuel economy.

function economyColumns(locale) {
  const s = strings(locale);
  return [s('economy.colVersion'), s('economy.colFuel'), s('economy.colEthanol'), s('economy.colGasoline'), s('economy.colParity')];
}

function economyRow(vehicle, locale) {
  const s = text(locale);
  const pair = (fuel) => {
    const values = ['city', 'highway'].map((use) => tenths(vehicle[`${fuel}_${use}`], locale));
    return values.some(Boolean) ? values.map((value) => value || '—').join(' / ') : '—';
  };
  const parity = ['city', 'highway'].map((use) => ethanolParity(vehicle, use));
  const electric = vehicle.fuel === 'ELECTRIC'
    ? [vehicle.range_km ? s('economy.range', { km: count(vehicle.range_km, locale) }) : '', vehicle.mj_km ? `${formatDecimal(vehicle.mj_km / 100, 2, locale)} MJ/km` : ''].filter(Boolean).join(' · ')
    : '';
  return [
    `${esc(carName(vehicle))}${detail(esc([vehicle.engine, vehicle.transmission].filter(Boolean).join(' · ')))}`,
    `${s(`fuel.${vehicle.fuel}`)}${detail(electric)}`,
    pair('ethanol'),
    pair('gasoline'),
    parity.every((value) => value !== null) ? parity.map((value) => `${formatDecimal(value * 100, 1, locale)}%`).join(' / ') : '—',
  ];
}

function economyPage({ data, entry, locale, brandRoute }) {
  const s = strings(locale);
  return {
    stats: stats([
      [count(data.vehicles.vehicles.length, locale), s('economy.statVersions')],
      [count(data.brands.length, locale), s('economy.statBrands')],
      [data.vehicles.edition, s('economy.statEdition')],
    ]),
    body: [
      search(locale, 'vehicles', s('economy.search'), s('economy.searchExample')),
      section('por-marca', s('economy.byBrand'), `<p>${text(locale)('economy.byBrandBody')}</p>${rowsList(data.brands.map((brand) => ({
        href: brandRoute(brand.slug),
        label: brand.name,
        meta: s(brand.vehicles.length === 1 ? 'economy.versionOne' : 'economy.versionMany', { count: count(brand.vehicles.length, locale) }),
        hreflang: locale.prefix ? 'pt-BR' : undefined,
      })))}`),
      entry.html,
    ],
    scripts: true,
  };
}

function brandPage({ site, data, entry, locale }) {
  const s = strings(locale);
  const brand = data.brands.find(({ slug }) => slug === entry.area);
  const models = [...new Set(brand.vehicles.map((vehicle) => vehicle.model))];
  return {
    stats: stats([
      [count(brand.vehicles.length, locale), s('economy.statVersions')],
      [count(models.length, locale), s('economy.statModels')],
      [data.vehicles.edition, s('economy.statEdition')],
    ]),
    body: [
      brand.vehicles.length > 8 ? search(locale, 'rows', s('economy.search'), s('economy.searchExample')) : '',
      section('versoes', s('economy.versions'), `<p>${text(locale)('economy.units')}</p>${table({
        caption: s('economy.caption', { brand: brand.name }), columns: economyColumns(locale), rows: brand.vehicles.map((vehicle) => economyRow(vehicle, locale)),
      })}`, { group: true }),
      section('como-ler', s('economy.howToRead'), `<ul class="road-notes"><li>${text(locale)('economy.noteLab')}</li><li>${text(locale)('economy.noteParity')}</li></ul>`),
      section('veja-tambem', s('more'), linkList(site, ['/consumo-de-carros/', '/ferramentas/etanol-ou-gasolina/', '/ferramentas/custo-de-viagem/', '/guias/como-calcular-consumo-medio/'], locale)),
    ],
    scripts: true,
  };
}

// ---------------------------------------------------------------------------
// Energy, motor oil and freight floor.

const tariff = (value, locale) => `R$ ${formatDecimal(value / 10000, 4, locale)}`;

function energyPage({ data, entry, locale }) {
  const s = strings(locale);
  const { flag, distributors } = data.energy;
  const flagName = s('energy.flagValue', { name: flag.name, month: /^\d{4}-\d{2}$/.test(flag.month || '') ? `${flag.month.slice(5)}/${flag.month.slice(0, 4)}` : flag.month || '' });
  return {
    stats: stats([
      [count(distributors.length, locale), s('energy.statDistributors')],
      [flagName, flag.surcharge_e4 === 0 ? s('energy.statFlagFree') : s('energy.statFlag', { price: tariff(flag.surcharge_e4, locale) })],
    ]),
    body: [
      `<p class="road-alert">${text(locale)('energy.warning')}</p>`,
      search(locale, 'rows', s('energy.search'), s('energy.searchExample')),
      section('distribuidoras', s('energy.table'), table({
        caption: s('energy.table'),
        columns: [s('energy.colName'), s('energy.colTariff'), s('energy.colFlag'), s('energy.colValid'), s('energy.colAct')],
        rows: [...distributors].sort((a, b) => a.name.localeCompare(b.name, 'pt-BR')).map((item) => [
          esc(item.name), tariff(item.kwh_e4, locale), tariff(item.kwh_e4 + flag.surcharge_e4, locale),
          `<span>${item.valid_to ? `${shortDate(item.valid_from, locale)} – ${shortDate(item.valid_to, locale)}` : `${text(locale)('energy.since')} ${shortDate(item.valid_from, locale)}`}</span>`,
          item.act ? esc(sentenceCase(item.act)) : '—',
        ]),
      }), { group: true }),
      entry.html,
    ],
    scripts: true,
  };
}

function motorOilPage({ data, entry, locale }) {
  const s = strings(locale);
  const { years, brands, recent_nonconforming: recent } = data.motorOils;
  const rate = (item) => (item.samples >= MIN_SAMPLES_FOR_RATE ? `${formatDecimal((item.nonconforming / item.samples) * 100, 1, locale)}%` : `<span class="road-none">${text(locale)('motorOil.fewSamples')}</span>`);
  const sorted = [...brands].sort((a, b) => a.brand.localeCompare(b.brand, 'pt-BR') || (a.holder || '').localeCompare(b.holder || '', 'pt-BR'));
  const measured = sorted.filter((item) => item.samples >= MIN_SAMPLES_FOR_RATE);
  const few = sorted.length - measured.length;
  const ordered = [...years].sort((a, b) => b.year - a.year);
  return {
    stats: stats([
      [count(years.reduce((sum, item) => sum + item.samples, 0), locale), s('motorOil.statSamples')],
      [count(brands.length, locale), s('motorOil.statBrands', { from: data.motorOils.window_from })],
      [ordered.length > 0 ? `${ordered.at(-1).year}–${ordered[0].year}` : '—', s('motorOil.statYears')],
    ]),
    body: [
      `<p class="road-alert">${text(locale)('motorOil.warning')}</p>`,
      search(locale, 'oils', s('motorOil.search'), s('motorOil.searchExample')),
      section('por-ano', s('motorOil.byYear'), table({
        caption: s('motorOil.byYear'),
        columns: [s('motorOil.colYear'), s('motorOil.colSamples'), s('motorOil.colFailed'), s('motorOil.colRate')],
        rows: ordered.map((item) => [String(item.year), count(item.samples, locale), count(item.nonconforming, locale), rate(item)]),
      })),
      section('por-marca', s('motorOil.byBrand'), `<p>${text(locale)('motorOil.byBrandBody', { from: data.motorOils.window_from })}</p>${table({
        caption: s('motorOil.byBrand'),
        columns: [s('motorOil.colBrand'), s('motorOil.colSamples'), s('motorOil.colFailed'), s('motorOil.colRate'), s('motorOil.colLast')],
        rows: measured.map((item) => [`${esc(item.brand)}${detail(esc(item.holder || ''))}`, count(item.samples, locale), count(item.nonconforming, locale), rate(item), String(item.last_year)]),
      })}${few > 0 ? `<p class="road-fine">${text(locale)('motorOil.fewBody', { count: count(few, locale) })}</p>` : ''}`),
      recent.length > 0 ? section('reprovados-recentes', s('motorOil.recent'), `<p>${text(locale)('motorOil.recentBody')}</p>${table({
        caption: s('motorOil.recent'),
        columns: [s('motorOil.colBrand'), s('motorOil.colGrade'), s('motorOil.colBatch'), s('motorOil.colReason'), s('motorOil.colBulletin')],
        rows: recent.map((item) => [`${esc(item.brand)}${detail(esc(item.holder || ''))}`, esc([item.grade, item.level].filter(Boolean).join(' · ')), esc(item.batch || '—'), `<span lang="pt-BR">${esc(item.summary || '')}</span>`, esc([item.bulletin, item.year].filter(Boolean).join(' · '))]),
      })}`) : '',
      entry.html,
    ],
    scripts: true,
  };
}

function freightPage({ data, entry, locale }) {
  const s = strings(locale);
  const { freight } = data;
  const order = (row) => CARGO_TYPES.indexOf(row.cargo);
  return {
    stats: stats([
      [freight.act.replace(/^Portaria /, ''), s('freight.statAct')],
      [locale.code === 'en' ? freight.effective_from : freight.effective_from.split('-').reverse().join('/'), s('freight.statFrom')],
      [`R$ ${formatDecimal(freight.diesel_reference_milli / 1000, 2, locale)}`, s('freight.statDiesel')],
    ]),
    body: [
      `<p class="road-cta">${localizedNavigationLink(entry.site, locale, '/ferramentas/calculadora-de-frete/', s('freight.calculate'), { className: 'road-button' })}</p>`,
      ...freight.tables.map((item) => {
        const axles = [...new Set(item.rows.flatMap((row) => Object.keys(row.axles)))].sort((a, b) => Number(a) - Number(b));
        return section(`tabela-${item.code.toLowerCase()}`, s(`freight.table${item.code}`), `<div class="road-scroll" role="region" aria-label="${esc(s(`freight.table${item.code}`))}" tabindex="0">${table({
          caption: s(`freight.table${item.code}`),
          className: 'road-matrix',
          columns: [s('freight.colCargo'), ...axles.map((n) => s('freight.axles', { count: n }))],
          rows: [...item.rows].sort((a, b) => order(a) - order(b)).map((row) => [
            text(locale)(`cargo.${row.cargo}`),
            ...axles.map((n) => (row.axles[n]
              ? `${formatDecimal(row.axles[n].ccd_e4 / 10000, 4, locale)}${detail(formatDecimal(row.axles[n].cc / 100, 2, locale), text(locale)('freight.cellBetween'))}`
              : '—')),
          ]),
        })}</div><p class="road-fine">${text(locale)('freight.cellNote')}</p>`);
      }),
      entry.html,
    ],
    scripts: false,
  };
}

const RENDERERS = {
  tolls: tollPage, 'free-flow': freeFlowPage, phones: phonesPage, economy: economyPage, energy: energyPage,
  'motor-oil': motorOilPage, freight: freightPage, state: statePage, brand: brandPage,
};

/** ANTT publishes at its own host and inside gov.br. */
const isAntt = ({ url }) => /^https:\/\/(?:[^/]+\.antt\.gov\.br|www\.gov\.br\/antt)\//.test(url);

/** Date and link of the file each page was built from. */
function sourceLine(dataset, data, locale, area) {
  const s = strings(locale);
  const at = (iso) => formatDateLong(iso, locale);
  const link = (url, label) => external(url, esc(label));
  switch (dataset) {
    case 'tolls': case 'state':
      return `${text(locale)(dataset === 'state' && !stateOf(data, area).antt ? 'source.tollsMap' : 'source.tolls', { date: at(data.tolls.generated_on) })} ${link('https://www.openstreetmap.org/copyright', '© OpenStreetMap contributors')} · ${link(ODBL_URL, 'ODbL 1.0')}`;
    case 'free-flow':
      return `${text(locale)('source.operators', { date: at(data.operators.generated_on) })} ${link('https://www.openstreetmap.org/copyright', '© OpenStreetMap contributors')} · ${link(ODBL_URL, 'ODbL 1.0')}`;
    case 'phones': return text(locale)('source.operators', { date: at(data.operators.generated_on) });
    case 'economy': case 'brand': return `${text(locale)('source.economy', { edition: data.vehicles.edition })} ${link(data.vehicles.source_url, s('source.open'))}`;
    case 'energy': return `${text(locale)('source.energy')} ${link(data.energy.source_url, s('source.open'))}`;
    case 'motor-oil': return `${text(locale)('source.motorOil')} ${link(data.motorOils.source_url, s('source.open'))}`;
    case 'freight': return `${esc(s('source.freight', { act: data.freight.act, date: at(data.freight.effective_from) }))} ${link(data.freight.source_url, s('source.open'))}`;
    default: throw new Error(`unknown road dataset ${dataset}`);
  }
}

function pageStrings(locale) {
  const { price: prices, status, kind, fuel, search: finder, tolls, economy, motorOil } = locale.messages.roads;
  return {
    decimal: locale.decimal,
    iso: locale.code === 'en',
    price: prices,
    status,
    kind,
    fuel,
    search: finder,
    tolls: [tolls.colName, tolls.colCar, tolls.colMoto, tolls.colAxle, tolls.colStatus],
    vehicles: [economy.colVersion, economy.colFuel, economy.colEthanol, economy.colGasoline, economy.colParity],
    oils: [motorOil.colBrand, motorOil.colSamples, motorOil.colFailed, motorOil.colRate, motorOil.colLast],
    fewSamples: motorOil.fewSamples,
    data: { tolls: '/assets/road-tolls.json', vehicles: '/assets/road-vehicles.json', oils: '/assets/road-oils.json' },
  };
}

function datasetNode(data, locale, origin, url) {
  return {
    '@type': 'Dataset',
    '@id': `${url}#dataset`,
    name: t(locale, 'roads.openData.name'),
    description: t(locale, 'roads.openData.description'),
    url,
    license: ODBL_URL,
    isAccessibleForFree: true,
    creditText: data.tolls.attribution,
    dateModified: data.tolls.generated_on,
    spatialCoverage: 'BR',
    // Field names of the published file, whose prices are whole centavos.
    variableMeasured: [['car', 'colCar'], ['moto', 'colMoto'], ['axle', 'colAxle']].map(([name, column]) => ({
      '@type': 'PropertyValue', name, description: t(locale, `roads.tolls.${column}`), unitText: 'centavos de real',
    })),
    creator: publisherNode(origin, locale),
    distribution: [['json', 'application/json'], ['csv', 'text/csv']].map(([extension, encodingFormat]) => ({
      '@type': 'DataDownload', encodingFormat, contentUrl: `${origin}/${OPEN_DATA_DIR}/abastevo-pedagios.${extension}`,
    })),
  };
}

export function renderRoad(site, entry, origin, locale) {
  const data = site.roads;
  const dataset = entry.dataset;
  const url = `${origin}${entry.route}`;
  const parent = entry.parent ? site.registry.get(entry.parent) : null;
  const crumbs = [homeCrumb(locale), ...(parent ? [{ name: parent.headline, route: parent.route }] : []), { name: entry.headline, route: entry.route }];
  const tollHub = site.localizedRoute('/pedagios/', locale.code);
  const context = {
    site,
    data,
    entry: { ...entry, site, html: entry.html ? `<div class="legal-article road-prose">\n${entry.html}\n</div>` : '' },
    locale,
    stateRoute: (uf) => `${tollHub}${uf.toLowerCase()}/`,
    brandRoute: (slug) => `/consumo-de-carros/${slug}/`,
  };
  const page = RENDERERS[dataset](context);
  // Pages built from the data have no prose of their own: they cite what the
  // parent cites, without ANTT in a state where it has no data.
  const cited = entry.sources ?? parent?.sources ?? [];
  const sources = dataset === 'state' && !stateOf(data, entry.area).antt ? cited.filter((source) => !isAntt(source)) : cited;
  const graph = [
    {
      '@type': parent || !['tolls', 'economy'].includes(dataset) ? 'WebPage' : 'CollectionPage',
      '@id': `${url}#webpage`,
      url,
      name: entry.title,
      description: entry.description,
      inLanguage: locale.htmlLang,
      dateModified: entry.lastmod,
      isPartOf: { '@id': `${origin}/#website` },
      publisher: publisherNode(origin, locale),
      ...(sources.length > 0 ? { citation: sources.map((source) => ({ '@type': 'CreativeWork', name: source.name, url: source.url })) } : {}),
    },
    ...(dataset === 'tolls' ? [datasetNode(data, locale, origin, url)] : []),
    breadcrumbNode(crumbs, origin, url),
  ];
  const stale = staleBanner(entry, locale);
  const main = `${breadcrumbNav(crumbs, locale)}
      <article class="road-doc" data-road-page>
        <header class="road-head">
          <h1>${esc(entry.headline)}</h1>
          <p>${esc(entry.summary)}</p>
        </header>
        ${stale}${page.stats}
        ${page.body.filter(Boolean).join('\n        ')}
        ${entry.related ? section('veja-tambem', t(locale, 'roads.more'), linkList(site, entry.related, locale)) : ''}
        <section class="road-source">
          <h2>${esc(t(locale, 'roads.source.title'))}</h2>
          <p>${sourceLine(dataset, data, locale, entry.area)}</p>
          <p>${esc(t(locale, 'roads.source.independent'))}</p>
          ${entry.dateModified ? datesLine(site, entry, locale, { published: false }) : ''}
        </section>
        ${page.scripts ? roadDataScript(pageStrings(locale)) : ''}
      </article>`;
  return documentHtml({
    head: headHtml({
      origin,
      route: entry.route,
      title: entry.title,
      description: entry.description,
      imageAlt: entry.headline,
      jsonLd: { '@context': 'https://schema.org', '@graph': graph },
      styles: ['/assets/roads.css'],
      scripts: page.scripts ? ['/assets/road-pages.js'] : [],
      locale,
      robots: entry.stale ? 'noindex,follow' : undefined,
      canonical: !entry.stale,
    }),
    bodyClass: 'landing-home learning-page road-page',
    main,
    locale,
  });
}

/** Licence and attribution that travel with the downloadable toll base. */
export function openDataLicense(data, origin) {
  return `Base de pedágios do Brasil - abastevo
Gerada em / generated on: ${data.tolls.generated_on}
Página / page: ${origin}/pedagios/

LICENÇA / LICENSE
Open Database License (ODbL) 1.0
${ODBL_URL}

ATRIBUIÇÃO / ATTRIBUTION
${data.tolls.attribution}
© OpenStreetMap contributors - https://www.openstreetmap.org/copyright

Ao usar esta base, mantenha a atribuição acima. Se você publicar uma base
derivada dela, publique-a sob a mesma licença.
When you use this database, keep the attribution above. A database derived
from it that you make public must be offered under the same licence.

CAMPOS / FIELDS
Preços em centavos de real; campo vazio ou null = não publicado.
Prices in centavos of a Brazilian real; empty or null = not published.
car, moto: carro e moto / car and motorcycle
axle: por eixo de veículo comercial / per axle of a commercial vehicle
*_weekend: sábado e domingo, quando publicado / Saturday and Sunday, if published
price_status: OFFICIAL, COMMUNITY, UNCONFIRMED, UNKNOWN
by_distance: cobrado pela distância percorrida / charged by distance travelled
`;
}
