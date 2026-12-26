// Small DOM helpers of the panel. Everything is text, never markup.

import { errorMessage, isUnauthorized } from './api.js';

export function node<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (found === null) throw new Error(`missing element #${id}`);
  return found as T;
}

export function clear(parent: HTMLElement): void {
  while (parent.firstChild !== null) parent.removeChild(parent.firstChild);
}

// Shows a part that a person asked for. The frame opens the tab of a part when
// its `hidden` changes, so one that is already open is hidden first.
export function openPart(id: string): void {
  const part = node(id);
  part.hidden = true;
  part.hidden = false;
}

export function setAlert(id: string, message: string): void {
  node(id).textContent = message;
}

export function text(tag: string, content: string): HTMLElement {
  const created = document.createElement(tag);
  created.textContent = content;
  return created;
}

export function add<T extends HTMLElement = HTMLElement>(parent: HTMLElement, tag: string, text = '', attributes: Record<string, string> = {}): T {
  const child = document.createElement(tag);
  child.textContent = text;
  for (const [name, value] of Object.entries(attributes)) child.setAttribute(name, value);
  parent.appendChild(child);
  return child as T;
}

export function when(raw: string | null | undefined): string {
  const time = Date.parse(raw ?? '');
  return Number.isNaN(time) ? '—' : new Date(time).toLocaleString('pt-BR');
}

// The number of waiting items beside an area of the menu.
export function menuCount(area: string, count: number): void {
  const badge = node(`count-${area}`);
  badge.textContent = String(count);
  badge.hidden = count === 0;
  add(badge, 'span', count === 1 ? ' pendência' : ' pendências', { class: 'portal-sr' });
}

// Facts without a value are left out.
export function facts(parent: HTMLElement, rows: [label: string, value: string][]): void {
  const list = add(parent, 'dl', '', { class: 'admin-facts' });
  for (const [label, value] of rows) {
    if (value === '') continue;
    const row = add(list, 'div');
    add(row, 'dt', label);
    add(row, 'dd', value);
  }
}

export function button(parent: HTMLElement, text: string, run: () => void, style = 'admin-secondary'): HTMLButtonElement {
  const created = add<HTMLButtonElement>(parent, 'button', text, { class: style, type: 'button' });
  created.addEventListener('click', run);
  return created;
}

export function checkbox(parent: HTMLElement, text: string, checked = false): HTMLInputElement {
  const label = add(parent, 'label', '', { class: 'checkbox' });
  const input = add<HTMLInputElement>(label, 'input', '', { type: 'checkbox' });
  input.checked = checked;
  add(label, 'span', text);
  return input;
}

export function field(parent: HTMLElement, id: string, text: string, tag = 'input', attributes: Record<string, string> = {}): HTMLInputElement {
  const label = add(parent, 'label', text, { class: 'admin-control', for: id });
  return add<HTMLInputElement>(label, tag, '', { id, autocomplete: 'off', ...attributes });
}

// One command at a time. A command whose answer was lost keeps its operation,
// so sending the same content again never acts twice.
export class Commands {
  private busy = false;
  private last = { content: '', id: '' };

  constructor(private readonly statusId: string, private readonly errorId: string) {}

  // The answer is false when an earlier command is still on its way: nothing was
  // sent. A form may name its own place for a failure, asked when it arrives.
  async run(path: string, body: unknown, send: (operationId: string) => Promise<void>, errorId = (): string => this.errorId): Promise<boolean> {
    if (this.busy) return false;
    const content = `${path} ${JSON.stringify(body)}`;
    if (this.last.content !== content) this.last = { content, id: crypto.randomUUID() };
    this.busy = true;
    for (const id of [this.errorId, errorId()]) node(id).textContent = '';
    node(this.statusId).textContent = 'Enviando…';
    try {
      await send(this.last.id);
      this.last = { content: '', id: '' };
    } catch (failure) {
      node(this.statusId).textContent = '';
      if (!isUnauthorized(failure)) node(errorId()).textContent = errorMessage(failure);
    } finally {
      this.busy = false;
    }
    return true;
  }
}

export interface Page<T> {
  items: T[];
  next_cursor: string;
}

// A paged list whose late answers never paint over a newer one. Its elements
// share a prefix: -list, -status, -error and -more.
export class PagedList<T> {
  private generation = 0;
  private cursor = '';

  constructor(
    private readonly prefix: string,
    private readonly fetchPage: (cursor: string) => Promise<Page<T>>,
    private readonly row: (list: HTMLElement, item: T) => void,
    // A search that stops before the end says so with a function.
    private readonly empty: string | ((append: boolean, more: boolean) => string),
  ) {
    node(`${prefix}-more`).addEventListener('click', () => void this.load('', true));
  }

  leave(): void {
    ++this.generation;
    this.cursor = '';
    clear(node(`${this.prefix}-list`));
    node(`${this.prefix}-more`).hidden = true;
    node(`${this.prefix}-status`).textContent = '';
    node(`${this.prefix}-error`).textContent = '';
  }

  async load(done = '', append = false): Promise<void> {
    const ticket = ++this.generation;
    const list = node(`${this.prefix}-list`);
    const status = node(`${this.prefix}-status`);
    node(`${this.prefix}-error`).textContent = '';
    status.textContent = 'Carregando…';
    try {
      const page = await this.fetchPage(append ? this.cursor : '');
      if (ticket !== this.generation) return;
      if (!append) clear(list);
      for (const item of page.items) this.row(list, item);
      this.cursor = page.next_cursor;
      node(`${this.prefix}-more`).hidden = page.next_cursor === '';
      const nothing = typeof this.empty === 'function' ? this.empty(append, page.next_cursor !== '') : append ? '' : this.empty;
      status.textContent = [done, page.items.length === 0 ? nothing : ''].filter(Boolean).join(' ');
    } catch (failure) {
      if (ticket !== this.generation) return;
      status.textContent = done;
      if (!isUnauthorized(failure)) node(`${this.prefix}-error`).textContent = errorMessage(failure);
    }
  }
}
