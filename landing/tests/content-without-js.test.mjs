import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { build } from '../scripts/build.mjs';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);
const root = path.resolve(__dirname, '..');

test('essential content and links are present in static HTML without JS', () => {
  const tmpOut = path.join(root, '.test-dist-content-' + Date.now());
  try {
    build({ projectRoot: root, outDir: tmpOut });

    const indexHtml = fs.readFileSync(path.join(tmpOut, 'index.html'), 'utf8');

    // 1. Heading and primary identity
    assert.match(indexHtml, /<h1 class="lp-title">Mais informação para quem vive na estrada\.<\/h1>/);
    assert.match(indexHtml, /<title>Preços de combustíveis no Brasil por cidade \| Abastevo<\/title>/);
    assert.match(indexHtml, /Compare gasolina, etanol e diesel na sua cidade\./);
    for (const [locale, unit, slogan] of [
      ['', 'reais por litro', 'Mais informação para quem vive na estrada.'],
      ['en', 'BRL per litre', 'More information for life on the road.'],
      ['es', 'reales por litro', 'Más información para quien vive en la ruta.'],
    ]) {
      const home = fs.readFileSync(path.join(tmpOut, locale, 'index.html'), 'utf8');
      assert.ok(home.includes('<h1 class="lp-title">' + slogan + '</h1>'));
      const copy = home.match(/class="btn-copy"[^>]*aria-label="([^"]+)"[^>]*><span class="copy-tip">([^<]+)</);
      assert.ok(copy[1].startsWith(copy[2]), 'The accessible name should start with the visible copy action');
      const description = home.match(/<meta name="description" content="([^"]+)"/)[1];
      assert.ok(description.includes(unit) && description.includes('ANP'));
      assert.ok(home.includes('property="og:description" content="' + description + '"'));
      assert.ok(home.includes('name="twitter:description" content="' + description + '"'));
    }

    // 2. Status line
    assert.match(indexHtml, /Em desenvolvimento · Google Play não publicado/);

    // LH04 synchronizes truthful copy and branded two-line actions from 8099.
    assert.match(indexHtml, /href="https:\/\/github\.com\/AlexandreZanata\/abastevo"[^>]*target="_blank"[^>]*rel="noopener"/);
    assert.match(indexHtml, /Código com atribuição visível/);
    assert.match(indexHtml, /Em breve no Google Play/);
    assert.doesNotMatch(indexHtml, /melhor preço|pagando menos|tempo real|milhares de usuários/i);

    // LH09 owner-approved home: illustrated hero with a working search hand-off;
    // the authentic Android captures stay in the app gallery.
    const heroSection = indexHtml.match(/<section class="hero">[\s\S]*?<\/section>/)[0];
    assert.match(heroSection, /<form class="lp-search" action="\/consultar\/" method="get"/);
    assert.match(heroSection, /name="uf"[\s\S]*name="q"/);
    assert.equal(heroSection.match(/<form /g).length, 1);
    assert.match(heroSection, /<option value="">Estado<\/option>/);
    assert.match(heroSection, /Grátis, sem conta e sem localização/);
    assert.doesNotMatch(heroSection, /class="kicker"|Pesquise no site|hero-mark/);
    const pump = heroSection.match(/<svg class="national-pump"[\s\S]*?<\/svg>/)[0];
    assert.ok(Buffer.byteLength(pump) <= 40 * 1024);
    assert.doesNotMatch(pump, /<image|<script|data:image|href="[^#]/);
    assert.equal(pump.match(/data-display=/g).length, 3);
    assert.doesNotMatch(pump, /<filter|feGaussianBlur/);
    const ids = [...pump.matchAll(/ id="([^"]+)"/g)].map(match => match[1]);
    assert.equal(new Set(ids).size, ids.length, 'unique paint servers');
    for (const [, ref] of pump.matchAll(/(?:href="|url\()#([\w-]+)/g)) {
      assert.ok(ids.includes(ref), 'unresolved vector reference ' + ref);
    }
    assert.match(heroSection, /Médias da ANP temporariamente indisponíveis/);
    assert.doesNotMatch(heroSection, /Posto Exemplo|R\$ X,XX|comparison-container/);
    assert.match(indexHtml, /assets\/app\/fuel-prices-01-anp-average-cards-720w\.webp/);
    assert.match(indexHtml, /na semana de 8 a 14 de novembro de 2026/);

    // 5. Legal and help links reachable from footer
    assert.match(indexHtml, /href="\/privacidade\/"[^>]*>Privacidade<\/a>/);
    assert.match(indexHtml, /href="\/excluir-conta\/"[^>]*>Excluir conta<\/a>/);
    assert.match(indexHtml, /href="\/termos\/"[^>]*>Termos<\/a>/);

    // 6. Non-affiliation and licensing
    assert.match(indexHtml, /Não afiliado à ANP/);
    assert.match(indexHtml, /sem afiliação à ANP/);
    assert.match(indexHtml, /Código sob licença de atribuição visível Abastevo/);
    assert.match(indexHtml, /gov\.br\/anp/);
    assert.match(indexHtml, /href="\/guias\/"[^>]*>Guias<\/a>/);

    // 6b. No fabricated trust signals
    assert.doesNotMatch(indexHtml, /depoimento|5 estrelas|milhares de usuários|mais barato garantido/i);

    // 7. Verify legal pages also contain their essential titles and contact paths
    const privHtml = fs.readFileSync(path.join(tmpOut, 'privacidade', 'index.html'), 'utf8');
    assert.match(privHtml, /<h1[^>]*>Política de Privacidade<\/h1>/);
    assert.match(privHtml, /24 horas/);

    const delHtml = fs.readFileSync(path.join(tmpOut, 'excluir-conta', 'index.html'), 'utf8');
    assert.match(delHtml, /<h1[^>]*>Exclusão de Conta e Dados<\/h1>/);

    // 7b. Account-deletion copy follows the username/key model (no registered email).
    assert.match(delHtml, /nome de usuário/i);
    assert.doesNotMatch(delHtml, /e-mail cadastrado/);

    const termHtml = fs.readFileSync(path.join(tmpOut, 'termos', 'index.html'), 'utf8');
    assert.match(termHtml, /<h1[^>]*>Termos de Uso e Moderação<\/h1>/);
  } finally {
    fs.rmSync(tmpOut, { recursive: true, force: true });
  }
});
