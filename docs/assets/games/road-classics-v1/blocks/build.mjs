// Writes the chosen game into the data block at the top of index.html. Usage: node build.mjs <pick number> <row of the falling piece>
import { readFileSync, writeFileSync } from 'node:fs';
await import('./rules.js');
const { ROWS, COLS, at, dropRow, tie, POINTS, empty } = globalThis.Rules;
const p = JSON.parse(readFileSync('picks.json'))[+process.argv[2]], row = +process.argv[3];
const CH = { I3: 'i', L3: 'l', I4: 'I', O4: 'O', L4: 'L', J4: 'J', T4: 'T', S4: 'S', Z4: 'Z' };
let g = empty(), rows = 0, score = 0;
for (const [k, r, c] of p.log) { const y = dropRow(g, k, r, c); for (const [a, b] of at(k, r, y, c)) g[a][b] = k; const t = tie(g); g = t.grid; rows += t.rows; score += POINTS[t.rows]; }
const data = { score, rows, next: p.next, falling: { ...p.falling, row }, landing: dropRow(g, p.falling.kind, p.falling.rot, p.falling.col) };
const js = `const POSITION = {
  // Pieces already placed, in order: kind, quarter turns clockwise, left column. The grid below is what this game leaves.
  log: ${JSON.stringify(p.log.map(m => m.join(' ')).join(', '))},
  // i=I3 l=L3 I=I4 O=O4 L=L4 J=J4 T=T4 S=S4 Z=Z4, row 0 on top
  grid: [
${g.map(r => `    '${r.map(c => c ? CH[c] : '.').join('')}'`).join(',\n')}
  ],
  falling: ${JSON.stringify(data.falling)}, landingRow: ${data.landing}, next: '${data.next}',
  score: ${score}, rows: ${rows}
};`;
const h = readFileSync('index.html', 'utf8');
writeFileSync('index.html', h.replace(/\/\*DATA\*\/[\s\S]*?\/\*END\*\//, `/*DATA*/\n${js}\n/*END*/`));
console.log(js);
