import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from '../scripts/build.mjs';
import { dueReadings, readingStages } from './fixtures/readings.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');

function emittedHtml(outDir) {
  const pages = [];
  function walk(rel) {
    const abs = path.join(outDir, rel);
    for (const entry of fs.readdirSync(abs, { withFileTypes: true })) {
      const entryRel = path.join(rel, entry.name);
      if (entry.isDirectory()) {
        walk(entryRel);
      } else if (entry.name.endsWith('.html')) {
        pages.push(entryRel);
      }
    }
  }
  walk('');
  return pages;
}

test('plain anchors, headings and keyboard affordances hold on every page', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-nav-'));
  try {
    build({ projectRoot: root, outDir });
    const pages = emittedHtml(outDir);
    assert.ok(pages.length >= 20, `expected all emitted pages, got ${pages.length}`);

    for (const rel of pages) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');

      // 1. Skip link targets the main landmark.
      assert.match(html, /href="#conteudo"/, `${rel} skip link`);
      assert.match(html, /<main id="conteudo"/, `${rel} main landmark`);

      // 2. Every in-page anchor resolves (keyboard/screen-reader traversal intact).
      for (const href of [...html.matchAll(/href="#([^"]+)"/g)].map((m) => m[1])) {
        assert.ok(html.includes(`id="${href}"`), `${rel} dead anchor #${href}`);
      }

      // 3. Exactly one h1; no skipped heading levels.
      assert.equal((html.match(/<h1[\s>]/g) || []).length, 1, `${rel} single h1`);
      const levels = [...html.matchAll(/<h([1-6])[\s>]/g)].map((m) => Number(m[1]));
      for (let i = 1; i < levels.length; i++) {
        assert.ok(levels[i] - levels[i - 1] <= 1, `${rel} skipped heading level`);
      }

      // 4. Interactive disclosure stays native (no JS-only widgets).
      assert.doesNotMatch(html, /role="button"/, `${rel} div-button`);
    }

    // 5. Visible focus ring survives in the shipped stylesheet.
    const cssFile = fs.readdirSync(path.join(outDir, 'assets')).find((f) => /^styles\.[a-f0-9]{8}\.css$/.test(f));
    const css = fs.readFileSync(path.join(outDir, 'assets', cssFile), 'utf8');
    assert.match(css, /:focus-visible/);
    assert.match(css, /outline:\s*3px/);
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('mobile hamburger menu is native disclosure on every page', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-nav-mobile-'));
  try {
    build({ projectRoot: root, outDir });
    for (const rel of emittedHtml(outDir)) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
      assert.match(html, /<details class="nav-toggle"(?: name="landing-header")?>/, `${rel} disclosure wrapper`);
      assert.match(
        html,
        /<summary class="nav-button" aria-label="[^"]+">/,
        `${rel} labelled toggle`
      );
    }
    const cssFile = fs.readdirSync(path.join(outDir, 'assets')).find((f) => /^styles\.[a-f0-9]{8}\.css$/.test(f));
    const css = fs.readFileSync(path.join(outDir, 'assets', cssFile), 'utf8');
    assert.match(css, /\.nav-toggle\[open\] \.site-nav/);
    assert.match(css, /max-width:\s*47\.999rem/);
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('shared article headers keep GitHub and the home consultation CTA', async (t) => {
  for (const stage of readingStages(t)) await t.test(stage.name, () => {
    const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-header-'));
    try {
      build({ projectRoot: root, outDir, readingsDir: stage.readingsDir, today: stage.today });
      const pages = emittedHtml(outDir);
      for (const route of dueReadings(stage)) assert.ok(pages.includes(`${route.slice(1)}index.html`), `${route} is emitted`);
      for (const rel of pages) {
        const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
        assert.match(
          html,
          /href="https:\/\/github\.com\/AlexandreZanata\/abastevo"[^>]*target="_blank"[^>]*rel="noopener"/,
          `${rel} GitHub button opens a new tab`
        );
        // Locale pages have the localized header, without the Portuguese CTAs.
        if (/^(en|es)\//.test(rel)) continue;
        if (rel === '404.html' || /^(billing|chamados|fiscal|pauta|revendas|ia|pesquisa-com-ia|guias|como-usar|ferramentas|sobre|politica-editorial|privacidade|excluir-conta|termos|regulamento-abastevo-coins|contribuidores|pedagios|free-flow|telefones-das-rodovias|consumo-de-carros|tarifa-de-energia|oleo-de-motor|piso-minimo-de-frete|artigos|glossario)\//.test(rel)) {
          assert.match(html, /class="pill-light hide-sm" href="\/consultar\/">Consultar preços<\/a>/, `${rel} home consultation CTA`);
          assert.match(html, /href="\/#aplicativo"/, `${rel} app availability remains on the home`);
        } else {
          assert.match(html, /Em breve no Google Play/, `${rel} prelaunch Play pill`);
        }
      }
    } finally {
      fs.rmSync(outDir, { recursive: true, force: true });
    }
  });
});
