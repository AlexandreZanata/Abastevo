import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { test } from 'node:test';
import { loadSite } from '../scripts/content/site.mjs';

const root = path.resolve(import.meta.dirname, '..');
const site = loadSite(root);
// One row for each publisher and data set, in the order of the table. A row
// with two data sets opens the address of each one.
const SOURCE_HOSTS = [
  'www.gov.br/anp/', 'www.gov.br/anp/', 'www.gov.br/anp/', 'www.gov.br/anp/', 'www.gov.br/inmetro/', 'dadosabertos.aneel.gov.br/',
  'anttlegis.antt.gov.br/', ['dados.antt.gov.br/', 'www.gov.br/antt/pt-br/assuntos/rodovias/concessionarias/lista-de-concessoes'], 'www.gov.br/transportes/', 'biblioteca.ibge.gov.br/', 'www.openstreetmap.org/copyright', 'github.com/Sem-Parar/',
];
const PORTUGUESE_ONLY = new Set(['/mercado/']);

for (const [route, tutorial, community] of [
  ['/sobre/', '/como-usar/', 'comunidade'],
  ['/en/about/', '/en/how-to/', 'community'],
  ['/es/sobre/', '/es/como-usar/', 'comunidad'],
]) {
  test(`${route} describes the Android app independently of Play publication`, () => {
    const page = site.registry.get(route);
    assert.ok(page?.indexable, `${route} should remain indexable`);
    if (route !== '/sobre/') {
      assert.equal(page.sourceRevision, site.registry.get('/sobre/').dateModified);
    }

    // This copy is shared by prelaunch and published builds.
    const app = page.html.match(/<li>.*?<\/li>/gs)?.find((item) => item.includes('Android'));
    assert.ok(app, 'Android app description');
    assert.doesNotMatch(app, /Google Play|em desenvolvimento|in development|en desarrollo/i);
    assert.ok(app.includes('ANP') && app.toLowerCase().includes(community));
    assert.ok(app.includes(`href="${tutorial}"`), 'link to the localized tutorial');
  });
}

for (const [route, words] of [
  ['/sobre/', { independence: /não é afiliado à ANP/, notPublic: /OpenStreetMap e Sem Parar não são órgãos públicos/, others: /Outras fontes são citadas na página que as usa/, paid: /O aplicativo tem recursos pagos/ }],
  ['/en/about/', { independence: /is not affiliated with ANP/, notPublic: /OpenStreetMap and Sem Parar are not public bodies/, others: /Other sources are named on the page that uses them/, paid: /The app has paid features/ }],
  ['/es/sobre/', { independence: /no está afiliado a la ANP/, notPublic: /OpenStreetMap y Sem Parar no son organismos públicos/, others: /Otras fuentes se citan en la página que las usa/, paid: /La aplicación tiene funciones de pago/ }],
]) {
  test(`B-BR-SEO-80 ${route} lists every main source with its address, rhythm and page`, () => {
    const page = site.registry.get(route);
    const text = page.html.replace(/<[^>]+>/g, '').replace(/\s+/g, ' ');
    for (const [name, pattern] of Object.entries(words)) assert.match(text, pattern, `${route}: ${name}`);
    const rows = [...page.html.match(/<tbody>([\s\S]*?)<\/tbody>/)[1].matchAll(/<tr>([\s\S]*?)<\/tr>/g)]
      .map((row) => [...row[1].matchAll(/<t[hd][^>]*>([\s\S]*?)<\/t[hd]>/g)].map((cell) => cell[1]));
    assert.equal(rows.length, SOURCE_HOSTS.length);
    rows.forEach((cells, index) => {
      assert.equal(cells.length, 4);
      for (const host of [SOURCE_HOSTS[index]].flat()) assert.ok(cells[0].includes(`href="https://${host}`), `row ${index + 1} opens ${host}`);
      assert.ok(cells[1].trim() && cells[2].trim(), `row ${index + 1} names the data and the rhythm`);
      const pages = [...cells[3].matchAll(/href="([^"]+)"|<code>([^<]+)<\/code>/g)].map((match) => match[1] || match[2]);
      assert.ok(pages.length > 0, `row ${index + 1} names a page`);
      for (const target of pages) {
        const localized = route === '/sobre/' || target.startsWith(route.slice(0, 4)) || PORTUGUESE_ONLY.has(target);
        assert.ok(localized, `${route}: ${target}`);
      }
    });
    // A paid plan exists: no page may call it a possibility of the future.
    assert.doesNotMatch(text, /pagos no futuro|in the future|en el futuro/);
  });
}

test('B-BR-SEO-80 the three tables open the same addresses and the translations follow the source', () => {
  const links = (route) => [...site.registry.get(route).html.match(/<table[\s\S]*?<\/table>/)[0].matchAll(/href="(https:[^"]+)"/g)].map((match) => match[1]);
  for (const [source, translations] of [['/sobre/', ['/en/about/', '/es/sobre/']], ['/politica-editorial/', ['/en/editorial-policy/', '/es/politica-editorial/']]]) {
    for (const route of translations) {
      const page = site.registry.get(route);
      assert.ok(page.indexable, `${route} stays indexable`);
      assert.equal(page.sourceRevision, site.registry.get(source).dateModified);
      if (source === '/sobre/') assert.deepEqual(links(route), links(source));
    }
  }
});

test('B-BR-SEO-80 the editorial policy sends the reader to the citation text of the guide', () => {
  for (const [route, note] of [['/politica-editorial/', ''], ['/en/editorial-policy/', ' (in Portuguese)'], ['/es/politica-editorial/', ' (en portugués)']]) {
    const { html } = site.registry.get(route);
    const link = html.match(/<a href="\/pesquisa-com-ia\/#como-citar">[^<]+<\/a>([^<.]*)/);
    assert.ok(link, `${route} links the guide`);
    assert.ok(link[1].startsWith(note), `${route} says the language of the guide`);
    assert.doesNotMatch(html, /Disponível em:|Acesso em:/, `${route} does not repeat the text`);
  }
  assert.match(site.registry.get('/pesquisa-com-ia/').html, /<h2 id="como-citar">/);
  const llms = fs.readFileSync(path.join(root, 'static/llms.txt'), 'utf8');
  assert.match(llms, /Há recursos pagos, e nenhum pagamento altera a confiança de um preço\./);
  assert.doesNotMatch(llms, /planos futuros/);
});
