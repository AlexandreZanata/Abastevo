import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import test from 'node:test';
import vm from 'node:vm';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const read = (...parts) => fs.readFileSync(path.join(ROOT, ...parts), 'utf8');
const sandbox = { TextEncoder };
vm.runInNewContext(read('static', 'assets', 'console-forms.js'), sandbox);
const forms = sandbox.consoleForms;

test('the username follows the backend rule and says what is wrong', () => {
  for (const name of ['zanata', 'Zanata', ' zanata ', 'abc', 'a23', 'a'.repeat(20)]) assert.equal(forms.usernameError(name), '', name);
  assert.equal(forms.usernameError(''), 'Digite um nome de usuário.');
  assert.equal(forms.usernameError('   '), 'Digite um nome de usuário.');
  assert.equal(forms.usernameError('zanata teste'), 'O nome não pode ter espaços. Sugestão: zanatateste.');
  assert.equal(forms.usernameError('joão'), 'Use só letras sem acento e números, sem símbolos. Sugestão: joao.');
  assert.match(forms.usernameError('ana_maria'), /símbolos\. Sugestão: anamaria\./);
  assert.match(forms.usernameError('ana@posto.com'), /sem símbolos/);
  assert.equal(forms.usernameError('1zanata'), 'O nome precisa começar com uma letra. Sugestão: zanata.');
  assert.equal(forms.usernameError('123'), 'O nome precisa começar com uma letra.');
  assert.match(forms.usernameError('ab'), /pelo menos 3/);
  assert.match(forms.usernameError('a'.repeat(21)), /máximo 20 caracteres\. O seu tem 21/);
  assert.equal(forms.username(' Zanata '), 'zanata');
});

test('the account key accepts its reading separators and nothing else', () => {
  const key = 'abcdefghjkmnpqrstuvwxyz234567892';
  assert.equal(key.length, 32);
  assert.equal(forms.accountKeyError(key), '');
  assert.equal(forms.accountKeyError(`${key.slice(0, 8)}-${key.slice(8, 16)} ${key.slice(16).toUpperCase()}\n`), '');
  assert.equal(forms.accountKey(`${key.slice(0, 8)} ${key.slice(8)}`), key);
  assert.match(forms.accountKeyError(' - '), /Cole a chave/);
  assert.match(forms.accountKeyError(key.slice(1)), /tem 32 caracteres e a digitada tem 31/);
  assert.match(forms.accountKeyError(`${key.slice(1)}!`), /só letras e números/);
  for (const letter of 'ilo01') assert.match(forms.accountKeyError(key.slice(1) + letter), new RegExp(`nunca usa.*“${letter}”`));
});

test('the workspace accepts what the backend stores', () => {
  assert.equal(forms.workspaceNameError('Frota Sul'), '');
  assert.match(forms.workspaceNameError(' '), /Digite o nome/);
  assert.match(forms.workspaceNameError('F'), /pelo menos 2/);
  assert.equal(forms.workspaceNameError('a'.repeat(120)), '');
  assert.match(forms.workspaceNameError('ã'.repeat(61)), /longo demais/, 'the backend counts bytes');
  for (const cnpj of ['', '  ', '00.000.000/0001-91', '00000000000191']) assert.equal(forms.cnpjError(cnpj), '', cnpj);
  for (const cnpj of ['0000000000019', '00.000.000/0001-9a', '00 000 000 0001 91']) assert.match(forms.cnpjError(cnpj), /14 números/, cnpj);
});

test('the API key form checks its label and addresses', () => {
  assert.equal(forms.labelError('erp-prod'), '');
  assert.match(forms.labelError(' '), /Dê um nome/);
  assert.match(forms.labelError('a'.repeat(101)), /longo demais/);
  for (const list of ['', '203.0.113.10', '203.0.113.10, 198.51.100.0/24', '2001:db8::1, 2001:db8::/32', '0.0.0.0/0']) {
    assert.equal(forms.allowlistError(list), '', list);
  }
  for (const wrong of ['203.0.113', '203.0.113.256', '203.0.113.010', '198.51.100.0/33', '2001:db8::/129', 'erp.example', '10.0.0.1/8/8', '10.0.0.0/']) {
    assert.ok(forms.allowlistError(`203.0.113.10, ${wrong}`).startsWith(`"${wrong}" não é um IP válido`), wrong);
  }
  assert.match(forms.allowlistError(Array(33).fill('203.0.113.10').join(',')), /até 32 endereços/);
});

test('every refusal has a sentence without its code, and no answer is not a refusal', () => {
  const http = read('..', 'backend', 'internal', 'modules', 'commercialapi', 'adapters', 'http', 'developer.go');
  const codes = new Set([...http.matchAll(/"(developer\.[a-z_]+)"/g)].map(([, code]) => code));
  assert.ok(codes.size >= 10);
  const statuses = { 'developer.unavailable': 503, 'developer.rate_limited': 429, 'developer.too_large': 413 };
  for (const code of [...codes, 'account.username-taken', 'account.username-invalid', 'account.bad-body', 'account.key-invalid', 'account.unavailable', 'account.client-rate-limited']) {
    const status = statuses[code] || { 'account.unavailable': 503, 'account.client-rate-limited': 429 }[code] || 400;
    const message = forms.failure({ status, code });
    assert.ok(message.endsWith('.'), code);
    if (code !== 'developer.too_large') assert.ok(!message.includes(code), code);
  }
  assert.match(forms.failure({ status: 418, code: 'api.new' }), /código api\.new/);
  assert.match(forms.failure({ status: 502, code: 'http_502' }), /fora do ar/);
  assert.match(forms.failure(new TypeError('Failed to fetch')), /Sem resposta do servidor/);
  assert.match(forms.failure({}, 'account'), /pode ter sido criada/);
  assert.match(forms.failure({}, 'billing/checkout'), /nada foi cobrado/);
  assert.match(forms.failure({ status: 429, code: 'account.client-rate-limited', retryAfter: '1800' }), /Espere 30 minutos/);
  assert.match(forms.failure({ status: 429, code: 'developer.rate_limited', retryAfter: null }), /Espere um minuto/);
  assert.match(forms.failure({ status: 409, code: 'developer.conflict' }, 'billing/checkout'), /já tem uma assinatura/);
});

test('the terms are split for reading without losing a character', () => {
  const go = read('..', 'backend', 'internal', 'modules', 'commercialapi', 'domain', 'terms.go');
  const text = /TermsTextPTBR = `([^`]+)`/.exec(go)[1];
  const terms = forms.parseTerms(text);
  assert.equal(terms.items.length, 10);
  assert.equal(terms.items[0].heading, 'Objeto');
  const rebuilt = `${terms.title}\n\n${terms.items.map((item) => `${item.number}. ${item.heading}: ${item.body}`).join('\n')}`;
  const digest = (value) => crypto.createHash('sha256').update(value).digest('hex');
  assert.equal(digest(rebuilt), digest(text));
  assert.equal(forms.parseTerms(`${text}\nTexto sem número`), null);
  assert.equal(forms.parseTerms(text.replace('\n\n', '\n')), null);
});

test('each checked field has its message line right below it', () => {
  const page = read('scripts', 'build.mjs');
  const script = read('static', 'assets', 'console.js');
  const fields = [...script.matchAll(/^ {6}'([a-z-]+)': \(\) =>|rules: \{ '([a-z-]+)'/gm)].map((match) => match[1] || match[2]);
  assert.deepEqual(fields.sort(), ['key-allowlist', 'key-label', 'key-scopes', 'login-key', 'signup-username', 'ws-input-cnpj', 'ws-input-name', 'ws-terms-check']);
  for (const id of fields) {
    assert.match(page, new RegExp(`id="${id}"[^>]*aria-describedby="${id}-error`), id);
    assert.match(page, new RegExp(`<p id="${id}-error" class="field-error" hidden>`), id);
  }
  for (const id of ['form-login', 'form-create-account', 'form-workspace', 'form-issue-key']) {
    assert.match(page, new RegExp(`<form id="${id}" class="form-grid" novalidate>`), id);
    assert.match(page, new RegExp(`<p id="${id}-error" class="field-error" role="alert">`), id);
  }
  assert.match(page, /id="ws-terms-check" type="checkbox" required/);
  assert.doesNotMatch(script, /err\.code \+|ANPFUEL_/);
});
