// The page of the audit: who did what, newest first.

import type { AdminApi, AuditEvent } from './api.js';
import { AUDIT_ACTIONS, auditActor, auditCode, auditName } from './audit.js';
import { add, button, node, PagedList, when } from './dom.js';

export const AUDIT_PATH = '/admin/audit/';

const OWNER = 'owner';
// Who can be filtered by. Nobody acted without a session, and an earlier server
// names an employee without the ID.
const actorId = (event: AuditEvent): string => event.member_id ?? (event.session_id && !event.member_name ? OWNER : '');

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(`audit-${id}`);

export class AuditView {
  // The filter the cursor was issued for: the server seals the cursor to it, so
  // "more" must not read edited fields that nobody applied.
  private filter = { action: '', target: '', member: '' };
  // The person whose name was chosen in a row, or everybody.
  private person = { id: '', name: '' };
  private readonly events: PagedList<AuditEvent>;

  constructor(api: AdminApi) {
    this.events = new PagedList<AuditEvent>('audit', async (cursor) => {
      if (cursor === '') this.filter = { action: auditCode(input('action').value), target: input('target').value.trim(), member: this.person.id };
      const { action, target, member } = this.filter;
      const page = await api.listAudit(action, target, cursor, member);
      // A server without this filter answers everybody.
      return member === OWNER ? { ...page, items: page.items.filter((event) => actorId(event) === OWNER) } : page;
    }, (list, event) => this.row(list, event), 'Nenhum registro com este filtro.');
    for (const [code, name] of AUDIT_ACTIONS) add(node('audit-actions'), 'option', '', { value: name, label: code });
    node('audit-filter-form').addEventListener('submit', (event) => {
      event.preventDefault();
      this.load();
    });
    node('audit-everybody').addEventListener('click', () => {
      this.choose('', '');
      this.load();
      node('audit-title').focus();
    });
  }

  // The earlier rows leave first: without an answer they would stay under the
  // filter, and the name, that the person chose now.
  load(): void {
    this.events.leave();
    void this.events.load();
  }

  leave(): void {
    this.events.leave();
  }

  reset(): void {
    for (const id of ['action', 'target']) input(id).value = '';
    this.choose('', '');
  }

  private choose(id: string, name: string): void {
    this.person = { id, name };
    node('audit-person').hidden = id === '';
    node('audit-person-name').textContent = id === '' ? '' : `Só o que ${name} fez depois de entrar no painel. Entradas recusadas e convites aceitos não aparecem.`;
  }

  private row(list: HTMLElement, event: AuditEvent): void {
    const row = add(list, 'li');
    const name = auditName(event.action);
    add(row, 'strong', name);
    // The hash tells two addresses apart; the server never sends the address.
    const address = event.client_ip_hash ? `endereço ${event.client_ip_hash.slice(0, 8)}` : '';
    const actor = auditActor(event);
    const id = actorId(event);
    const line = add(row, 'span');
    if (id === '') add(line, 'span', actor);
    else {
      button(line, actor, () => {
        this.choose(id, id === OWNER ? 'o dono' : actor);
        this.load();
        node('audit-everybody').focus();
      }, 'admin-name').setAttribute('aria-label', `Mostrar só o que ${actor} fez`);
    }
    add(line, 'span', ['', when(event.at), address, `alvo ${event.target_id}`, name === event.action ? '' : event.action].filter((part, at) => at === 0 || part !== '').join(' · '));
    add(row, 'p', event.reason);
  }
}
