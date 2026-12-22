// Building blocks shared by the guide and calculator pages: the side list of
// subjects, the bottom sheet that replaces it on phones and the guide rows.
// Callers pass translated plain text; everything is escaped here.

import { escapeHtml as esc } from './markdown.mjs';

export const icon = (body, className) => `<svg class="${className}" aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">${body}</svg>`;

export const TOOL_ICONS = {
  'etanol-ou-gasolina': '<path d="M12 3s6.500 7 6.500 11.500a6.500 6.500 0 0 1-13 0C5.500 10 12 3 12 3Z"/>',
  'custo-de-viagem': '<path d="M6 21c-2-2.500-3-3.900-3-5.500a3 3 0 0 1 6 0c0 1.600-1 3-3 5.500ZM18 12c-2-2.500-3-3.900-3-5.500a3 3 0 0 1 6 0c0 1.600-1 3-3 5.500Z"/><path d="M9 20c4 1 7-.500 6-3s-3-3-2-5.500c.3-.800 1-1.300 2-1.500"/>',
  'calculadora-de-frete': '<path d="M2 6h12v11H9M5 17H2V6m12 4h4l4 4v3h-3m-4 0h-1"/><circle cx="7" cy="17.500" r="2"/><circle cx="17" cy="17.500" r="2"/>',
  'consumo-medio': '<path d="M3.500 18a9.500 9.500 0 1 1 17 0z"/><path d="m12 14 4-4M6 13h.010M8 9h.010M12 7.500h.010"/>',
  'custo-por-km': '<path d="M9 2v5m6-5v5M6 7h12v3a6 6 0 0 1-12 0zM12 16v6"/>',
  'encher-o-tanque': '<path d="M4 21V5a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v16M3 21h12M6.500 7h5M14 10h2a2 2 0 0 1 2 2v5a1.500 1.500 0 0 0 3 0V9l-3-3"/>',
};

const SEARCH_ICON = '<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>';
const CLOSE_ICON = '<path d="M6 6l12 12M18 6 6 18"/>';
const FILTER_ICON = '<path d="M4 8h9m4 0h3M4 16h3m4 0h9"/><circle cx="15" cy="8" r="2"/><circle cx="9" cy="16" r="2"/>';
const CHEVRON_ICON = '<path d="m6 9 6 6 6-6"/>';
const CHECK_ICON = '<path d="m5 12.500 4.500 4.500L19 7.500"/>';
const ARROW_ICON = '<path d="M5 12h14M13 6l6 6-6 6"/>';

// Guide thumbnails, keyed by the pt-BR route that translations share. Add a
// file declared in static/assets/art/provenance.json to give a guide a photo;
// guides without one show their line icon.
const GUIDE_THUMBNAILS = {
  '/guias/como-e-formado-o-preco-da-gasolina/': { file: 'guide-thumb-nozzles-227w.d16ab153.webp', width: 227, height: 131 },
  '/guias/icms-sobre-combustiveis/': { file: 'guide-thumb-receipt-227w.38c5595e.webp', width: 227, height: 131 },
  '/guias/precos-diferentes-entre-cidades/': { file: 'guide-thumb-station-227w.9544d7cc.webp', width: 227, height: 131 },
  '/guias/etanol-ou-gasolina/': { file: 'guide-pumps-480w.bdc1b4e4.webp', width: 480, height: 259 },
};

const GUIDE_ICONS = {
  '/guias/pesquisa-anp/': '<path d="M4 20V4m0 16h16M8 16v-4m4 4V8m4 8v-6"/>',
  '/guias/como-ler-precos/': '<path d="M3 12V4h8l10 10-7 7z"/><path d="M7.500 8.500h.010"/>',
  '/guias/combustivel-adulterado/': '<path d="M12 4 2.500 20h19z"/><path d="M12 10v4m0 3h.010"/>',
  '/guias/como-calcular-consumo-medio/': TOOL_ICONS['consumo-medio'],
  '/guias/como-economizar-combustivel/': '<path d="M5 19c0-9 5-14 15-14 0 10-5 14-11 14-2 0-4-1-4-3m0 5c2-5 5-8 9-10"/>',
  '/guias/diesel-s10-ou-s500/': '<path d="M3 6h11v10H3zM14 10h4l3 3v3h-7"/><circle cx="7" cy="17" r="2"/><circle cx="17" cy="17" r="2"/>',
  '/guias/direitos-do-consumidor-no-posto/': '<path d="M12 3 4 6v6c0 5 3.500 7.500 8 9 4.500-1.500 8-4 8-9V6z"/><path d="m8.500 12 2.500 2.500 4.500-5"/>',
  '/guias/gasolina-comum-ou-aditivada/': `${TOOL_ICONS['etanol-ou-gasolina']}<path d="M9.500 14h5M12 11.500v5"/>`,
  '/guias/gnv-compensa/': '<path d="M12 3c1 4 6 6 6 11a6 6 0 0 1-12 0c0-2 1-4 2-5 0 2 1 3 2 3 0-3 0-6 2-9Z"/>',
};

export function guideRow(entry) {
  const key = entry.translationOf || entry.route;
  const photo = GUIDE_THUMBNAILS[key];
  const thumb = photo
    ? `<span class="guide-thumb"><img src="/assets/art/${photo.file}" width="${photo.width}" height="${photo.height}" alt="" loading="lazy" decoding="async"></span>`
    : `<span class="guide-thumb">${icon(GUIDE_ICONS[key] || TOOL_ICONS['encher-o-tanque'], 'guide-icon')}</span>`;
  const keywords = [entry.primaryQuery, ...(entry.tags || []).map((tag) => tag.replaceAll('-', ' '))].filter(Boolean).join(' ');
  return `<li data-guide data-keywords="${esc(keywords)}"><a class="guide-row" href="${esc(entry.route)}">${thumb}<span class="guide-copy"><strong>${esc(entry.title)}</strong><span>${esc(entry.summary || entry.description || '')}</span></span>${icon(ARROW_ICON, 'guide-arrow')}</a></li>`;
}

export function guideGroup(slug, name, members, id = slug) {
  return `<section class="guide-group" data-group="${esc(slug)}">
              <h2 id="${esc(id)}">${esc(name)}</h2>
              <ul class="guide-list">
                ${members.map(guideRow).join('\n                ')}
              </ul>
            </section>`;
}

/**
 * One entry of a side list or of its bottom sheet. `key` is the data
 * attribute scripts read (`category` or `calc`).
 */
function sideLink(item, inSheet) {
  const data = item.key ? ` data-${item.key}="${esc(item.value)}"` : '';
  const current = item.current ? ` aria-current="${item.current}"` : '';
  const lang = item.hreflang ? ` hreflang="${esc(item.hreflang)}"` : '';
  const lead = item.icon ? icon(item.icon, 'side-icon') : '';
  return `<li><a href="${esc(item.href)}"${lang}${data}${current}>${lead}<span>${esc(item.label)}</span>${inSheet ? icon(CHECK_ICON, 'side-check') : ''}</a></li>`;
}

export const sideList = (items) => `<ul class="side-list">
                ${items.map((item) => sideLink(item, false)).join('\n                ')}
              </ul>`;

/** The phone selector that opens the sheet, plus the sheet itself. */
export function sheetButton(id, label, iconBody = FILTER_ICON) {
  return `<button type="button" class="side-picker" data-sheet-open="${id}" aria-haspopup="dialog">${icon(iconBody, 'side-icon')}<span data-picker-label>${esc(label)}</span>${icon(CHEVRON_ICON, 'side-chevron')}</button>`;
}

export function bottomSheet(id, title, closeLabel, items) {
  return `<dialog class="sheet" id="${id}" aria-labelledby="${id}-titulo">
          <div class="sheet-box">
            <div class="sheet-top" data-sheet-drag>
              <span class="sheet-grip" aria-hidden="true"></span>
              <p class="sheet-title" id="${id}-titulo">${esc(title)}</p>
              <button type="button" class="sheet-close" data-sheet-close aria-label="${esc(closeLabel)}">${icon(CLOSE_ICON, 'side-icon')}</button>
            </div>
            <ul class="sheet-list">
              ${items.map((item) => sideLink(item, true)).join('\n              ')}
            </ul>
          </div>
        </dialog>`;
}

/** Title and lead, with the guide search beside them when `search` is given. */
export function browseHead({ tag = 'h1', title, lead, search }) {
  const field = search ? `
          <div class="browse-search" hidden>
            <label class="sr-only" for="${search.id || 'busca-guias'}">${esc(search.label)}</label>
            ${icon(SEARCH_ICON, 'search-icon')}
            <input id="${search.id || 'busca-guias'}" type="search" placeholder="${esc(search.label)}" autocomplete="off" enterkeyhint="search">
            <button type="button" class="search-clear" data-search-clear aria-label="${esc(search.clear)}" hidden>${icon(CLOSE_ICON, 'side-icon')}</button>
          </div>` : '';
  return `<div class="browse-head">
          <div>
            <${tag} class="browse-title">${esc(title)}</${tag}>
            <p class="browse-lead">${esc(lead)}</p>
          </div>${field}
        </div>`;
}

/** Turns each `<h2>` of an authored calculator page into a closed section. */
export function collapsibleSections(html) {
  // A page may open on a heading, so the first piece is not always an intro.
  return html.split(/(?=<h2 id=")/).map((section) => {
    if (!section.startsWith('<h2 id="')) return section;
    const end = section.indexOf('</h2>') + '</h2>'.length;
    return collapsible(section.slice(0, end), section.slice(end));
  }).join('');
}

export function collapsible(heading, body) {
  return `<section class="calc-section"><details><summary>${heading}</summary><div class="calc-section-body">${body}</div></details></section>`;
}
