import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build, validateStoreState } from '../scripts/build.mjs';
import { listHtmlPages } from '../scripts/check.mjs';
import qrcode from 'qrcode-generator';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');

test('store state: prelaunch displays honest notice and no fake store links', () => {
  const tmpOut = path.join(root, '.test-dist-store-prelaunch-' + Date.now());
  try {
    build({ projectRoot: root, outDir: tmpOut, storeState: 'prelaunch' });
    const indexHtml = fs.readFileSync(path.join(tmpOut, 'index.html'), 'utf8');

    assert.match(indexHtml, /Em breve no Google Play/);
    assert.match(indexHtml, /aria-disabled="true"/);
    assert.doesNotMatch(indexHtml, /class="channel-ready"/);
    assert.match(indexHtml, /class="channel-soon"/);
    assert.doesNotMatch(indexHtml, /play\.google\.com\/store/);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('store state: default build stays prelaunch until a verified listing exists', () => {
  const tmpOut = path.join(root, '.test-dist-store-default-' + Date.now());
  try {
    build({ projectRoot: root, outDir: tmpOut });
    const indexHtml = fs.readFileSync(path.join(tmpOut, 'index.html'), 'utf8');

    assert.match(indexHtml, /Em breve no Google Play/);
    assert.doesNotMatch(indexHtml, /play\.google\.com\/store/);
    assert.doesNotMatch(indexHtml, /Baixar (agora|o app|na Google Play)/i);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('store state: published with valid URL renders verified Play Store link', () => {
  const tmpOut = path.join(root, '.test-dist-store-published-' + Date.now());
  const validUrl = 'https://play.google.com/store/apps/details?id=com.abastevo';
  try {
    build({
      projectRoot: root,
      outDir: tmpOut,
      storeState: 'published',
      storeUrl: validUrl,
    });
    const indexHtml = fs.readFileSync(path.join(tmpOut, 'index.html'), 'utf8');

    const links = [...indexHtml.matchAll(/<a href="(https:\/\/play\.google\.com[^"]+)"([^>]*)>/g)];
    assert.equal(links.length, 2);
    for (const [index, campaign] of ['home_hero', 'home_app'].entries()) {
      const [, href, attributes] = links[index];
      const url = new URL(href.replaceAll('&amp;', '&'));
      assert.deepEqual(url.searchParams.getAll('referrer'), [
        'utm_source=abastevo_site&utm_medium=web&utm_campaign=' + campaign,
      ]);
      url.searchParams.delete('referrer');
      assert.equal(url.href, validUrl);
      assert.match(attributes, /target="_blank"/);
      assert.match(attributes, /rel="noopener"/);
      assert.match(attributes, /referrerpolicy="no-referrer"/);
    }
    assert.match(indexHtml, /Ver na Google Play<\/strong>/);
    assert.doesNotMatch(indexHtml, /Em breve no Google Play/);
    assert.match(indexHtml, /class="channel-ready">Disponível</);
    assert.match(indexHtml, /<strong>Baixar na Google Play<\/strong>/);
    assert.match(indexHtml, /Código-fonte/);
    assert.match(indexHtml, /crédito visível ao projeto e ao criador/);
    assert.doesNotMatch(indexHtml, /apps\.apple\.com|itunes\.apple\.com/);
    const hubHtml = fs.readFileSync(path.join(tmpOut, 'como-usar', 'index.html'), 'utf8');
    assert.match(hubHtml, /href="\/#aplicativo">Aplicativo<\/a>/);
    assert.doesNotMatch(hubHtml, /Em breve no Google Play/);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

// The same text ships in both store states, so only the home may name one.
test('store state: no guide, calculator or tutorial calls the published app unfinished', () => {
  const tmpOut = path.join(root, '.test-dist-store-wording-' + Date.now());
  try {
    build({ projectRoot: root, outDir: tmpOut, storeState: 'published', storeUrl: 'https://play.google.com/store/apps/details?id=com.abastevo' });
    const pages = listHtmlPages(tmpOut).map((rel) => [rel, fs.readFileSync(path.join(tmpOut, rel), 'utf8')]);
    const unfinished = pages.filter(([, html]) => /em desenvolvimento|in development|under development|en desarrollo/i.test(html.replace(/\s+/g, ' ')));
    assert.deepEqual(unfinished.map(([rel]) => rel), []);
    // A wording fix must not make a translation look older than its source.
    const translated = pages.filter(([rel]) => /^(en\/(guides|tools|how-to)|es\/(guias|herramientas|como-usar))\//.test(rel));
    assert.ok(translated.length > 80, `expected the translated pages, got ${translated.length}`);
    for (const [rel, html] of translated) assert.match(html, /<meta name="robots" content="index,follow/, rel);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});

test('store state: invalid store URL or package rejected', () => {
  // 1. Missing storeUrl in published state
  assert.throws(
    () => validateStoreState('published', null),
    /storeUrl is required when storeState is "published"/
  );

  // 2. Insecure HTTP URL
  assert.throws(
    () => validateStoreState('published', 'http://play.google.com/store/apps/details?id=com.abastevo'),
    /Invalid store URL for published state/
  );

  // 3. Wrong package name
  assert.throws(
    () => validateStoreState('published', 'https://play.google.com/store/apps/details?id=com.otherapp'),
    /Invalid store URL for published state: expected verified Google Play URL with package com.abastevo/
  );

  // 4. Non-Play-Store domain
  assert.throws(
    () => validateStoreState('published', 'https://malicious.com/store/apps/details?id=com.abastevo'),
    /Invalid store URL for published state/
  );

  // 5. Invalid store state string
  assert.throws(
    () => validateStoreState('unknown-state', null),
    /Invalid storeState: must be 'prelaunch' or 'published'/
  );
});

test('published guides, calculators and lessons link to Play once without sharing user input', () => {
  const outDir = fs.mkdtempSync(path.join(root, '.test-dist-store-learning-'));
  const storeUrl = 'https://play.google.com/store/apps/details?id=com.abastevo';
  try {
    build({ projectRoot: root, outDir, storeState: 'published', storeUrl });
    const sections = {
      guide: ['guias', 'en/guides', 'es/guias'],
      calculator: ['ferramentas', 'en/tools', 'es/herramientas'],
      tutorial: ['como-usar', 'en/how-to', 'es/como-usar'],
    };
    for (const [family, dirs] of Object.entries(sections)) {
      for (const dir of dirs) {
        const files = fs.readdirSync(path.join(outDir, dir), { recursive: true })
          .filter((file) => path.basename(file) === 'index.html');
        assert.ok(files.length > 1, dir);
        for (const file of files) {
          const html = fs.readFileSync(path.join(outDir, dir, file), 'utf8');
          if (html.includes('content="noindex')) continue;
          const main = html.match(/<main\b[\s\S]*?<\/main>/)[0];
          const links = [...main.matchAll(/<a href="(https:\/\/play\.google\.com[^"]+)"([^>]*)>/g)];
          assert.equal(links.length, 1, dir + '/' + file);
          const url = new URL(links[0][1].replaceAll('&amp;', '&'));
          const referral = url.searchParams.get('referrer');
          url.searchParams.delete('referrer');
          assert.equal(url.href, storeUrl);
          assert.equal(referral, 'utm_source=abastevo_site&utm_medium=web&utm_campaign=' + family);
          assert.match(links[0][2], /referrerpolicy="no-referrer"/);
          assert.match(links[0][2], family === 'tutorial' && file === 'index.html' ? /rel="noopener"/ : /rel="noopener noreferrer"/);
          // The tutorial hub offers the app under its subject list.
          const hub = family === 'tutorial' && file === 'index.html';
          const language = dir.startsWith('en/') ? 0 : dir.startsWith('es/') ? 1 : 2;
          const labels = {
            hub: ['Get it on Google Play', 'Descargar en Google Play', 'Baixar no Google Play'],
            calculator: ['Get it on Google Play', 'Descargar en Google Play', 'Baixar na Google Play'],
            other: ['View on Google Play', 'Ver en Google Play', 'Ver na Google Play'],
          };
          const label = hub ? labels.hub : family === 'calculator' ? labels.calculator : labels.other;
          assert.ok(main.includes(label[language]), dir + '/' + file);
          if (!hub) {
            const cards = main.match(/<aside class="app-invite"[\s\S]*?<\/aside>/g);
            assert.equal(cards.length, 1);
            assert.match(cards[0], /invite-map-930w\.[a-f0-9]{8}\.webp" width="930" height="544" alt=""/);
            assert.match(cards[0], /class="invite-short"/);
            assert.match(cards[0], /class="invite-benefit"/);
            assert.match(cards[0], /fill="#4285f4"/);
            assert.equal(cards[0].match(/<a /g).length, 1);
          }
          if (family === 'calculator') {
            const card = main.match(/<aside class="app-invite"[\s\S]*?<\/aside>/)[0];
            assert.ok(card.includes(['Compare prices before you travel', 'Compara precios antes de viajar', 'Compare preços antes de viajar'][language]));
            assert.ok(card.includes('<span class="qr-direction"> →</span>'));
            assert.ok(card.includes(['Scan to download', 'Escanea para descargar', 'Escaneie para baixar'][language]));
            const qr = card.match(/src="(\/assets\/play-calculator\.[a-f0-9]{8}\.svg)"/);
            assert.ok(qr, dir + '/' + file);
            const expected = qrcode(0, 'M');
            expected.addData(links[0][1].replaceAll('&amp;', '&'));
            expected.make();
            assert.equal(fs.readFileSync(path.join(outDir, qr[1]), 'utf8'), expected.createSvgTag(2));
          } else {
            assert.doesNotMatch(main, /play-calculator\./);
          }
          if (hub) assert.doesNotMatch(main, /class="app-invite"/, 'one invitation on the hub');
          const cta = main.indexOf(hub ? 'class="hub-play"' : 'class="app-invite"');
          assert.ok(cta > main.indexOf('</h1>'), `${dir}/${file} invites after the title: ${cta} ${main.indexOf('</h1>')}`);
          if (main.includes('data-tool-result')) {
            assert.ok(cta > main.indexOf('data-tool-result') && cta < main.indexOf('id="precos-de-referencia"'));
          }
          if (main.includes('class="lesson-nav"')) assert.ok(cta < main.indexOf('class="lesson-nav"'));
        }
      }
    }
    for (const file of ['privacidade/index.html', 'termos/index.html', 'excluir-conta/index.html', '404.html']) {
      assert.doesNotMatch(fs.readFileSync(path.join(outDir, file), 'utf8'), /app-invite|utm_campaign/);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('prelaunch keeps lessons, guides and calculators independent of the store', () => {
  const outDir = fs.mkdtempSync(path.join(root, '.test-dist-store-before-'));
  try {
    build({ projectRoot: root, outDir, storeState: 'prelaunch' });
    assert.ok(!fs.readdirSync(path.join(outDir, 'assets')).some(file => file.startsWith('play-calculator.')));
    for (const dir of ['como-usar/escolher-cidade', 'en/guides', 'es/herramientas', 'ferramentas/consumo-medio']) {
      assert.doesNotMatch(fs.readFileSync(path.join(outDir, dir, 'index.html'), 'utf8'), /app-invite|play\.google\.com/);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});
