import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { execFileSync } from 'node:child_process';

const root = path.resolve(import.meta.dirname, '..');
const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-market-account-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
execFileSync(path.join(root, 'node_modules/.bin/tsc'), ['--ignoreConfig', '--target', 'ES2022', '--module', 'ESNext',
  '--moduleResolution', 'bundler', '--strict', '--skipLibCheck', '--outDir', out, 'src/market-account.ts'], { cwd: root });
fs.writeFileSync(path.join(out, 'package.json'), '{"type":"module"}');
const file = path.join(out, 'market-account.js');
const { hostedSession, membership } = await import(pathToFileURL(file).href);

test('Mercado Pro never persists credentials or renders HTML from responses', () => {
  assert.doesNotMatch(fs.readFileSync(file, 'utf8'), /localStorage|sessionStorage|document\.cookie|indexedDB|innerHTML|insertAdjacentHTML|console\./);
});

test('Stripe redirects bind the exact host and path to their purpose', () => {
  const checkout = 'https://checkout.stripe.com/c/pay/cs_test_local#one';
  const alternate = checkout.replace('/c/', '/a/');
  assert.equal(hostedSession(alternate, 'checkout'), alternate);
  for (const prefix of ['../', 'elsewhere', 'ab', '2', '%61']) {
    assert.throws(() => hostedSession(checkout.replace('/c/', '/' + prefix + '/'), 'checkout'));
  }
  const portal = 'https://billing.stripe.com/p/session?secret=synthetic';
  for (const [url, mode] of [[checkout, 'checkout'], [portal, 'portal']]) {
    assert.equal(hostedSession(url, mode), url);
    for (const bad of [null, {}, '//checkout.stripe.com/c/pay/cs_example', 'javascript:alert(1)', url.replace('https:', 'http:'),
      url.replace('https://', 'https://intruder@'), url.replace('.com/', '.com.invalid/'), url.replace('.com/', '.com:123/'),
      url.replace('.com/', '.com/elsewhere/'), mode === 'checkout' ? portal : checkout]) {
      assert.throws(() => hostedSession(bad, mode));
    }
  }
});

test('Malformed allowances cannot offer checkout or state that a term is active', () => {
  const free = { state: 'free', active: false, can_manage: false, cancelling: false, start: '', end: '',
    free_used: 2, free_remaining: 8, free_limit: 10, free_renews_at: '2027-01-01T00:00:00Z' };
  assert.equal(membership(free), free);
  for (const invalid of [{ state: 'paid' }, { free_remaining: 9 }, { free_remaining: -1, free_used: 11 },
    { free_limit: 0 }, { can_manage: 1 }, { free_renews_at: '' }, { active: true }, { active: true, can_manage: true }]) {
    assert.throws(() => membership({ ...free, ...invalid }));
  }
});
