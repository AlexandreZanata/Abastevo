import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import vm from 'node:vm';
import { computeHash } from '../scripts/build.mjs';

test('shared navigation fingerprints match the independently published portal', () => {
  for (const [extension, expected] of [['js', '04319bdd'], ['css', '20813bbe']]) {
    const source = fs.readFileSync(new URL('../static/assets/navigation.' + extension, import.meta.url));
    assert.equal(computeHash(source), expected, 'also update portalgen templates and allowlist on change');
  }
});

function visit(path, preferences = {}, prerendering = false) {
  const events = [];
  const handlers = {};
  const location = new URL('https://abastevo.com.br' + path);
  const listen = (name, fn) => { (handlers[name] ??= []).push(fn); };
  const dispatch = (name, event = {}) => handlers[name]?.forEach(fn => fn(event));
  const document = {
    prerendering, documentElement: { lang: 'pt-BR' }, addEventListener: listen,
    querySelectorAll: () => [], visibilityState: 'visible',
    createElement: () => ({ setAttribute() {}, remove() {} }),
    body: { append() {} },
  };
  const window = { addEventListener: listen };
  const source = fs.readFileSync(new URL('../static/assets/navigation.js', import.meta.url), 'utf8');
  vm.runInNewContext(source, {
    navigator: preferences, window, document, location, URL, clearTimeout, setTimeout,
    Element: Object,
    fetch: (url, options) => {
      assert.equal(url, '/v1/usage/web');
      assert.equal(options.method, 'POST');
      assert.equal(options.credentials, 'omit');
      assert.equal(options.keepalive, true);
      assert.equal(options.redirect, 'error');
      assert.equal(options.referrerPolicy, 'no-referrer');
      assert.equal(options.headers['Content-Type'], 'application/json');
      events.push(JSON.parse(options.body));
      return Promise.reject(new Error('Offline'));
    },
  });
  const click = (href, props = {}) => dispatch('click', {
    isTrusted: true, button: 0, target: { closest: () => ({ href, hasAttribute: () => false, target: '_blank' }) }, ...props,
  });
  return { events, dispatch, click };
}

test('public visit and Play click send only two fixed labels, without impeding the link', () => {
  for (const [path, page] of [
    ['/?uf=MT', 'home'], ['/es/', 'home'], ['/en/guides/example/', 'guide'],
    ['/pauta/?ref=SAMPLE#conta', 'pauta'], ['/precos/gasolina-comum/mt/cuiaba/', 'prices'],
    ['/es/precios/', 'prices'], ['/en/fuel-prices/', 'prices'], ['/ferramentas/', 'other'],
  ]) {
    const { events, click, dispatch } = visit(path);
    dispatch('pagehide', { persisted: true });
    dispatch('pageshow', { persisted: true });
    dispatch('hashchange');
    const play = 'https://play.google.com/store/apps/details?id=com.abastevo';
    click(play + '.other');
    click(play.replace('com/', 'com.invalid/'));
    click(play, { isTrusted: false });
    click(play, { defaultPrevented: true });
    click(play + '&referrer=campaign');
    assert.deepEqual(events, [{ event: 'visit', page }, { event: 'play_click', page }]);
  }
});

test('privacy preferences, private routes and prerendering prevent automatic events', () => {
  for (const setting of [{ doNotTrack: '1' }, { doNotTrack: 'yes' }, { globalPrivacyControl: true }]) {
    const { events, click } = visit('/pauta/', setting);
    click('https://play.google.com/store/apps/details?id=com.abastevo');
    assert.deepEqual(events, []);
  }
  for (const url of ['/admin/login/', '/empresas/', '/conta/', '/es/cuenta/', '/en/delete-account/', '/excluir-conta/', '/%61dmin/']) {
    assert.deepEqual(visit(url).events, []);
  }
  const { events, dispatch } = visit('/', {}, true);
  assert.equal(events.length, 0);
  dispatch('prerenderingchange');
  assert.deepEqual(events, [{ event: 'visit', page: 'home' }]);
});
