import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { after, test } from 'node:test';
import { build } from '../scripts/build.mjs';
import { checkDist } from '../scripts/check.mjs';

// B-BR-SEO-79: the guide for research with AI and the order of llms.txt.
const root = path.resolve(import.meta.dirname, '..');
const origin = 'https://abastevo.com.br';
const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-ai-search-'));
build({ projectRoot: root, outDir, canonicalOrigin: origin });
after(() => fs.rmSync(outDir, { recursive: true, force: true }));

const read = (rel) => fs.readFileSync(path.join(outDir, rel), 'utf8');
const mainOf = (html) => html.match(/<main\b[\s\S]*?<\/main>/)[0];
const textOf = (html) => html.replace(/<[^>]+>/g, ' ').replaceAll('&quot;', '"').replaceAll('&amp;', '&').replace(/\s+/g, ' ');
const guide = () => mainOf(read('pesquisa-com-ia/index.html'));

const MACHINE_ADDRESSES = [
  `${origin}/dados/catalogo.json`,
  `${origin}/dados/ultima-pesquisa/resumos.csv`,
  `${origin}/pedagios/dados/abastevo-pedagios.json`,
  'https://api.abastevo.com.br/v1/public/fuel-prices',
  'https://api.abastevo.com.br/v1/public/openapi.json',
];
const CITATION = 'Fonte: ANP, Levantamento de Preços de Combustíveis, pesquisa de [início] a [fim]. ';
const WITH_MEAN = `${CITATION}Média calculada pelo Abastevo. Disponível em: [endereço]. Acesso em: [data].`;
const WITHOUT_MEAN = `${CITATION}Disponível em: [endereço]. Acesso em: [data].`;

test('the guide is one indexable, dated page with a breadcrumb', () => {
  const html = read('pesquisa-com-ia/index.html');
  assert.equal(html.match(/<h1[\s>]/g).length, 1);
  assert.equal(html.match(/class="breadcrumb-nav"/g).length, 1);
  assert.ok(html.includes(`<link rel="canonical" href="${origin}/pesquisa-com-ia/">`));
  assert.match(html, /<meta name="robots" content="index,follow/);
  assert.match(mainOf(html), /Atualizado em <time datetime="\d{4}-\d{2}-\d{2}">/);
  assert.ok(read('sitemap.xml').includes(`<loc>${origin}/pesquisa-com-ia/</loc>`));
});

test('the guide gives both citations, the machine addresses and the names used in addresses', () => {
  const text = textOf(guide());
  for (const expected of [WITH_MEAN, WITHOUT_MEAN, ...MACHINE_ADDRESSES, 'não é preço ao vivo', 'Retry-After', 'User-Agent']) {
    assert.ok(text.includes(expected), expected);
  }
  const slugs = Object.keys(JSON.parse(fs.readFileSync(path.join(root, '../contracts/i18n/locales.json'), 'utf8')).locales[0].fuelSlugs);
  assert.equal(slugs.length, 8);
  for (const slug of slugs) assert.ok(guide().includes(`<code>${slug}</code>`), slug);
  for (const body of ['ANP', 'Inmetro', 'ANEEL', 'ANTT', 'Senatran', 'OpenStreetMap']) assert.ok(text.includes(body), body);
  // ANTT publishes the plazas and their prices at two addresses.
  for (const url of ['https://dados.antt.gov.br/dataset/praca-de-pedagio', 'https://www.gov.br/antt/pt-br/assuntos/rodovias/concessionarias/lista-de-concessoes']) assert.ok(guide().includes(`href="${url}"`), url);
});

test('the guide and llms.txt describe small samples and dates as the pages show them', () => {
  const llms = read('llms.txt');
  const text = textOf(guide());
  // A city below five stations has no summary: its page lists prices by station.
  for (const [name, body] of [['guide', text], ['llms.txt', llms]]) {
    assert.doesNotMatch(body, /quantidade de postos e a faixa de preços/, `${name} promises a range that a small city does not show`);
    assert.doesNotMatch(body, /ela mostra todos os combustíveis pesquisados/, name);
    assert.match(body, /[Cc]idade com menos de cinco postos[^.]*não (?:há|tem) resumo[\s\S]{0,200}página do posto/, `${name} sends the reader to the page that names the fuel`);
    assert.doesNotMatch(body, /quando ele foi publicado/, `${name} promises a publication date that some pages do not have`);
    assert.match(body, /data ou (?:a )?edição/, name);
  }
  assert.match(guide(), /<h2 id="quando-ha-poucos-postos">/);
  assert.ok(guide().includes('href="/pesquisa-com-ia/#quando-ha-poucos-postos"'));
});

test('the guide promises no live price, no ranking and no citation, and names no closed address', () => {
  assert.doesNotMatch(textOf(guide()), /mais barato|tempo real|garanti|preço de hoje|\/v1\/public\/mcp/i);
});

test('the guide and the chat page explain how they differ and link to each other', () => {
  assert.ok(guide().includes('href="/ia/"'));
  for (const rel of ['ia', 'en/ai', 'es/ia']) assert.ok(mainOf(read(`${rel}/index.html`)).includes('href="/pesquisa-com-ia/"'), rel);
});

test('the footer lists the guide in every language and says when it is in Portuguese', () => {
  const footer = (rel) => read(rel).match(/<footer class="footer">[\s\S]*?<\/footer>/)[0];
  assert.ok(footer('index.html').includes('<a href="/pesquisa-com-ia/">Guia para pesquisa com IA</a>'));
  assert.ok(footer('en/index.html').includes('<a href="/pesquisa-com-ia/" hreflang="pt-BR">AI search guide (in Portuguese)</a>'));
  assert.ok(footer('es/index.html').includes('<a href="/pesquisa-com-ia/" hreflang="pt-BR">Guía para búsqueda con IA (en portugués)</a>'));
});

test('llms.txt starts with the citation and the data, and groups the translated tutorials', () => {
  const llms = read('llms.txt');
  const firstGuide = llms.indexOf(`${origin}/guias/`);
  for (const expected of [WITH_MEAN, WITHOUT_MEAN, `${origin}/ia/`, `${origin}/pesquisa-com-ia/`, ...MACHINE_ADDRESSES]) {
    const at = llms.indexOf(expected);
    assert.ok(at !== -1 && at < firstGuide, expected);
  }
  assert.doesNotMatch(llms, /\/en\/how-to\/[a-z]|\/es\/como-usar\/[a-z]|\/v1\/public\/mcp/);
  for (const hub of ['/en/how-to/', '/es/como-usar/']) assert.ok(llms.includes(`${origin}${hub}\n`), hub);
});

test('the release check refuses an llms.txt without the guide or above its limit', () => {
  const file = path.join(outDir, 'llms.txt');
  const good = fs.readFileSync(file, 'utf8');
  const check = () => checkDist({ projectRoot: root, distDir: outDir, origin });
  try {
    assert.doesNotThrow(check);
    for (const route of ['/ia/', '/pesquisa-com-ia/']) {
      fs.writeFileSync(file, good.replaceAll(`: ${origin}${route}\n`, ': removed\n'));
      assert.throws(check, new RegExp(`llms\\.txt does not list ${route}`));
    }
    fs.writeFileSync(file, good + '- linha a mais\n'.repeat(2000));
    assert.throws(check, /llms\.txt .*exceeds/);
  } finally {
    fs.writeFileSync(file, good);
  }
});
