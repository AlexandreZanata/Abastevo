// Page wiring for the admin panel. All data is rendered with textContent
// and createElement only.
//
// Single shell across admin routes: the CSRF token lives in a module variable, so
// in-app transitions use history.pushState and never reload the document.
// Every full load starts unauthenticated: without the in-memory token the
// only honest state is the login view.

import {
  AdminApi,
  ApiError,
  errorMessage,
  isUnauthorized,
  type AccountDetail,
  type AccountSummary,
  type AuditEvent,
  type ClaimView,
  type ForumCommentReview,
  type ForumPostDetail,
  type ForumPostSummary,
  type GrantView,
  type SnapshotContributor,
  type StaffAssignment,
} from './api.js';
import { USAGE_PATH, UsageView } from './usage.js';
import { SupportDesk, SupportFormatError, type SupportState } from './support.js';
import {
  defaultEndDate,
  endDateError,
  forumBodyError,
  forumExcerptError,
  forumLandingRouteError,
  forumTitleError,
  githubLoginError,
  isClaimState,
  isRole,
  isTier,
  isUuid,
  reasonError,
  searchError,
  toEndOfDayIso,
} from './validators.js';

const LOGOUT_REASON = 'admin logout via web panel';
const LOGIN_PATH = '/admin/login/';
const ACCOUNTS_PATH = '/admin/accounts/';
const CONTRIBUTORS_PATH = '/admin/contributors/';
const FORUM_PATH = '/admin/forum/';
const AUDIT_PATH = '/admin/audit/';
const STATIONS_PATH = '/admin/stations/';
const SUPPORT_PATH = '/admin/support/';
let selectedForumPost: ForumPostDetail | null = null;
let forumCursor = '';
let forumCommentsCursor = '';
let forumFilterStatus = 'all';
let forumFilterCategory = '';
const ADDRESS_SOURCE_LABELS = new Map([
  ['anp', 'ANP (anp)'],
  ['rfb', 'Receita Federal (rfb)'],
  ['osm', 'OpenStreetMap (osm)'],
  ['cnefe', 'CNEFE (cnefe)'],
  ['municipality', 'Município (municipality)'],
]);
let stationLookupGeneration = 0;

// Arrow wrapper: the DOM fetch requires the window receiver.
const sameOriginFetch = (input: string, init?: RequestInit): Promise<Response> => fetch(input, init);

let selected: AccountDetail | null = null;

const api = new AdminApi(sameOriginFetch, () => {
  goLogin();
});

const support = new SupportDesk(api, renderSupport, () => crypto.randomUUID());
const usageView = new UsageView(api);

function el<T extends HTMLElement>(id: string): T {
  const node = document.getElementById(id);
  if (node === null) {
    throw new Error(`missing element #${id}`);
  }
  return node as T;
}

function setAlert(id: string, message: string): void {
  const node = el<HTMLParagraphElement>(id);
  node.textContent = message;
}

function clearChildren(node: HTMLElement): void {
  while (node.firstChild !== null) {
    node.removeChild(node.firstChild);
  }
}

function text(tag: string, content: string): HTMLElement {
  const node = document.createElement(tag);
  node.textContent = content;
  return node;
}

function formatDateTime(raw: string | null): string {
  if (raw === null || raw === '') {
    return '—';
  }
  const date = new Date(raw);
  if (Number.isNaN(date.getTime())) {
    return raw;
  }
  return date.toLocaleString('pt-BR');
}

function navigate(path: string): void {
  window.history.pushState({}, '', path);
  route();
}

function goLogin(): void {
  api.clearSession();
  navigate(LOGIN_PATH);
}

function goAccounts(): void {
  navigate(ACCOUNTS_PATH);
}

function wireNav(): void {
  const nav = el<HTMLElement>('main-nav');
  nav.addEventListener('click', (event) => {
    const anchor = (event.target as HTMLElement).closest('a[data-route]');
    if (anchor === null) {
      return;
    }
    event.preventDefault();
    navigate(anchor.getAttribute('data-route') ?? ACCOUNTS_PATH);
  });
}

function hideAllViews(): void {
  for (const id of ['view-login', 'view-accounts', 'view-contributors', 'view-forum', 'view-audit', 'view-stations', 'view-support', 'view-usage']) {
    el<HTMLElement>(id).hidden = true;
  }
}

function showLogin(): void {
  hideAllViews();
  el<HTMLElement>('view-login').hidden = false;
  el<HTMLElement>('main-nav').hidden = true;
  el<HTMLElement>('session-info').hidden = true;
  el<HTMLButtonElement>('logout-button').hidden = true;
  selected = null;
  selectedForumPost = null;
  resetRoleEvents();
}

function showAuthed(viewId: string): void {
  hideAllViews();
  el<HTMLElement>(viewId).hidden = false;
  const nav = el<HTMLElement>('main-nav');
  nav.hidden = false;
  const path = window.location.pathname;
  for (const link of nav.querySelectorAll('a[data-route]')) {
    link.setAttribute('aria-current', link.getAttribute('data-route') === path ? 'page' : 'false');
  }
  el<HTMLElement>('session-info').hidden = false;
  el<HTMLButtonElement>('logout-button').hidden = false;
}

function route(): void {
  // The CSRF token never survives a full load, so the authed views are only
  // honest while this document holds a session. Showing a view also loads
  // its data: nothing else triggers the first fetch.
  const path = window.location.pathname;
  ++stationLookupGeneration;
  clearStationResult();
  leaveSupport();
  if (api.hasSession() && path === STATIONS_PATH) {
    showAuthed('view-stations');
    return;
  }
  if (api.hasSession() && path === SUPPORT_PATH) {
    showAuthed('view-support');
    return;
  }
  if (api.hasSession() && path === USAGE_PATH) {
    showAuthed('view-usage');
    void usageView.load();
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

function clearStationResult(): void {
  el<HTMLElement>('station-result').hidden = true;
  for (const id of ['station-display-name', 'station-legal-name', 'station-address-source']) {
    el<HTMLElement>(id).textContent = '';
  }
  setAlert('station-error', '');
  el<HTMLElement>('station-status').textContent = '';
}

function wireStationLookup(): void {
  el<HTMLFormElement>('station-lookup').addEventListener('submit', (event) => {
    event.preventDefault();
    if (!api.hasSession() || window.location.pathname !== STATIONS_PATH) return;
    const ticket = ++stationLookupGeneration;
    clearStationResult();
    const id = el<HTMLInputElement>('station-id').value.trim().toLowerCase();
    if (!isUuid(id)) {
      setAlert('station-error', 'Informe um UUID de posto válido.');
      return;
    }
    const status = el<HTMLElement>('station-status');
    status.textContent = 'Consultando posto…';
    void (async () => {
      try {
        const facts = await api.stationFacts(id);
        if (ticket !== stationLookupGeneration) return;
        if (facts.station_id !== id || typeof facts.display_name !== 'string' || facts.display_name.trim() === '') {
          setAlert('station-error', 'Resposta inválida do diretório.');
          return;
        }
        el<HTMLElement>('station-display-name').textContent = facts.display_name;
        el<HTMLElement>('station-legal-name').textContent =
          typeof facts.legal_name === 'string' && facts.legal_name.trim() !== '' ? facts.legal_name : 'Não informada';
        el<HTMLElement>('station-address-source').textContent =
          ADDRESS_SOURCE_LABELS.get(facts.address_source ?? '') ?? 'Não informada';
        el<HTMLElement>('station-result').hidden = false;
      } catch (error) {
        if (ticket !== stationLookupGeneration) return;
        setAlert('station-error', error instanceof ApiError && error.status === 404
          ? 'Posto não encontrado.'
          : errorMessage(error));
      } finally {
        if (ticket === stationLookupGeneration) status.textContent = '';
      }
    })();
  });
}

// Company data never outlives the view: every route change clears it.
function leaveSupport(): void {
  el<HTMLInputElement>('support-company').value = '';
  support.clear();
}

const SUPPORT_NOTICES: Record<SupportState['notice'], string> = {
  '': '',
  REQUESTED: 'Pedido registrado. Informe a referência à empresa e consulte depois que ela autorizar.',
  READ: 'Consulta registrada na auditoria da empresa.',
  EXPIRED: 'O prazo autorizado terminou. As quantidades foram removidas.',
};

function renderSupport(state: SupportState): void {
  const { counts } = state;
  el<HTMLElement>('support-current').hidden = state.requestId === '';
  el<HTMLElement>('support-reference').textContent = state.requestId;
  el<HTMLElement>('support-scope').textContent = state.orgId;
  el<HTMLButtonElement>('support-read').disabled = state.busy;
  el<HTMLElement>('support-result').hidden = counts === null;
  el<HTMLElement>('support-total').textContent = counts === null ? '' : String(counts.total);
  el<HTMLElement>('support-linked').textContent = counts === null ? '' : String(counts.linked);
  el<HTMLElement>('support-unmatched').textContent = counts === null ? '' : String(counts.unmatched);
  el<HTMLElement>('support-expiry').textContent = counts === null ? '' : formatDateTime(counts.expiresAt);
  el<HTMLElement>('support-status').textContent = state.busy ? 'Aguardando o servidor…' : SUPPORT_NOTICES[state.notice];
  setAlert('support-error', state.error === null || isUnauthorized(state.error) ? ''
    : state.error instanceof SupportFormatError ? 'Resposta inesperada. Nenhum dado foi exibido.'
    : errorMessage(state.error));
}

function wireSupport(): void {
  el<HTMLFormElement>('support-request').addEventListener('submit', (event) => {
    event.preventDefault();
    if (!api.hasSession() || window.location.pathname !== SUPPORT_PATH) return;
    const orgId = el<HTMLInputElement>('support-company').value.trim().toLowerCase();
    if (!isUuid(orgId)) {
      setAlert('support-error', 'Informe o código da empresa, no formato exibido no painel dela.');
      return;
    }
    void support.request(orgId);
  });
  el<HTMLButtonElement>('support-read').addEventListener('click', () => { void support.read(); });
  el<HTMLButtonElement>('support-end').addEventListener('click', leaveSupport);
}

async function refreshContributors(): Promise<void> {
  const stateSelect = el<HTMLSelectElement>('claims-state');
  claimsState = isClaimState(stateSelect.value) ? stateSelect.value : '';
  claimsCursor = '';
  await loadSnapshot(false);
  await loadClaims(false);
}

function renderHeader(fingerprint: string, expiresAt: string): void {
  el<HTMLElement>('session-fingerprint').textContent = fingerprint;
  const expiry = el<HTMLTimeElement>('session-expiry');
  expiry.dateTime = expiresAt;
  expiry.textContent = formatDateTime(expiresAt);
}

function renderResults(items: AccountSummary[]): void {
  const list = el<HTMLUListElement>('results');
  clearChildren(list);
  if (items.length === 0) {
    const empty = document.createElement('li');
    empty.textContent = 'Nenhuma conta encontrada.';
    list.appendChild(empty);
    return;
  }
  for (const item of items) {
    const row = document.createElement('li');
    const button = document.createElement('button');
    button.type = 'button';
    const name = item.display_name ? `${item.display_name} · ${item.alias}` : item.alias;
    button.textContent = `${name} (${item.status})`;
    button.addEventListener('click', () => {
      if (!isUuid(item.account_id)) {
        setAlert('detail-error', 'Identificador de conta inválido.');
        return;
      }
      void loadDetail(item.account_id);
    });
    row.appendChild(button);
    list.appendChild(row);
  }
}

function storeSubscriptionLabel(summary: AccountDetail['paid']): string {
  if (summary?.state === 'NONE') return 'Sem confirmação de assinatura ativa';
  if (summary?.state !== 'ACTIVE') return 'Status indisponível';

  const until = summary.valid_until;
  const missingValidity = 'Ativa · validade não confirmada';
  if (typeof until !== 'string' || !/^\d{4}-\d{2}-\d{2}T(?:[01]\d|2[0-3]):\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(until)) {
    return missingValidity;
  }
  // Date.parse can silently roll an impossible date into the following month.
  const day = until.slice(0, 10);
  if (Number.isNaN(Date.parse(until)) || new Date(day).toISOString().slice(0, 10) !== day) {
    return missingValidity;
  }
  return `Ativa até ${formatDateTime(until)}`;
}

function renderDetail(detail: AccountDetail): void {
  // Role events belong to one account: their revoke buttons act on that
  // account's assignments, so they must not survive a switch.
  if (selected === null || selected.account_id !== detail.account_id) {
    resetRoleEvents();
  }
  selected = detail;
  el<HTMLElement>('detail-alias').textContent = detail.display_name
    ? `${detail.display_name} · ${detail.alias}`
    : detail.alias;
  el<HTMLElement>('detail-status').textContent = detail.status;
  el<HTMLElement>('detail-created').textContent = formatDateTime(detail.created_at);
  el<HTMLElement>('detail-paid').textContent = storeSubscriptionLabel(detail.paid);
  const grants = el<HTMLUListElement>('grants');
  clearChildren(grants);
  if (detail.grants.length === 0) {
    const empty = document.createElement('li');
    empty.textContent = 'Nenhum benefício concedido.';
    grants.appendChild(empty);
    return;
  }
  for (const grant of detail.grants) {
    grants.appendChild(renderGrant(detail, grant));
  }
}

function renderGrant(detail: AccountDetail, grant: GrantView): HTMLLIElement {
  const row = document.createElement('li');
  const duration = grant.end_at ? `válido até ${formatDateTime(grant.end_at)}` : 'sem data final';
  row.appendChild(text('strong', `${grant.tier} · ${grant.state}`));
  row.appendChild(text('span', ` · ${duration}`));
  if (grant.state === 'ACTIVE') {
    const revokeForm = document.createElement('form');
    revokeForm.className = 'inline-form';
    const reasonInput = document.createElement('input');
    reasonInput.type = 'text';
    reasonInput.name = 'revoke-reason';
    reasonInput.placeholder = 'Motivo da revogação';
    reasonInput.setAttribute('aria-label', 'Motivo da revogação');
    const revokeButton = document.createElement('button');
    revokeButton.type = 'submit';
    revokeButton.textContent = 'Revogar';
    revokeForm.appendChild(reasonInput);
    revokeForm.appendChild(revokeButton);
    revokeForm.addEventListener('submit', (event) => {
      event.preventDefault();
      const reason = reasonInput.value;
      const invalid = reasonError(reason);
      if (invalid !== null) {
        setAlert('revoke-grant-error', invalid);
        return;
      }
      if (!window.confirm(`Revogar grant ${grant.tier} de ${detail.alias}?`)) {
        return;
      }
      void (async () => {
        try {
          await api.revokeGrant(grant.id, reason.trim());
          setAlert('revoke-grant-error', '');
          await loadDetail(detail.account_id);
        } catch (error) {
          if (!isUnauthorized(error)) {
            setAlert('revoke-grant-error', errorMessage(error));
          }
        }
      })();
    });
    row.appendChild(revokeForm);
  }
  return row;
}

async function loadDetail(accountId: string): Promise<void> {
  setAlert('detail-error', '');
  setAlert('revoke-grant-error', '');
  try {
    renderDetail(await api.getAccount(accountId));
  } catch (error) {
    if (!isUnauthorized(error)) {
      setAlert('detail-error', errorMessage(error));
    }
  }
}

function wireLogin(): void {
  const form = el<HTMLFormElement>('login-form');
  const keyInput = el<HTMLInputElement>('admin-key');
  form.addEventListener('submit', (event) => {
    event.preventDefault();
    setAlert('login-error', '');
    const key = keyInput.value;
    if (key.trim() === '') {
      setAlert('login-error', 'Informe a chave de administração.');
      return;
    }
    void (async () => {
      try {
        await api.login(key);
      } catch (error) {
        // Including 401: a wrong key stays on this form with its message.
        setAlert('login-error', errorMessage(error));
        return;
      } finally {
        keyInput.value = '';
      }
      try {
        const session = await api.whoami();
        renderHeader(session.fingerprint, session.expiresAt);
      } catch {
        return;
      }
      goAccounts();
    })();
  });
}

function wireAccounts(): void {
  const searchForm = el<HTMLFormElement>('search-form');
  const queryInput = el<HTMLInputElement>('search-q');
  const logoutButton = el<HTMLButtonElement>('logout-button');

  searchForm.addEventListener('submit', (event) => {
    event.preventDefault();
    const invalid = searchError(queryInput.value);
    if (invalid !== null) {
      setAlert('search-error', invalid);
      return;
    }
    setAlert('search-error', '');
    void (async () => {
      try {
        renderResults(await api.searchAccounts(queryInput.value.trim()));
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('search-error', errorMessage(error));
        }
      }
    })();
  });

  const grantForm = el<HTMLFormElement>('grant-form');
  const tierSelect = el<HTMLSelectElement>('grant-tier');
  const endInput = el<HTMLInputElement>('grant-end');
  const noEndCheckbox = el<HTMLInputElement>('grant-no-end');
  endInput.value = defaultEndDate();
  grantForm.addEventListener('submit', (event) => {
    event.preventDefault();
    if (selected === null) {
      setAlert('grant-error', 'Selecione uma conta primeiro.');
      return;
    }
    if (!isTier(tierSelect.value)) {
      setAlert('grant-error', 'Tier inválido.');
      return;
    }
    const endRaw = noEndCheckbox.checked ? '' : endInput.value;
    const endInvalid = endDateError(endRaw);
    if (endInvalid !== null) {
      setAlert('grant-error', endInvalid);
      return;
    }
    const reasonInput = el<HTMLTextAreaElement>('grant-reason');
    const reasonInvalid = reasonError(reasonInput.value);
    if (reasonInvalid !== null) {
      setAlert('grant-error', reasonInvalid);
      return;
    }
    const endLabel = endRaw === '' ? 'sem data final' : endRaw;
    if (!window.confirm(`Conceder ${tierSelect.value} para ${selected.alias} até ${endLabel}?`)) {
      return;
    }
    const accountId = selected.account_id;
    void (async () => {
      try {
        await api.createGrant(accountId, {
          tier: tierSelect.value,
          endAt: endRaw === '' ? null : toEndOfDayIso(endRaw),
          reason: reasonInput.value.trim(),
          replace: false,
        });
        setAlert('grant-error', '');
        reasonInput.value = '';
        await loadDetail(accountId);
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('grant-error', errorMessage(error));
        }
      }
    })();
  });

  logoutButton.addEventListener('click', () => {
    void (async () => {
      try {
        await api.logout(LOGOUT_REASON);
      } catch {
        // Session already gone; still leave.
      }
      goLogin();
    })();
  });
}

function boot(): void {
  wireLogin();
  wireAccounts();
  wireNav();
  wireContributors();
  wireRoles();
  wireAudit();
  wireStationLookup();
  wireSupport();
  wireForum();
  window.addEventListener('popstate', route);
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
  const state = item.linked_account_id
    ? ` vinculado a ${item.linked_account_id}`
    : ' sem vínculo';
  row.appendChild(text('span', state));
  if (item.claim_id) {
    row.appendChild(text('span', ` · claim ${item.claim_state ?? ''} (${item.claim_proof_status ?? ''})`));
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
      empty.textContent = 'Snapshot vazio.';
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
  row.appendChild(text('strong', `${claim.github_login} · ${claim.state}`));
  row.appendChild(text('span', ` prova ${claim.proof_status}`));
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
        overrideLabel.appendChild(text('span', 'Override'));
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
        if (!window.confirm(`${action === 'approve' ? 'Aprovar' : 'Rejeitar'} claim de ${claim.github_login}?`)) {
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

function renderAssignmentRow(assignment: StaffAssignment): HTMLLIElement {
  const row = document.createElement('li');
  const until = assignment.end_at === null || assignment.end_at === '' ? 'sem data final' : formatDateTime(assignment.end_at);
  row.appendChild(text('strong', `${assignment.label} · ${assignment.state}`));
  row.appendChild(text('span', ` válido até ${until}`));
  if (assignment.state === 'ACTIVE') {
    const revokeForm = document.createElement('form');
    revokeForm.className = 'inline-form';
    const reasonInput = document.createElement('input');
    reasonInput.type = 'text';
    reasonInput.name = 'role-revoke-reason';
    reasonInput.placeholder = 'Motivo da revogação';
    reasonInput.setAttribute('aria-label', 'Motivo da revogação');
    const revokeButton = document.createElement('button');
    revokeButton.type = 'submit';
    revokeButton.textContent = 'Revogar papel';
    revokeForm.appendChild(reasonInput);
    revokeForm.appendChild(revokeButton);
    revokeForm.addEventListener('submit', (submitEvent) => {
      submitEvent.preventDefault();
      const reason = reasonInput.value;
      const invalid = reasonError(reason);
      if (invalid !== null) {
        setAlert('role-error', invalid);
        return;
      }
      if (!window.confirm(`Revogar papel ${assignment.label}?`)) {
        return;
      }
      void (async () => {
        try {
          const revoked = await api.revokeRole(assignment.id, reason.trim());
          setAlert('role-error', '');
          clearChildren(row);
          row.appendChild(text('strong', `${revoked.label} · ${revoked.state}`));
        } catch (error) {
          if (!isUnauthorized(error)) {
            setAlert('role-error', errorMessage(error));
          }
        }
      })();
    });
    row.appendChild(revokeForm);
  }
  return row;
}

function resetRoleEvents(): void {
  const list = el<HTMLUListElement>('role-events');
  clearChildren(list);
  const hint = document.createElement('li');
  hint.textContent = 'Nenhum papel atribuído nesta sessão — atribua abaixo ou consulte a auditoria.';
  list.appendChild(hint);
}

function wireRoles(): void {
  const roleForm = el<HTMLFormElement>('role-form');
  const roleSelect = el<HTMLSelectElement>('role-select');
  const endInput = el<HTMLInputElement>('role-end');
  const noEndCheckbox = el<HTMLInputElement>('role-no-end');
  roleForm.addEventListener('submit', (event) => {
    event.preventDefault();
    if (selected === null) {
      setAlert('role-error', 'Selecione uma conta primeiro.');
      return;
    }
    if (!isRole(roleSelect.value)) {
      setAlert('role-error', 'Papel inválido.');
      return;
    }
    const endRaw = noEndCheckbox.checked ? '' : endInput.value;
    const endInvalid = endDateError(endRaw);
    if (endInvalid !== null) {
      setAlert('role-error', endInvalid);
      return;
    }
    const reasonInput = el<HTMLTextAreaElement>('role-reason');
    const reasonInvalid = reasonError(reasonInput.value);
    if (reasonInvalid !== null) {
      setAlert('role-error', reasonInvalid);
      return;
    }
    if (!window.confirm(`Atribuir papel ${roleSelect.value} para ${selected.alias}?`)) {
      return;
    }
    const accountId = selected.account_id;
    void (async () => {
      try {
        const assignment = await api.assignRole(accountId, roleSelect.value, endRaw === '' ? null : toEndOfDayIso(endRaw), reasonInput.value.trim());
        setAlert('role-error', '');
        reasonInput.value = '';
        if (selected === null || selected.account_id !== accountId) {
          // The admin opened another account while this request was in
          // flight; its row would show (and revoke) on the wrong account.
          return;
        }
        const list = el<HTMLUListElement>('role-events');
        clearChildren(list);
        list.appendChild(renderAssignmentRow(assignment));
      } catch (error) {
        if (!isUnauthorized(error)) {
          setAlert('role-error', errorMessage(error));
        }
      }
    })();
  });
}

function renderAuditRow(event: AuditEvent): HTMLLIElement {
  const row = document.createElement('li');
  row.appendChild(text('strong', event.action));
  row.appendChild(text('span', ` · alvo ${event.target_id} · em ${formatDateTime(event.at)} · ${event.reason}`));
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
  meta.textContent = ` · ${post.publication_state} · ${post.visibility} · ${post.category} · rev ${post.revision} · ${formatDateTime(post.created_at)}`;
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
  row.appendChild(text('span', ` · rev ${comment.revision} · ${formatDateTime(comment.created_at)}`));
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
  } catch (error) {
    if (!isUnauthorized(error)) {
      setAlert('forum-list-error', errorMessage(error));
    }
  }
}

function renderSelectedForumPost(detail: ForumPostDetail): void {
  el<HTMLElement>('forum-detail-card').hidden = false;
  el<HTMLElement>('forum-detail-id').textContent = detail.id;
  el<HTMLElement>('forum-detail-state').textContent = detail.publication_state;
  el<HTMLElement>('forum-detail-visibility').textContent = detail.visibility;
  el<HTMLElement>('forum-detail-revision').textContent = String(detail.revision);
  el<HTMLElement>('forum-detail-source').textContent = detail.source_name;
  const landingRoute = detail.landing_route ?? detail.LandingRoute ?? '';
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
        const updated = await api.editForumPost(selectedForumPost.id, {
          category,
          title: title.trim(),
          excerpt: excerpt.trim(),
          bodyText: bodyText.trim(),
          landingRoute: landingRoute.trim(),
          expectedRevision: selectedForumPost.revision,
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
