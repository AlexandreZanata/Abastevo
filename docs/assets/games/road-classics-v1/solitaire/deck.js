/* The road deck. Every card is flat vector art in a 240 x 378 box, the same drawing at 52 px in the game and at 240 px on the sheet.
   Top strip (0-156, 34 dp in the game) = rank + suit, so a covered card shows its whole index and nothing else. */
const Deck = (() => {
  const W = 240, H = 378, RED = '#C4200F', INK = '#17120E', LINE = '#1A0E08';
  const isRed = s => s === 'h' || s === 'd', col = s => isRed(s) ? RED : INK;
  // suits in a -50..50 box: round heart, hollow-sided diamond, spade with one body, club with three separate lobes
  const SUIT = {
    h: 'M0 48C-9 30-49 10-49-18C-49-38-36-47-24-47C-12-47-3-39 0-27C3-39 12-47 24-47C36-47 49-38 49-18C49 10 9 30 0 48Z',
    d: 'M0-52C8-32 22-14 40 0C22 14 8 32 0 52C-8 32-22 14-40 0C-22-14-8-32 0-52Z',
    s: 'M0-52C7-34 47-14 47 13C47 29 36 37 25 37C15 37 8 32 4 25C5 36 11 45 20 50L-20 50C-11 45-5 36-4 25C-8 32-15 37-25 37C-36 37-47 29-47 13C-47-14-7-34 0-52Z',
    c: 'M0-51A23 23 0 0 1 14-10L9-4L10-2A23 23 0 1 1 6 22C7 34 12 44 22 50L-22 50C-12 44-7 34-6 22A23 23 0 1 1-10-2L-9-4L-14-10A23 23 0 0 1 0-51Z'
  };
  const mark = (s, x, y, h, fill = col(s), extra = '') => `<path transform="translate(${x} ${y}) scale(${h / 100})" d="${SUIT[s]}" fill="${fill}" ${extra}/>`;

  function index(r, s) {
    const c = col(s), ten = r === '10';
    // the ten is the only rank with two digits: set tighter and 20 % narrower, not squeezed
    return `<text ${ten ? 'transform="translate(5 114) scale(.8 1)" letter-spacing="-11"' : `x="${r === 'A' ? 15 : 13}" y="${r === 'Q' ? 107 : 117}"`} font-family="Letreiro" font-weight="700" font-size="${r === 'Q' ? 124 : ten ? 125 : 140}" fill="${c}">${r}</text>` + mark(s, ten ? 187 : 182, 70, ten ? 77 : 90);
  }
  // one large mark in the space under the strip, nothing around it
  const number = (r, s) => mark(s, 120, 264, r === 'A' ? 176 : 150);

  // ---- people of the road: half figures in a box x -106..106, y -116..0, thick dark contour
  const o = (d, fill, w = 5.5) => `<path d="${d}" fill="${fill}" stroke="${LINE}" stroke-width="${w}" stroke-linejoin="round" stroke-linecap="round"/>`;
  const l = (d, c = LINE, w = 5) => `<path d="${d}" fill="none" stroke="${c}" stroke-width="${w}" stroke-linecap="round" stroke-linejoin="round"/>`;
  const e = (x, y, rx, ry, fill, w = 0) => `<ellipse cx="${x}" cy="${y}" rx="${rx}" ry="${ry}" fill="${fill}"${w ? ` stroke="${LINE}" stroke-width="${w}"` : ''}/>`;
  const eye = (x, y) => e(x, y, 5.2, 6.2, LINE) + e(x - 1.6, y - 2.2, 1.7, 1.9, '#fff');

  // Valete: fuel station attendant, cream shirt with a navy collar, plain cap with a painted flower (no company sign), nozzle held up like a halberd
  const jack = () => {
    const skin = '#B9713F', shade = '#93532A';
    return o('M-104 24C-104-8-88-24-58-30L10-30C36-24 50-8 52 24Z', '#F7EBCF') +
      l('M-84 4L-84 24M34 4L34 24', '#17456F', 5) + l('M-92-2C-88-12-80-18-70-21M42-2C38-12 30-18 22-21', '#17456F', 6) +
      o('M-42-44L-42-24C-34-10-14-10-6-24L-6-44Z', shade) +
      o('M-42-30L-60-26L-40 2L-24-14L-8 2L12-26L-6-30L-24-12Z', '#17456F', 5) +
      e(-58, -60, 8, 10, skin, 5) + e(10, -60, 8, 10, skin, 5) +
      o('M-56-84C-58-50-50-24-24-24C2-24 10-50 8-84Z', skin) +
      l('M-56-74L-56-62M8-74L8-62', '#2A1509', 8) +
      eye(-38, -61) + eye(-10, -61) + l('M-46-72C-42-76-35-76-31-73M-17-73C-13-76-6-76-2-72', '#2A1509', 5) +
      l('M-24-58C-27-52-28-48-23-47', shade, 4.5) +
      o('M-38-41C-30-36-18-36-10-41C-12-31-36-31-38-41Z', '#fff', 3.6) +
      o('M-60-84C-62-104-46-114-24-114C-2-114 14-104 12-84Z', '#C7301E') +
      [0, 72, 144, 216, 288].map(a => `<ellipse cx="-24" cy="-107" rx="3" ry="4" fill="#F7EBCF" transform="rotate(${a} -24 -102.4)"/>`).join('') + e(-24, -102.4, 2.4, 2.4, '#F4B223') +
      o('M-66-82C-50-94 2-94 18-82C20-74 12-73 4-76C-14-82-34-82-52-76C-60-73-68-74-66-82Z', '#17456F') +
      // nozzle
      l('M72 26C72 10 72 0 72-12', LINE, 19) + l('M72 26C72 10 72 0 72-12', '#3b3431', 9) +
      l('M66-66C64-84 68-98 84-104', LINE, 19) + l('M66-66C64-84 68-98 84-104', '#DDE3E4', 9) +
      o('M52-72L82-72C88-72 90-66 88-60L82-16C81-10 76-8 72-8L66-8C61-8 58-12 58-18L56-44L50-56C46-64 46-72 52-72Z', '#F4B223') +
      l('M88-54C102-50 104-26 90-14', LINE, 13) + l('M88-54C102-50 104-26 90-14', '#C7301E', 5) +
      l('M58-61L78-61', LINE, 4.5) +
      o('M42-32C42-40 50-42 60-40L82-36C88-34 88-27 83-25C88-22 87-15 81-14C85-10 82-4 76-4L56-3C46-3 40-10 41-18Z', skin, 5) + l('M64-26L82-25M64-15L80-14', LINE, 3.6);
  };
  // Dama: truck driver, scarf with dots, braid, steering wheel held up like a mirror
  const queen = () => {
    const skin = '#A5663C', shade = '#7C4524', hair = '#3B2016';
    const wheel = `<circle cx="64" cy="-60" r="32" fill="none" stroke="${LINE}" stroke-width="20"/><circle cx="64" cy="-60" r="32" fill="none" stroke="#F7EBCF" stroke-width="9"/>` +
      ['M64-60L64-32', 'M64-60L39-71', 'M64-60L89-71'].map(d => l(d, LINE, 15) + l(d, '#DDE3E4', 6)).join('') + e(64, -60, 11, 11, '#C7301E', 5);
    return o('M-2-30C14-34 22-60 14-84L-62-84C-72-58-66-36-52-26Z', hair) +
      o('M-104 24C-104-6-88-20-58-26L8-26C34-20 48-6 50 24Z', '#17639B') +
      l('M-88 24L-84 4M36 24L32 4', '#0b3354', 5) +
      o('M-42-42L-42-24C-34-8-14-8-6-24L-6-42Z', shade) +
      o('M-42-28L-62-24L-44 6L-24-10L-4 6L14-24L-6-28L-24-10Z', '#F7EBCF', 5) +
      wheel +
      o('M-56-82C-58-48-48-22-24-22C0-22 10-48 8-82Z', skin) +
      eye(-38, -58) + eye(-10, -58) + l('M-43-60L-49-62M-5-60L1-62', LINE, 3.4) + l('M-47-75C-43-80-35-80-31-77M-17-77C-13-80-5-80-1-75', hair, 4.5) +
      l('M-24-55C-27-49-28-46-23-45', shade, 4.5) +
      `<path d="M-40-40C-33-42-28-42-24-40C-20-42-15-42-8-40C-13-27-35-27-40-40Z" fill="#D8301C" stroke="${LINE}" stroke-width="3"/>` + l('M-35-38C-28-34-20-34-13-38', LINE, 2.6) +
      // scarf and knot
      o('M-63-72C-67-101-48-114-24-114C0-114 19-101 15-72C5-81-9-85-24-85C-39-85-53-81-63-72Z', '#F4B223') +
      [[-48, -91], [-24, -94], [0, -91], [-36, -104], [-11, -104]].map(([x, y]) => e(x, y, 3.8, 3.8, '#C7301E')).join('') +
      o('M-62-80C-76-92-92-92-98-84C-92-78-94-70-88-64C-80-64-70-68-62-74Z', '#F4B223', 5) + e(-64, -77, 7.5, 7.5, '#F4B223', 5) +
      // braid over the shoulder
      [[-66, -52, 11, 10], [-71, -35, 12, 10.5], [-74, -17, 12, 10.5]].map(a => e(...a, hair, 5)).join('') + l('M-72-50L-62-54M-77-33L-66-37M-80-15L-69-19', '#9a6543', 3.8) + o('M-85-7L-64-7L-62 2L-86 2Z', '#C7301E', 4.5) + o('M-84 3L-64 3L-70 20L-80 20Z', hair, 4.5) +
      e(-56, -37, 5.2, 6.5, '#F4B223', 3.6) + e(8, -37, 5.2, 6.5, '#F4B223', 3.6) +
      o('M30-20C28-30 38-36 48-34L66-31C73-29 72-21 67-20C71-16 69-9 63-9L58 10L34 10Z', skin, 5) + l('M52-23L66-21M51-13L63-11', LINE, 3.6);
  };
  // Rei: truck driver with a big beard, crown = radiator grille with two headlights, gear stick as a sceptre
  const king = () => {
    const skin = '#E0A06C', shade = '#B87644', beard = '#EFE6D6', bs = '#B9AC97';
    const grille = o('M-68-78L-74-112L-54-100L-40-116L-22-102L-4-116L10-100L30-112L24-78Z', '#F4B223') + o('M-52-80L-54-96L10-96L8-80Z', '#2a1a10', 4) + ['-44', '-33', '-22', '-11', '0'].map(x => l(`M${x}-93L${x}-83`, '#FFE7A6', 5)).join('') +
      e(-64, -86, 9.5, 9.5, '#FFF8E2', 5) + e(20, -86, 9.5, 9.5, '#FFF8E2', 5) + [-64, 20].map(x => `<circle cx="${x}" cy="-86" r="4.6" fill="#FFE08A" stroke="#D9951A" stroke-width="2.4"/>`).join('');
    return o('M-106 24C-106-8-90-26-58-32L14-32C42-26 56-8 58 24Z', '#C7301E') +
      l('M-80 24L-76-14M32 24L28-14M-96 6L-60 6', '#6e130a', 5) + l('M12 8L48 8', '#6e130a', 5) +
      e(-58, -60, 7.5, 9.5, skin, 5) + e(14, -60, 7.5, 9.5, skin, 5) +
      o('M-56-82C-58-50-50-24-22-24C6-24 14-50 12-82Z', skin) +
      o('M-58-62C-66-30-54 10-22 16C10 10 22-30 14-62C10-50 4-46-4-47C-12-52-32-52-40-47C-48-46-54-50-58-62Z', beard) +
      l('M-44-24C-42-12-36-4-30 0M0-24C-2-12-8-4-14 0M-22-18L-22 4', bs, 4.5) +
      o('M-22-47C-32-54-46-48-50-37C-40-33-30-34-22-40C-14-34-4-33 6-37C2-48-12-54-22-47Z', '#fff', 4.4) +
      o('M-30-33C-26-29-18-29-14-33C-16-25-28-25-30-33Z', '#B5301F', 3) +
      eye(-37, -63) + eye(-7, -63) + l('M-49-72C-43-77-34-76-30-72M-14-72C-10-76-1-77 5-72', bs, 7) +
      l('M-22-63C-26-56-27-52-21-51', shade, 4.5) + grille +
      l('M76 26L76-70', LINE, 17) + l('M76 26L76-70', '#DDE3E4', 7) + e(76, -86, 20, 20, '#17456F', 5.5) + l('M67-94L67-78M76-94L76-78M85-94L85-78M67-86L85-86', '#F7EBCF', 3.8) +
      o('M50-22C48-32 58-37 68-35L90-32C97-30 96-23 91-21C96-18 95-11 89-10C92-5 88 0 82 0L62 1C54 1 49-6 49-13Z', skin, 5) + l('M72-22L90-21M72-11L88-10', LINE, 3.6);
  };
  const FIG = {J: jack, Q: queen, K: king};
  function court(r, s) {
    const y0 = 158, y1 = 366, bg = isRed(s) ? ['#F6D489', '#EFC262'] : ['#A9D3C0', '#86BFA6'];
    let rays = ''; for (let i = 0; i < 24; i++) { const a = i * 15 * Math.PI / 180, b = a + 7.5 * Math.PI / 180; rays += `M0 0L${(Math.cos(a) * 180).toFixed(1)} ${(Math.sin(a) * 180).toFixed(1)}L${(Math.cos(b) * 180).toFixed(1)} ${(Math.sin(b) * 180).toFixed(1)}Z`; }
    const half = `<g clip-path="url(#dk-half)"><g transform="translate(0 3) scale(.87)">${FIG[r]()}</g></g>`;
    const sash = `<path d="M-112 25L112-9L112 9L-112 43Z" transform="translate(0 -17)" fill="${LINE}"/><path d="M-112 14L112-20" transform="translate(0 3)" stroke="#F4B223" stroke-width="9"/>` + [-84, -56, -28, 0, 28, 56, 84].map(x => `<circle cx="${x}" cy="${(-x * 34 / 224).toFixed(1)}" r="2.6" fill="${isRed(s) ? RED : INK}"/>`).join('');
    return `<svg x="12" y="${y0}" width="216" height="${y1 - y0}" viewBox="-108 -104 216 208"><rect x="-108" y="-116" width="216" height="232" fill="${bg[0]}"/><path d="${rays}" fill="${bg[1]}"/>${half}<g transform="rotate(180)">${half}</g>${sash}</svg>` +
      `<rect x="12" y="${y0}" width="216" height="${y1 - y0}" rx="9" fill="none" stroke="${col(s)}" stroke-width="5"/>`;
  }
  const face = c => { const r = c.slice(0, -1), s = c.slice(-1); return `<svg class="art" viewBox="0 0 ${W} ${H}">${index(r, s)}${'JQK'.includes(r) ? court(r, s) : number(r, s)}</svg>`; };

  // back: red with a gold line and the diagonal lattice of old card backs in a darker red, the same turned upside down
  function back() {
    let net = ''; for (let i = -9; i <= 9; i++) net += `M${120 + i * 33 - 165} 24L${120 + i * 33 + 165} 354M${120 + i * 33 + 165} 24L${120 + i * 33 - 165} 354`;
    return `<svg class="art" viewBox="0 0 ${W} ${H}"><rect x="13" y="13" width="214" height="352" rx="15" fill="#C7301E"/><path d="${net}" clip-path="url(#dk-back)" fill="none" stroke="#A3200F" stroke-width="5"/>` +
      `<rect x="21" y="21" width="198" height="336" rx="10" fill="none" stroke="#F4B223" stroke-width="4"/></svg>`;
  }
  const defs = `<svg width="0" height="0" style="position:absolute"><clipPath id="dk-half"><path d="M-108-116L108-116L108-16L-108 17Z"/></clipPath><clipPath id="dk-back"><rect x="21" y="21" width="198" height="336" rx="10"/></clipPath></svg>`;
  return {W, H, SUIT, face, back, mark, defs, isRed, RED, INK};
})();
