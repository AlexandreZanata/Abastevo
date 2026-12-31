// Vector panels of the monthly fleet (B-BR-MREP-06). One relative scale for
// all cities. The exact counts are also in the table after the panels.
import { html, syllables } from './markup.mjs';
import { count, monthShort, vehicles } from './numbers.mjs';
import { place } from './wording.mjs';

// The space under the plot holds a count below the first point and the months.
const [WIDTH, HEIGHT, LEFT, RIGHT, TOP, BOTTOM] = [320, 132, 44, 312, 18, 96];

/** @param {number} low @param {number} high */
export function scale(low, high) {
  const span = high - low || 1;
  const rough = span / 3;
  const power = 10 ** Math.floor(Math.log10(rough));
  const step = [1, 2, 5, 10].map((n) => n * power).find((n) => n >= rough) ?? 10 * power;
  const first = Math.floor(low / step + 1e-9);
  const last = Math.max(first + 1, Math.ceil(high / step - 1e-9));
  const digits = Math.max(0, -Math.floor(Math.log10(step) + 1e-9));
  return Array.from({ length: last - first + 1 }, (_, i) => Number(((first + i) * step).toFixed(digits)));
}

/** @param {number} value */
const tick = (value) => (value > 0 ? '+' : value < 0 ? '\u2212' : '') + String(Math.abs(value)).replace('.', ',') + '%';
/** @param {number} value */
const at = (value) => String(Number(value.toFixed(1)));

/** @param {(number | null)[]} series */
const firstKnown = (series) => series.findIndex((n) => n !== null);

/**
 * @param {{ id: string, name: string, uf: string, series: (number | null)[] }[]} cities
 * @param {string[]} months
 */
export function panels(cities, months) {
  const relative = cities.map(({ series }) => {
    const start = series[firstKnown(series)];
    const known = series.filter((n) => n !== null).length;
    return start && known > 1 ? series.map((n) => (n === null ? null : (n / start - 1) * 100)) : null;
  });
  // A tenth of a point is the closest view, so noise never looks like a trend.
  const values = relative.flatMap((series) => series ?? []).filter((n) => n !== null);
  const [low, high] = [Math.min(0, ...values), Math.max(0, ...values)];
  const ticks = scale(low, high - low < 0.1 ? low + 0.1 : high);
  /** @param {number} i */
  const x = (i) => LEFT + 8 + ((RIGHT - LEFT - 16) * i) / (months.length - 1);
  /** @param {number} n */
  const y = (n) => BOTTOM - ((BOTTOM - TOP) * (n - ticks[0])) / (ticks[ticks.length - 1] - ticks[0]);

  return cities.map((city, c) => {
    const { series } = city;
    const missing = months.filter((_, i) => series[i] === null);
    const gap = missing.length ? html`<p class="gap">Sem dado: ${missing.map(monthShort).join(', ')}.</p>` : '';
    const points = relative[c];
    if (!points) {
      const reason = series[firstKnown(series)] === 0 ? 'O primeiro mês com dado tem frota zero e não permite escala percentual.' : 'Há menos de dois meses com dado.';
      return html`<figure class="panel"><figcaption>${syllables(place(city))}</figcaption><p class="gap">${reason} Veja as contagens na tabela.</p>${gap}</figure>`;
    }
    const first = firstKnown(series);
    const last = series.length - 1;
    let path = '';
    for (const [i, n] of points.entries()) {
      if (n !== null) path += `${i > 0 && points[i - 1] !== null ? 'L' : 'M'}${at(x(i))} ${at(y(n))}`;
    }
    const rising = (points[last] ?? 0) >= 0;
    const firstAnchor = first >= 8 ? 'end' : 'start';
    /** @param {number} i @param {boolean} above @param {string} anchor */
    const label = (i, above, anchor) => html`<text class="end" x="${at(x(i) + (anchor === 'start' ? -4 : 4))}" y="${at(y(points[i] ?? 0) + (above ? -8 : 16))}" text-anchor="${anchor}">${count(series[i] ?? 0)}</text>`;
    return html`<figure class="panel"><figcaption>${syllables(place(city))}</figcaption>
      <svg viewBox="0 0 ${WIDTH} ${HEIGHT}" role="img" aria-label="${`Frota de ${place(city)}: ${count(series[first] ?? 0)} ${vehicles(series[first] ?? 0)} em ${monthShort(months[first])} e ${count(series[last] ?? 0)} em ${monthShort(months[last])}. Contagens mensais na tabela.`}">
        ${ticks.map((n) => html`<path class="${n === 0 ? 'zero' : 'grid'}" d="M${LEFT} ${at(y(n))}H${RIGHT}"/><text x="${LEFT - 5}" y="${at(y(n) + 3.5)}" text-anchor="end">${tick(n)}</text>`)}
        ${[0, 3, 6, 9, 12].map((i) => html`<text x="${at(x(i))}" y="${HEIGHT - 4}" text-anchor="middle">${monthShort(months[i])}</text>`)}
        <path class="line" d="${path}"/>
        ${points.map((n, i) => (n === null ? '' : html`<circle class="${i === first || i === last ? 'tip' : 'dot'}" cx="${at(x(i))}" cy="${at(y(n))}" r="${i === first || i === last ? 4 : 2}"><title>${monthShort(months[i])}: ${count(series[i] ?? 0)} ${vehicles(series[i] ?? 0)}</title></circle>`))}
        ${label(first, !rising, firstAnchor)}${label(last, rising, 'end')}
      </svg>${gap}</figure>`;
  });
}
