/* Problem reports on the computer (B-BR-HELP): answers, limits and messages.
 * The server stays the authority; these checks only answer before a request
 * would be refused.
 */
import { Failure, failure } from './account-forms.js';

export const CATEGORIES: Record<string, string> = {
  APP_ERROR: 'Erro no aplicativo', MAP: 'Mapa', PRICES: 'Preços', ACCOUNT: 'Conta', PAYMENT: 'Pagamento', OTHER: 'Outro assunto',
};
export const STATUSES: Record<string, string> = {
  WAITING_SUPPORT: 'Aguardando o suporte', WAITING_USER: 'Aguardando você', RESOLVED: 'Resolvido', CLOSED: 'Encerrado',
};

export const PART_BYTES = 1 << 20;
export const PICTURE_BYTES = 3 << 20;
export const RECORDING_BYTES = 20 << 20;
export const PICTURE_PIXELS = 12_000_000;
export const PICTURE_SIDE = 8192;
export const FILES_PER_MESSAGE = 5;

type Author = 'OWNER' | 'SUPPORT';
export interface Summary {
  id: string; number: number; category: string; subject: string; status: string;
  unread: boolean; created_at: string; last_message_at: string;
  /** Who wrote last and how it starts; '' when the answer does not say. */
  last_message_author: Author | ''; last_message_preview: string;
}
export interface ReportPage { items: Summary[]; next_cursor: string | null; open_count: number; open_limit: number }
export interface FileItem {
  id: string; kind: 'PICTURE' | 'RECORDING'; state: string; bytes: number; width: number; height: number; duration_ms: number;
  /** Address of the small copy of a READY picture, or ''. */
  thumbnail: string;
}
export interface Message { id: string; author: Author; body: string; created_at: string; files: FileItem[] }
export interface Report { report: Summary; messages: Message[]; closed_at: string }
export interface Part { index: number; length: number; received: boolean; url: string | null }
export interface Upload { file_id: string; state: string; parts: Part[] }

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const FILE_STATES = ['RESERVED', 'UPLOADED', 'READY', 'REFUSED', 'REMOVED'];

export function check(condition: unknown): asserts condition {
  if (!condition) throw new Error('Unexpected answer');
}
export function record(value: unknown): Record<string, unknown> {
  check(value && typeof value === 'object' && !Array.isArray(value));
  return value as Record<string, unknown>;
}
const list = (value: unknown): unknown[] => { check(Array.isArray(value)); return value; };
export const textValue = (value: unknown): string => { check(typeof value === 'string'); return value; };
const whole = (value: unknown): number => { check(Number.isSafeInteger(value) && (value as number) >= 0); return value as number; };
const flag = (value: unknown): boolean => { check(typeof value === 'boolean'); return value; };
const isAuthor = (value: unknown): value is Author => value === 'OWNER' || value === 'SUPPORT';
export const identifier = (value: unknown): string => { check(typeof value === 'string' && UUID.test(value)); return value; };
export const instant = (value: unknown): string => { check(typeof value === 'string' && !Number.isNaN(Date.parse(value))); return value; };

function parseSummary(value: unknown): Summary {
  const item = record(value);
  return {
    id: identifier(item.id), number: whole(item.number), category: textValue(item.category), subject: textValue(item.subject),
    status: textValue(item.status), unread: flag(item.unread), created_at: instant(item.created_at), last_message_at: instant(item.last_message_at),
    last_message_author: isAuthor(item.last_message_author) ? item.last_message_author : '',
    last_message_preview: typeof item.last_message_preview === 'string' ? item.last_message_preview : '',
  };
}

export function parsePage(value: unknown): ReportPage {
  const page = record(value);
  return {
    items: list(page.items).map(parseSummary), next_cursor: page.next_cursor === null ? null : textValue(page.next_cursor),
    open_count: whole(page.open_count), open_limit: whole(page.open_limit),
  };
}

/** A missing or odd address only means that there is no small picture. */
function thumbnailPath(value: unknown, id: string): string {
  try {
    const path = capabilityPath(value, '/v1/helpdesk/content/' + id);
    return new URL(path, 'https://abastevo.com.br').searchParams.get('variant') === 'thumbnail' ? path : '';
  } catch {
    return '';
  }
}

export function parseFile(value: unknown): FileItem {
  const file = record(value);
  check(file.kind === 'PICTURE' || file.kind === 'RECORDING');
  const state = textValue(file.state);
  check(FILE_STATES.includes(state));
  const id = identifier(file.id);
  return {
    id, kind: file.kind, state, bytes: whole(file.bytes),
    width: whole(file.width), height: whole(file.height), duration_ms: whole(file.duration_ms),
    thumbnail: file.kind === 'PICTURE' && state === 'READY' ? thumbnailPath(file.thumbnail_url, id) : '',
  };
}

export function parseReport(value: unknown): Report {
  const data = record(value);
  return {
    report: parseSummary(data.report),
    closed_at: typeof data.closed_at === 'string' && !Number.isNaN(Date.parse(data.closed_at)) ? data.closed_at : '',
    messages: list(data.messages).map((value) => {
      const message = record(value);
      check(isAuthor(message.author));
      return {
        id: identifier(message.id), author: message.author, body: textValue(message.body),
        created_at: instant(message.created_at), files: list(message.files).map(parseFile),
      };
    }),
  };
}

/** A capability address of this site. The page only ever calls its own origin,
 *  whether the server answered a relative or an absolute address. */
export function capabilityPath(value: unknown, prefix: string): string {
  const url = new URL(textValue(value), 'https://abastevo.com.br');
  check(url.pathname.startsWith(prefix));
  return url.pathname + url.search;
}

export function parseUpload(value: unknown): Upload {
  const upload = record(value);
  const file_id = identifier(upload.file_id);
  const state = textValue(upload.state);
  check(FILE_STATES.includes(state) && upload.part_bytes === PART_BYTES);
  return {
    file_id, state,
    parts: list(upload.parts).map((value) => {
      const part = record(value);
      const url = part.url === null ? null : capabilityPath(part.url, '/v1/helpdesk/files/' + file_id + '/parts/');
      return { index: whole(part.index), length: whole(part.length), received: flag(part.received), url };
    }),
  };
}

export const tidySubject = (raw: string) => raw.replace(/\s+/g, ' ').trim();
/** The server counts characters, not UTF-16 units. */
const size = (value: string) => Array.from(value).length;

export function subjectError(raw: string): string {
  const length = size(tidySubject(raw));
  if (!length) return 'Escreva um título curto para o problema.';
  if (length < 4) return 'O título precisa ter pelo menos 4 caracteres.';
  return length > 120 ? 'O título pode ter no máximo 120 caracteres. O seu tem ' + length + '.' : '';
}

export function bodyError(raw: string): string {
  const length = size(raw.trim());
  if (!length) return 'Escreva a mensagem.';
  return length > 4000 ? 'A mensagem pode ter no máximo 4000 caracteres. A sua tem ' + length + '.' : '';
}

/** Separators are for reading only. */
export const webCode = (raw: string) => raw.replace(/[\s-]/g, '').toUpperCase();

export function codeError(raw: string): string {
  const code = webCode(raw);
  if (!code) return 'Digite o código mostrado no aplicativo.';
  if (code.length !== 8) return 'O código tem 8 caracteres. O digitado tem ' + code.length + '.';
  return /^[A-HJ-NP-Z2-9]{8}$/.test(code) ? '' : 'O código não usa as letras I e O nem os números 0 e 1. Confira no celular.';
}

export function sizeText(bytes: number): string {
  if (bytes < 1024 * 1024) return Math.max(1, Math.round(bytes / 1024)) + ' KB';
  return (bytes / 1024 / 1024).toLocaleString('pt-BR', { maximumFractionDigits: 1 }) + ' MB';
}

/** The three steps of the Protocolo view and the one a report is on. */
export function steps(status: string): { current: number; names: string[] } {
  const current = status === 'WAITING_USER' ? 1 : status === 'RESOLVED' || status === 'CLOSED' ? 2 : 0;
  return { current, names: ['Em análise', 'Respondido', status === 'CLOSED' ? 'Encerrado' : 'Resolvido'] };
}

/** The start of a message as one line, as long as the lists show it. */
export const oneLine = (body: string) => Array.from(body.replace(/\s+/g, ' ').trim()).slice(0, 120).join('');

/** The second line of a conversation in the list. */
export function preview(item: Pick<Summary, 'category' | 'last_message_author' | 'last_message_preview'>): string {
  const { last_message_author: author, last_message_preview: line } = item;
  if (author && line) return (author === 'SUPPORT' ? 'Suporte: ' : 'Você: ') + line;
  return CATEGORIES[item.category] ?? item.category;
}

/** The hour today, "ontem", or the day. */
export function listTime(value: string, now = new Date()): string {
  const at = new Date(value);
  const day = (date: Date) => new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
  const days = Math.round((day(now) - day(at)) / 86_400_000);
  if (days === 0) return at.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
  if (days === 1) return 'ontem';
  const year = at.getFullYear() === now.getFullYear() ? undefined : '2-digit';
  return at.toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit', year });
}

/** Minutes and seconds of a recording, or '' while unknown. */
export function durationText(milliseconds: number): string {
  if (!milliseconds) return '';
  const seconds = Math.round(milliseconds / 1000);
  return Math.floor(seconds / 60) + ':' + String(seconds % 60).padStart(2, '0');
}

/** An open report is read again after 30 s; after failures, 60 s, then 120 s. */
export const refreshDelay = (failures: number) => [30_000, 60_000, 120_000][Math.min(failures, 2)];

/** The largest size within the picture limits, never larger than the source. */
export function fit(width: number, height: number): { width: number; height: number } {
  const scale = Math.min(1, PICTURE_SIDE / Math.max(width, height), Math.sqrt(PICTURE_PIXELS / (width * height)));
  return { width: Math.max(1, Math.floor(width * scale)), height: Math.max(1, Math.floor(height * scale)) };
}

const MESSAGES: Record<string, string> = {
  'helpdesk.invalid': 'O servidor não aceitou os dados enviados. Confira os campos e tente de novo.',
  'helpdesk.not-found': 'Não encontramos esse chamado ou arquivo nesta conta. Atualize a lista.',
  'helpdesk.conflict': 'O chamado mudou ou não aceita este envio: ele pode estar encerrado, ter chegado ao limite de mensagens ou anexos, ou um anexo já não pode ser usado. Atualize o chamado antes de tentar de novo.',
  'helpdesk.open-limit': 'Você já tem o máximo de chamados em aberto. Responda em um deles ou encerre um antes de abrir outro.',
  'helpdesk.too-large': 'O arquivo ou o texto passou do limite.',
  'helpdesk.storage-full': 'O limite de anexos foi atingido. Envie só o texto ou tente os anexos mais tarde.',
  'helpdesk.unavailable': 'A ajuda está fora do ar no momento. Tente de novo em alguns minutos.',
};

export function helpMessage(error: unknown): string {
  return error instanceof Failure && MESSAGES[error.code] ? MESSAGES[error.code] : failure(error);
}
