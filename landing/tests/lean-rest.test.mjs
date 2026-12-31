// The cases of contracts/lean/Abastevo/Rules/RestRoad.lean against the road
// data that the pages are built from (B-BR-LH12-07).
import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { loadRoadData } from '../scripts/content/road-data.mjs';

const root = path.resolve(import.meta.dirname, '..');

const cases = (model) => {
  const file = JSON.parse(fs.readFileSync(path.join(root, '..', 'contracts', 'testdata', 'lean', `${model}.json`), 'utf8'));
  assert.equal(file.model, model);
  assert.ok(file.cases.length > 0);
  return file.cases;
};

test('B-BR-LH12-07: ANTT is a source of a state only with data of ANTT for it', (t) => {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-lean-tolls-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  fs.cpSync(path.join(root, 'tests', 'fixtures', 'roads'), dir, { recursive: true });
  const file = path.join(dir, 'tolls.json');
  const base = JSON.parse(fs.readFileSync(file, 'utf8'));
  const [official, mapped] = base.tolls;
  assert.deepEqual([official.price_source, mapped.price_source], ['ANTT', 'OSM']);
  for (const { in: tolls, out } of cases("rest/toll-sources")) {
    // One name for every operator: only the identifier says whose toll it is.
    fs.writeFileSync(file, JSON.stringify({ ...base, tolls: tolls.map(({ uf, operator, origin }, i) => ({
      ...(origin === 'price' ? official : mapped), id: `${origin === 'list' ? 'antt' : 'osm'}-${i + 1}`, uf, operator: 'Concessionária', operator_id: operator,
    })) }));
    const states = Object.fromEntries(loadRoadData(dir).states.map(({ uf, antt }) => [uf, antt]));
    assert.deepEqual(states, out, JSON.stringify(tolls));
  }
});
