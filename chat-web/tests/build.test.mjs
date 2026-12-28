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
