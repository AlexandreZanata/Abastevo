import { type CompanyTransport } from './api.js';
import { dateTime } from './format.js';
import { type Authority } from './model.js';
import { Inbox } from './notices.js';

export function mountInbox(doc: Document, browser: Window, api: CompanyTransport, lost: (message: string) => void) {
  const make = <K extends keyof HTMLElementTagNameMap>(parent: HTMLElement, tag: K, id: string, value = '', style = '') => {
    const node = doc.createElement(tag);
    if (id) node.id = 'notices-' + id;
    node.textContent = value; node.className = style; parent.append(node); return node;
  };
  const button = (parent: HTMLElement, id: string, title: string, click: () => void) => {
    const node = make(parent, 'button', id, title, 'button-quiet');
    node.type = 'button'; node.onclick = click; return node;
  };
  const panel = make(doc.getElementById('workspace')!, 'section', 'panel', '', 'mission-board');
  panel.hidden = true; panel.setAttribute('aria-labelledby', 'notices-title');
  const heading = make(make(panel, 'div', '', '', 'section-heading'), 'div', '');
  const company = make(heading, 'p', 'company', '', 'eyebrow');
  make(heading, 'h2', 'title', 'Minhas notificações').tabIndex = -1;
  make(panel, 'p', '', 'Os avisos e as preferências valem para seu vínculo com esta empresa. Avisos obrigatórios permanecem ativos.', 'field-help');
  const controls = make(panel, 'div', '', '', 'state-actions');
  // The menu count follows what the person just consulted or read.
  const then = (work: Promise<void>) => { void work.then(() => inbox.count()); };
  const unread = button(controls, 'unread', 'Ver não lidas', () => { then(inbox.list(true)); });
  const all = button(controls, 'all', 'Ver todas', () => { then(inbox.list(false)); });
  button(controls, 'preferences', 'Consultar preferências', () => { void inbox.preferences(); });
  const status = make(panel, 'p', 'status'); status.setAttribute('role', 'status'); status.setAttribute('aria-live', 'polite');
  const retry = button(panel, 'retry', 'Tentar o mesmo pedido', () => { then(inbox.retry()); });
  const headingList = make(panel, 'h3', 'heading');
  const messages = make(panel, 'ul', 'list', '', 'record-list'); messages.setAttribute('aria-labelledby', headingList.id);
  const next = button(panel, 'next', 'Mais notificações', () => { void inbox.next(); });
  const title = make(panel, 'h3', 'options-title', 'Preferências de avisos no painel');
  const options = make(panel, 'ul', 'options', '', 'record-list'); options.setAttribute('aria-labelledby', title.id);
  const inbox = new Inbox(api, draw, lost);
  let notices = inbox.state.items, choices = inbox.state.preferences;
  // Beside the section in the menu, and on its group while that is closed.
  function badge(waiting: string): void {
    const link = doc.querySelector<HTMLElement>('#workspace-nav a[href="#notices"]');
    for (const [id, parent] of [['notices-count', link], ['notices-group-count', link?.closest('details')?.querySelector('summary')]] as const) {
      if (!parent) continue;
      let node = doc.getElementById(id);
      if (!node) { node = doc.createElement('b'); node.id = id; node.className = 'portal-count'; parent.append(node); }
      node.textContent = waiting; node.hidden = !waiting;
    }
  }
  function draw(state: Inbox['state']) {
    badge(state.waiting);
    panel.hidden = !state.authority;
    company.textContent = state.authority?.organization.name ?? '';
    status.textContent = state.busy ? 'Consultando o servidor…' : state.message;
    retry.hidden = !inbox.retryable; next.hidden = !state.cursor;
    const listed = !!state.items.length || !!state.cursor;
    headingList.hidden = messages.hidden = !listed;
    title.hidden = options.hidden = !state.preferences.length;
    unread.setAttribute('aria-pressed', String(listed && state.unread));
    all.setAttribute('aria-pressed', String(listed && !state.unread));
    headingList.textContent = state.unread ? 'Não lidas' : 'Todas as notificações';
    if (notices !== state.items) {
      notices = state.items; messages.replaceChildren();
      for (const item of notices) {
        const row = make(messages, 'li', '');
        make(row, 'strong', '', item.title);
        make(row, 'p', '', item.text);
        make(row, 'p', '', dateTime(item.created) + (item.read ? ' · Lida em ' + dateTime(item.read) : ' · Não lida'), 'field-help');
        if (!item.read) {
          const mark = button(row, '', 'Marcar como lida', () => { then(inbox.mark(item.id, browser.crypto.randomUUID())); });
          mark.setAttribute('aria-label', 'Marcar como lida — ' + item.title + ' de ' + dateTime(item.created));
        }
      }
    }
    if (choices !== state.preferences) {
      choices = state.preferences; options.replaceChildren();
      for (const pref of choices) {
        const row = make(options, 'li', '');
        make(row, 'strong', '', pref.title);
        make(row, 'p', '', pref.mandatory ? 'Obrigatório · Sempre ativo' : pref.muted ? 'Silenciado' : 'Ativo');
        if (!pref.mandatory) {
          const label = pref.muted ? 'Voltar a receber' : 'Silenciar';
          const change = button(row, '', label, () => { void inbox.change(pref.kind, browser.crypto.randomUUID()); });
          change.setAttribute('aria-label', label + ' — ' + pref.title);
        }
      }
    }
    for (const b of panel.querySelectorAll('button')) b.disabled = state.busy || inbox.retryable && b !== retry;
  }
  return {
    select(authority?: Authority): void { inbox.select(authority); void inbox.count(); },
    clear(): void { inbox.clear(); },
  };
}
