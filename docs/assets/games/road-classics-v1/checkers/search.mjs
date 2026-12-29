// Self-play from the first move until a good-looking position with one mandatory capture shows up (seed 3 gave the one in index.html).
import * as R from './rules.mjs';
let seed = (+process.argv[2] || 1) * 7919; const rnd = () => { seed = (seed + 0x6D2B79F5) | 0; let t = Math.imul(seed ^ (seed >>> 15), 1 | seed); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
const V = {r: 100, R: 260, c: -100, C: -260, '.': 0};
const ev = b => { let s = 0; for (let i = 0; i < 64; i++) { const p = b[i]; if (p === '.') continue; s += V[p]; const c = i & 7, r = i >> 3; if (p === 'r') s += (7 - r) * 3 + (c > 1 && c < 6 ? 3 : 0) + (r === 7 ? 6 : 0); if (p === 'c') s -= r * 3 + (c > 1 && c < 6 ? 3 : 0) + (r === 0 ? 6 : 0); } return s; };
function ab(b, side, d, a, z) {
  const ms = R.legalMoves(b, side); if (!ms.length) return side === 'r' ? -9999 : 9999;
  if (d <= 0 && !ms[0].taken.length) return ev(b);
  if (side === 'r') { let v = -1e9; for (const m of ms) { v = Math.max(v, ab(R.play(b, m), 'c', d - 1, a, z)); a = Math.max(a, v); if (a >= z) break; } return v; }
  let v = 1e9; for (const m of ms) { v = Math.min(v, ab(R.play(b, m), 'r', d - 1, a, z)); z = Math.min(z, v); if (a >= z) break; } return v;
}
const t0 = Date.now(), found = [];
while (Date.now() - t0 < 50000) {
  let b = R.START, side = 'c'; const log = [];
  for (let ply = 0; ply < 70; ply++) {
    const ms = R.legalMoves(b, side); if (!ms.length) break;
    if (side === 'r' && ms.length === 1 && ms[0].taken.length) {
      const n = c => b.split('').filter(x => x === c).length, [r, k, c, q] = [n('r'), n('R'), n('c'), n('C')], m = ms[0];
      if (k === 1 && q <= 1 && r + k >= 6 && c + q >= 6 && r + k <= 9 && c + q <= 9 && R.allCaptures(b, 'r').length === 1) {
        const king = b[m.from] === 'R', gap = Math.abs((m.from >> 3) - (m.taken[0] >> 3)) - 1;
        const after = ab(R.play(b, m), 'c', 4, -1e9, 1e9);
        found.push({kind: king ? 'king' + gap : 'man' + m.taken.length, bal: r + k - c - q, after, ply, recap: log.length && log[log.length - 1].includes('x'), b, m, log: [...log]});
      }
    }
    let best = null, bs = -1e9; const sg = side === 'r' ? 1 : -1;
    for (const m of ms) { const s = sg * ab(R.play(b, m), R.other(side), 2, -1e9, 1e9) + rnd() * 60; if (s > bs) { bs = s; best = m; } }
    log.push(R.notation(best)); b = R.play(b, best); side = R.other(side);
  }
}
const fs = await import('node:fs'); fs.writeFileSync(`found-${process.argv[2] || 1}.json`, JSON.stringify(found));
const cnt = {}; for (const f of found) cnt[f.kind + (f.recap ? '*' : '')] = (cnt[f.kind + (f.recap ? '*' : '')] || 0) + 1; console.log(found.length, cnt);
