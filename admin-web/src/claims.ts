// Requests to represent a station, their documents and the representations
// they created (B-BR-BO-30..36).

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, facts, field, node, PagedList, when, type Page } from './dom.js';
import { recount } from './overview.js';
import { reasonError } from './validators.js';

const CLAIMS = '/v1/admin/station-claims';
const REPRESENTATIONS = '/v1/admin/station-representations';
const OPENING = 'Leitura do documento para analisar o pedido';

const STATES: Record<string, string> = {
  draft: 'Iniciado', awaiting_proof: 'Aguardando documento', checking: 'Em conferência', needs_information: 'Aguardando a pessoa',
  in_review: 'Pronto para análise', approved: 'Aprovado', denied: 'Negado', cancelled: 'Cancelado', expired: 'Vencido',
  active: 'Ativa', suspended: 'Suspensa', revoked: 'Encerrada',
};
const ROLES: Record<string, string> = { administrator: 'Administrador', manager: 'Gerente' };
const SCOPES: Record<string, string> = {
  'profile.edit': 'editar o perfil', 'reply.official': 'responder pelo posto', 'invite.propose': 'convidar pessoas', 'revoke.request': 'pedir encerramento',
};
const DOCUMENTS: Record<string, string> = { authorization: 'Autorização', mandate: 'Procuração', scan: 'Documento digitalizado' };
const DECISIONS: Record<string, [button: string, done: string]> = {
  approved: ['Aprovar', 'Pedido aprovado. O posto mostra o selo.'],
  needs_information: ['Pedir mais informações', 'Pedido devolvido. A pessoa lê o seu texto.'],
  denied: ['Negar', 'Pedido negado. A pessoa lê o seu texto.'],
};
const CHANGES: Record<string, string> = { suspend: 'Suspender', reactivate: 'Reativar', end: 'Encerrar de vez' };

interface Station { id: string; name: string; uf: string }
interface Claim {
  id: string; station: Station; cnpj: string; role: string; state: string;
  documents: number; documents_until: string | null; competing: boolean; created_at: string;
}
interface ClaimDocument { id: string; kind: string; state: string; bytes: number; created_at: string; expires_at: string }
interface Representation {
  id: string; station: Station; cnpj: string; role: string; status: string; alias: string; reason: string; valid_from: string; valid_to: string | null;
}
interface Detail {
  claim: { id: string; station: Station; address: Record<string, unknown>; role: string; scopes: string[]; state: string; requested_cnpj: string; registered_cnpj: string; created_at: string; snapshot: string };
  requester: { account_id: string; alias: string; status: string; since: string };
  documents: ClaimDocument[];
  history: { action: string; reason: string; actor: string; occurred_at: string }[];
  competing: { id: string; role: string; state: string; created_at: string }[];
  representations: Representation[];
  allowed: string[];
}

const label = (labels: Record<string, string>, code: string): string => labels[code] ?? code;
const place = (station: Station): string => [station.name, station.uf].filter(Boolean).join(' · ');
const address = (parts: Record<string, unknown>): string => {
  const known = ['street', 'number', 'complement', 'district', 'municipio', 'city', 'uf', 'state'];
  return known.map((name) => parts[name]).filter((part) => typeof part === 'string' && part !== '').join(', ');
};
const size = (bytes: number): string => (bytes < 1_048_576 ? `${Math.ceil(bytes / 1024)} KB` : `${(bytes / 1_048_576).toLocaleString('pt-BR', { maximumFractionDigits: 1 })} MB`);
const documentCount = (total: number): string => (total === 1 ? '1 documento' : `${total} documentos`);
const documentNote = (item: ClaimDocument): string => {
  if (item.state === 'AVAILABLE') return ` Enviado em ${when(item.created_at)}. Some em ${when(item.expires_at)}.`;
  if (item.state === 'CLOSED') return ` Fechado porque o pedido já foi decidido. Será apagado até ${when(item.expires_at)}.`;
  return ' Documento apagado.';
};
const cnpj = (raw: string): string => raw.replace(/^(..)(...)(...)(....)(..)$/, '$1.$2.$3/$4-$5');

export class ClaimsView {
  private generation = 0;
  // Whether the page is on screen: only then a change reads the people again.
  private active = false;
  private opened: string[] = [];
  private readonly queue: PagedList<Claim>;
  private readonly people: PagedList<Representation>;
  private readonly commands = new Commands('claims-queue-status', 'claims-detail-error');
  private readonly changes = new Commands('representations-status', 'representations-error');

  constructor(private readonly api: AdminApi, private readonly allows: (permission: string) => boolean) {
    const view = node<HTMLSelectElement>('claims-queue-view');
    this.queue = new PagedList<Claim>('claims-queue', (cursor) => this.api.read<Page<Claim>>(`${CLAIMS}?${new URLSearchParams({ view: view.value, cursor }).toString()}`), (list, item) => {
      const row = add(list, 'li');
      button(row, `${place(item.station)} · ${label(ROLES, item.role)}`, () => void this.open(item.id));
      add(row, 'span', [label(STATES, item.state), `pedido em ${when(item.created_at)}`,
        item.documents > 0 ? `${documentCount(item.documents)} até ${when(item.documents_until)}` : 'sem documento',
        item.competing ? 'há outro pedido para este posto' : ''].filter(Boolean).join(' · '));
    }, 'Nenhum pedido nesta lista.');
    view.addEventListener('change', () => { this.close(); void this.queue.load(); });
    const status = node<HTMLSelectElement>('representations-filter');
    this.people = new PagedList<Representation>('representations', (cursor) => this.api.read<Page<Representation>>(`${REPRESENTATIONS}?${new URLSearchParams({ status: status.value, cursor }).toString()}`),
      (list, item) => this.showRepresentation(list, item), 'Ninguém representa um posto nesta situação.');
    status.addEventListener('change', () => void this.people.load());
  }

  load(): void {
    if (!this.allows('claims.read')) return;
    this.active = true;
    void this.queue.load();
    void this.people.load();
  }

  leave(): void {
    this.active = false;
    this.close();
    this.queue.leave();
    this.people.leave();
  }

  reset(): void {
    this.commands.reset();
    this.changes.reset();
    node<HTMLSelectElement>('claims-queue-view').value = 'ready';
    node<HTMLSelectElement>('representations-filter').value = 'active';
  }

  // Personal documents leave the memory of the page with the request.
  private close(): void {
    ++this.generation;
    for (const address of this.opened) URL.revokeObjectURL(address);
    this.opened = [];
    node('claims-detail').hidden = true;
    clear(node('claims-case'));
    node('claims-detail-error').textContent = '';
  }

  private async open(id: string): Promise<void> {
    this.close();
    const ticket = this.generation;
    try {
      const detail = await this.api.read<Detail>(`${CLAIMS}/${encodeURIComponent(id)}`);
      if (ticket === this.generation) this.show(detail);
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      node('claims-queue-error').textContent = errorMessage(failure);
    }
  }

  private show(detail: Detail): void {
    const box = node('claims-case');
    const { claim, requester } = detail;
    add(box, 'h3', place(claim.station));
    facts(box, [
      ['Situação', label(STATES, claim.state)],
      ['Endereço', address(claim.address)],
      ['CNPJ no registro oficial', claim.registered_cnpj === '' ? 'Sem registro' : cnpj(claim.registered_cnpj)],
      ['CNPJ no pedido', claim.requested_cnpj === '' ? 'Não informado' : cnpj(claim.requested_cnpj)],
      ['Função pedida', label(ROLES, claim.role)],
      ['Pode', claim.scopes.map((scope) => label(SCOPES, scope)).join(', ')],
      ['Quem pediu', `${requester.alias || 'Conta sem apelido'} · conta desde ${when(requester.since)}${requester.status === 'active' ? '' : ` · ${requester.status}`}`],
      ['Pedido em', when(claim.created_at)],
    ]);
    if (claim.requested_cnpj !== '' && claim.requested_cnpj !== claim.registered_cnpj) {
      add(box, 'p', 'A empresa mudou no registro oficial depois do pedido. A aprovação será recusada.', { class: 'error' });
    }
    this.showDocuments(box, detail);
    for (const other of detail.competing) add(box, 'p', `Outro pedido para este posto: ${label(ROLES, other.role)}, ${label(STATES, other.state).toLowerCase()}, de ${when(other.created_at)}.`);
    for (const person of detail.representations) add(box, 'p', `Já representa este posto: ${person.alias || 'conta sem apelido'}, ${label(ROLES, person.role).toLowerCase()}, ${label(STATES, person.status).toLowerCase()}.`);
    if (detail.history.length > 0) {
      add(box, 'h3', 'Decisões anteriores');
      const list = add(box, 'ul', '', { class: 'admin-list' });
      for (const past of detail.history) {
        const row = add(list, 'li');
        add(row, 'strong', label(STATES, past.action));
        add(row, 'span', ` · ${past.actor} · ${when(past.occurred_at)} · ${past.reason}`);
      }
    }
    this.showDecision(box, detail);
    node('claims-detail').hidden = false;
  }

  private showDocuments(box: HTMLElement, detail: Detail): void {
    add(box, 'h3', 'Documentos');
    if (detail.documents.length === 0) {
      add(box, 'p', 'A pessoa ainda não enviou um documento.');
      return;
    }
    add(box, 'p', 'Quem pediu escreveu o documento: não abra links nem preencha campos dentro dele.');
    const list = add(box, 'ul', '', { class: 'admin-list' });
    for (const item of detail.documents) {
      const row = add(list, 'li');
      if (item.state === 'AVAILABLE' && this.allows('claims.documents')) {
        button(row, `Abrir ${label(DOCUMENTS, item.kind).toLowerCase()} (PDF, ${size(item.bytes)})`, () => void this.read(detail.claim.id, item.id, row));
      } else {
        add(row, 'strong', label(DOCUMENTS, item.kind));
      }
      add(row, 'span', documentNote(item));
    }
  }

  // The opening is audited by the server before the first byte. The headers that
  // isolate the answer do not follow a blob: address, and the browser shows it
  // by its type, so nothing but a PDF gets one.
  private async read(claim: string, document: string, row: HTMLElement): Promise<void> {
    const ticket = this.generation;
    node('claims-detail-error').textContent = '';
    try {
      const content = await this.api.openDocument(`${CLAIMS}/${claim}/documents/${document}`, OPENING);
      if (ticket !== this.generation) return;
      if (content.type !== 'application/pdf') {
        node('claims-detail-error').textContent = 'A resposta não é um PDF. Nada foi aberto.';
        return;
      }
      const address = URL.createObjectURL(content);
      this.opened.push(address);
      const link = add<HTMLAnchorElement>(row, 'a', 'Documento aberto em outra aba. Abrir de novo.', { href: address, target: '_blank', rel: 'noopener' });
      link.click();
    } catch (failure) {
      if (ticket !== this.generation || isUnauthorized(failure)) return;
      node('claims-detail-error').textContent = errorMessage(failure);
    }
  }

  private showDecision(box: HTMLElement, detail: Detail): void {
    if (detail.allowed.length === 0) return;
    const form = add(box, 'div', '', { class: 'admin-form' });
    add(form, 'h3', 'Decidir');
    const identity = checkbox(form, 'Conferi a identidade de quem pediu');
    const authority = checkbox(form, 'Conferi que esta pessoa pode representar a empresa');
    const registry = checkbox(form, 'Conferi o CNPJ do posto no registro oficial');
    const reason = field(form, 'claims-reason', 'Texto para quem pediu (10 a 500 caracteres)', 'textarea', { rows: '4', maxlength: '500' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    for (const decision of detail.allowed) {
      button(actions, DECISIONS[decision]?.[0] ?? decision, () => {
        const checks = { identity: identity.checked, authority: authority.checked, registry: registry.checked };
        this.decide(detail, decision, checks, reason.value.trim());
      }, decision === 'approved' ? 'btn-dark' : 'admin-secondary');
    }
  }

  private decide(detail: Detail, decision: string, checks: Record<string, boolean>, reason: string): void {
    const error = node('claims-detail-error');
    if (decision === 'approved' && Object.values(checks).includes(false)) {
      error.textContent = 'Marque as três conferências antes de aprovar.';
      return;
    }
    const invalid = reasonError(reason);
    if (invalid !== null) {
      error.textContent = invalid;
      return;
    }
    if (decision !== 'needs_information' && !window.confirm(`${DECISIONS[decision]?.[0] ?? decision} o pedido para ${place(detail.claim.station)}?`)) return;
    const path = `${CLAIMS}/${detail.claim.id}/decide`;
    // The server refuses it when the request is no longer the one on the page.
    const body = { decision, checks, reason, snapshot: detail.claim.snapshot };
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      await this.api.send(path, body, operation);
      void recount(this.api, 'station-claims');
      if (ticket !== this.generation) return;
      this.close();
      await Promise.all([this.queue.load(DECISIONS[decision]?.[1] ?? ''), this.people.load()]);
    });
  }

  private showRepresentation(list: HTMLElement, item: Representation): void {
    const row = add(list, 'li');
    add(row, 'strong', place(item.station));
    add(row, 'span', [` ${item.alias || 'Conta sem apelido'}`, label(ROLES, item.role), cnpj(item.cnpj), label(STATES, item.status), `desde ${when(item.valid_from)}`, item.reason].filter(Boolean).join(' · '));
    const offered = item.status === 'active' ? ['suspend', 'end'] : item.status === 'suspended' ? ['reactivate', 'end'] : [];
    if (offered.length === 0 || !this.allows('claims.authority')) return;
    const form = add(row, 'div', '', { class: 'inline-form' });
    const reason = add<HTMLInputElement>(form, 'input', '', { type: 'text', maxlength: '500', placeholder: 'Motivo', 'aria-label': `Motivo da mudança em ${place(item.station)}` });
    const message = add<HTMLInputElement>(form, 'input', '', { type: 'text', maxlength: '500', placeholder: 'Texto para a pessoa: o motivo e como contestar', 'aria-label': `Texto para quem representa ${place(item.station)}` });
    for (const action of offered) {
      button(form, CHANGES[action] ?? action, () => {
        const text = reason.value.trim();
        const invalid = reasonError(text);
        if (invalid !== null) {
          node('representations-error').textContent = invalid;
          return;
        }
        const told = message.value.trim();
        if (action === 'suspend' && told === '') {
          node('representations-error').textContent = 'Escreva o texto que a pessoa vai ler sobre a suspensão.';
          return;
        }
        if (!window.confirm(`${CHANGES[action]} a representação de ${place(item.station)}?`)) return;
        const path = `${REPRESENTATIONS}/${item.id}/state`;
        const body = { action, reason: text, message: told };
        void this.changes.run(path, body, async (operation, waited) => {
          await this.api.send(path, body, operation);
          if (this.active && waited()) await this.people.load('Representação atualizada.');
        });
      });
    }
  }
}
