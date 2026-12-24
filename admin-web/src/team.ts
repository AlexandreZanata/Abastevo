// Roles and people of the backoffice, for the owner (B-BR-BO-01..11).

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, field, node, when } from './dom.js';
import { endDateError, isUuid, reasonError, toEndOfDayIso } from './validators.js';

export const TEAM_PATH = '/admin/team/';
const TEAM = '/v1/admin/team';

// The server owns the catalog; a permission without a name here still shows.
const PERMISSIONS: Record<string, string> = {
  'accounts.read': 'Contas: consultar',
  'accounts.benefits': 'Contas: conceder e revogar benefícios',
  'accounts.badges': 'Contas: papéis públicos',
  'accounts.names': 'Contas: redefinir nome público',
  'contributors.read': 'Contribuidores: consultar',
  'contributors.manage': 'Contribuidores: decidir e ocultar',
  'forum.read': 'Fórum: consultar',
  'forum.publish': 'Fórum: escrever e publicar',
  'forum.comments': 'Fórum: comentários pendentes',
  'moderation.read': 'Moderação: ver denúncias',
  'moderation.decide': 'Moderação: decidir',
  'moderation.block': 'Moderação: bloquear contribuidor',
  'claims.read': 'Postos: ver pedidos',
  'claims.documents': 'Postos: abrir documentos pessoais',
  'claims.decide': 'Postos: aprovar e negar pedidos',
  'claims.authority': 'Postos: suspender e encerrar representações',
  'companies.read': 'Empresas: ver quem aguarda',
  'companies.manage': 'Empresas: liberar, suspender e reativar',
  'companies.support': 'Empresas: suporte autorizado',
  'coins.review': 'Moedas: analisar visitas e abrir fotos',
  'coins.manage': 'Moedas: ver e suspender contas',
  'usage.read': 'Uso: consultar',
  'audit.read': 'Auditoria: consultar',
};
const STATES: Record<string, string> = { INVITED: 'Convite enviado', ACTIVE: 'Ativo', SUSPENDED: 'Suspenso', REMOVED: 'Removido' };
const MOVES: Record<string, [button: string, question: string, done: string]> = {
  suspend: ['Suspender', 'O acesso termina agora. Suspender', 'Acesso suspenso.'],
  reactivate: ['Reativar', 'Reativar o acesso de', 'Acesso reativado.'],
  remove: ['Remover', 'A remoção é definitiva. Remover', 'Pessoa removida.'],
};

interface Role { id: string; name: string; permissions: string[]; revision: number; people: number }
interface Member {
  id: string; name: string; state: string; role_ids: string[]; account_id?: string; revision: number;
  invite_expires_at: string | null; access_until: string | null; last_login_at: string | null;
}
interface Team { permissions: string[]; roles: Role[]; members: Member[] }

export class TeamView {
  private generation = 0;
  private team: Team = { permissions: [], roles: [], members: [] };
  private readonly commands = new Commands('team-status', 'team-error');

  constructor(private readonly api: AdminApi) {
    button(node('team-actions'), 'Convidar pessoa', () => this.editMember(null), 'btn-dark').setAttribute('data-quick', '4');
    button(node('team-actions'), 'Criar cargo', () => this.editRole(null));
  }

  // An invitation shown once never outlives the view.
  leave(): void {
    ++this.generation;
    this.closeEditor();
    this.hideInvitation();
    clear(node('team-members'));
    clear(node('team-roles'));
    node('team-status').textContent = '';
    node('team-error').textContent = '';
  }

  async load(done = ''): Promise<void> {
    const ticket = ++this.generation;
    node('team-status').textContent = 'Carregando…';
    node('team-error').textContent = '';
    try {
      const team = await this.api.read<Team>(TEAM);
      if (ticket !== this.generation) return;
      this.team = team;
      this.show();
      node('team-status').textContent = done;
    } catch (failure) {
      if (ticket !== this.generation) return;
      node('team-status').textContent = '';
      if (!isUnauthorized(failure)) node('team-error').textContent = errorMessage(failure);
    }
  }

  private show(): void {
    const members = node('team-members');
    const roles = node('team-roles');
    clear(members);
    clear(roles);
    const names = new Map(this.team.roles.map((role) => [role.id, role.name]));
    if (this.team.members.length === 0) add(members, 'li', 'Ninguém além de você tem acesso.');
    for (const member of this.team.members) {
      const row = add(members, 'li');
      add(row, 'strong', member.name);
      add(row, 'span', [` ${STATES[member.state] ?? member.state}`, member.role_ids.map((id) => names.get(id) ?? '').filter(Boolean).join(', ') || 'sem cargo',
        member.state === 'INVITED' ? `convite até ${when(member.invite_expires_at)}` : `última entrada: ${when(member.last_login_at)}`,
        member.access_until === null ? '' : `acesso até ${when(member.access_until)}`].filter(Boolean).join(' · '));
      if (member.state === 'REMOVED') continue;
      const actions = add(row, 'div', '', { class: 'admin-actions' });
      button(actions, 'Editar', () => this.editMember(member));
      button(actions, 'Novo convite', () => this.confirmReason(`Novo convite para ${member.name}`, 'O convite ou a chave atual deixa de funcionar.', (reason) => this.invite(`${TEAM}/members/${member.id}/invite`, { reason })));
      for (const move of member.state === 'SUSPENDED' ? ['reactivate', 'remove'] : ['suspend', 'remove']) {
        const [text, question, finished] = MOVES[move] ?? ['', '', ''];
        button(actions, text, () => this.confirmReason(`${text} ${member.name}`, `${question} ${member.name}?`, (reason) => this.command(`${TEAM}/members/${member.id}/${move}`, { reason }, finished)));
      }
    }
    if (this.team.roles.length === 0) add(roles, 'li', 'Crie um cargo para dar acesso a alguém.');
    for (const role of this.team.roles) {
      const row = add(roles, 'li');
      add(row, 'strong', role.name);
      add(row, 'span', ` ${role.people === 1 ? '1 pessoa' : `${role.people} pessoas`} · ${role.permissions.map((code) => PERMISSIONS[code] ?? code).join(' · ')}`);
      const actions = add(row, 'div', '', { class: 'admin-actions' });
      button(actions, 'Editar', () => this.editRole(role));
      button(actions, 'Arquivar', () => this.confirmReason(`Arquivar ${role.name}`, 'Quem tem este cargo perde estas permissões.', (reason) => this.command(`${TEAM}/roles/${role.id}/archive`, { reason }, 'Cargo arquivado.')));
    }
  }

  private closeEditor(): void {
    node('team-editor').hidden = true;
    clear(node('team-form'));
    node('team-form-error').textContent = '';
  }

  private openEditor(title: string): HTMLElement {
    this.closeEditor();
    this.hideInvitation();
    node('team-editor-title').textContent = title;
    node('team-editor').hidden = false;
    return node('team-form');
  }

  // Every change states why; the audit keeps it.
  private finish(form: HTMLElement, text: string, submit: (reason: string) => string | null): void {
    const reason = field(form, 'team-reason', 'Motivo (10 a 500 caracteres)', 'input', { maxlength: '500' });
    const actions = add(form, 'div', '', { class: 'admin-actions' });
    button(actions, text, () => {
      const invalid = reasonError(reason.value) ?? submit(reason.value.trim());
      node('team-form-error').textContent = invalid ?? '';
    }, 'btn-dark');
    button(actions, 'Cancelar', () => this.closeEditor());
  }

  private confirmReason(title: string, question: string, act: (reason: string) => void): void {
    const form = this.openEditor(title);
    add(form, 'p', question);
    this.finish(form, 'Confirmar', (reason) => { act(reason); return null; });
  }

  private editRole(role: Role | null): void {
    const form = this.openEditor(role === null ? 'Criar cargo' : `Editar ${role.name}`);
    const name = field(form, 'team-name', 'Nome do cargo', 'input', { maxlength: '60' });
    name.value = role?.name ?? '';
    const boxes = this.team.permissions.map((code): [string, HTMLInputElement] => [code, checkbox(form, PERMISSIONS[code] ?? code, role?.permissions.includes(code))]);
    this.finish(form, 'Salvar cargo', (reason) => {
      const permissions = boxes.filter(([, box]) => box.checked).map(([code]) => code);
      if (name.value.trim().length < 2) return 'Dê um nome ao cargo.';
      if (permissions.length === 0) return 'Escolha ao menos uma permissão.';
      const body = { name: name.value.trim(), permissions, reason };
      this.command(role === null ? `${TEAM}/roles` : `${TEAM}/roles/${role.id}/edit`, role === null ? body : { ...body, revision: role.revision }, 'Cargo salvo.');
      return null;
    });
  }

  private editMember(member: Member | null): void {
    const form = this.openEditor(member === null ? 'Convidar pessoa' : `Editar ${member.name}`);
    const name = field(form, 'team-name', 'Nome da pessoa', 'input', { maxlength: '60' });
    name.value = member?.name ?? '';
    add(form, 'h3', 'Cargos');
    if (this.team.roles.length === 0) add(form, 'p', 'Nenhum cargo criado. A pessoa entra sem permissões.');
    const boxes = this.team.roles.map((role): [string, HTMLInputElement] => [role.id, checkbox(form, role.name, member?.role_ids.includes(role.id))]);
    const until = field(form, 'team-until', 'Acesso até (opcional)', 'input', { type: 'date' });
    until.value = member?.access_until ? new Date(Date.parse(member.access_until) - 3 * 3_600_000).toISOString().slice(0, 10) : '';
    const account = field(form, 'team-account', 'ID da conta da pessoa no aplicativo (opcional; impede que ela decida os próprios pedidos)', 'input', { maxlength: '36', spellcheck: 'false' });
    account.value = member?.account_id ?? '';
    this.finish(form, member === null ? 'Criar convite' : 'Salvar', (reason) => {
      const accountId = account.value.trim().toLowerCase();
      if (name.value.trim().length < 2) return 'Informe o nome da pessoa.';
      if (accountId !== '' && !isUuid(accountId)) return 'O ID da conta não é válido.';
      const invalid = endDateError(until.value);
      if (invalid !== null) return invalid;
      const body = {
        name: name.value.trim(), role_ids: boxes.filter(([, box]) => box.checked).map(([id]) => id),
        account_id: accountId, access_until: until.value === '' ? null : toEndOfDayIso(until.value), reason,
      };
      if (member === null) this.invite(`${TEAM}/members`, body);
      else this.command(`${TEAM}/members/${member.id}/edit`, { ...body, revision: member.revision }, 'Pessoa atualizada.');
      return null;
    });
  }

  private command(path: string, body: Record<string, unknown>, done: string): void {
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      await this.api.send(path, body, operation);
      if (ticket !== this.generation) return;
      this.closeEditor();
      await this.load(done);
    });
  }

  private invite(path: string, body: Record<string, unknown>): void {
    const ticket = this.generation;
    void this.commands.run(path, body, async (operation) => {
      const invited = await this.api.send<{ invitation?: string; expires_at: string }>(path, body, operation);
      if (ticket !== this.generation) return;
      this.closeEditor();
      await this.load();
      if (invited.invitation === undefined) {
        node('team-status').textContent = 'O convite já tinha sido criado e não pode ser mostrado de novo. Crie um novo convite.';
        return;
      }
      node<HTMLInputElement>('team-invitation').value = invited.invitation;
      node('team-invitation-until').textContent = when(invited.expires_at);
      node('team-invited').hidden = false;
    });
  }

  private hideInvitation(): void {
    node<HTMLInputElement>('team-invitation').value = '';
    node('team-invited').hidden = true;
  }
}
