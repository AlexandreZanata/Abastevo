import fs from 'node:fs';
import path from 'node:path';
import { bottomSheet, browseHead, icon, sheetButton, sideList, TOOL_ICONS } from './browse.mjs';
import { escapeHtml as esc } from './markdown.mjs';
import { readerLabels, renderReader } from './reader.mjs';

const SOURCE_ROOT = '/como-usar/';
const CHAPTERS = {
  TU01: 'primeiros-passos',
  TU02: 'escolher-cidade',
  TU03: 'explorar',
  TU04: 'buscar',
  TU05: 'precos-anp',
  TU06: 'semanas-anp',
  TU07: 'historico',
  TU08: 'postos',
  TU09: 'precos-do-posto',
  TU10: 'comunidade',
  TU11: 'criar-conta',
  TU12: 'chave-e-backup',
  TU13: 'conta-e-privacidade',
  TU14: 'fotografar-preco',
  TU15: 'revisar-precos',
  TU16: 'envio-e-fila',
  TU17: 'minhas-contribuicoes',
  TU19: 'confirmar-ou-contestar',
  TU20: 'utilidade-da-contribuicao',
  TU21: 'denunciar-abuso',
  TU22: 'sugerir-posto',
  TU23: 'perfil-do-posto',
  TU26: 'veiculos',
  TU27: 'alertas',
  TU28: 'configuracoes',
  TU29: 'offline-e-recuperacao',
  TU30: 'ajuda-e-regras',
  TU31: 'mapa-offline-e-navegacao',
  TU32: 'central-do-motorista',
  TU33: 'recarga-eletrica',
  TU34: 'premium',
  TU35: 'jogos',
};
// The subjects of the hub, in order. The anchors are public links.
const HELP_ICON = '<circle cx="12" cy="12" r="9"/><path d="M9.500 9.500a2.500 2.500 0 1 1 3.500 2.300c-.6.300-1 .8-1 1.500v.4M12 17h.010"/>';
const JOURNEYS = [
  { id: 'jornada-motorista', numbers: [1, 2, 3, 4, 5, 6, 7, 8, 9], icon: '<path d="M12 21s-6.500-6-6.500-11a6.500 6.500 0 0 1 13 0c0 5-6.500 11-6.500 11Z"/><circle cx="12" cy="10" r="2.500"/>' },
  { id: 'jornada-comunidade', numbers: [10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 34], icon: '<circle cx="9" cy="8" r="3.500"/><path d="M2.500 20a6.500 6.500 0 0 1 13 0M16 5.200a3.500 3.500 0 0 1 0 5.600M17.500 14.400a6 6 0 0 1 4 5.600"/>' },
  { id: 'jornada-representante', numbers: [22, 23, 24, 25, 26, 27, 28, 32, 33], icon: TOOL_ICONS['encher-o-tanque'] },
  { id: 'jornada-ajuda', numbers: [29, 30, 31, 35], icon: HELP_ICON },
];
const ARROW_ICON = '<path d="M5 12h14M13 6l6 6-6 6"/>';
const HUB_FIELDS = ['heading', 'lead', 'intro', 'sourcesTitle', 'sources', 'subjects', 'close', 'search', 'searchClear', 'upcoming', 'empty', 'results', 'tutorialCount', 'tutorialCountOne', 'stepCount', 'stepCountOne'];
const SLUG = /^[a-z0-9]+(?:-[a-z0-9]+)*$/;
const STEP_FIELDS = ['title', 'instruction', 'expected', 'recovery', 'visual'];

function hasTextFields(value, keys) {
  return value && keys.every((key) => typeof value[key] === 'string' && value[key].trim());
}

function readJson(file) {
  return JSON.parse(fs.readFileSync(file, 'utf8'));
}

export function loadTutorials(root, locale) {
  const file = path.join(root, 'content', 'tutorials', `${locale.code}.json`);
  if (!fs.existsSync(file)) return [];
  const { hub, chapters, common, lastmod, pending } = readJson(file);
  const hubRoute = `${locale.prefix}/${locale.segments['como-usar']}/`;
  const entryBase = { locale: locale.code, lastmod, chrome: 'locale', indexable: true };
  const fail = (message) => { throw new Error(`Tutorial ${locale.code}: ${message}`); };
  if (!hasTextFields(hub, ['title', 'description', ...HUB_FIELDS])) fail('incomplete tutorial hub copy');
  if (!hasTextFields(common, ['available', 'planned', 'all', 'step', 'expected', 'recovery', 'noCapture', 'originalCapture', 'previous', 'next', 'index', 'navigation', 'explore', 'guides', 'tools', 'home', 'github', 'context', 'stepCount', 'describedCount', 'portuguese', 'fictitious', 'metaLabel', 'translationNote'])) fail('incomplete common tutorial copy');
  if (!/^\d{4}-\d{2}-\d{2}$/.test(lastmod)) fail('missing publication date');
  if (!Array.isArray(hub.journeys) || hub.journeys.length !== JOURNEYS.length ||
      hub.journeys.some((journey) => !hasTextFields(journey, ['title']))) fail('incomplete tutorial journeys');
  if (Object.keys(chapters).length !== Object.keys(CHAPTERS).length) fail('unexpected chapter inventory');
  const lessons = Object.entries(CHAPTERS).map(([id, sourceSlug]) => {
    const chapter = chapters[id];
    if (!hasTextFields(chapter, ['slug', 'title', 'description', 'summary']) || !SLUG.test(chapter.slug)) fail(`${id}: incomplete metadata`);
    const source = readJson(path.join(root, 'static', 'como-usar', sourceSlug, 'lesson.json'));
    const stepIds = Object.keys(chapter.steps || {});
    if (stepIds.length !== source.steps.length || source.steps.some((step) => !hasTextFields(chapter.steps?.[step.stepId], STEP_FIELDS))) {
      fail(`${id}: all ${source.steps.length} steps require localized titles, directions, outcomes, recovery and screenshot descriptions or reasons`);
    }
    const html = fs.readFileSync(path.join(root, 'static', 'como-usar', sourceSlug, 'index.html'), 'utf8');
    const relatedList = html.match(/<ul class="link-list">([\s\S]*?)<\/ul>/)?.[1];
    const related = [...(relatedList || '').matchAll(/<a href="(\/[^"]+)">/g)].map((match) => match[1]);
    if (related.some((route) => !hasTextFields(chapter.related, [route]))) fail(`${id}: incomplete related link copy`);
    return {
      ...entryBase,
      kind: 'tutorial',
      route: `${hubRoute}${chapter.slug}/`,
      translationOf: `${SOURCE_ROOT}${sourceSlug}/`,
      title: chapter.title,
      description: chapter.description,
      tutorial: { id, chapter, common, related, sourceSteps: source.steps, hubRoute },
    };
  });
  const published = new Map(lessons.map((entry) => [entry.tutorial.id, entry]));
  const topics = hubTopics(hub.journeys, common, pending, (lessonId) => {
    const entry = published.get(lessonId);
    if (!entry) return null;
    const { chapter, sourceSteps } = entry.tutorial;
    return {
      route: entry.route,
      title: chapter.title,
      keywords: `${chapter.summary} ${chapter.description}`,
      steps: sourceSteps.length,
    };
  }, fail);
  const hubEntry = {
    ...entryBase,
    kind: 'tutorial-hub',
    route: hubRoute,
    translationOf: SOURCE_ROOT,
    title: hub.title,
    description: hub.description,
    tutorial: { common, hub, topics },
  };
  const navTarget = ({ kind, route, title }) => ({ kind, route, title });
  lessons.forEach(({ tutorial }, index) => {
    tutorial.previous = navTarget(lessons[index - 1] || hubEntry);
    tutorial.next = navTarget(lessons[index + 1] || hubEntry);
  });
  return [hubEntry, ...lessons];
}

function message(pattern, values) {
  return pattern.replace(/\{(\w+)\}/g, (_, key) => values[key]);
}

/**
 * Groups the chapters by subject. `lookup` answers with the published
 * tutorial of a chapter, or null while it is only announced.
 */
function hubTopics(journeys, common, pending, lookup, fail) {
  return JOURNEYS.map(({ id, numbers, icon: topicIcon }, index) => {
    const topic = { id, icon: topicIcon, title: journeys[index].title, tutorials: [], upcoming: [] };
    for (const number of numbers) {
      const lessonId = `TU${String(number).padStart(2, '0')}`;
      const tutorial = lookup(lessonId);
      if (tutorial) {
        topic.tutorials.push({ id: lessonId, ...tutorial });
        continue;
      }
      if (!hasTextFields(pending[lessonId], ['title'])) fail(`${lessonId}: incomplete planned chapter copy`);
      topic.upcoming.push({ id: lessonId, title: pending[lessonId].title, status: common.planned });
    }
    return topic;
  });
}

function counted(total, one, many) {
  return message(total === 1 ? one : many, { total });
}

/**
 * The hub in any language: subjects on the side, one list per subject. Without
 * scripting every list is on the page and the side entries are plain anchors.
 */
function renderHubArticle({ copy, topics, note, links }) {
  const items = topics.map((topic) => ({ href: `#${topic.id}`, label: topic.title, icon: topic.icon, key: 'topic', value: topic.id }));
  const row = (tutorial) => `<li data-tutorial data-chapter="${tutorial.id}" data-keywords="${esc(tutorial.keywords)}"><a class="tutorial-row" href="${esc(tutorial.route)}"><strong>${esc(tutorial.title)}</strong><span class="tutorial-steps">${esc(counted(tutorial.steps, copy.stepCountOne, copy.stepCount))}</span>${icon(ARROW_ICON, 'tutorial-arrow')}</a></li>`;
  const upcoming = (topic) => (topic.upcoming.length ? `
              <details class="next-tutorials">
                <summary>${esc(copy.upcoming)}</summary>
                <ul>
                  ${topic.upcoming.map((chapter) => `<li data-chapter="${chapter.id}"><span>${esc(chapter.title)}</span><span class="next-status">${esc(chapter.status)}</span></li>`).join('\n                  ')}
                </ul>
              </details>` : '');
  const panel = (topic) => `<section class="topic" id="${topic.id}" data-topic-panel>
              <div class="topic-head"><h2>${esc(topic.title)}</h2><p data-topic-count data-one="${esc(copy.tutorialCountOne)}" data-many="${esc(copy.tutorialCount)}">${esc(counted(topic.tutorials.length, copy.tutorialCountOne, copy.tutorialCount))}</p></div>
              <ul class="tutorial-list">
                ${topic.tutorials.map(row).join('\n                ')}
              </ul>${upcoming(topic)}
            </section>`;
  return `<article class="legal-article browse tutorial-hub" data-tutorial-hub>
        ${browseHead({ title: copy.heading, lead: copy.lead, search: { id: 'busca-tutorial', label: copy.search, clear: copy.searchClear } })}
        <p class="sr-only" role="status" data-hub-status="${esc(copy.results)}"></p>
        <div class="browse-body">
          <div class="browse-side">
            <h2 class="side-title">${esc(copy.subjects)}</h2>
            ${sheetButton('sheet-topics', topics[0].title)}
            <nav aria-label="${esc(copy.subjects)}">
              ${sideList(items)}
            </nav>
            <!-- HUB_PLAY -->
          </div>
          <div class="browse-main">
            ${topics.map(panel).join('\n            ')}
            <div class="guide-empty" hidden><p>${esc(copy.empty)}</p><button type="button" data-search-clear>${esc(copy.searchClear)}</button></div>
          </div>
        </div>
        <section class="hub-notes">
          <h2>${esc(copy.sourcesTitle)}</h2>
          <p>${esc(copy.intro)}</p>
          <p>${esc(copy.sources)}</p>${note ? `\n          <p>${esc(note)}</p>` : ''}
          <p>${links.join(' · ')}</p>
        </section>
        ${bottomSheet('sheet-topics', copy.subjects, copy.close, items)}
      </article>`;
}

function hubLinks(common, navigation) {
  return [
    navigation('/guias/', common.guides),
    navigation('/ferramentas/', common.tools),
    navigation('/', common.home),
    `<a href="https://github.com/AlexandreZanata/abastevo">${esc(common.github)}</a>`,
  ];
}

/**
 * The Portuguese hub. Its lessons are authored pages, so titles come from the
 * hub copy and step counts from each `lesson.json`.
 */
export function renderPortugueseHub(root) {
  const { hub, common, pending, chapters } = readJson(path.join(root, 'content', 'tutorials', 'hub-pt-BR.json'));
  const fail = (text) => { throw new Error(`Tutorial hub pt-BR: ${text}`); };
  if (!hasTextFields(hub, HUB_FIELDS)) fail('incomplete copy');
  const topics = hubTopics(hub.journeys, common, pending, (lessonId) => {
    const slug = CHAPTERS[lessonId];
    if (!slug) return null;
    if (!hasTextFields(chapters[lessonId], ['title', 'summary'])) fail(`${lessonId}: incomplete chapter copy`);
    const lesson = readJson(path.join(root, 'static', 'como-usar', slug, 'lesson.json'));
    const { title, summary } = chapters[lessonId];
    return { route: `${SOURCE_ROOT}${slug}/`, title, keywords: `${lesson.titlePtBr} ${summary}`, steps: lesson.steps.length };
  }, fail);
  const link = (route, label) => `<a href="${route}">${esc(label)}</a>`;
  return renderHubArticle({ copy: hub, topics, links: hubLinks(common, link) });
}

function renderLesson(entry, navigation) {
  const { chapter, common, sourceSteps, previous, next, related, hubRoute } = entry.tutorial;
  const count = message(common.stepCount, { total: sourceSteps.length });
  const textOnly = sourceSteps.filter((step) => step.textOnly).length;
  const summary = [count, textOnly ? message(common.describedCount, { total: textOnly }) : ''].filter(Boolean).join(' · ');
  const labels = readerLabels(common.reader, `Tutorial ${entry.locale}`);
  // The captures are Portuguese: translated pages describe and link them.
  const steps = sourceSteps.map(({ stepId, textOnly: described }, index) => {
    const copy = chapter.steps[stepId];
    const note = described
      ? `<p class="lesson-text-only"><strong>${esc(common.noCapture)}</strong> ${esc(copy.visual)}</p>`
      : `<div class="lesson-described">
                <p class="lesson-meta">${esc(copy.visual)}</p>
                <a class="text-link" href="${esc(entry.translationOf)}#${esc(stepId)}" hreflang="pt-BR" aria-label="${esc(common.originalCapture)} · ${esc(common.step)} ${index + 1}">${esc(common.originalCapture)}</a>
              </div>`;
    return {
      id: stepId, navTitle: copy.title, heading: copy.title, instruction: copy.instruction,
      expected: copy.expected, recovery: copy.recovery, textOnly: described, note,
    };
  });
  const navigationButton = (target, direction) => {
    const hub = target.kind === 'tutorial-hub';
    const back = direction === 'previous';
    const caption = esc(hub ? common.index : common[direction]);
    const label = back ? `<span aria-hidden="true">←</span> ${caption}` : `${caption} <span aria-hidden="true">→</span>`;
    return `<a href="${esc(target.route)}" class="btn-${back ? 'secondary' : 'primary'}"><span class="lesson-nav-label">${label}</span><span class="lesson-nav-title">${esc(hub ? common.all : target.title)}</span></a>`;
  };
  const links = related.map((route) => `<li>${navigation(route, chapter.related[route])}</li>`);
  return renderReader({
    title: entry.title,
    lead: chapter.summary,
    back: { href: hubRoute, label: common.all },
    labels,
    steps,
    nextLesson: next.kind === 'tutorial' ? next.route : null,
    about: [`<p>${esc(summary)}. ${[common.portuguese, sourceSteps.some((step) => step.demoOnly) ? common.fictitious : '', common.translationNote]
      .filter(Boolean).map(esc).join(' ')}</p>`],
    footer: `<nav class="lesson-nav" aria-label="${esc(common.navigation)}">
          ${navigationButton(previous, 'previous')}
          ${navigationButton(next, 'next')}
        </nav>
        <h2 id="continue-explorando">${esc(common.explore)}</h2>
        <ul class="link-list">${links.join('')}</ul>`,
  });
}

export function renderTutorialContent(entry, navigation) {
  if (entry.kind !== 'tutorial-hub') return renderLesson(entry, navigation);
  const { common, hub, topics } = entry.tutorial;
  return renderHubArticle({ copy: hub, topics, note: common.translationNote, links: hubLinks(common, navigation) });
}
