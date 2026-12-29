// The public verifier never renders or uploads the input PDF. Only the server
// can attest to an issuance. Individual page matches cannot override a file mismatch.
export const maxBytes = 16 * 1024 * 1024;
const rgbBytes = 1190 * 1684 * 3;
type Bytes = Uint8Array<ArrayBuffer>;
export type Reference = { serial: string; page: number };
export type Receipt = Reference & { pages: number; issued_at: string; status: 'REGISTERED' | 'VERIFIED' | 'MISMATCH';
  text_sha256?: string; image_sha256?: string };
export function parseReference(fragment: string): Reference | null {
  const match = /^#([a-f0-9]{32})\/([1-9]|[12][0-9]|3[0-2])$/.exec(fragment);
  return match ? {serial: match[1], page: Number(match[2])} : null;
}
export function reportInfo(bytes: Bytes) {
  if (!bytes.length || bytes.length > maxBytes) return null;
  const prefix = new TextDecoder('latin1').decode(bytes.subarray(0, 80));
  const m = /^%PDF-1\.4\n%ABASTEVO-REPORT 1 ([a-f0-9]{32}) ([1-9]|[12][0-9]|3[0-2])\n/.exec(prefix);
  return m ? {serial: m[1], pages: Number(m[2])} : null;
}
async function digest(bytes: Bytes) {
  const raw = await crypto.subtle.digest('SHA-256', bytes);
  return [...new Uint8Array(raw)].map(n => n.toString(16).padStart(2,'0')).join('');
}
async function limited(stream: ReadableStream<Uint8Array>, max: number) {
  const reader = stream.getReader(), out = new Uint8Array(max);
  let size = 0;
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return out.subarray(0, size);
      if (size + value.byteLength > max) throw new Error('size');
      out.set(value, size); size += value.byteLength;
    }
  } finally { await reader.cancel(); }
}

export async function inspectPage(bytes: Bytes, ref: Reference, onImage?: (rgb: Bytes) => void) {
  const header = reportInfo(bytes);
  if (!header || header.serial !== ref.serial || ref.page < 1 || ref.page > header.pages) return null;
  // Latin-1 keeps every byte at the same offset. Match the writer's exact
  // ordered layers and lengths, without running a general PDF interpreter.
  const raw = new TextDecoder('latin1').decode(bytes);
  if (!raw.endsWith('%%EOF\n') || raw.indexOf('\n%ABASTEVO-REPORT', 10) !== -1) return null;
  let offset = raw.indexOf('\n', 10);
  let text: Bytes | undefined, image: Bytes | undefined;
  for (let i = 1; i <= header.pages; ++i) {
    for (const type of ['TEXT','IMAGE']) {
      const start = raw.indexOf('\n%ABASTEVO-',offset);
      if (start < 0) return null;
      const m = /^\n%ABASTEVO-(TEXT|IMAGE) ([1-9]\d?) ([1-9]\d{0,7})\nstream\n/.exec(raw.slice(start,start+72));
      if (!m || m[1] !== type || Number(m[2]) !== i) return null;
      const from = start + m[0].length, end = from + Number(m[3]);
      if (!raw.startsWith('\nendstream\n', end) || raw.slice(from,end).includes('\n%ABASTEVO-')) return null;
      if (i === ref.page) {
        if (type === 'TEXT') text = bytes.subarray(from,end);
        else image = bytes.subarray(from,end);
      }
      offset = end;
    }
  }
  if (!image || !text || raw.indexOf('\n%ABASTEVO-',offset) !== -1) return null;
  try {
    const pixels = await limited(new Blob([image]).stream().pipeThrough(new DecompressionStream('deflate')),rgbBytes);
    if (pixels.length !== rgbBytes) return null;
    const proof = {text: await digest(text), image: await digest(pixels)};
    onImage?.(pixels);
    return proof;
  } catch { return null; }
}
export async function requestProof(ref: Reference, bytes: Bytes | null, signal: AbortSignal, send = fetch): Promise<Receipt> {
  if (!parseReference('#'+ref.serial+'/'+ref.page) || (bytes && (!bytes.length || bytes.length > maxBytes))) throw new Error('input');
  const sha256 = bytes ? await digest(bytes) : undefined;
  const response = await send('/v1/reports/verify', {method: 'POST', credentials: 'omit', cache: 'no-store',
    redirect: 'error', referrerPolicy: 'no-referrer', headers: {'Content-Type':'application/json'},
    body: JSON.stringify({serial:ref.serial, page:ref.page, sha256}), signal});
  if (!response.body || !response.headers.get('Cache-Control')?.split(',').some(s => s.trim().toLowerCase()==='no-store')) throw new Error('unavailable');
  const data = JSON.parse(new TextDecoder().decode(await limited(response.body,4096)));
  if (response.status === 404 && data?.error?.code === 'NOT_FOUND') throw new Error('missing');
  if (response.status === 429) throw new Error('limited');
  const hash = (v: unknown) => typeof v==='string' && /^[a-f0-9]{64}$/.test(v);
  const plain = data?.text_sha256 === undefined && data?.image_sha256 === undefined;
  if (response.status !== 200 || data?.serial !== ref.serial || data.page !== ref.page ||
      !Number.isInteger(data.pages) || data.pages < ref.page || data.pages > 32 ||
      !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$/.test(data.issued_at) || !Number.isFinite(Date.parse(data.issued_at)) ||
      !(plain || hash(data.text_sha256) && hash(data.image_sha256)) ||
      (bytes ? data.status!=='VERIFIED' && data.status!=='MISMATCH' : data.status!=='REGISTERED')) throw new Error('unavailable');
  // Page digests describe the verified file only.
  if (data.status !== 'VERIFIED') { delete data.text_sha256; delete data.image_sha256; }
  return data;
}
