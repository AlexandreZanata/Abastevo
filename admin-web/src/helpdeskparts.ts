// What the help reports page is made of. Its two views, Conversa and Protocolo,
// share one page (B-BR-BO-57): an element marked hd-conversa or hd-protocolo
// belongs to one of them and the style sheet lays out the rest twice. Nothing
// here asks the server for anything.

import { add, facts, when } from './dom.js';

export interface Summary {
  id: string; number: number; category: string; subject: string; status: string; public_name: string | null;
  message_count: number; created_at: string; last_message_at: string;
  last_message_author?: string; last_message_preview?: string; waiting_since?: string;
}
export interface Attachment { id: string; kind: string; state: string; bytes: number; width: number; height: number; duration_ms: number }
export interface Message { id: string; author: string; body: string; created_at: string; files: Attachment[]; actor: string }
export interface Report extends Summary {
  app_version: string; os_version: string; device_model: string; closed_at: string | null; messages: Message[]; allowed: string[];
}

// The name of each state and its step of the three in Protocolo.
const STATUS: Record<string, [name: string, step: number]> = {
  WAITING_SUPPORT: ['Aguardando suporte', 1], WAITING_USER: ['Aguardando a pessoa', 2], RESOLVED: ['Resolvido', 3], CLOSED: ['Encerrado', 3],
};
const CATEGORIES: Record<string, string> = {
  APP_ERROR: 'Erro no aplicativo', MAP: 'Mapa', PRICES: 'Preços', ACCOUNT: 'Conta', PAYMENT: 'Pagamento', OTHER: 'Outro assunto',
};
const AUDIT = 'Cada anexo aberto fica registrado na auditoria.';
const NO_DEVICE = 'O chamado veio sem dados do aparelho.';

const statusName = (status: string): string => STATUS[status]?.[0] ?? status;
const stepOf = (status: string): number => STATUS[status]?.[1] ?? 1;
const category = (code: string): string => CATEGORIES[code] ?? code;
const person = (name: string | null): string => name || 'Sem nome público';
const hour = (raw: string): string => new Date(raw).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
const date = (raw: string): string => new Date(raw).toLocaleDateString('pt-BR', { day: '2-digit', month: '2-digit' });
const dayName = (raw: string): string => new Date(raw).toLocaleDateString('pt-BR', { day: 'numeric', month: 'long', year: 'numeric' });
const attached = (report: Report): boolean => report.messages.some((message) => message.files.some((file) => file.state === 'READY'));

// The time of today, "ontem", then the date.
function brief(raw: string): string {
  const day = new Date(raw).toDateString();
  const today = new Date();
  if (day === today.toDateString()) return hour(raw);
  const earlier = new Date(today.getFullYear(), today.getMonth(), today.getDate() - 1);
  if (day === earlier.toDateString()) return 'ontem';
  return new Date(raw).getFullYear() === today.getFullYear() ? date(raw) : new Date(raw).toLocaleDateString('pt-BR');
}

function age(raw: string, fresh = 'agora'): string {
  const minutes = Math.floor((Date.now() - Date.parse(raw)) / 60_000);
  if (!(minutes >= 1)) return fresh;
  if (minutes < 60) return `há ${minutes} min`;
  return minutes < 2880 ? `há ${Math.floor(minutes / 60)} h` : `há ${Math.floor(minutes / 1440)} dias`;
}

// The last message in one line. The server may not send it.
function preview(item: Summary): string {
  const line = item.last_message_preview ?? '';
  return line !== '' && item.last_message_author === 'SUPPORT' ? `Suporte: ${line}` : line;
}

export function fileLabel(file: Attachment): string {
  const seconds = Math.round(file.duration_ms / 1000);
  const length = seconds > 0 ? ` ${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}` : '';
  const size = file.bytes < 1_048_576 ? `${Math.ceil(file.bytes / 1024)} KB` : `${(file.bytes / 1_048_576).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} MB`;
  return [file.kind === 'RECORDING' ? `Gravação${length}` : 'Foto', file.bytes > 0 ? size : ''].filter(Boolean).join(' · ');
}

/** One line of the queue: a thread in Conversa, a table row in Protocolo. */
export function drawRow(row: HTMLElement, item: Summary): void {
  const number = `#${item.number}`;
  add(row, 'span', number, { class: 'hd-protocolo hd-no' });
  const about = add(row, 'span', '', { class: 'hd-about' });
  add(about, 'b', item.subject);
  add(about, 'span', `${category(item.category)} · ${item.message_count === 1 ? '1 mensagem' : `${item.message_count} mensagens`}`, { class: 'hd-protocolo' });
  add(row, 'time', brief(item.last_message_at), { class: 'hd-conversa hd-brief', datetime: item.last_message_at });
  const last = preview(item);
  if (last !== '') add(row, 'span', last, { class: 'hd-conversa hd-preview' });
  add(row, 'span', `${person(item.public_name)} · ${number} · ${category(item.category)}`, { class: 'hd-conversa hd-from' });
  add(row, 'span', person(item.public_name), { class: 'hd-protocolo hd-person' });
  // Another message of the person moves the last message, not the wait.
  const waits = item.status === 'WAITING_SUPPORT' ? item.waiting_since : undefined;
  const wait = waits === undefined ? '' : age(waits, 'há menos de 1 min');
  if (wait !== '') add(row, 'span', `Esperando ${wait}`, { class: 'hd-conversa hd-wait' });
  const from = waits ?? item.last_message_at;
  const since = add(row, 'span', '', { class: 'hd-protocolo hd-since' });
  add(since, 'b', wait === '' ? age(from) : `espera ${wait}`);
  add(since, 'span', `${date(from)} ${hour(from)}`);
  const state = add(row, 'span', '', { class: 'hd-protocolo hd-status' });
  const meter = add(state, 'span', '', { class: 'hd-meter', 'aria-hidden': 'true' });
  for (let step = 1; step <= 3; step += 1) add(meter, 'i', '', step <= stepOf(item.status) ? { 'data-on': '' } : {});
  add(state, 'span', statusName(item.status));
  add(row, 'span', 'Abrir', { class: 'hd-protocolo hd-go', 'aria-hidden': 'true' });
  if (item.status === 'WAITING_SUPPORT') add(add(row, 'span', '', { class: 'hd-conversa hd-dot' }), 'span', 'Aguardando resposta', { class: 'portal-sr' });
}

/** Who and what the report is. Returns its title, which takes the focus. */
export function drawHead(box: HTMLElement, report: Report): HTMLElement {
  const head = add(box, 'div', '', { class: 'hd-head' });
  const number = add(head, 'p', '', { class: 'hd-protocolo hd-number' });
  add(number, 'span', 'Protocolo ');
  add(number, 'b', `#${report.number}`);
  const words = add(head, 'div', '', { class: 'hd-title' });
  const title = add(words, 'h3', report.subject, { tabindex: '-1' });
  const who = [category(report.category), person(report.public_name)];
  const closed = report.closed_at === null ? statusName(report.status) : `Encerrado em ${date(report.closed_at)}`;
  add(words, 'p', [`#${report.number}`, ...who, closed].join(' · '), { class: 'hd-conversa' });
  add(words, 'p', [...who, `aberto em ${date(report.created_at)} ${hour(report.created_at)}`].join(' · '), { class: 'hd-protocolo' });
  const { app_version: app, os_version: os, device_model: model } = report;
  add(box, 'p', [app && `App ${app}`, os, model].filter(Boolean).join(' · ') || NO_DEVICE, { class: 'hd-conversa hd-device' });
  return title;
}

export function drawSteps(box: HTMLElement, status: string): void {
  const progress = add(box, 'div', '', { class: 'hd-protocolo hd-progress' });
  const list = add(progress, 'ol', '', { class: 'hd-steps' });
  const now = stepOf(status);
  ['Em análise', 'Respondido', status === 'CLOSED' ? 'Encerrado' : 'Resolvido'].forEach((name, index) => {
    const step = index + 1;
    const item = add(list, 'li', '', { 'data-state': step < now ? 'done' : step === now ? 'now' : 'next', ...(step === now ? { 'aria-current': 'step' } : {}) });
    add(item, 'span', step < now ? '✓' : String(step), { class: 'hd-bullet', 'aria-hidden': 'true' });
    add(item, 'span', name);
  });
  add(progress, 'p', `Situação: ${statusName(status)}`);
}

export function drawFacts(side: HTMLElement, report: Report): void {
  const about = add(side, 'div', '', { class: 'hd-protocolo hd-facts' });
  add(about, 'h3', 'Dados do chamado');
  facts(about, [
    ['Situação', statusName(report.status)], ['Categoria', category(report.category)],
    ['Pessoa', person(report.public_name)], ['Aberto em', when(report.created_at)],
    ['Encerrado em', report.closed_at === null ? '' : when(report.closed_at)],
  ]);
  add(about, 'h3', 'Aparelho e versão');
  if (report.app_version + report.os_version + report.device_model === '') add(about, 'p', NO_DEVICE);
  else facts(about, [['Versão do aplicativo', report.app_version], ['Sistema', report.os_version], ['Modelo', report.device_model]]);
  if (attached(report)) add(about, 'p', AUDIT, { class: 'hd-audit' });
}

/** The messages, oldest first: bubbles in Conversa, a timeline in Protocolo. */
export function drawThread(box: HTMLElement, report: Report, file: (holder: HTMLElement, attachment: Attachment) => void): HTMLElement {
  const thread = add(box, 'div', '', { class: 'hd-thread' });
  const list = add(thread, 'ol');
  let day = '';
  for (const message of report.messages) {
    const owner = message.author === 'OWNER';
    const item = add(list, 'li', '', { 'data-from': owner ? 'person' : 'support' });
    if (dayName(message.created_at) !== day) add(item, 'p', (day = dayName(message.created_at)), { class: 'hd-conversa hd-day' });
    const moment = add(item, 'time', '', { class: 'hd-protocolo hd-when', datetime: message.created_at });
    add(moment, 'b', hour(message.created_at));
    add(moment, 'span', date(message.created_at));
    const entry = add(item, 'div', '', { class: 'hd-entry' });
    const author = add(entry, 'p', '', { class: 'hd-author' });
    // The audit keeps which employee wrote; the conversation says it was the team.
    const actor = message.actor === 'owner' ? 'Dono' : message.actor.startsWith('member:') ? 'Equipe' : message.actor;
    add(author, 'b', owner ? person(report.public_name) : ['Suporte', actor].filter(Boolean).join(' · '));
    add(author, 'span', ` · ${hour(message.created_at)}`, { class: 'hd-conversa' });
    const bubble = add(entry, 'div', '', { class: 'hd-bubble' });
    add(bubble, 'p', message.body, { class: 'hd-body' });
    if (message.files.length === 0) continue;
    const files = add(bubble, 'ul', '', { class: 'hd-files' });
    for (const one of message.files) file(add(files, 'li'), one);
  }
  if (attached(report)) add(thread, 'p', AUDIT, { class: 'hd-conversa hd-audit' });
  return thread;
}
