// Keep CSRF in memory across in-app navigation. Full page loads require login.

import {
  AdminApi,
  ApiError,
  errorMessage,
  isUnauthorized,
  type AuditEvent,
  type ClaimView,
  type ForumCommentReview,
  type ForumPostDetail,
  type ForumPostSummary,
  type SnapshotContributor,
  type Whoami,
} from './api.js';
import { bindAccounts } from './accounts.js';
import { auditActor, auditName } from './audit.js';
import { AFFILIATES_PATH, AffiliateView } from './affiliates.js';
import { INDICATORS_PATH, IndicatorsView } from './indicators.js';
import { USAGE_PATH, UsageView } from './usage.js';
import { SOURCES_PATH, SourcesView } from './sources.js';
import { CRASHES_PATH, CrashView } from './crashes.js';
import { MODULES_PATH, ModulesView } from './modules.js';
import { AGENDA_PATH, AgendaView } from './agenda.js';
import { STATIONS_PATH, StationLookup } from './stations.js';
import { CompaniesView, PILOTS_PATH } from './companies.js';
import { MODERATION_PATH, ModerationView } from './moderation.js';
import { ClaimsView } from './claims.js';
import { COINS_PATH, CoinsView } from './coins.js';
import { DEFENSE_PATH, DefenseView } from './defense.js';
import { HELPDESK_PATH, HelpdeskView } from './helpdesk.js';
import { TEAM_PATH, TeamView } from './team.js';
import { SECURITY_PATH, SecurityView } from './security.js';
import { OVERVIEW_PATH, OverviewView } from './overview.js';
import { SUPPORT_PATH, SupportView } from './supportview.js';
import { clear as clearChildren, node as el, openPart, setAlert, text, when as formatDateTime } from './dom.js';
import { rowTitle, stateName } from './labels.js';
import {
  forumBodyError,
  forumExcerptError,
  forumLandingRouteError,
  forumTitleError,
  githubLoginError,
  isClaimState,
  isUuid,
  reasonError,
} from './validators.js';

const LOGOUT_REASON = 'admin logout via web panel';
const LOGIN_PATH = '/admin/login/';
const ACCOUNTS_PATH = '/admin/accounts/';
const CONTRIBUTORS_PATH = '/admin/contributors/';
const FORUM_PATH = '/admin/forum/';
const AUDIT_PATH = '/admin/audit/';
let selectedForumPost: ForumPostDetail | null = null;
let forumCursor = '';
let forumCommentsCursor = '';
let forumFilterStatus = 'all';
let forumFilterCategory = '';

// Arrow wrapper: the DOM fetch requires the window receiver.
const sameOriginFetch = (input: string, init?: RequestInit): Promise<Response> => fetch(input, init);

const api = new AdminApi(sameOriginFetch, () => {
  goLogin();
});

const supportView = new SupportView(api);
const usageView = new UsageView(api);
const sourcesView = new SourcesView(api);
const crashView = new CrashView(api);
const modulesView = new ModulesView(api);
const stationLookup = new StationLookup(api);
const companiesView = new CompaniesView(api, allows);
const moderationView = new ModerationView(api);
const claimsView = new ClaimsView(api, allows);
const coinsView = new CoinsView(api, allows);
const defenseView = new DefenseView(api);
const teamView = new TeamView(api);
const overviewView = new OverviewView(api, navigate, allows);
const indicatorsView = new IndicatorsView(api);
const affiliateView = new AffiliateView(api);
const agendaView = new AgendaView(api, allows);
const helpdeskView = new HelpdeskView(api);
const securityView = new SecurityView(api);
const clearAccounts = bindAccounts(api, () => access.owner);

// What the session may open. The server decides; the panel only hides what
// would be refused. "owner" is not a permission of any role.
let access: { owner: boolean; permissions: string[] } = { owner: false, permissions: [] };
const ROUTE_NEEDS: Record<string, string | string[]> = {
  [ACCOUNTS_PATH]: 'accounts.read',
  [CONTRIBUTORS_PATH]: 'contributors.read',
  [FORUM_PATH]: 'forum.read',
  [AGENDA_PATH]: 'forum.read',
  [MODERATION_PATH]: 'moderation.read',
  [HELPDESK_PATH]: 'helpdesk.read',
  [COINS_PATH]: ['coins.review', 'coins.manage'],
  [PILOTS_PATH]: 'companies.read',
  [SUPPORT_PATH]: 'companies.support',
  [AUDIT_PATH]: 'audit.read',
  [USAGE_PATH]: 'usage.read',
  [SOURCES_PATH]: 'sources.read',
  [CRASHES_PATH]: 'crashes.read',
  [MODULES_PATH]: 'owner',
  [TEAM_PATH]: 'owner',
  [INDICATORS_PATH]: 'owner',
  [DEFENSE_PATH]: 'owner',
  [AFFILIATES_PATH]: 'owner',
};
const SECTION_NEEDS: Record<string, string> = {
  'grant-section': 'accounts.benefits',
  'roles-section': 'accounts.badges',
  'name-section': 'accounts.names',
  'link-section': 'contributors.manage',
  'visibility-section': 'contributors.manage',
  'forum-create-section': 'forum.publish',
  'forum-comments-card': 'forum.comments',
  'claims-section': 'claims.read',
  'representations-section': 'claims.read',
  'coins-review-section': 'coins.review',
  'coins-account-section': 'coins.manage',
  'coins-program-section': 'coins.review',
  'account-all': 'owner',
};

function allows(permission: string | undefined): boolean {
  return permission === undefined || access.owner || access.permissions.includes(permission);
}

// A page with more than one need opens with any of them; its parts ask for theirs.
// The second factor has a page only while the server has the feature.
function opens(path: string): boolean {
  if (path === SECURITY_PATH && !securityView.available) return false;
  const needs = ROUTE_NEEDS[path];
  return Array.isArray(needs) ? needs.some(allows) : allows(needs);
}

const SIMPLE_VIEWS: Record<string, [view: string, load?: () => void]> = {
  [OVERVIEW_PATH]: ['view-overview', () => void overviewView.load()],
  [MODERATION_PATH]: ['view-moderation', () => moderationView.load()],
  [HELPDESK_PATH]: ['view-helpdesk', () => helpdeskView.load()],
  [COINS_PATH]: ['view-coins', () => coinsView.load()],
  [DEFENSE_PATH]: ['view-defense', () => defenseView.load()],
  [TEAM_PATH]: ['view-team', () => void teamView.load()],
  [STATIONS_PATH]: ['view-stations', () => claimsView.load()],
  [SUPPORT_PATH]: ['view-support'],
  [USAGE_PATH]: ['view-usage', () => void usageView.load()],
  [SOURCES_PATH]: ['view-sources', () => void sourcesView.load()],
  [CRASHES_PATH]: ['view-crashes', () => void crashView.load()],
  [MODULES_PATH]: ['view-modules', () => void modulesView.load()],
  [PILOTS_PATH]: ['view-pilots', () => companiesView.load()],
  [INDICATORS_PATH]: ['view-indicators', () => void indicatorsView.load()],
  [AFFILIATES_PATH]: ['view-affiliates', () => void affiliateView.load()],
  [AGENDA_PATH]: ['view-agenda', () => void agendaView.load()],
  [SECURITY_PATH]: ['view-security', () => void securityView.load()],
};

function navigate(path: string): void {
  window.history.pushState({}, '', path);
  route();
}

// The owner may change the roles of a person whose panel is open. Each page
// asks again, so the menu follows on the next click (B-BR-BO-52).
async function followRoles(): Promise<void> {
  try {
    const { owner, permissions } = await api.whoami();
    if (!api.hasSession() || permissions.join() === access.permissions.join()) return;
    access = { owner, permissions };
    route();
  } catch {
    // The page that opened says what failed.
  }
}

function goLogin(): void {
  api.clearSession();
  overviewView.signOut();
  securityView.signOut();
  access = { owner: false, permissions: [] };
  navigate(LOGIN_PATH);
}


function wireNav(): void {
  const nav = el<HTMLElement>('main-nav');
  nav.addEventListener('click', (event) => {
    const anchor = (event.target as HTMLElement).closest('a[data-route]');
    if (anchor === null) {
      return;
    }
    event.preventDefault();
    navigate(anchor.getAttribute('data-route') ?? OVERVIEW_PATH);
  });
}

function hideAllViews(): void {
  crashView.clear();
  for (const id of ['view-login', 'view-accounts', 'view-contributors', 'view-forum', 'view-audit', 'view-stations', 'view-support', 'view-usage', 'view-sources', 'view-crashes', 'view-modules', 'view-pilots', 'view-overview', 'view-moderation', 'view-coins', 'view-defense', 'view-team', 'view-indicators', 'view-affiliates', 'view-agenda', 'view-helpdesk', 'view-security']) {
    el<HTMLElement>(id).hidden = true;
  }
}

function showLogin(): void {
  hideAllViews();
  el<HTMLElement>('view-login').hidden = false;
  el<HTMLElement>('main-nav').hidden = true;
  el<HTMLButtonElement>('logout-button').hidden = true;
  selectedForumPost = null;
}

function showAuthed(viewId: string): void {
  hideAllViews();
  el<HTMLElement>(viewId).hidden = false;
  const nav = el<HTMLElement>('main-nav');
  nav.hidden = false;
  const path = window.location.pathname;
  for (const link of nav.querySelectorAll<HTMLElement>('a[data-route]')) {
    const target = link.getAttribute('data-route') ?? '';
    link.setAttribute('aria-current', target === path ? 'page' : 'false');
    link.hidden = !opens(target);
  }
  for (const [id, permission] of Object.entries(SECTION_NEEDS)) {
    const section = el<HTMLElement>(id);
    section.hidden = !allows(permission);
    // The search of the frame leaves out what this person may not use.
    section.setAttribute('data-denied', String(section.hidden));
  }
  el<HTMLButtonElement>('logout-button').hidden = false;
}

function route(): void {
  // The CSRF token never survives a full load, so the authed views are only
  // honest while this document holds a session. Showing a view also loads
  // its data: nothing else triggers the first fetch.
  stationLookup.leave();
  for (const view of [supportView, companiesView, moderationView, claimsView, coinsView, defenseView, teamView, overviewView, indicatorsView, affiliateView, agendaView, helpdeskView, securityView]) view.leave();
  clearAccounts();
  if (api.hasSession() && !opens(window.location.pathname)) {
    window.history.replaceState({}, '', OVERVIEW_PATH);
  }
  if (api.hasSession() && !access.owner) void followRoles();
  const path = window.location.pathname;
  const simple = api.hasSession() ? SIMPLE_VIEWS[path] : undefined;
  if (simple !== undefined) {
    showAuthed(simple[0]);
    simple[1]?.();
    return;
  }
  if (api.hasSession() && (path === ACCOUNTS_PATH || path === CONTRIBUTORS_PATH || path === FORUM_PATH || path === AUDIT_PATH)) {
    if (path === CONTRIBUTORS_PATH) {
      showAuthed('view-contributors');
      void refreshContributors();
    } else if (path === FORUM_PATH) {
      showAuthed('view-forum');
      forumCursor = '';
      forumCommentsCursor = '';
      void loadForumPosts(false);
      void loadForumComments(false);
      void loadForumSources();
    } else if (path === AUDIT_PATH) {
      showAuthed('view-audit');
      auditCursor = '';
      void loadAudit(false);
    } else {
      showAuthed('view-accounts');
    }
    return;
  }
  if (path !== LOGIN_PATH) {
    window.history.replaceState({}, '', LOGIN_PATH);
  }
  showLogin();
}

async function refreshContributors(): Promise<void> {
  const stateSelect = el<HTMLSelectElement>('claims-state');
  claimsState = isClaimState(stateSelect.value) ? stateSelect.value : '';
  claimsCursor = '';
  await loadSnapshot(false);
  await loadClaims(false);
}

function renderHeader({ fingerprint, expiresAt, name }: Whoami): void {
  el<HTMLElement>('session-fingerprint').textContent = name === '' ? 'Dono' : name;
  el<HTMLElement>('session-fingerprint').setAttribute('title', `Sessão ${fingerprint}`);
  const expiry = el<HTMLTimeElement>('session-expiry');
  expiry.dateTime = expiresAt;
  const time = Date.parse(expiresAt);
  expiry.textContent = Number.isNaN(time) ? '—' : new Date(time).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' });
}

function wireLogin(): void {
  const form = el<HTMLFormElement>('login-form');
  const keyInput = el<HTMLInputElement>('admin-key');
  const codeControl = el<HTMLElement>('login-code-control');
  const codeInput = el<HTMLInputElement>('login-code');
  // A double click would send one code twice.
  let signingIn = false;
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    if (signingIn) return;
    setAlert('login-error', '');
    const key = keyInput.value;
    if (key.trim() === '') {
      setAlert('login-error', 'Informe a chave de administração.');
      return;
    }
    signingIn = true;
    void (async () => {
      try {
        await api.login(key, codeInput.value.replace(/\s/g, ''));
      } catch (error) {
        signingIn = false;
        // Including 401: a wrong key stays on this form with its message.
        setAlert('login-error', errorMessage(error));
        // An enrolled person keeps the typed key and adds the code.
        const wantsCode = error instanceof ApiError && (error.code === 'admin.code-required' || error.code === 'admin.code-refused');
        codeControl.hidden = !wantsCode;
        codeInput.value = '';
        if (!wantsCode) keyInput.value = '';
        else codeInput.focus();
        return;
      }
      signingIn = false;
      keyInput.value = '';
      codeInput.value = '';
      codeControl.hidden = true;
      try {
        const session = await api.whoami();
        access = { owner: session.owner, permissions: session.permissions };
        renderHeader(session);
        await securityView.probe();
        agendaView.enter(session.fingerprint + session.name);
      } catch {
        return;
      }
      navigate(OVERVIEW_PATH);
    })();
  });
  wireInvitation(keyInput);
}

// An employee exchanges the invitation for a personal key, shown only here.
function wireInvitation(keyInput: HTMLInputElement): void {
  const invitation = el<HTMLInputElement>('invitation');
  const result = el<HTMLElement>('invitation-result');
  const key = el<HTMLInputElement>('personal-key');
  el<HTMLFormElement>('invitation-form').addEventListener('submit', (event) => {
    event.preventDefault();
    setAlert('invitation-error', '');
    void (async () => {
      try {
        const accepted = await api.acceptInvitation(invitation.value.trim());
        key.value = accepted.key;
        el<HTMLElement>('personal-key-name').textContent = accepted.name;
        result.hidden = false;
      } catch (error) {
        setAlert('invitation-error', error instanceof ApiError && error.status === 401 ? 'Convite inválido, usado ou vencido. Peça um novo ao dono.' : errorMessage(error));
      } finally {
        invitation.value = '';
      }
    })();
  });
  el<HTMLButtonElement>('personal-key-use').addEventListener('click', () => {
    keyInput.value = key.value;
    key.value = '';
    result.hidden = true;
    keyInput.focus();
  });
}

function wireLogout(): void {
  el<HTMLButtonElement>('logout-button').addEventListener('click', () => {
    void (async () => {
      try {
        await api.logout(LOGOUT_REASON);
      } catch {
        // Session already gone; still leave.
      }
      agendaView.reset();
      goLogin();
    })();
  });
}

function boot(): void {
  wireLogin();
  wireLogout();
  wireNav();
  wireContributors();
  wireAudit();
  wireForum();
  window.addEventListener('popstate', route);
  // The frame reads its functions from the page before any record is on it.
  document.dispatchEvent(new Event('portal:ready'));
  route();
}

function start(): void {
  boot();
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
  } else {
    start();
  }
}

let claimsCursor = '';
let claimsState = '';
let auditCursor = '';
// The filter the current audit cursor was issued for: the server seals the
// cursor to it, so "more" must not re-read edited, unapplied inputs.
let auditFilter = { action: '', target: '' };

// One list request at a time per paged list. A first-page load (filter or
// refresh) supersedes whatever is in flight; a "more" while busy is a
// duplicate and is ignored. The "more" button is disabled meanwhile.
interface PagedList {
  seq: number;
  busy: boolean;
}
const claimsPaging: PagedList = { seq: 0, busy: false };
const auditPaging: PagedList = { seq: 0, busy: false };
const forumPaging: PagedList = { seq: 0, busy: false };
const forumCommentsPaging: PagedList = { seq: 0, busy: false };

function beginPage(paging: PagedList, append: boolean, moreId: string): number | null {
  if (append && paging.busy) {
    return null;
  }
  paging.seq += 1;
  paging.busy = true;
  el<HTMLButtonElement>(moreId).disabled = true;
  return paging.seq;
}

function isCurrentPage(paging: PagedList, seq: number): boolean {
  return paging.seq === seq;
}

function endPage(paging: PagedList, seq: number, moreId: string): void {
  if (!isCurrentPage(paging, seq)) {
    return;
  }
  paging.busy = false;
  el<HTMLButtonElement>(moreId).disabled = false;
}

function renderSnapshotRow(item: SnapshotContributor): HTMLLIElement {
  const row = document.createElement('li');
  row.appendChild(text('strong', item.login));
  row.appendChild(text('p', item.linked_account_id ? `Vinculado à conta ${item.linked_account_id}` : 'Sem vínculo'));
  if (item.claim_id) {
    row.appendChild(text('p', `Pedido: ${stateName(item.claim_state ?? '')} · ${stateName(item.claim_proof_status ?? '')}`));
  }
  return row;
}

async function loadSnapshot(refresh: boolean): Promise<void> {
  setAlert('snapshot-error', '');
  try {
    const snapshot = await api.githubContributors(refresh);
    el<HTMLElement>('snapshot-repo').textContent = snapshot.repo;
    el<HTMLElement>('snapshot-fetched').textContent = formatDateTime(snapshot.fetched_at);
    el<HTMLElement>('snapshot-stale').hidden = !snapshot.stale;
    const list = el<HTMLUListElement>('snapshot-list');
    clearChildren(list);
    if (snapshot.contributors.length === 0) {
      const empty = document.createElement('li');
      empty.textContent = 'Nenhum contribuidor na lista.';
      list.appendChild(empty);
      return;
    }
    for (const item of snapshot.contributors) {
      list.appendChild(renderSnapshotRow(item));
    }
  } catch (error) {
    if (!isUnauthorized(error)) {
      setAlert('snapshot-error', errorMessage(error));
    }
  }
}

function renderClaimRow(claim: ClaimView): HTMLLIElement {
  const row = document.createElement('li');
  rowTitle(row, claim.github_login, claim.state);
  row.appendChild(text('p', stateName(claim.proof_status)));
  if (claim.state === 'PENDING') {
    for (const action of ['approve', 'reject'] as const) {
      const form = document.createElement('form');
      form.className = 'inline-form';
      const reasonInput = document.createElement('input');
      reasonInput.type = 'text';
      reasonInput.name = `${action}-reason`;
      reasonInput.placeholder = 'Motivo da decisão';
      reasonInput.setAttribute('aria-label', 'Motivo da decisão');
      form.appendChild(reasonInput);
      if (action === 'approve') {
        const overrideLabel = document.createElement('label');
        overrideLabel.className = 'checkbox';
        const overrideInput = document.createElement('input');
        overrideInput.type = 'checkbox';
        overrideInput.name = 'override';
        overrideLabel.appendChild(overrideInput);
        overrideLabel.appendChild(text('span', 'Aceitar sem prova ou fora da lista'));
        form.appendChild(overrideLabel);
      }
      const button = document.createElement('button');
      button.type = 'submit';
      button.textContent = action === 'approve' ? 'Aprovar' : 'Rejeitar';
      form.appendChild(button);
      form.addEventListener('submit', (event) => {
        event.preventDefault();
        const reason = reasonInput.value;
        const invalid = reasonError(reason);
        if (invalid !== null) {
          setAlert('claims-error', invalid);
          return;
        }
        const override = action === 'approve'
          && (form.querySelector('input[name="override"]') as HTMLInputElement | null)?.checked === true;
        if (!window.confirm(`${action === 'approve' ? 'Aprovar' : 'Rejeitar'} o vínculo de ${claim.github_login}?`)) {
          return;
        }
        void (async () => {
          try {
            if (action === 'approve') {
              await api.approveClaim(claim.claim_id, reason.trim(), override);
            } else {
              await api.rejectClaim(claim.claim_id, reason.trim());
            }
            setAlert('claims-error', '');
            await loadClaims(false);
          } catch (error) {
            if (!isUnauthorized(error)) {
              setAlert('claims-error', errorMessage(error));
            }
          }
        })();
      });
      row.appendChild(form);
    }
  }
  return row;
}

async function loadClaims(append: boolean): Promise<void> {
  const seq = beginPage(claimsPaging, append, 'claims-more');
  if (seq === null) {
    return;
  }
  setAlert('claims-error', '');
  try {
    const page = await api.listClaims(claimsState, append ? claimsCursor : '');
    if (!isCurrentPage(claimsPaging, seq)) {
      return;
    }
    const list = el<HTMLUListElement>('claims-list');
    if (!append) {
      clearChildren(list);
    }
    for (const claim of page.items) {
      list.appendChild(renderClaimRow(claim));
    }
    claimsCursor = page.next_cursor;
    el<HTMLButtonElement>('claims-more').hidden = page.next_cursor === '';
  } catch (error) {
    if (isCurrentPage(claimsPaging, seq) && !isUnauthorized(error)) {
      setAlert('claims-error', errorMessage(error));
    }
  } finally {
    endPage(claimsPaging, seq, 'claims-more');
  }
}

function wireContributors(): void {
  const snapshotForm = el<HTMLFormElement>('snapshot-form');
  snapshotForm.addEventListener('submit', (event) => {
    event.preventDefault();
    void loadSnapshot(true);
  });

  const filterForm = el<HTMLFormElement>('claims-filter-form');
  const stateSelect = el<HTMLSelectElement>('claims-state');
  filterForm.addEventListener('submit', (event) => {
    event.preventDefault();
    if (!isClaimState(stateSelect.value)) {
      setAlert('claims-error', 'Estado inválido.');
      return;
    }
    claimsState = stateSelect.value;
    claimsCursor = '';
    void loadClaims(false);
  });
  el<HTMLButtonElement>('claims-more').addEventListener('click', () => {
    void loadClaims(true);
  });

  const linkForm = el<HTMLFormElement>('link-form');
  linkForm.addEventListener('submit', (event) => {
    event.preventDefault();
    const accountInput = el<HTMLInputElement>('link-account');
    const loginInput = el<HTMLInputElement>('link-login');
    const reasonInput = el<HTMLTextAreaElement>('link-reason');
    const overrideInput = el<HTMLInputElement>('link-override');
    if (!isUuid(accountInput.value.trim())) {
      setAlert('link-error', 'ID da conta inválido.');
      return;
    }
    const loginInvalid = githubLoginError(loginInput.value);
    if (loginInvalid !== null) {
      setAlert('link-error', loginInvalid);
      return;
    }
    const reasonInvalid = reasonError(reasonInput.value);
    if (reasonInvalid !== null) {
      setAlert('link-error', reasonInvalid);
      return;
    }
    if (!window.confirm(`Vincular ${loginInput.value.trim()} à conta?`)) {
      return;
    }
    void (async () => {
      try {
        await api.linkGitHub(
          accountInput.value.trim(),
          loginInput.value.trim(),
          reasonInput.value.trim(),
          overrideInput.checked,
        );
        setAlert('link-error', '');
        reasonInput.value = '';
        await loadSnapshot(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('link-error', errorMessage(error));
        }
      }
    })();
  });

  const visibilityForm = el<HTMLFormElement>('visibility-form');
  const setVisibility = (hidden: boolean): void => {
    const accountInput = el<HTMLInputElement>('visibility-account');
    const reasonInput = el<HTMLTextAreaElement>('visibility-reason');
    if (!isUuid(accountInput.value.trim())) {
      setAlert('visibility-error', 'ID da conta inválido.');
      return;
    }
    const reasonInvalid = reasonError(reasonInput.value);
    if (reasonInvalid !== null) {
      setAlert('visibility-error', reasonInvalid);
      return;
    }
    if (!window.confirm(`${hidden ? 'Ocultar' : 'Exibir'} perfil da conta?`)) {
      return;
    }
    void (async () => {
      try {
        await api.setProfileHidden(accountInput.value.trim(), reasonInput.value.trim(), hidden);
        setAlert('visibility-error', '');
        reasonInput.value = '';
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('visibility-error', errorMessage(error));
        }
      }
    })();
  };
  visibilityForm.addEventListener('click', (event) => {
    const button = (event.target as HTMLElement).closest('button[name="visibility-action"]');
    if (button === null) {
      return;
    }
    event.preventDefault();
    setVisibility(button.getAttribute('value') === 'hide');
  });
}

function renderAuditRow(event: AuditEvent): HTMLLIElement {
  const row = document.createElement('li');
  const name = auditName(event.action);
  row.appendChild(text('strong', name));
  row.appendChild(text('span', `${auditActor(event)} · ${formatDateTime(event.at)} · alvo ${event.target_id}${name === event.action ? '' : ` · ${event.action}`}`));
  row.appendChild(text('p', event.reason));
  return row;
}

async function loadAudit(append: boolean): Promise<void> {
  const seq = beginPage(auditPaging, append, 'audit-more');
  if (seq === null) {
    return;
  }
  setAlert('audit-error', '');
  if (!append) {
    auditFilter = {
      action: el<HTMLInputElement>('audit-action').value.trim(),
      target: el<HTMLInputElement>('audit-target').value.trim(),
    };
  }
  try {
    const page = await api.listAudit(auditFilter.action, auditFilter.target, append ? auditCursor : '');
    if (!isCurrentPage(auditPaging, seq)) {
      return;
    }
    const list = el<HTMLUListElement>('audit-list');
    if (!append) {
      clearChildren(list);
    }
    for (const event of page.items) {
      list.appendChild(renderAuditRow(event));
    }
    auditCursor = page.next_cursor;
    el<HTMLButtonElement>('audit-more').hidden = page.next_cursor === '';
  } catch (error) {
    if (isCurrentPage(auditPaging, seq) && !isUnauthorized(error)) {
      setAlert('audit-error', errorMessage(error));
    }
  } finally {
    endPage(auditPaging, seq, 'audit-more');
  }
}

function wireAudit(): void {
  const filterForm = el<HTMLFormElement>('audit-filter-form');
  filterForm.addEventListener('submit', (event) => {
    event.preventDefault();
    auditCursor = '';
    void loadAudit(false);
  });
  el<HTMLButtonElement>('audit-more').addEventListener('click', () => {
    void loadAudit(true);
  });
}

// The names are the ones of the filter on the same page.
function categoryName(code: string): string {
  const option = el<HTMLSelectElement>('forum-filter-category').querySelector(`option[value="${code}"]`);
  return option?.textContent ?? code;
}

function renderForumPostRow(post: ForumPostSummary): HTMLElement {
  const row = document.createElement('li');
  row.className = 'admin-list-item forum-post-item';

  const header = document.createElement('div');
  header.className = 'forum-post-header';

  const title = document.createElement('strong');
  title.textContent = post.title;
  header.appendChild(title);

  const meta = document.createElement('span');
  meta.className = 'forum-post-meta';
  meta.textContent = ` · ${stateName(post.publication_state)} · ${stateName(post.visibility)} · ${categoryName(post.category)} · revisão ${post.revision} · ${formatDateTime(post.created_at)}`;
  header.appendChild(meta);

  row.appendChild(header);

  if (post.excerpt !== '') {
    const excerpt = document.createElement('p');
    excerpt.className = 'forum-post-excerpt';
    excerpt.textContent = post.excerpt;
    row.appendChild(excerpt);
  }

  const actions = document.createElement('div');
  actions.className = 'forum-post-actions';
  const viewBtn = document.createElement('button');
  viewBtn.type = 'button';
  viewBtn.className = 'admin-secondary';
  viewBtn.textContent = 'Ver / Editar';
  viewBtn.addEventListener('click', () => {
    void selectForumPost(post.id);
  });
  actions.appendChild(viewBtn);
  row.appendChild(actions);

  return row;
}

async function loadForumPosts(append: boolean): Promise<void> {
  const seq = beginPage(forumPaging, append, 'forum-more');
  if (seq === null) {
    return;
  }
  setAlert('forum-list-error', '');
  try {
    const page = await api.listForumPosts(
      forumFilterStatus,
      forumFilterCategory,
      append ? forumCursor : '',
      20,
    );
    if (!isCurrentPage(forumPaging, seq)) {
      return;
    }
    const list = el<HTMLUListElement>('forum-posts');
    if (!append) {
      clearChildren(list);
    }
    for (const post of page.items) {
      list.appendChild(renderForumPostRow(post));
    }
    forumCursor = page.next_cursor;
    el<HTMLButtonElement>('forum-more').hidden = page.next_cursor === '';
  } catch (error) {
    if (isCurrentPage(forumPaging, seq) && !isUnauthorized(error)) {
      setAlert('forum-list-error', errorMessage(error));
    }
  } finally {
    endPage(forumPaging, seq, 'forum-more');
  }
}

// Comment review queue rows: the text renders only through textContent and
// each decision carries the reviewed revision, so an edit made after the
// operator read it is refused with a conflict instead of being approved.
function renderForumCommentRow(comment: ForumCommentReview): HTMLLIElement {
  const row = document.createElement('li');
  row.className = 'admin-list-item forum-post-item';
  row.appendChild(text('strong', comment.public_alias === '' ? 'Autor sem apelido' : comment.public_alias));
  row.appendChild(text('span', ` · revisão ${comment.revision} · ${formatDateTime(comment.created_at)}`));
  const body = document.createElement('p');
  body.className = 'forum-post-excerpt';
  body.textContent = comment.body_text;
  row.appendChild(body);
  row.appendChild(text('span', `Post ${comment.post_id}${comment.parent_id ? ` · resposta a ${comment.parent_id}` : ''}`));

  for (const approve of [true, false]) {
    const form = document.createElement('form');
    form.className = 'inline-form';
    const reasonInput = document.createElement('input');
    reasonInput.type = 'text';
    reasonInput.name = approve ? 'approve-reason' : 'reject-reason';
    reasonInput.placeholder = 'Motivo da decisão (10+ caracteres)';
    reasonInput.setAttribute('aria-label', 'Motivo da decisão');
    form.appendChild(reasonInput);
    const button = document.createElement('button');
    button.type = 'submit';
    button.className = approve ? 'btn-dark' : 'admin-secondary';
    button.textContent = approve ? 'Aprovar' : 'Rejeitar';
    form.appendChild(button);
    form.addEventListener('submit', (event) => {
      event.preventDefault();
      const reason = reasonInput.value;
      const invalid = reasonError(reason);
      if (invalid !== null) {
        setAlert('forum-comments-error', invalid);
        return;
      }
      if (!window.confirm(`${approve ? 'Aprovar' : 'Rejeitar'} este comentário?`)) {
        return;
      }
      void (async () => {
        try {
          await api.reviewForumComment(comment.id, approve, comment.revision, reason.trim());
          setAlert('forum-comments-error', '');
          await loadForumComments(false);
        } catch (error) {
          if (!isUnauthorized(error)) {
            setAlert('forum-comments-error', errorMessage(error));
          }
        }
      })();
    });
    row.appendChild(form);
  }
  return row;
}

async function loadForumComments(append: boolean): Promise<void> {
  const seq = beginPage(forumCommentsPaging, append, 'forum-comments-more');
  if (seq === null) {
    return;
  }
  setAlert('forum-comments-error', '');
  try {
    const page = await api.listPendingForumComments(append ? forumCommentsCursor : '', 20);
    if (!isCurrentPage(forumCommentsPaging, seq)) {
      return;
    }
    const list = el<HTMLUListElement>('forum-comments');
    if (!append) {
      clearChildren(list);
    }
    for (const comment of page.items) {
      list.appendChild(renderForumCommentRow(comment));
    }
    if (!append && page.items.length === 0) {
      list.appendChild(text('li', 'Nenhum comentário aguardando revisão.'));
    }
    forumCommentsCursor = page.next_cursor;
    el<HTMLButtonElement>('forum-comments-more').hidden = page.next_cursor === '';
  } catch (error) {
    if (isCurrentPage(forumCommentsPaging, seq) && !isUnauthorized(error)) {
      setAlert('forum-comments-error', errorMessage(error));
    }
  } finally {
    endPage(forumCommentsPaging, seq, 'forum-comments-more');
  }
}

async function selectForumPost(postId: string): Promise<void> {
  setAlert('forum-list-error', '');
  setAlert('forum-detail-error', '');
  setAlert('forum-edit-error', '');
  try {
    const detail = await api.getForumPost(postId);
    selectedForumPost = detail;
    renderSelectedForumPost(detail);
    openPart('forum-detail-card');
  } catch (error) {
    if (!isUnauthorized(error)) {
      setAlert('forum-list-error', errorMessage(error));
    }
  }
}

function renderSelectedForumPost(detail: ForumPostDetail): void {
  el<HTMLElement>('forum-detail-card').hidden = false;
  el<HTMLElement>('forum-detail-id').textContent = detail.id;
  el<HTMLElement>('forum-detail-state').textContent = stateName(detail.publication_state);
  el<HTMLElement>('forum-detail-visibility').textContent = stateName(detail.visibility);
  el<HTMLElement>('forum-detail-revision').textContent = String(detail.revision);
  el<HTMLElement>('forum-detail-source').textContent = detail.source_name;
  const landingRoute = detail.landing_route;
  el<HTMLElement>('forum-detail-landing-route').textContent = landingRoute || '—';
  el<HTMLElement>('forum-detail-created').textContent = formatDateTime(detail.created_at);
  el<HTMLElement>('forum-detail-updated').textContent = formatDateTime(detail.updated_at);
  el<HTMLElement>('forum-detail-published').textContent = formatDateTime(detail.published_at);

  el<HTMLSelectElement>('forum-edit-category').value = detail.category;
  el<HTMLInputElement>('forum-edit-title-input').value = detail.title;
  el<HTMLTextAreaElement>('forum-edit-excerpt-input').value = detail.excerpt;
  el<HTMLTextAreaElement>('forum-edit-body-input').value = detail.body_text;
  el<HTMLInputElement>('forum-edit-landing-route-input').value = landingRoute;
  el<HTMLTextAreaElement>('forum-edit-reason').value = '';
  setAlert('forum-edit-error', '');

  const publishBtn = el<HTMLButtonElement>('forum-publish-btn');
  const publishReason = el<HTMLInputElement>('forum-publish-reason');
  if (detail.publication_state === 'PUBLISHED') {
    publishBtn.disabled = true;
    publishBtn.textContent = 'Já publicado';
    publishReason.disabled = true;
  } else {
    publishBtn.disabled = false;
    publishBtn.textContent = 'Publicar';
    publishReason.disabled = false;
  }
  publishReason.value = '';

  const rejectBtn = el<HTMLButtonElement>('forum-reject-btn');
  const rejectReason = el<HTMLInputElement>('forum-reject-reason');
  if (detail.publication_state === 'REJECTED') {
    rejectBtn.disabled = true;
    rejectBtn.textContent = 'Já rejeitado';
    rejectReason.disabled = true;
  } else if (detail.publication_state === 'PUBLISHED') {
    rejectBtn.disabled = true;
    rejectBtn.textContent = 'Rejeitar';
    rejectReason.disabled = true;
  } else {
    rejectBtn.disabled = false;
    rejectBtn.textContent = 'Rejeitar';
    rejectReason.disabled = false;
  }
  rejectReason.value = '';

  const visBtn = el<HTMLButtonElement>('forum-visibility-btn');
  const visReason = el<HTMLInputElement>('forum-visibility-reason');
  visReason.value = '';
  if (detail.visibility === 'HIDDEN') {
    visBtn.textContent = 'Exibir';
  } else {
    visBtn.textContent = 'Ocultar';
  }
}

function wireForum(): void {
  const filterForm = el<HTMLFormElement>('forum-filter-form');
  filterForm.addEventListener('submit', (event) => {
    event.preventDefault();
    forumFilterStatus = el<HTMLSelectElement>('forum-filter-status').value;
    forumFilterCategory = el<HTMLSelectElement>('forum-filter-category').value;
    forumCursor = '';
    void loadForumPosts(false);
  });

  el<HTMLButtonElement>('forum-comments-more').addEventListener('click', () => {
    void loadForumComments(true);
  });

  el<HTMLButtonElement>('forum-more').addEventListener('click', () => {
    void loadForumPosts(true);
  });

  el<HTMLFormElement>('forum-create-form').addEventListener('submit', (event) => {
    event.preventDefault();
    setAlert('forum-create-error', '');
    const category = el<HTMLSelectElement>('forum-create-category').value;
    const title = el<HTMLInputElement>('forum-create-title-input').value;
    const excerpt = el<HTMLTextAreaElement>('forum-create-excerpt-input').value;
    const bodyText = el<HTMLTextAreaElement>('forum-create-body-input').value;
    const landingRoute = el<HTMLInputElement>('forum-create-landing-route-input').value;
    const reason = el<HTMLTextAreaElement>('forum-create-reason').value;

    const tErr = forumTitleError(title);
    if (tErr !== null) {
      setAlert('forum-create-error', tErr);
      return;
    }
    const eErr = forumExcerptError(excerpt);
    if (eErr !== null) {
      setAlert('forum-create-error', eErr);
      return;
    }
    const bErr = forumBodyError(bodyText);
    if (bErr !== null) {
      setAlert('forum-create-error', bErr);
      return;
    }
    const lrErr = forumLandingRouteError(landingRoute);
    if (lrErr !== null) {
      setAlert('forum-create-error', lrErr);
      return;
    }
    const rErr = reasonError(reason);
    if (rErr !== null) {
      setAlert('forum-create-error', rErr);
      return;
    }

    void (async () => {
      try {
        const post = await api.createForumPost({
          category,
          title: title.trim(),
          excerpt: excerpt.trim(),
          bodyText: bodyText.trim(),
          landingRoute: landingRoute.trim(),
          reason: reason.trim(),
        });
        el<HTMLInputElement>('forum-create-title-input').value = '';
        el<HTMLTextAreaElement>('forum-create-excerpt-input').value = '';
        el<HTMLTextAreaElement>('forum-create-body-input').value = '';
        el<HTMLInputElement>('forum-create-landing-route-input').value = '';
        el<HTMLTextAreaElement>('forum-create-reason').value = '';
        setAlert('forum-create-error', '');
        selectedForumPost = post;
        renderSelectedForumPost(post);
        await loadForumPosts(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('forum-create-error', errorMessage(error));
        }
      }
    })();
  });

  el<HTMLFormElement>('forum-edit-form').addEventListener('submit', (event) => {
    event.preventDefault();
    if (selectedForumPost === null) return;
    setAlert('forum-edit-error', '');
    const category = el<HTMLSelectElement>('forum-edit-category').value;
    const title = el<HTMLInputElement>('forum-edit-title-input').value;
    const excerpt = el<HTMLTextAreaElement>('forum-edit-excerpt-input').value;
    const bodyText = el<HTMLTextAreaElement>('forum-edit-body-input').value;
    const landingRoute = el<HTMLInputElement>('forum-edit-landing-route-input').value;
    const reason = el<HTMLTextAreaElement>('forum-edit-reason').value;

    const tErr = forumTitleError(title);
    if (tErr !== null) {
      setAlert('forum-edit-error', tErr);
      return;
    }
    const eErr = forumExcerptError(excerpt);
    if (eErr !== null) {
      setAlert('forum-edit-error', eErr);
      return;
    }
    const bErr = forumBodyError(bodyText);
    if (bErr !== null) {
      setAlert('forum-edit-error', bErr);
      return;
    }
    const lrErr = forumLandingRouteError(landingRoute);
    if (lrErr !== null) {
      setAlert('forum-edit-error', lrErr);
      return;
    }
    const rErr = reasonError(reason);
    if (rErr !== null) {
      setAlert('forum-edit-error', rErr);
      return;
    }

    void (async () => {
      try {
        const updated = await api.editForumPost(selectedForumPost, {
          category,
          title: title.trim(),
          excerpt: excerpt.trim(),
          bodyText: bodyText.trim(),
          landingRoute: landingRoute.trim(),
          reason: reason.trim(),
        });
        selectedForumPost = updated;
        renderSelectedForumPost(updated);
        await loadForumPosts(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('forum-edit-error', errorMessage(error));
        }
      }
    })();
  });

  el<HTMLFormElement>('forum-publish-form').addEventListener('submit', (event) => {
    event.preventDefault();
    if (selectedForumPost === null) return;
    if (selectedForumPost.publication_state === 'PUBLISHED') return;
    setAlert('forum-detail-error', '');
    const reason = el<HTMLInputElement>('forum-publish-reason').value;
    const rErr = reasonError(reason);
    if (rErr !== null) {
      setAlert('forum-detail-error', rErr);
      return;
    }
    if (!window.confirm(`Publicar "${selectedForumPost.title}" no feed editorial?`)) {
      return;
    }
    void (async () => {
      try {
        const updated = await api.publishForumPost(
          selectedForumPost.id,
          selectedForumPost.revision,
          reason.trim(),
        );
        selectedForumPost = updated;
        renderSelectedForumPost(updated);
        await loadForumPosts(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('forum-detail-error', errorMessage(error));
        }
      }
    })();
  });

  el<HTMLFormElement>('forum-reject-form').addEventListener('submit', (event) => {
    event.preventDefault();
    if (selectedForumPost === null) return;
    if (selectedForumPost.publication_state === 'REJECTED' || selectedForumPost.publication_state === 'PUBLISHED') return;
    setAlert('forum-detail-error', '');
    const reason = el<HTMLInputElement>('forum-reject-reason').value;
    const rErr = reasonError(reason);
    if (rErr !== null) {
      setAlert('forum-detail-error', rErr);
      return;
    }
    if (!window.confirm(`Rejeitar "${selectedForumPost.title}"?`)) {
      return;
    }
    void (async () => {
      try {
        const updated = await api.rejectForumPost(
          selectedForumPost.id,
          selectedForumPost.revision,
          reason.trim(),
        );
        selectedForumPost = updated;
        renderSelectedForumPost(updated);
        await loadForumPosts(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('forum-detail-error', errorMessage(error));
        }
      }
    })();
  });

  el<HTMLFormElement>('forum-visibility-form').addEventListener('submit', (event) => {
    event.preventDefault();
    if (selectedForumPost === null) return;
    setAlert('forum-detail-error', '');
    const reason = el<HTMLInputElement>('forum-visibility-reason').value;
    const rErr = reasonError(reason);
    if (rErr !== null) {
      setAlert('forum-detail-error', rErr);
      return;
    }
    const hide = selectedForumPost.visibility !== 'HIDDEN';
    const actionLabel = hide ? 'Ocultar' : 'Exibir';
    if (!window.confirm(`${actionLabel} "${selectedForumPost.title}"?`)) {
      return;
    }
    void (async () => {
      try {
        const updated = await api.setForumPostVisibility(
          selectedForumPost.id,
          hide,
          selectedForumPost.revision,
          reason.trim(),
        );
        selectedForumPost = updated;
        renderSelectedForumPost(updated);
        await loadForumPosts(false);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('forum-detail-error', errorMessage(error));
        }
      }
    })();
  });
}

async function loadForumSources(): Promise<void> {
  setAlert('forum-sources-error', '');
  try {
    const sources = await api.listForumSources();
    const list = el<HTMLUListElement>('forum-sources-list');
    clearChildren(list);
    for (const src of sources) {
      const row = document.createElement('li');
      row.className = 'admin-list-item';

      const main = document.createElement('div');
      main.className = 'item-main';

      const title = document.createElement('strong');
      title.textContent = `${src.name} (${src.code})`;

      const meta = document.createElement('span');
      meta.className = 'item-meta';
      const statusBadge = src.rights_status === 'APPROVED' ? 'Direitos: Aprovados' : 'Direitos: Negados / Pendentes';
      const pubBadge = src.publication_enabled ? 'Publicação: Ativa' : 'Publicação: Bloqueada';
      const checkMetrics = src.checkpoint_last_status ? `Status: ${src.checkpoint_last_status} (${src.checkpoint_failures} falhas)` : 'Sem coletas';
      meta.textContent = `${statusBadge} • ${pubBadge} • ${checkMetrics}`;

      main.appendChild(title);
      main.appendChild(meta);
      row.appendChild(main);
      list.appendChild(row);
    }
  } catch (error) {
    if (!isUnauthorized(error)) {
      setAlert('forum-sources-error', errorMessage(error));
    }
  }
}
