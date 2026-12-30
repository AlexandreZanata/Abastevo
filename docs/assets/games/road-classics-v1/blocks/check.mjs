// Proves the position drawn by index.html, and that the delivered picture is that page. Run: node check.mjs [picture.png]
// No node packages. The picture part starts the Python of the brief twice (kit/shot.py draws, verify_png.py reads); set
// PYTHON to use another one. Everything that fails, also a missing picture, ends with exit code 1.
//
// Rules used here (rules.js is the same file the page loads):
//  - The well has 9 columns and 14 rows. A piece has 3 or 4 crates and goes straight down until something stops it.
//  - A full row is tied down and leaves. All rows above come down as WHOLE rows by one. Crates do not fall one by one,
//    so a piece may lose crates and what is left may hang over a gap. A static look at the grid cannot tell such a rest
//    from a mistake, so this check plays the whole game again: the grid must be exactly what the logged game leaves.
//  - Points: 100, 250, 450 or 700 for 1, 2, 3 or 4 rows tied by the same piece. Nothing else gives points.
//  - Pieces come in rounds of nine: each kind once per round, in any order.
import { readFileSync, rmSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { fileURLToPath } from 'node:url';
await import('./rules.js');
const { ROWS, COLS, KINDS, shape, at, free, dropRow, tie, POINTS, empty } = globalThis.Rules;
const html = readFileSync(new URL('./index.html', import.meta.url), 'utf8');
const P = new Function(html.match(/\/\*DATA\*\/([\s\S]*?)\/\*END\*\//)[1] + ';return POSITION')();
const KEY = { i: 'I3', l: 'L3', I: 'I4', O: 'O4', L: 'L4', J: 'J4', T: 'T4', S: 'S4', Z: 'Z4' };
let bad = 0; const ok = (c, t) => { console.log((c ? 'ok   ' : 'FAIL ') + t); if (!c) bad++; };

// the set of pieces
const forms = Object.keys(KINDS).map(k => [0, 1, 2, 3].map(r => JSON.stringify(shape(k, r))).sort()[0]);
ok(new Set(forms).size === 9 && Object.entries(KINDS).every(([k, c]) => c.length === +k[1]), 'nine different pieces of 3 or 4 crates');

// play the game again
const log = P.log.split(', ').map(m => { const [k, r, c] = m.split(' '); return { kind: k, rot: +r, col: +c }; });
let grid = empty(), rows = 0, score = 0, legal = true, placed = 0; const tied = [0, 0, 0, 0, 0], size = [0], gone = [0];
log.forEach(({ kind, rot, col }, i) => {
  const row = dropRow(grid, kind, rot, col); if (row < 0) { legal = false; return; }
  const cells = at(kind, rot, row, col); if (!free(grid, cells) || free(grid, at(kind, rot, row + 1, col))) legal = false;
  for (const [r, c] of cells) grid[r][c] = i + 1;
  size.push(cells.length); gone.push(0); placed += cells.length;
  for (const line of grid) if (line.every(Boolean)) for (const id of line) gone[id]++;   // crates that leave in a FULL row, piece by piece
  const t = tie(grid); grid = t.grid; rows += t.rows; score += POINTS[t.rows]; tied[t.rows]++;
});
ok(legal, `${log.length} placed pieces: each fits, overlaps nothing and rests on the floor or on another crate`);
ok(P.grid.length === ROWS && P.grid.every(r => r.length === COLS && /^[iIlLOJTSZ.]+$/.test(r)), 'the drawn grid is 14 rows of 9');
const drawn = P.grid.map(r => [...r].map(c => KEY[c] || 0)), left = grid.map(r => r.map(i => i ? log[i - 1].kind : 0));
ok(JSON.stringify(drawn) === JSON.stringify(left), 'the drawn grid is exactly what the game leaves, crate by crate');
const count = {}; grid.flat().forEach(i => { if (i) count[i] = (count[i] || 0) + 1; }); const settled = grid.flat().filter(Boolean).length;
const whole = Object.entries(count).filter(([i, n]) => n === size[i]).length;
ok(placed === settled + rows * COLS, `crates add up: ${placed} placed = ${settled} in the truck + ${rows} rows x 9 (${whole} whole pieces, ${Object.keys(count).length - whole} cut by rows that left)`);
const lost = size.map((n, i) => i && n !== (count[i] || 0) + gone[i] ? i : 0).filter(Boolean);
ok(!lost.length, `each of the ${log.length} pieces: crates placed = crates in the truck + crates that left in a full row` + (lost.length ? `; wrong: ${lost.join(', ')}` : ''));
ok(grid.every(r => r.some(c => !c)), 'no complete row on the screen');
const top = grid.findIndex(r => r.some(Boolean)), high = ROWS - top; ok(high >= 5 && high <= 7, `the load is ${high} rows high`);
let gaps = 0; for (let c = 0; c < COLS; c++) { let seen = false; for (let r = 0; r < ROWS; r++) { if (grid[r][c]) seen = true; else if (seen) gaps++; } } ok(gaps > 0, `${gaps} covered gaps`);

// falling piece
const f = P.falling, now = at(f.kind, f.rot, f.row, f.col), land = at(f.kind, f.rot, P.landingRow, f.col);
ok(free(grid, now) && free(grid, at(f.kind, f.rot, 0, f.col)) && dropRow(grid, f.kind, f.rot, f.col, 0) === P.landingRow, `falling ${f.kind} is on free cells, on a free way from the top, at row ${f.row}`);
ok(P.landingRow > f.row && free(grid, land) && !free(grid, at(f.kind, f.rot, P.landingRow + 1, f.col)), `the outline at row ${P.landingRow} is where it stops`);
const g2 = grid.map(r => r.slice()); land.forEach(([r, c]) => { g2[r][c] = -1; }); console.log(`     placed there it ties ${tie(g2).rows} row(s)`);

// order of the pieces, counters
const seq = [...log.map(l => l.kind), f.kind, P.next]; let rounds = true;
for (let i = 0; i < seq.length; i += 9) { const s = seq.slice(i, i + 9); if (new Set(s).size !== s.length) rounds = false; }
ok(rounds, `the ${seq.length} pieces, with the falling one and the next one (${P.next}), follow rounds of nine`);
ok(rows === P.rows, `Fileiras ${P.rows} = rows tied in the game`);
ok(score === P.score, `Pontos ${P.score} = ${tied[1]} x 100 + ${tied[2]} x 250 + ${tied[3]} x 450 + ${tied[4]} x 700`);
// the page takes every number and piece from the same data
ok(/<span>Pontos<\/span><b>\$\{POSITION\.score/.test(html) && /<span>Fileiras<\/span><b>\$\{POSITION\.rows/.test(html) && /POSITION\.grid\.forEach/.test(html) && /shape\(POSITION\.next/.test(html), 'the page draws score, rows, load and next piece from this data');

// the picture: drawn again it must be the same file, and what it shows must be what the game above leaves
const path = f => fileURLToPath(new URL(f, import.meta.url)), PY = process.env.PYTHON || 'python3';
const png = process.argv[2] || path('../screens/2-carga-certa.png'), again = path('./redraw.png'), sha = f => createHash('sha256').update(readFileSync(f)).digest('hex');
try {
  const said = execFileSync(PY, [path('../kit/shot.py'), path('./index.html'), again], { encoding: 'utf8', timeout: 50000 });
  ok(!/OVERFLOW|ERROR|console:/.test(said), 'the page draws without an error and without overflow');
  const a = sha(png), b = sha(again); ok(a === b, `the page drawn again is the delivered picture, byte by byte (sha256 ${a.slice(0, 12)}${a === b ? '' : ' / ' + b.slice(0, 12)})`);
  if (a === b) rmSync(again);   // after a difference it stays, to compare by eye
  const V = JSON.parse(execFileSync(PY, [path('./verify_png.py'), png], { encoding: 'utf8', timeout: 50000 }));
  const CH = Object.fromEntries(Object.entries(KEY).map(([c, k]) => [k, c])), want = grid.map(r => r.map(i => i ? CH[log[i - 1].kind] : '.'));
  now.forEach(([r, c]) => { want[r][c] = CH[f.kind]; }); const rowsOff = want.map((r, i) => r.join('') === V.grid[i] ? '' : `row ${i}: ${r.join('')} / ${V.grid[i]}`).filter(Boolean);
  ok(!rowsOff.length, 'picture: placed and falling crates, cell by cell' + (rowsOff.length ? '; game / picture ' + rowsOff.join(', ') : ''));
  const stop = dropRow(grid, f.kind, f.rot, f.col, f.row), cells = at(f.kind, f.rot, stop, f.col), inside = new Set(cells.map(String));
  const sides = cells.flatMap(([r, c]) => [['top', r - 1, c], ['bottom', r + 1, c], ['left', r, c - 1], ['right', r, c + 1]].filter(([, y, x]) => !inside.has(y + ',' + x)).map(([n]) => `${r},${c},${n}`));
  ok(JSON.stringify(sides.sort()) === JSON.stringify(V.outline.sort()), `picture: the landing line runs along the ${sides.length} outer sides of the place where the piece stops, and nowhere else`);
  const nx = shape(P.next, 0), box = Array.from({ length: Math.max(...nx.map(p => p[0])) + 1 }, (_, r) => Array.from({ length: Math.max(...nx.map(p => p[1])) + 1 }, (_, c) => nx.some(p => p[0] === r && p[1] === c) ? CH[P.next] : '.').join(''));
  ok(JSON.stringify(box) === JSON.stringify(V.next), `picture: the next piece is ${P.next}`);
  ok(V.texts.Pontos === String(score).replace(/\B(?=(\d{3})+$)/g, '.') && V.texts.Fileiras === String(rows), `page text: Pontos ${V.texts.Pontos}, Fileiras ${V.texts.Fileiras} = points and rows of the game played again`);
  ok(V.size.join() === '1082,2402' && V.lastColumnStep < 24, 'picture: 1082 x 2402, the last pixel column has the colour of its neighbours');
} catch (e) { ok(false, 'the picture could not be checked: ' + String(e.stderr || e.message).trim().split('\n').pop()); }
console.log(bad ? `\n${bad} problem(s)` : '\nall good'); process.exit(bad ? 1 : 0);
