// The Portuguese short articles and glossary share a release calendar. Keep
// held entries out of the route registry, even when a scheduled date passes.
import fs from 'node:fs';
import path from 'node:path';
import { renderMarkdown } from './markdown.mjs';
import { portalRouteLabel, STATES } from './data.mjs';

const notice = 'Texto preparado com apoio de inteligência artificial e revisado pela equipe antes da publicação.';
const glossary = '/glossario/';
const articles = '/artigos/';
const history = 'historico-da-gasolina';
export const publicationDay = (instant) => new Intl.DateTimeFormat('sv-SE', { timeZone: 'America/Sao_Paulo' }).format(instant);

function monday(day) {
  const date = new Date(day + 'T00:00:00Z');
  date.setUTCDate(date.getUTCDate() - (date.getUTCDay() + 6) % 7);
  return date.toISOString().slice(0, 10);
}

function index(route, entries) {
  const isGlossary = route === glossary;
  const title = isGlossary ? 'Glossário de combustíveis e preços' : 'Artigos sobre combustíveis e custos na estrada';
  const description = isGlossary
    ? 'Entenda as expressões da pesquisa da ANP, da bomba de combustível e das contas de consumo. Confira uma definição por vez com a fonte original.'
    : 'Leituras rápidas sobre preços, consumo, abastecimento e dados para planejar o trajeto. Confira a data e as fontes de cada artigo.';
  const published = entries.map((entry) => entry.datePublished).sort();
  const modified = entries.map((entry) => entry.dateModified).sort().at(-1);
  const body = entries.sort((a, b) => isGlossary ? a.title.localeCompare(b.title, 'pt-BR') : b.datePublished.localeCompare(a.datePublished))
    .map((entry) => '- [' + entry.title + '](' + entry.route + ')' + (isGlossary ? '' : ' — ' + entry.datePublished.split('-').reverse().join('/')))
    .join('\n');
  return { kind: 'reading-hub', route, title, headline: title, schemaType: 'CollectionPage', description, body,
    datePublished: published[0], dateModified: modified, lastmod: modified, where: route };
}

export function addReadings({ dir, registry, add, categories, validDate, today = publicationDay(new Date()) }) {
  const read = (file) => JSON.parse(fs.readFileSync(path.join(dir, file + '.json'), 'utf8'));
  const sources = read('fontes');
  const drafts = [];
  const weekly = new Map();
  const seen = new Set();
  if (!validDate(today)) throw new Error('Invalid publication day');

  for (const route of [articles, glossary]) {
    const article = route === articles;
    const entries = [];
    for (const item of read(route.slice(1, -1))) {
      const { slug, title, description, primaryQuery, category, datePublished, humanReviewedOn, checkedOn, correctedOn, paragraphs } = item;
      const where = route + slug + '/';
      const require = (ok, field) => {
        if (!ok) throw new Error(where + ': invalid ' + field);
      };
      require(/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(slug) && !seen.has(where), 'slug');
      seen.add(where);
      require(title?.length >= 16 && title.length <= 65 && primaryQuery?.trim().length >= 3, 'title or query');
      require(description?.length >= 110 && description.length <= 165, 'description (' + description?.length + ')');
      require(validDate(datePublished), 'datePublished');
      // The review that released a text keeps its date. Later work on a public text has dates of its own.
      const sincePublication = (date) => validDate(date) && humanReviewedOn !== null && date >= datePublished && date <= today;
      const rechecked = checkedOn > datePublished;
      require(validDate(checkedOn) && (!rechecked || sincePublication(checkedOn)), 'source date');
      require(humanReviewedOn === null || (validDate(humanReviewedOn) && (rechecked || humanReviewedOn >= checkedOn) && humanReviewedOn <= datePublished), 'review');
      require(correctedOn == null || sincePublication(correctedOn), 'correction date');
      require(new Set(item.sources).size >= (article ? 2 : 1), 'sources');
      const citations = item.sources.map((key) => {
        const source = sources[key];
        require(source?.name && source.url.startsWith('https://www.gov.br/'), 'source ' + key);
        return source;
      });
      const sections = [...paragraphs];
      const links = (routes) => routes.map((url) => {
        const label = registry.get(url)?.title || portalRouteLabel(url);
        require(label, 'link ' + url);
        return '- [' + label + '](' + url + ')';
      }).join('\n');
      let related = [];
      if (article) {
        require(categories.has(category), 'category');
        const week = monday(datePublished);
        weekly.set(week, (weekly.get(week) || 0) + 1);
        require(weekly.get(week) <= 2, 'cadence');
        if (slug === 'gasolina-por-estado') {
          sections.push('## Consulte a sua unidade da Federação', STATES.map(({ uf, name }) => '- [' + name + '](/precos/' + uf + '/)').join('\n'));
        }
        const { data, tools, guides } = item;
        require(new Set(data).size >= 3 && data.every((url) => portalRouteLabel(url)), 'data routes');
        require(tools.length && tools.every((url) => registry.get(url)?.kind === 'tool'), 'tools');
        require(new Set(guides).size >= 2 && guides.every((url) => ['guide', 'html-guide'].includes(registry.get(url)?.kind)), 'guides');
        sections.push('## Dados para consultar', links(data), '## Calculadoras para usar junto', links(tools), '## Guias relacionados', links(guides));
        related = [articles, '/guias/' + category + '/'];
      } else {
        require(['guide', 'html-guide'].includes(registry.get(item.guide)?.kind), 'guide');
        require(portalRouteLabel(item.data), 'data route');
        const { words } = renderMarkdown(paragraphs.join('\n\n'));
        require(words >= 100 && words <= 250, 'definition length ' + words);
        sections.push('## Onde encontrar o termo', links([item.guide, item.data]), '[Voltar ao glossário](/glossario/)');
      }
      sections.push('## Fontes', citations.map(({ name, url }) => '- [' + name + '](' + url + ')').join('\n'),
        'Fontes consultadas em ' + checkedOn.split('-').reverse().join('/') + '. ' + notice);
      const body = sections.join('\n\n');
      const parsed = renderMarkdown(body);
      const internal = new Set(parsed.links.filter((link) => link.kind === 'internal').map((link) => link.url));
      if (article) require(internal.size >= 10, 'internal link count');
      for (const url of internal) require(registry.has(url) || url === glossary || portalRouteLabel(url), 'link ' + url);
      const dateModified = correctedOn || datePublished;
      const entry = { route: where, where, kind: article ? 'article' : 'term', schemaType: 'WebPage', slug, category, title, headline: title,
        primaryQuery, description, tags: [slug], summary: description, datePublished, dateModified, lastmod: dateModified,
        body, sources: citations, related };
      if (slug === history && item.rightsEvidence) require(/^https:\/\/www\.gov\.br\/anp\/.+/.test(item.rightsEvidence), 'rights evidence');
      if (datePublished > today || !humanReviewedOn || (slug === history && !item.rightsEvidence)) {
        drafts.push(entry);
      } else {
        entries.push(entry);
        add(entry);
      }
    }
    if (entries.length) add(index(route, entries));
  }
  return drafts;
}
