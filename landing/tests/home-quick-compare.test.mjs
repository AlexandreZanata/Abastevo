import test from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import vm from 'node:vm';
import { execFileSync } from 'node:child_process';
import { pathToFileURL } from 'node:url';
import { build } from '../scripts/build.mjs';

const root = path.resolve(import.meta.dirname, '..');
const outDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-quick-'));
const compiledDir = fs.mkdtempSync(path.join(os.tmpdir(), 'abastevo-quick-js-'));
test.after(() => {
  fs.rmSync(outDir, { recursive: true, force: true });
  fs.rmSync(compiledDir, { recursive: true, force: true });
});
const result = build({ projectRoot: root, outDir });
const localTsc = path.join(root, 'node_modules', '.bin', 'tsc');
execFileSync(fs.existsSync(localTsc) ? localTsc : 'tsc', ['--project', path.join(root, 'tsconfig.json'), '--outDir', compiledDir], { cwd: root, stdio: 'pipe' });
const tools = await import(pathToFileURL(path.join(compiledDir, 'tools.js')).href);

// Only the helper is wanted here, so the page the script enhances is empty.
const context = { document: { readyState: 'loading', addEventListener: () => {}, querySelector: () => null, querySelectorAll: () => [] } };
vm.runInNewContext(fs.readFileSync(path.join(outDir, 'assets', result.fingerprintedJs), 'utf8'), context);
const { quickCompare } = context;
const NAMES = { etanol: 'ethanol', gasolina: 'gasoline', empate: 'tie' };

test('the shortcut uses the full calculator ratio and an exact 70% marker', () => {
  for (let ethanol = 2.5; ethanol <= 6.5; ethanol += 0.07) {
    for (const gasoline of [5.19, 5.99, 6.29, 7.0]) {
      const full = tools.compareEthanolGasoline({ ethanol, gasoline });
      const short = quickCompare(ethanol.toFixed(3).replace('.', ','), gasoline.toFixed(3));
      const exact = tools.compareEthanolGasoline({ ethanol: Number(ethanol.toFixed(3)), gasoline });
      // The detailed calculator allows a half-point tie band for real-world estimates.
      const choice = exact.choice === 'empate' && Math.abs(exact.ratio - exact.threshold) > 1e-12
        ? (exact.ratio < exact.threshold ? 'ethanol' : 'gasoline') : NAMES[exact.choice];
      assert.equal(short.choice, choice, `${ethanol} / ${gasoline}`);
      assert.ok(Math.abs(short.percent - full.ratio * 100) < 0.05);
    }
  }
});

test('only the exact marker yields equivalence and high ratios remain unclamped', () => {
  assert.equal(quickCompare('6,99', '10').choice, 'ethanol');
  assert.equal(quickCompare('4,20', '6').choice, 'tie');
  assert.equal(quickCompare('7,01', '10').choice, 'gasoline');
  assert.equal(quickCompare('8', '5').percent, 160);
});

test('the home shortcut rejects prices it cannot compare', () => {
  for (const [ethanol, gasoline] of [['', '6,29'], ['4,19', ''], ['0', '6,29'], ['abc', '6,29'], ['4,19', '1.234,5'], ['-4', '6'], ['4', '0'], ['1 2', '3'], ['1R$2', '4']]) {
    assert.equal(quickCompare(ethanol, gasoline), null, `${ethanol} / ${gasoline}`);
  }
  assert.equal(quickCompare('R$ 4,19', 'R$ 6,29').choice, 'ethanol');
});

test('the printed example matches the computed one and stays read-only without JavaScript', () => {
  for (const [file, percent, separator] of [['index.html', '66,6%', ','], ['en/index.html', '66.6%', '.'], ['es/index.html', '66,6%', ',']]) {
    const box = fs.readFileSync(path.join(outDir, file), 'utf8').match(/<div class="quick-compare"[\s\S]*?<\/ul>/)[0];
    const [ethanol, gasoline] = [...box.matchAll(/<input [^>]*value="([^"]+)"[^>]*readonly>/g)].map((match) => match[1]);
    const computed = quickCompare(ethanol, gasoline);
    assert.equal(computed.percent.toFixed(1).replace('.', separator) + '%', percent, file);
    assert.ok(box.match(/data-quick-ratio>([^<]+)</)[1].includes(percent), file);
    assert.equal(box.match(/data-ethanol="([^"]+)"/)[1], box.match(/data-quick-verdict>([^<]+)</)[1], file);
  }
});
