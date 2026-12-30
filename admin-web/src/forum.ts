// The editorial forum: publications, the open one, comments that wait for a
// review, and the rights of each source.

import {
  errorMessage,
  isUnauthorized,
  type AdminApi,
  type ForumCommentReview,
  type ForumPostDetail,
  type ForumPostSummary,
} from './api.js';
import { add, button, clear, Commands, node, openPart, PagedList, restButtons, restInside, setAlert, when } from './dom.js';
import { stateName } from './labels.js';
import { recount } from './overview.js';
import { forumBodyError, forumExcerptError, forumLandingRouteError, forumTitleError, reasonError } from './validators.js';

export const FORUM_PATH = '/admin/forum/';

type Draft = Parameters<AdminApi['editForumPost']>[1];
type Form = 'create' | 'edit';

const PAGE = 20;
const input = (id: string): HTMLInputElement => node<HTMLInputElement>(`forum-${id}`);

// The fields that both forms have, as they are on the page.
function fields(form: Form): Record<'category' | 'title' | 'excerpt' | 'body' | 'route', HTMLInputElement> {
  return {
    category: input(`${form}-category`),
    title: input(`${form}-title-input`),
    excerpt: input(`${form}-excerpt-input`),
    body: input(`${form}-body-input`),
    route: input(`${form}-landing-route-input`),
  };
}

// What a form would send, or null after saying what is wrong with it.
function written(form: Form): Draft | null {
  const { category, title, excerpt, body, route } = fields(form);
  const reason = input(`${form}-reason`).value;
  const invalid = forumTitleError(title.value) ?? forumExcerptError(excerpt.value) ?? forumBodyError(body.value)
    ?? forumLandingRouteError(route.value) ?? reasonError(reason);
  setAlert(`forum-${form}-error`, invalid ?? '');
  if (invalid !== null) return null;
  return {
    category: category.value,
    title: title.value.trim(),
    excerpt: excerpt.value.trim(),
    bodyText: body.value.trim(),
    landingRoute: route.value.trim(),
    reason: reason.trim(),
  };
}

// The names are the ones of the filter on the same page.
function categoryName(code: string): string {
  return input('filter-category').querySelector(`option[value="${code}"]`)?.textContent ?? code;
}

export class ForumView {
  // The filter that the list shows. An edited one waits for its button.
  private filter = { status: 'all', category: '' };
  private open: ForumPostDetail | null = null;
  private readonly posts: PagedList<ForumPostSummary>;
  private readonly comments: PagedList<ForumCommentReview>;
  private readonly creating = new Commands('forum-create-status', 'forum-create-error', restButtons('forum-create-btn'));
  // Both work on the open post, so one waits for the other.
  private readonly edits = new Commands('forum-edit-status', 'forum-edit-error', (busy) => this.rest(busy));
  private readonly decisions = new Commands('forum-detail-status', 'forum-detail-error', (busy) => this.rest(busy));
  private changing = false;
  private readonly reviews = new Commands('forum-comments-status', 'forum-comments-error', restInside('forum-comments'));

  constructor(private readonly api: AdminApi) {
    this.posts = new PagedList<ForumPostSummary>(
      'forum',
      (cursor) => api.listForumPosts(this.filter.status, this.filter.category, cursor, PAGE),
      (list, post) => this.postRow(list, post),
      '',
      { list: 'forum-posts', error: 'forum-list-error' },
    );
    this.comments = new PagedList<ForumCommentReview>(
      'forum-comments',
      (cursor) => api.listPendingForumComments(cursor, PAGE),
      (list, comment) => this.commentRow(list, comment),
      'Nenhum comentário aguardando revisão.',
      { list: 'forum-comments' },
    );
    this.onSubmit('filter-form', () => {
      this.filter = { status: input('filter-status').value, category: input('filter-category').value };
      void this.posts.load();
    });
    this.onSubmit('create-form', () => this.create());
    this.onSubmit('edit-form', () => this.edit());
    this.onSubmit('publish-form', () => this.publish());
    this.onSubmit('reject-form', () => this.reject());
    this.onSubmit('visibility-form', () => this.setVisibility());
  }

  load(): void {
    void this.posts.load();
    void this.comments.load();
    void this.loadSources();
  }

  signOut(): void {
    this.open = null;
  }

  private onSubmit(form: string, run: () => void): void {
    node(`forum-${form}`).addEventListener('submit', (event) => {
      event.preventDefault();
      run();
    });
  }

  private postRow(list: HTMLElement, post: ForumPostSummary): void {
    const row = add(list, 'li', '', { class: 'admin-list-item forum-post-item' });
    const header = add(row, 'div', '', { class: 'forum-post-header' });
    add(header, 'strong', post.title);
    add(header, 'span', ` · ${stateName(post.publication_state)} · ${stateName(post.visibility)} · ${categoryName(post.category)} · revisão ${post.revision} · ${when(post.created_at)}`, { class: 'forum-post-meta' });
    if (post.excerpt !== '') add(row, 'p', post.excerpt, { class: 'forum-post-excerpt' });
    button(add(row, 'div', '', { class: 'forum-post-actions' }), 'Ver / Editar', () => void this.select(post.id));
  }

  // The text renders only through textContent, and each decision carries the
  // reviewed revision, so an edit made after the operator read it is refused
  // with a conflict instead of being approved.
  private commentRow(list: HTMLElement, comment: ForumCommentReview): void {
    const row = add(list, 'li', '', { class: 'admin-list-item forum-post-item' });
    add(row, 'strong', comment.public_alias === '' ? 'Autor sem apelido' : comment.public_alias);
    add(row, 'span', ` · revisão ${comment.revision} · ${when(comment.created_at)}`);
    add(row, 'p', comment.body_text, { class: 'forum-post-excerpt' });
    add(row, 'span', `Post ${comment.post_id}${comment.parent_id ? ` · resposta a ${comment.parent_id}` : ''}`);
    for (const approve of [true, false]) {
      const form = add(row, 'form', '', { class: 'inline-form' });
      const reason = add<HTMLInputElement>(form, 'input', '', {
        type: 'text', name: approve ? 'approve-reason' : 'reject-reason', placeholder: 'Motivo da decisão (10+ caracteres)', 'aria-label': 'Motivo da decisão',
      });
      add(form, 'button', approve ? 'Aprovar' : 'Rejeitar', { type: 'submit', class: approve ? 'btn-dark' : 'admin-secondary' });
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        this.review(comment, approve, reason.value);
      });
    }
  }

  private review(comment: ForumCommentReview, approve: boolean, reason: string): void {
    const invalid = reasonError(reason);
    if (invalid !== null) {
      setAlert('forum-comments-error', invalid);
      return;
    }
    if (!window.confirm(`${approve ? 'Aprovar' : 'Rejeitar'} este comentário?`)) return;
    const text = reason.trim();
    void this.reviews.run(`${comment.id}/${approve ? 'publish' : 'reject'}`, { revision: comment.revision, reason: text }, async (operation) => {
      await this.api.reviewForumComment(comment.id, approve, comment.revision, text, operation);
      void recount(this.api, 'forum-comments');
      await this.comments.load(approve ? 'Comentário aprovado.' : 'Comentário rejeitado.');
    });
  }

  private async select(id: string): Promise<void> {
    for (const alert of ['list', 'detail', 'edit']) setAlert(`forum-${alert}-error`, '');
    try {
      this.show(await this.api.getForumPost(id));
      openPart('forum-detail-card');
    } catch (failure) {
      if (!isUnauthorized(failure)) setAlert('forum-list-error', errorMessage(failure));
    }
  }

  private show(post: ForumPostDetail): void {
    this.open = post;
    node('forum-detail-card').hidden = false;
    const facts = {
      id: post.id,
      state: stateName(post.publication_state),
      visibility: stateName(post.visibility),
      revision: String(post.revision),
      source: post.source_name,
      'landing-route': post.landing_route || '—',
      created: when(post.created_at),
      updated: when(post.updated_at),
      published: when(post.published_at),
    };
    for (const [name, value] of Object.entries(facts)) node(`forum-detail-${name}`).textContent = value;

    const edit = fields('edit');
    edit.category.value = post.category;
    edit.title.value = post.title;
    edit.excerpt.value = post.excerpt;
    edit.body.value = post.body_text;
    edit.route.value = post.landing_route;
    input('edit-reason').value = '';
    setAlert('forum-edit-error', '');

    for (const name of ['publish', 'reject', 'visibility']) input(`${name}-reason`).value = '';
    this.offer();
  }

  // What the open post still accepts. Its buttons rest while one of them works.
  private offer(): void {
    const { publication_state: state, visibility } = this.open ?? { publication_state: '', visibility: '' };
    const [published, rejected] = [state === 'PUBLISHED', state === 'REJECTED'];
    this.action('publish', published ? 'Já publicado' : 'Publicar', published);
    this.action('reject', rejected ? 'Já rejeitado' : 'Rejeitar', published || rejected);
    this.action('visibility', visibility === 'HIDDEN' ? 'Exibir' : 'Ocultar', false);
    node<HTMLButtonElement>('forum-edit-btn').disabled = this.changing;
  }

  private action(name: string, label: string, done: boolean): void {
    const press = node<HTMLButtonElement>(`forum-${name}-btn`);
    press.textContent = label;
    press.disabled = done || this.changing;
    input(`${name}-reason`).disabled = done;
  }

  private rest(busy: boolean): void {
    this.changing = busy;
    this.offer();
  }

  private create(): void {
    const draft = written('create');
    if (draft === null) return;
    void this.creating.run('create', draft, async (operation) => {
      const post = await this.api.createForumPost(draft, operation);
      const { title, excerpt, body, route } = fields('create');
      for (const part of [title, excerpt, body, route, input('create-reason')]) part.value = '';
      this.show(post);
      node('forum-create-status').textContent = `Rascunho criado: "${post.title}".`;
      void this.posts.load();
    });
  }

  private edit(): void {
    const post = this.open;
    if (post === null || this.changing) return;
    const draft = written('edit');
    if (draft === null) return;
    void this.edits.run(`${post.id}/edit`, { revision: post.revision, draft }, async (operation) => {
      this.show(await this.api.editForumPost(post, draft, operation));
      node('forum-edit-status').textContent = 'Edição salva.';
      void this.posts.load();
    });
  }

  private publish(): void {
    if (this.open?.publication_state === 'PUBLISHED') return;
    this.decide('publish', (title) => `Publicar "${title}" no feed editorial?`, 'Publicado', (post, reason, operation) => this.api.publishForumPost(post.id, post.revision, reason, operation));
  }

  private reject(): void {
    if (this.open?.publication_state === 'PUBLISHED' || this.open?.publication_state === 'REJECTED') return;
    this.decide('reject', (title) => `Rejeitar "${title}"?`, 'Rejeitado', (post, reason, operation) => this.api.rejectForumPost(post.id, post.revision, reason, operation));
  }

  private setVisibility(): void {
    const hide = this.open?.visibility !== 'HIDDEN';
    this.decide('visibility', (title) => `${hide ? 'Ocultar' : 'Exibir'} "${title}"?`, hide ? 'Oculto' : 'Visível de novo',
      (post, reason, operation) => this.api.setForumPostVisibility(post.id, hide, post.revision, reason, operation));
  }

  // A decision over the open post as it was read.
  private decide(name: string, question: (title: string) => string, done: string, run: (post: ForumPostDetail, reason: string, operation: string) => Promise<ForumPostDetail>): void {
    const post = this.open;
    if (post === null || this.changing) return;
    const reason = input(`${name}-reason`).value.trim();
    const invalid = reasonError(reason);
    setAlert('forum-detail-error', invalid ?? '');
    if (invalid !== null || !window.confirm(question(post.title))) return;
    void this.decisions.run(`${post.id}/${done}`, { revision: post.revision, reason }, async (operation) => {
      this.show(await run(post, reason, operation));
      node('forum-detail-status').textContent = `${done}: "${post.title}".`;
      void this.posts.load();
    });
  }

  private async loadSources(): Promise<void> {
    setAlert('forum-sources-error', '');
    try {
      const sources = await this.api.listForumSources();
      const list = node('forum-sources-list');
      clear(list);
      for (const source of sources) {
        const main = add(add(list, 'li', '', { class: 'admin-list-item' }), 'div', '', { class: 'item-main' });
        add(main, 'strong', `${source.name} (${source.code})`);
        add(main, 'span', [
          source.rights_status === 'APPROVED' ? 'Direitos: Aprovados' : 'Direitos: Negados / Pendentes',
          source.publication_enabled ? 'Publicação: Ativa' : 'Publicação: Bloqueada',
          source.checkpoint_last_status ? `Status: ${source.checkpoint_last_status} (${source.checkpoint_failures} falhas)` : 'Sem coletas',
        ].join(' • '), { class: 'item-meta' });
      }
    } catch (failure) {
      if (!isUnauthorized(failure)) setAlert('forum-sources-error', errorMessage(failure));
    }
  }
}
