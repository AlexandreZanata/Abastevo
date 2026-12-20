// Free simulations keep amounts in centavos and efficiency in hundredths.
export const fuels = {
  gasolina: 'Gasolina', etanol: 'Etanol', diesel: 'Diesel', eletrico: 'Elétrico',
} as const;
export type Fuel = keyof typeof fuels;
export type Vehicle = { name: string; fuel: Fuel; price: number; efficiency: number };
export type Comparison = { km: number; years: number; a: Vehicle; b: Vehicle };
export type Proposal = {
  id: string; url: string; brand: string; comparison: Comparison; created_at: string; expires_at: string;
};
export type Status = {
  state: string; active: boolean; can_manage: boolean; cancelling: boolean; start: string; end: string;
  brand: string; proposals: Proposal[];
};
export function check(value: unknown): asserts value {
  if (!value) throw new Error('Invalid comparison or service response');
}
export function object(value: unknown): Record<string, unknown> {
  check(value && typeof value === 'object' && !Array.isArray(value));
  return value as Record<string, unknown>;
}
export function validName(raw: unknown, brand: boolean): raw is string {
  if (typeof raw !== 'string' || raw.trim() !== raw || raw.includes('  ')) return false;
  const length = Array.from(raw).length;
  return length >= (brand ? 2 : 1) && length <= (brand ? 50 : 60) && /[\p{L}0-9]/u.test(raw) &&
    (brand ? /^[\p{L}0-9 &.,'()-]+$/u : /^[\p{L}0-9 &.,'()+/:-]+$/u).test(raw);
}
function integer(value: unknown, max: number): number {
  check(typeof value === 'number' && Number.isSafeInteger(value) && value > 0 && value <= max);
  return value;
}
export function parseAmount(value: string, max: number): number {
  const match = /^([0-9]{1,3})(?:[,.]([0-9]{1,2}))?$/.exec(value.trim());
  check(match);
  return integer(Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0')), max);
}
function vehicle(input: unknown): Vehicle {
  const { name, fuel, efficiency, price } = object(input);
  check(validName(name, false) && typeof fuel === 'string' && Object.hasOwn(fuels, fuel));
  return { name, fuel: fuel as Fuel, price: integer(price, 9999), efficiency: integer(efficiency, 30000) };
}
export function parseComparison(input: unknown): Comparison {
  const { km, years, a, b } = object(input);
  return { km: integer(km, 30000), years: integer(years, 10), a: vehicle(a), b: vehicle(b) };
}
export function cost(v: Vehicle, km: number, months: number) {
  const amount = integer(km, 30000) * integer(months, 120) * integer(v.price, 9999) * 100;
  const divisor = integer(v.efficiency, 30000);
  // Largest numerator is < 8e12. Round once after multiplying by the full period.
  return Math.floor((2 * amount + divisor) / (2 * divisor));
}
export function report(c: Comparison, months: number) {
  const a = cost(c.a, c.km, months);
  const b = cost(c.b, c.km, months);
  return { a, b, gap: Math.abs(a - b), lower: a === b ? null : a < b ? 'a' as const : 'b' as const };
}
const decimals = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
export const money = (cents: number) => 'R$ ' + decimals.format(cents / 100);
export const decimal = (hundredths: number) => (hundredths / 100).toFixed(2).replace('.', ',');
export const unit = (fuel: Fuel) => fuel === 'eletrico' ? 'kWh' : 'L';
export const yearLabel = (n: number) => n === 1 ? '1 ano' : n + ' anos';
export const kmLabel = (n: number) => n.toLocaleString('pt-BR') + ' km/mês';
export const date = (iso: string) => new Date(iso).toLocaleDateString('pt-BR', { timeZone: 'America/Sao_Paulo' });
export const until = (iso: string) => new Date(iso).toLocaleString('pt-BR', {
  timeZone: 'America/Sao_Paulo', dateStyle: 'short', timeStyle: 'short',
}) + ' (Brasília)';
export const basis = (v: Vehicle) => fuels[v.fuel] + ' · ' + decimal(v.efficiency) + ' km/' + unit(v.fuel) +
  ' · ' + money(v.price) + '/' + unit(v.fuel);
export function summary(c: Comparison) {
  const rows = [kmLabel(c.km)];
  for (const key of ['a', 'b'] as const) {
    const v = c[key];
    rows.push(key.toUpperCase() + ' · ' + v.name, basis(v),
      money(cost(v, c.km, 1)) + '/mês · ' + money(cost(v, c.km, 12)) + '/ano');
  }
  const r = report(c, 12 * c.years);
  rows.push('Em ' + yearLabel(c.years) + ' · A ' + money(r.a) + ' · B ' + money(r.b),
    r.lower ? 'Menor gasto estimado de energia no veículo ' + r.lower.toUpperCase() + ' por ' + money(r.gap) + '.' :
      'Mesmo gasto estimado no período.',
    'Somente combustível ou eletricidade, com preços e consumo informados. Outros custos não incluídos.');
  return rows.join('\n');
}
export function validID(value: unknown): value is string {
  return typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(value);
}
export function parseProposal(raw: unknown): Proposal {
  const { id, url, comparison, brand, created_at, expires_at } = object(raw);
  check(validID(id) && typeof url === 'string' && url === 'https://abastevo.com.br/revendas/?p=' + id);
  check(validName(brand, true) && typeof created_at === 'string' && typeof expires_at === 'string');
  check(Date.parse(created_at) < Date.parse(expires_at));
  return { id, url, comparison: parseComparison(comparison), brand, created_at, expires_at };
}
export function parseStatus(input: unknown): Status {
  const { state, active, can_manage, cancelling, start, end, brand, proposals } = object(input);
  check(typeof state === 'string' && typeof active === 'boolean' && typeof can_manage === 'boolean');
  check(typeof start === 'string' && typeof end === 'string' && typeof cancelling === 'boolean');
  check(!active || (Date.parse(start) < Date.parse(end) && Date.parse(end) > Date.now()));
  check(brand === '' || validName(brand, true));
  const list = proposals ?? [];
  check(Array.isArray(list) && list.length <= 30);
  return { state, active, can_manage, cancelling, start, end, brand, proposals: list.map(parseProposal) };
}
export function canBuy(s: Status) {
  return !s.active && (s.state === 'none' || s.state === 'pending' ||
    (s.state === 'cancelled' && Date.parse(s.start) < Date.parse(s.end)));
}
export function stripeURL(raw: unknown, action: 'portal' | 'checkout') {
  check(typeof raw === 'string');
  const url = new URL(raw);
  check(url.href === raw && !url.username && !url.password && !url.hash);
  if (action === 'portal') {
    check(url.origin === 'https://billing.stripe.com' && /^\/p\/login\/[a-zA-Z0-9_]+$/.test(url.pathname) && !url.search);
  } else {
    check(url.origin === 'https://buy.stripe.com' && /^\/[a-zA-Z0-9_]+$/.test(url.pathname));
    const prefix = '?client_reference_id=revendas_';
    check(url.search.startsWith(prefix) && validID(url.search.slice(prefix.length)));
  }
  return url.href;
}
