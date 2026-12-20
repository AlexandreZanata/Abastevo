import test from 'node:test';
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const out = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-pauta-'));
test.after(() => fs.rmSync(out, { recursive: true, force: true }));
build({ projectRoot: path.resolve(import.meta.dirname, '..'), outDir: out });
const read = file => fs.readFileSync(path.join(out, file), 'utf8');
const asset = stem => fs.readdirSync(path.join(out, 'assets')).find(name => name.startsWith(stem + '.') && name.endsWith('.js'));
const model = async () => import(pathToFileURL(path.join(out, 'assets', asset('pauta-model'))).href);

test('Pauta page is indexable and usable as a product explanation without scripts', () => {
  const page = read('pauta/index.html');
  assert.match(page, /<link rel="canonical" href="https:\/\/abastevo.com.br\/pauta\/">/);
  assert.match(page, /<meta name="robots" content="index,follow,max-image-preview:large,max-snippet:-1">/);
  assert.match(page, /name="referrer" content="no-referrer"/);
  assert.match(page, /R\$ 49,90/);
  assert.match(page, /Stripe/);
  for (const [terms, privacy] of [['termos', 'privacidade'], ['en/terms', 'en/privacy'], ['es/terminos', 'es/privacidad']]) {
    const conditions = read(terms + '/index.html');
    assert.match(conditions, /Abastevo Pauta/);
    assert.match(conditions, /49[,.]90/);
    assert.match(conditions, /Stripe/);
    const notice = read(privacy + '/index.html');
    assert.match(notice, /Abastevo Pauta/);
    assert.match(notice, /AdMob/);
    assert.match(notice, /Stripe/);
  }
  assert.match(page, /href="\/metodologia\/"/);
  assert.match(page, /href="https:\/\/www.gov.br\/anp\//);
  assert.match(page, /<noscript>/);
  const graph = JSON.parse(page.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])['@graph'];
  assert.ok(graph.some(node => node['@type'] === 'BreadcrumbList'));
  assert.ok(graph.some(node => node['@type'] === 'Service' && node.name === 'Abastevo Pauta'));
  assert.doesNotMatch(page, /aggregateRating|reviewCount|trackingPixel|session_id|client_secret/i);
  assert.match(read('sitemap.xml'), /<loc>https:\/\/abastevo.com.br\/pauta\/<\/loc>/);
  assert.match(read('llms.txt'), /https:\/\/abastevo.com.br\/pauta\//);
  for (const prefix of ['', 'en/', 'es/']) {
    const home = read(prefix + 'index.html');
    assert.match(home, /<section id="pauta"[^>]*>[\s\S]*?href="\/pauta\/"/);
    assert.match(home, /<footer\b[\s\S]*?href="\/pauta\/"/);
    assert.doesNotMatch(home, /assets\/pauta[-.]/);
  }
  for (const stem of ['pauta-model', 'pauta', 'pauta-card']) {
    const file = asset(stem);
    const bundle = read('assets/' + file);
    assert.ok(file.includes(crypto.createHash('sha256').update(bundle).digest('hex').slice(0, 8)));
    assert.doesNotMatch(bundle, /sessionStorage|localStorage|document\.cookie|innerHTML|console\./);
    for (const [, dep] of bundle.matchAll(/from ['"]\.\/([^'"]+)['"]/g)) assert.ok(fs.existsSync(path.join(out,'assets',dep)), dep);
  }
});

test('QR byte encoding for version 6-L, mask 0 matches independent python-qrcode matrices', async () => {
  const { qrMatrix } = await import(pathToFileURL(path.join(out, 'assets', asset('pauta-card'))).href);
  for (const [url, digest] of [
    ['https://abastevo.com.br/precos/gasolina-comum/mt/cuiaba/', '9621ebe9a5e43b7aea0ea283036ed3580c34eb93fe46b5d96bdfca239c54a01b'],
    ['a'.repeat(134), 'f413e5fbfcf62e8018d1c9ea196302d1f637866c58a4e0306dab7266a92ef4f7'],
  ]) {
    const matrix = qrMatrix(url);
    assert.equal(matrix.length, 41);
    assert.equal(crypto.createHash('sha256').update(Buffer.from(matrix.flat())).digest('hex'), digest);
  }
  assert.throws(() => qrMatrix('a'.repeat(135)));
  assert.throws(() => qrMatrix('Cuiabá'));
});

test('public preview uses surveyed milli-BRL, valid dates and a canonical city page only', async () => {
  const { parseCity, summary } = await model();
  const city = { id: '5103403', uf: 'MT', name: 'Cuiabá', start:'2026-12-13', end:'2026-12-19',
    min_milli: 6590, max_milli:6999, count:19, revision:'test', url:'https://abastevo.com.br/precos/gasolina-comum/mt/cuiaba/' };
  assert.deepEqual(parseCity(city), city);
  for (const patch of [
    { count:4 }, { min_milli:7001 }, { max_milli:6999.1 }, { min_milli:0 }, { start:'2026-12-20' },
    { end:'2026-11-31' }, { start:'2026-12-01' }, { id:'BAD' }, { name:'<img onerror=x>' },
    { url:city.url + '?utm=x' }, { url:city.url.replace('/mt/', '/sp/') },
    { url:city.url.replace('br/', 'br.example/') }, { revision:'' },
  ]) assert.throws(() => parseCity({...city,...patch}), JSON.stringify(patch));
  const quote=summary(city,50);
  assert.equal(quote.spread,'R$ 20,45');
  assert.equal(quote.low,'R$ 6,59');
  assert.equal(quote.high,'R$ 6,999');
  assert.equal(summary(city,10).spread,'R$ 4,09');
  const cents = summary({...city,min_milli:6591,max_milli:6592},15);
  assert.equal(cents.costLow, 'R$ 98,87');
  assert.equal(cents.costHigh, 'R$ 98,88');
  assert.equal(cents.spread, 'R$ 0,02');
  assert.throws(() => summary(city,0));
  assert.throws(() => summary(city,101));
});

test('only offer checkout for new, pending or fully reconciled cancelled purchases', async () => {
  const { canCheckout } = await model();
  const base = { active: false, start: '', end: '' };
  for (const state of ['none','pending']) assert.ok(canCheckout({...base, state}));
  for (const state of ['processing','past_due','reversed','cancelled','expired']) {
    assert.ok(!canCheckout({...base, state}));
  }
  const ended = {...base, state:'cancelled', start:'2026-01-01T00:00:00Z', end:'2026-02-01T00:00:00Z'};
  assert.ok(canCheckout(ended));
  assert.ok(!canCheckout({...ended, active: true}));
});

test('Stripe links reject cross-host, mixed-purpose, scheme and credential confusion', async () => {
  const { stripeURL, referralCode, validBrand } = await model();
  const checkout='https://buy.stripe.com/c/pay/test#abc';
  const portal='https://billing.stripe.com/p/session/test';
  assert.equal(stripeURL(checkout,'checkout'),checkout);
  assert.equal(stripeURL(portal,'portal'),portal);
  for (const bad of [portal, 'https://example.org/', 'https://buy.stripe.com.evil.invalid/', 'https://user@buy.stripe.com/c/pay/test',
    'http://buy.stripe.com/', 'https://buy.stripe.com:8080/', 'javascript:alert(1)', '']) {
    assert.throws(() => stripeURL(bad, 'checkout'));
  }
  assert.equal(referralCode(' cidade-abc '), 'CIDADE-ABC');
  for(const code of ['x','-aabb','AAAA-', 'A'.repeat(25), '<b>A</b>']) assert.equal(referralCode(code), '');
  for(const brand of ['Jornal da Cidade', "Rádio D'Oeste", 'ABC & Rádio 102.3']) assert.ok(validBrand(brand));
  for(const brand of ['x', 'Duas  palavras','<img>', 'A'.repeat(41), 'A\nb']) assert.ok(!validBrand(brand));
});
