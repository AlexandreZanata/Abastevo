import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build, computeHash, fingerprintModules } from '../scripts/build.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');

test('build: a module changes its name with every module it imports', () => {
  const sources = (leaf) => new Map([
    ['app.js', "import { row } from './page.js';\nimport { api } from \"./api.js\";\n"],
    ['page.js', "import { api } from './api.js';\nexport const row = api;\n"],
    ['api.js', leaf],
    ['alone.js', 'export const alone = 1;\n'],
  ]);
  const before = fingerprintModules(sources('export const api = 1;\n'));
  const after = fingerprintModules(sources('export const api = 2;\n'));
  for (const name of ['app.js', 'page.js', 'api.js']) assert.notEqual(before.get(name).file, after.get(name).file, name);
  assert.deepEqual(before.get('alone.js'), after.get('alone.js'));
  for (const { file, text } of after.values()) assert.equal(file.split('.')[1], computeHash(text), file);
  assert.ok(after.get('app.js').text.includes(`from "./${after.get('api.js').file}"`));
  assert.throws(() => fingerprintModules(new Map([['a.js', "import './b.js';\nimport { b } from './b.js';"], ['b.js', "import { a } from './a.js';"]])), /circular/);
});

test('the app discovers exactly its static imports from HTML, including nested modules', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'adm-web-modules-'));
  try {
    const { fingerprinted } = build({ projectRoot: root, outDir });
    const read = file => fs.readFileSync(path.join(outDir, file), 'utf8');
    const expected = new Set();
    function walk(file) {
      for (const [, child] of read('assets/' + file).matchAll(/(?:from|import) ['"]\.\/([^'"]+)['"]/g)) {
        if (expected.has(child)) continue;
        expected.add(child);
        walk(child);
      }
    }
    walk(fingerprinted['app.js']);
    assert.ok(expected.has(fingerprinted['validators.js']));
    assert.ok(expected.has(fingerprinted['support.js']));
    for (const folder of fs.readdirSync(outDir, { withFileTypes: true })) {
      if (!folder.isDirectory() || folder.name === 'assets') continue;
      const page = folder.name + '/index.html';
      const html = read(page);
      const hints = [...html.matchAll(/<link rel="modulepreload" href="([^"]+)">/g)].map(m => m[1]);
      assert.deepEqual(hints.sort(), [...expected].map(f => '/admin/assets/' + f).sort(), page);
      assert.doesNotMatch(html.split('</head>')[1], /modulepreload/);
    }
    assert.doesNotMatch(read('404.html'), /modulepreload/);
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

test('build: dist has pages, fingerprinted assets, noindex and fonts', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'adm-web-build-'));
  try {
    const result = build({ projectRoot: root, outDir });
    assert.ok(result.cssName.match(/^styles\.[a-f0-9]{8}\.css$/));
    assert.ok(result.adminCssName.match(/^admin\.[a-f0-9]{8}\.css$/));
    for (const name of ['app', 'api', 'validators']) {
      assert.match(result.fingerprinted[`${name}.js`], new RegExp(`^${name}\\.[a-f0-9]{8}\\.js$`));
    }
    for (const rel of ['login/index.html', 'accounts/index.html', 'contributors/index.html', 'forum/index.html', 'audit/index.html', 'stations/index.html', 'support/index.html', 'overview/index.html', 'coins/index.html', 'defense/index.html', 'indicators/index.html', 'affiliates/index.html', 'agenda/index.html', 'helpdesk/index.html', 'security/index.html', '404.html', '_headers', 'robots.txt']) {
      assert.ok(fs.existsSync(path.join(outDir, rel)), `missing ${rel}`);
    }
    for (const rel of ['login/index.html', 'accounts/index.html', 'contributors/index.html', 'forum/index.html', 'audit/index.html', 'stations/index.html', 'support/index.html', 'overview/index.html', 'coins/index.html', 'defense/index.html', 'indicators/index.html', 'affiliates/index.html', 'agenda/index.html', 'helpdesk/index.html', 'security/index.html', '404.html']) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
      assert.match(html, /<meta name="robots" content="noindex, nofollow">/, `${rel} noindex`);
      assert.match(html, new RegExp(`/assets/${result.cssName.replace('.', '\\.')}`), `${rel} css ref`);
      assert.match(html, new RegExp(`/assets/${result.adminCssName.replace('.', '\\.')}`), `${rel} admin css ref`);
    }
    for (const rel of ['login/index.html', 'accounts/index.html', 'contributors/index.html', 'forum/index.html', 'audit/index.html', 'stations/index.html', 'support/index.html', 'overview/index.html', 'usage/index.html', 'modules/index.html', 'coins/index.html', 'defense/index.html', 'indicators/index.html', 'affiliates/index.html', 'agenda/index.html', 'helpdesk/index.html', 'security/index.html']) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
      const appJs = result.fingerprinted['app.js'];
      assert.ok(html.includes(`/assets/${appJs}`), `${rel} app js ref`);
      assert.doesNotMatch(html, /innerHTML|outerHTML|insertAdjacentHTML/);
    }
    for (const [rel, id] of [
      ['contributors/index.html', 'view-contributors'],
      ['forum/index.html', 'view-forum'],
      ['audit/index.html', 'view-audit'],
      ['stations/index.html', 'view-stations'],
      ['support/index.html', 'view-support'],
      ['overview/index.html', 'view-overview'],
      ['usage/index.html', 'view-usage'],
      ['sources/index.html', 'view-sources'],
      ['modules/index.html', 'view-modules'],
      ['indicators/index.html', 'view-indicators'],
      ['defense/index.html', 'view-defense'],
      ['affiliates/index.html', 'view-affiliates'],
      ['agenda/index.html', 'view-agenda'],
      ['helpdesk/index.html', 'view-helpdesk'],
      ['security/index.html', 'view-security'],
      ['accounts/index.html', 'role-form'],
      ['audit/index.html', 'audit-filter-form'],
    ]) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
      assert.ok(html.includes(`id="${id}"`), `${rel} has #${id}`);
    }
    // The fonts are optional on first paint: without the hint a first visit keeps the system font.
    for (const rel of ['login/index.html', 'overview/index.html', '404.html']) {
      const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
      const hints = [...html.matchAll(/<link rel="preload" as="font" type="font\/woff2" href="\/admin\/([^"]+)" crossorigin>/g)];
      assert.equal(hints.length, 2, `${rel} asks for both fonts early`);
      for (const [, file] of hints) assert.ok(fs.existsSync(path.join(outDir, file)), `${rel} hint ${file}`);
    }
    // Fonts copied from landing, hash-verified
    const css = fs.readFileSync(path.join(outDir, 'assets', result.cssName), 'utf8');
    const references = [...css.matchAll(/url\(['"]?\/admin(\/assets\/fonts\/[^)'"\s]+\.woff2)['"]?\)/g)];
    assert.ok(references.length >= 4, 'expected font references under /admin/assets/fonts in CSS');
    for (const [, reference] of references) {
      const emitted = fs.readFileSync(path.join(outDir, reference));
      assert.equal(emitted.subarray(0, 4).toString(), 'wOF2', `${reference} must be WOFF2`);
    }
    for (const license of ['OFL-Manrope.txt', 'OFL-Source-Sans-3.txt']) {
      assert.match(fs.readFileSync(path.join(outDir, 'assets/fonts', license), 'utf8'), /SIL Open Font License/);
    }
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});

// Pages are mounted under /admin/ and B3 serves dist with Caddy handle_path,
// which strips the /admin prefix before the file lookup. A root-absolute
// /assets/... reference would therefore resolve against the API origin root.
const MOUNT = '/admin';

function walk(dir) {
  const out = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walk(full));
    else out.push(full);
  }
  return out;
}

test('build: every asset reference is mounted under /admin and resolves after the prefix is stripped', () => {
  const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'adm-web-mount-'));
  try {
    build({ projectRoot: root, outDir });
    const files = walk(outDir).filter((f) => f.endsWith('.html') || f.endsWith('.css'));
    assert.ok(files.some((f) => f.endsWith('.css')), 'expected CSS in dist');
    let checked = 0;
    for (const file of files) {
      const rel = path.relative(outDir, file);
      const content = fs.readFileSync(file, 'utf8');
      assert.doesNotMatch(content, /(?<![\w/])\/assets\//, `${rel} has a root-absolute /assets/ reference`);
      const refs = [
        ...content.matchAll(/(?:src|href)="(\/[^"#?]*)"/g),
        ...content.matchAll(/url\(\s*['"]?(\/[^)'"\s]+)['"]?\s*\)/g),
      ].map((match) => match[1]);
      for (const ref of refs) {
        assert.ok(ref.startsWith(`${MOUNT}/`), `${rel} references ${ref} outside ${MOUNT}/`);
        const stripped = ref.slice(MOUNT.length);
        const target = stripped.endsWith('/')
          ? path.join(outDir, stripped, 'index.html')
          : path.join(outDir, stripped);
        assert.ok(fs.existsSync(target), `${rel} references ${ref}, missing ${stripped} in dist`);
        checked += 1;
      }
    }
    assert.ok(checked >= 10, `expected asset references to be checked, got ${checked}`);
  } finally {
    fs.rmSync(outDir, { recursive: true, force: true });
  }
});
