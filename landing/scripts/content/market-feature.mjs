// Build the homepage illustration from the same edition as the fleet pages.
export function marketFeature({ places, month }, arrow) {
  const { history, total, annual } = places.BR;
  const number = Intl.NumberFormat('pt-BR');
  const values = Object.values(history);
  const known = values.filter(v => v != null);
  const low = Math.min(...known);
  const range = Math.max(1, Math.max(...known) - low);
  const coords = values.map((n,i) => n == null ? null : [12 + Math.round(456 * i / Math.max(1, values.length - 1)), 136 - Math.round(113 * (n - low) / range)]);
  const line = coords.map((pt,i) => !pt ? '' : (coords[i-1] ? 'L' : 'M') + pt).join('');
  const bars = coords.map(pt => !pt ? '' : `<path d="M${pt}V152" stroke-width="13" stroke="#263f34"/>`).join('');
  const end = coords.at(-1);
  const growth = annual?.percent == null ? '' : `<span>${annual.delta > 0 ? '+' : ''}${annual.percent.toLocaleString('pt-BR', { maximumFractionDigits: 2 })}% em 12 meses</span>`;
  return `<section class="market-feature" aria-labelledby="market-heading">
    <div><div class="mf-brand"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" aria-hidden="true"><path d="M2 21h20M5 17v-4m7 4V9m7 8V5"/></svg>Abastevo Mercado <span>Novo</span></div>
      <h2 id="market-heading">Onde a frota mais cresce?</h2>
      <p>Compare até cinco cidades e veja no mapa onde estão os veículos que interessam ao seu negócio.</p>
      <div class="mf-links"><a href="/mercado/pro/">Testar grátis ${arrow}</a><a href="/mercado/">Consultar a frota</a></div>
      <small>10 análises grátis por mês · Sem cartão</small>
    </div>
    <figure><figcaption>Frota registrada no Brasil</figcaption>
      <div class="mf-total"><strong>${number.format(total)}</strong>${growth}</div>
      <svg class="mf-graphic" viewBox="0 0 480 156" aria-hidden="true" fill="none">
        <path d="M4 25H476M4 85H476M4 152H476" stroke="#44564c" stroke-dasharray="3 4"/>
        ${bars}<path d="${line}" stroke="#91efb7" stroke-width="3.5" stroke-linejoin="round"/>
        ${end ? `<circle cx="${end[0]}" cy="${end[1]}" r="12" fill="#91efb7" opacity=".2"/><circle cx="${end[0]}" cy="${end[1]}" r="5.5" fill="#91efb7"/>` : ''}
      </svg>
      <div class="mf-source"><span>Senatran</span><span>${month}</span></div>
    </figure>
  </section>`;
}
