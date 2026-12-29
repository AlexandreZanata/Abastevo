import type { Advances } from './advances.js';
import type { Budgets } from './budgets.js';
import type { Vehicle } from './consumption.js';
import type { Payables } from './payables.js';
import type { Reimbursements } from './reimbursements.js';
import { cents } from './expensereviews.js';
import { day } from './reviewqueue.js';

type Bill = Payables['state']['items'][number];
type Claim = Reimbursements['state']['items'][number];
type Advance = Advances['state']['items'][number];
type Line = Budgets['state']['lines'][number];

// Never count the same ID twice when a record moves between cursor pages.
function unique<T extends { id: string }>(items: T[]): T[] {
  return [...new Map(items.map(item => [item.id, item])).values()];
}
function group<T>(items: T[], key: (item: T) => string) {
  const index = new Map<string, T[]>();
  for (const item of items) {
    const id = key(item), bucket = index.get(id);
    if (bucket) bucket.push(item); else index.set(id, [item]);
  }
  return [...index.values()];
}
export function cashPlan(items: Bill[], today: string, through: string) {
  if (!day(today) || !day(through) || through < today) return null;
  const groups = Array.from({ length: 5 }, () => ({ bills: [] as Bill[], total: 0n }));
  for (const item of unique(items).sort((a, b) => a.due.localeCompare(b.due))) {
    if (item.left === '0') continue;
    const bucket = groups[!item.due ? 4 : item.due < today ? 0 : item.due === today ? 1 : item.due <= through ? 2 : 3];
    bucket.bills.push(item);
    bucket.total += BigInt(item.left);
  }
  return { groups, needed: groups[0].total + groups[1].total + groups[2].total };
}
export function repeated(items: Bill[]) {
  return group(unique(items).filter(b => b.document.trim() && b.state !== 'CANCELLED'),
    b => JSON.stringify([b.supplierId, b.document.trim()])).filter(bills => bills.length > 1);
}
export function settlements(items: Claim[]) {
  return group(unique(items).filter(x => x.left !== '0'), x => x.employeeId)
    .map(items => ({ items: items.sort((a, b) => a.day.localeCompare(b.day)),
      total: items.reduce((sum, item) => sum + BigInt(item.left), 0n) }))
    .sort((a, b) => a.total === b.total ? 0 : a.total > b.total ? -1 : 1);
}
export function aging(items: Advance[], today: string, days: number) {
  if (!day(today) || !Number.isInteger(days) || days < 1 || days > 36500) return null;
  return unique(items).filter(x => x.open !== '0')
    .map(item => ({ item, days: (Date.parse(today) - Date.parse(item.day)) / 86400000 }))
    .filter(row => row.days >= days).sort((a, b) => b.days - a.days);
}
export function pressure(lines: Line[]) {
  return unique(lines).map(line => ({ line, after: BigInt(line.available) - BigInt(line.pending) }))
    .filter(x => x.after < 0n).sort((a, b) => a.after === b.after ? 0 : a.after < b.after ? -1 : 1);
}
export function simulate(lines: Line[], selected: Set<string>, amount: string) {
  const value = cents(amount);
  if (!value || value === '0' || !selected.size) return null;
  const rows = unique(lines).filter(line => selected.has(line.id));
  if (rows.length !== selected.size) return null;
  return rows.map(line => {
    const after = BigInt(line.available) - BigInt(value);
    return { line, after, withPending: after - BigInt(line.pending) };
  });
}

export function benchmarks(vehicles: Vehicle[]) {
  const members = unique(vehicles).flatMap(vehicle => vehicle.totals.filter(t => t.spans > 0)
    .map(figure => ({ vehicle, figure })));
  return group(members, ({ figure: v }) => JSON.stringify([v.product, v.basis, v.imported]))
    .map(members => ({
      members,
      usage: members.reduce((s, x) => s + BigInt(x.figure.usage), 0n),
      quantity: members.reduce((s, x) => s + BigInt(x.figure.quantity), 0n),
      cost: members.reduce((s, x) => s + BigInt(x.figure.cost), 0n),
    }));
}
export function missingData(vehicles: Vehicle[]) {
  return unique(vehicles).map(vehicle => ({ vehicle, incomplete: vehicle.totals.reduce((n, f) => n + f.insufficient, 0) }))
    .filter(({ vehicle: { waiting }, incomplete }) => incomplete > 0 || waiting.fuelings > 0 || waiting.reason || waiting.since);
}
