// Escapes every interpolated value unless it is already markup.

export class Markup {
  /** @param {string} text */
  constructor(text) { this.text = text; }
  toString() { return this.text; }
}

/** @param {string} text */
export const raw = (text) => new Markup(text);

/** @type {Record<string, string>} */
const ENTITIES = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' };

/** @param {unknown} value @returns {string} */
function render(value) {
  if (value instanceof Markup) return value.text;
  if (Array.isArray(value)) return value.map(render).join('');
  if (value === null || value === undefined || value === false) return '';
  return String(value).replace(/[&<>"']/g, (c) => ENTITIES[c]);
}

/** @param {TemplateStringsArray} strings @param {...unknown} values */
export const html = (strings, ...values) =>
  raw(strings.reduce((out, part, i) => out + part + (i < values.length ? render(values[i]) : ''), ''));

/**
 * A very long word of a city name may continue on the next line between two
 * syllables, the ones nearest its middle: a phone would otherwise leave the
 * last letter alone. @param {string} name
 */
export const syllables = (name) => name.split(/(\p{L}{12,})/u).map((part, i) => {
  if (i % 2 === 0) return part;
  const letters = [...part];
  const vowel = (/** @type {number} */ at) => /[aeiou]/i.test((letters[at] ?? '').normalize('NFD'));
  const cuts = letters.flatMap((_, at) => (at > 2 && at < letters.length - 2 && vowel(at - 1) && !vowel(at) && vowel(at + 1) ? [at] : []));
  const cut = cuts.sort((a, b) => Math.abs(a - letters.length / 2) - Math.abs(b - letters.length / 2))[0];
  return cut === undefined ? part : html`${letters.slice(0, cut).join('')}${raw('<wbr>')}${letters.slice(cut).join('')}`;
});
