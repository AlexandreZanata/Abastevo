// Problem reports of app accounts: the queue, one report with its messages and
// attachments, and the answers (B-BR-HELP, B-BR-BO-53..57). Nothing is read
// again by itself, and no attachment is fetched before someone opens it.

import { ApiError, errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, field, menuCount, node, PagedList, type Page } from './dom.js';
import { drawFacts, drawHead, drawRow, drawSteps, drawThread, fileLabel, type Attachment, type Report, type Summary } from './helpdeskparts.js';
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
const FILE_STATES: Record<string, string> = {
  RESERVED: 'O envio não terminou.', UPLOADED: 'Em processamento. Abra o chamado de novo em instantes.',
  REFUSED: 'Arquivo recusado no processamento. Não pode ser aberto.', REMOVED: 'Apagado pelo prazo de guarda.',
};
// The fields of the open report a person writes in.
const WRITTEN = ['helpdesk-reply', 'helpdesk-reason'];
const NOT_LOADED = 'O anexo não carregou. O endereço vale 5 minutos: abra de novo.';
const NOT_PLAYED = 'Este navegador não reproduz este vídeo. Use outro navegador.';
const ADDRESS_MS = 5 * 60_000;

// MediaError 3 is undecodable and 4 unsupported. Chrome also says 4, as
// "MEDIA_ELEMENT_ERROR", to an address the server refused, and an old address
// is refused: neither is blamed on the browser.
const cannotDecode = (error: MediaError | null | undefined, age: number): boolean =>
  (error?.code === 3 || error?.code === 4) && !error.message?.startsWith('MEDIA_ELEMENT_ERROR') && age < ADDRESS_MS;

// The two views of the page (B-BR-BO-57). Conversa is the default.
const LOOKS = ['conversa', 'protocolo'] as const;
type Look = (typeof LOOKS)[number];
const lookIn = (query: string): Look | undefined => {
  const asked = new URLSearchParams(query).get('view');
  return LOOKS.find((look) => look === asked);
};

export class HelpdeskView {
  private generation = 0;
  private selected = '';
  private look: Look;
  // What the open report adjusts when the view changes.
  private fit: () => void = () => undefined;
  // How often the queue on screen gave the menu its number.
  private counted = 0;
  // How often the page was left: a late failure says nothing after that.
  private visits = 0;
  private readonly queue: PagedList<Summary>;
  private readonly commands = new Commands('helpdesk-detail-status', 'helpdesk-detail-error');

  constructor(private readonly api: AdminApi) {
    const filter = node<HTMLSelectElement>('helpdesk-filter');
    // Read now: the address may ask for a view before anybody signs in.
    this.look = lookIn(window.location.search) ?? 'conversa';
    this.queue = new PagedList<Summary>('helpdesk', (cursor) => {
      const query = new URLSearchParams();
      if (filter.value !== '') query.set('status', filter.value);
      if (cursor !== '') query.set('cursor', cursor);
      return this.api.read<Page<Summary>>(`${REPORTS}?${query.toString()}`);
    }, (list, item) => {
      const row = add(add(list, 'li'), 'button', '', { class: 'hd-row', type: 'button', 'data-id': item.id, 'aria-current': String(item.id === this.selected) });
      drawRow(row, item);
      row.addEventListener('click', () => void this.open(item.id));
    }, (append, more) => {
      this.count(filter.value === 'WAITING_SUPPORT', more);
      return append ? '' : 'Nenhum chamado nesta situação.';
    });
    filter.addEventListener('change', () => {
      this.close();
      node('helpdesk-count').textContent = '';
      void this.queue.load();
    });
    for (const look of LOOKS) {
      node(`helpdesk-look-${look}`).addEventListener('click', () => {
        this.look = look;
        this.dress();
      });
    }
  }

  load(): void {
    this.look = lookIn(window.location.search) ?? this.look;
    this.dress();
    void this.queue.load();
  }

  leave(): void {
    ++this.visits;
    this.close();
    this.queue.leave();
    node('helpdesk-count').textContent = '';
  }

  // Presentation only: nothing is asked for and no field or file is rebuilt,
  // so what was typed and opened stays.
  private dress(): void {
    node('view-helpdesk').setAttribute('data-look', this.look);
    for (const look of LOOKS) node(`helpdesk-look-${look}`).setAttribute('aria-pressed', String(look === this.look));
    window.history.replaceState({}, '', this.look === 'conversa' ? HELPDESK_PATH : `${HELPDESK_PATH}?view=${this.look}`);
    this.fit();
  }

  // Of the reports on screen: a plus says that there are more to load.
  private count(waiting: boolean, more: boolean): void {
    const shown = node('helpdesk-list').children.length;
    const text = node('helpdesk-count');
    clear(text);
    // With every waiting report on screen, the menu says the same number.
    if (waiting && !more) {
      menuCount('helpdesk', shown);
      ++this.counted;
    }
    if (shown === 0) return;
    add(text, 'b', `${shown}${more ? '+' : ''}`);
    add(text, 'span', waiting ? ' esperando resposta, o mais antigo primeiro' : shown === 1 && !more ? ' chamado' : ' chamados');
  }

  private mark(): void {
    for (const row of node('helpdesk-list').querySelectorAll('button')) row.setAttribute('aria-current', String(row.getAttribute('data-id') === this.selected));
  }

  // The messages and the attachment addresses leave the page with the report.
  private close(): void {
    ++this.generation;
    this.selected = '';
    this.fit = () => undefined;
    this.mark();
    node('helpdesk-detail').hidden = true;
    clear(node('helpdesk-case'));
    node('helpdesk-detail-status').textContent = '';
    node('helpdesk-detail-error').textContent = '';
  }

  private back(): void {
    const id = this.selected;
    this.close();
    (node('helpdesk-list').querySelector<HTMLElement>(`button[data-id="${id}"]`) ?? node('helpdesk-title')).focus();
  }

  // `again` is the report already on screen, read after a command.
  private async open(id: string, done = '', again = false): Promise<void> {
    this.close();
    this.selected = id;
    this.mark();
    const ticket = this.generation;
    node('helpdesk-error').textContent = '';
    // Said at once, with the way back, so that the row is not clicked again.
    button(node('helpdesk-case'), 'Voltar à fila', () => this.back(), 'hd-btn hd-back');
    node('helpdesk-detail-status').textContent = 'Carregando…';
    node('helpdesk-detail').hidden = false;
    try {
      const report = await this.api.read<Report>(`${REPORTS}/${encodeURIComponent(id)}`);
      if (ticket !== this.generation) return;
      this.show(report, again);
      node('helpdesk-detail-status').textContent = done;
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      this.back();
      node('helpdesk-error').textContent = errorMessage(failure);
    }
  }

  private show(report: Report, again: boolean): void {
    const box = node('helpdesk-case');
    const title = drawHead(box, report);
    drawSteps(box, report.status);
    const side = add(box, 'div', '', { class: 'hd-side' });
    drawFacts(side, report);
    const written = this.showState(side, report);
    const thread = drawThread(box, report, (holder, file) => this.showFile(holder, file));
    this.showReply(box, report);
    node('helpdesk-detail').hidden = false;
    this.fit = () => {
      // A written reason stays on screen, and a chat opens at its end.
      written?.();
      if (this.look === 'conversa') thread.scrollTop = thread.scrollHeight;
    };
    this.fit();
    // Read again, it stays where the person is: a scroll of its own would
    // still be moving when the message is brought on screen.
    title.focus({ preventScroll: again });
  }

  private showFile(holder: HTMLElement, file: Attachment): void {
    const content = add(holder, 'div', '', { class: 'hd-shot' });
    if (file.state === 'READY') this.offer(file, content);
    else add(content, 'p', FILE_STATES[file.state] ?? file.state);
    add(holder, 'small', fileLabel(file));
  }

  private offer(file: Attachment, content: HTMLElement): void {
    const opener: HTMLButtonElement = button(content, file.kind === 'RECORDING' ? 'Abrir gravação' : 'Abrir imagem', () => void this.openFile(file, content, opener), 'hd-open');
    opener.setAttribute('data-kind', file.kind);
  }

  // The server audits the opening before the address exists (B-BR-HELP-04),
  // and one operation key opens once, so every attempt takes a new one.
  private async openFile(file: Attachment, content: HTMLElement, opener: HTMLButtonElement): Promise<void> {
    const ticket = this.generation;
    node('helpdesk-detail-error').textContent = '';
    opener.disabled = true;
    try {
      const { url } = await this.api.send<{ url: string }>(`${FILES}/${encodeURIComponent(file.id)}/open`, { reason: OPENING }, crypto.randomUUID());
      if (ticket === this.generation) this.play(file, content, url);
    } catch (failure) {
      if (ticket === this.generation && !isUnauthorized(failure)) this.refuse(errorMessage(failure));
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
    const opened = Date.now();
    media.addEventListener('error', () => {
      if (ticket !== this.generation) return;
      if (file.kind === 'RECORDING' && cannotDecode((media as HTMLVideoElement).error, Date.now() - opened)) {
        this.unplayable(content);
        return;
      }
      clear(content);
      this.offer(file, content);
      this.refuse(NOT_LOADED);
    });
    // A picture codec the browser lacks, beside sound it knows, raises no error.
    media.addEventListener('loadedmetadata', () => {
      if (ticket === this.generation && (media as HTMLVideoElement).videoWidth === 0) this.unplayable(content);
    });
    media.focus({ preventScroll: true });
    // A picture has no size before it loads, so it is brought on screen again.
    const reveal = (): void => media.scrollIntoView({ block: 'nearest' });
    media.addEventListener('load', reveal);
    reveal();
  }

  // Conversa does not keep these lines on screen by itself, as Protocolo does.
  private reveal(): void {
    for (const id of ['helpdesk-detail-status', 'helpdesk-detail-error']) {
      const line = node(id);
      if (line.textContent !== '') line.scrollIntoView({ block: 'nearest' });
    }
  }

  private refuse(message: string): void {
    node('helpdesk-detail-error').textContent = message;
    this.reveal();
  }

  // No button stays: another opening would be audited and end the same way.
  private unplayable(content: HTMLElement): void {
    clear(content);
    add(content, 'p', NOT_PLAYED, { role: 'alert' });
  }

  // Resolving and closing. Returns what keeps a written reason in sight.
  private showState(side: HTMLElement, report: Report): (() => void) | undefined {
    const { allowed } = report;
    if (!allowed.includes('resolve') && !allowed.includes('close')) return undefined;
    const box = add(side, 'div', '', { class: 'admin-form hd-state' });
    add(box, 'h3', 'Situação do chamado', { class: 'hd-protocolo' });
    const show = (open: boolean): void => {
      box.setAttribute('data-open', String(open));
      why.setAttribute('aria-expanded', String(open));
    };
    // Conversa keeps the optional reason behind this; Protocolo always shows it.
    const why: HTMLButtonElement = button(box, 'Motivo para a auditoria (opcional)', () => {
      const open = reason.value !== '' || box.getAttribute('data-open') !== 'true';
      show(open);
      if (open) reason.focus();
    }, 'hd-link hd-conversa');
    const reason = field(add(box, 'div', '', { class: 'hd-why' }), 'helpdesk-reason', 'Motivo para a auditoria (opcional, 10 a 500 caracteres)', 'textarea', { rows: '2', maxlength: '500' });
    show(false);
    const actions = add(box, 'div', '', { class: 'admin-actions' });
    if (allowed.includes('resolve')) button(actions, 'Marcar como resolvido', () => this.change(report, 'resolve', reason.value.trim()), 'hd-btn');
    if (allowed.includes('close')) button(actions, 'Encerrar chamado', () => this.change(report, 'close', reason.value.trim()), 'hd-btn');
    return () => {
      if (reason.value !== '') show(true);
    };
  }

  private showReply(box: HTMLElement, report: Report): void {
    const { allowed } = report;
    if (allowed.length === 0) {
      add(box, 'p', report.status === 'CLOSED' ? 'Chamado encerrado. Não recebe mais respostas.' : 'Seu cargo permite ler, mas não responder.', { class: 'hd-reply' });
      return;
    }
    if (!allowed.includes('reply')) return;
    const form = add(box, 'div', '', { class: 'admin-form hd-reply' });
    add(form, 'h3', 'Responder', { class: 'hd-protocolo' });
    const answer = field(form, 'helpdesk-reply', 'Resposta (até 4.000 caracteres)', 'textarea', { rows: '4', maxlength: '4000' });
    const row = add(form, 'div', '', { class: 'hd-send' });
    const resolve = checkbox(row, 'Marcar como resolvido ao enviar');
    button(row, 'Enviar resposta', () => this.reply(report, answer.value.trim(), resolve.checked), 'hd-btn hd-main');
  }

  private reply(report: Report, body: string, resolve: boolean): void {
    if (body === '') {
      this.refuse('Escreva a resposta.');
      return;
    }
    this.send(report, 'reply', { reason: ANSWERED, body, resolve }, resolve ? 'Resposta enviada e chamado marcado como resolvido.' : 'Resposta enviada.');
  }

  private change(report: Report, action: keyof typeof CHANGES, written: string): void {
    const reason = written || CHANGES[action].reason;
    const invalid = reasonError(reason);
    if (invalid !== null) {
      this.refuse(invalid);
      return;
    }
    if (action === 'close' && !window.confirm(`Encerrar o chamado #${report.number}? Ele não recebe mais respostas e não reabre.`)) return;
    this.send(report, action, { reason }, CHANGES[action].done);
  }

  private send(report: Report, action: string, body: object, done: string): void {
    const { id } = report;
    const path = `${REPORTS}/${encodeURIComponent(id)}/${action}`;
    const ticket = this.generation;
    const visits = this.visits;
    let failed: unknown;
    void this.commands.run(path, body, async (operation) => {
      try {
        await this.api.send(path, body, operation);
      } catch (failure) {
        failed = failure;
        // The person closed it, or somebody answered first: show what is true
        // now, with what was written still there, then say why.
        if (failure instanceof ApiError && failure.status === 409) {
          const written = ticket === this.generation ? WRITTEN.map((name) => [name, this.typed(name)?.value ?? '']) : [];
          await this.follow(id, ticket);
          if (this.selected === id) this.restore(written);
        }
        throw failure;
      }
      await this.follow(id, ticket, done);
    }).then(() => {
      // Away from that report, the failure says which one it was.
      if (failed !== undefined && !isUnauthorized(failed) && visits === this.visits && this.selected !== id) this.name(report.number, failed);
      this.reveal();
    });
  }

  private name(number: number, failure: unknown): void {
    const line = node(this.selected === '' ? 'helpdesk-error' : 'helpdesk-detail-error');
    node('helpdesk-detail-error').textContent = '';
    line.textContent = `Chamado #${number}, envio não confirmado: ${errorMessage(failure)}`;
    line.scrollIntoView({ block: 'nearest' });
  }

  private typed(id: string): HTMLTextAreaElement | null {
    return node('helpdesk-case').querySelector<HTMLTextAreaElement>(`[id="${id}"]`);
  }

  // A field the report no longer offers is left out.
  private restore(written: string[][]): void {
    for (const [name, value] of written) {
      const field = this.typed(name);
      if (field !== null && value !== '') field.value = value;
    }
    this.fit();
  }

  // Written, ticked or opened in the report on screen: reading it again would
  // lose that.
  private used(): boolean {
    const box = node('helpdesk-case');
    return WRITTEN.some((name) => (this.typed(name)?.value ?? '') !== '')
      || box.querySelector<HTMLInputElement>('input[type="checkbox"]')?.checked === true
      || box.querySelector('img') !== null || box.querySelector('video') !== null;
  }

  // After the server decided: the queue is read again, and the report when it
  // is still the one on screen, also if its row was clicked again meanwhile. A
  // report opened again that way and already in use stays, and the
  // confirmation is said above it. The answer carries no total
  // (AdminHelpdeskDecided), so the menu takes it from the queue, or asks when
  // the queue does not hold every waiting report.
  private async follow(id: string, ticket: number, done = ''): Promise<void> {
    const counted = this.counted;
    if (this.selected === id) {
      if (ticket === this.generation || !this.used()) {
        await Promise.all([this.queue.load(), this.open(id, done, true)]);
      } else {
        node('helpdesk-detail-status').textContent = done;
        await this.queue.load();
      }
    }
    if (counted === this.counted) void this.recount();
  }

  private async recount(): Promise<void> {
    if (!this.api.hasSession()) return;
    try {
      const { items } = await this.api.read<{ items: { area: string; count: number }[] }>('/v1/admin/overview');
      menuCount('helpdesk', items.find((item) => item.area === 'helpdesk')?.count ?? 0);
    } catch {
      // What was sent stays sent; the first screen counts again when it opens.
    }
  }
}
