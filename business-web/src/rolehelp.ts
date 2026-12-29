import { ROLES } from './company.js';
import { type RoleGuide } from './model.js';

export const PERMISSION_LABEL: Record<string, string> = {
  'agree.agreement.manage': 'Gerir convênios',
  'agree.authorization.issue': 'Emitir autorizações',
  'agree.redemption.confirm': 'Confirmar resgates',
  'appr.policy.manage': 'Definir aprovações',
  'audit.event.read': 'Consultar auditoria',
  'auth.delegation.manage': 'Gerir delegações',
  'auth.role.assign': 'Atribuir papéis',
  'auth.role.read': 'Consultar papéis',
  'back.support.approve': 'Aprovar suporte',
  'budg.budget.manage': 'Gerir orçamentos',
  'budg.budget.read': 'Consultar orçamentos',
  'check.checklist.execute': 'Executar checklist',
  'check.incident.manage': 'Gerir ocorrências',
  'check.incident.report': 'Comunicar ocorrências',
  'check.template.manage': 'Gerir modelos de checklist',
  'claim.claim.submit': 'Solicitar posto',
  'data.key.manage': 'Gerir chaves de dados',
  'data.usage.read': 'Ver consumo de dados',
  'doc.document.allocate': 'Distribuir documentos',
  'doc.document.attach': 'Anexar documentos',
  'doc.document.confer': 'Conferir documentos',
  'doc.document.read': 'Consultar documentos',
  'doc.document.view_content': 'Abrir conteúdo dos documentos',
  'exp.category.manage': 'Gerir categorias de despesa',
  'exp.expense.read': 'Consultar despesas',
  'exp.expense.record': 'Registrar despesas',
  'exp.expense.review': 'Analisar despesas',
  'fin.payable.read': 'Ver contas a pagar',
  'fiscal.document.approve': 'Conferir documentos fiscais e manter a guarda',
  'fiscal.document.cancel': 'Cancelar documentos fiscais (fechado na versão de testes)',
  'fiscal.document.export': 'Baixar o pacote de documentos fiscais',
  'fiscal.document.issue': 'Emitir documentos fiscais (fechado na versão de testes)',
  'fiscal.document.prepare': 'Preparar rascunhos de documentos fiscais',
  'fiscal.document.read': 'Consultar documentos fiscais guardados',
  'fiscal.ledger.read': 'Consultar resultados e contas do Fiscal',
  'fiscal.ledger.manage': 'Gerir lançamentos e rascunhos fiscais',
  'fin.payment.record': 'Registrar pagamentos',
  'fin.period.close': 'Fechar período',
  'fin.period.reopen': 'Reabrir período',
  'find.finding.read': 'Consultar divergências',
  'find.finding.resolve': 'Resolver divergências',
  'fleet.asset.assign': 'Atribuir veículos',
  'fleet.asset.manage': 'Gerir veículos',
  'fleet.asset.read': 'Consultar veículos',
  'fleet.reservation.manage': 'Gerir reservas',
  'fleet.supplier.manage': 'Gerir fornecedores',
  'fuel.fueling.amend': 'Corrigir abastecimentos',
  'fuel.fueling.read': 'Consultar abastecimentos',
  'fuel.fueling.record': 'Registrar abastecimentos',
  'fuel.fueling.review': 'Analisar abastecimentos',
  'gps.geofence.manage': 'Gerir cercas virtuais',
  'gps.location.read_live': 'Acompanhar posição ao vivo',
  'gps.track.read': 'Ver histórico de trajetos',
  'idn.credential.manage': 'Gerir credenciais',
  'idn.employee.manage': 'Gerir funcionários',
  'idn.employee.read': 'Consultar funcionários',
  'idn.invitation.manage': 'Gerir convites',
  'idn.membership.manage': 'Gerir vínculos',
  'import.batch.run': 'Importar lotes',
  'integ.connection.manage': 'Gerir integrações',
  'kpi.dashboard.read': 'Ver indicadores',
  'maint.plan.manage': 'Gerir manutenção preventiva',
  'maint.request.create': 'Solicitar manutenção',
  'maint.workorder.manage': 'Gerir ordens de serviço',
  'maint.workorder.review': 'Revisar ordens de serviço',
  'meter.reading.correct': 'Corrigir leituras',
  'meter.reading.record': 'Registrar leituras',
  'notif.rule.manage': 'Gerir notificações',
  'org.group.manage': 'Gerir grupos',
  'org.legal_entity.manage': 'Gerir pessoas jurídicas',
  'org.lifecycle.manage': 'Gerir ciclo da empresa',
  'org.ownership.transfer': 'Transferir propriedade',
  'org.settings.manage': 'Gerir configurações',
  'org.settings.read': 'Ver configurações',
  'org.structure.manage': 'Gerir unidades e equipes',
  'route.plan.manage': 'Planejar rotas',
  'rpt.export.run': 'Exportar relatórios',
  'stn.metrics.read': 'Consultar indicadores do posto',
  'stn.price.publish': 'Publicar preços',
  'stn.profile.edit': 'Editar posto',
  'stn.reply.official': 'Responder pelo posto',
  'stn.team.manage': 'Gerir equipe do posto',
  'stock.movement.record': 'Registrar movimentações',
  'stock.reconcile': 'Conciliar estoque',
  'stock.tank.manage': 'Gerir tanques',
  'subs.plan.manage': 'Gerir plano',
  'subs.plan.read': 'Consultar plano',
  'trip.mission.manage': 'Gerir missões',
  'trip.trip.close_for_other': 'Encerrar viagens de outros',
  'trip.trip.read': 'Consultar viagens',
  'trip.trip.review': 'Analisar viagens',
  'trip.trip.start': 'Iniciar viagens',
  'org.ownership.respond': 'Responder à transferência',
};

// Informational only. Never derive a control or grant option from these rules.
export function mountGuide(doc: Document, before: HTMLElement, prefix: string) {
  const area = doc.createElement('details'), title = doc.createElement('summary'), help = doc.createElement('p');
  area.id = prefix + '-guide';
  title.textContent = 'O que cada papel permite';
  help.textContent = 'Referência para escolher papéis. O alcance, os vínculos ativos e as regras de cada ação limitam o acesso. Com alcance próprio, a pessoa só acessa seus registros.';
  help.className = 'field-help';
  const field = doc.createElement('label'), search = doc.createElement('input'), list = doc.createElement('ul');
  field.textContent = 'Filtrar por atividade ou papel'; search.type = 'search'; search.autocomplete = 'off';
  search.id = prefix + '-activity'; field.htmlFor = search.id; search.placeholder = 'Ex. checklist';
  list.className = 'record-list'; area.append(title, help, field, search, list); before.before(area);
  let guide: RoleGuide | undefined;
  const normalize = (v: string) => v.toLowerCase().normalize('NFD').replace(/\p{Mark}/gu, '');
  function draw() {
    list.replaceChildren();
    const query = normalize(search.value.trim());
    for (const [role, description] of Object.entries(ROLES)) {
      const rules = guide?.[role];
      if (!rules) continue;
      const row = doc.createElement('li'), label = doc.createElement('strong');
      label.textContent = description.split(' — ')[0]; row.append(label);
      for (const [key, heading] of [['assigned', 'No alcance concedido'], ['own', 'Registros próprios e veículos atribuídos']] as const) {
        const activities = rules[key].map(k => PERMISSION_LABEL[k] ?? k).filter(v => normalize(label.textContent + ' ' + v).includes(query));
        if (!activities.length) continue;
        const line = doc.createElement('p'); line.textContent = heading + ' · ' + activities.join(', '); row.append(line);
      }
      if (row.childElementCount > 1) list.append(row);
    }
    if (!list.childElementCount && guide) {
      const empty = doc.createElement('li'); empty.textContent = 'Nenhuma atividade encontrada.'; list.append(empty);
    }
  }
  search.addEventListener('input', draw);
  return (value?: RoleGuide) => {
    area.hidden = !value;
    if (guide === value) return;
    guide = value; search.value = ''; area.open = false; draw();
  };
}
