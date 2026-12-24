// The agenda of the forum (B-BR-FOR-20): write now, and the post goes out by
// itself at its date. Every hour on this page is the one of Brasília.

import { isUnauthorized, errorMessage, type AdminApi, type AgendaEntry, type ForumPostDetail, type ForumPostSummary } from './api.js';
import { add, button, clear, node, setAlert } from './dom.js';
import { forumBodyError, forumExcerptError, forumTitleError, FORUM_BODY_MAX, FORUM_EXCERPT_MAX, FORUM_TITLE_MAX } from './validators.js';

export const AGENDA_PATH = '/admin/agenda/';
const ZONE = 'America/Sao_Paulo';
const LATE_AFTER = 5 * 60_000;
const FORMATS: Record<string, string> = { NEWS: 'Notícia', REPORT: 'Relatório estatístico', ARTICLE: 'Artigo' };
const PROBLEMS: Record<string, string> = {
  'revision-mismatch': 'Não saiu: o texto mudou depois do agendamento. Abra, confira e agende de novo.',
  'missing-rights': 'Não saiu: a fonte está sem permissão para publicar. Confira em Fórum, na parte Fontes.',
  'missing-source': 'Não saiu: a fonte não existe mais. Abra e agende de novo.',
  'invalid-transition': 'Não saiu: o post já não é um rascunho. Confira em Fórum.',
};

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(`agenda-${id}`);

/** The day and the hour of an instant in Brasília: "2026-12-26", "09:00". */
export function brasilia(at: string | Date): [day: string, time: string] {
  const [day = '', time = ''] = new Date(at).toLocaleString('sv-SE', { timeZone: ZONE, dateStyle: 'short', timeStyle: 'short' }).split(' ');
  return [day, time];
}

/** The instant of a day and an hour of Brasília, which has no summer time. */
export function instant(day: string, time: string): Date {
  return new Date(`${day}T${time}:00-03:00`);
}

function dayText(day: string, options: Intl.DateTimeFormatOptions): string {
  return new Date(`${day}T12:00:00Z`).toLocaleDateString('pt-BR', { timeZone: 'UTC', ...options });
}

export function whenText(at: string | Date): string {
  const [day, time] = brasilia(at);
  return `${dayText(day, { weekday: 'long', day: 'numeric', month: 'long' })}, às ${time}`;
}

/** What a person must solve in this line; empty when it is fine. */
export function problem(entry: AgendaEntry, now: number): string {
  if (entry.state === 'FAILED') return PROBLEMS[entry.failure_code] ?? `Não saiu (${entry.failure_code}). Abra, confira e agende de novo.`;
  if (entry.state !== 'SCHEDULED') return '';
  if (entry.revision !== entry.approved_revision) return 'O texto mudou depois do agendamento e não vai sair assim. Abra, confira e agende de novo.';
  if (Date.parse(entry.publish_at) < now - LATE_AFTER) return 'Atrasado. O servidor tenta de novo a cada minuto; se continuar aqui, avise o suporte técnico.';
  return '';
}

export type Block = { kind: 'heading' | 'text'; text: string } | { kind: 'list'; items: string[] };

/** The same reading of plain text that the app and the site do. */
export function blocks(body: string): Block[] {
  return body.replace(/\r\n/g, '\n').split(/\n\s*\n/).map((raw) => raw.trim()).filter((raw) => raw !== '').map((text): Block => {
    const lines = text.split('\n').map((line) => line.trim()).filter((line) => line !== '');
    if (lines.every((line) => line.startsWith('- '))) return { kind: 'list', items: lines.map((line) => line.slice(2).trim()) };
    return { kind: lines.length === 1 && text.length <= 80 && !/[.:;,!?…]$/.test(text) ? 'heading' : 'text', text };
  });
}

export class AgendaView {
  private generation = 0;
  private person = '';
  private busy = false;
  // Changes when the person changes: an answer for the earlier one stops there.
  private session = 0;
  // Changes when the form gets another use: a late text never replaces it.
  private form = 0;
  // The post on the form: none while it is new, and its last saved text.
  private post: ForumPostDetail | null = null;
  // One operation for each step and content: a lost answer never acts twice.
  private operations = new Map<string, { content: string; id: string }>();

  constructor(private readonly api: AdminApi, private readonly allows: (permission: string) => boolean) {
    node('agenda-new').addEventListener('click', () => this.write());
    node('agenda-back').addEventListener('click', () => this.close());
    node('agenda-form').addEventListener('submit', (event) => {
      event.preventDefault();
      void this.save('schedule');
    });
    node('agenda-draft').addEventListener('click', () => void this.save('draft'));
    node('agenda-now').addEventListener('click', () => void this.save('now'));
    for (const id of ['title', 'excerpt', 'body', 'format', 'category']) input(id).addEventListener('input', () => this.preview());
    for (const id of ['day', 'time']) input(id).addEventListener('input', () => this.date());
  }

  /** The text on the form waits for the same person, never for another. */
  enter(person: string): void {
    if (person !== this.person) this.reset();
    this.person = person;
  }

  reset(): void {
    this.session += 1;
    this.leave();
    this.fill(null);
    node('agenda-write').hidden = true;
  }

  leave(): void {
    ++this.generation;
    for (const id of ['days', 'drafts', 'published']) clear(node(`agenda-${id}`));
    for (const id of ['status', 'error', 'drafts-status', 'published-status']) setAlert(`agenda-${id}`, '');
    for (const id of ['waiting', 'next', 'attention']) node(`agenda-${id}`).textContent = '—';
  }

  async load(done = ''): Promise<void> {
    this.leave();
    node('agenda-new').hidden = !this.allows('forum.publish');
    const ticket = this.generation;
    setAlert('agenda-status', done === '' ? 'Carregando…' : done);
    try {
      const [agenda, drafts] = await Promise.all([this.api.agenda(), this.allDrafts()]);
      if (ticket !== this.generation) return;
      const open = new Set(agenda.waiting.map((entry) => entry.post_id));
      this.days(agenda.waiting);
      this.drafts(drafts.filter((post) => !open.has(post.id)));
      this.published(agenda.published);
      setAlert('agenda-status', done !== '' ? done : agenda.waiting.length === 0 ? 'Nenhum post agendado. Escreva um e escolha o dia: ele aparece aqui.' : '');
    } catch (failure) {
      if (ticket !== this.generation) return;
      setAlert('agenda-status', done);
      if (!isUnauthorized(failure)) setAlert('agenda-error', errorMessage(failure));
    }
  }

  // Scheduled posts are drafts too, so one page could hide the older ones.
  private async allDrafts(): Promise<ForumPostSummary[]> {
    const posts: ForumPostSummary[] = [];
    let cursor = '';
    do {
      const page = await this.api.listForumPosts('draft', '', cursor, 50, 'EDITORIAL');
      posts.push(...page.items);
      cursor = page.next_cursor;
    } while (cursor !== '');
    return posts;
  }

  private days(entries: AgendaEntry[]): void {
    const now = Date.now();
    const next = entries.find((entry) => problem(entry, now) === '');
    const attention = entries.filter((entry) => problem(entry, now) !== '').length;
    node('agenda-waiting').textContent = String(entries.length - attention);
    node('agenda-attention').textContent = String(attention);
    if (next !== undefined) {
      const [day, time] = brasilia(next.publish_at);
      node('agenda-next').textContent = `${dayText(day, { day: '2-digit', month: '2-digit' })}, ${time}`;
    }
    let current = '';
    let posts: HTMLElement | null = null;
    for (const entry of entries) {
      const [day, time] = brasilia(entry.publish_at);
      if (day !== current || posts === null) {
        current = day;
        const row = add(node('agenda-days'), 'li', '', { class: 'agenda-day' });
        const title = add(row, 'h3');
        add(title, 'b', dayText(day, { day: '2-digit' }));
        add(title, 'span', dayText(day, { weekday: 'long' }));
        add(title, 'span', dayText(day, { month: 'long', year: 'numeric' }));
        posts = add(row, 'ul');
      }
      this.line(posts, entry, time, problem(entry, now));
    }
  }

  private line(list: HTMLElement, entry: AgendaEntry, time: string, trouble: string): void {
    const row = add(list, 'li', '', { class: 'agenda-post' });
    add(row, 'time', time, { datetime: entry.publish_at });
    const box = add(row, 'div');
    add(box, 'strong', entry.title);
    add(box, 'p', `${FORMATS[entry.format] ?? entry.format} · ${this.category(entry.category)}`);
    if (trouble !== '') add(box, 'p', trouble, { class: 'error' });
    if (!this.allows('forum.publish')) return;
    const actions = add(box, 'div', '', { class: 'admin-actions' });
    const named = (created: HTMLElement, action: string): void => created.setAttribute('aria-label', `${action}: ${entry.title}`);
    if (entry.kind === 'EDITORIAL') named(button(actions, 'Editar ou mudar a data', () => void this.open(entry.post_id, entry)), 'Editar ou mudar a data');
    // A text that changed is read first, on the form, and published from there.
    if (entry.revision === entry.approved_revision) named(button(actions, 'Publicar agora', () => void this.publishNow(entry)), 'Publicar agora');
    named(button(actions, 'Tirar da agenda', () => void this.cancel(entry)), 'Tirar da agenda');
  }

  private drafts(posts: ForumPostSummary[]): void {
    for (const post of posts) {
      const row = add(node('agenda-drafts'), 'li');
      add(row, 'strong', post.title);
      add(row, 'p', `${this.category(post.category)} · salvo em ${whenText(post.updated_at)}`);
      if (this.allows('forum.publish')) {
        button(add(row, 'div', '', { class: 'admin-actions' }), 'Continuar', () => void this.open(post.id)).setAttribute('aria-label', `Continuar: ${post.title}`);
      }
    }
    setAlert('agenda-drafts-status', posts.length === 0 ? 'Nenhum rascunho sem data.' : '');
  }

  private published(entries: AgendaEntry[]): void {
    for (const entry of entries) {
      const row = add(node('agenda-published'), 'li');
      add(row, 'strong', entry.title);
      add(row, 'p', `${FORMATS[entry.format] ?? entry.format} · ${entry.published_at === null ? '—' : whenText(entry.published_at)}${entry.visibility === 'HIDDEN' ? ' · oculto' : ''}`);
    }
    setAlert('agenda-published-status', entries.length === 0 ? 'Os posts que saírem pela agenda aparecem aqui.' : '');
  }

  private category(code: string): string {
    return node('agenda-category').querySelector(`option[value="${code}"]`)?.textContent?.trim() ?? code;
  }

  private write(): void {
    this.form += 1;
    if (this.post !== null) this.fill(null);
    this.show();
  }

  private show(): void {
    node('agenda-write').hidden = false;
    node('agenda-write-title').focus();
  }

  private close(): void {
    this.form += 1;
    node('agenda-write').hidden = true;
    // A draft on the screen stays only while it is new and not sent.
    if (this.post !== null) this.fill(null);
    node('agenda-new').focus();
  }

  private async open(id: string, entry?: AgendaEntry): Promise<void> {
    const ticket = this.generation;
    const form = ++this.form;
    setAlert('agenda-error', '');
    try {
      const post = await this.api.getForumPost(id);
      if (ticket !== this.generation || form !== this.form) return;
      this.fill(post, entry);
      this.show();
    } catch (failure) {
      if (ticket === this.generation && !isUnauthorized(failure)) setAlert('agenda-error', errorMessage(failure));
    }
  }

  private fill(post: ForumPostDetail | null, entry?: AgendaEntry): void {
    this.post = post;
    this.operations.clear();
    setAlert('agenda-write-error', '');
    setAlert('agenda-write-status', '');
    node('agenda-write-title').textContent = post === null ? 'Escrever post' : 'Editar post';
    node('agenda-draft').hidden = entry !== undefined;
    input('title').value = post?.title ?? '';
    input('excerpt').value = post?.excerpt ?? '';
    input('body').value = post?.body_text ?? '';
    input('category').value = post?.category ?? 'FUELS';
    input('format').value = entry?.format ?? 'NEWS';
    this.guide(post?.landing_route ?? '');
    const [day, time] = entry !== undefined && Date.parse(entry.publish_at) > Date.now() ? brasilia(entry.publish_at) : ['', '09:00'];
    input('day').value = day;
    input('day').min = brasilia(new Date())[0];
    input('time').value = time;
    this.preview();
    this.date();
  }

  // An older post may point to a guide that this build does not list.
  private guide(route: string): void {
    const select = node('agenda-guide');
    if (route !== '' && select.querySelector(`option[value="${route}"]`) === null) add(select, 'option', route, { value: route });
    input('guide').value = route;
  }

  private preview(): void {
    for (const [id, limit] of [['title', FORUM_TITLE_MAX], ['excerpt', FORUM_EXCERPT_MAX], ['body', FORUM_BODY_MAX]] as const) {
      const used = Array.from(input(id).value.trim()).length;
      node(`agenda-${id}-count`).textContent = `${used.toLocaleString('pt-BR')} de ${limit.toLocaleString('pt-BR')}`;
    }
    const paper = node('agenda-paper');
    clear(paper);
    const title = input('title').value.trim();
    const body = input('body').value.trim();
    if (title === '' && body === '') {
      add(paper, 'p', 'O post aparece aqui enquanto você escreve.', { class: 'agenda-blank' });
      return;
    }
    add(paper, 'p', this.category(input('category').value), { class: 'agenda-kicker' });
    add(paper, 'h4', title === '' ? 'Sem título' : title);
    if (input('excerpt').value.trim() !== '') add(paper, 'p', input('excerpt').value.trim(), { class: 'agenda-excerpt' });
    for (const block of blocks(body)) {
      if (block.kind === 'list') {
        const list = add(paper, 'ul');
        for (const item of block.items) add(list, 'li', item);
      } else {
        add(paper, block.kind === 'heading' ? 'h5' : 'p', block.text);
      }
    }
  }

  private date(): void {
    const at = instant(input('day').value, input('time').value);
    node('agenda-date-text').textContent = Number.isNaN(at.getTime()) ? 'Escolha o dia e a hora de Brasília.' : `Sai ${whenText(at)}, no horário de Brasília.`;
  }

  private operation(step: string, content: unknown): string {
    const text = JSON.stringify(content);
    const last = this.operations.get(step);
    if (last?.content === text) return last.id;
    const id = crypto.randomUUID();
    this.operations.set(step, { content: text, id });
    return id;
  }

  private check(mode: 'schedule' | 'draft' | 'now'): string | null {
    const wrong = forumTitleError(input('title').value) ?? forumExcerptError(input('excerpt').value) ?? forumBodyError(input('body').value);
    if (wrong !== null) return wrong;
    if (input('body').value.trim() === '') return 'Escreva o texto do post.';
    if (mode !== 'schedule') return null;
    const at = instant(input('day').value, input('time').value).getTime();
    if (Number.isNaN(at)) return 'Escolha o dia e a hora da publicação.';
    return at <= Date.now() ? 'Escolha um horário que ainda não passou.' : null;
  }

  private async save(mode: 'schedule' | 'draft' | 'now'): Promise<void> {
    if (this.busy) return;
    const wrong = this.check(mode);
    setAlert('agenda-write-error', wrong ?? '');
    if (wrong !== null) return;
    const title = input('title').value.trim();
    if (mode === 'now' && !window.confirm(`Publicar "${title}" agora, para todas as pessoas?`)) return;
    const at = instant(input('day').value, input('time').value);
    const format = input('format').value;
    const session = this.session;
    this.form += 1;
    this.hold(true);
    setAlert('agenda-write-status', 'Enviando…');
    try {
      const post = await this.text();
      if (session !== this.session) return;
      this.post = post;
      if (mode === 'schedule') {
        const body = { at: at.toISOString(), format, revision: post.revision };
        await this.api.schedulePost(post.id, post.revision, at.toISOString(), format,
          `Agenda do fórum: ${FORMATS[format]} para ${whenText(at)}`, this.operation('schedule', body));
      } else if (mode === 'now') {
        await this.api.publishForumPost(post.id, post.revision, 'Publicado agora pela agenda do fórum', this.operation('publish', post.revision));
      }
      if (session !== this.session) return;
      node('agenda-write').hidden = true;
      this.fill(null);
      await this.load(mode === 'schedule' ? `Agendado: "${title}" sai ${whenText(at)}.`
        : mode === 'now' ? `Publicado: "${title}" já está no app. O site mostra em cerca de meia hora.` : `Rascunho salvo: "${title}".`);
    } catch (failure) {
      if (session !== this.session) return;
      setAlert('agenda-write-status', '');
      // What was already saved stays saved: trying again continues from there.
      if (!isUnauthorized(failure)) setAlert('agenda-write-error', errorMessage(failure));
    } finally {
      this.hold(false);
    }
  }

  // Creates the draft, or saves its text only when something changed.
  private async text(): Promise<ForumPostDetail> {
    const content = {
      category: input('category').value, title: input('title').value.trim(), excerpt: input('excerpt').value.trim(),
      bodyText: input('body').value.trim(), landingRoute: input('guide').value,
    };
    let post = this.post;
    if (post === null) {
      post = await this.api.createForumPost({ ...content, reason: 'Escrito na agenda do fórum' }, this.operation('create', content));
    } else if (post.category !== content.category || post.title !== content.title || post.excerpt !== content.excerpt
      || post.body_text !== content.bodyText || post.landing_route !== content.landingRoute) {
      post = await this.api.editForumPost(post, { ...content, reason: 'Editado na agenda do fórum' },
        this.operation('edit', { content, revision: post.revision }));
    }
    return post;
  }

  private hold(on: boolean): void {
    this.busy = on;
    for (const id of ['save', 'draft', 'now', 'back']) node<HTMLButtonElement>(`agenda-${id}`).disabled = on;
  }

  private async act(done: string, run: () => Promise<unknown>): Promise<void> {
    if (this.busy) return;
    const session = this.session;
    this.hold(true);
    setAlert('agenda-error', '');
    try {
      await run();
      if (session !== this.session) return;
      // Done: the same action later, on the same line, is a new one.
      this.operations.clear();
      await this.load(done);
    } catch (failure) {
      if (session === this.session && !isUnauthorized(failure)) setAlert('agenda-error', errorMessage(failure));
    } finally {
      this.hold(false);
    }
  }

  private async publishNow(entry: AgendaEntry): Promise<void> {
    if (!window.confirm(`Publicar "${entry.title}" agora, para todas as pessoas?`)) return;
    await this.act(`Publicado: "${entry.title}" já está no app. O site mostra em cerca de meia hora.`,
      () => this.api.publishForumPost(entry.post_id, entry.approved_revision, 'Publicado agora pela agenda do fórum', this.operation('publish', entry)));
  }

  private async cancel(entry: AgendaEntry): Promise<void> {
    if (!window.confirm(`Tirar "${entry.title}" da agenda? O texto continua nos rascunhos.`)) return;
    await this.act(`"${entry.title}" saiu da agenda e continua nos rascunhos.`,
      () => this.api.unschedulePost(entry.post_id, 'Retirado da agenda do fórum', this.operation('cancel', entry)));
  }
}
