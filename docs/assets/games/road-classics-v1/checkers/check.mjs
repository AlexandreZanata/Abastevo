// Proves the position on the screen, reads the PNG and proves that the picture shows that same position, then draws the page again
// and compares the two files byte for byte. Needs Python with Playwright and Chrome for that last step (kit/shot.py).
import fs from 'node:fs'; import zlib from 'node:zlib'; import crypto from 'node:crypto'; import {execFileSync} from 'node:child_process'; import assert from 'node:assert/strict'; import {fileURLToPath} from 'node:url';
import * as R from './rules.mjs';
const here = f => fileURLToPath(new URL(f, import.meta.url)), ok = m => console.log('ok  ' + m);
const html = fs.readFileSync(here('index.html'), 'utf8');
const GAME = new Function(html.match(/\/\*DATA\*\/([\s\S]*?)\/\*END\*\//)[1] + ';return GAME')();
const b = GAME.board.join(''), n = p => [...b].filter(x => x === p).length, C = GAME.capture;

// 1. board and counters
assert(GAME.board.length === 8 && GAME.board.every(r => /^[rRcC.]{8}$/.test(r)));
assert(R.dark(R.index('a1')) && R.dark(R.index('h8')), 'dark square at the lower left of each player');
for (let i = 0; i < 64; i++) assert(b[i] === '.' || R.dark(i), 'piece on a light square: ' + R.name(i));
assert(!/r/.test(GAME.board[0]) && !/c/.test(GAME.board[7]), 'a man on its crowning row must be a king');
assert.deepEqual(GAME.left, {you: n('r') + n('R'), phone: n('c') + n('C')}); assert.equal(GAME.won, 12 - GAME.left.phone);
ok(`all pieces on dark squares; you ${n('r')} men + ${n('R')} king, phone ${n('c')} men + ${n('C')} king, ${GAME.won} caps won`);

// 2. the move generator itself: positions reachable from the first move (counts published for Brazilian draughts)
[7, 49, 302, 1469, 7473, 37628].forEach((v, i) => assert.equal(R.perft(R.START, 'c', i + 1), v)); ok('move generator: 7, 49, 302, 1469, 7473, 37628');

// 3. the position comes from a real game, played move by move
let p = R.START, side = 'c';
for (const t of GAME.moves.split(' ')) { const m = R.legalMoves(p, side).filter(m => R.notation(m) === t); assert.equal(m.length, 1, 'illegal or ambiguous: ' + t); p = R.play(p, m[0]); side = R.other(side); }
assert.equal(p, b); assert.equal(side, GAME.turn); assert.equal(side, 'r'); ok(`${GAME.moves.split(' ').length} legal moves lead from the start to this board; it is the player's turn`);

// 4. the marked capture is the only one the rules allow
const every = R.allCaptures(b, 'r'), legal = R.legalMoves(b, 'r'), max = Math.max(...every.map(m => m.taken.length));
assert.equal(legal.length, 1); assert(legal.every(m => m.taken.length === max)); const m = legal[0];
assert.deepEqual([R.name(m.from), R.name(m.to), m.taken.map(R.name)], [C.from, C.to, C.taken]);
const step = (a, z) => { const A = R.index(a), Z = R.index(z), d = Math.sign((Z >> 3) - (A >> 3)) * 8 + Math.sign((Z & 7) - (A & 7)), o = []; for (let i = A + d; i !== Z; i += d) o.push(R.name(i)); return o; };
assert.deepEqual(step(C.from, C.to).filter(s => !C.taken.includes(s)), C.path); assert(C.path.every(s => b[R.index(s)] === '.'));
// second, separate scan without the generator: look along each diagonal by hand
const scan = (bd, skip = []) => { const o = []; for (let i = 0; i < 64; i++) if (/[rR]/.test(bd[i])) for (const dr of [-1, 1]) for (const dc of [-1, 1]) {
  let r = (i >> 3) + dr, c = (i & 7) + dc; const inb = () => r >= 0 && r < 8 && c >= 0 && c < 8, v = () => bd[r * 8 + c];
  if (bd[i] === 'R') while (inb() && v() === '.') { r += dr; c += dc; }
  if (!inb() || !/[cC]/.test(v()) || skip.includes(r * 8 + c)) continue; const t = r * 8 + c; r += dr; c += dc; const land = [];
  while (inb() && v() === '.') { land.push(R.name(r * 8 + c)); if (bd[i] === 'r') break; r += dr; c += dc; }
  if (land.length) o.push({from: R.name(i), taken: R.name(t), land}); } return o; };
assert.deepEqual(scan(b), [{from: C.from, taken: C.taken[0], land: [C.to]}]);
const moved = b.split(''); moved[R.index(C.to)] = moved[R.index(C.from)]; moved[R.index(C.from)] = '.';
assert(!scan(moved.join(''), [R.index(C.taken[0])]).some(x => x.from === C.to), 'the capture must end at the landing square');
ok(`mandatory and only largest capture: ${R.notation(m)} takes ${C.taken} (${every.length} capture of ${max} piece in all), path ${C.path}, landing ${C.to}`);

// 5. the picture: decode the PNG and look at every square
const decode = file => {
  const buf = fs.readFileSync(file), W = buf.readUInt32BE(16), H = buf.readUInt32BE(20), ch = buf[25] === 6 ? 4 : 3; assert.equal(buf[24], 8); let z = [], o = 8;
  while (o < buf.length) { const l = buf.readUInt32BE(o); if (buf.toString('latin1', o + 4, o + 8) === 'IDAT') z.push(buf.subarray(o + 8, o + 8 + l)); o += l + 12; }
  const raw = zlib.inflateSync(Buffer.concat(z)), S = W * ch, px = Buffer.alloc(S * H);
  for (let y = 0; y < H; y++) { const f = raw[y * (S + 1)]; for (let x = 0; x < S; x++) { const a = x >= ch ? px[y * S + x - ch] : 0, u = y ? px[(y - 1) * S + x] : 0, q = x >= ch && y ? px[(y - 1) * S + x - ch] : 0; let v = 0;
    if (f === 1) v = a; else if (f === 2) v = u; else if (f === 3) v = (a + u) >> 1; else if (f === 4) { const e = a + u - q, A = Math.abs(e - a), B = Math.abs(e - u), D = Math.abs(e - q); v = A <= B && A <= D ? a : B <= D ? u : q; }
    px[y * S + x] = raw[y * (S + 1) + 1 + x] + v; } }
  return {W, H, at: (x, y) => [...px.subarray((y * W + x) * ch, (y * W + x + 1) * ch)]};
};
const png = here('../screens/4-damas.png'), pic = decode(png); assert.deepEqual([pic.W, pic.H], [1082, 2402]);
const D = 2.625, X0 = 22, Y0 = 173 + +html.match(/\.board\{[^}]*top:(\d+)px/)[1];
// colours on a circle of radius r (dp) around the middle of a square, or around a point (dx, dy) next to it
const circle = (i, r, dx = 0, dy = 0) => Array.from({length: 90}, (_, k) => { const a = k * Math.PI / 45; return pic.at(Math.floor((X0 + (i & 7) * 46 + 23 + dx + r * Math.cos(a)) * D), Math.floor((Y0 + (i >> 3) * 46 + 23 + dy + r * Math.sin(a)) * D)); });
const mean = (...a) => circle(...a).reduce((s, p) => s.map((v, j) => v + p[j] / 90), [0, 0, 0]);
const isAccent = ([r, g, bl]) => g > 200 && r < 110 && bl < 160, share = (i, r) => circle(i, r).filter(isAccent).length / 90, seen = [], stops = [];
for (let i = 0; i < 64; i++) { if (share(i, 5) === 1) stops.push(R.name(i)); if (!R.dark(i)) { const [r, g] = mean(i, 14); assert(r > 190 && g > 170, 'light square is not empty: ' + R.name(i)); seen.push('.'); continue; }
  const [r, g] = mean(i, 14), [er, eg, eb] = mean(i, 16); const base = r > 150 && g < 90 ? 'r' : r > 190 && g > 170 ? 'c' : '.', gold = er > 130 && eb < 95 && eg > 85; seen.push(base === '.' ? '.' : gold ? base.toUpperCase() : base); }
assert.equal(seen.join(''), b, '\n' + seen.join('').match(/.{8}/g).join('\n'));
ok('the PNG shows the same 64 squares');

// 6. the marks: one stop only, a line without a dot on the way, and different signs for the own piece and the captured one
assert.deepEqual(stops, [C.to], 'only the legal stop has a dot');
for (const s of C.path) { const i = R.index(s); assert(isAccent(mean(i, .5)), 'the line passes over ' + s); assert(share(i, 5) < .4 && share(i, 17) < .2, 'a mark on ' + s); }
const own = R.index(C.from), gone = R.index(C.taken[0]); assert(share(own, 21) > .95, 'full green ring on the own piece'); assert(share(gone, 21) < .15, 'no green ring on the captured piece');
const cream = circle(gone, 21).filter(([r, g, bl]) => r > 235 && g > 220 && bl > 180).length / 90; assert(cream > .3 && cream < .75, 'broken ring on the captured piece: ' + cream);
const bx = +html.match(/translate\(\$\{x\+([\d.]+)/)[1]; assert(mean(gone, .5, bx, -bx).every(v => v > 200) && mean(gone, .5, bx, -bx - 5.5).every(v => v < 60), 'X badge on the captured piece');
for (let i = 0; i < 64; i++) if (i !== own && i !== gone && R.name(i) !== C.to) assert(share(i, 21) < .1, 'unexpected ring on ' + R.name(i));
ok(`dot only on ${C.to}; plain line over ${C.path}; green ring on ${C.from}; broken ring and X on ${C.taken}`);

// 7. clean borders: the last pixel column is painted and the frame sprite has no cut shadow
for (let y = 460; y < 2110; y += 7) { const a = pic.at(1080, y), z = pic.at(1081, y); assert(a.every((v, j) => Math.abs(v - z[j]) < 12), 'last pixel column at y ' + y); }
const fr = decode(here('frame.png')); for (let k = 0; k < fr.W; k++) for (const [x, y] of [[k, 0], [k, fr.H - 1], [0, k], [fr.W - 1, k]]) assert.equal(fr.at(x, y)[3], 0, 'frame.png is cut at its border');
for (const n of [1, 2, 3]) { const c = decode(here(`cover-${n}.png`)); assert.deepEqual([c.W, c.H], [320, 320]); for (const [x, y] of [[0, 0], [319, 0], [0, 319], [319, 319], [300, 300]]) assert.equal(c.at(x, y)[3], 0, `cover-${n} has a shadow or a ground`); }
ok('last pixel column painted, no cut shadow in frame.png, covers 320 x 320 without ground');

// 8. the delivered picture is the picture of this page: draw it again and compare
const again = here('again.png'), sha = f => crypto.createHash('sha256').update(fs.readFileSync(f)).digest('hex');
try { execFileSync(process.env.PYTHON || 'python3', [here('../kit/shot.py'), here('index.html'), again], {encoding: 'utf8', timeout: 55000}); assert.equal(sha(png), sha(again), 'the delivered PNG is not the picture of this page'); }
finally { fs.rmSync(again, {force: true}); }
ok('a new drawing of the page is identical to the delivered PNG, sha256 ' + sha(png).slice(0, 16)); console.log('ALL PASS');
