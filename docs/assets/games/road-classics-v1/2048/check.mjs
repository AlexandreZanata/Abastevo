// Proves that the 2048 screen shows a possible game: node check.mjs
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';
const page = readFileSync(new URL('./index.html', import.meta.url), 'utf8');
const G = JSON.parse(/const G=(\[\[.*?\]\]);/s.exec(page)[1]);
const cell = l => Number(new RegExp(`\\['${l}','([\\d.]+)'`).exec(page)[1].replaceAll('.', ''));
const tiles = G.flat().filter(Boolean);
assert.equal(G.length, 4); assert.ok(G.every(r => r.length === 4));
for (const v of tiles) assert.ok(Number.isInteger(Math.log2(v)) && v >= 2 && v <= 2048, `not a power of two: ${v}`);
// Every tile dealt is a 2 or a 4. With k fours, dealt = (sum - 2k) / 2 and two of them are on the board before the first move.
const sum = tiles.reduce((a, v) => a + v, 0), dealt = cell('Jogadas') + 2, fours = (sum - 2 * dealt) / 2;
assert.ok(Number.isInteger(fours) && fours >= 0 && fours <= dealt, `fours: ${fours}`);
const share = fours / dealt; assert.ok(share > .07 && share < .13, `share of fours ${share}`);
// Building v from twos earns v * (log2 v - 1); a four that was dealt saves its first join (4 points).
const score = tiles.reduce((a, v) => a + v * (Math.log2(v) - 1), 0) - 4 * fours;
assert.equal(cell('Pontos'), score); assert.ok(cell('Recorde') >= score);
const joins = (a, b) => a && a === b;
const can = G.some((r, y) => r.some((v, x) => !v || joins(v, r[x + 1]) || joins(v, G[y + 1]?.[x])));
assert.ok(can, 'no move left');
// The board was left by a move plus one dealt 2 or 4: without that tile, all rows are packed to one side, or all columns are.
const packed = l => l.join() === [...l.filter(Boolean), ...l.filter(v => !v)].join();
const turn = g => g[0].map((_, i) => g.map(r => r[i]));
const sides = g => [g, g.map(r => [...r].reverse()), turn(g), turn(g).map(r => [...r].reverse())];
const dealtFits = G.some((r, y) => r.some((v, x) => (v === 2 || v === 4) && sides(G.map((q, j) => q.map((w, i) => (i === x && j === y ? 0 : w)))).some(g => g.every(packed))));
assert.ok(dealtFits, 'no move can leave this board');
// The picture is the page: draw again and compare every byte.
const png = process.argv[2];
if (png) {
  const { execFileSync } = await import('node:child_process'); const { tmpdir } = await import('node:os'); const { join } = await import('node:path'); const { fileURLToPath } = await import('node:url');
  const again = join(tmpdir(), `2048-${process.pid}.png`), here = p => fileURLToPath(new URL(p, import.meta.url));
  execFileSync(process.env.PYTHON ?? 'python3', [here('../kit/shot.py'), here('./index.html'), again]);
  assert.ok(readFileSync(again).equals(readFileSync(png)), 'the picture is not this page'); (await import('node:fs')).rmSync(again);
}
console.log(`2048 ok: sum ${sum}, ${dealt} tiles dealt (${fours} fours), score ${score}`);
