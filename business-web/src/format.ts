// Shared pt-BR display and input conversions. Server codes and integer units
// (centavos, milli, e7 degrees, bytes) are never shown raw; invalid values
// fall back to fixed copy instead of being echoed.
const DATE_TIME = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'short' });
const MOMENT = new Intl.DateTimeFormat('pt-BR', { dateStyle: 'short', timeStyle: 'medium' });
const INTEGER = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 0 });
const DECIMAL = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 1 });
const CONSUMPTION = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 2 });
const RATIO = new Intl.NumberFormat('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 });
const QUANTITY = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 3 });
const MONEY = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL' });
const PRICE = new Intl.NumberFormat('pt-BR', { style: 'currency', currency: 'BRL', minimumFractionDigits: 3, maximumFractionDigits: 3 });

export const PRODUCTS: Record<string, string> = {
  DIESEL_S10: 'Diesel S10', DIESEL_S500: 'Diesel S500', GASOLINE_REGULAR: 'Gasolina comum', GASOLINE_ADDITIVED: 'Gasolina aditivada',
  GASOLINE_PREMIUM_GRADE: 'Gasolina Podium', ETHANOL: 'Etanol', CNG: 'GNV', ELECTRICITY: 'Energia elétrica',
  ELECTRIC_AC: 'Energia elétrica (AC)', ELECTRIC_DC: 'Energia elétrica (DC)', ARLA_32: 'ARLA 32',
};
const UNITS: Record<string, string> = { L: 'L', M3: 'm³', KWH: 'kWh', UN: 'un.', KG: 'kg', M: 'm' };

function finite(value: unknown): number | null {
  const n = typeof value === 'bigint' ? Number(value) : typeof value === 'string' && value.trim() !== '' ? Number(value) : typeof value === 'number' ? value : NaN;
  return Number.isFinite(n) ? n : null;
}
export function dateTime(value: string, fallback = 'não informada'): string {
  if (!value) return fallback;
  const at = new Date(value);
  return Number.isFinite(at.getTime()) ? DATE_TIME.format(at) : fallback;
}
// Track points and their timeline keep seconds; every other date uses dateTime.
export function moment(value: string, fallback = 'não informado'): string {
  if (!value) return fallback;
  const at = new Date(value);
  return Number.isFinite(at.getTime()) ? MOMENT.format(at) : fallback;
}
export function duration(seconds: unknown): string {
  const n = finite(seconds);
  if (n === null || n < 0) return '—';
  if (n < 60) return `${INTEGER.format(n)} s`;
  if (n < 3600) return `${INTEGER.format(Math.floor(n / 60))} min`;
  const minutes = Math.floor(n / 60) % 60;
  return `${INTEGER.format(Math.floor(n / 3600))} h${minutes ? ` ${minutes} min` : ''}`;
}
export function distance(metres: unknown): string {
  const n = finite(metres);
  if (n === null || n < 0) return '—';
  return n < 1000 ? `${INTEGER.format(n)} m` : `${DECIMAL.format(n / 1000)} km`;
}
export function speed(cmPerSecond: unknown): string { const n = finite(cmPerSecond); return n === null ? 'não informada' : `${DECIMAL.format(n * 0.036)} km/h`; }
export function count(value: unknown): string { const n = finite(value); return n === null ? '—' : INTEGER.format(n); }
export const counted = (n: number, one: string, many: string): string => `${count(n)} ${n === 1 ? one : many}`;
// The API encodes monetary totals as decimal strings. Splitting cents
// before formatting also preserves amounts above Number.MAX_SAFE_INTEGER.
export function money(centavos: unknown): string {
  if (typeof centavos === 'number' && !Number.isSafeInteger(centavos)) return '—';
  if (!['string', 'number', 'bigint'].includes(typeof centavos)) return '—';
  const value = String(centavos);
  if (!/^-?\d{1,19}$/.test(value)) return '—';
  return exactMoney(BigInt(value));
}
// Already validated report sums can exceed the per-record digit limit.
export function exactMoney(cents: bigint): string {
  const whole = cents / 100n;
  const fraction = String((cents < 0n ? -cents : cents) % 100n).padStart(2, '0');
  return MONEY.formatToParts(whole === 0n && cents < 0n ? -0 : whole)
    .map(part => part.type === 'fraction' ? fraction : part.value).join('');
}
export function pricePerUnit(milliBrl: unknown, unit = 'L'): string { const n = finite(milliBrl); return n === null ? '—' : `${PRICE.format(n / 1000)}/${UNITS[unit] ?? 'unidade'}`; }
export function quantity(milli: unknown, unit = 'L'): string { const n = finite(milli); return n === null ? '—' : `${QUANTITY.format(n / 1000)} ${UNITS[unit] ?? 'unidades'}`; }
export function product(code: string): string { return PRODUCTS[code] ?? 'Produto não identificado'; }
// Usage in metres or seconds over litres, from exact sums. The company chooses
// how the distance figure is written (BR-ORG-039).
export const consumptionRate = (usage: number, milli: number, hours: boolean, per100 = false): string =>
  hours ? `${RATIO.format(milli * 3.6 / usage)} L/h` : per100 ? `${RATIO.format(milli * 100 / usage)} L/100 km` : `${RATIO.format(usage / milli)} km/L`;
export function bytes(value: unknown): string {
  const n = finite(value);
  if (n === null || n < 0) return '—';
  const units = ['bytes', 'KB', 'MB', 'GB', 'TB'];
  let size = n, index = 0;
  while (size >= 1024 && index < units.length - 1) { size /= 1024; index++; }
  return `${index === 0 ? INTEGER.format(size) : DECIMAL.format(size)} ${units[index]}`;
}
// KPI display values are integer strings in the indicator's own unit.
export function kpiValue(display: string, unit: string): string {
  const n = finite(display);
  if (n === null) return 'Valor indisponível';
  switch (unit) {
    case 'centavos': return money(display);
    case 'centavos/km': return `${money(display)}/km`;
    case 'centavos/h': return `${money(display)}/h`;
    case 'mL': case 'milli': return quantity(n, 'L');
    case 'milli_m3': return quantity(n, 'M3');
    case 'Wh': return quantity(n, 'KWH');
    case 'm': return `${DECIMAL.format(n / 1000)} km`;
    case 's': return `${DECIMAL.format(n / 3600)} h`;
    case '%': return `${DECIMAL.format(n)}%`;
    case 'ratio': return `${DECIMAL.format(n * 100)}%`;
    case 'count': return INTEGER.format(n);
    case 'km/L': case 'L/h': return `${CONSUMPTION.format(n)} ${unit}`;
    case 'L/100km': return `${CONSUMPTION.format(n)} L/100 km`;
  }
  return DECIMAL.format(n);
}
// Form inputs use human units; commands carry the server's integer units.
// An empty or non-numeric field yields NaN, which callers refuse locally.
function scaled(value: string, factor: number): number {
  const text = value.trim();
  if (text === '') return NaN;
  const n = Number(text);
  return Number.isFinite(n) ? Math.round(n * factor) : NaN;
}
export const degreesToE7 = (value: string): number => scaled(value, 1e7);
export const toMilli = (value: string): number => scaled(value, 1000);
export const toCentavos = (value: string): number => scaled(value, 100);
// A datetime-local value is read in the browser's zone and sent as RFC 3339.
export function instant(local: string): string {
  if (!local) return '';
  const at = new Date(local);
  return Number.isFinite(at.getTime()) ? at.toISOString() : '';
}
export const AVAILABILITY: Record<string, string> = { AVAILABLE: 'Disponível', RESERVED: 'Reservado', IN_USE: 'Em uso', IN_MAINTENANCE: 'Em manutenção', BLOCKED: 'Bloqueado', UNAVAILABLE: 'Indisponível' };

// The states of a work order, with the words of every panel that shows one.
export const ORDER_STATES = { DRAFT: 'Rascunho', REQUESTED: 'Solicitada', QUOTED: 'Orçada', APPROVED: 'Aprovada', SCHEDULED: 'Agendada',
  IN_EXECUTION: 'Em execução', COMPLETED: 'Concluída', CLOSED: 'Fechada', REJECTED: 'Recusada', CANCELLED: 'Cancelada' };
