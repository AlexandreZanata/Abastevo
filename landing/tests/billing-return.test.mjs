import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import test from 'node:test';
import { build } from '../scripts/build.mjs';

test('checkout returns give recovery guidance without leaking identifiers or granting access', (t) => {
  const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-billing-'));
  t.after(() => fs.rmSync(out, { recursive: true, force: true }));
  build({ projectRoot: path.resolve(import.meta.dirname, '..'), outDir: out });
  const read = (file) => fs.readFileSync(path.join(out, file), 'utf8');
  assert.doesNotMatch(read('sitemap.xml'), /billing\/checkout/);
  for (const [route, guidance] of [['return', /Atualizar status/], ['cancel', /assinatura atual/i]]) {
    const page = read(`billing/checkout/${route}/index.html`);
    assert.match(page, /name="robots" content="noindex, nofollow"/);
    assert.match(page, /name="referrer" content="no-referrer"/);
    assert.match(page, /href="\/#aplicativo"/);
    assert.match(page, guidance);
    assert.doesNotMatch(page, /pagamento confirmado|assinatura ativada|session_id|<form\b|location\.search/i);
  }
});
