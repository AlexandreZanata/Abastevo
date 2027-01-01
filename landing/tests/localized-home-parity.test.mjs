import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';

const root = path.resolve(import.meta.dirname, '..');

function builtHomes(options, verify) {
  const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-home-parity-'));
  try {
    const result = build({ projectRoot: root, outDir: out, ...options });
    const read = (rel) => fs.readFileSync(path.join(out, rel), 'utf8');
    const main = (rel) => read(rel).match(/<main\b[\s\S]*?<\/main>/)?.[0] || '';
    verify(main('index.html'), main('en/index.html'), main('es/index.html'), read(`assets/${result.fingerprintedJs}`), read);
  } finally {
    fs.rmSync(out, { recursive: true, force: true });
  }
}

test('localized homes retain the Portuguese modules and usable controls without JavaScript', () =>
  builtHomes({}, (pt, en, es, js) => {
    const sections = (html) => [...html.matchAll(/<section\b([^>]*)>/g)].map(([, attributes]) => attributes);
    const faqItems = (html) => [...html.matchAll(/<details class="faq-item">/g)].length;
    const tiles = (html, name) => {
      const section = html.match(new RegExp(`<section id="${name}"[\\s\\S]*?</section>`))?.[0] || '';
      return [...section.matchAll(/<li>/g)].length;
    };
    for (const [html, location, type, route] of [
      [en, 'State', 'Station, CNPJ or brand', '/en/search/'],
      [es, 'Estado', 'Estación, CNPJ o marca', '/es/buscar/'],
    ]) {
      assert.deepEqual(sections(html), sections(pt));
      assert.equal(faqItems(html), faqItems(pt));
      assert.equal(tiles(html, 'guias-populares'), tiles(pt, 'guias-populares'));
      assert.equal(tiles(html, 'ferramentas'), tiles(pt, 'ferramentas'));
      assert.ok(html.includes(`<form class="lp-search" action="${route}" method="get"`));
      assert.equal([...html.matchAll(/<option value="[A-Z]{2}">/g)].length, 27);
      assert.ok(html.includes(`<option value="">${location}</option>`));
      assert.match(html, /<input type="search" name="q" maxlength="80" autocomplete="off"/);
      assert.ok(html.includes(`placeholder="${type}"`));
      assert.doesNotMatch(html, /Search results are in Portuguese|resultados de la búsqueda están en portugués/);
      assert.match(html, /data-copy-target="#btn-github" data-copy-success="[^"]+"/);
      assert.ok(html.includes('class="store-btn channel-web" href="' + route + '"'));
      assert.doesNotMatch(html, /class="channel-ready"/);
      assert.equal([...html.matchAll(/class="app-shot"/g)].length, [...pt.matchAll(/class="app-shot"/g)].length);
      assert.doesNotMatch(html, /<img[^>]*\/assets\/app\//, 'no screenshots of the app in Portuguese on a translated page');
      assert.match(html, /href="\/#aplicativo" hreflang="pt-BR"/);
      assert.match(html, /class="store-btn store-pill" aria-disabled="true"/);
      assert.doesNotMatch(html, /\{\{HOME_|Conheça o aplicativo|Perguntas frequentes|Dados abertos, direto no navegador|Copiar link/);
    }
    assert.match(en, /href="\/en\/methodology\/"/);
    assert.match(es, /href="\/es\/metodologia\/"/);
    assert.match(js, /dataset\[.copySuccess.\]/);
    for (const html of [pt, en, es]) {
      assert.doesNotMatch(html, /play\.google\.com\/store|utm_campaign|Continuar com o Google|Continue with Google|Continuar con Google/);
    }
  }));

test('the locale homes respect the verified Play Store publication switch', () =>
  builtHomes({ storeState: 'published', storeUrl: 'https://play.google.com/store/apps/details?id=com.abastevo' }, (pt, en, es, _js, read) => {
    const sitemap = read('sitemap.xml');
    const homeDate = (route) => sitemap.split(`<loc>https://abastevo.com.br${route}</loc>`)[1]?.match(/<lastmod>([^<]+)/)?.[1];
    for (const route of ['/en/', '/es/']) {
      assert.ok(homeDate(route) >= homeDate('/'), route + ' includes changes to the shared home template');
    }
    const play = (campaign) => 'href="https://play.google.com/store/apps/details?id=com.abastevo&amp;referrer='
      + encodeURIComponent('utm_source=abastevo_site&utm_medium=web&utm_campaign=' + campaign) + '"';
    for (const [html, path, label, prelaunch, guest, signUp] of [
      [pt, 'index.html', 'Ver na Google Play', 'Em breve no Google Play', 'sem conta', 'Continuar com o Google'],
      [en, 'en/index.html', 'View on Google Play', 'Coming soon to Google Play', 'without an account', 'Continue with Google'],
      [es, 'es/index.html', 'Ver en Google Play', 'Próximamente en Google Play', 'sin cuenta', 'Continuar con Google'],
    ]) {
      const hero = html.match(/<section class="hero">([\s\S]+?)<\/section>/)[1];
      const heroLink = hero.indexOf(play('home_hero'));
      assert.equal([...html.matchAll(/href="https:\/\/play\.google\.com\//g)].length, 2, path);
      assert.ok(heroLink > hero.indexOf('</form>') && heroLink < hero.indexOf('class="national-pump"'), path + ' places Play between search and the pump');
      assert.ok(html.match(/<section id="aplicativo"[\s\S]*?<\/section>/)[0].includes(play('home_app')), path + ' retains the gallery link');
      assert.ok(hero.includes(guest), path + ' explains guest search');
      assert.ok(!hero.includes(signUp) && html.split('class="faq-list"')[1].includes(signUp), path + ' explains Google sign-up in the FAQ');
      const cards = html.split('class="app-channels"')[1].split('</section>')[0];
      assert.deepEqual([...cards.matchAll(/data-channel="(\w+)"/g)].map(m => m[1]), ['android', 'iphone', 'github']);
      assert.equal([...cards.matchAll(/<img [^>]+\.webp" width="512" height="512" loading="lazy" decoding="async" alt=""/g)].length, 3);
      assert.match(cards, /class="channel-ready"/);
      assert.match(cards, /class="channel-soon"/);
      assert.doesNotMatch(cards, /\.png|apps\.apple\.com|itunes\.apple\.com/);
      const android = html.match(/<section id="aplicativo"[\s\S]*?<p class="channel-text">([^<]+)<\/p>/)[1];
      const [free, limit] = {
        'index.html': ['primeiro veículo grátis', 'até 3 veículos neste aparelho'],
        'en/index.html': ['first vehicle for free', 'up to 3 vehicles on this device'],
        'es/index.html': ['primer vehículo gratis', 'hasta 3 vehículos en este dispositivo'],
      }[path];
      assert.ok(android.includes(free) && android.includes(limit), path + ' specifies the local vehicle allowance');
      assert.ok(android.indexOf(free) < android.indexOf('Premium'), path + ' describes free use before Premium');
      assert.doesNotMatch(android, /R\$|30 dias|1 mês grátis|free trial|prueba gratis/i);
      assert.doesNotMatch(hero, /<input[^>]+type="(?:email|password)"|accounts\.google\.com|<button[^>]*>[^<]*Google/);
      assert.doesNotMatch(html, /\(planejado\)|\(planned\)|\(función prevista\)/);
      assert.ok(html.includes(`<strong>${label}</strong>`));
      assert.ok(!html.includes(prelaunch), 'published page drops the prelaunch pill');
      const graph = read(path).match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1];
      assert.doesNotMatch(graph, /referrer|utm_campaign/);
      const app = JSON.parse(graph)['@graph'].find((node) => node['@type'] === 'MobileApplication');
      assert.equal(app?.installUrl, 'https://play.google.com/store/apps/details?id=com.abastevo');
    }
  }));
