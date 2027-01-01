// Small DOM helpers of the panel. Everything is text, never markup.

import { commandErrorMessage, errorMessage, isUnauthorized } from './api.js';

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

// Opens the tab of a section of the page before the focus goes there: a part of
// another tab takes none. The frame points each tab at its section.
export function openTab(page: string, section: string): void {
  node(page).querySelector<HTMLElement>(`[aria-controls="${section}"]`)?.click();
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

const SENDING = 'Enviando…';

// What rests while a command is on its way: these buttons, or all those of a list.
export function restButtons(...ids: string[]): (busy: boolean) => void {
  return (busy) => {
    for (const id of ids) node<HTMLButtonElement>(id).disabled = busy;
  };
}
export function restInside(list: string): (busy: boolean) => void {
  return (busy) => {
    for (const press of node(list).querySelectorAll('button')) press.disabled = busy;
  };
}

// One command at a time (B-BR-BO-112). A command whose answer was lost keeps its
// operation, so sending the same content again never acts twice. Only the last
// one is kept: after another command the same content is a new wish. So what
// undoes a command goes through the same `Commands` as the command.
export class Commands {
  private sending: object | null = null;
  private last = { content: '', id: '' };

  // `rest` is told when a command goes out and when it ends.
  constructor(private readonly statusId: string, private readonly errorId: string, private readonly rest: (busy: boolean) => void = () => undefined) {}

  // The answer is false when an earlier command is still on its way: nothing was
  // sent. `send` says what was done, unless `waited` tells that another person is
  // here by then. `fail` says a failure, and is called without a text when the
  // command goes out: for a form with its own place, or a record that may leave
  // the screen meanwhile.
  async run(path: string, body: unknown, send: (operationId: string, waited: () => boolean) => Promise<void>, fail = (message: string): void => setAlert(this.errorId, message)): Promise<boolean> {
    if (this.sending !== null) return false;
    const content = `${path} ${JSON.stringify(body)}`;
    if (this.last.content !== content) this.last = { content, id: crypto.randomUUID() };
    const operation = this.last;
    const waited = (): boolean => this.sending === operation;
    const status = node(this.statusId);
    this.sending = operation;
    this.rest(true);
    setAlert(this.errorId, '');
    fail('');
    status.textContent = SENDING;
    try {
      await send(operation.id, waited);
      if (this.last === operation) this.last = { content: '', id: '' };
    } catch (failure) {
      if (waited()) {
        status.textContent = '';
        if (!isUnauthorized(failure)) fail(commandErrorMessage(failure));
      }
    } finally {
      if (waited()) {
        if (status.textContent === SENDING) status.textContent = '';
        this.sending = null;
        this.rest(false);
      }
    }
    return true;
  }

  // For a row that is drawn while a command is on its way: its button rests too.
  get busy(): boolean {
    return this.sending !== null;
  }

  // For another person: the command on its way is not waited for, repeated or
  // spoken of.
  reset(): void {
    this.last = { content: '', id: '' };
    this.sending = null;
    this.rest(false);
    for (const id of [this.statusId, this.errorId]) node(id).textContent = '';
  }
}

export interface Page<T> {
  items: T[];
  next_cursor: string;
}

type ListPart = 'list' | 'status' | 'error' | 'more';

// A paged list whose late answers never paint over a newer one. Its elements
// share a prefix: -list, -status, -error and -more. One with another name is
// given in `names`.
export class PagedList<T> {
  private generation = 0;
  private busy = false;
  private cursor = '';
  private readonly ids: Record<ListPart, string>;

  constructor(
    prefix: string,
    private readonly fetchPage: (cursor: string) => Promise<Page<T>>,
    private readonly row: (list: HTMLElement, item: T) => void,
    // A search that stops before the end says so with a function.
    private readonly empty: string | ((append: boolean, more: boolean) => string),
    names: Partial<Record<ListPart, string>> = {},
  ) {
    this.ids = { list: `${prefix}-list`, status: `${prefix}-status`, error: `${prefix}-error`, more: `${prefix}-more`, ...names };
    node(this.ids.more).addEventListener('click', () => void this.load('', true));
  }

  leave(): void {
    ++this.generation;
    this.cursor = '';
    this.wait(false);
    clear(node(this.ids.list));
    node(this.ids.more).hidden = true;
    node(this.ids.status).textContent = '';
    node(this.ids.error).textContent = '';
  }

  private wait(busy: boolean): void {
    this.busy = busy;
    node<HTMLButtonElement>(this.ids.more).disabled = busy;
  }

  async load(done = '', append = false): Promise<void> {
    // The page on its way is the one that a second click would ask for.
    if (append && this.busy) return;
    const ticket = ++this.generation;
    const list = node(this.ids.list);
    const status = node(this.ids.status);
    this.wait(true);
    node(this.ids.error).textContent = '';
    status.textContent = 'Carregando…';
    try {
      const page = await this.fetchPage(append ? this.cursor : '');
      if (ticket !== this.generation) return;
      if (!append) clear(list);
      for (const item of page.items) this.row(list, item);
      this.cursor = page.next_cursor;
      node(this.ids.more).hidden = page.next_cursor === '';
      const nothing = typeof this.empty === 'function' ? this.empty(append, page.next_cursor !== '') : append ? '' : this.empty;
      status.textContent = [done, page.items.length === 0 ? nothing : ''].filter(Boolean).join(' ');
    } catch (failure) {
      if (ticket !== this.generation) return;
      // The rows stay, but their cursor does not continue what was asked now.
      if (!append) {
        this.cursor = '';
        node(this.ids.more).hidden = true;
      }
      status.textContent = done;
      if (!isUnauthorized(failure)) node(this.ids.error).textContent = errorMessage(failure);
    } finally {
      if (ticket === this.generation) this.wait(false);
    }
  }
}
