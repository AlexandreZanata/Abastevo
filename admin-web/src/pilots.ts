// Companies waiting for the pilot (B-BR-EMP-647..648). Rendered with
// textContent and createElement only. The list leaves with the view.

import { errorMessage, isUnauthorized, type AdminApi, type WaitingPilot } from './api.js';
import { isUuid } from './validators.js';

export const PILOTS_PATH = '/admin/pilots/';

function node<T extends HTMLElement>(id: string): T {
  const found = document.getElementById(id);
  if (found === null) throw new Error(`missing element #${id}`);
  return found as T;
}

// An unexpected shape shows nothing.
function parsePilots(raw: unknown): { items: WaitingPilot[]; more: boolean } {
  const page = raw as { items: WaitingPilot[]; more: boolean };
  if (!page.items.every((item) => isUuid(item.organization_id) && item.revision > 0 && Date.parse(item.requested_at) > 0)) {
    throw new Error('unexpected queue response');
  }
  return page;
}

export class PilotsView {
  private generation = 0;
  private busy = false;
  // An approval whose answer was lost repeats the same operation.
  private pending: { organizationId: string; reason: string; operationId: string } | null = null;

  constructor(
    private readonly api: AdminApi,
    private readonly newId: () => string,
    private readonly allows: (permission: string) => boolean,
    private readonly approved: () => void,
  ) {
    node<HTMLButtonElement>('pilots-refresh').addEventListener('click', () => void this.load());
  }

  leave(): void {
    ++this.generation;
    this.pending = null;
    this.render([], false);
    node('pilots-status').textContent = '';
    node('pilots-error').textContent = '';
  }

  async load(done = ''): Promise<void> {
    const ticket = ++this.generation;
    node('pilots-error').textContent = '';
    node('pilots-status').textContent = 'Carregando…';
    try {
      const page = parsePilots(await this.api.waitingPilots());
      if (ticket !== this.generation || window.location.pathname !== PILOTS_PATH) return;
      this.render(page.items, page.more);
      node('pilots-status').textContent = [done, page.items.length === 0 ? 'Nenhuma empresa aguardando liberação.' : ''].filter(Boolean).join(' ');
    } catch (failure) {
      if (ticket !== this.generation) return;
      this.render([], false);
      node('pilots-status').textContent = done;
      if (!isUnauthorized(failure)) node('pilots-error').textContent = errorMessage(failure);
    }
  }

  private async approve(pilot: WaitingPilot, reason: string): Promise<void> {
    if (this.busy) return;
    const text = reason.trim();
    if (text.length < 10 || text.length > 500) {
      node('pilots-error').textContent = 'Descreva em 10 a 500 caracteres como você conferiu a empresa.';
      return;
    }
    if (this.pending === null || this.pending.organizationId !== pilot.organization_id || this.pending.reason !== text) {
      this.pending = { organizationId: pilot.organization_id, reason: text, operationId: this.newId() };
    }
    this.busy = true;
    const ticket = this.generation;
    node('pilots-error').textContent = '';
    node('pilots-status').textContent = 'Liberando…';
    try {
      await this.api.approvePilot(pilot.organization_id, pilot.revision, text, this.pending.operationId);
      this.pending = null;
      if (ticket !== this.generation) return;
      this.approved();
      await this.load(`${pilot.name || 'Empresa'} liberada. O responsável já pode concluir a configuração.`);
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('pilots-status').textContent = '';
      if (!isUnauthorized(failure)) node('pilots-error').textContent = errorMessage(failure);
    } finally {
      this.busy = false;
    }
  }

  private render(items: WaitingPilot[], more: boolean): void {
    const list = node('pilots-list');
    while (list.firstChild) list.removeChild(list.firstChild);
    items.forEach((pilot, index) => {
      const add = (parent: HTMLElement, tag: string, text: string, attributes: Record<string, string> = {}): HTMLElement => {
        const child = document.createElement(tag);
        child.textContent = text;
        for (const [name, value] of Object.entries(attributes)) child.setAttribute(name, value);
        parent.appendChild(child);
        return child;
      };
      const item = add(list, 'li', '');
      add(item, 'h3', pilot.name || 'Cadastro sem nome');
      add(item, 'p', `Pedido em ${new Date(pilot.requested_at).toLocaleString('pt-BR')}. Protocolo: ${pilot.organization_id}`);
      if (!this.allows('companies.manage')) return;
      const form = add(item, 'form', '', { class: 'admin-form' });
      const id = `pilot-reason-${index}`;
      const label = add(form, 'label', 'Como você conferiu esta empresa', { class: 'admin-control', for: id });
      const reason = add(label, 'input', '', { id, maxlength: '500', autocomplete: 'off' }) as HTMLInputElement;
      add(form, 'button', 'Liberar empresa', { class: 'btn-dark' });
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        void this.approve(pilot, reason.value);
      });
    });
    node('pilots-more').hidden = !more;
  }
}
