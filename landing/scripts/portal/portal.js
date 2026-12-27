// The live part of the portal frame: the search over all functions, the menu
// on small screens and the tabs of a page. Contract:
// docs/product/portal-design-system.md.
//
// The search reads the page itself once, before any record arrives, so a new
// section, button or filter is found without a second list to maintain. It
// sends, stores and logs nothing.

const HEADING = { H1: 1, H2: 2, H3: 3, H4: 4, H5: 5, LEGEND: 7, SUMMARY: 7 };
const GROUPING = 'section, form, details, fieldset, article';
// Buttons that only page, repeat or leave say nothing on their own.
const GENERIC = /^(anterior|próxim|primeir|mais |carregar|tentar|atualizar$|cancelar|fechar|limpar|voltar|recarregar|reenviar|buscar$|filtrar$|procurar$|salvar$|copiar$|enviar$|aplicar$|entrar$|sair$)/i;
const LIMIT = 40;

export const plain = (value) => value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();

const nav = document.querySelector('.portal-nav');
const bar = document.querySelector('.portal-bar');
const input = document.getElementById('portal-query');
const found = bar?.querySelector('.portal-found');
const total = document.getElementById('portal-total');
const list = document.getElementById('portal-results');
const records = document.getElementById('portal-records');
const menu = bar?.querySelector('.portal-menu');

let index = [];
let shown = [];
let picked = 0;
const tabOf = new Map();
const note = document.createElement('p');

function words(node) {
  const copy = node.cloneNode(true);
  for (const part of copy.querySelectorAll('select, input, textarea, svg, .portal-count')) part.remove();
  return copy.textContent.replace(/\s+/g, ' ').trim();
}
// "Motivo (10 a 500 caracteres)" is found and shown as "Motivo".
const short = (value) => value.replace(/\s*\([^)]*\)\s*$/, '').replace(/[:.]$/, '');

function isFilter(control) {
  const form = control.closest('form');
  if (!form) return true;
  return form.matches('[method="get"], [role="search"]') || (form.matches('.inline-form') && !form.querySelector('[required]'));
}

// A heading is named after what follows it.
function kindOf(heading) {
  if (heading.matches('summary, legend')) return 'Ação';
  const wrapper = heading.parentElement.matches(GROUPING) || heading.parentElement.dataset.view !== undefined ? heading : heading.parentElement;
  for (let next = wrapper.nextElementSibling; next; next = next.nextElementSibling) {
    if (/^H[1-5]$/.test(next.nodeName) || next.matches('section')) break;
    const form = next.matches('form') ? next : next.querySelector('form');
    if (form && !isFilter(form)) return 'Ação';
    if (next.matches('ul, ol, table') || next.querySelector('ul, ol, table')) return 'Lista';
    if (next.matches('dl')) return 'Número';
  }
  return 'Seção';
}

/** Every function of the portal, from the menu down to the last field. */
function read() {
  index = [];
  for (const link of nav.querySelectorAll('a')) {
    const section = words(link);
    const group = link.closest('details, [role="group"]');
    const label = group?.matches('details') ? words(group.querySelector('summary')) : group?.getAttribute('aria-label') ?? '';
    const icon = link.querySelector('svg') ?? group?.querySelector('summary svg') ?? null;
    const seen = new Set();
    const add = (node, title, kind, trail, extra = '', apply = null) => {
      if (title.length < 2) return;
      const path = trail.map((step) => step.text).filter(Boolean);
      const key = [...path, title].join('›');
      if (seen.has(key)) return;
      seen.add(key);
      const around = trail.map((step) => `${step.text} ${step.find}`).join(' ');
      index.push({
        node, link, icon, title, kind, apply, path: kind === 'Seção' && node === link ? label : [section, ...path].join(' › '),
        depth: node === link ? 0 : path.length + 1, quick: node.dataset?.quick,
        t: plain(title), own: plain(`${title} ${extra}`), all: plain(`${label} ${section} ${around} ${title} ${extra}`),
      });
    };
    add(link, section, 'Seção', [], link.dataset.find);
    const view = document.getElementById(link.dataset.view ?? '');
    if (view) walk(view, []);

    function walk(box, trail) {
      const about = `${box.dataset.tab ?? ''} ${box.dataset.find ?? ''}`;
      let here = about.trim() && box !== view ? [...trail, { level: 0, text: '', find: about }] : trail;
      for (const node of box.children) {
        if (node.matches('script, template, [data-find="off"]')) continue;
        const level = HEADING[node.nodeName];
        const title = short(words(node));
        const find = node.dataset.find ?? '';
        if (level) {
          here = here.filter((step) => step.level < level);
          // The page title repeats the menu: it adds words, not an entry.
          if (level === 1 || plain(title) === plain(section)) { here = [...here, { level, text: '', find }]; continue; }
          add(node, title, kindOf(node), here, find);
          here = [...here, { level, text: title, find }];
        } else if (node.nodeName === 'BUTTON') {
          if (!GENERIC.test(title)) add(node, title, 'Ação', here, find);
        } else if (node.nodeName === 'LABEL') {
          field(node, title, find, here);
        } else if (node.nodeName === 'DT') {
          add(node, title, 'Número', here, find);
        } else if (node.matches('th[scope="col"]')) {
          add(node, title, 'Número', here, find);
        } else {
          const inner = walk(node, here);
          if (!node.matches(GROUPING)) here = inner;
        }
      }
      return here;
    }
    function field(node, title, find, trail) {
      const control = node.control;
      if (!control || control.readOnly || control.type === 'password') return;
      const options = control.nodeName === 'SELECT' ? [...control.options].filter((option) => option.value !== '') : [];
      const filter = isFilter(control);
      add(control, title, filter ? 'Filtro' : 'Campo', trail, `${find} ${options.map((option) => option.text).join(' ')}`);
      if (!filter || options.length > 20) return;
      for (const option of options) add(control, `${title}: ${option.text}`, 'Filtro', trail, '', option.value);
    }
  }
}

// The menu already hides what this person may not open; a portal marks the
// parts of a page the same way with data-denied.
const allowed = (item) => !item.link.hidden && !item.node.closest('[data-denied="true"]');

export function search(items, query) {
  const wanted = plain(query.trim());
  const parts = wanted.split(/\s+/);
  const score = (item) => {
    if (!parts.every((part) => item.all.includes(part))) return 0;
    const has = (where) => parts.every((part) => where.includes(part));
    return (item.t.startsWith(wanted) ? 8 : 0) + (has(item.t) ? 4 : 0) + (has(item.own) ? 3 : 0) + 1 - item.depth * 0.1;
  };
  return items.map((item) => [score(item), item]).filter(([points]) => points > 0).sort((a, b) => b[0] - a[0]).map(([, item]) => item);
}

function hint(item) {
  if (item.node === item.link) return item.path;
  const veil = item.node.isConnected && item.node.closest('[hidden]');
  const view = document.getElementById(item.link.dataset.view);
  return veil && veil !== view && view.contains(veil) ? `${item.path} · com um registro aberto` : item.path;
}

function draw() {
  const query = input.value.trim();
  const all = index.filter(allowed);
  const quick = all.filter((item) => item.quick !== undefined).sort((a, b) => Number(a.quick) - Number(b.quick));
  const hits = query ? search(all, query) : quick.length ? quick : all.filter((item) => item.depth === 0).slice(0, 8);
  shown = hits.slice(0, LIMIT);
  picked = Math.min(picked, Math.max(shown.length - 1, 0));
  total.textContent = !query ? 'Acesso rápido' : hits.length === 0 ? `Nenhuma função com “${query}”` : hits.length === 1 ? '1 função'
    : hits.length > LIMIT ? `${hits.length} funções. Estas são as ${LIMIT} mais próximas.` : `${hits.length} funções`;
  const wanted = plain(query);
  list.replaceChildren(...shown.map((item, position) => {
    const row = document.createElement('li');
    row.id = `portal-result-${position}`;
    row.setAttribute('role', 'option');
    if (item.icon) row.append(item.icon.cloneNode(true));
    const lines = document.createElement('div'), title = document.createElement('strong'), path = document.createElement('small'), kind = document.createElement('em');
    const at = wanted ? item.t.indexOf(wanted) : -1;
    if (at < 0) title.textContent = item.title;
    else {
      const mark = document.createElement('mark');
      mark.textContent = item.title.slice(at, at + wanted.length);
      title.append(item.title.slice(0, at), mark, item.title.slice(at + wanted.length));
    }
    path.textContent = hint(item) || 'Abrir a seção';
    kind.textContent = item.kind;
    lines.append(title, path);
    row.append(lines, kind);
    row.addEventListener('click', () => open(item));
    row.addEventListener('pointermove', () => { if (picked !== position) { picked = position; select(); } });
    return row;
  }));
  select();
  drawRecords(query);
}

// "Procurar nos registros": the page's own search box, filled in and sent.
function drawRecords(query) {
  const targets = query ? [...nav.querySelectorAll('a[data-records]:not([hidden])')] : [];
  records.hidden = targets.length === 0;
  document.getElementById('portal-records-title').textContent = `Procurar “${query}” nos registros`;
  for (const old of records.querySelectorAll('button')) old.remove();
  for (const link of targets) {
    const go = document.createElement('button');
    go.type = 'button';
    const icon = link.querySelector('svg');
    if (icon) go.append(icon.cloneNode(true));
    go.append(words(link));
    go.addEventListener('click', () => {
      const box = document.getElementById(link.dataset.records);
      close();
      visit(link);
      if (!box) return;
      tabOf.get(box.closest('[data-tab-part]'))?.();
      box.value = query;
      box.focus();
      box.form?.requestSubmit();
    });
    records.append(go);
  }
}

function select() {
  [...list.children].forEach((row, position) => row.setAttribute('aria-selected', String(position === picked)));
  const row = list.children[picked];
  if (row && !found.hidden) input.setAttribute('aria-activedescendant', row.id); else input.removeAttribute('aria-activedescendant');
  row?.scrollIntoView({ block: 'nearest' });
}

function show() {
  if (found.hidden) { found.hidden = false; input.setAttribute('aria-expanded', 'true'); }
  draw();
}
function close() {
  found.hidden = true;
  input.setAttribute('aria-expanded', 'false');
  input.removeAttribute('aria-activedescendant');
  input.value = '';
  picked = 0;
  list.replaceChildren();
  for (const old of records.querySelectorAll('button')) old.remove();
  document.getElementById('portal-records-title').textContent = '';
}

// The portal's own link does the navigation, with its own checks. A page that
// is already open is not opened again: that would drop what is on it.
function visit(link) {
  toggleMenu(false);
  if (link.getAttribute('aria-current') !== 'page') link.click();
}

function open(item) {
  close();
  const here = item.link.getAttribute('aria-current') === 'page';
  visit(item.link);
  if (item.node === item.link) {
    // Nothing opens when the page is this one already: go to its title.
    const title = here && [...document.querySelectorAll(`#${item.link.dataset.view} :is(h1, h2)`)].find((heading) => heading.getClientRects().length > 0);
    if (title) { title.tabIndex = -1; title.focus({ preventScroll: true }); scrollTo(0, 0); }
    return;
  }
  requestAnimationFrame(() => {
    const view = document.getElementById(item.link.dataset.view);
    if (!view) return;
    let target = item.node.isConnected && view.contains(item.node) ? item.node : null;
    tabOf.get(target?.closest('[data-tab-part]'))?.();
    for (let box = target?.closest('details'); box && view.contains(box); box = box.parentElement.closest('details')) box.open = true;
    const waiting = !target || target.closest('[hidden]');
    if (waiting) {
      let box = target;
      while (box?.closest('[hidden]')) box = box.closest('[hidden]').parentElement;
      // Not every record is inside a part of the page.
      const part = box && view.contains(box) ? box.closest('section, form') : null;
      const near = part && view.contains(part) ? part : view;
      target = [...near.querySelectorAll('h1, h2, h3'), ...view.querySelectorAll('h1, h2, h3')].find((heading) => heading.getClientRects().length > 0);
      note.textContent = `“${item.title}” aparece aqui depois que você abre um registro.`;
    }
    if (!target) return;
    if (item.apply !== null && !waiting && !target.disabled) {
      target.value = item.apply;
      target.dispatchEvent(new Event('change', { bubbles: true }));
    }
    if (!target.matches('input, select, textarea, button, summary, a')) target.tabIndex = -1;
    target.focus({ preventScroll: true });
    target.scrollIntoView({ block: target.matches('h1, h2, h3, h4, h5') ? 'start' : 'center' });
  });
}

function toggleMenu(on) {
  nav.toggleAttribute('data-open', on);
  menu.setAttribute('aria-expanded', String(on));
}

/**
 * Tabs over the parts of a page. A part with data-tab starts one; the parts
 * after it (a detail that opens from its list) go along. data-tab="*" is
 * always shown.
 */
function tabs(view) {
  const groups = [];
  for (const part of view.children) {
    if (!part.matches('section')) continue;
    const name = part.dataset.tab;
    if (name === '*') continue;
    if (name !== undefined) groups.push({ name, parts: [part] });
    else groups.at(-1)?.parts.push(part);
  }
  if (groups.length < 2) return;
  const strip = document.createElement('div');
  strip.className = 'portal-tabs';
  // The part says its own name, under its title.
  strip.dataset.find = 'off';
  strip.setAttribute('role', 'tablist');
  strip.setAttribute('aria-label', `Partes de ${words(view.querySelector('h1, h2'))}`);
  let current = 0;
  const buttons = groups.map(({ name, parts }, position) => {
    const button = document.createElement('button');
    button.type = 'button';
    button.textContent = name;
    button.setAttribute('role', 'tab');
    if (!parts[0].id) parts[0].id = `${view.id}-part-${position}`;
    button.setAttribute('aria-controls', parts[0].id);
    button.addEventListener('click', () => choose(position));
    strip.append(button);
    for (const part of parts) { part.dataset.tabPart = ''; tabOf.set(part, () => choose(position)); }
    return button;
  });
  function choose(position) {
    current = position;
    groups.forEach(({ parts }, at) => {
      buttons[at].hidden = parts[0].hidden;
      buttons[at].setAttribute('aria-selected', String(at === current));
      buttons[at].tabIndex = at === current ? 0 : -1;
      for (const part of parts) part.toggleAttribute('data-off', at !== current);
    });
  }
  const settle = () => {
    const first = groups.findIndex(({ parts }) => !parts[0].hidden);
    choose(groups[current].parts[0].hidden && first >= 0 ? first : current);
  };
  strip.addEventListener('keydown', (event) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
    if (!step) return;
    event.preventDefault();
    let next = current;
    do next = (next + step + groups.length) % groups.length; while (buttons[next].hidden && next !== current);
    choose(next);
    buttons[next].focus();
  });
  // Permissions hide a part; opening a record shows its detail, in its tab.
  const watch = new MutationObserver((changes) => {
    const opened = changes.map(({ target }) => target).find((part) => !part.hidden && !groups.some(({ parts }) => parts[0] === part));
    if (opened) tabOf.get(opened)?.(); else settle();
  });
  for (const { parts } of groups) for (const part of parts) watch.observe(part, { attributes: true, attributeFilter: ['hidden'] });
  groups[0].parts[0].before(strip);
  settle();
}

function start() {
  for (const view of document.querySelectorAll('[data-tabs]')) tabs(view);
  read();
  let last = null;
  const follow = () => {
    const link = nav.querySelector('a[aria-current="page"]');
    if (link && link !== last) {
      const group = link.closest('details');
      for (const other of nav.querySelectorAll('details')) other.open = other === group;
      if (last) link.scrollIntoView({ block: 'nearest' });
      last = link;
    }
    if (nav.hidden) { close(); toggleMenu(false); note.textContent = ''; }
  };
  new MutationObserver(follow).observe(nav, { attributes: true, subtree: true, attributeFilter: ['aria-current', 'hidden'] });
  follow();
}

if (nav && bar) {
  note.className = 'portal-note';
  note.setAttribute('role', 'status');
  document.body.append(note);
  input.addEventListener('focus', show);
  input.addEventListener('input', () => { picked = 0; show(); });
  input.addEventListener('keydown', (event) => {
    if (event.isComposing) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[event.key];
    if (step) {
      event.preventDefault();
      if (found.hidden) { show(); return; }
      picked = Math.max(0, Math.min(shown.length - 1, picked + step));
      select();
    } else if (event.key === 'Enter') {
      event.preventDefault();
      if (shown[picked]) open(shown[picked]);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      close();
    }
  });
  const box = bar.querySelector('.portal-search');
  box.addEventListener('focusout', (event) => { if (!box.contains(event.relatedTarget)) close(); });
  // A click on a result must not take the focus out before it is read.
  found.addEventListener('pointerdown', (event) => { if (!event.target.closest('button')) event.preventDefault(); });
  menu.addEventListener('click', () => toggleMenu(!nav.hasAttribute('data-open')));
  // The menu may hold a form, such as the choice of a company.
  nav.addEventListener('submit', () => toggleMenu(false));
  // Closed before the portal's own handler: it moves the focus to the page,
  // which is hidden while the menu is open.
  nav.addEventListener('click', (event) => { if (event.target.closest('a')) { toggleMenu(false); note.textContent = ''; } }, true);
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && nav.hasAttribute('data-open')) { toggleMenu(false); menu.focus(); return; }
    const typing = event.target.closest?.('input, select, textarea, [contenteditable]');
    const wanted = (event.key === 'k' && (event.ctrlKey || event.metaKey)) || (event.key === '/' && !typing);
    if (wanted && !nav.hidden) { event.preventDefault(); input.focus(); }
  });
  document.addEventListener('pointerdown', (event) => { if (!found.contains(event.target)) note.textContent = ''; });
  // The portal says when its pages exist, and when the company or the person
  // changes. Both happen before any record is on the page.
  document.addEventListener('portal:ready', start, { once: true });
  document.addEventListener('portal:reset', () => { close(); note.textContent = ''; });
}
