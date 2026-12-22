import { check, summary, type City } from './pauta-model.js';

// Fixed QR profile for the already validated, ASCII-only canonical fuel URL.
// Version 6, level L, byte mode, mask 0. Exactly two blocks, 68 data bytes
// and 18 Reed-Solomon correction bytes per block. No URL leaves this page.
function multiply(a: number, b: number): number {
  let result = 0;
  while (b) {
    if (b & 1) result ^= a;
    b >>>= 1;
    a = (a << 1) ^ (a & 128 ? 0x11d : 0);
  }
  return result;
}

function block(data: number[]): number[] {
  let polynomial = [1];
  let root = 1;
  for (let degree = 0; degree < 18; degree++) {
    const next = Array(polynomial.length + 1).fill(0);
    polynomial.forEach((coefficient, i) => {
      next[i] ^= coefficient;
      next[i + 1] ^= multiply(coefficient, root);
    });
    polynomial = next;
    root = multiply(root, 2);
  }
  const remainder = [...data, ...Array(18).fill(0)];
  for (let i = 0; i < data.length; i++) {
    const factor = remainder[i];
    polynomial.forEach((coefficient, j) => { remainder[i + j] ^= multiply(coefficient, factor); });
  }
  return [...data, ...remainder.slice(data.length)];
}

export function qrMatrix(url: string): number[][] {
  check(/^[!-~]{1,134}$/.test(url));
  const bytes = [0x40 | url.length >> 4];
  let nibble = url.length & 15;
  for (const c of url) {
    const byte = c.charCodeAt(0);
    bytes.push((nibble << 4) | byte >> 4);
    nibble = byte & 15;
  }
  bytes.push(nibble << 4); // 4-bit terminator completes the final byte.
  for (let i = 0; bytes.length < 136; i++) bytes.push(i % 2 ? 0x11 : 0xec);
  const left = block(bytes.slice(0, 68));
  const right = block(bytes.slice(68));
  const words = left.flatMap((v, i) => [v, right[i]]);

  const size = 41;
  const matrix: number[][] = Array.from({ length: size }, () => Array(size).fill(-1));
  for (let i = 0; i < size; i++) matrix[6][i] = matrix[i][6] = 1 - i % 2;
  for (const [x, y, radius] of [[3, 3, 4], [3, 37, 4], [37, 3, 4], [34, 34, 2]]) {
    for (let dy = -radius; dy <= radius; dy++) {
      for (let dx = -radius; dx <= radius; dx++) {
        const distance = Math.max(Math.abs(dx), Math.abs(dy));
        if (matrix[y + dy]?.[x + dx] === undefined) continue;
        matrix[y + dy][x + dx] = Number(radius === 2 ? distance !== 1 : distance !== 2 && distance !== 4);
      }
    }
  }
  for (let i = 0; i < 15; i++) {
    const format = (0x77c4 >> i) & 1;
    if (i < 8) {
      matrix[i < 6 ? i : i + 1][8] = format;
      matrix[8][40 - i] = format;
    } else {
      matrix[8][i === 8 ? 7 : 14 - i] = format;
      matrix[26 + i][8] = format;
    }
  }
  matrix[33][8] = 1;
  let bit = 0;
  let upwards = true;
  for (let column = size - 1; column > 0; column -= 2) {
    if (column === 6) column--;
    for (let row = 0; row < size; row++) {
      const y = upwards ? size - 1 - row : row;
      for (const x of [column, column - 1]) {
        if (matrix[y][x] !== -1) continue;
        const value = ((words[bit >> 3] ?? 0) >> (7 - bit % 8)) & 1;
        matrix[y][x] = value ^ Number((x + y) % 2 === 0);
        bit++;
      }
    }
    upwards = !upwards;
  }
  check(bit === 172 * 8 + 7);
  return matrix;
}

export function drawCard(canvas: HTMLCanvasElement, city: City, liters: number, brand: string) {
  const ctx = canvas.getContext('2d');
  if (!ctx) return;
  const price = summary(city, liters);
  const text = (s: string, x: number, y: number, size: number, color = '#fff', width = 950, weight = 800) => {
    ctx.fillStyle = color;
    ctx.font = weight + ' ' + size + 'px Manrope, sans-serif';
    ctx.fillText(s, x, y, width);
  };
  const mint = '#79f4bd';
  const navy = '#0b1849';
  const gradient = ctx.createLinearGradient(0, 0, 1080, 1050);
  gradient.addColorStop(0, navy);
  gradient.addColorStop(1, '#0042c5');
  ctx.fillStyle = gradient;
  ctx.fillRect(0, 0, 1080, 1350);
  ctx.lineWidth = 3;
  ctx.strokeStyle = '#ffffff18';
  for (let i = 0; i < 15; i++) {
    ctx.beginPath();
    ctx.moveTo(1110, 630 - i * 15);
    ctx.bezierCurveTo(790 - i * 8, 500, 1140 - i * 17, 280, 885 - i * 10, 176 - i * 9);
    ctx.bezierCurveTo(792 - i * 11, 127 - i * 10, 845 - i * 12, 39 - i * 8, 834 - i * 13, -10);
    ctx.stroke();
  }
  ctx.strokeStyle = mint;
  ctx.lineWidth = 13;
  ctx.beginPath();
  ctx.moveTo(1120, 621);
  ctx.bezierCurveTo(890, 557, 1030, 414, 935, 319);
  ctx.stroke();
  for (const radius of [24, 14]) {
    ctx.fillStyle = radius === 24 ? '#fff' : mint;
    ctx.beginPath();
    ctx.arc(934, 318, radius, 0, Math.PI * 2);
    ctx.fill();
  }
  ctx.fillRect(64, 66, 10, 42);
  text(brand || 'Prévia · Abastevo Pauta', 94, 101, 38, '#fff', 505);
  text(price.date, 624, 97, 32, '#fff', 392);
  ctx.fillStyle = '#ffffff40';
  ctx.fillRect(64, 154, 952, 2);
  text('GASOLINA COMUM     /     ' + city.uf, 65, 247, 36, mint);
  text(city.name, 59, 365, 94, '#fff', 800);
  text(price.spread, 54, 575, 168, mint, 915);
  text('de diferença em ' + liters + ' litros', 64, 671, 59, '#fff', 945, 700);
  text('entre os extremos da amostra de ' + city.count + ' postos.', 65, 737, 37, '#eff5ff', 945, 600);
  ctx.fillStyle = '#ffffff50';
  ctx.fillRect(64, 803, 952, 2);
  ctx.fillRect(538, 847, 2, 133);
  text('MENOR PREÇO', 64, 882, 32, '#c0d3ff');
  text('MAIOR PREÇO', 600, 882, 32, '#c0d3ff');
  text(price.low + ' / L', 64, 966, 60, '#fff', 406);
  text(price.high + ' / L', 600, 966, 60, '#fff', 406);
  ctx.fillStyle = mint;
  ctx.fillRect(0, 1034, 1080, 10);
  ctx.fillStyle = '#fff';
  ctx.fillRect(0, 1044, 1080, 306);
  text('Confira os postos da cidade', 64, 1136, 48, navy, 715);
  text('abastevo.com.br', 64, 1201, 46, '#0042c5');
  text('Fonte: ANP  ·  Cálculo: Abastevo', 64, 1264, 31, '#394c70');
  text('Pesquisa semanal. Os preços podem mudar.', 64, 1305, 30, '#394c70', 715, 600);
  ctx.fillStyle = navy;
  const qr = qrMatrix(city.url);
  qr.forEach((row, y) => row.forEach((value, x) => {
    if (value) ctx.fillRect(812 + x * 5, 1092 + y * 5, 5, 5);
  }));
}
