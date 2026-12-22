import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from '../scripts/build.mjs';

// What a reader sees: tags and typographic quotes aside, text must match the source.
const visible = (html) => html.replace(/<\/(p|h2|h3|summary|li)>/g, ' ').replace(/<[^>]+>/g, '')
  .replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, '&').replace(/[“”]/g, '"').replace(/\s+/g, ' ');
const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');
// Every authored chapter: a folder under static/como-usar with its lesson data.
const CHAPTERS = fs.readdirSync(path.join(root, 'static', 'como-usar'), { withFileTypes: true })
  .filter((entry) => entry.isDirectory() && fs.existsSync(path.join(root, 'static', 'como-usar', entry.name, 'lesson.json')))
  .map((entry) => entry.name)
  .sort();

test('driver chapters render full text, true overlays and working prev/next', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-chapters-'));
  try {
    build({ projectRoot: root, outDir });
    for (const slug of CHAPTERS) {
      const lesson = JSON.parse(
        fs.readFileSync(path.join(root, 'static', 'como-usar', slug, 'lesson.json'), 'utf8'),
      );
      const page = fs.readFileSync(path.join(outDir, 'como-usar', slug, 'index.html'), 'utf8');

      // 1. Full text searchable without JS: every instruction/expected/recovery present.
      const text = visible(page);
      for (const step of lesson.steps) {
        const quoted = (value) => value.replace(/[“”]/g, '"');
        assert.ok(text.includes(quoted(step.instructionPtBr)), `${slug}/${step.stepId} instruction missing`);
        assert.ok(text.includes(quoted(step.expectedPtBr)), `${slug}/${step.stepId} expected missing`);
        assert.ok(text.includes(quoted(step.recoveryPtBr)), `${slug}/${step.stepId} recovery missing`);
        if (step.textOnly) {
          assert.ok(page.includes(step.textOnlyReasonPtBr), `${slug}/${step.stepId} text-only reason missing`);
        } else {
          assert.ok(page.includes(step.altPtBr), `${slug}/${step.stepId} alt missing`);
        }
      }

      // 2. Overlays use the native viewBox with true control rectangles.
      const svgs = [...page.matchAll(/<svg class="tutorial-overlay" viewBox="0 0 (\d+) (\d+)"[\s\S]*?<\/svg>/g)];
      const withTarget = lesson.steps.filter((s) => s.target);
      assert.equal(svgs.length, withTarget.length, `${slug} overlay count`);
      for (const [svg, step] of svgs.map((m, i) => [m, withTarget[i]])) {
        assert.equal(Number(svg[1]), step.nativeWidth);
        assert.equal(Number(svg[2]), step.nativeHeight);
        assert.ok(svg[0].includes(`<rect x="${step.target.x}" y="${step.target.y}"`), `${slug}/${step.stepId} rect`);
      }

      // 3. No app-write semantics: demonstration clicks stay links, never forms.
      assert.doesNotMatch(page, /<form/);
      assert.doesNotMatch(page, /submit|api\/|fetch\(/);

      // 4. Prev/next and hub links resolve to emitted pages.
      const nav = page.match(/<nav class="lesson-nav"[\s\S]*?<\/nav>/)[0];
      for (const href of [...nav.matchAll(/href="(\/[^"]*)"/g)].map((m) => m[1])) {
        const rel = href === '/' ? 'index.html' : href.slice(1) + 'index.html';
        assert.ok(fs.existsSync(path.join(outDir, rel)), `${slug} dead nav ${href}`);
      }
    }

    // 5. Sitemap lists the shipped chapters with stable canonical URLs.
    const sitemap = fs.readFileSync(path.join(outDir, 'sitemap.xml'), 'utf8');
    for (const slug of CHAPTERS) {
      assert.ok(sitemap.includes(`<loc>https://abastevo.com.br/como-usar/${slug}/</loc>`), slug);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('chapters carry honest recovery paths and no success promises', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-chapters-neg-'));
  try {
    build({ projectRoot: root, outDir });
    for (const slug of CHAPTERS) {
      const lesson = JSON.parse(
        fs.readFileSync(path.join(root, 'static', 'como-usar', slug, 'lesson.json'), 'utf8'),
      );
      const page = fs.readFileSync(path.join(outDir, 'como-usar', slug, 'index.html'), 'utf8');

      // 1. Every step exposes its recovery path in readable text.
      const items = [...page.matchAll(/<li class="lesson-step" id="([^"]+)"[\s\S]*?<\/li>/g)];
      assert.equal(items.length, lesson.steps.length, `${slug} step count`);
      for (const [item, step] of items.map((m, i) => [m[0], lesson.steps[i]])) {
        assert.ok(item.includes('<span>Se não funcionar</span>'), `${slug}/${step.stepId} recovery label`);
        const recovery = item.match(/<details class="lesson-recovery">[\s\S]*?<\/details>/)?.[0] ?? '';
        assert.ok(visible(recovery).includes(step.recoveryPtBr.replace(/[“”]/g, '"')), `${slug}/${step.stepId} recovery text`);
      }

      // 2. Result steps (no target) render no overlay rectangle; text-only
      // steps render no image at all and say why.
      for (const [item, step] of items.map((m, i) => [m[0], lesson.steps[i]])) {
        if (!step.target) {
          assert.doesNotMatch(item, /<rect/, `${slug}/${step.stepId} result must omit target`);
        }
        if (step.textOnly) {
          assert.doesNotMatch(item, /<img|tutorial-frame|tutorial-overlay/, `${slug}/${step.stepId} text-only step must not show pixels`);
          assert.match(item, /Passo sem captura:/, `${slug}/${step.stepId} text-only label`);
        } else {
          assert.ok(item.includes(`src="${step.image}?v=`), `${slug}/${step.stepId} image`);
          assert.match(item, /width="360" height="640"/, `${slug}/${step.stepId} 9:16 dimensions`);
        }
      }

      // 3. No success promises or synthetic-success wording anywhere.
      assert.doesNotMatch(page, /garantia de sucesso|100% garantido|sucesso garantido/i);
    }

    // 4. Deletion stays explicit: intent, confirmation and network requirement.
    const tu13 = fs.readFileSync(path.join(outDir, 'como-usar', 'conta-e-privacidade', 'index.html'), 'utf8');
    assert.match(tu13, /confirmação/i);
    assert.match(visible(tu13), /"Excluir minha conta"/);
    assert.match(visible(tu13), /Sem conexão a exclusão não é concluída/);

    // 5. Captures with a known app defect or the emulator camera scene never ship.
    for (const slug of CHAPTERS) {
      const page = fs.readFileSync(path.join(outDir, 'como-usar', slug, 'index.html'), 'utf8');
      assert.doesNotMatch(page, /contribute-price-0[567]-|forum-0[67]-|driver-hub-02-/, `${slug} uses a withheld capture`);
      assert.doesNotMatch(page, /3\.1\.0/, `${slug} must not print the app version`);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('every chapter is the same reader: all steps listed, linked and readable without JavaScript', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-reader-'));
  try {
    build({ projectRoot: root, outDir });
    for (const slug of CHAPTERS) {
      const lesson = JSON.parse(fs.readFileSync(path.join(root, 'static', 'como-usar', slug, 'lesson.json'), 'utf8'));
      const page = fs.readFileSync(path.join(outDir, 'como-usar', slug, 'index.html'), 'utf8');
      const total = lesson.steps.length;
      const toc = page.match(/<ol id="lesson-toc-list">([\s\S]*?)<\/ol>/)[1];
      assert.deepEqual([...toc.matchAll(/href="#([^"]+)"/g)].map((match) => match[1]), lesson.steps.map((step) => step.stepId), slug);
      assert.ok(lesson.steps.every((step) => toc.includes(`<span>${step.navTitlePtBr}</span>`)), `${slug} short titles`);
      assert.ok(page.includes(`Passo 1 de ${total}`) && page.includes(`Passo ${total} de ${total}`), `${slug} progress`);
      assert.match(page, /<a class="lesson-back" href="\/como-usar\/">/);
      // Script-only controls stay hidden until the script runs; no step does.
      assert.match(page, /<button type="button" class="lesson-toc-toggle"[^>]* hidden>/);
      assert.doesNotMatch(page, /<li class="lesson-step"[^>]* hidden/);
      // Capture dates and data source are kept at the end; lesson codes are not shown.
      const about = page.match(/<section class="lesson-about">[\s\S]*?<\/section>/)[0];
      // Real captures cite the public data; rendered examples say they are fictitious.
      const images = lesson.steps.filter((step) => !step.textOnly);
      assert.equal(/dados públicos da ANP/.test(about), images.some((step) => !step.demoOnly), `${slug} data source`);
      if (images.some((step) => step.demoOnly)) assert.match(about, /fictício/, `${slug} labels examples`);
      assert.equal(/Captura de /.test(about), lesson.steps.some((step) => !step.textOnly), `${slug} capture dates`);
      assert.doesNotMatch(page.match(/<article[\s\S]*<\/article>/)[0], /\bTU\d\d\b|lesson-availability/, slug);
      // Only actions carry bold names; screen titles stay regular.
      assert.doesNotMatch(page, /[Tt]ela <strong>/, slug);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('a chapter that drifts from its lesson.json stops the build', async () => {
  const { renderPortugueseLesson } = await import('../scripts/content/reader.mjs');
  const html = fs.readFileSync(path.join(root, 'static', 'como-usar', 'escolher-cidade', 'index.html'), 'utf8');
  assert.match(renderPortugueseLesson(root, 'escolher-cidade', html), /data-lesson/);
  const drifted = html.replace('toque em "Escolher minha cidade"', 'toque em "Outro botão"');
  assert.throws(() => renderPortugueseLesson(root, 'escolher-cidade', drifted), /differs from lesson\.json/);
});
