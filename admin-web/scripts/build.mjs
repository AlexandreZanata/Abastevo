import fs from 'node:fs';
import path from 'node:path';
import crypto from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { PORTAL_FILES, portalFile } from '../../landing/scripts/portal/shell.mjs';
import { fontHints } from '../../landing/scripts/site-chrome.mjs';
import { renderShell } from './portal.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const DEFAULT_ROOT = path.resolve(__dirname, '..');

// Public mount point. B3 serves dist at /admin/* with Caddy handle_path, which
// strips this prefix before the file lookup, so every URL the browser sees
// must carry it while the files stay at the dist root.
export const MOUNT_PATH = '/admin';
export const ASSETS_URL = `${MOUNT_PATH}/assets`;

// The landing stylesheet is written for the site root (url(/assets/fonts/...)).
// Re-root its absolute asset URLs under the admin mount and refuse to emit a
// stylesheet that still points at the origin root.
export function remountCss(css) {
  const remounted = css.replace(/url\(\s*(['"]?)\/assets\//g, `url($1${ASSETS_URL}/`);
  if (/url\(\s*['"]?\/(?!admin\/)/.test(remounted)) {
    throw new Error(`stylesheet has a root-absolute url() outside ${MOUNT_PATH}/`);
  }
  return remounted;
}

export function computeHash(content) {
  return crypto.createHash('sha256').update(content).digest('hex').slice(0, 8);
}

// Browsers and the CDN keep an asset for a year, so a name stands for the bytes
// that are served: imports are rewritten first, and a module gets a new name
// with every module below it.
export function fingerprintModules(sources) {
  const done = new Map();
  const open = new Set();
  const visit = (name) => {
    if (done.has(name)) return done.get(name);
    if (open.has(name)) throw new Error(`circular module import: ${name}`);
    open.add(name);
    const dependencies = new Set();
    const text = sources.get(name).replace(/((?:from|import) ?)(['"])\.\/([^'"]+)\2/g, (all, keyword, quote, child) => {
      if (!sources.has(child)) return all;
      const module = visit(child);
      dependencies.add(module.file);
      for (const file of module.dependencies) dependencies.add(file);
      return `${keyword}${quote}./${module.file}${quote}`;
    });
    open.delete(name);
    done.set(name, { file: `${name.slice(0, -3)}.${computeHash(text)}.js`, text, dependencies });
    return done.get(name);
  };
  for (const name of sources.keys()) visit(name);
  return done;
}

export function landingRoot(projectRoot) {
  return path.resolve(projectRoot, '..', 'landing');
}

export function build(options = {}) {
  const root = options.projectRoot || DEFAULT_ROOT;
  const outDir = options.outDir || path.join(root, 'dist');
  const staticDir = path.join(root, 'static');
  const srcDir = path.join(root, 'src');
  const landing = options.landingRoot || landingRoot(root);

  // 1. Compile TypeScript to temp directory
  const tmpDir = path.join(root, '.build-tmp-' + crypto.randomBytes(4).toString('hex'));
  fs.mkdirSync(tmpDir, { recursive: true });

  let emitted = [];
  try {
    const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
    const tscBin = fs.existsSync(localTsc) ? localTsc : 'tsc';
    execFileSync(tscBin, ['--project', path.join(root, 'tsconfig.json'), '--outDir', tmpDir], {
      cwd: root,
      stdio: 'pipe',
    });
    emitted = fs.readdirSync(tmpDir).filter((f) => f.endsWith('.js')).sort();
    if (emitted.length === 0) {
      throw new Error('TypeScript compilation failed: no emitted JS found');
    }

    // 2. Clean and prepare outDir (deterministic builds, no stale assets)
    if (fs.existsSync(outDir)) {
      fs.rmSync(outDir, { recursive: true, force: true });
    }
    fs.mkdirSync(path.join(outDir, 'assets'), { recursive: true });

    // 3. Fingerprint emitted JS and rewrite relative specifiers
    const modules = fingerprintModules(new Map(emitted.map((file) => [file, fs.readFileSync(path.join(tmpDir, file), 'utf8')])));
    const fingerprinted = new Map();
    for (const [file, module] of modules) {
      fingerprinted.set(file, module.file);
      fs.writeFileSync(path.join(outDir, 'assets', module.file), module.text, 'utf8');
    }

    // 3. Copy landing stylesheet (read-only input) with fingerprint
    const landingCssPath = path.join(landing, 'static', 'assets', 'styles.css');
    if (!fs.existsSync(landingCssPath)) {
      throw new Error(`landing stylesheet not found: ${landingCssPath}`);
    }
    const cssContent = remountCss(fs.readFileSync(landingCssPath, 'utf8'));
    const cssName = `styles.${computeHash(cssContent)}.css`;
    fs.writeFileSync(path.join(outDir, 'assets', cssName), cssContent);

    // 4. Fingerprint admin-only stylesheet (existing tokens only; enforced by tests)
    const adminCssPath = path.join(staticDir, 'assets', 'admin.css');
    if (!fs.existsSync(adminCssPath)) {
      throw new Error('static/assets/admin.css not found');
    }
    const adminCssContent = remountCss(fs.readFileSync(adminCssPath, 'utf8'));
    const adminCssName = `admin.${computeHash(adminCssContent)}.css`;
    fs.writeFileSync(path.join(outDir, 'assets', adminCssName), adminCssContent);

    // The frame shared by every signed-in portal, as it is.
    const portalAssets = new Map(PORTAL_FILES.map((file) => {
      const content = portalFile(file);
      const { name, ext } = path.parse(file);
      const dest = `${name}.${computeHash(content)}${ext}`;
      fs.writeFileSync(path.join(outDir, 'assets', dest), content);
      return [file, dest];
    }));

    // 5. Self-hosted fonts from landing, hash-verified like the landing build
    const fontsStaticDir = path.join(landing, 'static', 'assets', 'fonts');
    const fontsOutDir = path.join(outDir, 'assets', 'fonts');
    const fontManifest = JSON.parse(fs.readFileSync(path.join(fontsStaticDir, 'provenance.json'), 'utf8'));
    fs.mkdirSync(fontsOutDir, { recursive: true });
    for (const font of fontManifest.fonts) {
      if (!/^[a-z0-9-]+\.[a-f0-9]{8}\.woff2$/.test(font.file)) {
        throw new Error(`Invalid public font filename: ${font.file}`);
      }
      const content = fs.readFileSync(path.join(fontsStaticDir, font.file));
      const sha256 = crypto.createHash('sha256').update(content).digest('hex');
      if (sha256 !== font.sha256 || !font.file.includes(`.${sha256.slice(0, 8)}.`)) {
        throw new Error(`Font provenance/hash mismatch: ${font.file}`);
      }
      fs.writeFileSync(path.join(fontsOutDir, font.file), content);
    }
    for (const license of ['OFL-Manrope.txt', 'OFL-Source-Sans-3.txt']) {
      fs.copyFileSync(path.join(fontsStaticDir, license), path.join(fontsOutDir, license));
    }

    // Copy only the landing assets used by the admin shell. Fingerprint
    // stable brand names for the admin mount's immutable asset cache.
    const landingAssets = new Map();
    const artDir = path.join(landing, 'static', 'assets', 'art');
    const artFiles = fs.readdirSync(artDir);
    for (const rel of [
      'brand/abastevo-logo.svg',
      'brand/abastevo-wordmark.svg',
      'brand/favicon.svg',
      // The landing hero is one fingerprinted SVG; the admin sign-in reuses it.
      ...(() => {
        const matches = artFiles.filter((file) => /^hero-mark\.[a-f0-9]{8}\.svg$/.test(file));
        if (matches.length !== 1) throw new Error('Expected one landing hero asset (hero-mark.<hash>.svg)');
        return [`art/${matches[0]}`];
      })(),
    ]) {
      const content = fs.readFileSync(path.join(landing, 'static', 'assets', rel));
      const source = rel.replace(/\.[a-f0-9]{8}(?=\.(?:webp|svg)$)/, '');
      const dest = source.replace(/\.(svg|webp)$/, `.${computeHash(content)}.$1`);
      const out = path.join(outDir, 'assets', dest);
      fs.mkdirSync(path.dirname(out), { recursive: true });
      fs.writeFileSync(out, content);
      landingAssets.set(source, dest);
    }

    // 6. Process HTML files and rewrite asset references. The single app
    // shell is served at the admin routes; the JS router picks the view.
    const htmlFiles = [
      { srcRel: 'app/index.html', destRel: 'login/index.html' },
      { srcRel: 'app/index.html', destRel: 'accounts/index.html' },
      { srcRel: 'app/index.html', destRel: 'contributors/index.html' },
      { srcRel: 'app/index.html', destRel: 'forum/index.html' },
      { srcRel: 'app/index.html', destRel: 'audit/index.html' },
      { srcRel: 'app/index.html', destRel: 'stations/index.html' },
      { srcRel: 'app/index.html', destRel: 'support/index.html' },
      { srcRel: 'app/index.html', destRel: 'overview/index.html' },
      { srcRel: 'app/index.html', destRel: 'usage/index.html' },
      { srcRel: 'app/index.html', destRel: 'sources/index.html' },
      { srcRel: 'app/index.html', destRel: 'modules/index.html' },
      { srcRel: 'app/index.html', destRel: 'crashes/index.html' },
      { srcRel: 'app/index.html', destRel: 'pilots/index.html' },
      { srcRel: 'app/index.html', destRel: 'coins/index.html' },
      { srcRel: 'app/index.html', destRel: 'defense/index.html' },
      { srcRel: 'app/index.html', destRel: 'moderation/index.html' },
      { srcRel: 'app/index.html', destRel: 'team/index.html' },
      { srcRel: 'app/index.html', destRel: 'indicators/index.html' },
      { srcRel: 'app/index.html', destRel: 'affiliates/index.html' },
      { srcRel: 'app/index.html', destRel: 'agenda/index.html' },
      { srcRel: 'app/index.html', destRel: 'helpdesk/index.html' },
      { srcRel: 'app/index.html', destRel: 'security/index.html' },
      { srcRel: '404.html', destRel: '404.html' },
    ];
    for (const { srcRel, destRel } of htmlFiles) {
      const srcPath = path.join(staticDir, srcRel);
      if (!fs.existsSync(srcPath)) {
        throw new Error(`Required HTML file missing: ${srcRel}`);
      }
      let html = fs.readFileSync(srcPath, 'utf8');
      if (srcRel === 'app/index.html') {
        // Discover the same imports while reading the head. Keep execution
        // and cache keys with the modules themselves.
        html = renderShell(html, landing).replace('</head>', () =>
          [...modules.get('app.js').dependencies].map(file => `  <link rel="modulepreload" href="${ASSETS_URL}/${file}">\n`).join('') + '</head>');
      }
      html = html.replace('  <link rel="stylesheet"', () => `${fontHints(`${ASSETS_URL}/fonts`).map((hint) => `  ${hint}\n`).join('')}  <link rel="stylesheet"`);
      html = html.replaceAll(`"${ASSETS_URL}/styles.css"`, `"${ASSETS_URL}/${cssName}"`);
      html = html.replaceAll(`"${ASSETS_URL}/admin.css"`, `"${ASSETS_URL}/${adminCssName}"`);
      for (const [file, fingerprintedName] of [...fingerprinted, ...portalAssets]) {
        html = html.replaceAll(`"${ASSETS_URL}/${file}"`, `"${ASSETS_URL}/${fingerprintedName}"`);
      }
      for (const [source, dest] of landingAssets) {
        html = html.replaceAll(`"${ASSETS_URL}/${source}"`, `"${ASSETS_URL}/${dest}"`);
      }
      const unmounted = [...html.matchAll(/(?:src|href)="(\/[^"]*)"/g)]
        .map((match) => match[1])
        .filter((ref) => !ref.startsWith(`${MOUNT_PATH}/`));
      if (unmounted.length > 0) {
        throw new Error(`${srcRel} references paths outside ${MOUNT_PATH}/: ${unmounted.join(', ')}`);
      }
      const destPath = path.join(outDir, destRel);
      fs.mkdirSync(path.dirname(destPath), { recursive: true });
      fs.writeFileSync(destPath, html, 'utf8');
    }

    // 7. Copy static configuration files (no origin substitution: no absolute URLs)
    for (const file of ['_headers', 'robots.txt']) {
      const src = path.join(staticDir, file);
      if (!fs.existsSync(src)) {
        throw new Error(`Required static file missing: ${file}`);
      }
      const text = fs.readFileSync(src, 'utf8');
      if (text.includes('{{')) {
        throw new Error(`Unsubstituted placeholder in static/${file}`);
      }
      fs.writeFileSync(path.join(outDir, file), text, 'utf8');
    }

    // 8. Sanity check: no source leaks
    const leaked = [];
    function scanLeaks(dir) {
      for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
        const full = path.join(dir, entry.name);
        if (entry.isDirectory()) {
          scanLeaks(full);
        } else if (
          entry.name.endsWith('.ts') ||
          entry.name.endsWith('.map') ||
          entry.name.startsWith('.env') ||
          entry.name === 'package.json' ||
          entry.name === 'package-lock.json'
        ) {
          leaked.push(full);
        }
      }
    }
    scanLeaks(outDir);
    if (leaked.length > 0) {
      throw new Error(`Leaked files detected in dist: ${leaked.join(', ')}`);
    }

    return { outDir, cssName, adminCssName, fingerprinted: Object.fromEntries(fingerprinted) };
  } finally {
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
}

// CLI execution
if (process.argv[1] === __filename) {
  const args = process.argv.slice(2);
  const options = {};
  for (let i = 0; i < args.length; i++) {
    if (args[i] === '--out-dir' && args[i + 1]) {
      options.outDir = path.resolve(args[++i]);
    }
  }
  const result = build(options);
  console.log(`Build complete: dist created at ${result.outDir}`);
  console.log(`  CSS: ${ASSETS_URL}/${result.cssName}`);
  console.log(`  Admin CSS: ${ASSETS_URL}/${result.adminCssName}`);
  for (const [from, to] of Object.entries(result.fingerprinted)) {
    console.log(`  JS ${from} -> ${ASSETS_URL}/${to}`);
  }
}

export const buildSite = build;
