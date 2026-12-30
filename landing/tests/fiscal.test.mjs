import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import os from 'node:os';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';
import { crumbErrors, headerErrors, loadHeaderContract } from '../scripts/site-contract.mjs';

const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-fiscal-landing-'));
test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
const projectRoot = path.resolve(import.meta.dirname, '..');
build({ projectRoot, outDir: dir, fiscal: true });
const read = file => fs.readFileSync(path.join(dir, file), 'utf8');

test('the public page hands off to Empresas without taking money or emitting documents', () => {
  const page = read('fiscal/index.html');
  assert.deepEqual(crumbErrors(page), []);
  assert.deepEqual(headerErrors(page, '/fiscal/', loadHeaderContract()['pt-BR']), []);
  for (const copy of ['Sorriso', 'SEM VALOR FISCAL', 'sem cobrança', 'href="/empresas/"',
    'Conferir o caixa', 'pagamentos parciais', 'não movimenta dinheiro', 'conferência manual',
    'Starter', '299,90', 'Business', '599,90', 'Scale', '1.599,90']) {
    assert.ok(page.includes(copy), copy);
  }
  assert.doesNotMatch(page, /<form\b|buy\.stripe\.com|billing\.stripe\.com|"@type":\s*"Offer"/);
  assert.match(page, /fiscal\.[a-f0-9]+\.css/);
  assert.match(read('index.html'), /href="\/fiscal\/"/);
  assert.doesNotMatch(read('index.html'), /fiscal\.[a-f0-9]+\.(js|css)/);
  assert.match(read('sitemap.xml'), /\/fiscal\/<\/loc>/);
  assert.ok(!fs.existsSync(path.join(dir, 'empresas')));
});

// B-BR-FIS-117 and 245. The limits come from the server policy that enforces them.
test('plans distinguish a future API allowance from the measured test document limit', () => {
  const plans = read('fiscal/index.html').match(/<section id="planos"[\s\S]*?<\/section>/)[0];
  const policy = fs.readFileSync(path.resolve(import.meta.dirname, '../../backend/internal/modules/fiscalissuance/domain/client/client.go'), 'utf8');
  const cards = [...plans.matchAll(/<article>([\s\S]*?)<\/article>/g)].map(card => card[1]);
  assert.equal(cards.length, 3);
  for (const [i, [plan, calls, text, documents]] of [['STARTER', '25000', '25 mil', 100], ['BUSINESS', '150000', '150 mil', 1000], ['SCALE', '1000000', '1 milhão de', 5000]].entries()) {
    assert.ok(new RegExp('case "' + plan + '":\\s*return ' + calls + '\\b').test(policy), plan + ' allowance');
    assert.ok(cards[i].includes('<p>Previsto: ' + text + ' chamadas assinadas da API</p>'));
    assert.ok(new RegExp('case "' + plan + '":\\s*return ' + documents + '\\b').test(policy), plan + ' document allowance');
    assert.ok(cards[i].includes('<p>Até ' + documents.toLocaleString('pt-BR') + ' documentos de teste por mês</p>'));
  }
  assert.equal((plans.match(/\d documentos/g) || []).length, 3);
  assert.ok(plans.includes('a API ainda não está aberta às empresas'));
  assert.ok(plans.includes('As assinaturas ainda estão fechadas.'));
  assert.ok(plans.includes('A cota de documentos só é medida nas assinaturas de teste'));
  assert.ok(plans.includes('sem valor fiscal'));
  assert.doesNotMatch(plans, /ainda não medida|Previsto: [\d.]+ documentos/);
});

test('the static demo and interactive sale share the same bounded quantity and exact cents', async () => {
  const html = read('fiscal/index.html');
  assert.match(html, /id="fiscal-quantity"[^>]*value="6"[^>]*disabled/);
  assert.ok(html.includes('R$ 231,00') && html.includes('18 un.'));
  const script = html.match(/src="\/(assets\/fiscal\.[a-f0-9]+\.js)"/)[1];
  assert.doesNotMatch(read(script), /fetch\(|localStorage|sessionStorage|innerHTML|document\.cookie/);
  const { simulate } = await import(pathToFileURL(path.join(dir, script)).href);
  assert.deepEqual(simulate(1), { remaining: 23, cents: 3850 });
  assert.deepEqual(simulate(6), { remaining: 18, cents: 23100 });
  assert.deepEqual(simulate(24), { remaining: 0, cents: 92400 });
  for (const n of [-1, 0, 25, 1.1, NaN, '1']) assert.throws(() => simulate(n), RangeError);
});

// B-BR-FIS-190: the switch is closed unless a build asks for the beta.
test('a normal build has no Fiscal page, link, asset or sitemap entry', () => {
  const closed = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-fiscal-closed-'));
  const previous = process.env.ABASTEVO_FISCAL;
  delete process.env.ABASTEVO_FISCAL;
  try {
    build({ projectRoot, outDir: closed });
    const files = fs.readdirSync(closed, { recursive: true }).map(String);
    assert.ok(files.includes('index.html') && files.includes(path.join('en', 'index.html')));
    assert.deepEqual(files.filter(file => /(^|\/)fiscal(\/|\.|$)/.test(file)), []);
    for (const file of files.filter(name => /\.(html|xml|txt)$/.test(name))) {
      assert.doesNotMatch(fs.readFileSync(path.join(closed, file), 'utf8'), /\/fiscal\/|Abastevo Fiscal|HOME_FISCAL/, file);
    }
  } finally {
    if (previous !== undefined) process.env.ABASTEVO_FISCAL = previous;
    fs.rmSync(closed, { recursive: true, force: true });
  }
});
