import { type AccessSource, type AccessState, type EmployeeProfile, EmployeeAccessController } from './employees.js';
import { type Authority, type InvitationGrant } from './model.js';
import { mountGuide } from './rolehelp.js';
import { ROLES } from './company.js';
import { reveal, showProblem } from './forms.js';
import { dateTime } from './format.js';

const STATES: Record<string, string> = { ACTIVE: 'Ativo', INACTIVE: 'Inativo', TERMINATED: 'Desligado', MERGED: 'Unificado', PENDING: 'Pendente', ACCEPTED: 'Aceito', EXPIRED: 'Expirado', REVOKED: 'Revogado', SUPERSEDED: 'Substituído por nova emissão', DECLINED: 'Recusado', WAITING: 'Aguardando confirmação', CONFIRMED: 'Confirmado', REJECTED: 'Recusado pelo responsável', ENDED: 'Encerrado' };
const ACCESS: Record<string, string> = { NONE: 'Sem acesso', INVITED: 'Convidado', ACTIVE: 'Ativo', SUSPENDED: 'Suspenso', UNKNOWN: 'Não confirmado' };
const CAUSES: Record<string, string> = { EXPIRED: 'O prazo de validade terminou.', REPLACED: 'Um novo código substituiu este convite.', MANAGER_REVOKED: 'O responsável revogou este convite.', TOO_MANY_ATTEMPTS: 'O limite de tentativas inválidas foi atingido.', CONTACT_CHANGED: 'Os contatos do funcionário foram alterados.', EMPLOYEE_UNAVAILABLE: 'O cadastro do funcionário não está disponível para acesso.', ISSUER_REDUCED: 'O acesso de quem emitiu o convite mudou.', RESERVATION_ENDED: 'O vínculo reservado para este convite foi encerrado.', ORGANIZATION_ARCHIVED: 'A empresa foi arquivada.', PERSON_ACCEPTED: 'A pessoa convidada aceitou o convite.', PERSON_DECLINED: 'A pessoa convidada recusou o convite.' };
export function mountEmployeeAccess(doc: Document, browser: Window, source: AccessSource, sessionLost?: (message: string) => void,
  visit?: (section: 'roles' | 'people', owner: Authority, id: string) => void): { select(authority?: Authority): void; clear(): void } {
  const el = <T extends HTMLElement>(id: string): T => { const element = doc.getElementById(id); if (!element) throw new Error('Employee panel is incomplete'); return element as T; };
  let identity = '';
  let previousDelivery = false;
  const scan = doc.createElement('figure'), canvas = doc.createElement('canvas');
  scan.id = 'delivery-scan'; scan.hidden = true;
  canvas.id = 'delivery-qr'; canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', 'QR Code do convite de uso único');
  const caption = doc.createElement('figcaption');
  caption.textContent = 'Peça à pessoa convidada que aponte a câmera do celular para o QR Code. Ela também pode usar o código ou o link abaixo.';
  scan.append(canvas, caption);
  el('delivery-title').after(scan);
  let lastEmployee = '';
  let issuing = false;
  const controller = new EmployeeAccessController(source, render, sessionLost);
  // The draft is cleared only after the server acknowledged the new employee.
  controller.created = () => { el<HTMLFormElement>('employee-create-form').reset(); };
  function element<K extends keyof HTMLElementTagNameMap>(tag: K, value: string): HTMLElementTagNameMap[K] { const node = doc.createElement(tag); node.textContent = value; return node; }
  function button(value: string, action: () => void): HTMLButtonElement { const node = element('button', value); node.type = 'button'; node.className = 'button-quiet'; node.addEventListener('click', action); return node; }
  const form = el<HTMLFormElement>('employee-filter-form'), grid = element('div', '');
  grid.className = 'field-grid'; form.className = ''; form.autocomplete = 'off';
  const stateField = element('div', '');
  stateField.append(form.querySelector('label')!, el('employee-state'));
  const search = element('input', ''); search.type = 'search'; search.id = 'employee-search'; search.maxLength = 200;
  function field(parent: HTMLElement, title: string, control: HTMLElement) {
    const wrapper = element('div', ''), label = element('label', title);
    label.htmlFor = control.id; wrapper.append(label, control); parent.append(wrapper); return wrapper;
  }
  function choice(id: string, options: Record<string, string>) {
    const select = element('select', ''); select.id = id;
    for (const [key, label] of Object.entries(options)) {
      const item = element('option', label); item.value = key; select.append(item);
    }
    return select;
  }
  field(grid, 'Nome, matrícula ou cargo', search); grid.append(stateField);
  const access = choice('employee-access-filter', { '': 'Todos', NONE: 'Sem acesso', INVITED: 'Convidado', ACTIVE: 'Acesso ativo', SUSPENDED: 'Suspenso' });
  field(grid, 'Acesso à empresa', access);
  const job = choice('employee-job-filter', { '': 'Todos os cargos' });
  const jobField = field(grid, 'Cargo', job), suggestions = element('datalist', ''); suggestions.id = 'employee-jobs';
  el('employee-job').setAttribute('list', suggestions.id); jobField.append(suggestions);
  const units = choice('employee-unit-filter', { '': 'Todas as unidades' });
  const unitField = field(grid, 'Unidade', units), home = choice('employee-home-unit', { '': 'Sem unidade' });
  const homeField = field(el('employee-job').parentElement!.parentElement!, 'Unidade de origem', home);
  const actions = element('div', ''); actions.className = 'state-actions';
  const loadUnits = button('Carregar unidades', () => { void controller.loadUnits(); }); loadUnits.id = 'employee-units';
  const jobs = button('Cargos da empresa', () => filter(true)); jobs.id = 'employee-load-jobs';
  const reset = button('Limpar filtros', () => { form.reset(); filter(); });
  actions.append(form.querySelector('button')!, reset, jobs, loadUnits);
  const summary = element('details', ''); summary.id = 'employee-job-summary';
  form.append(grid, actions, summary);
  const list = el('employee-list'); list.before(el('employee-create'));
  const shortcuts = element('div', ''); shortcuts.className = 'state-actions'; el('employee-fields').after(shortcuts);
  const guide = mountGuide(doc, el('invitation-issue-form'), 'invitation');
  const extras = element('div', '');
  const more = button('Incluir outro papel', () => {
    const select = el<HTMLSelectElement>('invitation-role').cloneNode(true) as HTMLSelectElement;
    select.removeAttribute('id'); select.value = ''; select.required = true; select.setAttribute('aria-label', 'Papel adicional e alcance');
    const row = element('div', ''); row.className = 'inline-form';
    row.append(select, button('Remover papel', () => { row.remove(); more.hidden = false; more.focus(); }));
    extras.append(row); select.focus(); more.hidden = extras.childElementCount >= 9;
  });
  more.id = 'invitation-add'; el('invitation-issue').before(extras, more);
  function filter(includeJobs = false) {
    const title = controller.state.jobs?.[Number(job.value) - 1]?.title;
    void controller.list(el<HTMLSelectElement>('employee-state').value, '', {
      ...(search.value.trim() && { search: search.value.trim() }), ...(access.value && { access_state: access.value }),
      ...(units.value && { home_unit_id: units.value }), ...(title === '' ? { without_job: true } : title ? { job_title: title } : {}),
    }, includeJobs);
  }
  let shownJobs: AccessState['jobs'], shownUnits: AccessState['units'] | undefined;
  function directories(state: AccessState) {
    if (!state.authority) { form.reset(); el<HTMLFormElement>('employee-create-form').reset(); }
    if (shownUnits !== state.units) {
      shownUnits = state.units;
      for (const select of [home, units]) {
        const value = select.value;
        select.length = 1;
        for (const v of state.units) { const o = element('option', v.name); o.value = v.id; select.append(o); }
        select.value = state.units.some(u => u.id === value) ? value : '';
      }
    }
    loadUnits.hidden = !state.authority?.permissions?.includes('org.structure.manage') || !!state.units.length && !state.unitCursor;
    loadUnits.textContent = state.unitCursor ? 'Mais unidades' : 'Carregar unidades';
    homeField.hidden = unitField.hidden = !state.units.length;
    if (state.jobs === shownJobs && state.jobs !== undefined) return;
    shownJobs = state.jobs;
    summary.replaceChildren(); suggestions.replaceChildren(); job.length = 1;
    summary.hidden = jobField.hidden = !state.jobs;
    if (!state.jobs) return;
    summary.open = true;
    const choices = element('div', ''); choices.className = 'state-actions';
    summary.append(element('summary', 'Cargos dos funcionários ativos'), element('p', 'Toda a empresa · O cargo descreve a função. O acesso é definido pelos papéis e seus alcances.'), choices);
    if (!state.jobs.length) summary.append(element('p', 'Ainda não há funcionários ativos.'));
    if (state.partial) summary.append(element('p', 'Mostrando os 100 primeiros cargos. Use a busca para localizar outros.'));
    for (const [index, group] of state.jobs.entries()) {
      const label = group.title || 'Sem cargo', o = element('option', label);
      o.value = String(index + 1); job.append(o);
      if (group.title) suggestions.append(element('option', group.title));
      if (group.title === state.query.job_title || !group.title && state.query.without_job) job.value = o.value;
      choices.append(button(label + ' · ' + group.employees, () => {
        form.reset(); job.value = o.value; el<HTMLSelectElement>('employee-state').value = 'ACTIVE'; filter();
      }));
    }
  }
  const pilot = () => controller.state.authority?.organization.dataMode === 'PILOT';
  function profile(): EmployeeProfile { return { display_name: el<HTMLInputElement>('employee-name').value.trim(), registration_number: el<HTMLInputElement>('employee-registration').value.trim(), work_email: pilot() ? '' : el<HTMLInputElement>('employee-email').value.trim(), work_phone: pilot() ? '' : el<HTMLInputElement>('employee-phone').value.trim(), job_title: el<HTMLInputElement>('employee-job').value.trim(), home_unit_id: home.value }; }
  function employeeLabel(v: { displayName: string; registrationNumber: string; state: string; accessState: string }): string { return `${v.displayName || 'Cadastro sem perfil'} · Matrícula: ${v.registrationNumber || 'não informada'} · Cadastro: ${STATES[v.state] ?? v.state} · Acesso: ${ACCESS[v.accessState] ?? 'Não confirmado'}`; }
  function render(state: AccessState): void {
    const root = el('employee-access');
    directories(state); guide(state.authority?.roleGuide);
    const limited = state.authority?.organization.dataMode === 'PILOT';
    for (const id of ['employee-email','employee-phone']) {
      const input = el<HTMLInputElement>(id);
      input.parentElement!.hidden = limited;
      if (limited) input.value = '';
    }
    doc.querySelector('label[for="employee-name"]')!.textContent = limited ? 'Identificador interno do funcionário' : 'Nome do funcionário';
    root.hidden = state.phase === 'closed';
    const busy = state.phase === 'loading';
    root.setAttribute('aria-busy', String(busy));
    el('employee-status').textContent = busy ? 'Consultando o servidor…' : state.message;
    el('employee-retry').hidden = state.phase !== 'failed' || !controller.retryable;
    const manage = state.authority?.permissions?.includes('idn.employee.manage') === true;
    el('employee-create').hidden = !manage;
    el('employee-filter-form').hidden = state.authority === null;
    const list = el('employee-list'); list.replaceChildren();
    if (!state.employees.length && state.authority && state.phase !== 'failed') list.append(element('li', busy ? 'Carregando funcionários…' :
      state.filter || Object.keys(state.query).length ? 'Nenhum funcionário encontrado. Tente limpar os filtros.' : 'Nenhum funcionário nesta página. Você pode adicionar um cadastro, se tiver permissão.'));
    for (const employee of state.employees) {
      const item = element('li', ''), name = employee.displayName || 'Cadastro sem perfil';
      const label = element('div', ''), open = button('Abrir', () => { void controller.openEmployee(employee.id); });
      open.setAttribute('aria-label', 'Abrir ' + (employee.displayName || 'cadastro'));
      label.append(element('strong', name), element('p', [employee.jobTitle || 'Sem cargo', employee.registrationNumber, state.units.find(u => u.id === employee.homeUnitId)?.name].filter(Boolean).join(' · ')));
      const status = element('span', 'Cadastro: ' + STATES[employee.state] + ' · Acesso: ' + ACCESS[employee.accessState]);
      status.className = 'portal-chip'; item.append(label, status, open); list.append(item);
    }
    el('employees-next').hidden = state.nextCursor === '';
    el<HTMLSelectElement>('employee-state').value = state.filter;
    const duplicates = el('employee-duplicates'); duplicates.replaceChildren();
    for (const v of state.duplicates) duplicates.append(element('li', limited ? employeeLabel(v) : `${employeeLabel(v)} · E-mail: ${v.workEmail || 'não informado'} · Telefone: ${v.workPhone || 'não informado'}`));
    el('employee-duplicate-confirm').closest('label')?.toggleAttribute('hidden', state.duplicates.length === 0);
    const detail = state.employee; el('employee-detail').hidden = detail === null;
    const fields = el('employee-fields'); fields.replaceChildren();
    shortcuts.replaceChildren();
    if (!detail || detail.id !== lastEmployee) {
      el('employee-detail-name').textContent = ''; extras.replaceChildren(); more.hidden = false;
      el<HTMLSelectElement>('invitation-role').value = ''; showProblem(el('invitation-role'), '');
      if (!detail) lastEmployee = '';
    }
    if (detail) {
      const owner = state.authority;
      if (visit && owner) {
        if (manage) shortcuts.append(button('Editar cadastro', () => visit('people', owner, detail.id)));
        if (owner.permissions?.includes('idn.membership.manage') && ['ACTIVE','SUSPENDED'].includes(detail.accessState)) {
          shortcuts.append(button('Papéis e vínculo', () => visit('roles', owner, detail.id)));
        }
      }
      el('employee-detail-name').textContent = detail.displayName || 'Cadastro sem perfil';
      // Feminine field names take the feminine "not informed" copy.
      for (const [name, value, missing] of [['Situação do cadastro', STATES[detail.state] ?? detail.state, 'Não informada'], ['Situação do acesso', ACCESS[detail.accessState] ?? 'Não confirmado', 'Não informada'], ['Matrícula', detail.registrationNumber, 'Não informada'], ['Cargo', detail.jobTitle, 'Não informado'], ['E-mail profissional', detail.workEmail, 'Não informado'], ['Telefone profissional', detail.workPhone, 'Não informado'], ['Unidade', detail.homeUnitId ? 'Unidade vinculada' : '', 'Não informada']]) {
        if (limited && (name === 'E-mail profissional' || name === 'Telefone profissional')) continue;
        fields.append(element('dt', name), element('dd', value || missing));
      }
      if (detail.id !== lastEmployee && !busy) { el('employee-detail-name').focus(); lastEmployee = detail.id; }
    }
    const canInvite = state.authority?.permissions?.includes('idn.invitation.manage') === true;
    el('invitation-section').hidden = !canInvite || detail === null;
    el('invitation-validity').textContent = `Validade definida pela empresa: ${state.authority?.invitationValidityDays ?? 0} dias. A validade exata é confirmada na emissão.`;
    const role = el<HTMLSelectElement>('invitation-role'), chosen = role.value; role.replaceChildren();
    role.append(element('option', 'Selecione um papel e alcance')); role.options[0].value = '';
    for (const [key, description] of Object.entries(ROLES)) for (const scope of ['ORG', 'SELF']) {
      if (key === 'OWNER' && scope === 'SELF') continue;
      const option = element('option', `${description} · ${scope === 'ORG' ? 'Empresa' : 'Próprios registros'}`);
      option.value = `${key}:${scope}`;
      option.disabled = !state.authority?.invitationGrants?.some(g => g.role === key && g.scope === scope);
      if (option.disabled) option.textContent += ' (sem permissão para conceder)';
      role.append(option);
    }
    role.value = chosen;
    const invitations = el('invitation-list'); invitations.replaceChildren();
    if (state.invitations.length === 0) invitations.append(element('li', 'Nenhum convite para este funcionário nesta página.'));
    for (const invitation of state.invitations) {
      const item = element('li', '');
      const grantCopy = invitation.grants.map(g => `${ROLES[g.role] ?? g.role} (${g.scope === 'ORG' ? 'Empresa' : 'Próprios registros'})`).join('; ');
      item.append(element('p', `${STATES[invitation.state] ?? invitation.state} · Expira em ${dateTime(invitation.expiresAt)} · Tentativas inválidas: ${invitation.failedAttempts}`), element('p', grantCopy), element('p', invitation.issuerMembershipId === state.authority?.organization.membershipId ? 'Emitido por você' : 'Outro responsável da empresa'));
      if (invitation.cause) item.append(element('p', CAUSES[invitation.cause] ?? 'Estado atualizado pelo servidor.'));
      if (invitation.state === 'PENDING') item.append(button('Reemitir convite', () => { if (browser.confirm('Emitir um novo código? O código anterior deixará de funcionar.')) void controller.invitationAction(invitation.id, 'resend'); }));
      if (invitation.state === 'PENDING') item.append(button('Revogar convite', () => { if (browser.confirm('Revogar este convite? Ele deixará de funcionar.')) void controller.invitationAction(invitation.id, 'revoke'); }));
      if (invitation.state === 'ACCEPTED') item.append(button('Consultar aceite', () => { void controller.readAdmission(invitation.id); }));
      invitations.append(item);
    }
    el('invitations-next').hidden = state.invitationCursor === '';
    const admission = state.admission; el('invitation-admission').hidden = admission === null;
    el('admission-description').textContent = admission ? `${STATES[admission.state] ?? admission.state} · Conta: ${admission.accountAlias} · Prazo: ${admission.deadline ? dateTime(admission.deadline) : 'não se aplica'}. ${admission.state === 'WAITING' ? 'Confirme somente se esta for a pessoa convidada.' : 'Esta situação foi confirmada pelo servidor.'}` : '';
    el('admission-confirm').hidden = admission?.state !== 'WAITING'; el('admission-reject').hidden = admission?.state !== 'WAITING';
    const delivery = state.delivery;
    el('invitation-delivery').hidden = delivery === null;
    el<HTMLInputElement>('delivery-code').value = delivery?.code ?? ''; el<HTMLInputElement>('delivery-link').value = delivery?.link ?? '';
    // Clear the backing store as well as hiding it on close and company
    // changes. No URL, storage, image endpoint or third party sees the QR.
    canvas.width = canvas.height = 0;
    scan.hidden = true;
    if (delivery?.qrModules) {
      const context = canvas.getContext('2d'), bits = delivery.qrModules, side = Math.sqrt(bits.length);
      if (context) {
        canvas.width = canvas.height = side * 6;
        context.fillStyle = '#fff';
        context.fillRect(0, 0, canvas.width, canvas.height);
        context.fillStyle = '#000';
        for (let i = 0; i < bits.length; i++) {
          if (bits[i] === '1') context.fillRect((i % side) * 6, Math.floor(i / side) * 6, 6, 6);
        }
        scan.hidden = false;
      }
    }
    if (!delivery) el('delivery-status').textContent = '';
    if (delivery && !previousDelivery) el('delivery-title').focus({ preventScroll: true });
    previousDelivery = delivery !== null;
    for (const control of root.querySelectorAll<HTMLButtonElement | HTMLInputElement | HTMLSelectElement>('button,input,select')) control.disabled = busy || state.authority === null;
    el<HTMLButtonElement>('invitation-issue').disabled ||= !canInvite || state.authority?.invitationGrants?.length === 0 || detail?.state !== 'ACTIVE' || detail?.profileRevision === 0;
    el<HTMLButtonElement>('employee-save').disabled ||= !manage;
    // The status opens the panel, far from the invitation form.
    if (issuing && !busy) { issuing = false; if (state.phase !== 'ready') el('employee-status').scrollIntoView({ block: 'center' }); }
  }
  el('employee-filter-form').addEventListener('submit', event => { event.preventDefault(); filter(); });
  el('employees-refresh').addEventListener('click', () => { void controller.list(); });
  el('employees-next').addEventListener('click', () => { void controller.list(controller.state.filter, controller.state.nextCursor); });
  el('invitations-next').addEventListener('click', () => { void controller.invitationPage(controller.state.invitationCursor); });
  el('employee-retry').addEventListener('click', () => { void controller.retry(); });
  el('employee-create-form').addEventListener('submit', event => { event.preventDefault(); if (el<HTMLFormElement>('employee-create-form').reportValidity()) { el<HTMLInputElement>('employee-duplicate-confirm').checked = false; void controller.review(profile()); } });
  el('employee-save').addEventListener('click', () => { if (el<HTMLFormElement>('employee-create-form').reportValidity()) void controller.create(profile(), el<HTMLInputElement>('employee-duplicate-confirm').checked); });
  el('invitation-issue-form').addEventListener('submit', event => {
    event.preventDefault(); const [role, scope] = el<HTMLSelectElement>('invitation-role').value.split(':');
    if (scope !== 'ORG' && scope !== 'SELF') { showProblem(el('invitation-role'), 'Escolha o papel e o alcance do convite.'); reveal(el('invitation-role')); return; }
    const grants: InvitationGrant[] = [{ role, scope }];
    for (const field of extras.querySelectorAll('select')) {
      const [extra, reach] = field.value.split(':');
      if ((reach !== 'SELF' && reach !== 'ORG') || grants.some(g => g.role === extra && g.scope === reach)) {
        showProblem(el('invitation-role'), 'Escolha papéis e alcances diferentes ou remova a opção repetida.'); field.focus(); return;
      }
      grants.push({ role: extra, scope: reach });
    }
    issuing = true;
    void controller.issue(grants);
  });
  el('invitation-role').addEventListener('change', () => { showProblem(el('invitation-role'), ''); });
  el('admission-confirm').addEventListener('click', () => { if (browser.confirm('Confirmar o acesso desta conta à empresa com os papéis oferecidos?')) void controller.admissionAction('confirm'); });
  el('admission-reject').addEventListener('click', () => { if (browser.confirm('Recusar o aceite desta conta?')) void controller.admissionAction('reject'); });
  el('delivery-close').addEventListener('click', () => { controller.closeDelivery(); el('invitations-title').focus({ preventScroll: true }); });
  el('delivery-print').addEventListener('click', () => { if (controller.state.delivery) browser.print(); });
  for (const [buttonId, fieldId] of [['delivery-copy-code', 'delivery-code'], ['delivery-copy-link', 'delivery-link']]) el(buttonId).addEventListener('click', () => {
    const delivery = controller.state.delivery;
    if (!delivery) return;
    const value = el<HTMLInputElement>(fieldId).value;
    if (!browser.navigator.clipboard) { el('delivery-status').textContent = 'Selecione o campo e copie o convite manualmente.'; el<HTMLInputElement>(fieldId).select(); return; }
    void browser.navigator.clipboard?.writeText(value).then(() => { if (controller.state.delivery === delivery) el('delivery-status').textContent = 'Copiado. Entregue somente à pessoa convidada.'; }).catch(() => { if (controller.state.delivery === delivery) { el('delivery-status').textContent = 'Selecione o campo e copie o convite manualmente.'; el<HTMLInputElement>(fieldId).select(); } });
  });
  function clear(): void {
    identity = ''; lastEmployee = ''; controller.clear();
    el<HTMLFormElement>('employee-create-form').reset(); el<HTMLSelectElement>('invitation-role').value = ''; showProblem(el('invitation-role'), '');
  }
  return {
    clear,
    select(authority?: Authority): void {
      if (!authority?.permissions?.includes('idn.employee.read')) { clear(); return; }
      const next = JSON.stringify(authority);
      if (identity === next) return;
      clear(); identity = next; void controller.open(authority);
    },
  };
}
