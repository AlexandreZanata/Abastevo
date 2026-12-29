import { check } from './reviewqueue.js';

export const validCode = (v: unknown): v is string => typeof v === 'string' && /^[A-Z0-9][A-Z0-9_.-]{0,39}$/.test(v);
export function integer(v: unknown, limit = 1_000_000_000_000) {
  check(typeof v === 'number' && Number.isSafeInteger(v) && Math.abs(v) <= limit);
  return v;
}
export const monthPattern = /^20[0-9]{2}-(?:0[1-9]|1[0-2])$/;

export function tally(v: unknown): number {
  check(typeof v === 'number' && Number.isSafeInteger(v) && v >= 0);
  return v;
}

export function signedCents(v: unknown): bigint {
  // A safe-integer count times the per-entry limit needs at most 28 digits.
  check(typeof v === 'string' && /^(?:0|-?[1-9][0-9]{0,27})$/.test(v));
  return BigInt(v);
}
