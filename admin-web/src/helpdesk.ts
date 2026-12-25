// Problem reports of app accounts: the queue, one report with its messages and
// attachments, and the answers (B-BR-HELP, B-BR-BO-53..56).

import { ApiError, errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, facts, field, node, PagedList, when, type Page } from './dom.js';
import { reasonError } from './validators.js';

export const HELPDESK_PATH = '/admin/helpdesk/';
const REPORTS = '/v1/admin/helpdesk/reports';
const FILES = '/v1/admin/helpdesk/files';

// What the audit keeps when nobody wrote more (B-BR-BO-55).
const ANSWERED = 'Resposta ao chamado enviada pelo painel';
const OPENING = 'Abertura de anexo para atender o chamado';
const CHANGES = {
  resolve: { reason: 'Chamado marcado como resolvido no painel', done: 'Chamado marcado como resolvido.' },
  close: { reason: 'Chamado encerrado pelo suporte no painel', done: 'Chamado encerrado.' },
};

const STATUS: Record<string, [name: string, tone?: 'ok' | 'wait']> = {
  WAITING_SUPPORT: ['Aguardando suporte', 'wait'], WAITING_USER: ['Aguardando a pessoa'], RESOLVED: ['Resolvido', 'ok'], CLOSED: ['Encerrado'],
};
const CATEGORIES: Record<string, string> = {
  APP_ERROR: 'Erro no aplicativo', MAP: 'Mapa', PRICES: 'Preços', ACCOUNT: 'Conta', PAYMENT: 'Pagamento', OTHER: 'Outro assunto',
};
const FILE_STATES: Record<string, string> = {
  RESERVED: 'O envio não terminou.', UPLOADED: 'Em processamento. Abra o chamado de novo em instantes.',
  REFUSED: 'Arquivo recusado no processamento. Não pode ser aberto.', REMOVED: 'Apagado pelo prazo de guarda.',
};
const NOT_LOADED = 'O anexo não carregou. O endereço vale 5 minutos: abra de novo.';

interface Summary {
  id: string; number: number; category: string; subject: string; status: string; public_name: string | null;
  message_count: number; created_at: string; last_message_at: string;
}
interface Attachment { id: string; kind: string; state: string; bytes: number; width: number; height: number; duration_ms: number }
interface Message { id: string; author: string; body: string; created_at: string; files: Attachment[]; actor: string }
interface Report extends Summary {
  app_version: string; os_version: string; device_model: string; closed_at: string | null; messages: Message[]; allowed: string[];
}

const label = (labels: Record<string, string>, code: string): string => labels[code] ?? code;
const person = (name: string | null): string => name || 'Sem nome público';
const size = (bytes: number): string => (bytes < 1_048_576 ? `${Math.ceil(bytes / 1024)} KB` : `${(bytes / 1_048_576).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} MB`);
const duration = (milliseconds: number): string => {
  const seconds = Math.round(milliseconds / 1000);
  return seconds < 60 ? `${seconds} s` : `${Math.floor(seconds / 60)} min ${seconds % 60} s`;
};
const author = (message: Message, report: Report): string =>
  message.author === 'OWNER' ? person(report.public_name) : ['Suporte', message.actor === 'owner' ? 'Dono' : message.actor].filter(Boolean).join(' · ');

function chip(parent: HTMLElement, status: string): void {
  const [name, tone] = STATUS[status] ?? [status];
  add(parent, 'span', name, { class: 'portal-chip', ...(tone ? { 'data-tone': tone } : {}) });
}

export class HelpdeskView {
  private generation = 0;
  private readonly queue: PagedList<Summary>;
  private readonly commands = new Commands('helpdesk-detail-status', 'helpdesk-detail-error');

  constructor(private readonly api: AdminApi) {
    const status = node<HTMLSelectElement>('helpdesk-filter');
    this.queue = new PagedList<Summary>('helpdesk', (cursor) => {
      const query = new URLSearchParams();
      if (status.value !== '') query.set('status', status.value);
      if (cursor !== '') query.set('cursor', cursor);
      return this.api.read<Page<Summary>>(`${REPORTS}?${query.toString()}`);
    }, (list, item) => {
      const row = add(list, 'li');
      button(row, `#${item.number} · ${item.subject}`, () => void this.open(item.id));
      const line = add(row, 'span');
      chip(line, item.status);
      add(line, 'span', ` ${[label(CATEGORIES, item.category), person(item.public_name), item.message_count === 1 ? '1 mensagem' : `${item.message_count} mensagens`,
        `última em ${when(item.last_message_at)}`].join(' · ')}`);
    }, 'Nenhum chamado nesta situação.');
    status.addEventListener('change', () => { this.close(); void this.queue.load(); });
  }

  load(): void {
    void this.queue.load();
  }

  leave(): void {
    this.close();
    this.queue.leave();
  }

  // The messages and the attachment addresses leave the page with the report.
  private close(): void {
    ++this.generation;
    node('helpdesk-detail').hidden = true;
    clear(node('helpdesk-case'));
    node('helpdesk-detail-status').textContent = '';
    node('helpdesk-detail-error').textContent = '';
  }

  private async open(id: string, done = ''): Promise<void> {
    this.close();
    const ticket = this.generation;
    node('helpdesk-error').textContent = '';
    try {
      const report = await this.api.read<Report>(`${REPORTS}/${encodeURIComponent(id)}`);
      if (ticket !== this.generation) return;
      this.show(report);
      node('helpdesk-detail-status').textContent = done;
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      node('helpdesk-error').textContent = errorMessage(failure);
    }
  }

  private show(report: Report): void {
    const box = node('helpdesk-case');
    add(box, 'h3', `#${report.number} · ${report.subject}`);
    facts(box, [
      ['Situação', STATUS[report.status]?.[0] ?? report.status], ['Categoria', label(CATEGORIES, report.category)],
      ['Pessoa', person(report.public_name)], ['Aberto em', when(report.created_at)],
      ['Encerrado em', report.closed_at === null ? '' : when(report.closed_at)],
    ]);
    add(box, 'h3', 'Aparelho e versão');
    if (report.app_version + report.os_version + report.device_model === '') add(box, 'p', 'O chamado veio sem dados do aparelho.');
    else facts(box, [['Versão do aplicativo', report.app_version], ['Sistema', report.os_version], ['Modelo', report.device_model]]);
    add(box, 'h3', 'Mensagens');
    const list = add(box, 'ul', '', { class: 'admin-list' });
    for (const message of report.messages) {
      const row = add(list, 'li');
      add(row, 'strong', author(message, report));
      add(row, 'span', ` · ${when(message.created_at)}`);
      add(row, 'p', message.body, { class: 'helpdesk-body' });
      for (const file of message.files) this.showFile(row, file);
    }
    this.showAnswer(box, report);
    node('helpdesk-detail').hidden = false;
    node('helpdesk-detail-title').focus();
  }

  private showFile(row: HTMLElement, file: Attachment): void {
    const holder = add(row, 'div', '', { class: 'helpdesk-file' });
    add(holder, 'p', [
      file.kind === 'RECORDING' ? 'Gravação de tela' : 'Imagem',
      file.width > 0 && file.height > 0 ? `${file.width} × ${file.height}` : '',
      file.duration_ms > 0 ? duration(file.duration_ms) : '',
      file.bytes > 0 ? size(file.bytes) : '',
    ].filter(Boolean).join(' · '));
    if (file.state === 'READY') this.offer(file, add(holder, 'div', '', { class: 'admin-actions' }));
    else add(holder, 'p', FILE_STATES[file.state] ?? file.state);
  }

  private offer(file: Attachment, content: HTMLElement): void {
    const opener: HTMLButtonElement = button(content, file.kind === 'RECORDING' ? 'Abrir gravação' : 'Abrir imagem', () => void this.openFile(file, content, opener));
  }

  // The server audits the opening before the address exists (B-BR-HELP-04),
  // and one operation key opens once, so every attempt takes a new one.
  private async openFile(file: Attachment, content: HTMLElement, opener: HTMLButtonElement): Promise<void> {
    const ticket = this.generation;
    const error = node('helpdesk-detail-error');
    error.textContent = '';
    opener.disabled = true;
    try {
      const { url } = await this.api.send<{ url: string }>(`${FILES}/${encodeURIComponent(file.id)}/open`, { reason: OPENING }, crypto.randomUUID());
      if (ticket === this.generation) this.play(file, content, url);
    } catch (failure) {
      if (ticket === this.generation && !isUnauthorized(failure)) error.textContent = errorMessage(failure);
    } finally {
      opener.disabled = false;
    }
  }

  // The element asks the server itself: the CSP forbids blob:, and a
  // recording is fetched only when the person presses play.
  private play(file: Attachment, content: HTMLElement, url: string): void {
    clear(content);
    const shape: Record<string, string> = file.width > 0 && file.height > 0 ? { width: String(file.width), height: String(file.height) } : {};
    const media = file.kind === 'RECORDING'
      ? add(content, 'video', '', { controls: '', playsinline: '', preload: 'none', ...shape, src: url, 'aria-label': 'Gravação de tela enviada no chamado' })
      : add(content, 'img', '', { src: url, alt: 'Imagem enviada no chamado', tabindex: '-1' });
    const ticket = this.generation;
    media.addEventListener('error', () => {
      if (ticket !== this.generation) return;
      clear(content);
      this.offer(file, content);
      node('helpdesk-detail-error').textContent = NOT_LOADED;
    });
    media.focus();
  }

  private showAnswer(box: HTMLElement, report: Report): void {
    const { allowed } = report;
    if (allowed.length === 0) {
      add(box, 'p', report.status === 'CLOSED' ? 'Chamado encerrado. Não recebe mais respostas.' : 'Seu cargo permite ler, mas não responder.');
      return;
    }
    const form = add(box, 'div', '', { class: 'admin-form' });
    if (allowed.includes('reply')) {
      add(form, 'h3', 'Responder');
      const answer = field(form, 'helpdesk-reply', 'Resposta (até 4.000 caracteres)', 'textarea', { rows: '5', maxlength: '4000' });
      const resolve = checkbox(form, 'Marcar como resolvido ao enviar');
      button(add(form, 'div', '', { class: 'admin-actions' }), 'Enviar resposta', () => this.reply(report, answer.value.trim(), resolve.checked), 'btn-dark');
    }
    if (!allowed.includes('resolve') && !allowed.includes('close')) return;
    add(form, 'h3', 'Situação do chamado');
    const reason = field(form, 'helpdesk-reason', 'Motivo para a auditoria (opcional, 10 a 500 caracteres)', 'textarea', { rows: '2', maxlength: '500' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    if (allowed.includes('resolve')) button(actions, 'Marcar como resolvido', () => this.change(report, 'resolve', reason.value.trim()));
    if (allowed.includes('close')) button(actions, 'Encerrar chamado', () => this.change(report, 'close', reason.value.trim()));
  }

  private reply(report: Report, body: string, resolve: boolean): void {
    if (body === '') {
      node('helpdesk-detail-error').textContent = 'Escreva a resposta.';
      return;
    }
    this.send(report.id, 'reply', { reason: ANSWERED, body, resolve }, resolve ? 'Resposta enviada e chamado marcado como resolvido.' : 'Resposta enviada.');
  }

  private change(report: Report, action: keyof typeof CHANGES, written: string): void {
    const reason = written || CHANGES[action].reason;
    const invalid = reasonError(reason);
    if (invalid !== null) {
      node('helpdesk-detail-error').textContent = invalid;
      return;
    }
    if (action === 'close' && !window.confirm(`Encerrar o chamado #${report.number}? Ele não recebe mais respostas e não reabre.`)) return;
    this.send(report.id, action, { reason }, CHANGES[action].done);
  }

  private send(id: string, action: string, body: object, done: string): void {
    const path = `${REPORTS}/${encodeURIComponent(id)}/${action}`;
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      try {
        await this.api.send(path, body, operation);
      } catch (failure) {
        // The person closed it, or somebody answered first: show what is true now, then say why.
        if (ticket === this.generation && failure instanceof ApiError && failure.status === 409) await Promise.all([this.queue.load(), this.open(id)]);
        throw failure;
      }
      if (ticket === this.generation) await Promise.all([this.queue.load(), this.open(id, done)]);
    });
  }
}
