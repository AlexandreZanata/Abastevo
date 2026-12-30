import { errorMessage, isUnauthorized, type AdminApi, type AccountDetail, type AccountSummary, type GrantView, type StaffAssignment } from './api.js';
import { clear as clearChildren, node as el, setAlert, text, when as formatDateTime } from './dom.js';
import { rowTitle } from './labels.js';
import { defaultEndDate, endDateError, isRole, isTier, isUuid, reasonError, searchError, toEndOfDayIso } from './validators.js';

export const ACCOUNTS_PATH = '/admin/accounts/';

// The directory and its controls share one account selection for this session.
export function bindAccounts(api: AdminApi, isOwner: () => boolean): () => void {
  let selected: AccountDetail | null = null;

  let pageGeneration = 0;
  let detailGeneration = 0;
  let nextPage = '';
  let accountCursors: string[] = [];
  let accountFilters = { q: '', status: '', access: '' };
  const statusLabels = new Map([['active', 'Ativa'], ['suspended', 'Suspensa'], ['deleted', 'Excluída']]);

  function clearDetail(): void {
    ++detailGeneration;
    selected = null;
    resetRoleEvents();
    for (const id of ['detail-alias', 'detail-id', 'detail-status', 'detail-created', 'detail-paid']) el(id).textContent = '—';
    for (const id of ['name-error', 'name-success', 'detail-error', 'grant-success', 'grant-error', 'role-error', 'revoke-grant-error', 'grants']) el(id).textContent = '';
    for (const id of ['grant-panel', 'role-panel', 'name-panel', 'detail-facts', 'subscription-note']) el(id).hidden = true;
    for (const id of ['role-reason', 'grant-reason', 'name-reason']) el<HTMLTextAreaElement>(id).value = '';
    el<HTMLInputElement>('grant-no-end').checked = false;
    el<HTMLInputElement>('role-no-end').checked = false;
    el<HTMLInputElement>('role-end').value = '';
    el<HTMLInputElement>('grant-replace').checked = false;
    el<HTMLSelectElement>('grant-tier').value = 'PRO';
    el<HTMLSelectElement>('grant-mode').value = 'days';
    el<HTMLInputElement>('grant-days').value = '30';
    el<HTMLInputElement>('grant-end').value = defaultEndDate();
    el('detail-prompt').textContent = 'Selecione uma conta para consultar os dados e gerenciar seus benefícios.';
  }

  function clearAccounts(): void {
    ++pageGeneration;
    clearDetail();
    accountFilters = { q: '', status: '', access: '' };
    accountCursors = [];
    nextPage = '';
    for (const id of ['account-status', 'account-access', 'search-q']) el<HTMLInputElement>(id).value = '';
    for (const id of ['search-error', 'account-count', 'results']) el(id).textContent = '';
    for (const id of ['account-prev', 'account-next']) el(id).hidden = true;
  }

  async function loadAccounts(cursors: string[]): Promise<void> {
    const ticket = ++pageGeneration;
    clearDetail();
    el('results').textContent = '';
    el('account-count').textContent = 'Consultando contas…';
    el('search-error').textContent = '';
    el('account-prev').hidden = el('account-next').hidden = true;
    const { q, status, access } = accountFilters;
    try {
      const page = await api.listAccounts(q, status, access, cursors.at(-1) ?? '');
      if (ticket !== pageGeneration) return;
      accountCursors = cursors;
      nextPage = page.next_cursor || '';
      renderResults(page.items);
      el('account-count').textContent = `Página ${cursors.length + 1} · ${page.items.length} ${page.items.length === 1 ? 'conta' : 'contas'}`;
      el('account-prev').hidden = !cursors.length;
      el('account-next').hidden = !nextPage;
    } catch (error) {
      if (ticket !== pageGeneration || isUnauthorized(error)) return;
      el('account-count').textContent = '';
      setAlert('search-error', errorMessage(error));
    }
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
      button.appendChild(text('strong', name || item.account_id));
      button.appendChild(text('span', `${statusLabels.get(item.status.toLowerCase()) ?? item.status} · ${formatDateTime(item.created_at)}`));
      const badges = [item.granted ? 'Premium concedido' : '', item.paid ? 'Assinatura na loja' : ''].filter(Boolean);
      if (badges.length) button.appendChild(text('span', badges.join(' · ')));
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
    el('detail-prompt').textContent = '';
    el('detail-id').textContent = detail.account_id;
    for (const id of ['grant-panel', 'detail-facts', 'subscription-note']) el(id).hidden = false;
    const active = detail.status.toLowerCase() === 'active';
    el('name-panel').hidden = !detail.display_name || detail.status.toLowerCase() === 'deleted';
    el<HTMLButtonElement>('name-reset').disabled = false;
    el('grant-form').hidden = el('grant-subtitle').hidden = el('role-panel').hidden = !active;
    el<HTMLButtonElement>('grant-save').disabled = false;
    refreshGrantMode();
    el<HTMLElement>('detail-alias').textContent = detail.display_name
      ? `${detail.display_name} · ${detail.alias}`
      : detail.alias;
    el<HTMLElement>('detail-status').textContent = statusLabels.get(detail.status.toLowerCase()) ?? detail.status;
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

  function expired(grant: GrantView): boolean {
    return grant.state === 'EXPIRED' || (grant.state === 'ACTIVE' && !!grant.end_at && Date.parse(grant.end_at) <= Date.now());
  }

  function renderGrant(detail: AccountDetail, grant: GrantView): HTMLLIElement {
    const row = document.createElement('li');
    const until = grant.end_at ? 'até ' + formatDateTime(grant.end_at) : 'sem data final';
    rowTitle(row, grant.tier === 'PRO' ? 'Premium' : grant.tier, expired(grant) ? 'EXPIRED' : grant.state);
    row.appendChild(text('p', `Desde ${formatDateTime(grant.start_at)} · ${until}`));
    row.appendChild(text('p', grant.reason));
    if (grant.revoked_at) row.appendChild(text('p', `Revogado em ${formatDateTime(grant.revoked_at)} · ${grant.revoke_reason ?? ''}`));
    if (grant.state === 'ACTIVE' && !expired(grant) && detail.status.toLowerCase() !== 'deleted') {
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
        if (selected !== detail || revokeButton.disabled) return;
        const reason = reasonInput.value;
        const invalid = reasonError(reason);
        if (invalid !== null) {
          setAlert('revoke-grant-error', invalid);
          return;
        }
        if (!window.confirm(`Revogar ${grant.tier === 'PRO' ? 'Premium' : grant.tier} de ${detail.alias}?`)) {
          return;
        }
        revokeButton.disabled = true;
        void (async () => {
          try {
            await api.revokeGrant(grant.id, reason.trim());
            if (selected === detail) await loadDetail(detail.account_id, 'Benefício revogado.');
          } catch (error) {
            if (selected === detail && !isUnauthorized(error)) setAlert('revoke-grant-error', errorMessage(error));
          } finally {
            revokeButton.disabled = false;
          }
        })();
      });
      row.appendChild(revokeForm);
    }
    return row;
  }

  async function loadDetail(accountId: string, message = '', status = 'grant-success'): Promise<void> {
    if (selected?.account_id !== accountId) clearDetail();
    const ticket = ++detailGeneration;
    el('detail-prompt').textContent = 'Consultando conta…';
    setAlert('detail-error', '');
    setAlert('revoke-grant-error', '');
    try {
      const detail = await api.getAccount(accountId);
      if (ticket !== detailGeneration) return;
      if (detail.account_id !== accountId) throw new Error('Account mismatch');
      renderDetail(detail);
      el(status).textContent = message;
      if (message) {
        el<HTMLInputElement>('grant-replace').checked = false;
        // Access filters and summary badges can have changed after the mutation.
        el('results').textContent = '';
        el('account-prev').hidden = el('account-next').hidden = true;
        el('account-count').textContent = 'Refaça a busca para atualizar a lista após a alteração.';
      }
      el('detail-panel').focus?.();
    } catch (error) {
      if (ticket !== detailGeneration || isUnauthorized(error)) return;
      clearDetail();
      setAlert('detail-error', [message, errorMessage(error)].filter(Boolean).join(' '));
    }
  }

  function currentGrant(tier: string): GrantView | undefined {
    return selected?.grants.find(grant => grant.tier === tier && grant.state === 'ACTIVE' && !expired(grant));
  }

  function refreshGrantMode(): void {
    const tier = el<HTMLSelectElement>('grant-tier').value;
    const days = tier === 'PRO' && el<HTMLSelectElement>('grant-mode').value === 'days';
    el('grant-mode-label').hidden = tier !== 'PRO';
    el('grant-days-label').hidden = el<HTMLInputElement>('grant-days').disabled = !days;
    el('grant-end-label').hidden = el('grant-no-end-label').hidden = days;
    el<HTMLInputElement>('grant-end').disabled = days || el<HTMLInputElement>('grant-no-end').checked;
    el('grant-replace-label').hidden = !currentGrant(tier);
    el<HTMLInputElement>('grant-replace').checked = false;
  }

  function wireAccounts(): void {
    const searchForm = el<HTMLFormElement>('search-form');
    const queryInput = el<HTMLInputElement>('search-q');

    function search(): void {
      const q = queryInput.value.trim();
      // Only the owner lists every account; the API refuses an employee without a search.
      const invalid = q === '' && isOwner() ? null : searchError(q);
      if (invalid !== null) {
        setAlert('search-error', invalid);
        return;
      }
      accountFilters = { q, status: el<HTMLSelectElement>('account-status').value, access: el<HTMLSelectElement>('account-access').value };
      void loadAccounts([]);
    }
    searchForm.addEventListener('submit', event => {
      event.preventDefault();
      search();
    });
    el('account-all').addEventListener('click', () => {
      clearAccounts();
      search();
    });
    el('account-next').addEventListener('click', () => {
      if (nextPage && !el('account-next').hidden) void loadAccounts([...accountCursors, nextPage]);
    });
    el('account-prev').addEventListener('click', () => {
      if (accountCursors.length && !el('account-prev').hidden) void loadAccounts(accountCursors.slice(0, -1));
    });
    for (const key of ['grant-tier', 'grant-mode', 'grant-no-end']) el(key).addEventListener('change', refreshGrantMode);

    el('grant-form').addEventListener('submit', (event) => {
      event.preventDefault();
      const button = el<HTMLButtonElement>('grant-save');
      const owner = selected;
      if (button.disabled || !owner || owner.status.toLowerCase() !== 'active') return;
      const tier = el<HTMLSelectElement>('grant-tier').value;
      if (!isTier(tier)) return setAlert('grant-error', 'Categoria inválida.');
      const byDays = tier === 'PRO' && el<HTMLSelectElement>('grant-mode').value === 'days';
      const days = Number(el<HTMLInputElement>('grant-days').value);
      if (byDays && (!Number.isInteger(days) || days < 1 || days > 1825)) {
        return setAlert('grant-error', 'Informe um número inteiro entre 1 e 1.825 dias.');
      }
      const unlimited = el<HTMLInputElement>('grant-no-end').checked;
      const endRaw = unlimited ? '' : el<HTMLInputElement>('grant-end').value;
      if (!byDays && !unlimited && !endRaw) return setAlert('grant-error', 'Informe uma data ou marque a opção sem data final.');
      const endInvalid = byDays ? null : endDateError(endRaw);
      if (endInvalid) return setAlert('grant-error', endInvalid);
      const reasonInput = el<HTMLTextAreaElement>('grant-reason');
      const reason = reasonInput.value.trim();
      const reasonInvalid = reasonError(reason);
      if (reasonInvalid) return setAlert('grant-error', reasonInvalid);
      const existing = currentGrant(tier);
      if (!existing && el<HTMLInputElement>('grant-replace').checked) {
        return setAlert('grant-error', 'A concessão anterior expirou. Abra a conta novamente para revisar os dados.');
      }
      if (existing && !el<HTMLInputElement>('grant-replace').checked) {
        return setAlert('grant-error', 'Já há uma concessão ativa. Confirme a substituição ou mantenha o benefício atual.');
      }
      const duration = byDays ? `por ${days} ${days === 1 ? 'dia' : 'dias'}` : endRaw ? 'até ' + endRaw : 'sem data final';
      const verb = existing ? 'Substituir a concessão atual e conceder' : 'Conceder';
      if (!window.confirm(`${verb} ${tier === 'PRO' ? 'Premium' : tier} para ${owner.alias} ${duration}?`)) return;
      button.disabled = true;
      setAlert('grant-error', '');
      el('grant-success').textContent = '';
      void (async () => {
        try {
          await api.createGrant(owner.account_id, {
            tier, reason, replace: !!existing, replaceId: existing?.id,
            ...(byDays ? { days } : { endAt: endRaw === '' ? null : toEndOfDayIso(endRaw) }),
          });
          if (selected !== owner) return;
          reasonInput.value = '';
          await loadDetail(owner.account_id, 'Benefício concedido ' + duration + '.');
        } catch (error) {
          if (selected === owner && !isUnauthorized(error)) setAlert('grant-error', errorMessage(error));
        } finally {
          if (selected === owner) button.disabled = false;
        }
      })();
    });
  }

  function wireName(): void {
    el('name-form').addEventListener('submit', (event) => {
      event.preventDefault();
      const button = el<HTMLButtonElement>('name-reset');
      const account = selected;
      if (button.disabled || !account?.display_name) return;
      const reason = el<HTMLTextAreaElement>('name-reason').value.trim();
      const invalid = reasonError(reason);
      if (invalid !== null) return setAlert('name-error', invalid);
      if (!window.confirm(`Remover o nome público "${account.display_name}" de ${account.alias}?`)) return;
      button.disabled = true;
      setAlert('name-error', '');
      void (async () => {
        try {
          await api.resetPublicName(account.account_id, reason);
          if (selected !== account) return;
          el<HTMLTextAreaElement>('name-reason').value = '';
          await loadDetail(account.account_id, 'Nome removido. A conta aparece pelo apelido.', 'name-success');
        } catch (error) {
          if (selected === account && !isUnauthorized(error)) setAlert('name-error', errorMessage(error));
        } finally {
          if (selected === account) button.disabled = false;
        }
      })();
    });
  }

  function renderAssignmentRow(assignment: StaffAssignment): HTMLLIElement {
    const row = document.createElement('li');
    const until = assignment.end_at === null || assignment.end_at === '' ? '' : formatDateTime(assignment.end_at);
    rowTitle(row, assignment.label, assignment.state);
    row.appendChild(text('p', until === '' ? 'Sem data final' : `Válido até ${until}`));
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
            rowTitle(row, revoked.label, revoked.state);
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
          if (selected === null || selected.account_id !== accountId) {
            // The admin opened another account while this request was in
            // flight; its row would show (and revoke) on the wrong account.
            return;
          }
          setAlert('role-error', '');
          reasonInput.value = '';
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

  wireAccounts();
  wireRoles();
  wireName();
  return clearAccounts;
}
