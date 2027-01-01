import { mountFleetPlanning } from './fleetplanningpanel.js';
import { mountStock, scaledStock } from './stock.js';
import { type Authority } from './model.js';
import { type Activation, type FindingItem, IntelligenceController, allowedDimension, intelligenceAccess, type IntelligenceSection, type IntelligenceSource, type IntelligenceState, type KpiValueItem } from './intelligence.js';
import { decisionLine, DECISIONS, evidenceLine, FINDING_TYPES, followups, isDecision, SEVERITY, undecided } from './findings.js';
import { basisLine, detailLines, divided, INSUFFICIENCY, leftOutLines, waitingSince } from './kpidetails.js';
import { count, duration, dateTime, kpiValue, money, product, quantity } from './format.js';

// Fixed pt-BR copy over the server's vocabulary; unknown codes are never echoed.
const FINDING_STATES: Record<string, string> = { OPEN: 'Aberto', IN_REVIEW: 'Em análise', CONFIRMED: 'Confirmado', EXPLAINED: 'Justificado', FALSE_POSITIVE: 'Descartado (falso positivo)', DISMISSED: 'Encerrado sem análise', SUPERSEDED: 'Substituído por nova execução' };
const DUE: Record<string, string> = { UPCOMING: 'Próximo', DUE: 'Vencendo', OVERDUE: 'Vencido', DONE: 'Realizado' };
const TRIGGERS: Record<string, string> = { DISTANCE: 'por quilometragem', HOURS: 'por horas de uso', TIME: 'por prazo', NONE: 'sem gatilho definido' };
const WO_KINDS: Record<string, string> = { CORRECTIVE: 'Corretiva', PREVENTIVE: 'Preventiva', INSPECTION: 'Inspeção' };
const WO_STATES: Record<string, string> = { DRAFT: 'Rascunho', REQUESTED: 'Solicitada', QUOTED: 'Orçada', APPROVED: 'Aprovada', SCHEDULED: 'Agendada', IN_EXECUTION: 'Em execução', COMPLETED: 'Concluída', CLOSED: 'Fechada', REJECTED: 'Recusada', CANCELLED: 'Cancelada' };
const AUDIT_AREAS: Record<string, string> = {
  stock: 'Estoque interno', maint: 'Manutenção', maintenance: 'Manutenção', billing: 'Plano e cobrança', subs: 'Plano e cobrança', org: 'Cadastro da empresa', settings: 'Configurações',
  idn: 'Pessoas e acessos', identity: 'Pessoas e acessos', auth: 'Pessoas e acessos', find: 'Achados', intelligence: 'Achados', agree: 'Convênios com postos', agreement: 'Convênios com postos',
  gps: 'Localização e trajetos', tracking: 'Localização e trajetos', geofence: 'Localização e trajetos', route: 'Rotas', doc: 'Documentos', document: 'Documentos',
  mission: 'Missões', trip: 'Viagens', fleet: 'Frota', asset: 'Frota', vehicle: 'Frota', data: 'Abastevo Data', check: 'Checklists e ocorrências', checklist: 'Checklists e ocorrências',
  incident: 'Checklists e ocorrências', member: 'Pessoas e acessos', membership: 'Pessoas e acessos', employee: 'Pessoas e acessos', invitation: 'Pessoas e acessos',
  role: 'Pessoas e acessos', organization: 'Cadastro da empresa', onboarding: 'Cadastro da empresa', unit: 'Cadastro da empresa', expense: 'Despesas', fueling: 'Abastecimentos',
  support: 'Acesso do suporte', budg: 'Orçamento', integ: 'Integrações', location: 'Localização e trajetos', rpt: 'Exportações', budget: 'Orçamento', meter: 'Medidores', notice: 'Notificações', preference: 'Notificações', export: 'Exportações', integration: 'Integrações',
  card: 'Integrações', period: 'Períodos financeiros', fin: 'Períodos financeiros', exp: 'Despesas', fuel: 'Abastecimentos', device: 'Aparelhos',
  tank: 'Estoque interno', workorder: 'Manutenção', finding: 'Achados',
};
// Audit actions and reason codes are dotted server codes: only the area is
// shown, and a reason only when it is written text (it contains a space).
export const auditArea = (action: string): string => AUDIT_AREAS[action.split('.')[0] ?? ''] ?? 'Operação da empresa';
export const auditLine = (e: { action: string; reason: string; occurredAt: string }): string =>
  `${dateTime(e.occurredAt)} · ${auditArea(e.action)}${/\s/.test(e.reason.trim()) ? ` · ${e.reason.trim()}` : ''}`;
const UNAVAILABLE = 'Não foi possível consultar esta seção agora.';
const WAITING = 'Aguardando a consulta ao servidor.';

// A missing field means no authority or no result. Only the API can supply zero.
export function activationRows(a?: Activation): [string, string][] {
  if (!a) return [];
  const rows: [string, string][] = [];
  if (a.invitations_accepted !== undefined) {
    rows.push(['Convites aceitos', count(a.invitations_accepted) + ' de ' + count(a.invitations_issued) + (a.invitations_issued === 1 ? ' emitido' : ' emitidos')]);
  }
  if (a.missions_completed !== undefined) {
    rows.push(['Missões concluídas', count(a.missions_completed) + ' de ' + count(a.missions_created) + (a.missions_created === 1 ? ' criada' : ' criadas')]);
  }
  if (a.seconds_to_first_completed_mission !== undefined) {
    rows.push(['Da criação da empresa à primeira missão concluída', duration(a.seconds_to_first_completed_mission)]);
  }
  if (a.sync_accepted !== undefined) rows.push(['Envios aceitos', count(a.sync_accepted)]);
  if (a.sync_rejected !== undefined) rows.push(['Envios recusados', count(a.sync_rejected)]);
  if (a.sync_sent_to_review !== undefined) rows.push(['Encaminhados para revisão', count(a.sync_sent_to_review)]);
  if (a.sync_pending_review !== undefined) rows.push(['Aguardando revisão', count(a.sync_pending_review)]);
  return rows;
}

export function kpiLine(k: KpiValueItem): string {
  const name = k.namePt || 'Indicador', part = divided(k);
  if (part !== null) return name + part;
  const parts = [k.status === 'COMPUTED'
    ? `${name}: ${kpiValue(k.displayValue, k.unit)}${k.sampleSmall ? ' (amostra pequena)' : ''}`
    : `${name}: sem dados suficientes — ${INSUFFICIENCY[k.insufficiencyReason] ?? 'dados insuficientes no período'}`];
  if (k.reference) {
    const labels: Record<string, string> = { OFFICIAL: 'oficial', COMMUNITY: 'comunitária', ANNOUNCED: 'anunciada', NEGOTIATED: 'negociada' };
    parts.push('Referência ' + labels[k.reference.source]);
    if (k.reference.positive !== undefined && k.reference.negative !== undefined) {
      parts.push('Acima ' + money(k.reference.positive), 'Abaixo ' + money(k.reference.negative));
    }
  }
  if (k.pendingCentavos !== undefined) {
    parts.push(k.approvedCount + (k.approvedCount === 1 ? ' aprovado' : ' aprovados'));
    parts.push(k.pendingCount + (k.pendingCount === 1 ? ' pendente ' : ' pendentes ') + '(' + money(k.pendingCentavos) + ')');
  } else if (['IND-003', 'IND-004', 'IND-005', 'IND-006', 'IND-007'].includes(k.indicatorId) && k.approvedCount > 0) {
    parts.push(k.approvedCount + (k.approvedCount === 1 ? ' intervalo fechado' : ' intervalos fechados'));
  }
  if (k.indicatorId === 'IND-012' && k.approvedCount > 0) parts.push(k.approvedCount + (k.approvedCount === 1 ? ' veículo ou máquina' : ' veículos e máquinas'));
  if (['IND-009', 'IND-010'].includes(k.indicatorId) && k.approvedCount > 0) parts.push(k.approvedCount + (k.approvedCount === 1 ? ' período com leituras' : ' períodos com leituras'));
  if (k.excludedCount > 0) parts.push(k.excludedCount + (k.excludedCount === 1 ? ' excluído' : ' excluídos'));
  if (k.parts?.oldest !== undefined) parts.push(`mais antigo ${waitingSince(k.parts.oldest)}`);
  return parts.join(' · ');
}

export function mountIntelligencePanel(doc: Document, browser: Window, source: IntelligenceSource, sessionLost?: (message: string) => void): { select(authority?: Authority): void; clear(): void } {
  const el = <T extends HTMLElement>(id: string): T => {
    const node = doc.getElementById(id);
    if (!node) throw new Error('Intelligence panel is incomplete');
    return node as T;
  };
  const activation = doc.createElement('section');
  activation.hidden = true;
  activation.id = 'intel-activation';
  const title = doc.createElement('h4');
  title.textContent = 'Ativação e envios da empresa';
  const numbers = doc.createElement('dl');
  const note = doc.createElement('p');
  note.className = 'field-help';
  note.textContent = 'Os envios incluem apenas operações recebidas pelo servidor que você pode acompanhar. Um envio aceito ainda pode precisar de aprovação.';
  activation.append(title, numbers, note);
  el('intel-filters').after(activation);
  const basis = doc.createElement('p');
  basis.className = 'field-help';
  basis.id = 'intel-kpi-basis';
  el('intel-kpi-list').before(basis);
  const dimension = el<HTMLSelectElement>('intel-dimension');
  const choice = doc.createElement('select');
  choice.id = 'intel-target';
  const label = doc.createElement('label');
  label.htmlFor = choice.id;
  const more = doc.createElement('button');
  more.type = 'button';
  more.className = 'button-quiet';
  more.textContent = 'Mais opções';
  dimension.after(label, choice, more);
  let identity = '';
  const controller = new IntelligenceController(source, render, sessionLost);
  const planning = mountFleetPlanning(doc, source, sessionLost);
  const stock = mountStock(doc,browser,source, message => controller.refresh(message),sessionLost);
  const txt = (tag: 'li' | 'p', value: string): HTMLElement => {
    const n = doc.createElement(tag);
    n.textContent = value;
    return n;
  };
  // A section without its hint is hidden; a pending read is said so, and a
  // failed read is reported instead of being shown as an empty result.
  function section(state: IntelligenceState, keys: IntelligenceSection[], listId: string, empty: string, lines: string[]): void {
    const list = el(listId);
    list.replaceChildren();
    const failed = keys.some(k => state.failed.includes(k));
    if (!failed && !keys.every(k => state.loaded.includes(k))) { list.append(txt('li', WAITING)); return; }
    for (const line of lines) list.append(txt('li', line));
    if (failed) list.append(txt('li', UNAVAILABLE));
    else if (lines.length === 0) list.append(txt('li', empty));
  }

  // An indicator with parts shows them under its own line.
  function indicators(state: IntelligenceState): void {
    section(state, ['kpis'], 'intel-kpi-list', 'Nenhum indicador disponível neste recorte.', state.kpis.map(kpiLine));
    if (!state.loaded.includes('kpis') || state.failed.includes('kpis')) return;
    const names = new Map(state.kpis.map(k => [k.indicatorId, k.namePt]));
    state.kpis.forEach((k, i) => {
      const item = el('intel-kpi-list').children[i], details = detailLines(k, names), left = leftOutLines(k);
      const bullets = (lines: string[]): HTMLElement => { const list = doc.createElement('ul'); list.append(...lines.map(text => txt('li', text))); return list; };
      if (details.length) item?.append(bullets(details));
      if (!left) return;
      const box = doc.createElement('details'), title = doc.createElement('summary');
      title.textContent = left.title;
      box.append(title, bullets(left.lines));
      item?.append(box);
    });
  }

  const start = el<HTMLInputElement>('intel-period-start'), end = el<HTMLInputElement>('intel-period-end'), compare = el<HTMLInputElement>('intel-compare');
  const finding = el<HTMLSelectElement>('intel-finding-choice'), decision = el<HTMLSelectElement>('intel-finding-decision');
  for (const [value, name] of Object.entries(DECISIONS)) {
    const option = doc.createElement('option');
    option.value = value;
    option.textContent = name;
    decision.append(option);
  }
  const box = doc.createElement('div'), nextLabel = doc.createElement('label'), next = doc.createElement('select');
  next.id = nextLabel.htmlFor = 'intel-finding-next';
  nextLabel.textContent = 'O que fazer com o registro';
  box.hidden = true;
  box.append(nextLabel, next);
  decision.parentElement?.after(box);
  // Only a confirmation says what happens to the record.
  const offerNext = (): void => {
    const item = controller.state.findings.find(f => f.id === finding.value), confirming = decision.value === 'CONFIRM';
    box.hidden = !confirming;
    next.required = confirming;
    const placeholder = doc.createElement('option');
    placeholder.value = '';
    placeholder.textContent = 'Selecione';
    next.replaceChildren(placeholder, ...(item && confirming ? followups(item.findingType, item.evidence) : []).map((f, i) => {
      const option = doc.createElement('option');
      option.value = String(i);
      option.textContent = f.label;
      return option;
    }));
  };
  for (const control of [finding, decision]) control.addEventListener('change', offerNext);
  const line = (f: FindingItem, per100?: boolean): string => { const text = evidenceLine(f.findingType, f.evidence, per100); return text && ` · ${text}`; };

  const decided = (f: FindingItem): string => { const text = decisionLine(f.findingType, f.evidence, f.followup); return text && ` · ${text}`; };

  function render(state: IntelligenceState): void {
    const root = el('intel-panel');
    root.hidden = state.phase === 'closed' && state.message === '';
    el('intel-status').textContent = state.message;
    const open = state.phase !== 'closed';
    const rows = activationRows(open ? state.activation : undefined);
    numbers.replaceChildren();
    for (const [name, value] of rows) {
      const group = doc.createElement('div'), term = doc.createElement('dt'), detail = doc.createElement('dd');
      term.textContent = name;
      detail.textContent = value;
      group.append(term, detail);
      numbers.append(group);
    }
    activation.hidden = rows.length === 0;
    note.hidden = state.activation?.sync_accepted === undefined;
    el('intel-body').hidden = !open;
    el('intel-load').hidden = !open;
    if (!open) {
      planning.clear();
      stock.clear();
      for (const list of root.querySelectorAll('ul,ol')) list.replaceChildren();
      choice.replaceChildren();
      root.removeAttribute('aria-busy');
      return;
    }
    root.setAttribute('aria-busy', String(state.phase === 'loading'));
    const access = intelligenceAccess(state.authority);
    const has = (key: IntelligenceSection): boolean => access.sections.includes(key);
    el('intel-kpis-section').hidden = !has('kpis');
    el('intel-filters').hidden = !has('kpis');
    el('intel-findings-section').hidden = !has('findings');
    el('intel-detect-btn').hidden = !access.detect;
    el('intel-maint-section').hidden = !has('plans') && !has('workOrders');
    el('intel-stock-section').hidden = !has('tanks');
    el('intel-tank-create').hidden = !access.tanks;
    el('intel-audit-section').hidden = !has('audit');
    for (const option of dimension.options) option.disabled = !allowedDimension(state.authority, option.value);
    dimension.value = state.dimension;
    label.textContent = state.dimension === 'ASSET' ? 'Veículo ou máquina' : 'Unidade';
    label.hidden = choice.hidden = state.dimension === 'ORG';
    more.hidden = !state.nextCursor;
    const placeholder = doc.createElement('option');
    placeholder.value = '';
    placeholder.textContent = 'Selecione';
    choice.replaceChildren(placeholder);
    for (const target of state.targets) {
      const option = doc.createElement('option');
      option.value = target.id;
      option.textContent = target.name;
      choice.append(option);
    }
    choice.value = state.dimensionId;
    el<HTMLInputElement>('intel-include-pending').checked = state.includePending;
    start.value = state.period.start;
    end.value = state.period.end;
    compare.checked = state.period.compare;

    if (state.dimension !== 'ORG' && !state.dimensionId) {
      const message = state.phase === 'loading' ? WAITING : state.phase === 'failed' ? UNAVAILABLE :
        state.targets.length ? 'Selecione uma opção para consultar os indicadores.' : 'Nenhuma opção disponível neste recorte.';
      el('intel-kpi-list').replaceChildren(txt('li', message));
    } else indicators(state);
    basis.textContent = state.basis ? basisLine(state.basis) : '';
    basis.hidden = !state.basis;
    section(state, ['findings'], 'intel-finding-list', 'Nenhum achado registrado.', state.findings.map(f =>
      `${FINDING_TYPES[f.findingType] ?? 'Achado para conferência'} · ${SEVERITY[f.severity] ?? 'Prioridade não informada'} · ${FINDING_STATES[f.state] ?? 'Situação não confirmada'}${f.title ? ` · ${f.title}` : ''}${line(f, state.authority?.consumptionPer100)}${f.nonProofNote ? ` (${f.nonProofNote})` : ''}${decided(f)}`));
    const waiting = access.detect ? state.findings.filter(f => undecided(f.state)) : [];
    el('intel-finding-decide').hidden = waiting.length === 0;
    const picked = finding.value;
    finding.replaceChildren(...waiting.map(f => {
      const option = doc.createElement('option');
      option.value = f.id;
      option.textContent = (FINDING_TYPES[f.findingType] ?? 'Achado para conferência') + line(f, state.authority?.consumptionPer100);
      return option;
    }));
    if (waiting.some(f => f.id === picked)) finding.value = picked;
    else offerNext();
    const maintenance = [
      ...state.plans.map(p => `Plano preventivo: ${p.name || 'sem nome'} · ${DUE[p.occurrenceState] ?? 'Próximo'} ${TRIGGERS[p.decidingTrigger] ?? ''}`.trim() + (p.blocking ? ' · impede o uso quando vencido' : '')),
      ...state.workOrders.map(w => `OS nº ${w.number}: ${WO_KINDS[w.kind] ?? 'Manutenção'} · ${WO_STATES[w.state] ?? 'Situação não confirmada'}${w.description ? ` · ${w.description}` : ''}${w.holdOpen ? ' · veículo indisponível' : ''}`),
    ];
    section(state, (['plans', 'workOrders'] as IntelligenceSection[]).filter(has), 'intel-maint-list', 'Nenhum plano preventivo ou ordem de serviço ativa.', maintenance);
    section(state, ['tanks'], 'intel-stock-list', 'Nenhum tanque interno cadastrado.', state.tanks.map(t => `${t.name || 'Tanque'}${t.state === 'ARCHIVED' ? ' (arquivado)' : ''} · ${product(t.product)} · saldo ${quantity(t.quantityMilli, t.unit)} · valor em estoque ${money(t.valueCentavos)}`));
    section(state, ['audit'], 'intel-audit-list', 'Nenhum evento de auditoria recente.', state.auditEvents.map(auditLine));
    for (const control of root.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>('button,input,select')) {
      if (control.closest('#stock-entry')) continue;
      control.disabled = state.phase === 'loading' || (control === choice && !state.targets.length) || (control === compare && !(state.period.start && state.period.end));
    }
    stock.render(state);
    planning.render(state);
  }

  el('intel-load').addEventListener('click', () => { void controller.refresh(); });
  el('intel-detect-btn').addEventListener('click', () => {
    void controller.detectFindings(browser.crypto.randomUUID());
  });
  const filters = (): void => controller.setFilters(dimension.value, el<HTMLInputElement>('intel-include-pending').checked, choice.value,
    { start: start.value, end: end.value, compare: compare.checked && start.value !== '' && end.value !== '' });
  for (const control of [start, end, compare]) control.addEventListener('change', filters);
  dimension.addEventListener('change', () => { choice.value = ''; filters(); });
  choice.addEventListener('change', filters);
  more.addEventListener('click', () => { void controller.moreTargets(); });
  el('intel-include-pending').addEventListener('change', filters);
  el('intel-finding-decide').addEventListener('submit', ev => {
    ev.preventDefault();
    const reason = el<HTMLTextAreaElement>('intel-finding-reason'), written = reason.value.trim();
    const item = controller.state.findings.find(f => f.id === finding.value && undecided(f.state));
    const chosen = decision.value === 'CONFIRM' && next.value !== '' ? followups(item?.findingType ?? '', item?.evidence ?? {})[Number(next.value)] : undefined;
    if (!item || !written || !isDecision(decision.value) || decision.value === 'CONFIRM' && !chosen) return;
    reason.value = '';
    void controller.resolveFinding(browser.crypto.randomUUID(), item.id, item.revision, decision.value, written, chosen);
  });
  el('intel-tank-form').addEventListener('submit', ev => {
    ev.preventDefault();
    let capacity = 0;
    try { capacity = scaledStock(el<HTMLInputElement>('intel-tank-cap').value,3); }
    catch { el('intel-status').textContent = 'Informe a capacidade em litros com até três casas decimais.'; }
    if (!Number.isSafeInteger(capacity) || capacity <= 0) { el<HTMLInputElement>('intel-tank-cap').focus(); return; }
    void controller.createTank(browser.crypto.randomUUID(), el<HTMLInputElement>('intel-tank-name').value.trim(), el<HTMLSelectElement>('intel-tank-product').value, 'L', capacity);
  });

  function clear(): void {
    identity = '';
    controller.clear();
    el<HTMLFormElement>('intel-tank-form').reset();
  }
  return {
    select(authority?: Authority): void {
      if (!authority) { clear(); return; }
      const next = JSON.stringify(authority);
      if (identity === next) return;
      clear(); identity = next; controller.select(authority);
    },
    clear,
  };
}
