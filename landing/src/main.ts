/**
 * abastevo landing page progressive enhancement.
 * Essential content and navigation work completely without JavaScript.
 */

// Search text without case or accents.
const plain = (text: string): string => text.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().trim();

// The pages are marked at build time; a section of the home, such as the app,
// is current only while it is the one being read (B-BR-SEO-76).
function setupNavigationHighlight(): void {
  if (typeof window === 'undefined' || !('IntersectionObserver' in window)) {
    return;
  }

  const links = Array.from(document.querySelectorAll<HTMLAnchorElement>(':is(.topnav, .site-nav) a[href*="#"]'))
    .filter((link) => link.origin === location.origin && link.pathname === location.pathname);
  const sections = new Set(links
    .map((link) => document.getElementById(link.hash.slice(1)))
    .filter((el): el is HTMLElement => el !== null));
  if (sections.size === 0) {
    return;
  }

  const observer = new IntersectionObserver(
    (entries) => {
      for (const { target, isIntersecting } of entries) {
        for (const link of links) {
          if (link.hash !== `#${target.id}`) continue;
          if (isIntersecting) link.setAttribute('aria-current', 'location');
          else link.removeAttribute('aria-current');
        }
      }
    },
    { rootMargin: '-20% 0px -70% 0px', threshold: 0 },
  );

  for (const section of sections) {
    observer.observe(section);
  }
}

function setupCopyHelper(): void {
  const copyButtons = document.querySelectorAll<HTMLButtonElement>('[data-copy-target]');
  for (const btn of copyButtons) {
    const status = btn.parentElement?.querySelector<HTMLElement>('[data-copy-status]');
    const manual = btn.parentElement?.querySelector<HTMLInputElement>('[data-copy-manual]');
    const original = btn.textContent;
    let timer: number | undefined;
    let attempt = 0;
    if (status) btn.hidden = false;
    btn.addEventListener('click', async () => {
      const targetSelector = btn.getAttribute('data-copy-target');
      if (!targetSelector) return;
      const targetEl = document.querySelector<HTMLAnchorElement | HTMLElement>(targetSelector);
      const textToCopy = targetEl instanceof HTMLAnchorElement ? targetEl.href : targetEl?.textContent?.trim();
      if (!textToCopy) return;

      const current = ++attempt;
      clearTimeout(timer);
      if (manual) manual.hidden = true;
      if (status) {
        status.textContent = '';
        btn.removeAttribute('data-copied');
      }
      try {
        await navigator.clipboard.writeText(textToCopy);
      } catch {
        if (current === attempt && manual) {
          manual.value = textToCopy;
          manual.hidden = false;
          manual.focus({ preventScroll: true });
          manual.select();
          if (status) status.textContent = manual.getAttribute('aria-label');
        }
        return;
      }
      if (current !== attempt) return;
      const message = btn.dataset['copySuccess'] || 'Copiado!';
      if (status) {
        status.textContent = message;
        btn.setAttribute('data-copied', '');
      } else {
        btn.setAttribute('aria-live', 'polite');
        btn.textContent = message;
      }
      timer = window.setTimeout(() => {
        if (status) {
          status.textContent = '';
          btn.removeAttribute('data-copied');
        } else btn.textContent = original;
      }, 2000);
    });
  }
}

function setupPageShare(): void {
  const group = document.querySelector<HTMLElement>('[data-page-share]');
  if (!group) return;
  const native = group.querySelector<HTMLButtonElement>('[data-share-native]');
  const copy = group.querySelector<HTMLButtonElement>('[data-share-copy]');
  const fallback = group.querySelector<HTMLAnchorElement>('[data-share-fallback]');
  const field = group.querySelector<HTMLInputElement>('[data-share-url]');
  const status = group.querySelector<HTMLElement>('[data-share-status]');
  if (!native || !copy || !fallback || !field || !status) return;

  // Only the build-time canonical URL can leave the page. The browser URL
  // can include a price comparison, form inputs and search terms.
  const url = field.value;
  const canMoveFocus = (trigger: HTMLElement) =>
    document.activeElement === trigger || document.activeElement === document.body;
  if (typeof navigator.share === 'function') {
    native.hidden = false;
    fallback.hidden = true;
    native.addEventListener('click', async () => {
      status.textContent = '';
      try {
        await navigator.share({ title: document.title, url });
      } catch (error) {
        if (error && typeof error === 'object' && 'name' in error && error.name === 'AbortError') return;
        const restoreFocus = canMoveFocus(native);
        native.hidden = true;
        fallback.hidden = false;
        status.textContent = group.dataset.unavailable ?? '';
        if (restoreFocus) fallback.focus();
      }
    });
  }
  copy.hidden = false;
  copy.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(url);
      status.textContent = group.dataset.copied ?? '';
      field.hidden = true;
    } catch {
      field.hidden = false;
      status.textContent = group.dataset.manual ?? '';
      if (canMoveFocus(copy)) {
        field.focus();
        field.select();
      }
    }
  });
}

function setupBackToTop(): void {
  const backToTopBtn = document.querySelector<HTMLButtonElement>('[data-back-to-top]');
  if (!backToTopBtn) return;

  const prefersReduced = typeof window !== 'undefined' &&
    window.matchMedia &&
    window.matchMedia('(prefers-reduced-motion: reduce)').matches;

  window.addEventListener(
    'scroll',
    () => {
      if (window.scrollY > 400) {
        backToTopBtn.removeAttribute('hidden');
        backToTopBtn.setAttribute('aria-hidden', 'false');
      } else {
        backToTopBtn.setAttribute('hidden', '');
        backToTopBtn.setAttribute('aria-hidden', 'true');
      }
    },
    { passive: true }
  );

  backToTopBtn.addEventListener('click', (e) => {
    e.preventDefault();
    window.scrollTo({
      top: 0,
      behavior: prefersReduced ? 'auto' : 'smooth',
    });
  });
}

function setupMobileNav(): void {
  const toggle = document.querySelector<HTMLDetailsElement>('.nav-toggle');
  if (!toggle) return;
  toggle.querySelectorAll('a').forEach((link) => {
    link.addEventListener('click', () => { toggle.removeAttribute('open'); });
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') toggle.removeAttribute('open');
  });
}

/**
 * App captures open enlarged in a native modal dialog. Without JavaScript the
 * captures stay as plain images. The dialog closes with its button, a click on
 * the blurred backdrop or Escape, and focus returns to the capture.
 */
function setupCaptureZoom(): void {
  const captures = document.querySelectorAll<HTMLImageElement>(
    '.app-gallery img, .tutorial-frame img, .app-capture img',
  );
  if (captures.length === 0 || typeof HTMLDialogElement === 'undefined') return;
  document.querySelector?.('dialog.capture-zoom')?.remove();

  const dialog = document.createElement('dialog');
  dialog.className = 'capture-zoom';
  dialog.setAttribute('aria-label', 'Captura do aplicativo ampliada');
  const close = document.createElement('button');
  close.type = 'button';
  close.className = 'capture-zoom-close';
  close.setAttribute('aria-label', 'Fechar captura ampliada');
  close.textContent = '\u00d7';
  const figure = document.createElement('figure');
  const large = document.createElement('img');
  large.width = 360;
  large.height = 640;
  const frame = document.createElement('div');
  frame.className = 'capture-zoom-frame';
  frame.append(large);
  const caption = document.createElement('figcaption');
  figure.append(frame, caption);
  dialog.append(close, figure);
  document.body.append(dialog);

  let opener: HTMLElement | null = null;
  close.addEventListener('click', () => dialog.close());
  // A click outside the capture and its caption closes the dialog.
  dialog.addEventListener('click', (event) => {
    if (event.target === dialog || event.target === figure) dialog.close();
  });
  dialog.addEventListener('close', () => {
    document.documentElement.classList.remove('capture-zoom-open');
    opener?.focus();
    opener = null;
  });

  const open = (img: HTMLImageElement, from: HTMLElement = img): void => {
    opener = from;
    frame.querySelector('svg')?.remove();
    const overlay = img.parentElement?.querySelector('svg.tutorial-overlay');
    if (overlay) frame.append(overlay.cloneNode(true));
    large.srcset = img.srcset;
    large.sizes = '(min-width: 40rem) 420px, 86vw';
    large.src = img.currentSrc || img.src;
    large.alt = img.alt;
    caption.textContent = img.alt;
    document.documentElement.classList.add('capture-zoom-open');
    dialog.showModal();
  };

  for (const img of captures) {
    img.tabIndex = 0;
    img.setAttribute('role', 'button');
    img.setAttribute('aria-haspopup', 'dialog');
    img.classList.add('capture-zoomable');
    img.addEventListener('click', () => open(img));
    img.addEventListener('keydown', (event) => {
      if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
        open(img);
      }
    });
  }

  for (const button of document.querySelectorAll<HTMLButtonElement>('.lesson-zoom')) {
    button.hidden = false;
    button.addEventListener('click', () => {
      const img = button.parentElement?.querySelector('img');
      if (img) open(img, button);
    });
  }
}

/**
 * State picker of the hero search. The native <select> keeps the value and
 * submits the form; its popup is replaced by a listbox in the site's style.
 * Keyboard: arrows, Home/End, letters, Enter/Space to choose, Escape to close.
 */
function setupStatePicker(): void {
  const select = document.querySelector<HTMLSelectElement>('.lp-search select[name="uf"]');
  const field = select?.closest<HTMLElement>('.field');
  if (!select || !field || field.classList.contains('uf-enhanced')) return;

  const options = Array.from(select.options);
  const placeholder = options.find((option) => option.value === '')?.textContent ?? '';
  const stateLabel = field.querySelector('.sr-only')?.textContent?.trim() || 'Estado';
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'uf-button';
  button.setAttribute('aria-haspopup', 'listbox');
  button.setAttribute('aria-expanded', 'false');
  const label = document.createElement('span');
  button.append(label);
  const list = document.createElement('ul');
  list.className = 'uf-list';
  list.id = 'uf-lista';
  list.tabIndex = -1;
  list.hidden = true;
  list.setAttribute('role', 'listbox');
  list.setAttribute('aria-label', stateLabel);
  button.setAttribute('aria-controls', list.id);

  const items = options.filter((option) => option.value !== '').map((option, index) => {
    const item = document.createElement('li');
    item.className = 'uf-option';
    item.id = `uf-opcao-${index}`;
    item.dataset['uf'] = option.value;
    item.setAttribute('role', 'option');
    item.textContent = option.textContent;
    list.append(item);
    return item;
  });
  if (items.length === 0) return;

  let active = 0;
  let typed = '';
  let typedAt = 0;
  const sync = (): void => {
    const current = select.selectedOptions[0];
    const empty = !current || current.value === '';
    label.textContent = empty ? placeholder : current.textContent;
    button.toggleAttribute('data-empty', empty);
    button.setAttribute('aria-label', `${stateLabel}: ${empty ? placeholder : current.textContent}`);
    for (const item of items) item.setAttribute('aria-selected', String(item.dataset['uf'] === select.value));
  };
  const setActive = (index: number): void => {
    active = Math.max(0, Math.min(items.length - 1, index));
    items.forEach((item, i) => item.toggleAttribute('data-active', i === active));
    const item = items[active];
    if (!item) return;
    list.setAttribute('aria-activedescendant', item.id);
    item.scrollIntoView({ block: 'nearest' });
  };
  const close = (refocus: boolean): void => {
    if (list.hidden) return;
    list.hidden = true;
    button.setAttribute('aria-expanded', 'false');
    if (refocus) button.focus();
  };
  const open = (): void => {
    list.hidden = false;
    button.setAttribute('aria-expanded', 'true');
    const selected = items.findIndex((item) => item.dataset['uf'] === select.value);
    list.focus();
    setActive(selected === -1 ? 0 : selected);
  };
  const choose = (index: number): void => {
    const item = items[index];
    if (!item) return;
    select.value = item.dataset['uf'] ?? '';
    select.dispatchEvent(new Event('change', { bubbles: true }));
    sync();
    close(true);
  };

  button.addEventListener('click', () => (list.hidden ? open() : close(true)));
  button.addEventListener('keydown', (event) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      open();
    }
  });
  list.addEventListener('click', (event) => {
    const item = (event.target as HTMLElement).closest<HTMLLIElement>('.uf-option');
    if (item) choose(items.indexOf(item));
  });
  list.addEventListener('mousemove', (event) => {
    const item = (event.target as HTMLElement).closest<HTMLLIElement>('.uf-option');
    if (item && items.indexOf(item) !== active) setActive(items.indexOf(item));
  });
  list.addEventListener('keydown', (event) => {
    const { key } = event;
    if (key === 'ArrowDown') setActive(active + 1);
    else if (key === 'ArrowUp') setActive(active - 1);
    else if (key === 'Home') setActive(0);
    else if (key === 'End') setActive(items.length - 1);
    else if (key === 'Enter' || key === ' ') choose(active);
    else if (key === 'Escape') close(true);
    else if (key === 'Tab') { close(false); return; }
    else if (key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
      const now = Date.now();
      typed = now - typedAt > 700 ? key : typed + key;
      typedAt = now;
      const plain = (text: string): string => text.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();
      const match = items.findIndex((item) => plain(item.textContent ?? '').startsWith(plain(typed)));
      if (match !== -1) setActive(match);
    } else return;
    event.preventDefault();
  });
  list.addEventListener('focusout', (event) => {
    if (!field.contains(event.relatedTarget as Node | null)) close(false);
  });
  document.addEventListener('pointerdown', (event) => {
    if (!field.contains(event.target as Node)) close(false);
  });
  // The hidden select cannot show the browser's "required" bubble, so an empty
  // choice opens the list instead of failing silently.
  select.required = false;
  select.tabIndex = -1;
  select.setAttribute('aria-hidden', 'true');
  select.form?.addEventListener('submit', (event) => {
    if (select.value === '') {
      event.preventDefault();
      open();
    }
  });
  select.addEventListener('change', sync);

  field.classList.add('uf-enhanced');
  field.append(button, list);
  sync();
}

// The shortcut uses exact 70% parity. The full calculator also takes
// consumption inputs and allows a half-point tie band.
function quickPrice(raw: string): number {
  const text = raw.trim().replace(/^R\$\s*/, '');
  return /^\d{1,2}([.,]\d{0,3})?$/.test(text) ? Number(text.replace(',', '.')) : 0;
}

function quickCompare(ethanol: string, gasoline: string): { choice: 'ethanol' | 'gasoline' | 'tie'; percent: number } | null {
  const e = quickPrice(ethanol);
  const g = quickPrice(gasoline);
  if (e <= 0 || g <= 0) return null;
  const ratio = e / g;
  const choice = Math.abs(ratio - 0.7) < 1e-12 ? 'tie' : ratio < 0.7 ? 'ethanol' : 'gasoline';
  return { choice, percent: ratio * 100 };
}

function setupQuickCompare(): void {
  const box = document.querySelector<HTMLElement>('[data-quick-compare]');
  const ethanol = box?.querySelector<HTMLInputElement>('input[name="etanol"]');
  const gasoline = box?.querySelector<HTMLInputElement>('input[name="gasolina"]');
  const verdict = box?.querySelector<HTMLElement>('[data-quick-verdict]');
  const ratio = box?.querySelector<HTMLElement>('[data-quick-ratio]');
  if (!box || !ethanol || !gasoline || !verdict || !ratio || box.hasAttribute('data-ready')) return;
  box.dataset['ready'] = '';
  const decimal = box.dataset['decimal'] ?? ',';
  const update = (): void => {
    const result = quickCompare(ethanol.value, gasoline.value);
    const percent = result ? result.percent.toFixed(1).replace('.', decimal) + '%' : '';
    verdict.textContent = (result ? box.dataset[result.choice] : box.dataset['invalid']) ?? '';
    ratio.textContent = percent;
    ratio.title = result ? (box.dataset['ratio'] ?? '').replace('{percent}', percent) : '';
    box.toggleAttribute('data-invalid-price', !result);
    box.style.setProperty('--fill', Math.min(result?.percent ?? 0, 100) + '%');
    for (const field of [ethanol, gasoline]) field.setAttribute('aria-invalid', String(!quickPrice(field.value)));
  };
  for (const input of [ethanol, gasoline]) {
    input.readOnly = false;
    input.addEventListener('input', update);
    input.addEventListener('focus', () => input.select());
    input.addEventListener('blur', () => {
      const price = quickPrice(input.value);
      if (price) input.value = 'R$ ' + price.toFixed(Math.round(price * 1000) % 10 ? 3 : 2).replace('.', decimal);
    });
  }
  update();
}

/**
 * Home state list: search by name or code, region filter on wide screens and
 * one collapsible group per region on phones. Without JavaScript the plain
 * list stays.
 */
function setupStateBrowser(): void {
  const box = document.querySelector<HTMLElement>('[data-state-browser]');
  const list = box?.querySelector<HTMLUListElement>('.state-list');
  const search = box?.querySelector<HTMLInputElement>('.state-search input');
  const filters = box?.querySelector<HTMLElement>('.state-filters');
  const empty = box?.querySelector<HTMLElement>('.state-empty');
  if (!box || !list || !search || !filters || !empty) return;

  const items = Array.from(list.querySelectorAll<HTMLLIElement>('li'));
  const buttons = Array.from(filters.querySelectorAll<HTMLButtonElement>('button'));
  const groups = buttons.filter((button) => button.dataset['region']).map((button) => {
    const group = document.createElement('details');
    group.className = 'state-group';
    const summary = document.createElement('summary');
    const count = document.createElement('span');
    const members = items.filter((item) => item.dataset['region'] === button.dataset['region']);
    count.textContent = String(members.length);
    summary.append(button.textContent ?? '', count);
    const sublist = document.createElement('ul');
    sublist.className = 'state-list';
    group.append(summary, sublist);
    return { group, sublist, members };
  });
  const accordion = document.createElement('div');
  accordion.className = 'state-groups';
  accordion.append(...groups.map(({ group }) => group));
  list.after(accordion);

  const narrow = window.matchMedia('(max-width: 47.999rem)');
  let region = '';
  const update = (): void => {
    const query = plain(search.value);
    // A search always answers with a flat list, on every screen.
    const grouped = narrow.matches && query === '';
    for (const { sublist, members } of groups) if (grouped) sublist.append(...members);
    if (!grouped) list.append(...items);
    accordion.hidden = !grouped;
    list.hidden = grouped;
    let visible = 0;
    for (const item of items) {
      const name = plain(item.querySelector('.state-name')?.textContent ?? '');
      const uf = plain(item.querySelector('.state-uf')?.textContent ?? '');
      const inRegion = narrow.matches || region === '' || item.dataset['region'] === region;
      item.hidden = !inRegion || (query !== '' && !name.includes(query) && uf !== query);
      if (!item.hidden) visible += 1;
    }
    empty.hidden = visible > 0;
  };

  for (const button of buttons) {
    button.addEventListener('click', () => {
      region = button.dataset['region'] ?? '';
      for (const other of buttons) other.setAttribute('aria-pressed', String(other === button));
      update();
    });
  }
  search.addEventListener('input', update);
  narrow.addEventListener('change', update);
  search.closest<HTMLElement>('.state-search')?.removeAttribute('hidden');
  filters.hidden = false;
  update();
}

/**
 * Bottom sheets that replace the side lists on phones. The native dialog
 * brings the focus trap and Escape; this adds the rest.
 */
function setupSheets(): void {
  if (typeof HTMLDialogElement === 'undefined') return;
  document.addEventListener('click', (event) => {
    const target = event.target;
    if (!(target instanceof Element)) return;
    const opener = target.closest<HTMLElement>('[data-sheet-open]');
    if (opener) {
      const sheet = document.getElementById(opener.dataset['sheetOpen'] ?? '');
      if (sheet instanceof HTMLDialogElement) sheet.showModal();
      return;
    }
    // The backdrop is the dialog itself; choosing an entry also closes it.
    const sheet = target.closest<HTMLDialogElement>('dialog.sheet');
    if (sheet && (target === sheet || target.closest('[data-sheet-close], a'))) sheet.close();
  });
  let drag: { sheet: HTMLDialogElement; from: number; by: number } | null = null;
  document.addEventListener('pointerdown', (event) => {
    const target = event.target;
    if (!(target instanceof Element) || target.closest('button') || !target.closest('[data-sheet-drag]')) return;
    const sheet = target.closest<HTMLDialogElement>('dialog.sheet');
    if (sheet) drag = { sheet, from: event.clientY, by: 0 };
  });
  document.addEventListener('pointermove', (event) => {
    if (!drag) return;
    drag.by = Math.max(0, event.clientY - drag.from);
    drag.sheet.style.transform = `translateY(${drag.by}px)`;
  });
  const drop = (): void => {
    if (!drag) return;
    drag.sheet.style.transform = '';
    if (drag.by > 80) drag.sheet.close();
    drag = null;
  };
  document.addEventListener('pointerup', drop);
  document.addEventListener('pointercancel', drop);
}

/** Instant search in the guide lists and, on the hub, the subject filter. */
function setupGuideBrowser(): void {
  const root = document.querySelector<HTMLElement>('[data-guide-browser]');
  const search = root?.querySelector<HTMLInputElement>('.browse-search input');
  if (!root || !search) return;
  const hub = root.dataset['guideBrowser'] === 'hub';
  const groups = Array.from(root.querySelectorAll<HTMLElement>('[data-group]'), (group) => ({
    group,
    slug: group.dataset['group'] ?? '',
    rows: Array.from(group.querySelectorAll<HTMLElement>('[data-guide]'), (row) => ({
      row,
      text: plain(`${row.textContent} ${row.dataset['keywords'] ?? ''} ${group.querySelector('h2')?.textContent ?? ''}`),
    })),
  }));
  const links = Array.from(root.querySelectorAll<HTMLAnchorElement>('a[data-category]'));
  const picker = root.querySelector<HTMLElement>('[data-picker-label]');
  const empty = root.querySelector<HTMLElement>('.guide-empty');
  const status = root.querySelector<HTMLElement>('[data-guide-count]');
  const clear = root.querySelector<HTMLElement>('.search-clear');
  const everywhere = root.querySelector<HTMLAnchorElement>('[data-search-all]');
  const all = everywhere?.getAttribute('href') ?? '';
  const known = (slug: string): string => (groups.some((entry) => entry.slug === slug) ? slug : '');
  let category = hub ? known(location.hash.slice(1)) : '';

  const update = (): void => {
    const words = plain(search.value).split(/\s+/).filter(Boolean);
    let found = 0;
    for (const { group, slug, rows } of groups) {
      // A search looks through every subject on the page.
      const inSubject = words.length > 0 || category === '' || slug === category;
      let shown = 0;
      for (const { row, text } of rows) {
        row.hidden = !words.every((word) => text.includes(word));
        if (!row.hidden) shown += 1;
      }
      group.hidden = !inSubject || shown === 0;
      if (inSubject) found += shown;
    }
    if (hub) {
      const selected = words.length > 0 ? '' : category;
      for (const link of links) {
        if (link.dataset['category'] === selected) link.setAttribute('aria-current', 'true');
        else link.removeAttribute('aria-current');
      }
      if (picker) picker.textContent = links.find((link) => link.dataset['category'] === selected)?.textContent?.trim() ?? picker.textContent;
    }
    if (empty) empty.hidden = found > 0;
    if (status) status.textContent = words.length > 0 && found > 0 ? (status.dataset['guideCount'] ?? '').replace('{count}', String(found)) : '';
    if (clear) clear.hidden = search.value === '';
    if (everywhere) everywhere.href = `${all}?q=${encodeURIComponent(search.value.trim())}`;
  };

  const reset = (): void => {
    search.value = '';
    update();
    search.focus();
  };
  search.addEventListener('input', update);
  search.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || search.value === '') return;
    event.preventDefault();
    reset();
  });
  for (const button of root.querySelectorAll<HTMLElement>('button[data-search-clear]')) button.addEventListener('click', reset);
  if (hub) {
    root.addEventListener('click', (event) => {
      const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[data-category]') : null;
      if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      category = link.dataset['category'] ?? '';
      search.value = '';
      history.pushState(null, '', category ? `#${category}` : location.pathname + location.search);
      update();
    });
    window.addEventListener('popstate', () => {
      category = known(location.hash.slice(1));
      update();
    });
  }
  search.value = new URLSearchParams(location.search).get('q')?.slice(0, 80) ?? '';
  search.closest<HTMLElement>('.browse-search')?.removeAttribute('hidden');
  update();
}

// Page data that belongs to one calculator and travels with it.
const PAGE_HEAD = 'meta[name="description"], meta[name="robots"], meta[name^="twitter:"], meta[property^="og:"], link[rel="canonical"], link[rel="alternate"][hreflang], script[type="application/ld+json"], #tool-i18n';

/**
 * Choosing another calculator loads its own page and puts its content here,
 * under its own URL. Without the fetch, the link simply navigates.
 */
function setupCalculatorSwitch(): void {
  if (!document.querySelector?.('[data-calc-page]') || !window.history?.pushState) return;
  let shown = location.pathname;
  let request = 0;
  const show = async (url: URL, push: boolean): Promise<void> => {
    const turn = ++request;
    try {
      const response = await fetch(url.pathname, { credentials: 'same-origin' });
      if (!response.ok) throw new Error(String(response.status));
      const next = new DOMParser().parseFromString(await response.text(), 'text/html');
      const main = next.querySelector('main');
      const current = document.querySelector('main');
      if (!current || !main?.querySelector('[data-calc-page]')) throw new Error('Not a calculator page');
      if (turn !== request) return;
      if (push) history.pushState(null, '', url.href);
      shown = url.pathname;
      current.replaceWith(document.adoptNode(main));
      document.title = next.title;
      for (const node of Array.from(document.head.querySelectorAll(PAGE_HEAD))) node.remove();
      document.head.append(...Array.from(next.head.querySelectorAll(PAGE_HEAD), (node) => document.adoptNode(node)));
      const languages = document.querySelectorAll('.language-picker a');
      next.querySelectorAll('.language-picker a').forEach((link, index) => languages[index]?.setAttribute('href', link.getAttribute('href') ?? '/'));
      document.dispatchEvent(new CustomEvent('abastevo:page', { detail: { search: url.search, hash: url.hash } }));
      // Keep the keyboard where the choice was made.
      const choosers = Array.from(document.querySelectorAll<HTMLElement>('.calc-nav a[aria-current], [data-sheet-open="sheet-calc"]'));
      choosers.find((element) => element.offsetParent !== null)?.focus({ preventScroll: true });
      const body = document.querySelector('.browse-body');
      if (body && body.getBoundingClientRect().top < 0) body.scrollIntoView();
    } catch {
      location.assign(url.href);
    }
  };
  document.addEventListener('click', (event) => {
    const link = (event.target as Element | null)?.closest?.<HTMLAnchorElement>('a[data-calc]');
    if (!link || event.defaultPrevented || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    if (!link.hasAttribute('aria-current')) void show(new URL(link.href), true);
  });
  window.addEventListener('popstate', () => {
    if (location.pathname !== shown) void show(new URL(location.href), false);
  });
}

/** The tutorial hub: one subject at a time, or a search across all of them. */
function setupTutorialHub(): void {
  const root = document.querySelector<HTMLElement>('[data-tutorial-hub]');
  const search = root?.querySelector<HTMLInputElement>('.browse-search input');
  if (!root || !search) return;
  const topics = Array.from(root.querySelectorAll<HTMLElement>('[data-topic-panel]'), (panel) => ({
    panel,
    count: panel.querySelector<HTMLElement>('[data-topic-count]'),
    upcoming: panel.querySelector<HTMLElement>('.next-tutorials'),
    rows: Array.from(panel.querySelectorAll<HTMLElement>('[data-tutorial]'), (row) => ({
      row,
      text: plain(`${row.textContent} ${row.dataset['keywords'] ?? ''}`),
    })),
  }));
  const links = Array.from(root.querySelectorAll<HTMLAnchorElement>('a[data-topic]'));
  const picker = root.querySelector<HTMLElement>('[data-picker-label]');
  const empty = root.querySelector<HTMLElement>('.guide-empty');
  const status = root.querySelector<HTMLElement>('[data-hub-status]');
  const clear = root.querySelector<HTMLElement>('.search-clear');
  const fromAddress = (): string => topics.find(({ panel }) => panel.id === location.hash.slice(1))?.panel.id ?? '';
  const first = topics[0]?.panel.id ?? '';
  let topic = fromAddress() || first;

  const update = (): void => {
    const words = plain(search.value).split(/\s+/).filter(Boolean);
    const searching = words.length > 0;
    let found = 0;
    for (const { panel, count, upcoming, rows } of topics) {
      let shown = 0;
      for (const { row, text } of rows) {
        row.hidden = !words.every((word) => text.includes(word));
        if (!row.hidden) shown += 1;
      }
      // A search looks through every subject; results keep their heading.
      panel.hidden = searching ? shown === 0 : panel.id !== topic;
      if (upcoming) upcoming.hidden = searching;
      if (count) count.textContent = (count.dataset[shown === 1 ? 'one' : 'many'] ?? '').replace('{total}', String(shown));
      found += shown;
    }
    for (const link of links) {
      if (link.dataset['topic'] === topic && picker) picker.textContent = link.textContent?.trim() ?? '';
      if (link.dataset['topic'] === topic && !searching) link.setAttribute('aria-current', 'true');
      else link.removeAttribute('aria-current');
    }
    if (empty) empty.hidden = !searching || found > 0;
    if (status) status.textContent = searching && found > 0 ? (status.dataset['hubStatus'] ?? '').replace('{count}', String(found)) : '';
    if (clear) clear.hidden = search.value === '';
  };

  const reset = (): void => {
    search.value = '';
    update();
    search.focus();
  };
  search.addEventListener('input', update);
  search.addEventListener('keydown', (event) => {
    if (event.key !== 'Escape' || search.value === '') return;
    event.preventDefault();
    reset();
  });
  for (const button of root.querySelectorAll<HTMLElement>('button[data-search-clear]')) button.addEventListener('click', reset);
  root.addEventListener('click', (event) => {
    const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[data-topic]') : null;
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    topic = link.dataset['topic'] ?? topic;
    search.value = '';
    if (location.hash !== `#${topic}`) history.pushState(null, '', `#${topic}`);
    update();
  });
  window.addEventListener('popstate', () => {
    topic = fromAddress() || first;
    update();
  });
  search.closest<HTMLElement>('.browse-search')?.removeAttribute('hidden');
  update();
  // The browser scrolled before the other subjects were hidden.
  if (fromAddress()) document.getElementById(topic)?.scrollIntoView();
}

/**
 * A tutorial shows one step at a time. The step is in the address, so it can be
 * shared and the browser's back and forward walk through the steps.
 */
function setupLessonReader(): void {
  const reader = document.querySelector?.<HTMLElement>('[data-lesson]');
  if (!reader) return;
  const steps = [...reader.querySelectorAll<HTMLElement>('.lesson-step')];
  const links = [...reader.querySelectorAll<HTMLAnchorElement>('.lesson-toc a[data-step]')];
  const toc = reader.querySelector<HTMLElement>('.lesson-toc');
  const toggle = reader.querySelector<HTMLButtonElement>('.lesson-toc-toggle');
  const picker = (open: boolean): void => {
    toggle?.setAttribute('aria-expanded', String(open));
    toc?.classList.toggle('is-open', open);
  };
  const fromAddress = (): HTMLElement | undefined => steps.find((step) => `#${step.id}` === location.hash);
  const show = (current: HTMLElement | undefined): void => {
    if (!current) return;
    for (const step of steps) step.hidden = step !== current;
    for (const link of links) {
      if (link.dataset['step'] === current.id) link.setAttribute('aria-current', 'step');
      else link.removeAttribute('aria-current');
    }
  };

  reader.addEventListener('click', (event) => {
    const link = event.target instanceof Element ? event.target.closest<HTMLAnchorElement>('a[data-step]') : null;
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    const step = steps.find((other) => other.id === link.dataset['step']);
    if (!step) return;
    event.preventDefault();
    if (location.hash !== `#${step.id}`) history.pushState(null, '', `#${step.id}`);
    show(step);
    picker(false);
    // Bring the new step into view when its start has scrolled away.
    const { top } = step.getBoundingClientRect();
    // At once: a smooth scroll over content that just changed reads as a jump.
    if (top < 64 || top > window.innerHeight / 2) step.scrollIntoView({ behavior: 'instant' });
    step.querySelector<HTMLElement>('h2')?.focus({ preventScroll: true });
  });
  const sync = (): void => show(fromAddress() ?? steps[0]);
  window.addEventListener('popstate', sync);
  window.addEventListener('hashchange', sync);
  toggle?.addEventListener('click', () => picker(toggle.getAttribute('aria-expanded') !== 'true'));
  toggle?.removeAttribute('hidden');
  reader.setAttribute('data-enhanced', '');
  sync();
  // The browser scrolled before the other steps were hidden.
  fromAddress()?.scrollIntoView({ behavior: 'instant' });
}

function init(): void {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => {
      setupMobileNav();
      setupNavigationHighlight();
      setupCopyHelper();
      setupPageShare();
      setupBackToTop();
      setupCaptureZoom();
      setupStatePicker();
      setupQuickCompare();
      setupStateBrowser();
      setupSheets();
      setupGuideBrowser();
      setupTutorialHub();
      setupLessonReader();
      setupCalculatorSwitch();
    });
  } else {
    setupMobileNav();
    setupNavigationHighlight();
    setupCopyHelper();
    setupPageShare();
    setupBackToTop();
    setupCaptureZoom();
    setupStatePicker();
    setupQuickCompare();
    setupStateBrowser();
    setupSheets();
    setupGuideBrowser();
    setupTutorialHub();
    setupLessonReader();
    setupCalculatorSwitch();
  }
}

init();

// The calculators swap page content in place and ask for it to be enhanced.
document.addEventListener?.('abastevo:page', () => {
  setupQuickCompare();
  setupStatePicker();
  setupPageShare();
  setupCaptureZoom();
});
