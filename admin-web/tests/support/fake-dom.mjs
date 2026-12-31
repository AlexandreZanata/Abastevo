// Minimal DOM double for driving the compiled app.js in Node without a
// dependency. It models only what src/app.ts uses: elements by id from the
// shipped shell, createElement, a child tree, textContent, form/input
// properties, bubbling events, a tiny selector subset and window.history.
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { renderShell } from '../../scripts/portal.mjs';

// The panel waits 25 minutes before it says that a session is about to end.
// That wait alone must not keep a test file running.
const realTimeout = globalThis.setTimeout;
globalThis.setTimeout = (run, delay, ...rest) => {
  const timer = realTimeout(run, delay, ...rest);
  if (delay > 60_000) timer.unref();
  return timer;
};

// Selector subset: tag, [attr] or [attr="value"], e.g. 'input[name="override"]'.
function matches(node, selector) {
  const match = /^([a-z]*)(?:\[([a-z-]+)(?:="([^"]*)")?\])?$/.exec(selector);
  if (match === null) {
    throw new Error(`fake-dom: unsupported selector ${selector}`);
  }
  const [, tag, attr, value] = match;
  if (tag !== '' && node.tagName !== tag.toUpperCase()) return false;
  if (attr === undefined) return true;
  const actual = node.getAttribute(attr) ?? (typeof node[attr] === 'string' && node[attr] !== '' ? node[attr] : null);
  if (actual === null) return false;
  return value === undefined || actual === value;
}

export class FakeElement {
  constructor(tag) {
    this.tagName = tag.toUpperCase();
    this.children = [];
    this.parentNode = null;
    this.listeners = new Map();
    this.attributes = new Map();
    this.ownText = '';
    this.hidden = false;
    this.disabled = false;
    this.checked = false;
    this.value = '';
    this.type = '';
    this.name = '';
    this.className = '';
    this.placeholder = '';
  }

  get firstChild() {
    return this.children[0] ?? null;
  }

  appendChild(child) {
    if (child.parentNode !== null) child.parentNode.removeChild(child);
    child.parentNode = this;
    this.children.push(child);
    return child;
  }

  removeChild(child) {
    const index = this.children.indexOf(child);
    if (index < 0) throw new Error('fake-dom: not a child');
    this.children.splice(index, 1);
    child.parentNode = null;
    return child;
  }

  get textContent() {
    return this.ownText + this.children.map((child) => child.textContent).join('');
  }

  set textContent(value) {
    for (const child of this.children) child.parentNode = null;
    this.children = [];
    this.ownText = String(value);
  }

  setAttribute(name, value) {
    this.attributes.set(name, String(value));
  }

  getAttribute(name) {
    return this.attributes.has(name) ? this.attributes.get(name) : null;
  }

  addEventListener(type, listener) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(listener);
  }

  focus() {
    FakeElement.focused = this;
  }

  // Layout is not modelled: a test that cares replaces it on the element.
  scrollIntoView() {}

  dispatch(type) {
    const event = {
      type,
      target: this,
      defaultPrevented: false,
      preventDefault() { this.defaultPrevented = true; },
    };
    for (let node = this; node !== null; node = node.parentNode) {
      for (const listener of node.listeners.get(type) ?? []) listener(event);
    }
    return event;
  }

  // Browser semantics: a disabled control ignores user clicks.
  click() {
    if (this.disabled) return;
    this.dispatch('click');
    if (this.tagName === 'BUTTON' && this.type === 'submit') {
      this.closest('form')?.dispatch('submit');
    }
  }

  closest(selector) {
    for (let node = this; node !== null; node = node.parentNode) {
      if (matches(node, selector)) return node;
    }
    return null;
  }

  querySelectorAll(selector) {
    const found = [];
    const visit = (node) => {
      for (const child of node.children) {
        if (matches(child, selector)) found.push(child);
        visit(child);
      }
    };
    visit(this);
    return found;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }
}

// Builds a document whose ids mirror the shipped shell, so a renamed or
// missing id in static/app/index.html fails the app tests too.
export function createDocument(shellHtml) {
  const byId = new Map();
  for (const match of shellHtml.matchAll(/<([a-z0-9]+)\b([^>]*)>/g)) {
    const [, tag, attrs] = match;
    const id = /\bid="([^"]+)"/.exec(attrs);
    if (id === null) continue;
    const node = new FakeElement(tag);
    node.setAttribute('id', id[1]);
    node.hidden = /\bhidden\b/.test(attrs);
    const type = /\btype="([^"]+)"/.exec(attrs);
    if (type !== null) node.type = type[1];
    if (tag === 'h1') node.ownText = /^[^<]*/.exec(shellHtml.slice(match.index + match[0].length))[0];
    const value = /\bvalue="([^"]*)"/.exec(attrs);
    if (value !== null) node.value = value[1];
    byId.set(id[1], node);
  }
  return {
    readyState: 'complete',
    title: /<title>([^<]*)/.exec(shellHtml)[1],
    getElementById: (id) => byId.get(id) ?? null,
    createElement: (tag) => new FakeElement(tag),
    get activeElement() { return FakeElement.focused ?? null; },
    addEventListener: () => {},
    dispatchEvent: () => true,
  };
}

export function createWindow(initialPath) {
  const listeners = [];
  const fire = (type) => { for (const [name, listener] of listeners) if (name === type) listener({ type }); };
  const location = { pathname: '', search: '' };
  const go = (url) => {
    const [pathname, query] = url.split('?');
    location.pathname = pathname;
    location.search = query === undefined ? '' : `?${query}`;
  };
  go(initialPath);
  return {
    location,
    history: {
      pushState: (_state, _title, url) => go(url),
      replaceState: (_state, _title, url) => go(url),
    },
    addEventListener: (type, listener) => { listeners.push([type, listener]); },
    fire,
    confirm: () => true,
    scrollTo() {},
    // Browser back/forward to an in-app path.
    popTo: (url) => {
      go(url);
      fire('popstate');
    },
  };
}

export function jsonResponse(status, body, extraHeaders = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...extraHeaders },
  });
}

// What the first screen reads for the owner, with nothing in it.
const HOME = {
  '/v1/admin/module-health': { looked_at: null, modules: [], incidents: [] },
  '/v1/admin/overview': { items: [] },
  '/v1/admin/audit': { items: [], next_cursor: '' },
  '/v1/admin/usage': { time_zone: '', active_paid_accounts: 0, days: [] },
  '/v1/admin/owner-overview': {
    generated_at: '2026-12-22T12:00:00Z', accounts_total: 0, pauta_active: 0, play_last_day: '', days: [], pages: [], regions: [],
    health: { database: true, schema: true, pool_total: 1, pool_busy: 0, survey_end: '', pending_jobs: 0, failed_jobs: 0 },
  },
};

// Compiles src/ once per test file; each mount imports app.js with a unique
// query so module state (session, cursors) starts fresh.
export function compileApp(root) {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'adm-web-app-'));
  const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
  execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc', [
    '--project', path.join(root, 'tsconfig.json'), '--outDir', outDir,
  ], { cwd: root, stdio: 'pipe' });
  let mounts = 0;
  return {
    outDir,
    // Loads that a test does not look at: they answer empty and are not
    // recorded. A test that cares passes its own list, or home: false.
    async mount({ fetchHandler, home = true, path: initialPath = '/admin/login/', background = ['/v1/admin/overview', '/v1/admin/station-claims', '/v1/admin/station-representations', '/v1/admin/organizations', '/v1/admin/second-factor'] }) {
      const document = createDocument(renderShell(fs.readFileSync(path.join(root, 'static', 'app', 'index.html'), 'utf8')));
      const window = createWindow(initialPath);
      const calls = [];
      globalThis.document = document;
      globalThis.window = window;
      globalThis.fetch = async (input, init = {}) => {
        const route = input.split('?')[0];
        if (home && window.location.pathname === '/admin/overview/' && route in HOME) return jsonResponse(200, HOME[route]);
        if (background.includes(route)) return jsonResponse(200, { items: [], next_cursor: '' });
        calls.push({ input, method: init.method ?? 'GET', body: init.body === undefined ? undefined : JSON.parse(init.body) });
        return fetchHandler(input, init, calls);
      };
      mounts += 1;
      await import(`${pathToFileURL(path.join(outDir, 'app.js')).href}?mount=${mounts}`);
      return { document, window, calls, byId: (id) => document.getElementById(id) };
    },
    cleanup() {
      fs.rmSync(outDir, { recursive: true, force: true });
    },
  };
}

// How many times a part of a tab was opened. The frame opens the tab only when
// `hidden` changes, so a part that is already open and stays open counts zero.
export function openings(element) {
  let { hidden } = element;
  let count = 0;
  Object.defineProperty(element, 'hidden', {
    get: () => hidden,
    set: (value) => { if (hidden && !value) count += 1; hidden = value; },
  });
  return () => count;
}

// Lets pending fetch promises and their continuations run.
export async function settle(rounds = 10) {
  for (let i = 0; i < rounds; i += 1) {
    await new Promise((resolve) => setImmediate(resolve));
  }
}
