import { escapeHtml as esc } from './markdown.mjs';
import { inState } from './road-routes.mjs';
import { percent } from './market.mjs';

const count = new Intl.NumberFormat('pt-BR');

export function fleetSummary({ id, total, annual }, locale) {
  const title = 'Frota registrada ' + (id === 'BR' ? 'no Brasil' : inState(id, locale));
  const change = !annual ? 'Sem dados para comparação'
    : annual.percent == null ? 'Base zero · sem percentual' : percent(annual.percent, true);
  const direction = annual?.percent == null ? 'none'
    : annual.delta > 0 ? 'up' : annual.delta < 0 ? 'down' : 'flat';
  return { title, total: count.format(total), change, direction };
}

// Use the very same outline for the top, the lit edge and the shadow.
// The transparent pin centre lets the underlying state remain visible.
function relief() {
  return `<svg class="mf-map" aria-hidden="true" preserveAspectRatio="none">
    <defs>
      <radialGradient id="mf-face" gradientUnits="userSpaceOnUse" cx="1250" cy="70" r="1500">
        <stop stop-color="#286950"/><stop offset=".52" stop-color="#103d2b"/><stop offset="1" stop-color="#05271b"/>
      </radialGradient>
      <linearGradient id="mf-edge" gradientUnits="userSpaceOnUse" x2="455" spreadMethod="reflect">
        <stop stop-color="#51c887"/><stop offset=".07" stop-color="#094328"/><stop offset=".25" stop-color="#02130d"/>
        <stop offset=".32" stop-color="#178553"/><stop offset=".4" stop-color="#063d24"/><stop offset=".56" stop-color="#031b11"/>
        <stop offset=".63" stop-color="#12613e"/><stop offset=".75" stop-color="#032318"/><stop offset=".94" stop-color="#126242"/><stop offset="1" stop-color="#4aaf74"/>
      </linearGradient>
      <linearGradient id="mf-rim" x2=".25" y2="1">
        <stop stop-color="#dcffe8"/><stop offset="1" stop-color="#48bd81"/>
      </linearGradient>
      <radialGradient id="mf-picked">
        <stop stop-color="#38b974"/><stop offset="1" stop-color="#12633f"/>
      </radialGradient>
      <radialGradient id="mf-jade" cx=".32" cy=".22" r=".8">
        <stop stop-color="#baffcc"/><stop offset=".25" stop-color="#31ec87"/>
        <stop offset=".6" stop-color="#0bb567"/><stop offset="1" stop-color="#80ffc0"/>
      </radialGradient>
      <radialGradient id="mf-aura">
        <stop stop-color="#70ffa4"/><stop offset=".3" stop-color="#18ec78" stop-opacity=".6"/><stop offset="1" stop-color="#00b357" stop-opacity="0"/>
      </radialGradient>
      <filter id="mf-grain" color-interpolation-filters="sRGB">
        <feTurbulence type="fractalNoise" baseFrequency=".19" numOctaves="2" stitchTiles="stitch"/>
        <feComposite in2="SourceAlpha" operator="in"/>
      </filter>
    </defs>
    <use href="#mf-land" class="mf-shadow" y="105"/>
    <g fill="url(#mf-edge)" stroke="url(#mf-edge)" stroke-width="9" stroke-linejoin="round">
      ${Array.from({ length: 8 }, (_, i) => `<use href="#mf-land" y="${(8 - i) * 9}"/>`).join('')}
    </g>
    <use href="#mf-land" stroke="url(#mf-rim)" stroke-width="11" stroke-linejoin="round"/>
    <g class="mf-surface" fill="url(#mf-face)" stroke="#7be2a3" stroke-width="3.8" stroke-linejoin="round">
      <g id="mf-land" fill-rule="evenodd"></g>
    </g>
    <use href="#mf-land" filter="url(#mf-grain)" opacity=".11"/>
    <use class="mf-selected" fill="url(#mf-picked)" stroke="#b4ffd2" stroke-width="7"/>
    <use class="mf-over" fill="#5deea0" fill-opacity=".25" stroke="#b4ffd2" stroke-width="6"/>
    <g class="mf-lights"></g>
    <path class="mf-leader" stroke="#a7ecc2" stroke-width="3" stroke-dasharray="10 10" fill="none"/>
    <g class="mf-pin" visibility="hidden">
      <ellipse rx="140" ry="78" fill="url(#mf-aura)"/>
      <ellipse rx="125" ry="72" fill="none" stroke="#77fba9" stroke-width="3" class="mf-pulse"/>
      <ellipse rx="82" ry="48" fill="none" stroke="#93ffc5" stroke-width="2"/>
      <path transform="scale(1.22 1.87)" fill-rule="evenodd" fill="url(#mf-jade)" stroke="#c3ffdc" stroke-width="4"
        d="M-5 -6Q-69 -95 -69 -128a69 69 0 0 1 138 0Q69 -95 5 -6Q0 2 -5 -6ZM-30 -128a30 30 0 1 0 60 0a30 30 0 1 0 -60 0"/>
    </g>
  </svg>`;
}

export function marketFeature({ places, month, meta, children }, arrow, locale) {
  const country = fleetSummary(places.BR, locale);
  const options = [places.BR, ...children.get('BR')].map(place => {
    const { title, total, change, direction } = fleetSummary(place, locale);
    const name = place.id === 'BR' ? 'Brasil' : `${place.name} (${place.id})`;
    return `<option value="${place.id}" data-count="${place.total}" data-title="${esc(title)}" data-total="${total}" data-change="${change}" data-direction="${direction}">${esc(name)}</option>`;
  });
  return `<section class="market-feature" aria-labelledby="market-heading" data-month="${esc(meta.month)}" data-mesh="/assets/market-geo-BR.json">
    <div class="mf-copy">
      <div class="mf-brand"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" aria-hidden="true"><path d="M3 20v-1m6 1v-6m6 6V9m6 11V4"/></svg>Abastevo Mercado <span>Novo</span></div>
      <h2 id="market-heading">Onde a frota <span>mais cresce?</span></h2>
      <p><span class="mf-wide">Compare até cinco cidades e veja no mapa onde estão os veículos que interessam ao seu negócio.</span><span class="mf-short">Compare a frota de até 5 cidades no mapa.</span></p>
      <div class="mf-links"><a href="/mercado/pro/">Testar grátis ${arrow}</a><a href="/mercado/"><span class="mf-wide">Consultar a frota</span><span class="mf-short">Ver frota</span></a></div>
      <small><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" aria-hidden="true"><circle cx="12" cy="12" r="10"/><path d="m7.5 12 3 3 6-6"/></svg><span>10 análises grátis<span class="mf-wide"> por mês</span><span class="mf-short">/mês</span> · Sem cartão</span></small>
    </div>
    <div class="mf-explorer">
      <div class="mf-stage" hidden>
        ${relief()}
        <button type="button" class="mf-df" aria-label="Distrito Federal" tabindex="-1" hidden>DF</button>
        <span class="mf-tip" aria-hidden="true" hidden></span>
      </div>
      <div class="mf-panel">
        <div aria-live="polite" aria-atomic="true">
          <div class="mf-title"><svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.7" stroke-linejoin="round" stroke-linecap="round" fill="none" aria-hidden="true"><path d="M2 13l2-2 2-6h12l2 6 2 2v7h-3v-2H5v2H2zM4 11h16M6 14.5h2m8 0h2"/></svg><span>${esc(country.title)}</span></div>
          <div class="mf-total">
            <strong>${country.total}</strong>
            <span data-direction="${country.direction}"><b><svg viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.6" fill="none" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 12h18m-8-8 8 8-8 8"/></svg><span>${country.change}</span></b> em 12 meses</span>
          </div>
          <div class="mf-source">Senatran · ${esc(month)}</div>
        </div>
        <div class="mf-tools" hidden>
          <select aria-label="Brasil ou estado">${options.join('')}</select>
          <span class="mf-hint"><span class="mf-click" hidden><svg viewBox="0 0 24 24" width="21" height="21" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><path d="M5 2v17l4-4 4 7 3-2-4-7 6-1Z"/></svg>Clique em um estado</span><span class="mf-wide">Selecione um estado no mapa</span><span class="mf-short">Toque no mapa</span></span>
          <button type="button" hidden>Ver Brasil</button>
          <div class="mf-choice" aria-hidden="true" hidden>
            <svg viewBox="0 0 32 24" width="28" height="21"><rect width="32" height="24" rx="10" fill="#009739"/><path d="M2 12 16 3 30 12 16 21Z" fill="#ffdf00"/><circle cx="16" cy="12" r="5.6" fill="#012776"/><path d="M11 10Q16 9 21 14" fill="none" stroke="white"/></svg>
            <span>Brasil</span>
            <svg width="16" height="16" viewBox="0 0 16 16"><path d="m3 6 5 5 5-5" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"/></svg>
          </div>
        </div>
      </div>
    </div>
  </section>`;
}
