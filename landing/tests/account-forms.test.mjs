import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const root = path.resolve(import.meta.dirname, '..');
const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-account-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
build({ projectRoot: root, outDir: out });
const assets = fs.readdirSync(path.join(out, 'assets'));
const load = stem => import(pathToFileURL(path.join(out, 'assets', assets.find(name => name.startsWith(stem + '.') && name.endsWith('.js')))).href);
const forms = await load('account-forms');
const KEY = 'abcdefghjkmnpqrstuvwxyz234567892';

test('username and key rules answer before the server would refuse', () => {
  for (const good of ['loja123', ' Loja123 ', 'abc', 'a'.repeat(20)]) assert.equal(forms.usernameError(good), '', good);
  for (const [bad, part] of [['', 'Digite'], ['loja do zé', 'espaços. Sugestão: lojadoze.'], ['joão', 'Sugestão: joao.'], ['1loja', 'Sugestão: loja.'],
    ['ab', 'pelo menos 3'], ['a'.repeat(25), 'O seu tem 25'], ['日本語', 'sem símbolos.']]) assert.ok(forms.usernameError(bad).includes(part), bad);
  for (const good of [KEY, KEY.toUpperCase(), KEY.match(/.{4}/g).join(' '), KEY.match(/.{4}/g).join('-') + '\n']) assert.equal(forms.accountKeyError(good), '', good);
  for (const [bad, part] of [[' ', 'Cole'], [KEY.slice(1), 'tem 31'], [KEY + 'a', 'tem 33'], [KEY.slice(1) + '!', 'símbolos']]) assert.ok(forms.accountKeyError(bad).includes(part), bad);
  for (const never of 'ilo01') assert.match(forms.accountKeyError(never + KEY.slice(1)), /nunca tem as letras/);
});

test('rules and answers match the developer console, which shares the same accounts', async () => {
  await import(pathToFileURL(path.join(root, '../developer-web/static/assets/console-forms.js')).href);
  const other = globalThis.consoleForms;
  for (const name of ['', 'loja123', 'loja do zé', 'joão_1', '1loja', '12', 'ab', 'a'.repeat(25)]) assert.equal(forms.usernameError(name), other.usernameError(name), name);
  for (const key of ['', KEY, KEY.slice(1), KEY + '!']) assert.equal(forms.accountKeyError(key), other.accountKeyError(key), key);
  for (const [status, code, wait] of [[409, 'account.username-taken'], [400, 'account.username-invalid'], [400, 'account.bad-body'], [401, 'account.key-invalid'],
    [403, 'account.account-suspended'], [410, 'account.account-deleted'], [429, 'account.client-rate-limited', 1500], [429, 'account.client-rate-limited'], [503, 'account.unavailable'], [418, 'account.new']]) {
    assert.equal(forms.failure(new forms.Failure(status, code, wait)), other.failure({ status, code, retryAfter: wait }), code);
  }
  assert.equal(forms.failure(new forms.Failure(0, 'offline')), other.failure({}));
  assert.equal(forms.failure(new forms.Failure(0, 'offline'), 'create'), other.failure({}, 'account'));
});

test('public names follow the rules of each product after tidying', async () => {
  const store = await load('revendas-model');
  const desk = await load('pauta-model');
  assert.equal(forms.tidyName("  Garagem \u00a0D’Oeste "), "Garagem D'Oeste");
  assert.equal(forms.tidyName('Ra\u0301dio'), 'Rádio');
  for (const raw of ['', 'x', 'Loja', 'Rádio  Nova', 'D’Oeste', 'A@B', '&-&', 'a'.repeat(40), 'a'.repeat(41), 'a'.repeat(51), 'a'.repeat(61), 'SUV 1.0+', '1/2:3', '日本', 'ab\tcd', '🚗 Loja']) {
    const name = forms.tidyName(raw);
    assert.equal(!forms.nameError(raw, 2, 50, "&.,'()-"), store.validName(name, true), 'store ' + raw);
    assert.equal(!forms.nameError(raw, 1, 60, "&.,'()+/:-"), store.validName(name, false), 'vehicle ' + raw);
    assert.equal(!forms.nameError(raw, 2, 40, "&.,'()-"), desk.validBrand(name), 'newsroom ' + raw);
  }
});

test('failures say what happened to the account and to the money', () => {
  const { failure, Failure, Notice } = forms;
  assert.match(failure(new Failure(429, 'account.session-budget-exhausted', 60)), /muitos lugares/);
  for (const error of [new Failure(0, 'offline'), new Failure(0, 'timeout'), new Failure(502), new Error('bad answer')]) assert.match(failure(error, 'create'), /pode ter sido criada/);
  assert.doesNotMatch(failure(new Failure(503, 'account.unavailable'), 'create'), /pode ter sido criada/);
  for (const error of [new Failure(0, 'offline'), new Failure(0, 'timeout'), new Failure(503, 'pauta.refused'), new Error('bad link')]) assert.match(failure(error, 'checkout'), /nada foi cobrado nesta etapa/);
  assert.match(failure(new Failure(409, 'pauta.refused'), 'checkout'), /não pague de novo/);
  assert.match(failure(new Failure(409, 'pauta.refused'), 'portal'), /Ainda não há assinatura/);
  assert.match(failure(new Error('bad link'), 'portal'), /^Não foi possível abrir o portal/);
  assert.match(failure(new Failure(0, 'timeout')), /demorou demais/);
  assert.equal(failure(new Notice('Texto pronto.')), 'Texto pronto.');
  assert.equal(forms.refusedField(new Failure(409, 'account.username-taken')), 'username');
  assert.equal(forms.refusedField(new Failure(401, 'account.key-invalid')), 'key');
  assert.equal(forms.refusedField(new Failure(503, 'account.unavailable')), '');
});

test('a request reports the refusal code, the wait, a silent server and a lost connection', async t => {
  const fails = (promise, status, code, wait = 0) => assert.rejects(promise, error => {
    assert.deepEqual([error.status, error.code, error.retryAfter], [status, code, wait]);
    return error instanceof forms.Failure;
  });
  const answer = fn => { t.mock.method(globalThis, 'fetch', fn); };
  const options = { credentials: 'omit' };
  answer(async () => Response.json({ error: { code: 'account.client-rate-limited' } }, { status: 429, headers: { 'Retry-After': '90' } }));
  await fails(forms.call('x', {}, options), 429, 'account.client-rate-limited', 90);
  answer(async () => new Response('<html>', { status: 502 }));
  await fails(forms.call('x', {}, options), 502, '');
  answer(async () => { throw new TypeError('network'); });
  await fails(forms.call('x', undefined, options), 0, 'offline');
  answer(async () => new Response('<html>'));
  await fails(forms.call('x', undefined, options), 0, 'offline');
  answer((_, { signal }) => new Promise((_, reject) => signal.addEventListener('abort', () => reject(signal.reason))));
  await fails(forms.call('x', undefined, { ...options, limit: 5 }), 0, 'timeout');
  const cancelled = new AbortController();
  const pending = forms.call('x', undefined, { ...options, signal: cancelled.signal });
  cancelled.abort();
  await fails(pending, 0, 'offline');
  answer(async () => new Response(null, { status: 204 }));
  assert.equal(await forms.call('x', {}, options), undefined);
  answer(async (url, init) => Response.json({ url, method: init.method, body: init.body }));
  assert.deepEqual(await forms.call('x', { a: 1 }, options), { url: '/v1/x', method: 'POST', body: '{"a":1}' });
});

test('every field that is checked has its own error line and the browser balloons are off', () => {
  const account = ['key', 'username', 'agree', 'saved', 'unpaid', 'accept', 'brand', 'lock', 'consent'];
  const pages = {
    revendas: [...account, 'old-url', 'km', 'a-name', 'a-eff', 'a-price', 'b-name', 'b-eff', 'b-price'],
    pauta: [...account, 'code'],
  };
  for (const [name, fields] of Object.entries(pages)) {
    const page = fs.readFileSync(path.join(out, name, 'index.html'), 'utf8');
    const main = page.slice(page.indexOf('<main'), page.indexOf('</main>'));
    for (const id of fields) {
      const control = main.match(new RegExp(`<input\\b[^>]*\\bid="${id}"[^>]*>`))?.[0] ?? '';
      assert.match(control, new RegExp(`aria-describedby="${id}-error\\b`), name + ' ' + id);
      assert.equal(main.split(`<p id="${id}-error" class="field-error"></p>`).length, 2, name + ' line ' + id);
    }
    for (const [form] of main.matchAll(/<form\b[^>]*>/g)) assert.match(form, / novalidate\b/, form);
    assert.match(main, /Li e aceito os <a href="\/termos\/"/);
    assert.match(main, /De 3 a 20 letras/);
    assert.match(main, /<button\b[^>]*id="copy-key"[^>]*>Copiar chave</);
    // Leaving the page would lose the one-time key and the session.
    for (const [link] of main.matchAll(/<a\b[^>]*href="\/termos\/[^>]*>/g)) assert.match(link, /target="_blank"/, link);
  }
});
