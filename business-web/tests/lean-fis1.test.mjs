import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import path from 'node:path';
import { compile, root } from './support.mjs';
const { load, cleanup } = compile();
process.on('exit', cleanup);
const { statementCandidates } = await load('fiscalcash');
const { endingSoon } = await load('fiscalclients');

// The cases come from the Lean model (contracts/lean/Abastevo/Rules/Fis1Panel.lean). Never edit them by hand.
const read = name => {
  const place = path.join(root, '..', 'contracts', 'testdata', 'lean', name + '.json');
  const file = JSON.parse(fs.readFileSync(place, 'utf8'));
  assert.equal(file.model, name);
  assert.ok(file.cases.length > 0);
  return file.cases;
};

test('fis1/panel-statement: a statement file is read whole and offers only equal rows', () => {
  for (const { in: given, out } of read("fis1/panel-statement")) {
    const flags = given.free ? [{}] : [{ matched: true }, { reversed: true }, { original: 'x' }, { kind: 'WRITE_OFF' }];
    for (const flag of flags) {
      const event = { kind: 'SETTLE', original: '', matched: false, reversed: false, direction: given.direction,
        amount: given.whole, whole: given.whole, ...flag };
      let got = null;
      try { got = statementCandidates(new TextEncoder().encode(given.file), event); }
      catch (e) { assert.equal(e.kind, 'invalid'); }
      assert.deepEqual(got, out, JSON.stringify(given).slice(0, 400));
    }
  }
});

test('fis1/panel-keys: the notice names each key that ends within fourteen days', () => {
  for (const { in: given, out } of read("fis1/panel-keys")) {
    const date = k => new Date(k.ends).toISOString();
    const clients = given.keys.map(k => ({ id: k.id, expires: date(k), fingerprint: 'private' }));
    const want = out.map(k => ({ id: k.id, expires: date(k) }));
    assert.deepEqual(endingSoon(clients, given.now), want, JSON.stringify(given));
  }
});
