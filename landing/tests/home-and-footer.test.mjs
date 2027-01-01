import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from '../scripts/build.mjs';
import { listHtmlPages } from '../scripts/check.mjs';
import { STATES, STATE_REGIONS } from '../scripts/content/data.mjs';
import { loadSite } from '../scripts/content/site.mjs';
import { footerFile, portalFooter, publicFooter, publicSite } from '../scripts/site-footer.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-home-'));
build({ projectRoot: root, outDir });
test.after(() => fs.rmSync(outDir, { recursive: true, force: true }));
const home = fs.readFileSync(path.join(outDir, 'index.html'), 'utf8');

const UFS = ['ac', 'al', 'ap', 'am', 'ba', 'ce', 'df', 'es', 'go', 'ma', 'mt', 'ms', 'mg', 'pa', 'pb', 'pr', 'pe', 'pi', 'rj', 'rn', 'rs', 'ro', 'rr', 'sc', 'sp', 'se', 'to'];

test('state list covers the 27 federative units with lowercase codes', () => {
  assert.deepEqual(STATES.map((s) => s.uf), UFS);
  assert.equal(new Set(STATES.map((s) => s.name)).size, 27);
});

test('home "Preços por estado" grid links every /precos/{uf}/ with the full state name', () => {
  const section = home.match(/<section id="precos-por-estado"[\s\S]*?<\/section>/)?.[0];
  assert.ok(section, 'states section exists');
  assert.match(section, /<h2 class="h2">Preços por estado<\/h2>/);
  for (const { uf, name } of STATES) {
    assert.ok(section.includes(`<a href="/precos/${uf}/"><span class="state-uf" aria-hidden="true">${uf.toUpperCase()}</span><span class="state-name">${name}</span></a>`), `state ${uf}`);
  }
  assert.ok(section.includes('href="/precos/"'));
  assert.doesNotMatch(section, /R\$\s?\d/, 'no prices invented on the home');
});

test('state list carries its regions and stays complete without JavaScript', () => {
  assert.deepEqual(Object.values(STATE_REGIONS).flat().sort(), STATES.map((s) => s.uf).sort(), 'each unit is in one region');
  const section = home.match(/<section id="precos-por-estado"[\s\S]*?<\/section>/)[0];
  for (const [region, ufs] of Object.entries(STATE_REGIONS)) {
    assert.ok(section.includes(`<button type="button" data-region="${region}" aria-pressed="false">`), region);
    for (const uf of ufs) assert.ok(section.includes(`<li data-region="${region}"><a href="/precos/${uf}/">`), uf);
  }
  // main.js reveals the search and the filters; the list itself is never hidden.
  assert.match(section, /<label class="state-search" hidden>/);
  assert.match(section, /<div class="state-filters" role="group" aria-label="Regiões" hidden>/);
  assert.match(section, /<ul class="state-list">/);
});

test('home shows popular guides and tools that resolve to built pages', () => {
  const site = loadSite(root);
  const guides = home.match(/<section id="guias-populares"[\s\S]*?<\/section>/)[0];
  const guideIndex = fs.readFileSync(path.join(outDir, 'guias/index.html'), 'utf8');
  for (const entry of site.popularGuides) assert.ok(guideIndex.includes(`href="${entry.route}"`), `popular ${entry.route}`);
  for (const slug of ['etanol-ou-gasolina', 'como-e-formado-o-preco-da-gasolina', 'como-economizar-combustivel', 'combustivel-adulterado']) {
    assert.ok(guides.includes(`href="/guias/${slug}/"`));
  }
  const toolsSection = home.match(/<section id="ferramentas"[\s\S]*?<\/section>/)[0];
  const toolsIndex = fs.readFileSync(path.join(outDir, 'ferramentas/index.html'), 'utf8');
  for (const tool of site.tools) assert.ok(toolsIndex.includes(`href="${tool.route}"`), `tool ${tool.route}`);
  assert.equal(toolsSection.match(/<li>/g).length, 3);
  for (const slug of ['etanol-ou-gasolina', 'custo-de-viagem', 'calculadora-de-frete', 'consumo-medio']) {
    assert.ok(toolsSection.includes(`href="/ferramentas/${slug}/"`));
  }
  for (const href of [...guides.matchAll(/href="(\/[^"]+)"/g), ...toolsSection.matchAll(/href="(\/[^"]+)"/g)].map((m) => m[1])) {
    assert.ok(fs.existsSync(path.join(outDir, href.slice(1), 'index.html')), `home link ${href} resolves`);
  }
});

test('the home offers both products and keeps the retired blocks out', () => {
  const revendas = home.match(/<section id="revendas"[\s\S]*?<\/section>/)?.[0];
  assert.ok(revendas?.includes('href="/revendas/"') && revendas.includes('href="/revendas/#lojas"'));
  assert.ok(fs.readFileSync(path.join(outDir, 'revendas', 'index.html'), 'utf8').includes('id="lojas"'), 'plan anchor exists');
  const empresas = home.match(/<section id="empresas"[\s\S]*?<\/section>/)?.[0];
  assert.ok(empresas?.includes('href="/empresas/"') && empresas.includes('href="/empresas/criar/"'));
  assert.doesNotMatch(home, /id="dados-abertos"|#dados-abertos|class="persona|Feito para quem abastece/);
});

test('popular guides lead with one photo and list three shortcuts', () => {
  const section = home.match(/<section id="guias-populares"[\s\S]*?<\/section>/)[0];
  const feature = section.match(/<a class="guide-feature" href="([^"]+)">[\s\S]*?<\/a>/);
  assert.equal(feature[1], '/guias/etanol-ou-gasolina/');
  assert.match(feature[0], /A regra dos 70%/);
  const photo = feature[0].match(/<img src="\/(assets\/art\/guide-road-[^"]+)"[^>]*alt=""/);
  assert.ok(photo && fs.existsSync(path.join(outDir, photo[1])), 'the decorative photo ships');
  assert.equal([...section.matchAll(/<li>/g)].length, 3);
});

test('every landing page carries the shared footer hubs, with the forum link', () => {
  const footer = home.match(/<footer\b[\s\S]*?<\/footer>/)[0];
  const column = (label) => footer.match(new RegExp(`<nav aria-label="${label}"[^>]*>[\\s\\S]*?</nav>`))?.[0];
  const precos = column('Preços');
  assert.ok(precos.includes('<a href="/precos/">Preços por estado</a>'));
  for (const { uf, name } of STATES) assert.ok(precos.includes(`<a href="/precos/${uf}/">${name}</a>`), `footer state ${uf}`);
  const guias = column('Guias');
  assert.ok(guias.includes('href="/guias/"'));
  for (const category of loadSite(root).categories) assert.ok(guias.includes(`href="${category.route}"`));
  const ferramentas = column('Ferramentas');
  assert.ok(ferramentas.includes('href="/ferramentas/"'));
  assert.equal((ferramentas.match(/href="\/ferramentas\/[a-z-]+\/"/g) || []).length, 6);
  const estrada = column('Estrada e carro');
  for (const page of loadSite(root).roadPages) assert.ok(estrada.includes(`href="${page.route}"`), `estrada ${page.route}`);
  const projeto = column('Projeto');
  for (const href of ['/sobre/', '/politica-editorial/', 'https://github.com/AlexandreZanata/abastevo']) assert.ok(projeto.includes(`href="${href}"`), `projeto ${href}`);
  assert.ok(projeto.includes('<a href="/forum/">Fórum</a>'), 'projeto links the editorial forum');
  const privacidade = column('Privacidade');
  for (const href of ['/privacidade/', '/excluir-conta/', '/termos/']) assert.ok(privacidade.includes(`href="${href}"`));

  // Locale pages carry their own localized footer (tests/i18n-build.test.mjs).
  const shared = footer.replaceAll('href="#', 'href="/#');
  for (const rel of listHtmlPages(outDir).filter((page) => !/^(en|es)\//.test(page))) {
    const html = fs.readFileSync(path.join(outDir, rel), 'utf8');
    const pageFooter = html.match(/<footer\b[\s\S]*?<\/footer>/)?.[0];
    assert.equal(pageFooter, rel === 'index.html' ? footer : shared, `${rel} uses the shared footer`);
    assert.equal((pageFooter.match(/href="\/forum\//g) || []).length, 1, `${rel} has a single forum link in the footer`);
    const tool = html.includes('data-calc-page');
    for (const menu of ['hub-line', 'section-list']) {
      const part = html.match(new RegExp(`class="${menu}"[\\s\\S]*?</nav>`))?.[0] || '';
      if (tool) assert.equal((part.match(/href="\/forum\/"/g) || []).length, 1, `${rel} ${menu} links the forum once`);
    }
    assert.equal((html.match(/href="\/forum\//g) || []).length, tool ? 3 : 1, `${rel} has no other forum links`);
  }
});

test('the shared header links the tools hub', () => {
  assert.match(home, /<nav class="topnav"[\s\S]*?<a href="\/ferramentas\/">Ferramentas<\/a>[\s\S]*?<\/nav>/);
  assert.match(home, /<nav class="site-nav"[\s\S]*?<a href="\/ferramentas\/">Ferramentas<\/a>[\s\S]*?<\/nav>/);
});

test('the public portal embeds exactly the three canonical footers', () => {
  const site = loadSite(root);
  const published = portalFooter(publicSite());
  assert.match(published, /abastevo\.com\.br\/mercado\//);
  assert.equal(fs.readFileSync(footerFile, 'utf8'), published, 'run node landing/scripts/site-footer.mjs');
  for (const [code, prefix] of [['pt-BR', ''], ['en', 'en/'], ['es', 'es/']]) {
    const page = fs.readFileSync(path.join(outDir, prefix, 'index.html'), 'utf8');
    const actual = page.match(/<footer\b[\s\S]*?<\/footer>/)[0].replaceAll('href="#', 'href="/#')
      .replaceAll('href="/', 'href="https://abastevo.com.br/').replace(/>\s+</g, '><');
    assert.equal(actual, publicFooter(site, code));
    assert.equal(actual.match(/<nav /g).length, 6);
    assert.equal(actual.match(/<li>/g).length, 27);
  }
});
