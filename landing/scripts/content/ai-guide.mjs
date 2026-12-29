// Only reviewed, content-addressed copies from the tutorial manifest ship.
// The original provider UI remains intact. Rectangles use image percentages.
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import { escapeHtml as esc } from './markdown.mjs';

const clients = { chatgpt: 'ChatGPT', gemini: 'Gemini', claude: 'Claude' };

export function validateCapture(capture) {
  const { file, width, height, sha256, boxes } = capture;
  if (!/^\d{2}\.webp$/.test(file) || !/^[a-f0-9]{64}$/.test(sha256)
      || ![width, height].every(n => Number.isSafeInteger(n) && n > 0)) {
    throw new Error('Invalid chat capture metadata');
  }
  for (const language of ['pt-BR', 'en', 'es']) {
    const copy = capture[language];
    if (!['title', 'instruction', 'alt'].every(key => typeof copy?.[key] === 'string' && copy[key].trim())) {
      throw new Error(`Missing ${language} copy for capture ${file}`);
    }
  }
  if (!Array.isArray(boxes) || !boxes.length || !boxes.every(box => {
    if (!Array.isArray(box) || box.length !== 4 || !box.every(Number.isFinite)) return false;
    const [x, y, w, h] = box;
    return x >= 0 && y >= 0 && w > 0 && h > 0 && x + w <= 100 && y + h <= 100;
  })) throw new Error(`Invalid highlight box for chat capture ${file}`);
}

export function copyChatCaptures(root, out) {
  const guides = JSON.parse(fs.readFileSync(path.join(root, 'content/tutorials/ai-clients.json'), 'utf8'));
  for (const id of Object.keys(clients)) {
    const steps = guides[id];
    if (!Array.isArray(steps) || !steps.length) throw new Error(`Missing chat walkthrough: ${id}`);
    for (const step of steps) {
      validateCapture(step);
      const provider = step.shared ? 'abastevo' : id;
      const dest = path.join(out, 'assets', 'ia', provider);
      fs.mkdirSync(dest, { recursive: true });
      const bytes = fs.readFileSync(path.join(root, 'static', 'assets', 'ia', provider, step.file));
      if (bytes.toString('ascii', 0, 4) !== 'RIFF' || bytes.toString('ascii', 8, 12) !== 'WEBP'
          || crypto.createHash('sha256').update(bytes).digest('hex') !== step.sha256) {
        throw new Error(`Unrecognized chat capture: ${id}/${step.file}`);
      }
      const name = step.file.replace('.webp', '.' + step.sha256.slice(0, 8) + '.webp');
      fs.writeFileSync(path.join(dest, name), bytes);
      step.src = '/assets/ia/' + provider + '/' + name;
    }
  }
  return guides;
}

export function chatGuide(guides, code, label, headings) {
  const [account, , questions] = headings;
  const links = Object.entries(clients).map(([id, name]) =>
    `<a href="#ai-${id}-steps">${name}</a>`);
  const providers = Object.entries(clients).map(([id, name]) => {
    const steps = guides[id].map((step, i) => {
      const { title, instruction, alt } = step[code];
      const boxes = step.boxes.map(([x, y, w, h]) =>
        `<rect x="${x}" y="${y}" width="${w}" height="${h}" rx=".6"></rect>`).join('');
      return `<li>
          <div>
            <span class="ai-progress">${label('step', { current: i + 1, total: guides[id].length })}</span>
            <h4>${esc(title)}</h4>
            <p>${esc(instruction)}</p>
          </div>
          <a class="ai-shot" href="${step.src}" target="_blank" rel="noopener noreferrer">
            <span class="tutorial-frame">
              <img src="${step.src}" width="${step.width}" height="${step.height}" alt="${esc(alt)}" loading="lazy" decoding="async">
              <svg class="tutorial-overlay" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">${boxes}</svg>
            </span>
            <span>${label('more')} (${label('newTab')})</span>
          </a>
        </li>`;
    });
    return `<details id="ai-${id}" class="faq-item ai-provider"${id === 'chatgpt' ? ' open' : ''}>
        <summary class="faq-summary"><h3>${name}<span>${label(id)}</span></h3></summary>
        <ol class="ai-steps" id="ai-${id}-steps">${steps.join('\n        ')}</ol>
        <div class="ai-next">
          <a href="#${questions.id}">${label('ask')}</a>
          <a href="#ai-guide">${label('back')}</a>
        </div>
      </details>`;
  });
  return `<section class="ai-walkthrough" aria-labelledby="ai-guide">
      <h2 id="ai-guide">${label('guide')}</h2>
      <p>${label('intro')}</p>
      <nav class="ai-clients" aria-label="${label('cta')}">${links.join('')}</nav>
      <div class="ai-account">
        <div>
          <p>${label('account')}</p>
          <a href="#${account.id}">${label('google')}</a>
        </div>
        <a class="btn-dark" href="https://www.abastevo.com.br/conectar/" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">${label('portal')} (${label('newTab')})</a>
      </div>
      ${providers.join('\n      ')}
    </section>`;
}
