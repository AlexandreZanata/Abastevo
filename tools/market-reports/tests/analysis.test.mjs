import assert from 'node:assert/strict';
import test from 'node:test';
import { analyze } from '../lib/analysis.mjs';
import { readComparison } from '../lib/contract.mjs';
import { city, pair, reply } from './fixture.mjs';

const study = (...rows) => analyze(readComparison(reply(...rows)));
const names = (list) => list.map((c) => c.name);
const three = (a, b, c) => study(
  city({ id: '5100001', name: 'Alfa', ...a }),
  city({ id: '1300002', name: 'Beta', uf: 'AM', ...b }),
  city({ id: '4100003', name: 'Gama', uf: 'PR', ...c }),
);

test('answers the three questions with different cities', () => {
  const { largest, change, growth } = analyze(readComparison(pair())).highlights;
  assert.deepEqual([names(largest.winners), largest.value], [['Beta'], 5000]);
  assert.deepEqual([names(change.winners), change.value, change.state], [['Beta'], 200, 'up']);
  assert.deepEqual([names(growth.winners), growth.state], [['Alfa'], 'up']);
  assert.deepEqual(growth.value, { part: 100, whole: 900 });
});

test('names every tied city, comparing rates as exact fractions', () => {
  const { largest, change, growth } = three(
    { total: 1100, base: 1000 }, { total: 1100, base: 1000 }, { total: 330, base: 300 }).highlights;
  assert.deepEqual(names(largest.winners), ['Alfa', 'Beta']);
  assert.deepEqual(names(change.winners), ['Alfa', 'Beta']);
  assert.deepEqual(names(growth.winners), ['Alfa', 'Beta', 'Gama']);
});

test('separates rates that two decimals would print alike', () => {
  const { growth } = study(
    city({ total: 1051810, base: 1000000 }),
    city({ id: '1300002', name: 'Beta', uf: 'AM', total: 1051830, base: 1000000 })).highlights;
  assert.deepEqual(names(growth.winners), ['Beta']);
  assert.equal(growth.digits, 3);
});

test('reports a fall in every city as a fall', () => {
  const { change, growth } = three(
    { total: 990, base: 1000 }, { total: 4000, base: 5000 }, { total: 95, base: 100 }).highlights;
  assert.equal(change.state, 'down');
  assert.deepEqual([names(change.winners), change.value], [['Gama'], -5]);
  assert.deepEqual([names(change.worst), change.worstValue], [['Beta'], -1000]);
  assert.deepEqual([growth.state, names(growth.winners), names(growth.worst)], ['down', ['Alfa'], ['Beta']]);
});

test('keeps falls visible when another city grew', () => {
  const { change } = three({ total: 1010, base: 1000 }, { total: 4000, base: 5000 }, { total: 100, base: 100 }).highlights;
  assert.equal(change.state, 'up');
  assert.deepEqual(names(change.falls), ['Beta']);
  assert.equal(change.fallIsLargest, true);
});

test('separates no growth, zero base and absent base', () => {
  const flat = three({ total: 100, base: 100 }, { total: 90, base: 100 }, { total: 50, base: null }).highlights;
  assert.deepEqual([flat.change.state, names(flat.change.winners), names(flat.change.excluded)], ['flat', ['Alfa'], ['Gama']]);

  const zero = three({ total: 40, base: 0 }, { total: 110, base: 100 }, { total: 50, base: null });
  assert.deepEqual(names(zero.highlights.change.winners), ['Alfa']);
  assert.deepEqual(names(zero.highlights.growth.winners), ['Beta']);
  assert.deepEqual(names(zero.highlights.growth.excluded), ['Alfa', 'Gama']);
  assert.deepEqual(zero.cities.map((c) => c.annual.status), ['base_zero', 'calculada', 'base_ausente']);
  assert.deepEqual(zero.cities.map((c) => c.annual.delta), [40, 10, null]);

  const none = three({ base: null }, { base: null }, { base: null }).highlights;
  assert.deepEqual([none.change.state, none.growth.state, none.change.value], ['none', 'none', null]);
});
