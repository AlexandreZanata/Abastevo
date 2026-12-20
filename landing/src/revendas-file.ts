import { basis, check, date, kmLabel, money, report, yearLabel, type Proposal } from './revendas-model.js';

// Fixed QR profile for the already validated, ASCII-only canonical proposal URL.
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

export function draw(canvas: HTMLCanvasElement, proposal: Proposal) {
  const { comparison: c, brand, url, expires_at, created_at } = proposal;
  const ctx = canvas.getContext('2d');
  check(ctx);
  const black = '#111416';
  const muted = '#40464a';
  const white = '#ffffff';
  const box = (x: number, y: number, width: number, height: number, color = black) => {
    ctx.fillStyle = color;
    ctx.fillRect(x, y, width, height);
  };
  const text = (value: string, x: number, y: number, width: number, size: number, weight = 700, color = black, right = false) => {
    ctx.fillStyle = color;
    ctx.textAlign = right ? 'right' : 'left';
    ctx.font = weight + ' ' + size + 'px "Source Sans 3", sans-serif';
    ctx.fillText(value, x, y, width);
  };
  const total = report(c, c.years * 12);
  const period = yearLabel(c.years);
  box(0, 0, 1080, 1350, white);
  text(brand, 54, 88, 744, 56);
  text(date(created_at), 1026, 82, 220, 34, 600, muted, true);
  text('Simulação de gasto com combustível ou energia', 54, 144, 972, 37, 600, muted);
  box(54, 190, 972, 242);
  text('DIFERENÇA EM ' + period.toUpperCase(), 92, 250, 542, 32, 700, white);
  text(kmLabel(c.km), 987, 250, 334, 34, 600, white, true);
  text(money(total.gap), 88, 344, 892, 98, 700, white);
  text(total.lower ? 'Menor gasto estimado no veículo ' + total.lower.toUpperCase() : 'Gasto estimado igual nos dois veículos',
    92, 397, 896, 37, 600, white);
  for (const key of ['a', 'b'] as const) {
    const y = key === 'a' ? 481 : 609;
    box(54, y, 72, 72, '#e8ecef');
    text(key.toUpperCase(), 77, y + 50, 39, 42);
    text(c[key].name, 154, y + 26, 860, 43);
    text(basis(c[key]), 154, y + 75, 864, 36, 600, muted);
  }
  const columns = [54, 450, 730, 1026];
  ['Período', 'Veículo A', 'Veículo B', 'Diferença'].forEach((label, i) =>
    text(label, columns[i], 772, 218, 33, 600, muted, i !== 0));
  box(54, 797, 972, 3);
  for (const [i, months] of [...new Set([1, 12, c.years * 12])].entries()) {
    const row = report(c, months);
    const y = 854 + i * 78;
    [months === 1 ? '1 mês' : yearLabel(months / 12), money(row.a), money(row.b), money(row.gap)].forEach((label, j) =>
      text(label, columns[j], y, j ? 252 : 158, 40, j === 3 ? 700 : 600, black, j !== 0));
    box(54, y + 22, 972, 2, '#c2c8cb');
  }
  text('Refaça a conta pelo QR Code', 54, 1110, 662, 46);
  text('Link até ' + date(expires_at) + ' ou até sua remoção.', 54, 1162, 694, 32, 600);
  text('Estimativa com valores informados pela loja.', 54, 1214, 692, 33, 600, muted);
  text('Exclui compra, manutenção e outros custos.', 54, 1255, 694, 33, 600, muted);
  text('abastevo.com.br/revendas', 54, 1310, 688, 35);
  qrMatrix(url).forEach((row, y) => row.forEach((bit, x) => {
    if (bit) box(774 + x * 6, 1070 + y * 6, 6, 6);
  }));
}

export function png(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => canvas.toBlob(file => file ? resolve(file) : reject(), 'image/png'));
}

// One A4 page, with the same opaque artwork as WhatsApp and a clickable QR.
// The proposal URL is canonical ASCII. No user-supplied text is parsed as PDF.
export function pdf(canvas: HTMLCanvasElement, url: string): Blob {
  check(/^https:\/\/abastevo\.com\.br\/revendas\/\?p=[0-9a-f-]{36}$/.test(url));
  const data = canvas.toDataURL('image/jpeg', .97);
  check(data.startsWith('data:image/jpeg;base64,'));
  const image = Uint8Array.from(atob(data.slice(data.indexOf(',') + 1)), c => c.charCodeAt(0));
  const chunks: BlobPart[] = [];
  const offsets: number[] = [];
  let length = 0;
  function bytes(data: Uint8Array<ArrayBuffer>) {
    chunks.push(data);
    length += data.byteLength;
  }
  function line(s: string) { bytes(new TextEncoder().encode(s + '\n')); }
  function start() { offsets.push(length); line(offsets.length + ' 0 obj'); }
  line('%PDF-1.4');
  bytes(new Uint8Array([37, 241, 242, 243, 244, 10]));
  start();
  line('<< /Type /Catalog /Pages 2 0 R >>\nendobj');
  start();
  line('<< /Type /Pages /Kids [3 0 R] /Count 1 >>\nendobj');
  start();
  line('<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Resources << /XObject << /Art 4 0 R >> >> /Contents 5 0 R /Annots [6 0 R] >>\nendobj');
  start();
  line('<< /Type /XObject /Subtype /Image /Width 1080 /Height 1350 /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /DCTDecode /Length ' + image.length + ' >>\nstream');
  bytes(image);
  line('\nendstream\nendobj');
  const content = 'q 560 0 0 700 17.5 71 cm /Art Do Q';
  start();
  line('<< /Length ' + content.length + ' >>\nstream\n' + content + '\nendstream\nendobj');
  start();
  line('<< /Type /Annot /Subtype /Link /Rect [410 82 552 225] /Border [0 0 0] /A << /S /URI /URI (' + url + ') >> >>\nendobj');
  const xref = length;
  line('xref\n0 7\n0000000000 65535 f ');
  for (const offset of offsets) line(String(offset).padStart(10, '0') + ' 00000 n ');
  line('trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n' + xref + '\n%%EOF');
  return new Blob(chunks, { type: 'application/pdf' });
}
