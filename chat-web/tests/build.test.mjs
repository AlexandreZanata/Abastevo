import test from 'node:test';
import assert from 'node:assert/strict';
import { cpSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
const read = file => readFileSync(new URL('../dist/' + file, import.meta.url), 'utf8');
test('the consent surface is local and uses the shared portal kit', () => {
  const html = read('index.html');
  for (const marker of ['portal-bar', 'portal-nav', 'portal-query', 'portal-results', 'type="password"', 'id="permit"', 'id="budgets"']) assert.ok(html.includes(marker), marker);
  assert.doesNotMatch(html, /<script(?! [^>]*src="\/assets\/)|<input[^>]+id="permit"[^>]+checked/);
  assert.doesNotMatch(read('assets/app.js'), /innerHTML|localStorage|sessionStorage|indexedDB|console\./);
});

test('the owner can read the external chat notice before login and consent', () => {
  const html = read('index.html');
  for (const [id, action] of [['login', 'id="key"'], ['consent', 'id="allow"']]) {
    const section = html.split('<section id="' + id + '"')[1].split('</section>')[0];
    const before = section.split(action)[0];
    assert.match(before, /<a href="https:\/\/abastevo\.com\.br\/privacidade\/#conexao-chat" target="_blank" rel="noopener noreferrer">[^<]+nova aba\)<\/a>/);
  }
  const consent = html.split('<section id="consent"')[1].split('id="allow"')[0];
  assert.match(consent, /até 10 minutos/);
  assert.match(consent, /id="receipt-hint" hidden>[^<]+litros[^<]+estimativa[^<]+confirmou ou recusou/);
  assert.match(consent, /revogar.*Conexões/);
  assert.match(consent, /não apaga.*conversa.*provedor.*arquivos/);
});

test('setup exposes copyable public fields and an accessible way to retry listing', () => {
  const html = read('index.html');
  for (const marker of ['id="copy-server"', 'id="retry"', 'id="summary"', 'id="session-until"', 'id="copy-example"']) {
    assert.ok(html.includes(marker), marker);
  }
  const script = read('assets/app.js');
  assert.doesNotMatch(script, /writeText\((?:.*key|.*token|.*secret)/i);
  assert.match(script, /navigator\.clipboard\.writeText/);
});

test('the portal and cleared authorization history use the dedicated entry', () => {
  assert.match(read('index.html'), /href="\/conectar\/"/);
  assert.match(read('assets/app.js'), /history\.replaceState\(null, '', '\/conectar\/'\)/);
});

test('fleet estimates explain the aggregate inputs before consent and allow review under budgets', () => {
  const html = read('index.html');
  const hint = html.split('id="receipt-hint"')[1].split('</p>')[0];
  for (const input of ['distância', 'viagens', 'km/L']) assert.ok(hint.includes(input), input);
  assert.match(html, /900 viagens[^<]+120 km[^<]+3 km\/L/);
  for (const limit of ['10.000 km', '1.000.000 de viagens', '0,5 a 100 km/L']) assert.ok(html.includes(limit), limit);
  assert.match(html, /frota[^"]*viagens/);
  assert.match(read('assets/app.js'), /item\.fleet/);
});

test('the offline chat build uses the public header without the backend or generated site', (t) => {
  const stage = mkdtempSync(join(tmpdir(), 'chat-stage-'));
  t.after(() => rmSync(stage, { recursive: true, force: true }));
  const root = fileURLToPath(new URL('../../', import.meta.url));
  for (const file of [
    'chat-web/build.mjs', 'chat-web/src', 'contracts/i18n/locales.json',
    'landing/scripts/site-chrome.mjs', 'landing/scripts/content', 'landing/scripts/portal',
    'landing/content/i18n', 'landing/static/index.html', 'landing/static/assets/brand',
    'landing/static/assets/fonts', 'landing/static/assets/styles.css', 'landing/static/assets/language-picker.css',
  ]) cpSync(join(root, file), join(stage, file), { recursive: true });
  const cwd = join(stage, 'chat-web');
  execFileSync(process.execPath, ['build.mjs'], { cwd, stdio: 'pipe' });
  for (const file of ['index.html', 'assets/site.css']) {
    assert.equal(readFileSync(join(cwd, 'dist', file), 'utf8'), read(file));
  }
});
