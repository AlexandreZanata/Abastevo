// Proves the position of index.html. 1) rules on the position itself, 2) replay of the whole game from the deal, 3) the page is drawn again and is the delivered picture, 4) edges of the picture and the cover art.
import fs from 'fs'; import crypto from 'crypto'; import path from 'path'; import {execFileSync} from 'child_process'; import {fileURLToPath} from 'url'; import zlib from 'zlib';
import {deck, start, play, options, copy, rank, suit, red, RANKS} from './rules.mjs';
const dir = path.dirname(fileURLToPath(import.meta.url)), html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const G = JSON.parse(html.match(/const GAME = (\{[\s\S]*?\n\});/)[1]); let bad = 0;
const ok = (c, m) => { console.log((c ? 'ok    ' : 'FAIL  ') + m); if (!c) bad++; }, eq = (a, b) => JSON.stringify(a) === JSON.stringify(b), last = a => a[a.length - 1];
// 1. the position
const founds = Object.entries(G.found).flatMap(([s, n]) => RANKS.slice(0, n).map(r => r + s)), shut = G.cols.flatMap(k => k.closed), open = G.cols.flatMap(k => k.open);
const all = [...G.stock, ...G.waste, ...founds, ...shut, ...open];
ok(all.length === 52, `counts add to 52: stock ${G.stock.length} + waste ${G.waste.length} + foundations ${founds.length} + closed ${shut.length} + open ${open.length}`);
ok(new Set(all).size === 52 && deck().every(c => all.includes(c)), '52 different cards, the whole deck');
ok(G.cols.length === 7 && G.cols.every(k => k.open.every((c, i) => !i || (rank(c) === rank(k.open[i - 1]) - 1 && red(c) !== red(k.open[i - 1])))), 'open runs go down by one and change colour');
ok(G.cols.every(k => k.open.length || !k.closed.length), 'closed cards only under an open card');
ok(G.cols.every((k, i) => k.closed.length <= i), 'no column has more closed cards than it was dealt');
ok(Object.values(G.found).every(n => n >= 0 && n <= 13), 'foundations go up in suit from the ace: ' + JSON.stringify(G.found));
ok(Object.values(G.found).includes(0) && Object.values(G.found).filter(Boolean).length > 1, 'some foundations started, at least one empty');
// 2. the marked move and the real game
const A = G.cols[G.hint.from - 1], B = G.cols[G.hint.to - 1], c = G.hint.card, onto = last(B.open), run = A.open.length - A.open.indexOf(c);
ok(A.open.includes(c) && rank(c) === rank(onto) - 1 && red(c) !== red(onto), `marked move ${c} on ${onto} is legal`);
ok(run === A.open.length && A.closed.length > 0, 'marked move takes the whole run and turns a closed card over');
const g = start(G.deal.split(' ')), log = G.log.split(' '); ok(new Set(G.deal.split(' ')).size === 52, 'the deal has 52 cards');
let up = 0, wc = 0, toF = 0; for (const t of log) { const n = g.cols.reduce((a, k) => a + k.closed.length, 0); play(g, t); up += n - g.cols.reduce((a, k) => a + k.closed.length, 0); wc += /^w\d$/.test(t); toF += t.endsWith('F'); }
ok(eq(g.cols, G.cols) && eq(g.stock, G.stock) && eq(g.waste, G.waste) && eq(g.found, G.found), `replay of ${log.length} legal moves from the deal ends in this position`);
ok(G.moves === log.length && G.moves === g.moves, `moves ${G.moves}`);
ok(G.points === toF * 10 + wc * 5 + up * 5 && G.points === g.points, `points ${G.points} = ${toF} to foundations x10 + ${wc} waste to column x5 + ${up} turned over x5`);
const [m, s] = G.time.split(':').map(Number), pace = (m * 60 + s) / G.moves; ok(pace > 2 && pace < 12, `time ${G.time} = ${pace.toFixed(1)} s for each move`);
let seed = 7; const rnd = () => (seed = seed * 48271 % 2147483647) / 2147483647, h0 = play(copy(g), `${G.hint.from}>${G.hint.to}x${run}`); let won = 0;
for (let n = 0; n < 3000 && !won; n++) { const h = copy(h0); for (let i = 0, idle = 0; i < 600 && idle < 60; i++) { const o = options(h); if (!o.length) break; const real = o.filter(t => t !== 'd' && t !== 'r'), t = real.length && rnd() > .06 ? (rnd() < .7 ? real[0] : real[rnd() * real.length | 0]) : last(o); idle = 'dr'.includes(t) ? idle + 1 : 0; play(h, t); if (Object.values(h.found).every(v => v === 13)) { won = h.moves; break; } } }
ok(won > 0, `the game can still be won after the marked move (one way ends at move ${won})`);
// 3. the picture: draw the page again, read what is on it, compare with the delivered file
const out = path.join(dir, '../screens/3-paciencia.png'), again = path.join(dir, 'tmp/check.png'); fs.mkdirSync(path.join(dir, 'tmp'), {recursive: true});
const says = execFileSync(process.env.PYTHON || 'python3', [path.join(dir, '../kit/shot.py'), path.join(dir, 'index.html'), again], {encoding: 'utf8'}), S = JSON.parse(says.match(/SCREEN (.*)/)[1]);
const tops = Object.entries(G.found).filter(([, n]) => n).map(([s, n]) => RANKS[n - 1] + s);
ok(!/PAGE ERROR|OVERFLOW/.test(says), 'page draws without errors or overflow');
ok(eq([...S.open].sort(), [last(G.waste), ...tops, ...open].sort()), `${S.open.length} open cards on the screen are the ones of the data`);
ok(S.shut === shut.length + 1 && +S.count === G.stock.length, 'closed cards and stock counter match'); ok(eq([...S.hint].sort(), [c, onto].sort()), 'the two marked cards are the ones of the move');
ok(eq(S.score, [String(G.points), G.time, String(G.moves)]), 'score cells match'); const sha = f => crypto.createHash('sha256').update(fs.readFileSync(f)).digest('hex');
ok(sha(out) === sha(again), 'delivered picture is the picture of this data, sha256 ' + sha(out).slice(0, 16));
ok(S.low <= S.tray - 5, `longest column ends at ${S.low} of the ${S.tray} dp of the tray, covered open cards show ${S.step} dp`);
// 4. pixels
function png(f) { // 8 bit RGB or RGBA, not interlaced
  const b = fs.readFileSync(f), w = b.readUInt32BE(16), h = b.readUInt32BE(20), n = b[25] === 6 ? 4 : 3, id = []; for (let p = 8; p < b.length; p += b.readUInt32BE(p) + 12) if (b.toString('latin1', p + 4, p + 8) === 'IDAT') id.push(b.subarray(p + 8, p + 8 + b.readUInt32BE(p)));
  const z = zlib.inflateSync(Buffer.concat(id)), L = w * n, d = Buffer.alloc(L * h);
  for (let y = 0; y < h; y++) for (let i = 0, t = z[y * (L + 1)]; i < L; i++) { const a = i < n ? 0 : d[y * L + i - n], u = y ? d[(y - 1) * L + i] : 0, c = i < n || !y ? 0 : d[(y - 1) * L + i - n], q = a + u - c, pa = Math.abs(q - a), pb = Math.abs(q - u), pc = Math.abs(q - c); d[y * L + i] = z[y * (L + 1) + 1 + i] + [0, a, u, (a + u) >> 1, pa <= pb && pa <= pc ? a : pb <= pc ? u : c][t]; }
  return {w, h, n, at: (x, y) => [...d.subarray((y * w + x) * n, (y * w + x) * n + n)]};
}
const P = png(out); ok(P.w === 1082 && P.h === 2402, `picture is ${P.w} x ${P.h}`);
let dark = 0; for (let y = 460; y < 2110; y++) if (P.at(1081, y)[1] < P.at(1080, y)[1] * .8) dark++; ok(!dark, 'the table reaches the last pixel column');
const C = png(path.join(dir, 'cover-1.png')), alpha = (x, y) => C.at(x, y)[3], range = n => [...Array(n).keys()];
ok(C.n === 4 && C.w === 340 && [[0, 0], [C.w - 1, 0], [0, C.h - 1], [C.w - 1, C.h - 1]].every(q => alpha(...q) === 0), `cover-1.png is ${C.w} x ${C.h} with a transparent ground`);
ok([range(C.w).map(x => alpha(x, 0)), range(C.w).map(x => alpha(x, C.h - 1)), range(C.h).map(y => alpha(0, y)), range(C.h).map(y => alpha(C.w - 1, y))].every(e => Math.max(...e) > 8), 'cover-1.png is cropped to its cards');
console.log(bad ? `${bad} FAILED` : 'ALL OK'); process.exit(bad ? 1 : 0);
