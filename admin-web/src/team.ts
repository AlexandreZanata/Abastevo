// Roles and people of the backoffice, for the owner (B-BR-BO-01..11, -52).

import { errorMessage, isUnauthorized, type AdminApi } from './api.js';
import { add, button, checkbox, clear, Commands, field, node, setAlert, when } from './dom.js';
import { endDateError, isUuid, reasonError, toEndOfDayIso } from './validators.js';

export const TEAM_PATH = '/admin/team/';
const TEAM = '/v1/admin/team';
const REVOKE_ALL = '/v1/admin/sessions/revoke-all';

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
  'helpdesk.read': 'Chamados: ler e abrir anexos',
  'helpdesk.reply': 'Chamados: responder, resolver e encerrar',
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
  'sources.read': 'Fontes de dados: consultar',
  'crashes.read': 'Travamentos: consultar',
  'audit.read': 'Auditoria: consultar',
};
// Roles that most teams need. One exists only after its first use, as a role
// like any other: the owner may edit or archive it (B-BR-BO-52).
interface ReadyRole { name: string; about: string; permissions: string[] }
const READY: ReadyRole[] = [
  { name: 'Revisor de fotos', about: 'Abre a fila de visitas com moedas, vê a foto de cada uma e decide. Não vê contas nem saldos.', permissions: ['coins.review'] },
];
const READY_REASON = 'Cargo pronto criado pelo painel';
const STATES: Record<string, string> = { INVITED: 'Convite enviado', ACTIVE: 'Ativo', SUSPENDED: 'Suspenso', REMOVED: 'Removido' };
const MOVES: Record<string, [button: string, question: string, done: string]> = {
  suspend: ['Suspender', 'O acesso termina agora. Suspender', 'Acesso suspenso.'],
  reactivate: ['Reativar', 'Reativar o acesso de', 'Acesso reativado.'],
  remove: ['Remover', 'A remoção é definitiva. Remover', 'Pessoa removida.'],
};

const ENDED = 'O acesso desta pessoa já terminou. Use “Editar” e escolha outra data.';

interface Role { id: string; name: string; permissions: string[]; revision: number; people: number }
interface Member {
  id: string; name: string; state: string; role_ids: string[]; account_id?: string; revision: number;
  invite_expires_at: string | null; access_until: string | null; last_login_at: string | null;
}
interface Team { permissions: string[]; roles: Role[]; members: Member[] }

// The server refuses to let such a person in, and says only that the state is
// another one.
const ended = (member: Member): boolean => member.access_until !== null && !(Date.parse(member.access_until) > Date.now());

export class TeamView {
  private generation = 0;
  private team: Team = { permissions: [], roles: [], members: [] };
  private state: 'unread' | 'reading' | 'ready' = 'unread';
  private wanted: (() => void) | null = null;
  private form = 0;
  private readonly commands = new Commands('team-status', 'team-error');
  private readonly creating = new Map<string, string>();

  // `signedOut` goes to the login page with a message.
  constructor(private readonly api: AdminApi, private readonly signedOut: (message: string) => void) {
    button(node('team-actions'), 'Convidar pessoa', () => this.withTeam(() => this.editMember(null)), 'btn-dark').setAttribute('data-quick', '4');
    button(node('team-actions'), 'Criar cargo', () => this.withTeam(() => this.editRole(null)));
    button(node('team-actions'), 'Encerrar todas as sessões', () => this.confirmReason('Encerrar todas as sessões',
      'Todas as pessoas da equipe, você incluído, saem do painel agora e precisam entrar de novo. Isto não troca nenhuma chave. Se uma chave vazou, troque a chave antes: quem tem a chave entra outra vez.',
      (reason) => this.endSessions(reason)));
  }

  // The first two buttons are there before the team is. A form asked for too early
  // opens with the list, so it never misses the roles and permissions to choose.
  private withTeam(open: () => void): void {
    if (this.state === 'ready') return open();
    this.wanted = open;
    if (this.state === 'unread') void this.load();
  }

  // An invitation shown once never outlives the view.
  leave(): void {
    ++this.generation;
    this.wanted = null;
    this.closeEditor();
    this.hideInvitation();
    clear(node('team-members'));
    clear(node('team-roles'));
    node('team-status').textContent = '';
    node('team-error').textContent = '';
  }

  reset(): void {
    this.commands.reset();
  }

  async load(done = ''): Promise<void> {
    const ticket = ++this.generation;
    this.state = 'reading';
    node('team-status').textContent = 'Carregando…';
    node('team-error').textContent = '';
    try {
      const team = await this.api.read<Team>(TEAM);
      if (ticket !== this.generation) return;
      this.team = team;
      this.state = 'ready';
      this.show();
      node('team-status').textContent = done;
      this.wanted?.();
    } catch (failure) {
      if (ticket !== this.generation) return;
      this.state = 'unread';
      this.wanted = null;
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
      button(actions, 'Mudar cargos', () => this.changeRoles(member));
      button(actions, 'Editar', () => this.editMember(member));
      button(actions, 'Novo convite', () => this.confirmReason(`Novo convite para ${member.name}`,
        `O convite ou a chave atual deixa de funcionar para sempre.${member.state === 'SUSPENDED' ? ' Para a pessoa voltar com a mesma chave, use “Reativar”.' : ''}`,
        (reason) => this.invite(`${TEAM}/members/${member.id}/invite`, { reason }), () => (ended(member) ? ENDED : null)));
      for (const move of [{ ACTIVE: 'suspend', SUSPENDED: 'reactivate' }[member.state] ?? '', 'remove']) {
        const [text, question, finished] = MOVES[move] ?? ['', '', ''];
        if (text === '') continue;
        button(actions, text, () => this.confirmReason(`${text} ${member.name}`, `${question} ${member.name}?`, (reason) => this.command(`${TEAM}/members/${member.id}/${move}`, { reason }, finished),
          () => (move === 'reactivate' && ended(member) ? ENDED : null)));
      }
    }
    const ready = this.ready();
    if (this.team.roles.length + ready.length === 0) add(roles, 'li', 'Crie um cargo para dar acesso a alguém.');
    for (const role of this.team.roles) {
      const row = add(roles, 'li');
      add(row, 'strong', role.name);
      add(row, 'span', ` ${role.people === 1 ? '1 pessoa' : `${role.people} pessoas`} · ${role.permissions.map((code) => PERMISSIONS[code] ?? code).join(' · ')}`);
      const actions = add(row, 'div', '', { class: 'admin-actions' });
      button(actions, 'Editar', () => this.editRole(role));
      button(actions, 'Arquivar', () => this.confirmReason(`Arquivar ${role.name}`, 'Quem tem este cargo perde estas permissões.', (reason) => this.command(`${TEAM}/roles/${role.id}/archive`, { reason }, 'Cargo arquivado.')));
    }
    for (const role of ready) {
      const row = add(roles, 'li');
      add(row, 'strong', role.name);
      add(row, 'span', ` Cargo pronto, ainda não criado · ${role.about}`);
      button(add(row, 'div', '', { class: 'admin-actions' }), `Criar “${role.name}”`, () => this.createReady(role));
    }
  }

  // What the server offers and nobody created yet.
  private ready(): ReadyRole[] {
    const taken = new Set(this.team.roles.map((role) => role.name.toLowerCase()));
    return READY.filter((role) => !taken.has(role.name.toLowerCase()) && role.permissions.every((code) => this.team.permissions.includes(code)));
  }

  // Keeps one operation until the answer arrives, so a lost answer never
  // leaves two roles.
  private async create(role: ReadyRole): Promise<string> {
    const known = this.team.roles.find((found) => found.name.toLowerCase() === role.name.toLowerCase());
    if (known !== undefined) return known.id;
    const operation = this.creating.get(role.name) ?? crypto.randomUUID();
    this.creating.set(role.name, operation);
    const { id } = await this.api.send<{ id: string }>(`${TEAM}/roles`, { name: role.name, permissions: role.permissions, reason: READY_REASON }, operation);
    this.creating.delete(role.name);
    this.team.roles.push({ id, name: role.name, permissions: role.permissions, revision: 1, people: 0 });
    return id;
  }

  private createReady(role: ReadyRole): void {
    const ticket = this.generation;
    void this.commands.run(`${TEAM}/roles`, role, async () => {
      await this.create(role);
      if (ticket === this.generation) await this.load('Cargo criado. Use “Mudar cargos” em Pessoas para dar a alguém.');
    }).then(() => this.reveal());
  }

  // One box for each role, the ready ones included.
  private roleBoxes(form: HTMLElement, held: string[]): () => [ids: string[], ready: ReadyRole[]] {
    const roles = this.team.roles.map((role): [string, HTMLInputElement] => [role.id, checkbox(form, role.name, held.includes(role.id))]);
    const ready = this.ready().map((role): [ReadyRole, HTMLInputElement] => [role, checkbox(form, `${role.name} (cargo pronto)`)]);
    if (roles.length + ready.length === 0) add(form, 'p', 'Nenhum cargo criado. A pessoa fica sem permissões.');
    const ticked = <T>(boxes: [T, HTMLInputElement][]): T[] => boxes.filter(([, box]) => box.checked).map(([value]) => value);
    return () => [ticked(roles), ticked(ready)];
  }

  private changeRoles(member: Member): void {
    const form = this.openEditor(`Cargos de ${member.name}`);
    add(form, 'p', 'Marque o que a pessoa pode fazer. Sem nenhum cargo, ela não abre as áreas da equipe.');
    const chosen = this.roleBoxes(form, member.role_ids);
    this.finish(form, 'Salvar cargos', (reason) => {
      if (ended(member)) return ENDED;
      const [role_ids, ready] = chosen();
      const body = { name: member.name, role_ids, account_id: member.account_id ?? '', access_until: member.access_until, reason, revision: member.revision };
      this.command(`${TEAM}/members/${member.id}/edit`, body, `Cargos de ${member.name} atualizados. Valem no próximo clique da pessoa.`, ready);
      return null;
    });
  }

  private closeEditor(): void {
    ++this.form;
    node('team-editor').hidden = true;
    clear(node('team-form'));
    node('team-form-error').textContent = '';
  }

  private openEditor(title: string): HTMLElement {
    this.wanted = null;
    this.closeEditor();
    this.hideInvitation();
    node('team-editor-title').textContent = title;
    node('team-editor').hidden = false;
    // On a phone the form is below the whole list.
    node('team-editor-title').focus();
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

  private confirmReason(title: string, question: string, act: (reason: string) => void, blocked: () => string | null = () => null): void {
    const form = this.openEditor(title);
    add(form, 'p', question);
    this.finish(form, 'Confirmar', (reason) => {
      const why = blocked();
      if (why === null) act(reason);
      return why;
    });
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
    const chosen = this.roleBoxes(form, member?.role_ids ?? []);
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
      const [role_ids, ready] = chosen();
      const body = {
        name: name.value.trim(), role_ids,
        account_id: accountId, access_until: until.value === '' ? null : toEndOfDayIso(until.value), reason,
      };
      if (member === null) this.invite(`${TEAM}/members`, body, ready);
      else this.command(`${TEAM}/members/${member.id}/edit`, { ...body, revision: member.revision }, 'Pessoa atualizada.', ready);
      return null;
    });
  }

  // Creates the ready roles that a person gets and adds them to the command.
  private async withReady(body: Record<string, unknown>, ready: ReadyRole[]): Promise<Record<string, unknown>> {
    if (ready.length === 0) return body;
    const ids = [...(body.role_ids as string[])];
    for (const role of ready) ids.push(await this.create(role));
    return { ...body, role_ids: ids };
  }

  // A failure shows beside the button of its form while that form is open.
  private send(path: string, body: Record<string, unknown>, ready: ReadyRole[], send: (operation: string) => Promise<void>): void {
    const form = this.form;
    void this.commands.run(path, { ...body, ready }, send, (message) => setAlert(form === this.form ? 'team-form-error' : 'team-error', message)).then(() => this.reveal());
  }

  // The answer may be far from the button that asked for it.
  private reveal(): void {
    const answer = ['team-form-error', 'team-error', 'team-status'].map((id) => node(id)).find((line) => line.textContent !== '') ?? node('team-invited').querySelector('p');
    answer?.scrollIntoView({ block: 'nearest' });
  }

  private command(path: string, body: Record<string, unknown>, done: string, ready: ReadyRole[] = []): void {
    const ticket = this.generation;
    this.send(path, body, ready, async (operation) => {
      await this.api.send(path, await this.withReady(body, ready), operation);
      if (ticket !== this.generation) return;
      this.closeEditor();
      await this.load(done);
    });
  }

  // It ends the session that asked too, also when another page is open by then.
  private endSessions(reason: string): void {
    const same = this.api.thisSession();
    this.send(REVOKE_ALL, { reason }, [], async (operation) => {
      await this.api.send(REVOKE_ALL, { reason }, operation);
      if (same()) this.signedOut('Todas as sessões foram encerradas. Entre de novo para continuar.');
    });
  }

  private invite(path: string, body: Record<string, unknown>, ready: ReadyRole[] = []): void {
    const ticket = this.generation;
    this.send(path, body, ready, async (operation) => {
      const invited = await this.api.send<{ invitation?: string; expires_at: string }>(path, await this.withReady(body, ready), operation);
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
