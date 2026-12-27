import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { build } from '../scripts/build.mjs';
import { loadSite } from '../scripts/content/site.mjs';

const root = path.resolve(import.meta.dirname, '..');
const origin = 'https://abastevo.com.br';
const sourceRoot = '/como-usar/';

test('both tutorial hubs and all steps are available in their languages without JavaScript', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-tutorials-'));
  try {
    const site = loadSite(root);
    build({ projectRoot: root, outDir, origin });
    const sourceChapters = [...site.registry.values()].filter((entry) =>
      entry.kind === 'static' && entry.route.startsWith(sourceRoot) && entry.route !== sourceRoot);
    const readPage = (route) => fs.readFileSync(path.join(outDir, site.registry.get(route).outputRel), 'utf8');
    const sitemap = fs.readFileSync(path.join(outDir, 'sitemap.xml'), 'utf8');

    const account = '/como-usar/conta-e-privacidade/';
    for (const [route, labels] of [
      [account, ['Entrar com a chave', 'Perfil', 'Gerenciar conta', 'Vincular Google', 'Perdi minha chave']],
      [site.localizedRoute(account, 'en'), ['Sign in with key', 'Profile', 'Manage account', 'Link Google', 'I lost my key']],
      [site.localizedRoute(account, 'es'), ['Entrar con la clave', 'Perfil', 'Gestionar cuenta', 'Vincular Google', 'Perdí mi clave']],
    ]) {
      const step = readPage(route).match(/<li [^>]*id="tu13-s4"[^>]*>([\s\S]*?)<\/li>/)?.[1];
      const recovery = step?.match(/<details class="lesson-recovery">([\s\S]*?)<\/details>/)?.[1];
      assert.ok(recovery, 'Missing account recovery instructions on ' + route);
      assert.deepEqual([...recovery.matchAll(/“([^”]+)”/g)].map(([, label]) => label), labels,
        'Account recovery follows the controls in the app on ' + route);
    }

    for (const [code, hub, screenshot] of [
      ['en', '/en/how-to/', 'View original screenshot (Portuguese)'],
      ['es', '/es/como-usar/', 'Ver captura original (en portugués)'],
    ]) {
      const index = readPage(hub);
      const review = code === 'en'
        ? 'Translated and reviewed with AI. The Portuguese original takes precedence.'
        : 'Traducción y revisión con IA. Prevalece el original en portugués.';
      assert.ok(index.includes(review), `translation review on ${hub}`);
      assert.ok(index.includes(`<html lang="${code}">`));
      assert.equal(new Set([...index.matchAll(/ data-chapter="(TU\d\d)"/g)].map(([, id]) => id)).size, 35);
      assert.equal([...index.matchAll(/<li data-tutorial /g)].length, sourceChapters.length);
      assert.equal([...index.matchAll(/<span class="next-status">/g)].length, 35 - sourceChapters.length);
      assert.ok(sitemap.includes(`<loc>${origin}${hub}</loc>`));
      let count = 0;
      for (const source of sourceChapters) {
        const route = site.localizedRoute(source.route, code);
        assert.ok(route.startsWith(hub), `${source.route} maps to the localized tutorial hub`);
        assert.ok(index.includes(`href="${route}"`), `hub includes each published chapter: ${route}`);
        assert.ok(sitemap.includes(`<loc>${origin}${route}</loc>`), `sitemap includes ${route}`);
        const html = readPage(route);
        assert.ok(html.includes(review), `translation review on ${route}`);
        assert.ok(html.includes(`<html lang="${code}">`));
        assert.ok(html.includes(`hreflang="pt-BR" href="${origin}${source.route}"`));
        assert.ok(readPage(source.route).includes(`hreflang="${code}" href="${origin}${route}"`));
        const lesson = JSON.parse(fs.readFileSync(path.join(root, 'static', path.dirname(source.source), 'lesson.json'), 'utf8'));
        const steps = [...html.matchAll(/<li class="lesson-step" id="([^"]+)"( data-text-only)?>([\s\S]*?)<\/li>/g)];
        const row = index.slice(index.indexOf(`href="${route}"`)).split('</a>')[0];
        const unit = code === 'en' ? 'steps' : 'pasos';
        assert.ok(row.includes(`<span class="tutorial-steps">${lesson.steps.length} ${unit}</span>`), `step count of ${route}`);
        assert.deepEqual(steps.map(([, id]) => id), lesson.steps.map(({ stepId }) => stepId));
        assert.doesNotMatch(html, /<img\b[^>]+\/assets\/app\//, `no Portuguese app screenshots embedded in ${route}`);
        for (const [i, [, id, marker, markup]] of steps.entries()) {
          if (id === 'tu13-s3') {
            assert.ok(markup.includes('Abastevo Premium'));
            assert.ok(markup.includes(code === 'en' ? 'three vehicles on this device' : 'tres vehículos en este dispositivo'));
          }
          assert.match(markup, /<h2 tabindex="-1">[^<]+<\/h2>/);
          assert.match(markup, /<h3>[^<]+<\/h3>\s*<p>/, `${id} keeps its expected outcome`);
          assert.match(markup, /<details class="lesson-recovery">\s*<summary>[\s\S]*?<\/summary>\s*<p>/, `${id} keeps recovery instructions`);
          assert.equal(Boolean(marker), Boolean(lesson.steps[i].textOnly));
          if (marker) {
            assert.match(markup, /class="lesson-text-only"/);
            assert.ok(!markup.includes(screenshot), `${id} must not link to an unavailable capture`);
          } else {
            assert.ok(markup.includes(screenshot));
            assert.ok(markup.includes(`href="${source.route}#${id}" hreflang="pt-BR"`));
            assert.ok(readPage(source.route).includes(`id="${id}"`), 'original screenshot anchor exists');
          }
        }
        const navigation = html.match(/<nav class="lesson-nav"[\s\S]*?<\/nav>/)[0];
        assert.ok([...navigation.matchAll(/href="([^"]+)"/g)].every(([, target]) => target.startsWith(hub)));
        count += steps.length;
      }
      assert.equal(sourceChapters.length, 32);
      assert.equal(count, 167);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});
