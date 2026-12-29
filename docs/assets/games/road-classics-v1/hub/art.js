/* Cover art of the games page: the same sprites of the games, larger and turned. */
const tile = (v, x, y, s, r, f, ink) => `<div class="t p" style="left:${x}px;top:${y}px;width:${s}px;height:${s}px;transform:rotate(${r}deg)"><img src="../2048/c${v}.png"><b style="font-size:${f}px;${ink ? `color:${ink};text-shadow:0 1px 0 #fff8` : ''}">${v}</b></div>`;
const spr = (src, x, y, w, r = 0) => `<img class="p" src="${src}" style="left:${x}px;top:${y}px;width:${w}px;transform:rotate(${r}deg)">`;
const G = { red: 'radial-gradient(130% 120% at 30% 0,#d2422f,#a92617 70%,#8d1c10)', blue: 'radial-gradient(130% 120% at 30% 0,#2a6596,#17456F 65%,#0e3050)', green: 'radial-gradient(130% 120% at 30% 0,#1c7a56,#0E5B3E 65%,#083a27)', yellow: 'radial-gradient(130% 120% at 30% 0,#ffc845,#eda616 65%,#cf860a)', wood: 'radial-gradient(130% 120% at 30% 0,#3a2a1e,#1d1510 70%,#120d0a)' };
const ART = {
  hero: `<div style="position:absolute;inset:0;background:${G.red};border-radius:74px 0 0 74px"></div>` + tile(1024, 26, 34, 80, -10, 23) + tile(512, 98, 12, 68, 8, 26) + tile(64, 102, 78, 64, -6, 31),
  g2048: { bg: G.red, html: tile(16, 26, 7, 66, -8, 32, '#3A1406') + tile(256, 88, 15, 74, 7, 28) },
  blocks: { bg: G.blue, html: spr('../blocks/cover-1.png', 42, 9, 104, -7) },
  solitaire: { bg: G.green, html: spr('../solitaire/cover-1.png', 32, 7, 124, -3) },
  checkers: { bg: G.yellow, dark: true, html: spr('../checkers/cover-2.png', 92, 19, 66, 10) + spr('../checkers/cover-1.png', 32, 7, 72, -8) },
  dominoes: { bg: G.wood, html: spr('../dominoes/cover-1.png', 200, 2, 47, 68) + spr('../dominoes/cover-2.png', 290, 1, 47, 104) }
};
