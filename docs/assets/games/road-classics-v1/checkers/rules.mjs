// Brazilian draughts, 8x8. Board = 64 chars, row 0 is the far side (phone), row 7 the near side (player).
// '.' empty, 'r'/'R' player man/king (red caps), 'c'/'C' phone man/king (cream caps).
// Rules: men step forward, capture forward and backward; kings fly; a capture is mandatory and the largest one
// must be taken; captured pieces leave the board only at the end and cannot be jumped twice; a man is crowned
// only when its move ENDS on the far row.
export const START = ['.c.c.c.c', 'c.c.c.c.', '.c.c.c.c', '........', '........', 'r.r.r.r.', '.r.r.r.r', 'r.r.r.r.'].join('');
export const dark = i => ((i >> 3) + (i & 7)) % 2 === 1;
export const name = i => 'abcdefgh'[i & 7] + (8 - (i >> 3));
export const index = n => (8 - +n[1]) * 8 + 'abcdefgh'.indexOf(n[0]);
export const other = s => s === 'r' ? 'c' : 'r';
const DIRS = [[-1, -1], [-1, 1], [1, -1], [1, 1]];
const at = (r, c) => r >= 0 && r < 8 && c >= 0 && c < 8 ? r * 8 + c : -1;
const owner = p => p === '.' ? null : p.toLowerCase();

function capturesFrom(b, from) {
  const side = owner(b[from]), king = b[from] !== side, out = [], sq = b.split(''); sq[from] = '.';
  (function go(pos, taken, path) {
    const r = pos >> 3, c = pos & 7;
    for (const [dr, dc] of DIRS) {
      let k = 1, victim = -1;
      for (; ; k++) {                                       // look for the first piece on this diagonal
        const s = at(r + dr * k, c + dc * k); if (s < 0) break;
        if (sq[s] !== '.') { if (owner(sq[s]) === other(side) && !taken.includes(s)) victim = s; break; }
        if (!king) break;
      }
      if (victim < 0) continue;
      for (k++; ; k++) {                                    // every empty square behind it is a landing square
        const s = at(r + dr * k, c + dc * k); if (s < 0 || sq[s] !== '.') break;
        const m = {from, to: s, taken: [...taken, victim], path: [...path, s]};
        out.push(m); go(s, m.taken, m.path); if (!king) break;
      }
    }
  })(from, [], []);
  return out;
}

export function allCaptures(b, side) { let o = []; for (let i = 0; i < 64; i++) if (owner(b[i]) === side) o = o.concat(capturesFrom(b, i)); return o; }

export function legalMoves(b, side) {
  const caps = allCaptures(b, side);
  if (caps.length) {
    const max = Math.max(...caps.map(m => m.taken.length)), seen = new Map();
    for (const m of caps) if (m.taken.length === max) { const k = m.from + '-' + m.to + '-' + [...m.taken].sort((x, y) => x - y); if (!seen.has(k)) seen.set(k, m); }
    return [...seen.values()];
  }
  const out = [], fwd = side === 'r' ? -1 : 1;
  for (let i = 0; i < 64; i++) if (owner(b[i]) === side) for (const [dr, dc] of DIRS) {
    const king = b[i] !== side; if (!king && dr !== fwd) continue;
    for (let k = 1; ; k++) { const s = at((i >> 3) + dr * k, (i & 7) + dc * k); if (s < 0 || b[s] !== '.') break; out.push({from: i, to: s, taken: [], path: [s]}); if (!king) break; }
  }
  return out;
}

export function play(b, m) {
  const a = b.split(''), p = a[m.from]; a[m.from] = '.'; for (const t of m.taken) a[t] = '.';
  a[m.to] = p === 'r' && m.to < 8 ? 'R' : p === 'c' && m.to >= 56 ? 'C' : p; return a.join('');
}
export const notation = m => name(m.from) + (m.taken.length ? 'x' : '-') + name(m.to);
export function perft(b, side, d) { const ms = legalMoves(b, side); if (d === 1) return ms.length; let n = 0; for (const m of ms) n += perft(play(b, m), other(side), d - 1); return n; }
