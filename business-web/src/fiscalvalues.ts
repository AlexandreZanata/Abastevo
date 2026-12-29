import { ApiError } from './api.js';
import { record } from './model.js';
import { check, day } from './reviewqueue.js';

export const validCode = (v: unknown): v is string => typeof v === 'string' && /^[A-Z0-9][A-Z0-9_.-]{0,39}$/.test(v);
export function integer(v: unknown, limit = 1_000_000_000_000) {
  check(typeof v === 'number' && Number.isSafeInteger(v) && Math.abs(v) <= limit);
  return v;
}
export const monthPattern = /^20[0-9]{2}-(?:0[1-9]|1[0-2])$/;
// How many whole months a period has, both ends included. Zero is no valid period.
export function monthSpan(from: string, to: string): number {
  if (!monthPattern.test(from) || !monthPattern.test(to)) return 0;
  const months = (v: string) => Number(v.slice(0, 4)) * 12 + Number(v.slice(5)), span = months(to) - months(from) + 1;
  return span >= 1 && span <= 12 ? span : 0;
}

export function tally(v: unknown): number {
  check(typeof v === 'number' && Number.isSafeInteger(v) && v >= 0);
  return v;
}

export function signedCents(v: unknown): bigint {
  // A safe-integer count times the per-entry limit needs at most 28 digits.
  check(typeof v === 'string' && /^(?:0|-?[1-9][0-9]{0,27})$/.test(v));
  return BigInt(v);
}

// The declared day of a fact. Absent when it is the day of the record.
export function occurrence(r: Record<string, unknown>): string | undefined {
  if (!Object.hasOwn(r,'occurred_on')) return undefined;
  check(day(r.occurred_on) && r.occurred_on >= '2000-01-01');
  return r.occurred_on;
}
export function occurredInput(value = '') {
  if (value && !(day(value) && value >= '2000-01-01')) throw new ApiError('invalid');
  return value ? {occurred_on:value} : {};
}
export const keyCount = (value: unknown, fixed: number, ...optional: string[]) => {
  const r = record(value);
  return Object.keys(r).length === fixed + optional.filter(k => Object.hasOwn(r,k)).length;
};
