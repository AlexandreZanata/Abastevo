import { reveal, showProblem } from './forms.js';
import { PILOT_CONSENT, OrganizationSetupApi, OrganizationSetupController, draftProblems, type SetupDraft, type SetupState, type SettingsValues, type ResponsibilityMember, type SettingsVersion } from './setup.js';

const KINDS: Record<string, string> = { DELIVERY: 'Entregas', CARRIER: 'Transportadora', SERVICES: 'Serviços', FARM: 'Fazenda', OTHER: 'Outras atividades' };
const STATES: Record<string, string> = { PENDING_SETUP: 'Configuração pendente', ACTIVE: 'Ativa', SUSPENDED: 'Suspensa', ARCHIVED: 'Arquivada' };
const CHECKLIST: Record<string, string> = { name: 'Nome da empresa', time_zone: 'Fuso horário válido', active_unit: 'Unidade ativa', active_owner: 'Proprietário com acesso ativo', terms: 'Termos do cadastro registrados' };
const SOURCES: Record<string, string> = { ONBOARDING: 'Padrões do cadastro', BOOTSTRAP: 'Padrões iniciais', COMMAND: 'Alteração confirmada', MEMBERSHIP_REDUCTION: 'Responsabilidade atualizada por mudança de vínculo' };
const AUTOMATIC_REASONS: Record<string, string> = { ONBOARDING: 'Configurações do cadastro inicial.', BOOTSTRAP: 'Padrões iniciais da empresa.', MEMBERSHIP_REDUCTION: 'Responsabilidade removida após mudança no vínculo.' };
const RESPONSIBILITIES = ['review_fallback', 'platform_notices', 'data_protection', 'billing'] as const;
const RESPONSIBILITY_LABELS = ['Revisão de registros', 'Avisos da empresa', 'Proteção de dados', 'Cobrança'];
const ZONES = ['setup-time-zone', 'setup-settings-time-zone'] as const;
const CREATE_FIELDS: Record<string, string> = { name: 'setup-name', time_zone: 'setup-time-zone', unit_name: 'setup-unit-name', kinds: 'setup-kind-delivery', terms: 'setup-terms' };
const SETTINGS_FIELDS: Record<string, string> = { time_zone: 'setup-settings-time-zone', 'policies.intake_window_days': 'setup-intake-days', 'policies.invitation_validity_days': 'setup-invitation-days', 'policies.require_invitation_confirmation': 'setup-invitation-confirmation', reason: 'setup-reason' };
for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute']) SETTINGS_FIELDS[`responsibilities.${kind}.${part}`] = `setup-${kind}-${part}`;

export function mountOrganizationSetup(doc: Document, browser: Window, source: OrganizationSetupApi, sessionLost: (message: string) => void, selected: (organizationId: string) => void, openWorkspace: (organizationId: string) => void): { select(accountId: string, organizationId?: string): void; clear(): void; discardDraft(): void; revalidate(): void } {
  const el = <T extends HTMLElement>(id: string): T => { const node = doc.getElementById(id); if (!node) throw new Error('Company setup panel is incomplete'); return node as T; };
  const input = (id: string): HTMLInputElement => el<HTMLInputElement>(id);
  el('pilot-consent').textContent = PILOT_CONSENT;
  const open = el<HTMLButtonElement>('setup-open-workspace');
  const createForm = el<HTMLFormElement>('setup-create-form');
  const settingsForm = el<HTMLFormElement>('setup-settings-form');
  let identity = '', formScope = '', formRevision = 0, dirty = false, staleDraft = false, lastHeading = '', lastHistorical = 0;
  // The company being typed, held only in this closure. An expired session
  // clears the form; the same account gets the draft back after sign-in, but
  // accepts the terms again. An explicit sign-out discards it.
  let draft: { account: string; values: SetupDraft } | null = null, filled = false, restored = false;
  // The form whose answer is awaited, and whether its refusal belongs beside
  // the button of the creation form.
  let sending: '' | 'create' | 'settings' = '', createRefused = false;
  const problems = new Map<string, string>();
  let received: SetupState['problems'] | null = null;
  const controller = new OrganizationSetupController(source, render, message => sessionLost(draft ? message + ' Os dados da empresa foram mantidos.' : message));
  el('setup-settings-time-zone').append(...[...el<HTMLSelectElement>('setup-time-zone').options].map(option => option.cloneNode(true)));
  function node<K extends keyof HTMLElementTagNameMap>(tag: K, value: string): HTMLElementTagNameMap[K] { const item = doc.createElement(tag); item.textContent = value; return item; }
  function button(label: string, action: () => void, busy: boolean): HTMLButtonElement { const item = node('button', label); item.type = 'button'; item.className = 'button-quiet'; item.disabled = busy; item.addEventListener('click', action); return item; }
  function date(value: string, zone = 'UTC'): string { try { return new Intl.DateTimeFormat('pt-BR', { timeZone: zone, dateStyle: 'short', timeStyle: 'short' }).format(new Date(value)); } catch { return value; } }
  function textFields(target: HTMLElement, rows: [string, string][]): void { target.replaceChildren(); for (const [label, value] of rows) target.append(node('dt', label), node('dd', value || 'Não informado')); }
  function person(id: string, members: ResponsibilityMember[]): string { if (!id) return 'Não definido'; const member = members.find(v => v.membership_id === id); return member ? (member.display_name || 'Cadastro sem perfil') + (member.eligible ? '' : ' · vínculo não disponível') : 'Vínculo histórico não disponível'; }
  // A zone outside the list (this device's, or one already stored) joins it,
  // so it is never replaced without the person choosing.
  function pickZone(id: typeof ZONES[number], zone: string): void {
    const select = el<HTMLSelectElement>(id);
    select.querySelector('[data-other]')?.remove();
    if (![...select.options].some(option => option.value === zone)) {
      const other = node('option', zone.slice(zone.lastIndexOf('/') + 1).replaceAll('_', ' '));
      other.value = zone; other.dataset.other = ''; select.append(other);
    }
    select.value = zone;
  }
  function readDraft(): SetupDraft {
    const kinds = [...doc.querySelectorAll<HTMLInputElement>('[data-setup-kind]')].filter(v => v.checked).map(v => v.dataset.setupKind!);
    return { name: input('setup-name').value, time_zone: el<HTMLSelectElement>('setup-time-zone').value, unit_name: input('setup-unit-name').value, kinds, acceptedTerms: input('setup-terms').checked };
  }
  function restoreDraft(values: SetupDraft): void {
    input('setup-name').value = values.name; input('setup-unit-name').value = values.unit_name; pickZone('setup-time-zone', values.time_zone);
    for (const item of doc.querySelectorAll<HTMLInputElement>('[data-setup-kind]')) item.checked = values.kinds.includes(item.dataset.setupKind!);
  }
  function problem(id: string, message: string): void {
    if (message) problems.set(id, message); else problems.delete(id);
    showProblem(el(id), message, el(id).closest('.setup-kind-grid') ?? undefined);
  }
  function setValues(values: SettingsValues): void {
    pickZone('setup-settings-time-zone', values.time_zone);
    const policies = values.policies;
    for (const [id, value] of [['intake-days', policies.intake_window_days], ['invitation-days', policies.invitation_validity_days]] as const) input('setup-' + id).value = String(value);
    input('setup-invitation-confirmation').checked = policies.require_invitation_confirmation === true;
    for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute'] as const) el<HTMLSelectElement>(`setup-${kind}-${part}`).value = values.responsibilities[kind][part];
    el<HTMLTextAreaElement>('setup-reason').value = '';
  }
  function values(state: SetupState): SettingsValues {
    // The other stored settings have no effect yet. They are sent back unchanged and stay out of the form.
    const v = structuredClone(state.snapshot!.settings.values);
    // An empty number is a missing answer, not zero.
    const days = (id: string): number => input(id).value === '' ? NaN : Number(input(id).value);
    v.time_zone = el<HTMLSelectElement>('setup-settings-time-zone').value;
    v.policies.intake_window_days = days('setup-intake-days');
    v.policies.invitation_validity_days = days('setup-invitation-days'); v.policies.require_invitation_confirmation = input('setup-invitation-confirmation').checked;
    for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute'] as const) v.responsibilities[kind][part] = el<HTMLSelectElement>(`setup-${kind}-${part}`).value;
    return v;
  }
  function options(state: SetupState, reset: boolean): void {
    const snapshot = state.snapshot!;
    const members = new Map<string, { membership_id: string; display_name: string; profile_pending: boolean; eligible: boolean }>();
    for (const member of snapshot.responsibility_members) members.set(member.membership_id, member);
    for (const member of state.members) members.set(member.membership_id, { ...member, eligible: true });
    for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute'] as const) {
      const select = el<HTMLSelectElement>(`setup-${kind}-${part}`);
      const chosen = reset ? snapshot.settings.values.responsibilities[kind][part] : select.value;
      select.replaceChildren(); const empty = node('option', 'Não definido'); empty.value = ''; select.append(empty);
      for (const member of members.values()) { const option = node('option', (member.display_name || 'Cadastro sem perfil') + (member.eligible ? '' : ' · vínculo não disponível')); option.value = member.membership_id; option.disabled = !member.eligible; select.append(option); }
      if (chosen && !members.has(chosen)) { const unavailable = node('option', 'Pessoa não disponível — escolha novamente'); unavailable.value = chosen; unavailable.disabled = true; select.append(unavailable); }
      select.value = chosen;
    }
  }
  function historical(version: SettingsVersion, members: ResponsibilityMember[]): void {
    const v = version.values, yes = (value: boolean): string => value ? 'Sim' : 'Não';
    const rows: [string, string][] = [['Revisão', String(version.revision)], ['Em vigor desde', date(version.effective_at, v.time_zone)], ['Origem', SOURCES[version.source] || 'Revisão registrada'], ['Motivo', AUTOMATIC_REASONS[version.source] || version.reason], ['Fuso', v.time_zone], ['Recebimento após vínculo (dias)', String(v.policies.intake_window_days)], ['Convite (dias)', String(v.policies.invitation_validity_days)], ['Confirmação após aceite de convite', yes(v.policies.require_invitation_confirmation === true)]];
    RESPONSIBILITIES.forEach((kind, i) => { rows.push([RESPONSIBILITY_LABELS[i] + ' — responsável', person(v.responsibilities[kind].primary, members)], [RESPONSIBILITY_LABELS[i] + ' — substituto', person(v.responsibilities[kind].substitute, members)]); });
    textFields(el('setup-history-values'), rows);
  }
  const fieldId = (field: string, current: boolean): string | undefined => (current ? SETTINGS_FIELDS : CREATE_FIELDS)[field];
  function clearPrivate(): void {
    formScope = ''; formRevision = 0; dirty = false; staleDraft = false; lastHeading = ''; lastHistorical = 0; filled = false; restored = false; sending = ''; createRefused = false;
    createForm.reset(); settingsForm.reset(); pickZone('setup-settings-time-zone', 'UTC');
    let zone = 'UTC'; try { zone = Intl.DateTimeFormat().resolvedOptions().timeZone || zone; } catch { /* the list still offers every zone */ }
    pickZone('setup-time-zone', zone);
    for (const id of [...problems.keys()]) problem(id, '');
    for (const id of ['setup-directory-list', 'setup-profile', 'setup-checklist', 'setup-history-list', 'setup-history-values', 'setup-errors']) el(id).replaceChildren();
    for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute']) el<HTMLSelectElement>(`setup-${kind}-${part}`).replaceChildren();
    el('setup-organization-name').textContent = ''; el('setup-organization-state').textContent = ''; el('setup-capability-note').textContent = ''; el('setup-draft-status').textContent = '';
  }
  // The answer of a submitted form is brought into view once, after the
  // fields it names are enabled again.
  function settle(state: SetupState): void {
    if (!sending || state.phase === 'loading') return;
    sending = '';
    if (state.phase !== 'failed') return;
    const first = problems.keys().next().value ?? fieldId(state.fields[0] ?? '', state.snapshot !== null);
    if (first) reveal(el(first));
    else if (createRefused) reveal(el('setup-create-submit'));
    else if (controller.retryable) reveal(el('setup-retry'));
    else el('setup-status').scrollIntoView({ block: 'center' });
  }
  function render(state: SetupState): void { draw(state); settle(state); }
  function draw(state: SetupState): void {
    const root = el('setup-panel'), busy = state.phase === 'loading', pending = controller.retryable;
    root.hidden = state.phase === 'closed'; root.setAttribute('aria-busy', String(busy));
    if (state.phase === 'closed' || state.phase === 'denied') clearPrivate();
    if (state.phase === 'denied') el('setup-title').focus({ preventScroll: true });
    if (state.accountId && !state.organizationId && !filled) {
      filled = true;
      if (draft?.account === state.accountId) { restored = true; restoreDraft(draft.values); } else draft = null;
    }
    createRefused = state.phase === 'failed' && !pending && !state.organizationId && (createRefused || sending === 'create');
    el('setup-create-error').textContent = createRefused ? state.message : '';
    el('setup-create-submit').textContent = busy && sending === 'create' ? 'Enviando…' : 'Solicitar acesso ao piloto';
    el('setup-status').textContent = createRefused ? '' : state.message || (busy ? 'Consultando o servidor…' : restored && state.phase === 'create' ? 'Mantivemos os dados que você preencheu. Confira, marque o aceite dos termos e envie.' : '');
    const errors = el('setup-errors'); errors.replaceChildren();
    if (state.problems !== received) {
      received = state.problems;
      for (const id of [...problems.keys()]) problem(id, '');
      for (const [field, message] of Object.entries(state.problems)) { const id = fieldId(field, state.snapshot !== null); if (id) problem(id, message); }
    }
    for (const field of state.fields) {
      const id = fieldId(field, state.snapshot !== null);
      if (state.problems[field] && id) continue;
      const item = node('li', CHECKLIST[field] ? 'Verifique: ' + CHECKLIST[field] : 'Confira os valores informados e atualize os dados, se necessário.');
      if (id) item.append(button('Ir para o campo', () => { reveal(el(id)); }, busy));
      errors.append(item);
    }
    el('setup-retry').hidden = !pending || busy; el<HTMLButtonElement>('setup-retry').disabled = busy;
    el<HTMLButtonElement>('setup-refresh').disabled = busy || pending || !state.accountId;
    const directory = el('setup-directory-list'); directory.replaceChildren();
    if (!state.setups.length && state.accountId && !state.organizationId && !busy) directory.append(node('li', 'Nenhum cadastro salvo disponível para esta conta.'));
    for (const company of state.setups) { const item = node('li', ''); item.append(node('p', `${company.name || 'Cadastro sem nome'} · ${STATES[company.state] || 'Estado confirmado'}`), button('Retomar ' + (company.name || 'cadastro'), () => { if (dirty && !browser.confirm('Descartar as alterações não salvas e abrir este cadastro?')) return; dirty = false; void controller.select(company.id); }, busy || pending)); directory.append(item); }
    el('setup-directory').hidden = state.organizationId !== '' || state.phase === 'denied';
    el('setup-directory-more').hidden = !state.nextSetupCursor; el<HTMLButtonElement>('setup-directory-more').disabled = busy || pending;
    el('setup-create').hidden = state.organizationId !== '' || state.phase === 'denied'; el<HTMLFieldSetElement>('setup-draft-fields').disabled = busy || pending || !state.accountId; el<HTMLButtonElement>('setup-create-submit').disabled = busy || pending || !state.accountId;
    const snapshot = state.snapshot; el('setup-detail').hidden = snapshot === null;
    const reference = el('setup-reference');
    reference.replaceChildren(); reference.hidden = true;
    if (snapshot?.settings.data_mode === 'PILOT' && !snapshot.context.capability_enabled && snapshot.organization.state === 'PENDING_SETUP') {
      reference.hidden = false;
      reference.append(node('strong','Protocolo de aprovação'), node('code', snapshot.organization.id),
        node('span',`Pedido enviado em ${date(snapshot.settings.effective_at, snapshot.settings.values.time_zone)}.`),
        node('span','Se precisar de ajuda, informe este protocolo ao suporte. Nunca envie a sua chave de acesso.'));
    }
    open.hidden = !(snapshot?.context.capability_enabled && snapshot.organization.state === 'ACTIVE');
    open.disabled = open.hidden || busy || pending || dirty || staleDraft;
    el('setup-mode').textContent = snapshot?.settings.data_mode === 'SYNTHETIC'
      ? 'Demonstração. Use somente dados fictícios.'
      : snapshot?.context.capability_enabled && snapshot.organization.state === 'ACTIVE'
        ? 'Piloto gratuito. Use identificadores internos. Fotos, documentos pessoais e localização ficam fora do piloto.'
        : 'Piloto gratuito sujeito à aprovação do administrador. Use apenas dados de demonstração até a liberação.';
    if (!snapshot) {
      if (formScope) { formScope = ''; formRevision = 0; dirty = false; staleDraft = false; settingsForm.reset(); el('setup-profile').replaceChildren(); el('setup-checklist').replaceChildren(); el('setup-history-list').replaceChildren(); el('setup-history-values').replaceChildren(); for (const kind of RESPONSIBILITIES) for (const part of ['primary', 'substitute']) el<HTMLSelectElement>(`setup-${kind}-${part}`).replaceChildren(); }
      return;
    }
    const scope = state.accountId + ':' + snapshot.organization.id;
    const reset = formScope !== scope || formRevision !== snapshot.settings.revision && !dirty;
    if (formScope === scope && formRevision !== snapshot.settings.revision && dirty) staleDraft = true;
    options(state, reset);
    if (reset) { setValues(snapshot.settings.values); formScope = scope; formRevision = snapshot.settings.revision; dirty = false; staleDraft = false; }
    const org = snapshot.organization;
    el('setup-organization-name').textContent = org.name || 'Cadastro sem nome'; el('setup-organization-state').textContent = STATES[org.state] || 'Estado confirmado';
    el('setup-organization-state').classList.toggle('state-marker-neutral', org.state === 'PENDING_SETUP');
    el('setup-organization-state').classList.toggle('state-marker-warning', org.state !== 'ACTIVE' && org.state !== 'PENDING_SETUP');
    textFields(el('setup-profile'), [['Atividades', org.kinds.map(k => KINDS[k]).join(', ') || 'Não informadas'], ['Fuso atual', org.time_zone], ['Revisão do cadastro', String(snapshot.root_revision)], ['Revisão das configurações', String(snapshot.settings.revision)], ['Padrões em vigor desde', date(snapshot.settings.effective_at, snapshot.settings.values.time_zone)]]);
    el('setup-capability-note').textContent = !snapshot.context.capability_enabled ? 'Cadastro salvo. Aguarde a aprovação do administrador. A liberação aparece aqui quando você voltar a esta página.' : org.state === 'ACTIVE' ? 'A configuração está concluída. O acesso às operações segue as permissões e habilitações da empresa.' : org.state === 'SUSPENDED' ? 'Empresa suspensa. As configurações podem ser consultadas; alterações estão indisponíveis.' : org.state === 'ARCHIVED' ? 'Empresa arquivada. As configurações podem ser consultadas; alterações estão indisponíveis.' : 'Confira os itens abaixo antes de concluir a configuração.';
    const checklist = el('setup-checklist'); checklist.replaceChildren(); for (const [key, label] of Object.entries(CHECKLIST)) checklist.append(node('li', `${snapshot.setup.missing.includes(key) ? 'Pendente' : 'Concluído'} — ${label}`));
    el<HTMLButtonElement>('setup-activate').disabled = !controller.canActivate || dirty || staleDraft; el('setup-activate').hidden = org.state !== 'PENDING_SETUP';
    el<HTMLFieldSetElement>('setup-settings-fields').disabled = !controller.canEdit;
    el('setup-settings-access').textContent = !snapshot.context.permissions.includes('org.settings.manage') ? 'Você tem acesso de consulta. Alterações exigem a permissão de configuração.' : !snapshot.context.fresh ? 'Entre novamente para confirmar seu acesso antes de alterar configurações.' : !controller.canEdit ? 'Alterações indisponíveis neste momento. Confira a situação da empresa acima.' : 'Alterações criam uma nova revisão, com o motivo informado.';
    el<HTMLButtonElement>('setup-save').disabled = !controller.canEdit || staleDraft;
    el('setup-draft-status').textContent = staleDraft ? 'Existe uma revisão mais recente. Recarregue os valores antes de decidir novamente.' : dirty ? 'Há alterações não salvas. Salve ou recarregue os valores antes de concluir a configuração.' : '';
    el('setup-reload-values').hidden = !dirty && !staleDraft; el<HTMLButtonElement>('setup-reload-values').disabled = busy || pending;
    el('setup-members-load').hidden = !snapshot.context.permissions.includes('org.settings.manage'); el<HTMLButtonElement>('setup-members-load').disabled = !controller.canChooseMembers || pending;
    el('setup-members-more').hidden = !state.nextMemberCursor; el<HTMLButtonElement>('setup-members-more').disabled = !controller.canChooseMembers || pending;
    el<HTMLButtonElement>('setup-history-load').disabled = busy || pending; el('setup-history-more').hidden = !state.nextHistoryCursor; el<HTMLButtonElement>('setup-history-more').disabled = busy || pending;
    const history = el('setup-history-list'); history.replaceChildren(); for (const version of state.history) { const item = node('li', ''); item.append(node('p', `Revisão ${version.revision} · ${date(version.effective_at, version.values.time_zone)} · ${SOURCES[version.source] || 'Revisão registrada'}`), button(`Ver revisão ${version.revision}`, () => { void controller.readRevision(version.revision); }, busy || pending)); history.append(item); }
    el('setup-history-detail').hidden = state.historical === null;
    if (state.historical) { historical(state.historical, state.historicalMembers); if (!busy && state.historical.revision !== lastHistorical) { lastHistorical = state.historical.revision; el('setup-history-heading').focus({ preventScroll: true }); } }
    else { lastHistorical = 0; el('setup-history-values').replaceChildren(); }
    if (lastHeading !== scope && !busy) { lastHeading = scope; el('setup-organization-name').focus({ preventScroll: true }); }
    identity = state.accountId + ':' + org.id;
    selected(org.id);
  }
  // A change withdraws the problem of its field; any activity answers for the group.
  function edited(event: Event): void {
    const field = event.target as HTMLElement;
    problem(field.dataset.setupKind ? 'setup-kind-delivery' : field.id, '');
    if (!problems.size) { createRefused = false; el('setup-create-error').textContent = ''; }
  }
  function remember(): void {
    const values = readDraft();
    draft = values.name.trim() || values.unit_name.trim() || values.kinds.length ? { account: controller.state.accountId, values } : null;
  }
  const created = (): void => { if (controller.state.organizationId) draft = null; };
  settingsForm.addEventListener('input', event => { dirty = true; edited(event); render(controller.state); });
  settingsForm.addEventListener('change', () => { dirty = true; render(controller.state); });
  // A name the server would refuse says so while it is typed. Saying it on the
  // way out would move the next control from under the pointer.
  createForm.addEventListener('input', event => {
    edited(event); remember();
    const { id, value } = event.target as HTMLInputElement, field = id === 'setup-name' ? 'name' : id === 'setup-unit-name' ? 'unit_name' : '';
    if (field && value.trim()) problem(id, draftProblems(readDraft())[field] ?? '');
  });
  createForm.addEventListener('submit', event => {
    event.preventDefault(); if (el<HTMLButtonElement>('setup-create-submit').disabled || controller.retryable) return;
    sending = 'create'; restored = false; remember();
    void controller.create(readDraft()).then(created);
  });
  settingsForm.addEventListener('submit', event => { event.preventDefault(); if (!controller.canEdit || staleDraft) return; sending = 'settings'; void controller.save(values(controller.state), el<HTMLTextAreaElement>('setup-reason').value); });
  open.onclick = () => {
    const current = controller.state.snapshot;
    if (!open.disabled && current?.context.capability_enabled && current.organization.state === 'ACTIVE') openWorkspace(current.organization.id);
  };
  el('setup-activate').addEventListener('click', () => { if (controller.canActivate && !dirty && browser.confirm('Concluir a configuração com os dados confirmados pelo servidor?')) { sending = 'settings'; void controller.activate(); } });
  el('setup-retry').addEventListener('click', () => { sending = controller.state.organizationId ? 'settings' : 'create'; void controller.retry().then(created); });
  const refresh = (): void => { if (dirty && !browser.confirm('Descartar as alterações não salvas e carregar os valores atuais do servidor?')) return; dirty = false; staleDraft = false; void controller.refresh(); };
  el('setup-refresh').addEventListener('click', refresh); el('setup-reload-values').addEventListener('click', refresh);
  el('setup-directory-more').addEventListener('click', () => { void controller.moreSetups(); }); el('setup-members-load').addEventListener('click', () => { void controller.members(); }); el('setup-members-more').addEventListener('click', () => { void controller.moreMembers(); });
  el('setup-history-load').addEventListener('click', () => { void controller.history(); }); el('setup-history-more').addEventListener('click', () => { void controller.moreHistory(); });
  return {
    select(accountId, organizationId): void { const next = accountId + ':' + (organizationId || ''); if (next === identity) return; clearPrivate(); identity = next; void controller.open(accountId, organizationId); },
    clear(): void { if (!identity && controller.state.phase === 'closed') return; identity = ''; controller.clear(); },
    discardDraft(): void { draft = null; },
    revalidate(): void { if (identity) void controller.revalidate(); },
  };
}
