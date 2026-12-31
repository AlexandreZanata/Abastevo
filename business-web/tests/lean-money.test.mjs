import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { compile, root } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { baseValue } = await load('meters');

// The cases come from the Lean model (contracts/lean/Abastevo/Rules/MoneyMeter.lean). Never edit them by hand.
const file = path.join(root, '..', 'contracts', 'testdata', 'lean', 'money/meter-entry.json');
const { cases } = JSON.parse(fs.readFileSync(file, 'utf8'));

// A person types the number. The model reads one spelling of each number, so the spaces around it,
// the comma and the zeros in front are only removed here.
const plain = text => text.trim().replace(',', '.').replace(/^0+(?=\d)/, '');
const key = (kind, form, text, minutes) => [kind, form, plain(text), plain(minutes)].join('|');
const answers = new Map(cases
  .filter(c => c.in.modulus === null && c.in.text === plain(c.in.text) && c.in.minutes === plain(c.in.minutes))
  .map(c => [key(c.in.kind, c.in.form, c.in.text, c.in.minutes), c.out]));

test('money/meter-entry: the portal converts a typed reading exactly or refuses it', () => {
  let seen = 0;
  for (const { in: given } of cases) {
    const own = given.kind === 'ODOMETER' ? ['KM'] : ['HOURS', 'HM'];
    if (given.modulus !== null || !own.includes(given.form)) continue;
    // One field takes both forms of the hours: a colon there always means hours and minutes.
    if (given.form === 'HOURS' && given.text.includes(':')) continue;
    const minutes = given.minutes && given.minutes.padStart(2, '0');
    const typed = given.form === 'HM' ? given.text + ':' + minutes : given.text;
    const want = answers.get(key(given.kind, given.form, given.text, given.minutes));
    assert.notEqual(want, undefined, 'the model has no answer for ' + typed);
    let got = null;
    try { got = Number(baseValue(given.kind, typed)); } catch { /* refused */ }
    assert.equal(got, want, given.kind + ' ' + typed);
    seen++;
  }
  assert.ok(seen > 40, String(seen));
});
