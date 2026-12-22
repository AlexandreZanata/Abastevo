import test from 'node:test';
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-revendas-'));
test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
build({projectRoot: path.resolve(import.meta.dirname, '..'), outDir: dir});
const read = name => fs.readFileSync(path.join(dir, name), 'utf8');
const assets = fs.readdirSync(path.join(dir, 'assets'));
const asset = stem => assets.find(file => file.startsWith(stem + '.') && file.endsWith('.js'));
const moduleFor = stem => import(pathToFileURL(path.join(dir, 'assets', asset(stem))).href);
const model = () => moduleFor('revendas-model');
const id = '14357f84-fc10-4236-8c4d-121212121212';
const url = 'https://abastevo.com.br/revendas/?p=' + id;
const comparison = {
  km: 1000, years: 3,
  a: {name:'Hatch 1.0', fuel:'gasolina', price:640, efficiency:1250},
  b: {name:'Hatch elétrico', fuel:'eletrico', price:100, efficiency:625},
};

test('the complete example and its result are stable before JS enables the form', async () => {
  const page = read('revendas/index.html');
  const {report, money} = await model();
  assert.ok(page.includes('<div class="rv-work" id="work">'));
  assert.ok(page.includes('<form id="compare" inert '));
  assert.ok(page.includes('<button id="copy-free" type="button" disabled>'));
  assert.ok(page.includes('<strong id="gap">' + money(report(comparison, 1).gap) + '</strong>'));
  for (const n of [1, 12, 36]) {
    const {a, b, gap} = report(comparison, n);
    assert.ok(page.includes([a,b,gap].map(value => '<td>' + money(value).slice(3) + '</td>').join('')));
  }
});

test('a separate company pilot is visible before sign-in without indexing the workspace', () => {
  for (const [prefix, offer] of [['', 'piloto gratuito'], ['en/', 'free pilot'], ['es/', 'piloto gratuito']]) {
    const home = read(prefix + 'index.html');
    const section = home.match(/<section id="empresas"[\s\S]*?<\/section>/)?.[0] || '';
    assert.ok(section.includes('Abastevo Empresas') && section.includes(offer), prefix + 'company offer');
    assert.match(section, /href="\/empresas\/"/);
    assert.doesNotMatch(section, /Stripe|79,90|79\.90/);
    assert.match(home, /<footer\b[\s\S]*?href="\/empresas\/"/);
  }
  assert.doesNotMatch(read('sitemap.xml'), /<loc>[^<]*\/empresas\/<\/loc>/);
});

test('the commercial API product is visible on home, navigation, footer and llms.txt across locales', () => {
  for (const [prefix, hint] of [['', '1.000 consultas grátis por mês'], ['en/', '1,000 free calls per month'], ['es/', '1.000 consultas gratis al mes']]) {
    const home = read(prefix + 'index.html');
    const section = home.match(/<section id="api"[\s\S]*?<\/section>/)?.[0] || '';
    assert.ok(section.includes('Abastevo API') && section.includes(hint), prefix + ' api section');
    assert.match(section, /href="https:\/\/developers\.abastevo\.com\.br\/developers\/"/);
    assert.match(home, /<footer\b[\s\S]*?href="https:\/\/developers\.abastevo\.com\.br\/developers\/"/);
  }
  assert.ok(read('llms.txt').includes('https://developers.abastevo.com.br/developers/'));
});

test('the home shows the four products in one grid, in the same order and with the same parts', () => {
  for (const prefix of ['', 'en/', 'es/']) {
    const home = read(prefix + 'index.html');
    const grid = home.slice(home.indexOf('<div class="products">'), home.indexOf('id="aplicativo"'));
    const products = [...grid.matchAll(/<section id="([a-z]+)" class="product">([\s\S]*?)<\/section>/g)];
    assert.deepEqual(products.map(match => match[1]), ['revendas', 'empresas', 'api', 'pauta'], prefix);
    for (const [, id, body] of products) {
      for (const part of ['<h2>Abastevo ', 'class="product-lead"', 'class="product-cta"', 'class="home-arrow"', 'class="product-link"', 'class="product-note"']) {
        assert.equal(body.split(part).length, 2, prefix + id + ' ' + part);
      }
      assert.doesNotMatch(body, /HOME_|undefined/);
    }
    assert.ok(products[3][2].includes('href="/pauta/"'), prefix + 'pauta link');
  }
});

test('free offer and seller terms are discoverable before any script or account', () => {
  const page = read('revendas/index.html');
  for (const phrase of ['R$ 79,90', 'R$ 352,00', 'Stripe', 'km/kWh', 'QR Code', 'PDF', 'PNG',
    'name="referrer" content="no-referrer"', 'rel="canonical" href="https://abastevo.com.br/revendas/"',
    'name="robots" content="index,follow', 'href="/termos/#revendas"', '<noscript>']) assert.ok(page.includes(phrase), phrase);
  const graph = JSON.parse(page.match(/<script type="application\/ld\+json">([\s\S]*?)<\/script>/)[1])['@graph'];
  assert.ok(graph.some(node => node.name === 'Abastevo Revendas' && node.offers.price === '79.90'));
  assert.ok(graph.some(node => node['@type'] === 'WebApplication' && node.offers.price === '0'));
  for (const prefix of ['', 'en/', 'es/']) {
    const home = read(prefix + 'index.html');
    assert.match(home, /<section id="revendas"[\s\S]*?href="\/revendas\/"/);
    assert.match(home, /<footer\b[\s\S]*?href="\/revendas\/"/);
    assert.doesNotMatch(home,/assets\/revendas[-.]/);
  }
  for (const route of ['termos','en/terms','es/terminos','privacidade','en/privacy','es/privacidad']) {
    const notice = read(route + '/index.html');
    assert.match(notice,/Abastevo Revendas/);
    assert.match(notice,/90 (dias|days|días)/);
    assert.match(notice,/Stripe/);
  }
  assert.match(read('sitemap.xml'),/<loc>https:\/\/abastevo.com.br\/revendas\/<\/loc>/);
  assert.ok(read('llms.txt').includes('https://abastevo.com.br/revendas/'));
  for (const stem of ['revendas-model','revendas','revendas-file']) {
    const file = asset(stem);
    const code = read('assets/' + file);
    assert.ok(file.includes(createHash('sha256').update(code).digest('hex').slice(0,8)));
    assert.doesNotMatch(code,/localStorage|sessionStorage|innerHTML|document\.cookie|console\./);
    for(const [, dep] of code.matchAll(/from ['"]\.\/([^'"]+)['"]/g)) assert.ok(assets.includes(dep));
  }
});

test('costs use exact prices and distance, rounding each horizon once, with a genuine tie', async () => {
  const { cost, report, parseAmount, parseComparison } = await model();
  assert.deepEqual(parseComparison(comparison),comparison);
  assert.equal(cost(comparison.a,1000,1),51200);
  assert.equal(cost(comparison.b,1000,12),192000);
  assert.equal(cost({...comparison.a, price:1, efficiency:200},1,1),1);
  assert.equal(cost({...comparison.a, price:1, efficiency:200},1,12),6);
  assert.equal(cost({...comparison.a, price:9999, efficiency:1},30000,120),3599640000000);
  assert.deepEqual(report(comparison,36), {a:1843200,b:576000,gap:1267200,lower:'b'});
  assert.equal(report({...comparison,b:comparison.a},1).lower, null);
  assert.equal(parseAmount('1,01', 9999), 101);
  assert.equal(parseAmount('13.7',9999),1370);
  for(const x of ['', '1.001', '100', '1,014', '+2', '1e1','0','-1','1 0','1.000,50']) assert.throws(()=>parseAmount(x,9999));
  for(const patch of [{km:0},{km:30001},{years:1.5},{years:11},{years:0}]) assert.throws(()=>parseComparison({...comparison,...patch}));
  for(const fuel of ['gasolina','etanol','diesel','eletrico']) parseComparison({...comparison, a:{...comparison.a,fuel}});
  for(const patch of [{name:''},{name:'<img>'},{fuel:'GNV'},{fuel:'toString'},{efficiency:30001},{price:0},{price:10000},{price:2.5}]) {
    assert.throws(()=>parseComparison({...comparison, a:{...comparison.a,...patch}}));
  }
});

test('guard public links, server proposal integrity, normalized names and recurring checkout', async () => {
  const { parseProposal, parseStatus, canBuy, stripeURL, validName } = await model();
  const original = { id, url, comparison, brand:'Loja do Centro', created_at:'2026-12-01T01:00:00Z', expires_at:'2027-03-01T01:00:00Z' };
  assert.deepEqual(parseProposal(original),original);
  for(const patch of [{url:'https://evil.example/'},{url:url+'&ref=name'},{id:'bad'},{brand:'<bad>'},{expires_at:original.created_at}]) {
    assert.throws(()=>parseProposal({...original,...patch}));
  }
  assert.ok(validName('SUV 1.0 + AT/MT: 2026',false));
  for(const value of [' X ','X','A  B','Nome+Loja','A'.repeat(51)]) assert.equal(validName(value,true),false);
  const base={active:false,state:'none',can_manage:false,cancelling:false,start:'',end:'',brand:'',proposals:[]};
  assert.ok(canBuy(parseStatus(base)));
  for(const state of ['processing','past_due','reversed','cancelled','unknown']) assert.ok(!canBuy({...base,state}));
  assert.throws(()=>parseStatus({...base,active:true}));
  assert.ok(!canBuy({...base,active:true}));
  for (const wrong of ['http://buy.stripe.com/pay','https://buy.stripe.com.evil.invalid/pay','https://billing.stripe.com/p/login/abc','javascript:alert(1)']) {
    assert.throws(()=>stripeURL(wrong,'checkout'));
  }
  const valid = 'https://buy.stripe.com/test_abc?client_reference_id=revendas_' + id;
  assert.equal(stripeURL(valid,'checkout'),valid);
  for (const malformed of [valid.replace('revendas_', ''), valid + '&client_reference_id=other', valid.split('?')[0]]) {
    assert.throws(() => stripeURL(malformed, 'checkout'));
  }
  assert.throws(() => stripeURL('https://billing.stripe.com/p/login/abc?redirect=other','portal'));
  assert.equal(stripeURL('https://billing.stripe.com/p/login/abc','portal'), 'https://billing.stripe.com/p/login/abc');
});

test('local QR matrix matches independent known version 6-L byte vectors', async () => {
  const { qrMatrix } = await moduleFor('revendas-file');
  assert.equal(qrMatrix(url).length,41);
  assert.equal(createHash('sha256').update(Buffer.from(qrMatrix('a'.repeat(134)).flat())).digest('hex'),
    'f413e5fbfcf62e8018d1c9ea196302d1f637866c58a4e0306dab7266a92ef4f7');
  assert.throws(()=>qrMatrix('a'.repeat(135)));
});
