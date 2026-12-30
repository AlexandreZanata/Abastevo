// The page of the audit: who did what, newest first.

import type { AdminApi, AuditEvent } from './api.js';
import { AUDIT_ACTIONS, auditActor, auditCode, auditName } from './audit.js';
import { add, node, PagedList, when } from './dom.js';

export const AUDIT_PATH = '/admin/audit/';

const input = (id: string): HTMLInputElement => node<HTMLInputElement>(`audit-${id}`);

export class AuditView {
  // The filter the cursor was issued for: the server seals the cursor to it, so
  // "more" must not read edited fields that nobody applied.
  private filter = { action: '', target: '' };
  private readonly events: PagedList<AuditEvent>;

  constructor(api: AdminApi) {
    this.events = new PagedList<AuditEvent>('audit', (cursor) => {
      if (cursor === '') this.filter = { action: auditCode(input('action').value), target: input('target').value.trim() };
      return api.listAudit(this.filter.action, this.filter.target, cursor);
    }, (list, event) => this.row(list, event), 'Nenhum registro com este filtro.');
    for (const [code, name] of AUDIT_ACTIONS) add(node('audit-actions'), 'option', '', { value: name, label: code });
    node('audit-filter-form').addEventListener('submit', (event) => {
      event.preventDefault();
      this.load();
    });
  }

  load(): void {
    void this.events.load();
  }

  leave(): void {
    this.events.leave();
  }

  reset(): void {
    for (const id of ['action', 'target']) input(id).value = '';
  }

  private row(list: HTMLElement, event: AuditEvent): void {
    const row = add(list, 'li');
    const name = auditName(event.action);
    add(row, 'strong', name);
    // The hash tells two addresses apart; the server never sends the address.
    const address = event.client_ip_hash ? `endereço ${event.client_ip_hash.slice(0, 8)}` : '';
    add(row, 'span', [auditActor(event), when(event.at), address, `alvo ${event.target_id}`, name === event.action ? '' : event.action].filter(Boolean).join(' · '));
    add(row, 'p', event.reason);
  }
}
