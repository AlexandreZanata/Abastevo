// Pauta receives public aggregates, never individual driver or receipt data.
export interface City {
  id: string;
  name: string;
  uf: string;
  url: string;
  start: string;
  end: string;
  count: number;
  min_milli: number;
  max_milli: number;
  revision: string;
}

export interface Status {
  active: boolean;
  cancelling: boolean;
  can_manage: boolean;
  state: string;
  start: string;
  end: string;
  brand: string;
  cities: string[];
}

export interface Edition {
  city: City;
  liters: number;
  brand: string;
  article: string;
  radio: string;
  caption: string;
}

export function check(value: unknown): asserts value {
  if (!value) throw new Error('Unexpected Pauta response');
}

export function record(value: unknown): Record<string, unknown> {
  check(value && typeof value === 'object' && !Array.isArray(value));
  return value as Record<string, unknown>;
}

function positive(n: unknown, max: number): n is number {
  return typeof n === 'number' && Number.isSafeInteger(n) && n > 0 && n <= max;
}

function date(value: unknown): number {
  check(typeof value === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(value));
  const ms = Date.parse(value);
  check(Number.isFinite(ms) && new Date(ms).toISOString().slice(0, 10) === value);
  return ms;
}

export function parseCity(value: unknown): City {
  const { id, uf, name, url, revision, start, end, count, min_milli, max_milli } = record(value);
  check(typeof id === 'string' && /^\d{7}$/.test(id) && typeof uf === 'string' && /^[A-Z]{2}$/.test(uf));
  check(typeof name === 'string' && name.trim() && name.length <= 100 && !/[<>\p{C}]/u.test(name));
  check(typeof url === 'string' && url.length <= 134 &&
    /^https:\/\/abastevo\.com\.br\/precos\/gasolina-comum\/[a-z]{2}\/[a-z0-9-]+\/$/.test(url) &&
    url.split('/')[5] === uf.toLowerCase());
  check(typeof revision === 'string' && revision.length > 0 && revision.length <= 256);
  check(typeof start === 'string' && typeof end === 'string');
  const duration = date(end) - date(start);
  check(duration >= 0 && duration < 7 * 86400000);
  check(positive(count, 100000) && count >= 5 && positive(max_milli, 1000000) && positive(min_milli, max_milli));
  return { id, uf, name, url, start, end, count, min_milli, max_milli, revision };
}

export function parseCatalog(value: unknown) {
  const { sales, affiliates, amount_centavos, cities } = record(value);
  check(typeof sales === 'boolean' && typeof affiliates === 'boolean' && amount_centavos === 4990 && Array.isArray(cities));
  const list = cities.map(parseCity);
  check(new Set(list.map(c => c.id)).size === list.length);
  return { sales, affiliates, cities: list.sort((a, b) => a.name.localeCompare(b.name, 'pt-BR') || a.uf.localeCompare(b.uf)) };
}

export function parseStatus(value: unknown): Status {
  const { active, cancelling, can_manage, state, start, end, brand, cities } = record(value);
  check(typeof active === 'boolean' && typeof cancelling === 'boolean' && typeof can_manage === 'boolean');
  check(typeof state === 'string' && typeof start === 'string' && typeof end === 'string');
  check(!active || (Date.parse(start) < Date.parse(end) && Date.parse(end) > Date.now()));
  check(typeof brand === 'string' && (!brand || validBrand(brand)));
  const list = cities ?? [];
  check(Array.isArray(list) && list.length <= 2 && list.every(id => typeof id === 'string' && /^\d{7}$/.test(id)));
  return { active, cancelling, can_manage, state, start, end, brand, cities: list };
}

export function canCheckout(status: Status): boolean {
  // A cancellation can arrive before the first paid invoice. The billing
  // service may replace that checkout only once the term is known.
  return !status.active && (status.state === 'none' || status.state === 'pending' ||
    (status.state === 'cancelled' && Date.parse(status.start) < Date.parse(status.end)));
}

export function parseEdition(value: unknown, expected: City, volume: number, label: string): Edition {
  const { city, liters, brand, article, radio, caption } = record(value);
  const verified = parseCity(city);
  check(Object.entries(verified).every(([key, data]) => data === expected[key as keyof City]));
  check(brand === label && liters === volume);
  check(typeof article === 'string' && article.trim() && typeof radio === 'string' && radio.trim() &&
    typeof caption === 'string' && caption.trim());
  return { city: verified, liters, brand, article, radio, caption };
}

// Multiply milli-BRL first, then round each cost and the spread once,
// with half centavos rounded up as in the server-generated copy.
const reais = (milli: number) => 'R$ ' + Math.floor(milli / 1000) + ',' +
  String(milli % 1000).padStart(3, '0').replace(/0$/, '');
export const shortDate = (iso: string) => iso.split('-').reverse().join('/');

const money = (milli: number) => reais(Math.floor((milli + 5) / 10) * 10);

export function summary(city: City, volume: number) {
  check(positive(volume, 100) && volume >= 10);
  const low = city.min_milli;
  const high = city.max_milli;
  return {
    low: reais(low), high: reais(high), costLow: money(low * volume), costHigh: money(high * volume),
    spread: money((high - low) * volume),
    date: shortDate(city.start) + ' a ' + shortDate(city.end),
  };
}

export function stripeURL(value: unknown, mode: 'checkout' | 'portal'): string {
  check(typeof value === 'string');
  const link = new URL(value);
  const origin = mode === 'portal' ? 'https://billing.stripe.com' : 'https://buy.stripe.com';
  check(link.origin === origin && link.username === '' && link.password === '' && link.pathname.length > 1);
  return link.href;
}

export function referralCode(input: string): string {
  const code = input.trim();
  return /^[a-z0-9][a-z0-9-]{2,22}[a-z0-9]$/i.test(code) ? code.toUpperCase() : '';
}

export function validBrand(input: string) {
  return Array.from(input).length >= 2 && Array.from(input).length <= 40 &&
    /^[\p{L}0-9 &.,'()-]+$/u.test(input) && /[\p{L}0-9]/u.test(input) && input.trim() === input && !input.includes('  ');
}
