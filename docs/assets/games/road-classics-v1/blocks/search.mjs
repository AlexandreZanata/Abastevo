// Plays many games with a careful but not perfect player and keeps the positions that make a good picture.
import { writeFileSync } from 'node:fs';
await import('./rules.js');
const { COLS, ROWS, KINDS, shape, at, dropRow, tie, POINTS, empty } = globalThis.Rules;
const rng = s => () => { s |= 0; s = s + 0x6D2B79F5 | 0; let t = Math.imul(s ^ s >>> 15, 1 | s); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
const rots = {}; for (const k in KINDS) { const seen = new Set(); rots[k] = [0, 1, 2, 3].filter(r => { const s = JSON.stringify(shape(k, r)); return !seen.has(s) && seen.add(s); }); }
function shapeCost(g) {
  let holes = 0, agg = 0, bump = 0, prev = -1, max = 0;
  for (let c = 0; c < COLS; c++) { let r = 0; while (r < ROWS && !g[r][c]) r++; const h = ROWS - r; agg += h; max = Math.max(max, h); for (; r < ROWS; r++) if (!g[r][c]) holes++; if (prev >= 0) bump += Math.abs(h - prev); prev = h; }
  return { holes, agg, bump, max };
}
function options(g, kind, id) {
  const out = [];
  for (const rot of rots[kind]) for (let col = 0; col < COLS; col++) {
    const row = dropRow(g, kind, rot, col); if (row < 0) continue;
    const n = g.map(r => r.slice()); for (const [r, c] of at(kind, rot, row, col)) n[r][c] = { kind, id };
    const t = tie(n), s = shapeCost(t.grid);
    out.push({ rot, col, row, grid: t.grid, rows: t.rows, s, v: -.51 * s.agg - 1.1 * s.holes * 3 - .3 * s.bump + .9 * t.rows * 3 - (s.max > 8 ? 3 * (s.max - 8) : 0) });
  }
  return out.sort((a, b) => b.v - a.v);
}
const best = [];
for (let seed = 1; seed < 2600; seed++) {
  const R = rng(seed); let g = empty(), bag = [], log = [], rows = 0, pts = 0;
  const deal = () => { if (!bag.length) { bag = Object.keys(KINDS); for (let i = bag.length - 1; i > 0; i--) { const j = Math.floor(R() * (i + 1)); [bag[i], bag[j]] = [bag[j], bag[i]]; } } return bag.shift(); };
  let cur = deal(), nxt = deal();
  for (let id = 1; id < 90; id++) {
    const o = options(g, cur, id); if (!o.length) break;
    if (id > 50) {
      const s = shapeCost(g), b = o[0], kinds = {}, per = {};
      g.forEach(r => r.forEach(c => { if (c) { per[c.id] = (per[c.id] || 0) + 1; kinds[c.kind] = (kinds[c.kind] || 0) + 1; } }));
      const cells = Object.values(per).reduce((a, b) => a + b, 0), broken = Object.entries(per).filter(([i, n]) => n < KINDS[log[i - 1].kind].length).length;
      const land = at(cur, b.rot, b.row, b.col), top = Math.min(...land.map(p => p[0]));
      if (s.max >= 6 && s.max <= 7 && s.holes >= 2 && s.holes <= 5 && b.rows >= 1 && !/^I/.test(cur) && b.col >= 1 && b.col <= 6 && cur !== nxt && b.s.holes <= s.holes && Object.keys(kinds).length >= 8 && !log.slice(-1).some(l => l.kind === cur)) {
        const v = Object.keys(kinds).length * 4 - broken * 1.4 + Math.min(2, b.rows) * 4 - Math.abs(cells - 37) * .5 - Math.max(...Object.values(kinds)) * .9 - Math.abs(s.holes - 3) - (kinds[cur] || 0) * .6 - (b.col >= 3 && b.col <= 5 ? 0 : 1.5);
        best.push({ v, seed, id, rows, pts, holes: s.holes, broken, cells, clears: b.rows, log: log.map(l => [l.kind, l.rot, l.col]), g, falling: { kind: cur, rot: b.rot, col: b.col }, land: b.row, next: nxt });
      }
    }
    // a small slip now and then, like a person
    const p = R() < .1 && o[1] ? o[1] : o[0];
    log.push({ kind: cur, rot: p.rot, col: p.col }); g = p.grid; rows += p.rows; pts += POINTS[p.rows]; cur = nxt; nxt = deal();
  }
}
best.sort((a, b) => b.v - a.v);
console.log(best.length);
const L = { I3: 'i', L3: 'l', I4: 'I', O4: 'O', L4: 'L', J4: 'J', T4: 'T', S4: 'S', Z4: 'Z' };
const seenSeed = new Set(), pick = best.filter(b => !seenSeed.has(b.seed) && seenSeed.add(b.seed)).slice(0, 12);
pick.forEach((b, i) => {
  console.log(`#${i} seed ${b.seed} v ${b.v.toFixed(1)} pieces ${b.log.length} rows ${b.rows} pts ${b.pts} holes ${b.holes} broken ${b.broken} cells ${b.cells} clears ${b.clears} fall ${JSON.stringify(b.falling)} next ${b.next}`);
  const land = new Set(at(b.falling.kind, b.falling.rot, b.land, b.falling.col).map(String));
  console.log(b.g.slice(6).map((r, y) => r.map((c, x) => c ? L[c.kind] : land.has([y + 6, x] + '') ? '*' : '.').join('')).join('\n'));
});
writeFileSync('picks.json', JSON.stringify(pick.map(({ g, ...b }) => b)));
