/**
 * The tutorial reader shared by every chapter in every language: steps on the
 * side, one instruction at a time and the matching capture beside it.
 *
 * The HTML carries every step in order, so it reads and searches without
 * JavaScript; `setupLessonReader` in `src/main.ts` shows one at a time.
 *
 * Portuguese chapters are authored pages (`static/como-usar/<slug>/index.html`
 * with its `lesson.json`); the build turns them into this layout.
 */
import fs from 'node:fs';
import path from 'node:path';
import { icon } from './browse.mjs';
import { escapeHtml as esc } from './markdown.mjs';

const BACK = '<path d="M19 12H5M11 6l-6 6 6 6"/>';
const FORWARD = '<path d="M5 12h14M13 6l6 6-6 6"/>';
const CHEVRON = '<path d="m6 9 6 6 6-6"/>';
const ZOOM = '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.800-3.800M8 11h6M11 8v6"/>';
const LABELS = ['steps', 'seeAll', 'progress', 'expected', 'recovery', 'previous', 'next', 'nextTutorial', 'finish', 'about'];

// A quoted name is bold when its sentence tells the reader to act on it.
const ACTION = /(?:^|[^\p{L}])(toque|tocar|use|usar|escolha|escolher|abra|abrir|marque|confirme|confirmar|digite|ative|preencha|tap|use|choose|open|check|confirm|select|toca|usa|elige|abre|pulsa|marca|selecciona|confirma|escribe|activa)(?![\p{L}])/iu;
const SCREEN_NAME = /(?:tela|seção|cartão|aviso|título|pergunta|screen|card|notice|question|heading|pantalla|tarjeta|sección|pregunta)\s*$/iu;
const CONTROL_NOUN = /(?:botão|botões|entrada|button|botón)\s*$/iu;

export function readerLabels(labels, where) {
  const missing = LABELS.filter((key) => typeof labels?.[key] !== 'string' || !labels[key].trim());
  if (missing.length) throw new Error(`${where}: missing reader labels ${missing.join(', ')}`);
  return labels;
}

function sentences(text) {
  const found = [];
  const starts = (rest) => /^\s+[\p{Lu}“¿¡]/u.test(rest);
  let quoted = false;
  let from = 0;
  for (let i = 0; i < text.length; i += 1) {
    const char = text[i];
    if (char === '“') quoted = true;
    const closes = char === '”' && /[.!?]/.test(text[i - 1]);
    if (char === '”') quoted = false;
    if (!quoted && (closes || /[.!?]/.test(char)) && starts(text.slice(i + 1))) {
      found.push(text.slice(from, i + 1));
      from = i + 1;
    }
  }
  found.push(text.slice(from));
  return found.map((sentence) => sentence.trim()).filter(Boolean);
}

function marked(sentence) {
  const acts = ACTION.test(sentence.replace(/“[^”]*”/g, ''));
  let html = '';
  let last = 0;
  for (const match of sentence.matchAll(/“([^”]*)”/g)) {
    const before = sentence.slice(0, match.index);
    const control = !SCREEN_NAME.test(before) && (acts || CONTROL_NOUN.test(before)) &&
      match[1].length <= 48 && !/[.!?:]$/.test(match[1]);
    html += esc(sentence.slice(last, match.index)) + (control ? `<strong>${esc(match[0])}</strong>` : esc(match[0]));
    last = match.index + match[0].length;
  }
  return html + esc(sentence.slice(last));
}

/** Short paragraphs of plain text, with typographic quotes and bold controls. */
export function prose(text) {
  const paragraphs = [];
  let short = false;
  for (const sentence of sentences(text.replace(/"([^"]*)"/g, '“$1”'))) {
    if (short) paragraphs[paragraphs.length - 1] += ` ${marked(sentence)}`;
    else paragraphs.push(marked(sentence));
    short = !short && sentence.length < 40;
  }
  return paragraphs.map((paragraph) => `<p>${paragraph}</p>`).join('\n');
}

/**
 * @param model.steps `{id, navTitle, heading, instruction, expected, recovery,
 *   textOnly, capture, note}`; `capture` is the image with its overlay and
 *   `note` any markup that belongs under the instruction.
 */
export function renderReader({ title, lead, back, labels, steps, nextLesson, about, footer }) {
  const total = steps.length;
  const progress = (index) => labels.progress.replace('{n}', index + 1).replace('{total}', total);
  const toc = steps.map((step, index) => `<li><a href="#${esc(step.id)}" data-step="${esc(step.id)}"><span class="lesson-num">${index + 1}</span><span>${esc(step.navTitle)}</span></a></li>`);
  const stepLink = (step, kind, content) => `<a class="lesson-button lesson-${kind}" href="#${esc(step.id)}" data-step="${esc(step.id)}">${content}</a>`;
  const following = nextLesson
    ? { href: nextLesson, label: labels.nextTutorial }
    : { href: back.href, label: labels.finish };

  const items = steps.map((step, index) => {
    const previous = steps[index - 1];
    const next = steps[index + 1];
    const capture = step.capture ? `
            <figure class="lesson-capture">
              <div class="tutorial-frame">${step.capture}</div>
              <button type="button" class="lesson-zoom" hidden>${icon(ZOOM, 'lesson-icon')}<span>${esc(labels.zoom)}</span></button>
            </figure>` : '';
    return `<li class="lesson-step" id="${esc(step.id)}"${step.textOnly ? ' data-text-only' : ''}${capture ? ' data-capture' : ''}>
            <div class="lesson-text">
              <p class="lesson-progress">${esc(progress(index))}</p>
              <h2 tabindex="-1">${esc(step.heading)}</h2>
              ${prose(step.instruction)}${step.note ? `\n              ${step.note}` : ''}
            </div>${capture}
            <div class="lesson-result">
              <h3>${esc(labels.expected)}</h3>
              ${prose(step.expected)}
              <details class="lesson-recovery">
                <summary><span>${esc(labels.recovery)}</span>${icon(CHEVRON, 'lesson-icon')}</summary>
                ${prose(step.recovery)}
              </details>
              <div class="lesson-step-nav">
                ${previous ? stepLink(previous, 'previous', `${icon(BACK, 'lesson-icon')}<span>${esc(labels.previous)}</span>`) : ''}
                ${next
    ? stepLink(next, 'next', `<span>${esc(labels.next)}</span>${icon(FORWARD, 'lesson-icon')}`)
    : `<a class="lesson-button lesson-next" href="${esc(following.href)}"><span>${esc(following.label)}</span>${icon(FORWARD, 'lesson-icon')}</a>`}
              </div>
            </div>
          </li>`;
  });

  return `<article class="legal-article lesson-reader" data-lesson>
        <header class="lesson-head">
          <div>
            <h1>${esc(title)}</h1>
            <p class="lesson-lead">${esc(lead)}</p>
          </div>
          <a class="lesson-back" href="${esc(back.href)}">${icon(BACK, 'lesson-icon')}<span>${esc(back.label)}</span></a>
        </header>
        <div class="lesson-body">
          <nav class="lesson-toc" aria-labelledby="lesson-toc-title">
            <h2 id="lesson-toc-title">${esc(labels.steps)}</h2>
            <button type="button" class="lesson-toc-toggle" aria-expanded="false" aria-controls="lesson-toc-list" hidden><span>${esc(labels.seeAll)}</span>${icon(CHEVRON, 'lesson-icon')}</button>
            <ol id="lesson-toc-list">
              ${toc.join('\n              ')}
            </ol>
          </nav>
          <ol class="lesson-steps">
          ${items.join('\n          ')}
          </ol>
        </div>
        ${footer}
        <section class="lesson-about">
          <h2>${esc(labels.about)}</h2>
          ${about.join('\n          ')}
        </section>
      </article>`;
}

const ARTICLE = /<article class="legal-article lesson-article">([\s\S]*?)<\/article>/;
const STEP = /^\s*<h2>Passo \d+: (.*?)<\/h2>\s*<p>(.*?)<\/p>\s*(?:<div class="tutorial-visual">\s*<div class="tutorial-frame">([\s\S]*?)<\/div>\s*<p class="lesson-meta">(.*?)<\/p>\s*<\/div>|(<p class="lesson-note">.*?<\/p>))\s*<p><strong>Resultado esperado:<\/strong> (.*?)<\/p>\s*<p><strong>Se não funcionar:<\/strong> (.*?)<\/p>\s*$/;

/** "Passos 1 a 3 · Captura de …": the capture dates, kept once at the end. */
function captureDates(captions, labels) {
  const groups = [];
  captions.forEach((caption, index) => {
    if (!caption) return;
    const last = groups.at(-1);
    if (last && last.caption === caption && last.to === index) last.to = index + 1;
    else groups.push({ caption, from: index + 1, to: index + 1 });
  });
  const items = groups.map(({ caption, from, to }) => {
    const range = from === to
      ? labels.capturedStep.replace('{n}', from)
      : labels.capturedSteps.replace('{first}', from).replace('{last}', to);
    return `<li>${esc(range)} · ${caption}</li>`;
  });
  return `<ul class="lesson-dates">${items.join('')}</ul>`;
}

/**
 * Turns an authored Portuguese chapter into the reader. Fails the build when
 * the page leaves the authored shape or drifts from its `lesson.json`.
 */
export function renderPortugueseLesson(root, slug, html) {
  const read = (file) => JSON.parse(fs.readFileSync(path.join(root, file), 'utf8'));
  const lesson = read(`static/como-usar/${slug}/lesson.json`);
  const fail = (text) => { throw new Error(`Tutorial ${slug}: ${text}`); };
  const labels = readerLabels(read('content/tutorials/hub-pt-BR.json').reader, 'content/tutorials/hub-pt-BR.json');

  const article = html.match(ARTICLE)?.[1] ?? fail('lesson article not found');
  const field = (pattern, name) => article.match(pattern)?.[1] ?? fail(`missing ${name}`);
  const footerAt = article.indexOf('<nav class="lesson-nav"');
  if (footerAt < 0) fail('missing chapter navigation');
  const footer = article.slice(footerAt).trim();
  const items = [...field(/<ol class="lesson-steps">([\s\S]*?)<\/ol>/, 'steps').matchAll(/<li class="lesson-step" id="([^"]+)"[^>]*>([\s\S]*?)<\/li>/g)];
  if (items.length !== lesson.steps.length) fail('page and lesson.json disagree on the number of steps');

  const captions = [];
  const steps = items.map(([, id, markup], index) => {
    const source = lesson.steps[index];
    if (source.stepId !== id) fail(`${id}: order differs from lesson.json`);
    const [, heading, instruction, frame, caption, note, expected, recovery] = markup.match(STEP) ?? fail(`${id}: unexpected step markup`);
    if (instruction !== source.instructionPtBr || expected !== source.expectedPtBr || recovery !== source.recoveryPtBr) {
      fail(`${id}: text differs from lesson.json`);
    }
    if (!source.navTitlePtBr) fail(`${id}: missing navTitlePtBr`);
    captions.push(caption);
    return {
      id, heading, navTitle: source.navTitlePtBr, instruction, expected, recovery,
      textOnly: Boolean(source.textOnly), capture: frame?.trim(), note,
    };
  });

  const next = footer.match(/<a href="(\/como-usar\/[a-z0-9-]+\/)" class="btn-primary">/)?.[1];
  const reader = renderReader({
    title: field(/<h1>(.*?)<\/h1>/, 'title'),
    lead: field(/<p class="article-lead">(.*?)<\/p>/, 'lead'),
    back: { href: '/como-usar/', label: labels.back },
    labels,
    steps,
    nextLesson: next,
    about: [`<p>${field(/<p class="lesson-context">(.*?)<\/p>/, 'context')}</p>`, captureDates(captions, labels)],
    footer,
  });
  return html.replace(ARTICLE, () => reader);
}
