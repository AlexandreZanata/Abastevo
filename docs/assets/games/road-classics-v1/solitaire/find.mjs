// Plays many random deals like a person and keeps a real position that shows the deck well: a King and a Queen in full (the marked move) and a Jack in full.
import {deck, start, play, options, copy, rank, suit, red} from './rules.mjs';
import fs from 'fs';
let s = +process.argv[2] || 1; const secs = +process.argv[3] || 40;
const rnd = () => { s |= 0; s = s + 0x6D2B79F5 | 0; let t = Math.imul(s ^ s >>> 15, 1 | s); t = t + Math.imul(t ^ t >>> 7, 61 | t) ^ t; return ((t ^ t >>> 14) >>> 0) / 4294967296; };
const last = a => a[a.length - 1], pick = (o, lazy) => { const real = o.filter(t => t !== 'd' && t !== 'r'); return real.length && rnd() > lazy ? (rnd() < .7 ? real[0] : real[rnd() * real.length | 0]) : last(o); };
const win = g => { for (let n = 0; n < 60; n++) { const h = copy(g); let idle = 0; for (let m = 0; m < 500; m++) { const o = options(h); if (!o.length) break; const t = pick(o, .06); idle = 'dr'.includes(t) ? idle + 1 : 0; if (idle > 60) break; play(h, t); if (Object.values(h.found).every(v => v === 13)) return true; } } return false; };
const STEP = 30, SHUT = 11, ROOM = 192;
function judge(g) {
  const f = Object.values(g.found), done = f.reduce((a, b) => a + b); if (done < 5 || done > 15 || !f.includes(0) || f.filter(v => v).length < 2) return 0;
  if (g.stock.length < 6 || g.waste.length < 2) return 0;
  const ends = g.cols.map(k => last(k.open)); if (ends.some(c => !c)) return 0;
  const h = g.cols.map(k => k.closed.length * SHUT + (k.open.length - 1) * STEP), top = Math.max(...h); if (top > ROOM || top < 160) return 0;
  const shut = g.cols.reduce((a, k) => a + k.closed.length, 0); if (shut < 7) return 0;
  const K = ends.findIndex(c => rank(c) === 13), Q = g.cols.findIndex(k => k.open.length === 1 && k.closed.length && rank(k.open[0]) === 12); if (K < 0 || Q < 0 || red(ends[K]) === red(ends[Q])) return 0;
  const J = ends.some(c => rank(c) === 11), JW = rank(last(g.waste)) === 11; if (!J && !JW) return 0;
  const Jc = g.cols.findIndex(k => rank(last(k.open)) === 11), sum = h.reduce((a, b) => a + b);
  let v = 10 + Math.min(24, sum / 40); if (Math.abs(K - Q) === 1) v += 10; else return 0; if (Jc >= 0 && Math.abs(Jc - Q) === 1) v += 4; if (g.cols[K].closed.length > 1) v += 2; if (g.cols[Q].closed.length > 1) v += 2; if (K > 0 && K < 6 && Q > 0 && Q < 6) v += 3; if (suit(ends[Q]) === 'h' && suit(ends[K]) === 's') v += 3;
  if (f.filter(x => x).length === 3) v += 2; v += 1.2 * Math.min(5, h.filter(x => x > 75).length); if (shut > 9) v += 2; if (g.moves < 110 && g.moves > 45) v += 2;
  return v;
}
let best = 0; const t0 = Date.now();
while (Date.now() - t0 < secs * 1000) for (let q = 0; q < 200; q++) {
  const d = deck(); for (let i = 51; i > 0; i--) { const j = rnd() * (i + 1) | 0; [d[i], d[j]] = [d[j], d[i]]; }
  const g = start(d), log = [], lazy = .05 + rnd() * .15; let idle = 0;
  for (let m = 0; m < 130; m++) { const o = options(g); if (!o.length || idle > 40) break; const v = judge(g); if (v > best && win(g)) { best = v; const r = {deal: d.join(' '), log: log.join(' '), v}; fs.writeFileSync(`found-${process.argv[2] || 1}.json`, JSON.stringify(r)); console.log(v, g.moves, g.points, JSON.stringify(g.found), 'stock', g.stock.length, 'waste', g.waste.join(' ')); g.cols.forEach(k => console.log('   ', '#'.repeat(k.closed.length), k.open.join(' '))); }
    const t = pick(o, lazy); idle = 'dr'.includes(t) ? idle + 1 : 0; play(g, t); log.push(t); }
}
