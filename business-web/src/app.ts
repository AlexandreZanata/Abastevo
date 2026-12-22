import { CompanyApi, type SessionPort } from './api.js';
import { CompanyController, unavailableMemberships, type MembershipSource, type Phase, type State } from './controller.js';
import { CREATE, HOME, LOGIN, organizationPath, setupPath, route } from './model.js';
import { accountKey, keyProblem } from './forms.js';
import { mountOverview } from './overview.js';
import { CurrentMemberships, orgNotice, reachNotice, suspendedNotice } from './company.js';
import { EmployeeAccessApi } from './employees.js';
import { mountEmployeeAccess } from './panel.js';
import { mountRolePanel } from './rolepanel.js';
import { mountFleet } from './fleetpanel.js';
import { MissionBoardApi } from './missions.js';
import { mountMissionBoard } from './missionpanel.js';
import { mountTripReviews } from './tripreviewpanel.js';
import { mountOpenTrips } from './opentrippanel.js';
import { mountTripList } from './triplistpanel.js';
import { mountApprovals } from './approvalpanel.js';
import { mountHeldTrips } from './heldtrippanel.js';
import { mountHeldCosts } from './heldcostpanel.js';
import { mountExpenseReviewPanel } from './expensereviewpanel.js';
import { mountFuelReviews } from './fuelreviewpanel.js';
import { CheckPanelApi } from './checks.js';
import { mountMaintenance } from './maintenancepanel.js';
import { mountStructure } from './structurepanel.js';
import { mountLegal } from './legalpanel.js';
import { mountOwnership } from './ownershippanel.js';
import { mountTrackingPolicy } from './trackingpolicy.js';
import { mountPeople } from './peoplepanel.js';
import { mountVehicles } from './vehiclespanel.js';
import { mountSupport } from './supportpanel.js';
import { mountBudgets } from './budgetpanel.js';
import { mountConsumption } from './consumptionpanel.js';
import { mountSuppliers } from './supplierspanel.js';
import { mountDelegations } from './delegationspanel.js';
import { mountImports } from './importpanel.js';
import { mountHistory } from './historypanel.js';
import { mountReimbursements } from './reimbursementpanel.js';
import { mountAdvances } from './advancepanel.js';
import { mountPayables } from './payablepanel.js';
import { mountFindingLimits } from './findinglimitpanel.js';
import { mountApprovalLimits } from './approvallimitpanel.js';
import { mountExpenseCategories } from './expensecategorypanel.js';
import { mountPeriods } from './periodpanel.js';
import { mountConnections } from './connectionpanel.js';
import { mountInbox } from './noticepanel.js';
import { mountExportPanel } from './exportpanel.js';
import { mountTemplatePanel } from './templatepanel.js';
import { mountCheckPanel } from './checkpanel.js';
import { OrganizationSetupApi } from './setup.js';
import { mountOrganizationSetup } from './setuppanel.js';
import { OperationsApi } from './operations.js';
import { mountOperationsPanel } from './operationspanel.js';
import { IntelligenceApi } from './intelligence.js';
import { mountIntelligencePanel } from './intelligencepanel.js';
import { AgreementsApi } from './agreements.js';
import { mountAgreementsPanel } from './agreementspanel.js';
import { PlanOverviewApi } from './subscriptions.js';
import { mountPlanPanel } from './subscriptionpanel.js';
import { DataApi } from './data.js';
import { mountDataPanel } from './datapanel.js';
import { mountPriceWatches } from './pricewatchpanel.js';

const COPY: Partial<Record<Phase, [string, string]>> = {
  loading: ['Carregando seu espaço', 'Verificando seu acesso. Aguarde um instante.'],
  choose: ['Escolha sua empresa', 'Abra uma empresa para consultar os dados e as ações permitidas para sua conta.'],
  empty: ['Nenhuma empresa por aqui ainda', 'Solicite acesso ao piloto gratuito ou retome um cadastro para conferir a aprovação. Se recebeu um convite, aceite pelo aplicativo.'],
  ready: ['Visão geral da operação', 'Consulte a equipe, prepare a frota e acompanhe as missões da empresa.'],
  denied: ['Acesso não disponível', 'Não foi possível confirmar seu acesso a esta empresa. Volte ao início ou atualize seus acessos.'],
  unavailable: ['Suas empresas estão indisponíveis', 'Não foi possível carregar seus acessos agora. Tente novamente em instantes.'],
  'signing-out': ['Encerrando sua sessão', 'Aguarde um instante.'],
  'not-found': ['Página não encontrada', 'Use o início do painel para continuar.'],
  setup: ['Cadastro e configurações', 'Consulte os dados salvos e conclua a preparação da empresa.'],
};
// The workspace eyebrow names the current view; the setup panel has its own.
const EYEBROW: Partial<Record<Phase, string>> = {
  loading: 'VISÃO GERAL', choose: 'VISÃO GERAL', empty: 'VISÃO GERAL', ready: 'VISÃO GERAL', denied: 'ACESSO À EMPRESA',
  unavailable: 'SUAS EMPRESAS', 'signing-out': 'SESSÃO', 'not-found': 'ERRO 404',
};
const WARNING_PHASES: Phase[] = ['denied', 'unavailable', 'not-found'];
export function mountCompany(doc: Document, browser: Window, session: SessionPort = new CompanyApi((path, init) => browser.fetch(path, init)), source?: MembershipSource): CompanyController {
  const el = <T extends HTMLElement>(id: string): T => {
    const node = doc.getElementById(id);
    if (!node) throw new Error('Company shell is incomplete');
    return node as T;
  };
  const key = el<HTMLInputElement>('account-key');
  const form = el<HTMLFormElement>('login-form');
  // One line between the key and the button carries every refusal; only a
  // wrong key marks the field.
  function loginProblem(message: string, wrongKey: boolean): void {
    el('login-error').textContent = message;
    if (wrongKey) key.setAttribute('aria-invalid', 'true'); else key.removeAttribute('aria-invalid');
  }
  function visit(title:HTMLElement) {
    if (title.closest('[hidden]')) return;
    title.tabIndex = -1;
    title.focus({preventScroll:true});
    title.scrollIntoView({block:'start'});
  }
  function sections(ready:boolean) {
    const jumps = el('workspace-jumps');
    const picker = el<HTMLSelectElement>('workspace-destination');
    const go = el<HTMLButtonElement>('workspace-go');
    const back = el<HTMLButtonElement>('workspace-sections');
    const directory = el('section-directory'), results = el('section-results'), feedback = el('section-feedback');
    const search = el<HTMLInputElement>('section-search');
    search.value = ''; results.replaceChildren(); feedback.textContent = '';
    const placeholder = doc.createElement('option');
    placeholder.value = '';
    placeholder.textContent = 'Selecione uma seção';
    picker.replaceChildren(placeholder);
    go.disabled = true;
    const targets = new Map<string,HTMLElement>();
    const groups: Record<string,string[]> = {
      'Pessoas e frota': ['employees','people','roles','delegations','structure','fleet','vehicles','suppliers','imports','templates'],
      'Operação': ['approvals','missions','running','triplist','trips','heldtrips','fuels','expenses','heldcosts','checks','ops','gps','maintenance'],
      'Gestão e finanças': ['intel','consumption','history','findinglimits','approvallimits','categories','reimbursements','advances','payables','budgets','periods','exports','audit'],
      'Empresa': ['legal','ownership','notices','connections','support','subscription','data','pricewatches','agreements'],
    };
    if (ready) {
      for (const panel of doc.querySelectorAll<HTMLElement>('#workspace > section[aria-labelledby]:not([hidden])')) {
        const title = doc.getElementById(panel.getAttribute('aria-labelledby')!);
        if (title?.textContent && panel.contains(title)) targets.set(title.id,title);
      }
    }
    const pending = new Set(targets.keys());
    const addGroup = (label:string, ids:string[]) => {
      const group = doc.createElement('optgroup');
      group.label = label;
      for (const id of ids) {
        const title = targets.get(id);
        if (!title || !pending.delete(id)) continue;
        const option = doc.createElement('option');
        option.value = id;
        option.textContent = title.textContent;
        group.append(option);
      }
      if (group.children.length) picker.append(group);
    };
    for (const [label, keys] of Object.entries(groups)) addGroup(label,keys.map(key=>key+'-title'));
    addGroup('Outras seções',[...pending]);
    directory.hidden = jumps.hidden = back.hidden = targets.size === 0;
    picker.onchange = () => { go.disabled = !targets.has(picker.value); };
    function jump(id:string) {
      const title = targets.get(id);
      if (!title || title.closest('[hidden]')) return;
      picker.value = id; go.disabled = false;
      visit(title);
    }
    go.onclick = () => jump(picker.value);
    const normalize = (value:string) => value.trim().normalize('NFD').replace(/\p{M}/gu,'').toLowerCase();
    function filter() {
      const needle = normalize(search.value);
      results.replaceChildren();
      let count = 0;
      for (const group of picker.querySelectorAll('optgroup')) {
        const heading = doc.createElement('p');
        heading.textContent = group.label;
        for (const option of group.querySelectorAll('option')) {
          if (!normalize(option.text).includes(needle) || targets.get(option.value)?.closest('[hidden]')) continue;
          if (!heading.parentNode) results.append(heading);
          const item = doc.createElement('button');
          item.type = 'button'; item.textContent = option.text;
          item.setAttribute('aria-controls', option.value);
          item.onclick = () => jump(option.value);
          results.append(item); count++;
        }
      }
      feedback.textContent = !needle ? '' : count === 0 ? 'Nenhuma seção encontrada.' : count === 1 ? 'Uma seção encontrada.' : count+' seções encontradas.';
    }
    search.oninput = filter;
    search.onkeydown = event => {
      if (event.isComposing) return;
      if (event.key === 'Escape') { event.preventDefault(); search.value = ''; filter(); }
      if (event.key === 'Enter') { event.preventDefault(); results.querySelector('button')?.click(); }
    };
    if (ready) filter();
    back.onclick = () => { picker.focus({preventScroll:true}); jumps.scrollIntoView({block:'center'}); };
  }

  const select = el<HTMLSelectElement>('organization-select');
  const picker = el<HTMLFormElement>('organization-form');
  let target = route(browser.location.pathname, browser.location.search);
  let lastPhase: Phase | null = null;
  let expiryTimer = 0;
  const api = session instanceof CompanyApi ? session : null;
  const overview = api ? mountOverview(doc, api, message => controller.reset(message), id => { void missions?.inspect(id); }) : null;
  const panel = api ? mountEmployeeAccess(doc, browser, new EmployeeAccessApi(api), message => controller.reset(message)) : null;
  const roles = api ? mountRolePanel(doc, browser, api, message => controller.reset(message)) : null;
  const delegations = api ? mountDelegations(doc, browser, api, message => controller.reset(message)) : null;
  const fleet = api ? mountFleet(doc, browser, api, message => controller.reset(message), id => { void missions?.planFor(id); }) : null;
  const missions = api ? mountMissionBoard(doc, browser, new MissionBoardApi(api), message => controller.reset(message)) : null;
  const trips = api ? mountTripReviews(doc, browser, api, message => controller.reset(message), trip => { void ops?.showTrack(trip); }) : null;
  const running = api ? mountOpenTrips(doc, browser, api, message => controller.reset(message)) : null;
  const heldTrips = api ? mountHeldTrips(doc, browser, api, message => controller.reset(message)) : null;
  const openCost = (kind: 'FUELING' | 'EXPENSE', id: string): void => {
    visit(el(kind === 'FUELING' ? 'fuels-title' : 'expenses-title'));
    if (kind === 'FUELING') void fuels?.open(id); else void expenses?.review(id);
  };
  const fuels = api ? mountFuelReviews(doc, browser, api, message => controller.reset(message), openCost) : null;
  const expenses = api ? mountExpenseReviewPanel(doc, browser, api, message => controller.reset(message), openCost) : null;
  const heldCosts = api ? mountHeldCosts(doc, browser, api, message => controller.reset(message)) : null;
  const maintenance = api ? mountMaintenance(doc, browser, api, message => controller.reset(message)) : null;
  const structure = api ? mountStructure(doc, browser, api, message => controller.reset(message)) : null;
  const legal = api ? mountLegal(doc, browser, api, message => controller.reset(message)) : null;
  const ownership = api ? mountOwnership(doc, browser, api, message => controller.reset(message), () => { void controller.revalidate(target); }) : null;
  const gps = api ? mountTrackingPolicy(doc, browser, api, message => controller.reset(message)) : null;
  const people = api ? mountPeople(doc, browser, api, message => controller.reset(message)) : null;
  const vehicles = api ? mountVehicles(doc, browser, api, message => controller.reset(message)) : null;
  const support = api ? mountSupport(doc, browser, api, message => controller.reset(message)) : null;
  const consumption = api ? mountConsumption(doc, api, message => controller.reset(message)) : null;
  const suppliers = api ? mountSuppliers(doc, browser, api, message => controller.reset(message)) : null;
  const imports = api ? mountImports(doc, browser, api, message => controller.reset(message)) : null;
  const pastFuels = api ? mountHistory(doc, browser, api, message => controller.reset(message)) : null;
  const budgets = api ? mountBudgets(doc, browser, api, message => controller.reset(message)) : null;
  const reimbursed = api ? mountReimbursements(doc, browser, api, message => controller.reset(message)) : null;
  const advances = api ? mountAdvances(doc, browser, api, message => controller.reset(message)) : null;
  const payables = api ? mountPayables(doc, browser, api, message => controller.reset(message)) : null;
  const limits = api ? mountFindingLimits(doc, browser, api, message => controller.reset(message)) : null;
  const levels = api ? mountApprovalLimits(doc, browser, api, message => controller.reset(message)) : null;
  const categories = api ? mountExpenseCategories(doc, browser, api, message => controller.reset(message)) : null;
  const periods = api ? mountPeriods(doc, browser, api, message => controller.reset(message)) : null;
  const connectors = api ? mountConnections(doc, browser, api, message => controller.reset(message)) : null;
  const inbox = api ? mountInbox(doc, browser, api, message => controller.reset(message)) : null;
  const reports = api ? mountExportPanel(doc, browser, api, message => controller.reset(message)) : null;
  const templates = api ? mountTemplatePanel(doc, browser, api, message => controller.reset(message)) : null;
  const checks = api ? mountCheckPanel(doc, browser, new CheckPanelApi(api), message => controller.reset(message)) : null;
  const ops = api ? mountOperationsPanel(doc, browser, new OperationsApi(api), message => controller.reset(message)) : null;
  const intel = api ? mountIntelligencePanel(doc, browser, new IntelligenceApi(api), message => controller.reset(message)) : null;
  const agreements = api ? mountAgreementsPanel(doc, browser, new AgreementsApi(api), message => controller.reset(message)) : null;
  const billing = api ? mountPlanPanel(doc, new PlanOverviewApi(api), message => controller.reset(message)) : null;
  const watches = api ? mountPriceWatches(doc, browser, api, message => controller.reset(message)) : null;
  const data = api ? mountDataPanel(doc, browser, new DataApi(api), message => controller.reset(message)) : null;
  const triplist = api ? mountTripList(doc, api, message => controller.reset(message), {
    trip: id => { void trips?.open(id); }, fuel: id => { void fuels?.open(id); }, expense: id => { void expenses?.review(id); },
    held: () => { visit(el('heldtrips-title')); void heldTrips?.list(); },
  }) : null;
  // The inbox opens the queue in its own section, where the decision is made.
  const approvals = api ? mountApprovals(doc, api, message => controller.reset(message), (key, state) => {
    const open = {
      trips: () => trips?.list(false, false), fuels: () => fuels?.list(false, false), expenses: () => expenses?.switchTo(false, false), quotes: () => maintenance?.list('review'),
      heldtrips: () => heldTrips?.list(state || undefined), heldfuels: () => heldCosts?.list('FUELING', state || undefined), heldexpenses: () => heldCosts?.list('EXPENSE', state || undefined),
      heldreadings: () => fleet?.held.list(state || undefined),
    };
    const section = { trips: 'trips', fuels: 'fuels', expenses: 'expenses', quotes: 'maintenance', heldtrips: 'heldtrips', heldfuels: 'heldcosts', heldexpenses: 'heldcosts', heldreadings: 'held' }[key];
    visit(el(section + '-title'));
    void open[key]();
  }) : null;
  const panels = [approvals, triplist, panel, people, roles, delegations, structure, legal, ownership, gps, fleet, vehicles, suppliers, imports, missions, running, trips, heldTrips, fuels, expenses, heldCosts, templates, checks, ops, intel, consumption, pastFuels, limits, levels, categories, inbox, maintenance, periods, budgets, reimbursed, advances, payables, support, reports, connectors, agreements, billing, data, watches];
  const setup = api ? mountOrganizationSetup(doc, browser, new OrganizationSetupApi(api), message => controller.reset(message), id => {
    if (target.kind !== 'create' && target.kind !== 'setup') return;
    const path = setupPath(id);
    if (browser.location.pathname !== path) browser.history.replaceState({}, '', path);
    target = { kind: 'setup', id };
  }, id => navigate(organizationPath(id))) : null;
  const controller = new CompanyController(session, source ?? (api ? new CurrentMemberships(api) : unavailableMemberships), render);
  function scheduleExpiry(): void {
    browser.clearTimeout(expiryTimer);
    if (!session.authenticated) return;
    expiryTimer = browser.setTimeout(() => {
      // Successful business requests may have moved the idle deadline without
      // rendering the shell. Recheck it before clearing an active panel.
      if (session.authenticated && session.deadline > Date.now()) { scheduleExpiry(); return; }
      browser.history.replaceState({}, '', LOGIN);
      target = { kind: 'overview' };
      controller.reset('Sua sessão expirou. Entre novamente.');
    }, Math.max(0, session.deadline - Date.now()));
  }
  function render(state: State, unchanged = false): void {
    scheduleExpiry();
    // An unchanged tab-return recheck keeps focus, the pending choice and the
    // live region as they are; only the refreshed expiry deadline applies.
    if (unchanged) return;
    const pendingSetup = state.phase === 'ready' && state.selected?.state === 'PENDING_SETUP';
    const operational = state.phase === 'ready' && !pendingSetup;
    el('finish-setup').hidden = !pendingSetup;
    el<HTMLInputElement>('invitation-code').value = '';
    el('invitation-status').textContent = ''; el('invitation-broken').textContent = ''; el('invitation-card').hidden = true;
    for (const feature of panels) {
      if (operational) feature?.select(state.authority);
      else feature?.clear();
    }
    if (state.phase === 'setup' && state.setupAccountId && (target.kind === 'create' || target.kind === 'setup')) setup?.select(state.setupAccountId, target.kind === 'setup' ? target.id : undefined);
    else setup?.clear();
    const busy = state.phase === 'loading' || state.phase === 'signing-out';
    const guest = !session.authenticated && state.phase !== 'not-found' && state.phase !== 'signing-out';
    el('login-view').hidden = !guest;
    const register = target.kind === 'create';
    el('request-pilot').hidden = register || busy;
    el('login-title').textContent = register ? 'Solicite o piloto gratuito' : 'Entre no painel';
    el('login-instructions').textContent = register
      ? 'Entre com sua conta para solicitar a aprovação da empresa. Se ainda não tem conta, crie uma no aplicativo Abastevo.'
      : 'Entre com sua conta Abastevo para gerenciar sua empresa.';
    el('workspace').hidden = guest;
    el('workspace-nav').hidden = !session.authenticated;
    el('logout-button').hidden = !session.authenticated;
    el<HTMLButtonElement>('logout-button').disabled = state.phase === 'signing-out';
    form.setAttribute('aria-busy', String(busy));
    key.disabled = busy;
    // A typed key survives an outage or a wait; it goes once it worked or was refused.
    if (session.authenticated || controller.keyRefused) key.value = '';
    el<HTMLButtonElement>('login-button').disabled = busy;
    el('login-button').textContent = busy ? 'Entrando…' : 'Entrar no painel';
    loginProblem(state.message, controller.keyRefused);
    el('page-title').textContent = COPY[state.phase]?.[0] ?? 'Abastevo Empresas';
    el('page-description').textContent = COPY[state.phase]?.[1] ?? '';
    if (pendingSetup) {
      el('page-title').textContent = 'Finalize a configuração';
      el('page-description').textContent = 'Confira os dados da empresa e conclua as etapas pendentes para abrir a operação.';
    }
    el('workspace').setAttribute('aria-busy', String(busy));
    el('live-status').textContent = guest ? '' : el('page-title').textContent;
    el('selected-company').textContent = state.selected?.name ?? 'Seu ambiente empresarial';
    el('selected-company').hidden = state.selected === null;
    select.replaceChildren();
    const placeholder = doc.createElement('option');
    placeholder.value = ''; placeholder.textContent = 'Selecione uma empresa';
    select.appendChild(placeholder);
    for (const organization of state.organizations) {
      const option = doc.createElement('option');
      option.value = organization.id; option.textContent = organization.name + (organization.state === 'SUSPENDED' ? ' (suspensa)' :
        organization.state === 'ARCHIVED' ? ' (arquivada)' : organization.state === 'PENDING_SETUP' ? ' (configuração pendente)' : '');
      select.appendChild(option);
    }
    const choices = el('company-choices');
    choices.replaceChildren();
    if (state.phase === 'choose') {
      for (const organization of state.organizations.slice(0,6)) {
        const open = doc.createElement('button');
        open.type = 'button'; open.className = 'button-quiet';
        const label = doc.createElement('strong'), status = doc.createElement('span');
        label.textContent = organization.name;
        status.textContent = organization.state === 'PENDING_SETUP' ? 'Configuração pendente' :
          organization.state === 'SUSPENDED' ? 'Suspensa' : organization.state === 'ARCHIVED' ? 'Arquivada' : 'Abrir painel';
        open.append(label,status);
        open.onclick = () => { if (open.isConnected) navigate(organizationPath(organization.id)); };
        choices.append(open);
      }
      if (state.organizations.length > 6) {
        const hint = doc.createElement('p'); hint.textContent = 'Use o seletor para ver todas as empresas.';
        choices.append(hint);
      }
    }
    el('start-setup').hidden = state.phase !== 'empty';
    select.value = state.selected?.id ?? '';
    select.disabled = busy || state.organizations.length === 0;
    el<HTMLButtonElement>('organization-open').disabled = select.disabled;
    el('organization-help').textContent = state.organizations.length > 0 ? 'Seu acesso é confirmado a cada troca.' : 'Seus acessos aparecerão aqui.';
    const suspended = suspendedNotice(state.suspended ?? []);
    el('suspended-access').hidden = !suspended;
    el('suspended-access').textContent = suspended;
    el('retry-button').hidden = !['empty', 'denied', 'unavailable'].includes(state.phase);
    el('home-link').hidden = !['not-found', 'denied'].includes(state.phase);
    const mode = state.selected?.dataMode;
    for (const prefix of ['checks', 'expenses', 'fuels']) {
      for (const suffix of ['attachments-title', 'attachments', 'content-help']) el(prefix+'-'+suffix).hidden = mode === 'PILOT';
    }
    const guidance = mode === 'PILOT' ? 'Piloto gratuito. Use apenas identificadores internos para a equipe e a frota. Não envie documentos pessoais, dados sensíveis, fotos ou localização.' :
      mode === 'SYNTHETIC' ? 'Demonstração. Use apenas dados fictícios.' : '';
    const notice = state.selected ? [orgNotice(state.selected),reachNotice(state.authority),guidance].filter(Boolean).join(' ') : '';
    el('scope-note').hidden = !notice;
    el('scope-note').textContent = notice;
    el('workspace-state-card').classList.toggle('active-overview',state.phase === 'ready');
    if (operational) overview?.select(state.authority);
    else overview?.clear();
    sections(operational);
    el('workspace-state-card').hidden = state.phase === 'setup';
    const settingsLink = el<HTMLAnchorElement>('company-settings-link');
    settingsLink.hidden = state.selected === null;
    settingsLink.href = state.selected ? setupPath(state.selected.id) : HOME;
    el('overview-link').setAttribute('aria-current', target.kind === 'overview' || target.kind === 'organization' ? 'page' : 'false');
    el('create-company-link').setAttribute('aria-current', target.kind === 'create' || target.kind === 'setup' ? 'page' : 'false');
    const marker = el('state-marker');
    marker.textContent = state.phase === 'ready' ? 'Empresa selecionada' : busy ? 'Aguarde' : WARNING_PHASES.includes(state.phase) ? 'Atenção' : 'Seu acesso';
    marker.classList.toggle('state-marker-warning', WARNING_PHASES.includes(state.phase));
    marker.classList.toggle('state-marker-neutral', state.phase !== 'ready' && !WARNING_PHASES.includes(state.phase));
    const eyebrow = el('workspace-eyebrow');
    eyebrow.textContent = EYEBROW[state.phase] ?? '';
    eyebrow.hidden = eyebrow.textContent === '';
    if (!guest && !busy && lastPhase !== state.phase) el(state.phase === 'setup' ? 'setup-title' : 'page-title').focus({ preventScroll: true });
    // A refused sign-in returns focus to the field it disabled while busy.
    if (guest && lastPhase === 'loading' && state.message !== '') key.focus({ preventScroll: true });
    lastPhase = state.phase;
    if (session.authenticated && !busy && browser.location.pathname === LOGIN) {
      browser.history.replaceState({}, '', HOME); target = { kind: 'overview' };
    }
  }
  function navigate(path: string): void {
    browser.history.pushState({}, '', path);
    target = route(browser.location.pathname, browser.location.search);
    void controller.navigate(target);
  }
  form.addEventListener('submit', event => {
    event.preventDefault();
    if (el<HTMLButtonElement>('login-button').disabled) return;
    const problem = keyProblem(key.value);
    if (problem) { loginProblem(problem, true); key.focus(); return; }
    void controller.signIn(accountKey(key.value), target);
  });
  key.addEventListener('input', () => { loginProblem('', false); });
  // Choosing an option changes nothing until the user opens it (WCAG 3.2.2):
  // arrow keys on a closed select fire change on every step.
  picker.addEventListener('submit', event => {
    event.preventDefault();
    if (select.value !== '' && !select.disabled) navigate(organizationPath(select.value));
  });
  el('logout-button').addEventListener('click', () => {
    key.value = ''; target = { kind: 'overview' };
    setup?.discardDraft();
    browser.history.replaceState({}, '', LOGIN);
    void controller.signOut();
  });
  el('finish-setup').addEventListener('click', () => {
    const company = controller.state.selected;
    if (company?.state === 'PENDING_SETUP') navigate(setupPath(company.id));
  });
  el('start-setup').addEventListener('click', () => { if (controller.state.phase === 'empty') navigate(CREATE); });
  el('retry-button').addEventListener('click', () => { void controller.navigate(target); });
  el('create-company-link').addEventListener('click', event => { event.preventDefault(); navigate(CREATE); });
  el('company-settings-link').addEventListener('click', event => { event.preventDefault(); if (controller.state.selected) navigate(setupPath(controller.state.selected.id)); });
  for (const id of ['home-link', 'overview-link']) {
    el(id).addEventListener('click', event => { event.preventDefault(); navigate(HOME); });
  }
  browser.addEventListener('popstate', () => {
    target = route(browser.location.pathname, browser.location.search);
    void controller.navigate(target);
  });
  browser.addEventListener('pagehide', () => { key.value = ''; controller.reset(); });
  browser.addEventListener('pageshow', event => { if (event.persisted) { key.value = ''; controller.reset(); } });
  doc.addEventListener('visibilitychange', () => {
    if (doc.visibilityState === 'visible' && session.authenticated) { void controller.revalidate(target); setup?.revalidate(); }
  });
  render(controller.state);
  void controller.navigate(target);
  return controller;
}
