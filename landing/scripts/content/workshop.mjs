// Shared calculator shell. The data and arithmetic stay in the existing tool engines.
import { readFileSync } from 'node:fs';
import { escapeHtml as esc } from './markdown.mjs';
import { localeRoute } from './i18n.mjs';
import { pathIcon, down } from './market-country.mjs';

const glyph = {
  reset: 'M3 10a9 9 0 1 1 .5 6M3 4v6h6',
  arrow: 'M3 12h18m-7-7 7 7-7 7',
  car: 'M3 11l2-6h14l2 6v8h-3v-2H6v2H3v-8Zm0 0h18M6.5 14h1m9 0h1',
  route: 'M3 5l6-2 6 2 6-2v16l-6 2-6-2-6 2zM9 3v16m6-14v16',
  pin: 'M20 10c0 5.3-8 12-8 12S4 15.3 4 10a8 8 0 1 1 16 0ZM15 10a3 3 0 1 1-6 0 3 3 0 1 1 6 0Z',
  down: 'm6 9 6 6 6-6',
  shield: 'M12 2c3 2 6 3 9 3v6q0 7-9 11-9-4-9-11V5q5-1 9-3M8 12l3 3 5-6',
  info: 'M22 12A10 10 0 1 1 2 12a10 10 0 1 1 20 0ZM12 11v5m0-9v.25',
  guide: 'M2 4c4-1 7-.6 10 1.5C15 3.4 18 3 22 4v16c-4-1-7-.6-10 1.5C9 19.4 6 19 2 20ZM12 5.5v16',
  calc: 'M6 2h12q2 0 2 2v16q0 2-2 2H6q-2 0-2-2V4q0-2 2-2ZM8 6h8v3H8zM8.25 13h.01M12 13h.01M15.75 13h.01M8.25 17.5h.01M12 17.5h.01M15.75 17.5h.01',
  pump: 'M3 21h18M5 21V6a2 2 0 0 1 2-2h5a2 2 0 0 1 2 2v15M6 11h8m0-1h1a2 2 0 0 1 2 2v4a2 2 0 0 0 4 0V7l-3-3',
};
export const symbol = (name, size = 20) =>
  pathIcon(glyph[name]).replace('width="20" height="20"', `width="${size}" height="${size}"`).replace('stroke-width="2"', 'stroke-width="1.9"');
export const fuelIcon = fuel => `<img width="24" height="24" class="fuel" src="/assets/ic_fuel_${fuel}.svg" alt="">`;

export function calculatorShell(site, locale, crumbs, tag) {
  // Only calculator pages depend on the artwork manifest. Site chrome can
  // also be built by itself in the offline chat bundle.
  const art = JSON.parse(readFileSync(new URL('../../static/assets/art/provenance.json', import.meta.url), 'utf8'))
    .outputs.filter(output => output.role === 'ferramentas');
  const srcset = art.map(item => `/assets/art/${item.file} ${item.width}w`).join(', ');
  const { workbench: copy, prices } = locale.messages.chrome;
  const links = ['search', 'prices', 'market', 'enforcement', 'insights', 'forum', 'methodology']
    .filter(key => key !== 'market' || site.market)
    .map(key => {
      const route = key === 'market' ? '/mercado/' : localeRoute(locale, key);
      const language = key === 'market' && locale.prefix ? ' hreflang="pt-BR"' : '';
      return `<a href="${route}"${language}>${esc(key === 'prices' ? prices : copy[key])}</a>`;
    }).join('');
  const navigation = `<nav aria-label="${esc(copy.portal)}">${links}</nav>`;
  return {
    bar: `${crumbs}<div class="hub-line">${navigation}</div><details class="section-list"><summary>${esc(copy.menu)} ${down}</summary>${navigation}</details>`,
    heading: `<div class="browse-head">
      <${tag} class="browse-title">${esc(copy.first)} <span>${esc(copy.last)}</span></${tag}>
      <p class="browse-lead">${esc(copy.lead)}</p>
      <div class="hero-art" aria-hidden="true">
        <div class="art-grid"></div>
        <img width="1659" height="948" src="/assets/art/${art.find(item => item.width === 560).file}"
          srcset="${srcset}" sizes="(max-width: 580px) 41vw, (max-width: 920px) 39vw, min(37.1vw, 475px)" alt="" fetchpriority="high">
      </div>
    </div>`,
  };
}

export function calculatorActions(locale, slug) {
  const copy = locale.messages.chrome.workbench;
  const compare = slug === 'etanol-ou-gasolina';
  const tip = compare ? `<div class="tip">${symbol('info', 18)}<p class="tool-hint" id="campo-consumo-gasolina-dica">${esc(copy.tip)}</p></div>` : '';
  return `<div class="tool-actions"><button type="submit" class="action">${esc(compare ? copy.compare : copy.calculate)} ${symbol('arrow', 18)}</button>
    <a href="${localeRoute(locale, 'prices')}">${symbol('pump')} ${esc(copy.prices)}</a></div>${tip}`;
}

const dial = `<div class="dial"><svg viewBox="0 0 148 82" fill="none" aria-hidden="true"><path d="M9 74a65 65 0 1 1 130 0" stroke="#c4e6d7" stroke-width="12" stroke-linecap="round"/><path d="M9 74a65 65 0 0 1 103.21-52.59" stroke="#00875b" stroke-width="12" stroke-linecap="round"/><circle cx="112.21" cy="21.41" r="6.5" stroke="white" stroke-width="2.8" fill="#006b48"/></svg><b>70<span>%</span></b></div>`;
export function calculatorResult(locale, slug, privacy) {
  const copy = locale.messages.chrome.workbench;
  const compare = slug === 'etanol-ou-gasolina';
  return `<section class="result-box" aria-labelledby="titulo-resultado" id="resultado" tabindex="-1">
    <div class="result-head">
      <h2 id="titulo-resultado">${symbol('calc', 23)} ${esc(copy.result)}</h2>
      <button type="button" class="sample" hidden>${esc(copy.example)} ${symbol('arrow', 18)}</button>
    </div>
    <div class="live-box">
      <div class="tutorial ${compare ? 'baseline' : 'other-rule'}">
        ${compare ? dial : `<div class="rule-symbol">${symbol('guide')}</div>`}
        <div><strong>${esc(copy[slug].title)}</strong><p>${esc(copy[slug].body)}</p></div>
      </div>
      <div class="tool-result" data-tool-result role="status" aria-live="polite"></div>
    </div>
    <div class="privacy">${symbol('shield', 18)}<p class="tool-privacy">${esc(privacy)}</p></div>
  </section>`;
}
