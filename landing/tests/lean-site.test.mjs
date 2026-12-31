/** Replays the cases of contracts/lean (Site…) against the code of the public pages. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import vm from 'node:vm';
import { slugify } from '../scripts/content/markdown.mjs';

// The page loads this module as the project compiler writes it.
const root = path.resolve(import.meta.dirname, '..');
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-lean-'));
test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc',
  ['--project', path.join(root, 'tsconfig.json'), '--outDir', dir], { cwd: root, stdio: 'pipe' });
fs.writeFileSync(path.join(dir, 'package.json'), '{"type":"module"}');
const load = (name) => import(pathToFileURL(path.join(dir, name)).href);
const { budgetForLitres, matchAddresses } = await load('search.js');
const { freightFloor, summarizeTolls } = await load('road-tools.js');
const { oilCells, tollCells } = await load('road-pages.js');

function replay(model, answer) {
  const file = path.resolve(root, '../contracts/testdata/lean', `${model}.json`);
  const { model: name, cases } = JSON.parse(fs.readFileSync(file, 'utf8'));
  assert.equal(name, model);
  assert.ok(cases.length > 0);
  for (const { in: input, out } of cases) assert.deepEqual(answer(input), out, JSON.stringify(input));
}

test('a budget counts exactly the prices that the money covers', () => {
  replay("site/budget-fit", ({ prices, litres, cents, ...unknown }) => {
    assert.deepEqual(unknown, {});
    return budgetForLitres(prices, litres, cents);
  });
});

test('an address search finds whole words and offers one correction of one letter', () => {
  replay("site/address-search", ({ stations, query, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const rows = stations.map((a, i) => ({ i: String(i), n: 'Posto', a }));
    const { matches, suggestion } = matchAddresses(rows, query);
    return { found: matches.map((row) => Number(row.i)), suggestion };
  });
});

test('the landing writes the readable part of an address like the portal', () => {
  replay("site/readable-text", ({ name, ...unknown }) => {
    assert.deepEqual(unknown, {});
    return slugify(name);
  });
});

test('a toll row keeps zero, unknown and charged by distance apart', () => {
  const same = (...words) => Object.fromEntries(words.map((word) => [word, word]));
  const strings = {
    decimal: ',', price: same('none', 'free'), kind: same('FREE_FLOW'),
    status: same('OFFICIAL', 'COMMUNITY', 'UNCONFIRMED', 'UNKNOWN', 'BY_DISTANCE'),
  };
  const statuses = ['OFFICIAL', 'COMMUNITY', 'UNCONFIRMED', 'UNKNOWN'];
  replay("site/toll-row", ({ car, moto, axle, status, byDistance, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const row = ['Praça', 0, '', 'BR-116', 'SP', car, moto, axle, statuses.indexOf(status), byDistance ? 1 : 0];
    // The page joins the currency and the figure with a space that never breaks.
    return tollCells(row, strings).slice(1).map((cell) => cell.replace(/\u00a0/g, ' '));
  });
});

test('the sum of a trip hides no toll', () => {
  replay("site/toll-sum", ({ vehicle, tolls, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const { freeFlow, ...summary } = summarizeTolls(tolls.map(({ regular, weekend, status, byDistance }) => ({
      name: 'T', kind: 'PLAZA', road: null, uf: null, ...regular,
      car_weekend: weekend.car, moto_weekend: weekend.moto, axle_weekend: weekend.axle,
      price_status: status, by_distance: byDistance,
    })), vehicle);
    assert.equal(freeFlow, 0);
    return summary;
  });
});

test('a typed distance gives the freight floor of the service without the service', () => {
  replay("site/typed-freight", ({ columns, combination, highPerformance, axles, metres, back, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const row = Object.fromEntries(columns.map(({ axles: n, ccd, cc }) => [n, [ccd, cc]]));
    const tables = Object.fromEntries(['A', 'B', 'C', 'D'].map((letter) => [letter, { GENERAL: row }]));
    const floor = freightFloor({ act: 'act', effective_from: '2026-09-30', tables }, {
      distanceKm: metres / 1000, axles, cargo: 'GENERAL', combination, highPerformance, emptyReturn: back,
    });
    if (floor === null) return null;
    assert.deepEqual([floor.distance_m, floor.axles, floor.toll, floor.total],
      [Math.max(1, metres), axles, 0, floor.floor]);
    return {
      table: floor.table, axles: floor.axles_used, displacement: floor.displacement, loading: floor.loading,
      emptyReturn: floor.empty_return, floor: floor.floor,
    };
  });
});

test('the rate of a motor oil needs five samples', () => {
  replay("site/oil-rate", ({ samples, nonconforming, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const [, , , rate] = oilCells(['A', 'B', samples, nonconforming, 2026], { decimal: '.', fewSamples: 'few' });
    if (rate === 'few') return null;
    assert.match(rate, /^\d+\.\d%$/);
    return Math.round(Number(rate.slice(0, -1)) * 10);
  });
});

test('one document reports one visit, the openings of the store and nothing that is private', () => {
  const source = fs.readFileSync(path.join(root, 'static/assets/navigation.js'), 'utf8');
  replay("site/web-visit", ({ path: address, gpc, dnt, prerendering, steps, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const sent = [];
    const handlers = [];
    const target = { addEventListener: (type, fn, options) => { handlers.push({ type, fn, once: options?.once }); } };
    const dispatch = (type, event = {}) => {
      for (const handler of handlers.filter((one) => one.type === type)) {
        if (handler.once) handlers.splice(handlers.indexOf(handler), 1);
        handler.fn(event);
      }
    };
    const document = {
      ...target, prerendering, documentElement: { lang: 'pt-BR' }, querySelectorAll: () => [],
      createElement: () => ({ setAttribute() {} }), body: { append() {} },
    };
    vm.runInNewContext(source, {
      navigator: { globalPrivacyControl: gpc, doNotTrack: dnt[0], msDoNotTrack: dnt[1] },
      window: { ...target, doNotTrack: dnt[2] }, document, location: new URL('https://abastevo.com.br' + address),
      URL, Element: Object, clearTimeout() {}, setTimeout() {},
      fetch: async (url, { body, credentials, referrerPolicy }) => {
        assert.deepEqual([url, credentials, referrerPolicy], ['/v1/usage/web', 'omit', 'no-referrer']);
        sent.push(JSON.parse(body));
      },
    });
    for (const step of steps) {
      if (typeof step === 'string') {
        dispatch(step, { persisted: true });
        continue;
      }
      const { trusted, prevented, aux, download, href } = step;
      dispatch(aux === null ? 'click' : 'auxclick', {
        isTrusted: trusted, defaultPrevented: prevented, button: aux ?? 0,
        target: { closest: () => ({ href, target: '_blank', hasAttribute: (name) => name === 'download' &&
          download }) },
      });
    }
    return sent;
  });
});

test('the notice of a slow page appears late, goes away and never stops the reader', () => {
  const source = fs.readFileSync(path.join(root, 'static/assets/navigation.js'), 'utf8');
  const here = 'https://abastevo.com.br/guias/';
  replay("site/page-notice", ({ events, ...unknown }) => {
    assert.deepEqual(unknown, {});
    const handlers = [];
    const target = { addEventListener: (type, fn) => { handlers.push({ type, fn }); } };
    const dispatch = (type, event = {}) => { for (const one of handlers) if (one.type === type) one.fn(event); };
    const notice = { setAttribute() {}, textContent: '' };
    let now = 0;
    let timers = [];
    const setTimeout = (fn, ms) => { const timer = { fn, at: now + ms }; timers.push(timer); return timer; };
    const document = {
      ...target, documentElement: { lang: 'pt-BR' }, querySelectorAll: () => [],
      createElement: () => notice, body: { append() {} },
    };
    vm.runInNewContext(source, {
      navigator: {}, window: target, document, location: new URL(here), URL, Element: Object, setTimeout,
      clearTimeout: (timer) => { timers = timers.filter((one) => one !== timer); }, fetch: async () => {},
    });
    // The page may look at an event; it may never stop it.
    const free = { preventDefault: () => assert.fail('stopped'), stopPropagation: () => assert.fail('stopped') };
    return events.map((event) => {
      if (typeof event === 'string') dispatch(event);
      else if (typeof event === 'number') {
        const until = now + event;
        for (let next; (next = timers.filter((one) => one.at <= until).sort((a, b) => a.at - b.at)[0]);) {
          timers = timers.filter((one) => one !== next);
          now = next.at;
          next.fn();
        }
        now = until;
      } else if ('get' in event) {
        const action = event.own ? 'https://abastevo.com.br/consultar/' : 'https://example.com/';
        dispatch('submit', {
          ...free, defaultPrevented: event.prevented,
            target: { method: event.get ? 'get' : 'post', action, target: '' },
        });
      } else {
        const origin = event.own ? 'https://abastevo.com.br' : 'https://example.com';
        const href = event.here ? here + '#fontes' : origin + (event.folder ? '/precos/' : '/precos.csv');
        const link = {
          href, target: event.newTab ? '_blank' : '',
          hasAttribute: (name) => name === 'download' && event.download,
        };
        dispatch('click', {
          ...free, isTrusted: event.trusted, defaultPrevented: event.prevented, button: 0, ctrlKey: event.held,
          target: { closest: () => link },
        });
      }
      assert.ok(['', 'Carregando página…'].includes(notice.textContent));
      return notice.textContent !== '';
    });
  });
});

// B-BR-SEO-62.
test('nobody between the site and the reader may change a page, and only the scripts of the site run', () => {
  const headers = fs.readFileSync(path.join(root, 'static/_headers'), 'utf8');
  const everyPage = headers.split(/\n(?=\/)/).find((block) => block.startsWith('/*\n'));
  assert.match(everyPage, /Cache-Control: public, max-age=3600, must-revalidate, no-transform\n/);
  const policy = everyPage.match(/Content-Security-Policy: (.*)/)[1];
  assert.match(policy, /script-src 'self'(?:;|$)/);
  assert.doesNotMatch(policy, /unsafe-inline|unsafe-eval/);
});
