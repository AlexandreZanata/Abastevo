import assert from 'node:assert/strict';
import test from 'node:test';
import { analyze } from '../lib/analysis.mjs';
import { readComparison } from '../lib/contract.mjs';
import { cards } from '../lib/wording.mjs';
import { city, reply } from './fixture.mjs';

const text = (...rows) => cards(analyze(readComparison(reply(...rows))));
const three = (a, b, c) => text(
  city({ id: '5100001', name: 'Alfa', ...a }),
  city({ id: '1300002', name: 'Beta', uf: 'AM', ...b }),
  city({ id: '4100003', name: 'Alfa', uf: 'PR', ...c }),
);

test('names homonyms by UF and states the base', () => {
  const [largest, change, growth] = three({ total: 1100, base: 1000 }, { total: 500, base: 400 }, { total: 90, base: 80 });
  assert.deepEqual([largest.label, largest.cities, largest.value, largest.notes], ['Maior frota', 'Alfa (MT)', '1.100', ['600 a mais que Beta (AM).']]);
  assert.deepEqual([change.cities, change.value, change.notes], ['Alfa (MT) e Beta (AM)', '+100', ['Empate entre 2 cidades.']]);
  assert.deepEqual([growth.cities, growth.value, growth.notes], ['Beta (AM)', '+25,00%', ['Base de 400 veículos em outubro de 2025.']]);
});

test('says that every city fell instead of naming a winner of growth', () => {
  const [, change, growth] = three({ total: 990, base: 1000 }, { total: 4000, base: 5000 }, { total: 95, base: 100 });
  assert.match(change.label, /^Todas as cidades comparadas tiveram queda\. Menor queda/);
  assert.deepEqual([change.cities, change.value, change.notes], ['Alfa (PR)', '−5', ['Maior queda: Beta (AM), −1.000.']]);
  assert.deepEqual([growth.cities, growth.value, growth.notes], ['Alfa (MT)', '−1,00%', ['Maior queda: Beta (AM), −20,00%.']]);
  const equal = three({ total: 90, base: 100 }, { total: 90, base: 100 }, { total: 90, base: 100 });
  assert.deepEqual(equal.map((card) => [card.cities, card.notes]), Array(3).fill(['Todas as cidades', ['Empate entre 3 cidades.']]));
  const [, , partial] = three({ total: 90, base: 100 }, { total: 90, base: 100 }, { total: 90, base: 0 });
  assert.deepEqual([partial.cities, partial.notes[0]], ['Alfa (MT) e Beta (AM)', 'Empate entre 2 cidades.']);
});

test('points out a fall larger than the best increase', () => {
  const [, change] = three({ total: 1010, base: 1000 }, { total: 4000, base: 5000 }, { total: 100, base: 100 });
  assert.deepEqual(change.notes, ['De 1.000 para 1.010.', 'Queda em Beta (AM), −1.000.', 'A maior mudança em número de veículos foi a queda de Beta (AM).']);
});

test('counts the falls that would not fit and points to the table', () => {
  const fell = ['1300002', '2300003', '3100004'].map((id, i) => city({ id, name: `Queda ${i}`, uf: ['AM', 'CE', 'MG'][i], total: 90, base: 100 }));
  const [, change, growth] = text(city({ total: 120, base: 100 }), ...fell);
  assert.equal(change.notes[1], 'Queda em 3 das 4 cidades, com valores na tabela.');
  assert.equal(growth.notes[1], 'Queda em 3 das 4 cidades, com valores na tabela.');
});

test('explains cities without a usable base', () => {
  const [, change, growth] = three({ total: 40, base: 0 }, { total: 110, base: 100 }, { total: 50, base: null });
  assert.deepEqual(change.notes.at(-1), 'Sem base em outubro de 2025: Alfa (PR).');
  assert.deepEqual(growth.notes.slice(1), ['Base zero, sem percentual: Alfa (MT).', 'Sem base em outubro de 2025: Alfa (PR).']);
  const [, none] = three({ base: null }, { base: null }, { base: null });
  assert.deepEqual([none.cities, none.value, none.unit], ['Sem comparação possível', '—', '']);
});

test('reports stability as neither growth nor a fall', () => {
  const [, change, growth] = three({ total: 100, base: 100 }, { total: 90, base: 100 }, { total: 100, base: 100 });
  assert.match(change.label, /^Nenhuma cidade teve aumento/);
  assert.deepEqual([change.cities, change.value], ['Alfa (MT) e Alfa (PR)', '0']);
  assert.deepEqual(change.notes, ['Empate entre 2 cidades.', 'Queda em Beta (AM), −10.']);
  assert.deepEqual([growth.value, growth.notes[1]], ['0%', 'Queda em Beta (AM), −10,00%.']);
});

test('prints close rates with enough digits', () => {
  const [, , growth] = text(city({ total: 1051810, base: 1000000 }), city({ id: '1300002', name: 'Beta', uf: 'AM', total: 1051830, base: 1000000 }));
  assert.equal(growth.value, '+5,183%');
});
