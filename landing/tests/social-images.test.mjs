import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { test } from 'node:test';
import { build } from '../scripts/build.mjs';
import { STATES } from '../scripts/content/data.mjs';
import { loadSite } from '../scripts/content/site.mjs';

test('each guide, section, state and fuel has a distinct large image within budget', (t) => {
  const root = path.resolve(import.meta.dirname, '..');
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'social-'));
  t.after(() => fs.rmSync(outDir, { recursive: true, force: true }));
  const origin = 'https://127.0.0.1';
  build({ projectRoot: root, outDir, origin });
  const pngs = new Set();
  function check(file) {
    const png = fs.readFileSync(path.join(outDir, file));
    assert.equal(png.toString('ascii', 1, 4), 'PNG');
    assert.equal(png.readUInt32BE(16), 1200);
    assert.equal(png.readUInt32BE(20), 630);
    assert.ok(png.length < 300 * 1024);
    const key = png.toString('base64');
    assert.ok(!pngs.has(key), 'duplicate preview: ' + file);
    pngs.add(key);
  }
  for (const entry of loadSite(root).registry.values()) {
    if (!['guide', 'html-guide', 'guides-hub', 'tools-hub', 'category'].includes(entry.kind)) continue;
    const html = fs.readFileSync(path.join(outDir, entry.outputRel), 'utf8');
    const file = '/assets/social/' + entry.route.slice(1, -1).replaceAll('/', '-') + '.png';
    assert.ok(html.includes('<meta property="og:image" content="' + origin + file + '">'), entry.route);
    assert.ok(html.includes('<meta name="twitter:image" content="' + origin + file + '">'), entry.route);
    check(file);
  }
  for (const slug of [...STATES.map(({ uf }) => uf), 'gasolina-comum', 'gasolina-aditivada', 'gasolina-premium', 'etanol', 'diesel-s10', 'diesel-s500', 'glp', 'gnv']) {
    check('/assets/social/precos-' + slug + '.png');
  }
});
