/**
 * Shared pieces of the road-cost pages and calculators: the strings block of
 * the page, on-demand JSON lists, number formats and an accessible combobox.
 * Uses textContent only; nothing here stores what the visitor types.
 */

export type Dict = { [key: string]: string | Dict };

export interface RoadStrings {
  decimal: ',' | '.';
  iso?: boolean;
  data: Record<string, string>;
  [key: string]: unknown;
}

/** Lowercase without accents, so "sao" finds "São". */
export function plain(value: string): string {
  return value.normalize('NFD').replace(/[\u0300-\u036f]/g, '').toLowerCase();
}

export function fill(template: string, vars: Record<string, string | number> = {}): string {
  return template.replace(/\{(\w+)\}/g, (match, name: string) => (Object.hasOwn(vars, name) ? String(vars[name]) : match));
}

export function readRoadStrings(doc: Document): RoadStrings | null {
  const text = doc.getElementById?.('road-i18n')?.textContent;
  if (!text) return null;
  try {
    const data = JSON.parse(text) as RoadStrings;
    return (data.decimal === ',' || data.decimal === '.') && data.data ? data : null;
  } catch {
    return null;
  }
}

export function decimalText(value: number, digits: number, decimal: string): string {
  const [whole = '', fraction] = Math.abs(value).toFixed(digits).split('.');
  const grouped = whole.replace(/\B(?=(\d{3})+(?!\d))/g, decimal === ',' ? '.' : ',');
  return `${value < 0 ? '-' : ''}${grouped}${fraction ? decimal + fraction : ''}`;
}

export const moneyText = (cents: number, decimal: string): string => `R$ ${decimalText(cents / 100, 2, decimal)}`;

const lists = new Map<string, Promise<unknown>>();

/** Ends a request that never answers, where the browser knows how to. */
export const within = (seconds: number): AbortSignal | undefined => AbortSignal.timeout?.(seconds * 1000);

/** Loads a published list once per visit; a failed load can be retried. */
export function loadList<T>(url: string): Promise<T> {
  let list = lists.get(url);
  if (!list) {
    list = fetch(url, { credentials: 'same-origin', signal: within(30) }).then((response) => {
      if (!response.ok) throw new Error(String(response.status));
      return response.json() as Promise<unknown>;
    });
    list.catch(() => lists.delete(url));
    lists.set(url, list);
  }
  return list as Promise<T>;
}

export function make(doc: Document, tag: string, className = '', text = ''): HTMLElement {
  const element = doc.createElement(tag);
  if (className) element.className = className;
  if (text) element.textContent = text;
  return element;
}

export interface Option {
  label: string;
  detail?: string;
  text: string;
}

/** Options whose text has every typed word; the ones that start with it first. */
export function matchOptions<T extends Option>(options: readonly T[], query: string, limit = 8): T[] {
  const typed = plain(query).trim();
  const words = typed.split(/[\s,]+/).filter(Boolean);
  if (words.length === 0) return [];
  const starts: T[] = [];
  const others: T[] = [];
  for (const option of options) {
    if (!words.every((word) => option.text.includes(word))) continue;
    if (option.text.startsWith(typed)) starts.push(option);
    else others.push(option);
  }
  // "São Paulo" before "São Paulo das Missões".
  starts.sort((a, b) => a.text.length - b.text.length);
  return [...starts, ...others].slice(0, limit);
}

export interface Combobox<T> {
  input: HTMLInputElement;
  value(): T | null;
  clear(): void;
}

/**
 * Text field with a suggestion list (ARIA combobox pattern). The value is
 * only set by choosing an option, or by typing exactly one option's name.
 */
export function setupCombobox<T extends Option>(root: HTMLElement, load: () => Promise<readonly T[]>, onChange: (value: T | null) => void, onFail: () => void): Combobox<T> | null {
  const input = root.querySelector<HTMLInputElement>('input[role="combobox"]');
  const list = root.querySelector<HTMLElement>('[role="listbox"]');
  if (!input || !list) return null;
  const doc = root.ownerDocument;
  let chosen: T | null = null;
  let shown: T[] = [];
  let active = -1;
  let turn = 0;

  const close = (): void => {
    list.hidden = true;
    active = -1;
    input.setAttribute('aria-expanded', 'false');
    input.removeAttribute('aria-activedescendant');
  };
  const mark = (index: number): void => {
    active = index;
    Array.from(list.children).forEach((item, position) => item.setAttribute('aria-selected', String(position === index)));
    const item = list.children[index];
    if (item) {
      input.setAttribute('aria-activedescendant', item.id);
      item.scrollIntoView?.({ block: 'nearest' });
    } else {
      input.removeAttribute('aria-activedescendant');
    }
  };
  const choose = (option: T): void => {
    chosen = option;
    input.value = option.label;
    close();
    onChange(option);
  };
  const update = async (): Promise<void> => {
    const mine = ++turn;
    let options: readonly T[];
    try {
      options = await load();
    } catch {
      close();
      if (mine === turn && input.value.trim()) onFail();
      return;
    }
    if (mine !== turn) return;
    shown = matchOptions(options, input.value);
    list.replaceChildren(...shown.map((option, index) => {
      const item = make(doc, 'li', '', option.label);
      item.id = `${list.id}-${index}`;
      item.setAttribute('role', 'option');
      item.setAttribute('aria-selected', 'false');
      if (option.detail) item.append(make(doc, 'small', '', option.detail));
      return item;
    }));
    list.hidden = shown.length === 0;
    input.setAttribute('aria-expanded', String(shown.length > 0));
    mark(-1);
  };

  input.addEventListener('focus', () => { void load().catch(() => undefined); }, { once: true });
  input.addEventListener('input', () => {
    if (chosen) {
      chosen = null;
      onChange(null);
    }
    void update();
  });
  input.addEventListener('keydown', (event) => {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      if (list.hidden) {
        if (input.value.trim()) void update();
        return;
      }
      event.preventDefault();
      const step = event.key === 'ArrowDown' ? 1 : -1;
      mark((active + step + shown.length) % shown.length);
    } else if (event.key === 'Enter' && !list.hidden) {
      const option = shown[active] ?? shown[0];
      if (option) {
        event.preventDefault();
        choose(option);
      }
    } else if (event.key === 'Escape' && !list.hidden) {
      event.preventDefault();
      close();
    }
  });
  // mousedown would move the focus away before the click arrives.
  list.addEventListener('mousedown', (event) => event.preventDefault());
  list.addEventListener('click', (event) => {
    const item = (event.target as Element | null)?.closest('[role="option"]');
    const option = item ? shown[Array.from(list.children).indexOf(item)] : undefined;
    if (option) choose(option);
  });
  input.addEventListener('blur', () => {
    close();
    if (chosen || input.value.trim() === '') return;
    const typed = plain(input.value).trim();
    const exact = shown.filter((option) => option.text === typed || plain(option.label) === typed);
    if (exact.length === 1 && exact[0]) choose(exact[0]);
  });
  return {
    input,
    value: () => chosen,
    clear: () => {
      chosen = null;
      input.value = '';
      close();
    },
  };
}
