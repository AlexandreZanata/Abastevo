/* Attachments of a report (B-BR-HELP-03 and -05): pictures become JPEG on this
 * computer; every file is declared by size and SHA-256, sent in parts that
 * resume, and used only after the server processed it.
 */
import { Failure, Notice } from './account-forms.js';
import { check, fit, parseFile, parseUpload, PART_BYTES, PICTURE_BYTES, RECORDING_BYTES, type Upload } from './chamados-model.js';

export const REFUSED = 'O arquivo foi recusado e apagado. Use uma foto ou uma gravação de tela em MP4, com vídeo H.264 ou HEVC e, se houver som, AAC, de até 90 segundos e 20 MB.';
const PARTIAL = 'O envio não terminou. Envie de novo para continuar de onde parou.';
const SLOW = 'O arquivo ainda está em processamento. Espere um pouco e envie de novo.';
const UNREADABLE = 'Este navegador não abre essa imagem. Salve como JPEG ou PNG e escolha de novo.';
const ONLY = 'Só aceitamos fotos e gravações de tela em MP4. Converta o vídeo para MP4 e escolha de novo.';

export interface Attachment {
  name: string;
  kind: 'PICTURE' | 'RECORDING';
  blob: Blob;
  /** Kept across retries, so the same file resumes and is never stored twice. */
  token: string;
  fileId: string;
  state: 'waiting' | 'ready' | 'refused';
  sha256?: string;
  preview?: HTMLCanvasElement;
}

/** What the sending needs from the page. */
export interface Ports {
  post(path: string, body: object): Promise<unknown>;
  put(path: string, bytes: Blob): Promise<{ status: number; retryAfter: number }>;
  wait(milliseconds: number): Promise<void>;
  hash(blob: Blob): Promise<string>;
  token(): string;
  signal?: AbortSignal;
}

export async function sha256(blob: Blob): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer());
  return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
}

type Outcome = 'sent' | 'renew' | 'gone';

async function sendPart(path: string, bytes: Blob, ports: Ports): Promise<Outcome> {
  let drops = 0;
  let remaining = 90;
  let backoff = 2;
  while (true) {
    let answer;
    try {
      answer = await ports.put(path, bytes);
    } catch (error) {
      if (ports.signal?.aborted || ++drops >= 4) throw error;
      await ports.wait(drops * 2000);
      continue;
    }
    if (answer.status === 204) return 'sent';
    // The address expired, or the file already left the reservation.
    if (answer.status === 403 || answer.status === 409) return 'renew';
    if (answer.status === 404) return 'gone';
    const busy = answer.status === 429 || answer.status >= 500;
    // As on Android, cap our backoff, never the server's Retry-After.
    if (!busy || remaining <= 0 || answer.retryAfter > remaining) {
      throw new Failure(answer.status, '', answer.retryAfter);
    }
    const pause = Math.max(answer.retryAfter, Math.min(backoff, remaining));
    await ports.wait(pause * 1000);
    remaining -= pause;
    backoff = Math.min(30, backoff * 2);
  }
}

async function sendParts(item: Attachment, upload: Upload, ports: Ports, progress: (text: string) => void): Promise<Outcome> {
  let done = upload.parts.filter((part) => part.received).length;
  for (const part of upload.parts) {
    if (part.received) continue;
    if (!part.url) return 'renew';
    progress('Enviando… ' + Math.floor(done * 100 / upload.parts.length) + '%');
    const start = part.index * PART_BYTES;
    const bytes = item.blob.slice(start, start + part.length);
    check(bytes.size === part.length);
    const outcome = await sendPart(part.url, bytes, ports);
    if (outcome !== 'sent') return outcome;
    done++;
  }
  return 'sent';
}

/** Processing runs apart from the request; wait for it for two minutes. */
async function settle(item: Attachment, first: string, ports: Ports, progress: (text: string) => void): Promise<void> {
  let state = first;
  for (let waited = 0, step = 1000; state === 'UPLOADED' && waited < 120_000; waited += step, step = Math.min(step + 1000, 5000)) {
    progress('Em processamento…');
    await ports.wait(step);
    state = parseFile(await ports.post('helpdesk/files/' + item.fileId + '/status', {})).state;
  }
  if (state === 'READY') {
    item.state = 'ready';
    progress('Pronto');
    return;
  }
  if (state === 'REFUSED' || state === 'REMOVED') {
    item.state = 'refused';
    throw new Notice(REFUSED);
  }
  throw new Notice(state === 'UPLOADED' ? SLOW : PARTIAL);
}

/** Takes one file from this computer to READY. Calling it again after a
 *  failure reserves with the same token and sends only the missing parts. */
export async function deliver(item: Attachment, ports: Ports, progress: (text: string) => void): Promise<void> {
  if (item.state === 'ready') return;
  if (item.state === 'refused') throw new Notice(REFUSED);
  item.sha256 ??= await ports.hash(item.blob);
  for (let round = 0; round < 3; round++) {
    const upload = parseUpload(await ports.post('helpdesk/files',
      { client_token: item.token, kind: item.kind, bytes: item.blob.size, sha256: item.sha256 }));
    item.fileId = upload.file_id;
    let state = upload.state;
    if (state === 'RESERVED') {
      const outcome = await sendParts(item, upload, ports, progress);
      // The reservation no longer exists: a new one needs a new token.
      if (outcome === 'gone') item.token = ports.token();
      if (outcome !== 'sent') continue;
      progress('Conferindo o envio…');
      try {
        state = parseFile(await ports.post('helpdesk/files/' + upload.file_id + '/complete', {})).state;
      } catch (error) {
        // 409: a part is missing; the next reservation says which one.
        if (error instanceof Failure && error.status === 409) continue;
        throw error;
      }
    }
    return settle(item, state, ports, progress);
  }
  throw new Notice(PARTIAL);
}

/** True when a message was refused in a way its files can cause: an earlier
 *  try whose answer was lost already used them, or the server deleted them
 *  unused after a day. They then go again under new tokens. */
export function sendAgain(error: unknown, items: Attachment[], token: () => string): boolean {
  const code = error instanceof Failure ? error.code : '';
  if (!items.length || (code !== 'helpdesk.conflict' && code !== 'helpdesk.not-found')) return false;
  for (const item of items) {
    if (item.state === 'refused') continue;
    Object.assign(item, { state: 'waiting', token: token(), fileId: '' });
  }
  return true;
}

function draw(source: ImageBitmap, width: number, height: number): HTMLCanvasElement {
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext('2d');
  if (!context) throw new Notice(UNREADABLE);
  // Transparent areas would turn black in a JPEG.
  context.fillStyle = '#fff';
  context.fillRect(0, 0, width, height);
  context.drawImage(source, 0, 0, width, height);
  return canvas;
}

/** Any image this browser opens becomes a JPEG within the limits. Drawing it
 *  again also drops the location and other data that a photo file carries. */
async function picture(file: Blob): Promise<{ blob: Blob; preview: HTMLCanvasElement }> {
  if (file.size > 50 << 20) throw new Notice('A imagem é grande demais. Reduza e escolha de novo.');
  let bitmap: ImageBitmap;
  try {
    bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' });
  } catch {
    throw new Notice(UNREADABLE);
  }
  try {
    for (let scale = 1; scale > 0.2; scale *= 0.75) {
      const target = fit(bitmap.width * scale, bitmap.height * scale);
      const canvas = draw(bitmap, target.width, target.height);
      for (const quality of [0.9, 0.75]) {
        const blob = await new Promise<Blob | null>((done) => canvas.toBlob(done, 'image/jpeg', quality));
        if (blob?.type === 'image/jpeg' && blob.size <= PICTURE_BYTES) {
          const small = Math.min(1, 160 / Math.max(target.width, target.height));
          return { blob, preview: draw(bitmap, Math.ceil(target.width * small), Math.ceil(target.height * small)) };
        }
      }
    }
    throw new Notice('Não foi possível reduzir essa imagem para 3 MB. Envie uma captura de tela.');
  } finally {
    bitmap.close();
  }
}

/** Checks a chosen file before anything is sent. */
export async function prepare(file: File, token: string): Promise<Attachment> {
  if (!file.size) throw new Notice('O arquivo está vazio.');
  const item = { name: file.name, token, fileId: '', state: 'waiting' as const };
  if (file.type.startsWith('image/') || /\.(heic|heif)$/i.test(file.name)) {
    return { ...item, kind: 'PICTURE', ...await picture(file) };
  }
  if (file.type !== 'video/mp4' && (file.type || !/\.mp4$/i.test(file.name))) throw new Notice(ONLY);
  if (file.size > RECORDING_BYTES) throw new Notice('A gravação passa de 20 MB. Grave um trecho menor e escolha de novo.');
  if (await file.slice(4, 8).text() !== 'ftyp') throw new Notice(ONLY);
  return { ...item, kind: 'RECORDING', blob: file };
}
