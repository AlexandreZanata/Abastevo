// Plain names for what the audit records. An action without a name shows its
// code, so nothing is hidden.

import type { AuditEvent } from './api.js';

const NAMES: Record<string, string> = {
  'admin.login': 'Entrada no painel',
  'admin.login.failed': 'Entrada recusada',
  'admin.logout': 'Saída do painel',
  'admin.sessions.revoke-all': 'Todas as sessões do painel encerradas',
  'admin.station.reactivate': 'Posto recolocado nas listas',
  'admin.second_factor.begin': 'Verificação em duas etapas iniciada',
  'admin.second_factor.confirm': 'Verificação em duas etapas ativada',
  'admin.second_factor.disable': 'Verificação em duas etapas desativada',
  'admin.second_factor.reset': 'Verificação em duas etapas removida no servidor',
  'admin.second_factor.required': 'Chave certa sem código',
  'admin.second_factor.refused': 'Código recusado',
  'admin.second_factor.replayed': 'Código já usado, recusado',
  'admin.second_factor.recovery_used': 'Código de recuperação usado',
  'admin.grant.create': 'Benefício concedido',
  'admin.grant.revoke': 'Benefício revogado',
  'admin.staff.assign': 'Papel atribuído',
  'admin.staff.revoke': 'Papel retirado',
  'admin.account.public-name-reset': 'Nome público redefinido',
  'admin.team.accept': 'Convite aceito',
  'admin.team.member-invite': 'Pessoa convidada',
  'admin.team.member-reinvite': 'Novo convite para a pessoa',
  'admin.team.member-edit': 'Acesso da pessoa editado',
  'admin.team.member-suspend': 'Acesso da pessoa suspenso',
  'admin.team.member-reactivate': 'Acesso da pessoa reativado',
  'admin.team.member-remove': 'Pessoa removida da equipe',
  'admin.team.role-create': 'Cargo criado',
  'admin.team.role-edit': 'Cargo editado',
  'admin.team.role-archive': 'Cargo arquivado',
  'admin.station-claim.document': 'Documento de posto aberto',
  'admin.station-claim.decide': 'Pedido de posto decidido',
  'admin.station-representation.state': 'Representação de posto alterada',
  'admin.moderation.decide': 'Denúncia decidida',
  'admin.moderation.block': 'Contribuidor bloqueado',
  'admin.coin-review.photo': 'Foto de visita com moedas aberta',
  'admin.coin-review.decide': 'Visita com moedas decidida',
  'admin.coin-account.suspension': 'Suspensão no programa de moedas alterada',
  'admin.organization.approve': 'Empresa liberada',
  'admin.organization.suspend': 'Empresa suspensa',
  'admin.organization.reactivate': 'Empresa reativada',
  'admin.support.request': 'Suporte pediu autorização',
  'admin.support.view': 'Suporte consultou quantidades',
  'admin.pauta.affiliate': 'Cadastro de afiliado alterado',
  'admin.helpdesk.reply': 'Chamado respondido',
  'admin.helpdesk.resolve': 'Chamado marcado como resolvido',
  'admin.helpdesk.close': 'Chamado encerrado',
  'admin.helpdesk.file': 'Anexo de chamado aberto',
  'admin.defense.settings': 'Modo da defesa mudado',
  'admin.defense.approve': 'Conexões desaceleradas pela defesa',
  'admin.defense.release': 'Conexão liberada na defesa',
  'admin.defense.release-all': 'Todas as conexões liberadas na defesa',
  'admin.defense.diagnose': 'Palpite da IA pedido',
  'admin.defense.verdict': 'Incidente da defesa avaliado',
  'admin.defense.test': 'Teste da defesa pedido',
  'admin.forum.post.create': 'Rascunho criado no fórum',
  'admin.forum.post.edit': 'Publicação do fórum editada',
  'admin.forum.post.publish': 'Publicação do fórum no ar',
  'admin.forum.post.schedule': 'Publicação do fórum agendada',
  'admin.forum.post.unschedule': 'Publicação do fórum retirada da agenda',
  'admin.forum.post.reject': 'Publicação do fórum rejeitada',
  'admin.forum.post.visibility': 'Visibilidade de publicação do fórum alterada',
  'admin.forum.post.supersede': 'Publicação do fórum substituída por outra',
  'admin.forum.comment.publish': 'Comentário do fórum aprovado',
  'admin.forum.comment.reject': 'Comentário do fórum rejeitado',
  'contributor.claim.approve': 'Vínculo de contribuidor aprovado',
  'contributor.claim.reject': 'Vínculo de contribuidor rejeitado',
  'contributor.github.link': 'Conta vinculada ao GitHub',
  'contributor.profile.hide': 'Perfil de contribuidor ocultado',
  'contributor.profile.unhide': 'Perfil de contribuidor exibido',
};

export const AUDIT_ACTIONS = Object.entries(NAMES);

export function auditName(action: string): string {
  return NAMES[action] ?? action;
}

// The code of a chosen name. Anything else may be a code without a name.
export function auditCode(typed: string): string {
  const name = typed.trim().toLowerCase();
  return AUDIT_ACTIONS.find(([, known]) => known.toLowerCase() === name)?.[0] ?? typed.trim();
}

// Without a session nobody was recognised yet: a failed entry or a new key.
// What runs on the server itself has no address either.
export function auditActor(event: AuditEvent): string {
  return event.member_name || (event.session_id ? 'Dono' : event.client_ip_hash ? 'Sem sessão' : 'Servidor');
}
