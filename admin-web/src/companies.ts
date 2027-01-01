// The companies page: every company, its suspension and its return
// (B-BR-EMP-686..689). The approval of a pilot stays in pilots.ts.

import { ApiError, type AdminApi } from './api.js';
import { add, button, clear, Commands, field, node, openTab, PagedList, type Page } from './dom.js';
import { PilotsView } from './pilots.js';
import { reasonError } from './validators.js';

export { PILOTS_PATH } from './pilots.js';
const COMPANIES = '/v1/admin/organizations';

const STATES: Record<string, string> = {
  PENDING_SETUP: 'Em configuração', ACTIVE: 'Ativa', SUSPENDED: 'Suspensa', ARCHIVED: 'Arquivada', CLOSED: 'Encerrada',
};
const REASONS: Record<string, string> = {
  BILLING: 'Cobrança', TERMS: 'Termos de uso', SECURITY: 'Segurança', LEGAL: 'Exigência legal', OWNER_REQUEST: 'Pedido do proprietário',
};
const MODES: Record<string, string> = { PILOT: 'Piloto', SYNTHETIC: 'Demonstração' };

interface Company {
  organization_id: string;
  name: string;
  state: string;
  suspension_reason: string;
  data_mode: string;
  awaiting_approval: boolean;
  revision: number;
  created_at: string;
  active_members: number;
  assets_in_use: number;
}
type Changed = Pick<Company, 'state' | 'revision' | 'suspension_reason'>;

interface Change {
  path: 'suspend' | 'reactivate';
  button: string;
  send: string;
  done: string;
  effect: string;
}
const SUSPEND: Change = {
  path: 'suspend', button: 'Suspender', send: 'Suspender empresa', done: 'suspensa',
  effect: 'As pessoas da empresa continuam consultando e exportando, mas não registram trabalho novo até a reativação. O que foi feito em campo antes da suspensão ainda pode chegar e fica para conferência.',
};
const REACTIVATE: Change = {
  path: 'reactivate', button: 'Reativar', send: 'Reativar empresa', done: 'reativada',
  effect: 'As pessoas da empresa voltam a registrar. O que ficou para conferência continua esperando a empresa.',
};
const CHANGES: Record<string, Change> = { ACTIVE: SUSPEND, SUSPENDED: REACTIVATE };

const title = (company: Company): string => company.name || 'Cadastro sem nome';
const amount = (total: number, one: string, many: string): string => `${total.toLocaleString('pt-BR')} ${total === 1 ? one : many}`;

export class CompaniesView {
  private generation = 0;
  private forms = 0;
  private filter = { state: '', name: '' };
  private close: () => void = () => {};
  private readonly pilots: PilotsView;
  private readonly list: PagedList<Company>;
  private readonly commands = new Commands('companies-status', 'companies-error');

  constructor(private readonly api: AdminApi, private readonly allows: (permission: string) => boolean) {
    this.pilots = new PilotsView(api, allows, () => void this.list.load());
    this.list = new PagedList<Company>('companies', (cursor) => {
      if (cursor === '') this.close();
      return this.api.read<Page<Company>>(`${COMPANIES}?${new URLSearchParams({ ...this.filter, cursor }).toString()}`);
    }, (list, company) => this.show(add(list, 'li'), company), (append, more) => {
      if (more) return 'Nada entre as empresas mais novas. Use “Carregar mais” para continuar a procura.';
      return append ? 'Não há outras empresas nesta procura.' : 'Nenhuma empresa encontrada.';
    });
    const search = (): void => {
      this.filter = { state: node<HTMLSelectElement>('companies-state').value, name: node<HTMLInputElement>('companies-name').value.trim() };
      void this.list.load();
    };
    node('companies-filter').addEventListener('submit', (event) => { event.preventDefault(); search(); });
    node('companies-state').addEventListener('change', search);
  }

  load(): void {
    void this.pilots.load();
    void this.list.load();
  }

  leave(): void {
    ++this.generation;
    this.close();
    this.pilots.leave();
    this.list.leave();
  }

  reset(): void {
    this.commands.reset();
    this.pilots.reset();
    this.filter = { state: '', name: '' };
    node<HTMLSelectElement>('companies-state').value = '';
    node<HTMLInputElement>('companies-name').value = '';
  }

  // The row is painted again after a change, so the place in the list stays.
  private show(row: HTMLElement, company: Company): HTMLButtonElement | null {
    clear(row);
    add(row, 'strong', title(company));
    const reason = company.suspension_reason === '' ? '' : ` (${REASONS[company.suspension_reason] ?? company.suspension_reason})`;
    add(row, 'span', [` ${STATES[company.state] ?? company.state}${reason}`, MODES[company.data_mode] ?? company.data_mode,
      `cadastrada em ${new Date(company.created_at).toLocaleDateString('pt-BR')}`,
      amount(company.active_members, 'pessoa com acesso', 'pessoas com acesso'),
      amount(company.assets_in_use, 'veículo ou equipamento em uso', 'veículos ou equipamentos em uso'),
      `código ${company.organization_id}`].join(' · '));
    if (company.awaiting_approval) {
      const waiting = add(row, 'div', '', { class: 'admin-actions' });
      add(waiting, 'span', 'Aguardando liberação.');
      button(waiting, 'Ir para os pedidos', () => {
        openTab('view-pilots', 'pilots-section');
        node('pilots-title').focus();
      });
    }
    const change = CHANGES[company.state];
    if (change === undefined || !this.allows('companies.manage')) return null;
    const actions = add(row, 'div', '', { class: 'admin-actions' });
    const opener = button(actions, change.button, () => this.open(row, opener, company, change));
    opener.setAttribute('aria-label', `${change.button} ${title(company)}`);
    opener.setAttribute('aria-expanded', 'false');
    return opener;
  }

  // One form at a time, inside the row of its company.
  private open(row: HTMLElement, opener: HTMLButtonElement, company: Company, change: Change): void {
    const again = opener.getAttribute('aria-expanded') === 'true';
    this.close();
    if (again) return;
    const id = `companies-form-${++this.forms}`;
    const form = add<HTMLFormElement>(row, 'form', '', { class: 'admin-form', id, 'aria-label': `${change.button} ${title(company)}` });
    form.noValidate = true;
    add(form, 'p', change.effect);
    let kind: HTMLSelectElement | null = null;
    if (change === SUSPEND) {
      const label = add(form, 'label', 'Tipo de motivo', { class: 'admin-control', for: `${id}-kind` });
      kind = add<HTMLSelectElement>(label, 'select', '', { id: `${id}-kind`, required: '' });
      add(kind, 'option', 'Escolha', { value: '' });
      for (const [code, text] of Object.entries(REASONS)) add(kind, 'option', text, { value: code });
      kind.value = '';
    }
    const reason = field(form, `${id}-reason`, 'Motivo por escrito, para a auditoria (10 a 500 caracteres)', 'textarea', { rows: '3', maxlength: '500', required: '' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    add(actions, 'button', change.send, { class: 'btn-dark', type: 'submit' });
    button(actions, 'Cancelar', () => { this.close(); opener.focus(); });
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      this.send(row, company, change, kind, reason);
    });
    opener.setAttribute('aria-expanded', 'true');
    this.close = () => {
      row.removeChild(form);
      opener.setAttribute('aria-expanded', 'false');
      this.close = () => {};
    };
    (kind ?? reason).focus();
  }

  private send(row: HTMLElement, company: Company, change: Change, kind: HTMLSelectElement | null, reason: HTMLInputElement): void {
    const refuse = (text: string, control: HTMLElement): void => {
      node('companies-error').textContent = text;
      control.focus();
    };
    // The return names the reason that is open; the server compares both.
    const category = kind === null ? company.suspension_reason : kind.value;
    if (kind !== null && category === '') return refuse('Escolha o tipo de motivo.', kind);
    const text = reason.value.trim();
    const invalid = reasonError(text);
    if (invalid !== null) return refuse(invalid, reason);
    if (!window.confirm(`${change.button} ${title(company)}? ${change.effect}`)) return;
    const path = `${COMPANIES}/${encodeURIComponent(company.organization_id)}/${change.path}`;
    const body = { schema_version: 1, revision: company.revision, reason_category: category, reason: text };
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      try {
        const { state, revision, suspension_reason } = await this.api.send<Changed>(path, body, operation);
        if (ticket !== this.generation) return;
        this.close();
        const opener = this.show(row, { ...company, state, revision, suspension_reason });
        node('companies-status').textContent = `${title(company)} ${change.done}.`;
        opener?.focus();
      } catch (failure) {
        // Someone changed it first: show what is true now, then say why.
        if (failure instanceof ApiError && failure.status === 409 && ticket === this.generation) await this.list.load();
        throw failure;
      }
    });
  }
}
