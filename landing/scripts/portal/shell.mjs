// The frame of every signed-in portal: black strip, black menu and the search
// over all functions (B-BR-PORTAL-01). Each portal gives its own menu and gets
// markup, styles and script from here, so none keeps a copy.
// Contract: docs/product/portal-design-system.md.
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = path.dirname(fileURLToPath(import.meta.url));

/** Files that a portal serves as they are. */
export const PORTAL_FILES = ['portal.css', 'portal.js'];
export function portalFile(name) {
  if (!PORTAL_FILES.includes(name)) throw new Error(`Undeclared portal file: ${name}`);
  return fs.readFileSync(path.join(HERE, name));
}

// One stroke, 24 by 24. The name says the drawing, not the section.
const ICONS = {
  home: 'M3 10.5 12 3l9 7.5V20a1 1 0 0 1-1 1h-5v-7H9v7H4a1 1 0 0 1-1-1z',
  flag: 'M5 21V4h13l-2.5 4.5L18 13H5',
  pin: 'M12 21s7-6.2 7-11.5a7 7 0 0 0-14 0C5 14.8 12 21 12 21zM12 12a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5z',
  chat: 'M4 5h16v11H9l-5 4z',
  check: 'M9 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM2 20.5c0-3.9 3.1-6 7-6s7 2.1 7 6M16 11l2 2 4-4',
  calendar: 'M4 5.5h16V21H4zM4 10.5h16M8 3v5M16 3v5M8 15h3',
  user: 'M12 12a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM4 21c0-4.4 3.6-7 8-7s8 2.6 8 7',
  building: 'M5 21V4h9v17M14 9h5v12M3 21h18M8 8h3M8 12h3M8 16h3',
  help: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 15.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM5.6 5.6l3.9 3.9M14.5 14.5l3.9 3.9M18.4 5.6l-3.9 3.9M9.5 14.5l-3.9 3.9',
  link: 'M9 15l6-6M11 6l2-2a4.2 4.2 0 0 1 6 6l-2 2M13 18l-2 2a4.2 4.2 0 0 1-6-6l2-2',
  chart: 'M5 20V11M11 20V4M17 20v-7M3 20h18',
  pulse: 'M3 12h4l3-8 4 16 3-8h4',
  team: 'M9 11.5a3.5 3.5 0 1 0 0-7 3.5 3.5 0 0 0 0 7zM2.5 20c0-3.6 2.9-5.5 6.5-5.5s6.5 1.9 6.5 5.5M16 4.8a3.5 3.5 0 0 1 0 6.4M18 14.9c2.2.7 3.5 2.4 3.5 5.1',
  list: 'M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01',
  gear: 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6zM12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.2 2.2M16.2 16.2l2.2 2.2M18.4 5.6l-2.2 2.2M7.8 16.2l-2.2 2.2',
  truck: 'M3 6h11v11H3zM14 10h4l3 3.5V17h-7M7 20a2 2 0 1 0 0-4 2 2 0 0 0 0 4zM17 20a2 2 0 1 0 0-4 2 2 0 0 0 0 4z',
  card: 'M3 6h18v12H3zM3 10h18M7 15h4',
  shield: 'M12 21c5-2.2 8-5.6 8-10V5.5L12 3 4 5.5V11c0 4.4 3 7.8 8 10zM8.5 12l2.5 2.5 4.5-5',
  coin: 'M12 21a9 9 0 1 0 0-18 9 9 0 0 0 0 18zM12 16.5a4.5 4.5 0 1 0 0-9 4.5 4.5 0 0 0 0 9z',
  key: 'M8 19a4 4 0 1 0 0-8 4 4 0 0 0 0 8zM11 12l8-8M16 7l3 3M13.5 9.5l2 2',
  book: 'M5 4h13v16H6.5A1.5 1.5 0 0 1 5 18.5zM5 18.5A1.5 1.5 0 0 1 6.5 17H18M9 8h5',
  play: 'M7 4l12 8-12 8z',
  plus: 'M12 5v14M5 12h14',
  search: 'M11 18a7 7 0 1 0 0-14 7 7 0 0 0 0 14zM16 16l5 5',
  menu: 'M4 7h16M4 12h16M4 17h16',
};
export function icon(name) {
  if (!ICONS[name]) throw new Error(`Unknown portal icon: ${name}`);
  return `<svg class="portal-icon" viewBox="0 0 24 24" aria-hidden="true"><path d="${ICONS[name]}"/></svg>`;
}

const escape = (value) => String(value).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/"/g, '&quot;');
const attributes = (map) => Object.entries(map).filter(([, value]) => value !== undefined && value !== false)
  .map(([name, value]) => (value === true ? ` ${name}` : ` ${name}="${escape(value)}"`)).join('');

/**
 * The black strip. `session` is the portal's own markup: who is in and the
 * sign-out button. The strip shows the rest only while the menu is shown.
 */
export function portalBar({ brand, home, menu, search = 'Buscar em todo o painel', session, hidden = false }) {
  return `<header class="portal-bar"${hidden ? ' hidden' : ''}>
  <button class="portal-menu" type="button" aria-expanded="false" aria-controls="${menu}">${icon('menu')}<span class="portal-sr">Menu</span></button>
  <a class="portal-brand" href="${home}"><img src="${brand}/abastevo-logo.svg" alt="" width="28" height="28"><img src="${brand}/abastevo-wordmark.svg" alt="abastevo" width="128" height="16"></a>
  <div class="portal-search" role="search">
    <label class="portal-field">${icon('search')}<span class="portal-sr">${search}</span><input id="portal-query" type="search" role="combobox" aria-expanded="false" aria-controls="portal-results" aria-autocomplete="list" aria-keyshortcuts="Control+K /" placeholder="${search}" autocomplete="off" autocapitalize="none" spellcheck="false" maxlength="60"></label>
    <div class="portal-found" hidden>
      <p id="portal-total" role="status"></p>
      <ul id="portal-results" role="listbox" aria-label="Funções"></ul>
      <div id="portal-records" role="group" aria-labelledby="portal-records-title" hidden><p id="portal-records-title"></p></div>
    </div>
  </div>
  <div class="portal-session">${session}</div>
</header>`;
}

/** One destination. `view` is the id of the element that the search reads. */
export function portalLink({ href, label, icon: drawing, view, find, records, count, current, hidden, data = {} }) {
  return `<a${attributes({ href, ...data, 'data-view': view, 'data-find': find, 'data-records': records, 'aria-current': current ? 'page' : undefined, hidden })}>${drawing ? icon(drawing) : ''}<span>${label}</span>${count ? `<b class="portal-count" id="${count}" hidden></b>` : ''}</a>`;
}

/**
 * The black menu. A group with `fold` opens and closes and carries the icon of
 * its links: use it when the portal has more than sixteen destinations.
 */
export function portalNav({ id, label, before = '', groups, hidden = true }) {
  const drawn = groups.map(({ label: name, icon: drawing, fold, key, links = [] }) => {
    const body = links.map(portalLink).join('\n');
    const mark = key ? ` data-group="${key}"` : '';
    if (fold) return `<details class="portal-group"${mark}><summary>${icon(drawing)}<span>${name}</span></summary>${body}</details>`;
    return name ? `<div class="portal-group" role="group" aria-label="${name}"${mark}><p>${name}</p>${body}</div>` : `<div class="portal-group"${mark}>${body}</div>`;
  });
  return `<nav class="portal-nav" id="${id}" aria-label="${label}"${hidden ? ' hidden' : ''}>${before}\n${drawn.join('\n')}</nav>`;
}
