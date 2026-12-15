import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import { build } from '../scripts/build.mjs';

const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-share-'));
test.after(() => fs.rmSync(outDir, { recursive: true, force: true }));
const result = build({ outDir });
const read = (file) => fs.readFileSync(path.join(outDir, file), 'utf8');
const asset = read('assets/' + result.fingerprintedJs);

test('guides and tools offer only the localized canonical page even without JavaScript', () => {
  for (const route of [
    'guias/como-ler-precos', 'guias/como-calcular-consumo-medio',
    'en/guides/anp-weekly-price-survey', 'es/guias/ahorrar-combustible',
    'ferramentas/etanol-ou-gasolina', 'en/tools/ethanol-or-gasoline-calculator',
    'es/herramientas/calculadora-etanol-o-gasolina',
  ]) {
    const html = read(route + '/index.html');
    assert.equal(html.match(/data-page-share\b/g)?.length, 1, route);
    const canonical = html.match(/rel="canonical" href="([^"]+)"/)[1];
    const link = html.match(/<a [^>]*href="(https:\/\/wa\.me\/\?text=[^"]+)"[^>]*>/);
    assert.equal(new URL(link[1]).searchParams.get('text'), canonical);
    assert.ok(link[0].includes('referrerpolicy="no-referrer"') && link[0].includes('rel="noopener noreferrer"'));
    assert.ok(html.includes('data-share-native hidden') && html.includes('data-share-copy hidden'));
    assert.ok(html.includes('value="' + canonical + '" readonly'));
    assert.ok(html.indexOf('data-page-share') > html.indexOf('data-tool-result'));
  }
  for (const route of ['', 'guias/', 'privacidade/', 'excluir-conta/', 'como-usar/', 'ferramentas/']) {
    assert.ok(!read(route + 'index.html').includes('data-page-share'), route);
  }
});

test('preview and custom origins never offer a public share', () => {
  const before = process.env.PREVIEW;
  try {
    for (const preview of [false, true]) {
      process.env.PREVIEW = preview ? '1' : '0';
      build({ outDir: path.join(outDir, 'private'), origin: preview ? undefined : 'https://example.org' });
      assert.ok(!read('private/guias/como-ler-precos/index.html').includes('data-page-share'));
      assert.ok(!read('private/ferramentas/etanol-ou-gasolina/index.html').includes('data-page-share'));
    }
  } finally {
    if (before === undefined) delete process.env.PREVIEW;
    else process.env.PREVIEW = before;
  }
});

const url = 'https://abastevo.com.br/ferramentas/etanol-ou-gasolina/';
function controls(navigator, focus = {}) {
  const nodes = {};
  for (const key of ['native', 'copy', 'fallback', 'url', 'status']) {
    nodes[key] = {
      hidden: key !== 'fallback', value: url,
      addEventListener(type, handler) { this[type] = handler; },
      focus() { this.focused = true; },
      select() { this.selected = true; },
    };
  }
  const group = {
    dataset: { copied: 'OK', manual: 'Select', unavailable: 'Try another option' },
    querySelector(selector) { return nodes[selector.match(/^\[data-share-(\w+)\]$/)[1]]; },
  };
  const document = {
    title: 'Public calculator', readyState: 'loading', addEventListener() {},
    get activeElement() { return focus.current; },
    querySelector: (selector) => selector === '[data-page-share]' ? group : null,
    querySelectorAll: () => [],
  };
  vm.runInNewContext(asset + '\nsetupPageShare()', {
    document, navigator, location: { href: url + '?cidade=private#medias=4444,5555,2026-12-12' },
  });
  return nodes;
}

test('a late permission failure does not move focus away from the next action', async () => {
  for (const action of ['native', 'copy']) {
    const focus = {};
    let deny;
    const request = () => new Promise((_, reject) => { deny = reject; });
    const ui = controls({ share: request, clipboard: { writeText: request } }, focus);
    focus.current = ui[action];
    const pending = ui[action].click();
    focus.current = { id: 'play' };
    deny(new Error('denied'));
    await pending;
    assert.ok(!ui.url.selected && !ui.url.focused && !ui.fallback.focused);
    assert.ok(ui.status.textContent);
  }
});

test('sharing is opt-in, cancellation stays quiet and failed sharing offers a manual choice', async () => {
  const calls = [];
  let failure;
  const ui = controls({ share: async (payload) => { calls.push({ ...payload }); if (failure) throw failure; } });
  assert.equal(calls.length, 0);
  assert.equal(ui.native.hidden, false);
  assert.equal(ui.fallback.hidden, true);
  await ui.native.click();
  assert.deepEqual(calls, [{ title: 'Public calculator', url }]);
  failure = Object.assign(new Error(), { name: 'AbortError' });
  await ui.native.click();
  assert.equal(ui.fallback.hidden, true);
  failure = new Error('denied');
  await ui.native.click();
  assert.equal(ui.fallback.hidden, false);
  assert.ok(ui.fallback.focused);
  assert.equal(ui.status.textContent, 'Try another option');
});

test('copy uses the clean URL and selects the visible link when permission is denied', async () => {
  const copied = [];
  const ui = controls({ clipboard: { writeText: async (value) => copied.push(value) } });
  assert.equal(ui.native.hidden, true);
  assert.equal(ui.fallback.hidden, false);
  assert.equal(ui.copy.hidden, false);
  await ui.copy.click();
  assert.deepEqual(copied, [url]);
  assert.equal(ui.status.textContent, 'OK');
  for (const browser of [{}, { clipboard: { writeText: async () => { throw new Error('denied'); } } }]) {
    const denied = controls(browser);
    await denied.copy.click();
    assert.equal(denied.url.hidden, false);
    assert.ok(denied.url.selected && denied.url.focused);
    assert.equal(denied.status.textContent, 'Select');
  }
});
