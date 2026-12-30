import { ApiError } from './api.js';
import type { KpiValueItem, StockTankItem } from './intelligence.js';
import { isDataMode, isUuid, record } from './model.js';
import { scaledStock } from './stock.js';

function ensure(value: unknown): asserts value {
  if (!value) throw new ApiError('unavailable');
}
function valid(value: unknown): asserts value {
  if (!value) throw new ApiError('invalid');
}
function whole(text: string, zero = false) {
  valid(/^\d{1,9}$/.test(text.trim()));
  const value = Number(text);
  valid(zero || value > 0);
  return value;
}

// Read one consistent balance and the entire usage window, independent
// of the history page. All quantities are in thousandths of the tank unit.
export function supplySample(raw: Record<string, unknown>, tank: StockTankItem) {
  const v = record(raw.replenishment);
  ensure(isDataMode(raw.data_mode) && isUuid(v.tank_id) && v.tank_id === tank.id && tank.state === 'ACTIVE' &&
    v.product === tank.product && v.unit === tank.unit && typeof v.as_of === 'string' && Number.isFinite(Date.parse(v.as_of)) &&
    [v.days, v.dispenses, v.dispensed_milli, v.balance_milli, v.capacity_milli].every(Number.isSafeInteger));
  const days = Number(v.days), dispenses = Number(v.dispenses), consumed = Number(v.dispensed_milli);
  const capacity = Number(v.capacity_milli), balance = Number(v.balance_milli);
  ensure(days >= 1 && days <= 30 && capacity > 0 && capacity <= 1e9 && Math.abs(balance) <= 1e9 &&
    dispenses >= 0 && consumed >= dispenses && (dispenses === 0) === (consumed === 0));
  return { days, consumed, dispenses, balance, capacity, asOf: v.as_of };
}

type Basis = ReturnType<typeof supplySample>;
interface SupplyInput { reserve: string; lead: string; delay: string; daily?: string }
export function replenish(basis: Basis, input: SupplyInput) {
  const reserve = scaledStock(input.reserve, 3);
  const lead = whole(input.lead, true) + whole(input.delay || '0', true);
  valid(reserve <= basis.capacity);
  const manual = !!input.daily?.trim();
  const demand = manual ? scaledStock(input.daily!, 3) : basis.consumed;
  const period = manual ? 1 : basis.days;
  valid(!manual || demand > 0);
  const usable = Math.max(0, basis.balance - reserve);
  const daily = demand / period;
  const common = { manual, reserve, usable, daily, lead };
  if (!daily) return { ...common, orderAt: null, days: null, orderLevel: null, shortfall: null };
  // Round the reorder point up by at most one thousandth, only at output.
  const level = BigInt(reserve) + (BigInt(demand) * BigInt(lead) + BigInt(period - 1)) / BigInt(period);
  valid(level <= BigInt(Number.MAX_SAFE_INTEGER));
  const days = usable * period / demand;
  const due = new Date(Date.parse(basis.asOf) + Math.floor(Math.max(0, days - lead) * 86400000));
  return { ...common, orderAt: Number.isFinite(due.getTime()) ? due.toISOString() : null,
    days, orderLevel: Number(level), shortfall: Math.max(0, Number(level) - basis.balance) };
}

// The rate already includes operating expenses inside the observed odometer
// windows. The aggregate, fuel and maintenance totals are never added to it.
export function referenceRate(values: KpiValueItem[]) {
  const v = values.find(item => item.indicatorId === 'IND-009');
  if (!v || v.unit !== 'centavos/km' || v.status !== 'COMPUTED' || !v.approvedCount ||
      !/^\d{1,13}$/.test(v.displayValue) || Number(v.displayValue) > 1e12) return '';
  const cents = v.displayValue.padStart(3, '0');
  return cents.slice(0, -2) + ',' + cents.slice(-2);
}

interface Scenario { kind: string; rate: string; value: string; residual: string; rent: string; included?: string }
export interface Horizon { months: string; kmPerMonth: string }
export function ownership(term: Horizon, input: Scenario) {
  const months = BigInt(whole(term.months)), km = months * BigInt(whole(term.kmPerMonth));
  const rate = scaledStock(input.rate, 2);
  const included = input.kind === 'LEASE' && input.included?.trim() ? scaledStock(input.included, 2) : 0;
  valid(included <= rate);
  const operating = km * BigInt(rate - included);
  let loss = 0n, lease = 0n;
  if (input.kind === 'LEASE') {
    lease = months * BigInt(scaledStock(input.rent, 2));
  } else {
    valid(input.kind === 'KEEP' || input.kind === 'BUY');
    const value = scaledStock(input.value, 2), residual = scaledStock(input.residual, 2);
    valid(residual <= value);
    loss = BigInt(value - residual);
  }
  const total = operating + loss + lease;
  valid(total < 10n ** 19n);
  return { km, operating, loss, lease, total, ...(included ? { covered: km * BigInt(included) } : {}), monthly: (total + months / 2n) / months, perKm: (total + km / 2n) / km };
}
