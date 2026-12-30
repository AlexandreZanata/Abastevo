// The page of the audit: who did what, newest first.

import type { AdminApi, AuditEvent } from './api.js';
import { auditActor, auditName } from './audit.js';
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
      if (cursor === '') this.filter = { action: input('action').value.trim(), target: input('target').value.trim() };
      return api.listAudit(this.filter.action, this.filter.target, cursor);
    }, (list, event) => this.row(list, event), '');
    node('audit-filter-form').addEventListener('submit', (event) => {
      event.preventDefault();
      this.load();
    });
  }

  load(): void {
    void this.events.load();
  }

  private row(list: HTMLElement, event: AuditEvent): void {
    const row = add(list, 'li');
    const name = auditName(event.action);
    add(row, 'strong', name);
    add(row, 'span', `${auditActor(event)} · ${when(event.at)} · alvo ${event.target_id}${name === event.action ? '' : ` · ${event.action}`}`);
    add(row, 'p', event.reason);
  }
}
