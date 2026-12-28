import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
const read = file => readFileSync(new URL('../dist/' + file, import.meta.url), 'utf8');
test('the consent surface is local and uses the shared portal kit', () => {
  const html = read('index.html');
  for (const marker of ['portal-bar', 'portal-nav', 'portal-query', 'portal-results', 'type="password"', 'id="permit"', 'id="budgets"']) assert.ok(html.includes(marker), marker);
  assert.doesNotMatch(html, /<script(?! [^>]*src="\/assets\/)|<input[^>]+id="permit"[^>]+checked/);
  assert.doesNotMatch(read('assets/app.js'), /innerHTML|localStorage|sessionStorage|indexedDB|console\./);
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
