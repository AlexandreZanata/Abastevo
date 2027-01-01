import assert from 'node:assert/strict';
import test from 'node:test';
import { compareRates, count, distinctDigits, list, monthName, percent, percentDigits, signedCount } from '../lib/numbers.mjs';

test('rounds halves away from zero without binary drift', () => {
  // 1.005% and 0.285% are below their exact value as binary floats.
  assert.equal(percent({ part: 1005, whole: 100000 }), '1,01%');
  assert.equal(percent({ part: 285, whole: 100000 }), '0,29%');
  assert.equal(percent({ part: -1005, whole: 100000 }), '−1,01%');
  assert.equal(percentDigits({ part: -1, whole: 800 }, 2), '-0.13');
  assert.equal(percentDigits({ part: 5590, whole: 107891 }, 6), '5.181155');
  assert.equal(percent({ part: 1, whole: 1 }, { digits: 0 }), '100%');
});

test('keeps zero, tiny and negative values apart', () => {
  assert.equal(percent({ part: 0, whole: 9 }, { signed: true }), '0%');
  assert.equal(percent({ part: 1, whole: 1000000 }, { signed: true }), '+<0,01%');
  assert.equal(percent({ part: -1, whole: 1000000 }), '−<0,01%');
  assert.equal(percentDigits({ part: -1, whole: 10 ** 9 }, 6), '0.000000');
  assert.equal(signedCount(-1234), '−1.234');
  assert.equal(signedCount(0), '0');
  assert.equal(count(1060617), '1.060.617');
  assert.equal(percent({ part: 123456, whole: 100 }), '123.456,00%');
});

test('compares rates beyond the precision of a float', () => {
  const a = { part: 2 ** 52, whole: 2 ** 53 - 1 };
  const b = { part: 2 ** 52 - 1, whole: 2 ** 53 - 3 };
  assert.equal(a.part / a.whole === b.part / b.whole, true);
  assert.notEqual(compareRates(a, b), 0);
  assert.equal(compareRates({ part: 1, whole: 3 }, { part: 2, whole: 6 }), 0);
  assert.equal(distinctDigits(a, b), null);
});

test('writes months and lists in Portuguese', () => {
  assert.equal(monthName('2026-03'), 'março de 2026');
  assert.equal(list(['A']), 'A');
  assert.equal(list(['A', 'B', 'C']), 'A, B e C');
});
