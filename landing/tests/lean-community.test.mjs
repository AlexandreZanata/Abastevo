/** Replays the cases of contracts/lean (CommunityRevendas) against the code of the free comparison. */
import test from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { pathToFileURL } from 'node:url';

// The page loads this module as the project compiler writes it.
const root = path.resolve(import.meta.dirname, '..');
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-lean-'));
test.after(() => fs.rmSync(dir, { recursive: true, force: true }));
const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc',
  ['--project', path.join(root, 'tsconfig.json'), '--outDir', dir], { cwd: root, stdio: 'pipe' });
fs.writeFileSync(path.join(dir, 'package.json'), '{"type":"module"}');
const { cost, parseComparison, report, validName } =
  await import(pathToFileURL(path.join(dir, 'revendas-model.js')).href);

function replay(model, answer) {
  const file = path.resolve(root, '../contracts/testdata/lean', `${model}.json`);
  const { model: name, cases } = JSON.parse(fs.readFileSync(file, 'utf8'));
  assert.equal(name, model);
  assert.ok(cases.length > 0);
  for (const { in: input, out } of cases) assert.deepEqual(answer(input), out, JSON.stringify(input));
}

test('the comparison answers like its contract: exact, rounded once, with real ties', () => {
  replay("community/revendas-cost", ({ a, b, km, months, ...unknown }) => {
    assert.deepEqual(unknown, {});
    // The table of the page asks one vehicle at a time and the result asks both: they must agree.
    const vehicle = (v) => ({ name: 'A', fuel: 'etanol', ...v });
    const comparison = parseComparison({ km, years: 1, a: vehicle(a), b: vehicle(b) });
    const result = report(comparison, months);
    assert.deepEqual([result.a, result.b, result.gap],
      [cost(comparison.a, km, months), cost(comparison.b, km, months), Math.abs(result.a - result.b)]);
    return { a: result.a, b: result.b, lower: result.lower };
  });
});

test('the form accepts the same public names as the service', () => {
  replay("community/revendas-name", ({ name, brand, ...unknown }) => {
    assert.deepEqual(unknown, {});
    return validName(name, brand);
  });
});
