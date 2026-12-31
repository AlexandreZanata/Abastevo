// Keep CSRF in memory across in-app navigation. Full page loads require login.

import { AdminApi } from './api.js';
import { ACCOUNTS_PATH, bindAccounts } from './accounts.js';
import { AUDIT_PATH, AuditView } from './auditview.js';
import { CONTRIBUTORS_PATH, ContributorsView } from './contributors.js';
import { FORUM_PATH, ForumView } from './forum.js';
import { AFFILIATES_PATH, AffiliateView } from './affiliates.js';
import { INDICATORS_PATH, IndicatorsView } from './indicators.js';
import { USAGE_PATH, UsageView } from './usage.js';
import { SOURCES_PATH, SourcesView } from './sources.js';
import { MODULES_PATH, ModulesView } from './modules.js';
import { CRASHES_PATH, CrashView } from './crashes.js';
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
import { LOGIN_PATH, Session } from './session.js';
import { add, node as el } from './dom.js';

// Arrow wrapper: the DOM fetch requires the window receiver.
const sameOriginFetch = (input: string, init?: RequestInit): Promise<Response> => fetch(input, init);

const api = new AdminApi(sameOriginFetch, () => session.expire(), () => session.used());

const supportView = new SupportView(api);
const usageView = new UsageView(api);
const sourcesView = new SourcesView(api);
const modulesView = new ModulesView(api);
const crashView = new CrashView(api);
const stationLookup = new StationLookup(api);
const companiesView = new CompaniesView(api, allows);
const moderationView = new ModerationView(api);
const claimsView = new ClaimsView(api, allows);
const coinsView = new CoinsView(api, allows);
const defenseView = new DefenseView(api);
const teamView = new TeamView(api, (message) => session.close(message));
const overviewView = new OverviewView(api, navigate, allows, opens);
const indicatorsView = new IndicatorsView(api);
const affiliateView = new AffiliateView(api);
const agendaView = new AgendaView(api, allows);
const helpdeskView = new HelpdeskView(api);
const securityView = new SecurityView(api);
const contributorsView = new ContributorsView(api, allows);
const forumView = new ForumView(api, allows);
const auditView = new AuditView(api);
const accounts = bindAccounts(api, allows);

// Every page drops its records when it is left.
const pages = [stationLookup, supportView, companiesView, moderationView, claimsView, coinsView, defenseView, teamView, overviewView, indicatorsView, affiliateView,
  agendaView, helpdeskView, securityView, forumView, contributorsView, auditView, usageView, sourcesView, modulesView, accounts];
// What was typed, chosen, open or on its way on these waits for the same person,
// never for another (B-BR-BO-113).
const keepers = [stationLookup, companiesView, moderationView, claimsView, coinsView, defenseView, teamView, indicatorsView, affiliateView,
  agendaView, helpdeskView, forumView, contributorsView, auditView, usageView, accounts];
let person = '';

function forget(): void {
  person = '';
  for (const page of keepers) page.reset();
}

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
  [MODULES_PATH]: 'owner',
  [CRASHES_PATH]: 'crashes.read',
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
  'forum-detail-actions': 'forum.publish',
  'forum-edit-section': 'forum.publish',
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

const VIEWS: Record<string, [view: string, load?: () => void]> = {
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
  [MODULES_PATH]: ['view-modules', () => void modulesView.load()],
  [CRASHES_PATH]: ['view-crashes', () => void crashView.load()],
  [PILOTS_PATH]: ['view-pilots', () => companiesView.load()],
  [INDICATORS_PATH]: ['view-indicators', () => void indicatorsView.load()],
  [AFFILIATES_PATH]: ['view-affiliates', () => void affiliateView.load()],
  [AGENDA_PATH]: ['view-agenda', () => void agendaView.load()],
  [SECURITY_PATH]: ['view-security', () => void securityView.load()],
  [ACCOUNTS_PATH]: ['view-accounts'],
  [CONTRIBUTORS_PATH]: ['view-contributors', () => contributorsView.load()],
  [FORUM_PATH]: ['view-forum', () => forumView.load()],
  [AUDIT_PATH]: ['view-audit', () => auditView.load()],
};

function navigate(path: string): void {
  window.history.pushState({}, '', path);
  route();
}

// The owner may change the roles of a person whose panel is open. Each page
// asks again, so the menu follows on the next click (B-BR-BO-52).
async function followRoles(): Promise<void> {
  const same = api.thisSession();
  try {
    const { owner, permissions } = await api.whoami();
    if (!same() || permissions.join() === access.permissions.join()) return;
    access = { owner, permissions };
    route();
  } catch {
    // The page that opened says what failed.
  }
}

const session = new Session(api, {
  navigate,
  known: (path) => VIEWS[path] !== undefined,
  async enter(who) {
    access = { owner: who.owner, permissions: who.permissions };
    await securityView.probe();
    const comes = who.fingerprint + who.name;
    if (comes !== person) forget();
    person = comes;
  },
  leave() {
    overviewView.signOut();
    securityView.signOut();
    access = { owner: false, permissions: [] };
  },
  forget,
});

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
  for (const id of ['view-login', 'view-accounts', 'view-contributors', 'view-forum', 'view-audit', 'view-stations', 'view-support', 'view-usage', 'view-sources', 'view-modules', 'view-crashes', 'view-pilots', 'view-overview', 'view-moderation', 'view-coins', 'view-defense', 'view-team', 'view-indicators', 'view-affiliates', 'view-agenda', 'view-helpdesk', 'view-security']) {
    el<HTMLElement>(id).hidden = true;
  }
}

// Who opened a page is at its title and top (B-BR-PORTAL-05). The same address
// again, by a filter or by changed roles, leaves the person where they are.
const PLAIN_TITLE = 'Administração · abastevo';
let shown = '';

function arrive(path: string, target: HTMLElement, name = ''): void {
  if (path === shown) return;
  shown = path;
  document.title = name === '' ? PLAIN_TITLE : `${name} · ${PLAIN_TITLE}`;
  if (name !== '') target.tabIndex = -1;
  target.focus({ preventScroll: true });
  window.scrollTo(0, 0);
}

function showLogin(): void {
  hideAllViews();
  el<HTMLElement>('view-login').hidden = false;
  el<HTMLElement>('main-nav').hidden = true;
  el<HTMLButtonElement>('logout-button').hidden = true;
  arrive(LOGIN_PATH, el('admin-key'));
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
  for (const page of pages) page.leave();
  if (api.hasSession() && !opens(window.location.pathname)) {
    window.history.replaceState({}, '', OVERVIEW_PATH);
  }
  if (api.hasSession() && !access.owner) void followRoles();
  const path = window.location.pathname;
  const simple = api.hasSession() ? VIEWS[path] : undefined;
  if (simple !== undefined) {
    showAuthed(simple[0]);
    // Before the page loads: what it opens by its address takes the focus then.
    const title = el(`${simple[0]}-title`);
    arrive(path, title, title.textContent ?? '');
    simple[1]?.();
    return;
  }
  if (path !== LOGIN_PATH) {
    window.history.replaceState({}, '', LOGIN_PATH);
  }
  showLogin();
}

function boot(): void {
  wireNav();
  window.addEventListener('popstate', route);
  // The frame reads its functions from the page before any record is on it.
  document.dispatchEvent(new Event('portal:ready'));
  session.remember();
  route();
}

function start(): void {
  try {
    boot();
  } catch (failure) {
    // The person must not see a blank page; the browser keeps the cause.
    const main = el('main');
    main.textContent = '';
    add(main, 'p', 'O painel não abriu. Recarregue a página. Se acontecer de novo, avise a pessoa responsável pelo painel.', { class: 'shell admin-noscript', role: 'alert' });
    throw failure;
  }
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start);
  } else {
    start();
  }
}
