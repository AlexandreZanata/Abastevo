// Companies waiting for the pilot (B-BR-EMP-647..648). Rendered with
// textContent and createElement only. The list leaves with the view.

import { ApiError, errorMessage, isUnauthorized, type AdminApi, type WaitingPilot } from './api.js';
import { add, clear, Commands, menuCount, node, restInside } from './dom.js';
import { isUuid } from './validators.js';

export const PILOTS_PATH = '/admin/pilots/';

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
  private readonly commands = new Commands('pilots-status', 'pilots-error', restInside('pilots-list'));
  // What is typed for a company is there again when the list is read again.
  private reasons = new Map<string, HTMLInputElement>();
  // False after the page is left: an answer that arrives then writes nothing.
  private open = false;

  constructor(
    private readonly api: AdminApi,
    private readonly allows: (permission: string) => boolean,
    private readonly approved: () => void,
  ) {
    node('pilots-refresh').addEventListener('click', () => void this.load());
  }

  // The approval on its way, or without an answer, keeps its operation: the same
  // person who comes back recovers it instead of sending another (B-BR-BO-112).
  leave(): void {
    ++this.generation;
    this.open = false;
    this.render([], false);
    for (const id of ['pilots-status', 'pilots-error']) node(id).textContent = '';
  }

  reset(): void {
    this.commands.reset();
  }

  async load(done = ''): Promise<void> {
    const ticket = ++this.generation;
    this.open = true;
    node('pilots-error').textContent = '';
    node('pilots-status').textContent = 'Carregando…';
    try {
      const page = parsePilots(await this.api.waitingPilots());
      if (ticket !== this.generation) return;
      this.render(page.items, page.more);
      if (!page.more) menuCount('pilots', page.items.length);
      node('pilots-status').textContent = [done, page.items.length === 0 ? 'Nenhuma empresa aguardando liberação.' : ''].filter(Boolean).join(' ');
    } catch (failure) {
      if (ticket !== this.generation) return;
      this.render([], false);
      node('pilots-status').textContent = done;
      if (!isUnauthorized(failure)) node('pilots-error').textContent = errorMessage(failure);
    }
  }

  private approve(pilot: WaitingPilot, reason: string): void {
    const text = reason.trim();
    if (text.length < 10 || text.length > 500) {
      node('pilots-error').textContent = 'Descreva em 10 a 500 caracteres como você conferiu a empresa.';
      return;
    }
    const name = pilot.name || 'Cadastro sem nome';
    void this.commands.run(pilot.organization_id, { revision: pilot.revision, text }, async (operation, waited) => {
      try {
        await this.api.approvePilot(pilot.organization_id, pilot.revision, text, operation);
      } catch (failure) {
        // Someone changed it first: show what is true now, then say why.
        if (failure instanceof ApiError && [404, 409].includes(failure.status) && waited() && this.open) await this.load();
        throw failure;
      }
      if (!waited() || !this.open) return;
      this.approved();
      await this.load(`${name} liberada. O responsável já pode concluir a configuração.`);
    }, (message) => { node('pilots-error').textContent = message === '' || !this.open ? '' : `${name}: ${message}`; });
  }

  private render(items: WaitingPilot[], more: boolean): void {
    const typed = this.reasons;
    this.reasons = new Map();
    const list = node('pilots-list');
    clear(list);
    items.forEach((pilot, index) => {
      const item = add(list, 'li');
      add(item, 'h3', pilot.name || 'Cadastro sem nome');
      add(item, 'p', `Pedido em ${new Date(pilot.requested_at).toLocaleString('pt-BR')}. Protocolo: ${pilot.organization_id}`);
      if (!this.allows('companies.manage')) return;
      const form = add(item, 'form', '', { class: 'admin-form' });
      const id = `pilot-reason-${index}`;
      const label = add(form, 'label', 'Como você conferiu esta empresa', { class: 'admin-control', for: id });
      const reason = add<HTMLInputElement>(label, 'input', '', { id, maxlength: '500', autocomplete: 'off' });
      reason.value = typed.get(pilot.organization_id)?.value ?? '';
      this.reasons.set(pilot.organization_id, reason);
      add<HTMLButtonElement>(form, 'button', 'Liberar empresa', { class: 'btn-dark' }).disabled = this.commands.busy;
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        this.approve(pilot, reason.value);
      });
    });
    node('pilots-more').hidden = !more;
  }
}
