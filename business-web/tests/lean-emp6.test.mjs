import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { compile, root, uuid } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { guess, interpret, parseSheet } = await load('sheet');

// The cases come from the Lean model (contracts/lean/Abastevo/Rules/Emp6Sheet.lean). Never edit them by hand.
const cases = model => {
  const file = JSON.parse(fs.readFileSync(path.join(root, '..', 'contracts', 'testdata', 'lean', model + '.json'),
    'utf8'));
  assert.equal(file.model, model);
  assert.ok(file.cases.length > 0);
  return file.cases;
};
const units = [{ id: uuid(10), name: 'Matriz', code: 'M1' }];
const UNIT = { '': '', KNOWN: 'Matriz', UNKNOWN: 'Norte' };
const text = (value, bytes) => value.padEnd(bytes, 'x').slice(0, bytes);

// Every sentence that a member may read, by its code in the model.
const SENTENCES = [
  [/^falta nome( do veículo)?$/, 'NAME'], [/^falta categoria$/, 'CATEGORY'],
  [/^unidade “Norte” não encontrada$/, 'UNIT'],
  [/^tipo “.+” não reconhecido$/, 'KIND'], [/^uso medido em “.+” não reconhecido$/, 'BASIS'],
  [/^falta o número de frota/, 'IDENTIFIER'], [/^placa precisa de sete letras ou números$/, 'PLATE'],
  [/^combustível “.+” não reconhecido$/, 'PRODUCT'], [/^informe o combustível e o tanque juntos$/, 'PAIR'],
  [/^tanque “.+” não é uma quantidade$/, 'CAPACITY'], [/^leitura “.+” não reconhecida$/, 'READING'],
  [/^nome longo demais$/, 'NAME_LONG'], [/^matrícula longa demais$/, 'REGISTRATION_LONG'],
  [/^cargo longo demais$/, 'JOB_LONG'],
  [/^e-mail incompleto$/, 'EMAIL'],
];
const AGAIN = { frota: 'NUMBER', placa: 'PLATE', série: 'SERIAL', matrícula: 'REGISTRATION' };
const code = sentence => {
  const twice = /^(\S+) repetida na linha (\d+)$/.exec(sentence);
  // The titles are line 1, so the first row of the model is line 2 of the sheet.
  if (twice) return AGAIN[twice[1]] + ' AGAIN ' + (Number(twice[2]) - 2);
  return SENTENCES.find(([pattern]) => pattern.test(sentence))?.[1] ?? sentence;
};

function replay(model, kind, header, cells) {
  for (const { in: given, out } of cases(model)) {
    const lines = given.rows.map(row => cells(row).map(cell => '"' + cell + '"').join(';'));
    const sheet = parseSheet([header, ...lines].join('\n'));
    const rows = interpret(kind, sheet, guess(kind, sheet.header, given.pilot), units, '', given.pilot);
    const problems = rows.map(row => row.problem ? row.problem.split('; ').map(code) : []);
    assert.deepEqual(problems, out, JSON.stringify(given));
    // Only a row with a body is sent, so a row with a problem never has one.
    assert.deepEqual(rows.map(row => row.body !== null), out.map(row => row.length === 0), JSON.stringify(given));
  }
}

test('emp6/sheet-vehicles: a vehicle row is applied only when nothing in it needs a correction', () => {
  const kinds = { '': '', VEHICLE: 'Caminhão', MACHINE: 'Trator', IMPLEMENT: 'Carreta', UNKNOWN: 'Avião' };
  const bases = { '': '', DISTANCE: 'km', HOURS: 'Horas', UNKNOWN: 'milhas' };
  const products = { '': '', KNOWN: 'Diesel S10', UNKNOWN: 'querosene' };
  const tanks = { '': '', LITRES: '1.200', ZERO: '0', WORDS: 'cheio' };
  const readings = { '': '', NUMBER: '125.300,5', WORDS: 'dez' };
  const plate = given => given === null ? '' : given.good ? 'abc-' + String(given.number).padStart(4, '0') :
    'AB' + given.number;
  replay("emp6/sheet-vehicles", 'VEHICLES',
    'nome;categoria;frota;placa;série;tipo;medido em;unidade;combustível;tanque;hodômetro',
    row => [row.name ? 'Caminhão 01' : '', row.category ? 'Pesados' : '', row.number === null ? '' :
      'F-' + row.number, plate(row.plate),
      row.serial === null ? '' : 'S' + row.serial, kinds[row.kind], bases[row.basis], UNIT[row.unit],
        products[row.product],
      tanks[row.capacity], readings[row.reading]]);
});

test('emp6/sheet-employees: an employee row is applied only when nothing in it needs a correction', () => {
  const emails = { '': '', COMPLETE: 'pessoa@example.invalid', INCOMPLETE: 'pessoa' };
  // A row without any cell is not a row of the sheet, so every row has a telephone, which is never judged.
  replay("emp6/sheet-employees", 'EMPLOYEES', 'nome;matrícula;cargo;unidade;e-mail;telefone',
    row => [text('Pessoa', row.name), row.registration === null ? '' :
      text(String(row.registration.number), row.registration.bytes),
      text('Cargo', row.job), UNIT[row.unit], emails[row.email], '1']);
});
