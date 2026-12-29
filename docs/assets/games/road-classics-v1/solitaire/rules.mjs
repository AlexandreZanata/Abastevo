// Klondike, draw one, any number of passes through the stock. Cards are 'Ks', '10h': rank + suit (s h d c).
// Written scoring rule of this screen (only gains, no time penalty):
//   +10 each card that goes to a foundation, +5 each card that goes from the waste to a column, +5 each closed card turned over.
// Moves: turning one stock card, turning the waste back into the stock and moving a card or a run each count 1.
export const RANKS = ['A', '2', '3', '4', '5', '6', '7', '8', '9', '10', 'J', 'Q', 'K'], SUITS = ['s', 'h', 'd', 'c'];
export const rank = c => RANKS.indexOf(c.slice(0, -1)) + 1, suit = c => c.slice(-1), red = c => 'hd'.includes(suit(c));
export const deck = () => SUITS.flatMap(s => RANKS.map(r => r + s));
export const fits = (c, onto) => onto ? red(c) !== red(onto) && rank(c) === rank(onto) - 1 : rank(c) === 13;
// deal[0..27] go to the columns row by row, the rest is the stock (last one is drawn first)
export function start(deal) {
  const cols = Array.from({length: 7}, () => ({closed: [], open: []})); let i = 0;
  for (let r = 0; r < 7; r++) for (let k = r; k < 7; k++) (k === r ? cols[k].open : cols[k].closed).push(deal[i++]);
  return {cols, stock: deal.slice(28), waste: [], found: {s: 0, h: 0, d: 0, c: 0}, points: 0, moves: 0};
}
// Move tokens: 'd' draw, 'r' turn the waste back, 'wF' waste to foundation, 'w4' waste to column 4, '3F' column to foundation, '3>5x2' two cards from column 3 to 5
export function play(g, t) {
  const no = m => { throw Error(`illegal move ${t}: ${m}`); }, last = a => a[a.length - 1];
  const turn = k => { if (!k.open.length && k.closed.length) { k.open.push(k.closed.pop()); g.points += 5; } };
  const up = c => { if (!c || rank(c) !== g.found[suit(c)] + 1) no('foundation'); g.found[suit(c)]++; g.points += 10; };
  if (t === 'd') { if (!g.stock.length) no('empty stock'); g.waste.push(g.stock.pop()); }
  else if (t === 'r') { if (g.stock.length || !g.waste.length) no('stock not empty'); g.stock = g.waste.reverse(); g.waste = []; }
  else if (t === 'wF') { up(last(g.waste)); g.waste.pop(); }
  else if (t[0] === 'w') { const k = g.cols[t[1] - 1], c = last(g.waste); if (!c || !fits(c, last(k.open))) no('column'); k.open.push(g.waste.pop()); g.points += 5; }
  else if (t[1] === 'F') { const k = g.cols[t[0] - 1]; up(last(k.open)); k.open.pop(); turn(k); }
  else { const [, a, b, n] = t.match(/^(\d)>(\d)x(\d+)$/), A = g.cols[a - 1], B = g.cols[b - 1]; if (+n > A.open.length) no('run'); const run = A.open.slice(-n); if (!fits(run[0], last(B.open))) no('column'); A.open.splice(-n); B.open.push(...run); turn(A); }
  g.moves++; return g;
}
export const copy = g => ({...g, cols: g.cols.map(k => ({closed: [...k.closed], open: [...k.open]})), stock: [...g.stock], waste: [...g.waste], found: {...g.found}});
// sensible moves of a person: no going back, whole runs only
export function options(g) {
  const o = [], last = a => a[a.length - 1], w = last(g.waste), can = c => c && rank(c) === g.found[suit(c)] + 1;
  g.cols.forEach((k, i) => { if (can(last(k.open))) o.push(`${i + 1}F`); });
  if (can(w)) o.push('wF');
  g.cols.forEach((a, i) => { if (a.open.length && !(rank(a.open[0]) === 13 && !a.closed.length)) for (let j = 0; j < 7; j++) if (j !== i && fits(a.open[0], last(g.cols[j].open)) && (a.closed.length || g.cols[j].open.length)) { o.push(`${i + 1}>${j + 1}x${a.open.length}`); } });
  if (w) g.cols.forEach((k, j) => { if (fits(w, last(k.open))) o.push(`w${j + 1}`); });
  o.push(g.stock.length ? 'd' : g.waste.length ? 'r' : ''); return o.filter(Boolean);
}
